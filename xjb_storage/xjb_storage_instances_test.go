package xjb_storage

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_mysql"
	"github.com/0xdevelop/xjbBox/xjb_redis"
	"github.com/alicebob/miniredis/v2"
	sqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

// 设为 MySQL DSN（账号需有建库权限）时，再加两个使用不同 MySQL 库的功能域。测试只建、只删自己的库。
const testMysqlDSNEnv = "XJB_STORAGE_TEST_MYSQL_DSN"

type domainRecord struct {
	ID     uint
	Domain string
}

func (domainRecord) TableName() string { return "records" }

type domainCounter struct {
	ID    uint
	Value int
}

func (domainCounter) TableName() string { return "counters" }

type testDomain struct {
	name    string
	storage *XJBStorage
}

// 每个功能域一个实例：表名、Redis 键全部相同，同时读写也不能互相看到；关掉其中一个，其他照常工作。
func TestDomainsWithTheirOwnInstanceDoNotConflict(t *testing.T) {
	const workers, rounds = 8, 25
	server := miniredis.RunT(t)
	directory := t.TempDir()
	redisFor := func(name string) *XJBStorageConfigRedis {
		return &XJBStorageConfigRedis{Enabled: true, Prefix: name, RedisConfig: xjb_redis.RedisConfig{Addr: server.Addr()}}
	}
	var domains []testDomain
	add := func(name string, dbType XJBStorageDBType, cfg XJBStorageConfig) {
		storage := Instance()
		if name != "default" {
			storage = &XJBStorage{}
		}
		if err := storage.OpenWithConfig(dbType, cfg); err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		t.Cleanup(func() { _ = storage.Close() })
		domains = append(domains, testDomain{name, storage})
	}
	for _, name := range []string{"default", "orders", "stock", "temporary"} {
		add(name, XJBStorageDBTypeSqlite, XJBStorageConfig{Sqlite: sqliteConfig(filepath.Join(directory, name+".db")), Redis: redisFor(name)})
	}
	for name, cfg := range testMysqlDomains(t) {
		add(name, XJBStorageDBTypeMysql, XJBStorageConfig{Mysql: cfg, Redis: redisFor(name)})
	}

	ctx := context.Background()
	for _, domain := range domains {
		db, err := domain.storage.DB(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = db.AutoMigrate(&domainRecord{}, &domainCounter{}); err != nil {
			t.Fatal(err)
		}
		if err = db.Create(&domainCounter{ID: 1}).Error; err != nil {
			t.Fatal(err)
		}
	}
	work := func(active []testDomain) {
		var group sync.WaitGroup
		for _, domain := range active {
			for range workers {
				group.Go(func() {
					for range rounds {
						if err := domain.write(ctx); err != nil {
							t.Errorf("%s: %v", domain.name, err)
							return
						}
					}
				})
			}
		}
		group.Wait()
	}
	check := func(active []testDomain, want int) {
		t.Helper()
		for _, domain := range active {
			if err := domain.check(ctx, want); err != nil {
				t.Errorf("%s: %v", domain.name, err)
			}
		}
	}

	work(domains)
	check(domains, workers*rounds)

	var remaining []testDomain
	for _, domain := range domains {
		if domain.name != "temporary" {
			remaining = append(remaining, domain)
			continue
		}
		if err := domain.storage.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := domain.storage.DB(ctx); err == nil {
			t.Fatal("closed domain still returned a database")
		}
	}
	work(remaining)
	check(remaining, 2*workers*rounds)
}

func (domain testDomain) write(ctx context.Context) error {
	db, err := domain.storage.DB(ctx)
	if err != nil {
		return err
	}
	if err = db.Create(&domainRecord{Domain: domain.name}).Error; err != nil {
		return err
	}
	if err = db.Model(&domainCounter{}).Where("id = 1").Update("value", gorm.Expr("value + 1")).Error; err != nil {
		return err
	}
	redis, err := domain.storage.Redis()
	if err != nil {
		return err
	}
	_, err = redis.Incr(ctx, "counter")
	return err
}

func (domain testDomain) check(ctx context.Context, want int) error {
	db, err := domain.storage.DB(ctx)
	if err != nil {
		return err
	}
	var own, foreign int64
	var counter domainCounter
	if err = db.Model(&domainRecord{}).Where("domain = ?", domain.name).Count(&own).Error; err != nil {
		return err
	}
	if err = db.Model(&domainRecord{}).Where("domain <> ?", domain.name).Count(&foreign).Error; err != nil {
		return err
	}
	if err = db.First(&counter, 1).Error; err != nil {
		return err
	}
	redis, err := domain.storage.Redis()
	if err != nil {
		return err
	}
	cached, err := redis.GetContext(ctx, "counter")
	if err != nil {
		return err
	}
	if own != int64(want) || foreign != 0 || counter.Value != want || cached != fmt.Sprint(want) {
		return fmt.Errorf("own=%d foreign=%d counter=%d redis=%s, want %d", own, foreign, counter.Value, cached, want)
	}
	return nil
}

func testMysqlDomains(t *testing.T) map[string]*XJBStorageConfigMysql {
	t.Helper()
	dsn := os.Getenv(testMysqlDSNEnv)
	if dsn == "" {
		return nil
	}
	parsed, err := sqldriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal("cannot parse " + testMysqlDSNEnv)
	}
	host, portText, err := net.SplitHostPort(parsed.Addr)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	base := xjb_orm_mysql.XJBORMMysqlConfig{DBUser: parsed.User, DBPwd: parsed.Passwd, DBName: parsed.DBName, DBHost: host, DBPort: port, ConnMaxOpen: 8}
	admin, err := xjb_orm_mysql.New(base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	domains := map[string]*XJBStorageConfigMysql{}
	for _, name := range []string{"billing", "report"} {
		cfg := base
		cfg.DBName = "xjb_storage_test_" + name
		if err = admin.MysqlDB.Exec("CREATE DATABASE " + cfg.DBName).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = admin.MysqlDB.Exec("DROP DATABASE " + cfg.DBName).Error })
		domains[name] = &XJBStorageConfigMysql{XJBORMMysqlConfig: cfg}
	}
	return domains
}
