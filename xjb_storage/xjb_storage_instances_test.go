package xjb_storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_mysql"
	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_sqlite"
	"github.com/0xdevelop/xjbBox/xjb_redis"
	"github.com/alicebob/miniredis/v2"
	sqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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

// 每个功能域一个实例：表名全部相同，同时读写也不能互相看到；关掉其中一个，其他照常工作。
// 整个程序共用一个 Redis prefix，各功能域用键名区分，也可以共同累加同一个键。
func TestDomainsWithTheirOwnInstanceDoNotConflict(t *testing.T) {
	const workers, rounds = 8, 25
	server := miniredis.RunT(t)
	directory := t.TempDir()
	redis := &XJBStorageConfigRedis{Enabled: true, Prefix: "app", RedisConfig: xjb_redis.RedisConfig{Addr: server.Addr()}}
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
		add(name, XJBStorageDBTypeSqlite, XJBStorageConfig{Sqlite: sqliteConfig(filepath.Join(directory, name+".db")), Redis: redis})
	}
	for name, cfg := range testMysqlDomains(t) {
		add(name, XJBStorageDBTypeMysql, XJBStorageConfig{Mysql: cfg, Redis: redis})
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
	want := fmt.Sprint(workers * rounds * (len(domains) + len(remaining)))
	if total, err := server.Get("app:total"); err != nil || total != want {
		t.Fatalf("shared counter = %s %v, want %s", total, err, want)
	}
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
	if _, err = redis.Incr(ctx, domain.name+":counter"); err != nil {
		return err
	}
	_, err = redis.Incr(ctx, "total")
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
	cached, err := redis.GetContext(ctx, domain.name+":counter")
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

func openSame(t *testing.T, dbType XJBStorageDBType, cfg XJBStorageConfig, count int) []*XJBStorage {
	t.Helper()
	storages := make([]*XJBStorage, count)
	var group sync.WaitGroup
	for index := range storages {
		group.Go(func() {
			storage, err := New(dbType, cfg)
			if err != nil {
				t.Error(err)
				return
			}
			storages[index] = storage
		})
	}
	group.Wait()
	if t.Failed() {
		t.FailNow()
	}
	t.Cleanup(func() {
		for _, storage := range storages {
			_ = storage.Close()
		}
	})
	return storages
}

func sqlPool(t *testing.T, storage *XJBStorage) *sql.DB {
	t.Helper()
	db, err := storage.DB(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

// 多个实例从不同协程对同一行先读后写，一次都不能失败或丢失。
func updateSameRow(t *testing.T, storages []*XJBStorage, workers int, rounds int) {
	t.Helper()
	ctx := context.Background()
	db, err := storages[0].DB(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&domainCounter{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Save(&domainCounter{ID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for worker := range workers {
		group.Go(func() {
			for range rounds {
				own, err := storages[worker%len(storages)].DB(ctx)
				if err == nil {
					err = own.Transaction(func(tx *gorm.DB) error {
						var counter domainCounter
						if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&counter, 1).Error; err != nil {
							return err
						}
						return tx.Model(&counter).Update("value", counter.Value+1).Error
					})
				}
				if err != nil {
					t.Errorf("update: %v", err)
					return
				}
			}
		})
	}
	group.Wait()
	var counter domainCounter
	if err = db.First(&counter, 1).Error; err != nil || counter.Value != workers*rounds {
		t.Fatalf("counter = %d %v, want %d", counter.Value, err, workers*rounds)
	}
}

// 连接池属于数据库：同一个库的多个实例共用一个池，最后一个关闭时才断开；各实例注册的回调互不影响。
func TestInstancesOfTheSameDatabaseShareOnePool(t *testing.T) {
	storages := openSame(t, XJBStorageDBTypeSqlite, XJBStorageConfig{Sqlite: sqliteConfig(filepath.Join(t.TempDir(), "same.db"))}, 4)
	pool := sqlPool(t, storages[0])
	for _, storage := range storages[1:] {
		if sqlPool(t, storage) != pool {
			t.Fatal("instances of the same database opened separate pools")
		}
	}
	updateSameRow(t, storages, 100, 5)

	first, _ := storages[0].DB(context.Background())
	second, _ := storages[1].DB(context.Background())
	calls := 0
	if err := first.Callback().Query().Before("gorm:query").Register("domain:count", func(*gorm.DB) { calls++ }); err != nil {
		t.Fatal(err)
	}
	second.First(&domainCounter{}, 1)
	if calls != 0 {
		t.Fatal("a callback of one instance ran for another")
	}
	if first.First(&domainCounter{}, 1); calls != 1 {
		t.Fatalf("own callback ran %d times", calls)
	}

	for index, storage := range storages {
		if err := pool.Ping(); err != nil {
			t.Fatalf("pool closed while %d instances still use it: %v", len(storages)-index, err)
		}
		if err := storage.Close(); err != nil {
			t.Fatal(err)
		}
		if err := storage.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := pool.Ping(); err == nil {
		t.Fatal("pool stayed open after the last instance closed")
	}
}

// 功能域随时打开关闭，不能关掉别人正在用的池。
func TestSharedPoolSurvivesConcurrentOpenAndClose(t *testing.T) {
	cfg := XJBStorageConfig{Sqlite: sqliteConfig(filepath.Join(t.TempDir(), "same.db"))}
	var group sync.WaitGroup
	for range 16 {
		group.Go(func() {
			for range 20 {
				storage, err := New(XJBStorageDBTypeSqlite, cfg)
				if err != nil {
					t.Errorf("open: %v", err)
					return
				}
				db, err := storage.DB(context.Background())
				if err == nil {
					err = db.Exec("SELECT 1").Error
				}
				if err = errors.Join(err, storage.Close()); err != nil {
					t.Errorf("use: %v", err)
					return
				}
			}
		})
	}
	group.Wait()
	sharedPoolsMutex.Lock()
	defer sharedPoolsMutex.Unlock()
	for key := range sharedPools {
		if engine, ok := key.(xjb_orm_sqlite.XJBORMSqliteConfig); ok && strings.HasPrefix(engine.DBFilePath, cfg.Sqlite.Path) {
			t.Fatal("a pool without users was kept")
		}
	}
}

// 私有内存库每次打开都是新库，配置相同也不能共用。
func TestPrivateMemoryDatabasesStaySeparate(t *testing.T) {
	storages := openSame(t, XJBStorageDBTypeSqlite, XJBStorageConfig{Sqlite: sqliteConfig(":memory:")}, 2)
	writeNote(t, storages[0], "only here")
	db, _ := storages[1].DB(context.Background())
	if db.Migrator().HasTable(&note{}) {
		t.Fatal("private memory databases were shared")
	}
}

// 连接数上限对同一个库的所有实例合计生效，以 MySQL 服务端看到的为准。
func TestMysqlConnectionLimitCoversAllInstances(t *testing.T) {
	cfg, ok := testMysqlDomains(t)["billing"]
	if !ok {
		t.Skip(testMysqlDSNEnv + " is not set")
	}
	storages := openSame(t, XJBStorageDBTypeMysql, XJBStorageConfig{Mysql: cfg}, 4)
	updateSameRow(t, storages, 40, 10)
	db, _ := storages[0].DB(context.Background())
	var connections int
	if err := db.Raw("SELECT COUNT(*) FROM information_schema.processlist WHERE db = ?", cfg.DBName).Scan(&connections).Error; err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	peak := make([]int, 40)
	for index := range peak {
		group.Go(func() {
			own, _ := storages[index%len(storages)].DB(context.Background())
			own.Raw("SELECT COUNT(*) + 0 * SLEEP(0.05) FROM information_schema.processlist WHERE db = ?", cfg.DBName).Scan(&peak[index])
		})
	}
	group.Wait()
	if highest := slices.Max(append(peak, connections)); highest < 2 || highest > cfg.ConnMaxOpen {
		t.Fatalf("server saw %d connections, limit is %d", highest, cfg.ConnMaxOpen)
	}
}

func TestSqliteDefaultsKeepExplicitChoices(t *testing.T) {
	for dsn, want := range map[string]string{
		"app.db":                 "app.db?_journal_mode=WAL&_synchronous=FULL&_txlock=immediate",
		"app.db?_busy_timeout=9": "app.db?_busy_timeout=9&_journal_mode=WAL&_synchronous=FULL&_txlock=immediate",
		"app.db?_journal=DELETE&_sync=OFF&_txlock=deferred": "app.db?_journal=DELETE&_sync=OFF&_txlock=deferred",
		"file:app.db?mode=ro":                               "file:app.db?mode=ro",
	} {
		if got := sqliteDSN(dsn); got != want {
			t.Errorf("%s = %s, want %s", dsn, got, want)
		}
	}
	storage := openSame(t, XJBStorageDBTypeSqlite, XJBStorageConfig{Sqlite: sqliteConfig(filepath.Join(t.TempDir(), "mode.db"))}, 1)[0]
	db, _ := storage.DB(context.Background())
	var journal string
	var synchronous int
	db.Raw("PRAGMA journal_mode").Scan(&journal)
	db.Raw("PRAGMA synchronous").Scan(&synchronous)
	if journal != "wal" || synchronous != 2 {
		t.Fatalf("journal=%s synchronous=%d", journal, synchronous)
	}
}

// 已有的库文件直接改用新的日志模式，数据还在；关闭后只剩一个库文件，可以照旧整份拷走。
func TestExistingSqliteFileIsUpgradedInPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := xjb_orm_sqlite.New(xjb_orm_sqlite.XJBORMSqliteConfig{DBFilePath: path})
	if err != nil {
		t.Fatal(err)
	}
	if err = errors.Join(old.SqliteDB.AutoMigrate(&note{}), old.SqliteDB.Create(&note{Text: "old"}).Error, old.Close()); err != nil {
		t.Fatal(err)
	}
	storage, err := New(XJBStorageDBTypeSqlite, XJBStorageConfig{Sqlite: sqliteConfig(path)})
	if err != nil {
		t.Fatal(err)
	}
	writeNote(t, storage, "new")
	if got := readNotes(t, storage); got != "old,new" {
		t.Fatalf("notes = %s", got)
	}
	if err = storage.Close(); err != nil {
		t.Fatal(err)
	}
	if files, _ := filepath.Glob(path + "*"); len(files) != 1 {
		t.Fatalf("files after close = %v", files)
	}
}
