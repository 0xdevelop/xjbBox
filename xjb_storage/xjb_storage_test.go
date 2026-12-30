package xjb_storage

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_mysql"
	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_sqlite"
	"github.com/0xdevelop/xjbBox/xjb_redis"
	"github.com/alicebob/miniredis/v2"
)

type note struct {
	ID   uint
	Text string
}

func sqliteConfig(path string) *XJBStorageConfigSqlite {
	return &XJBStorageConfigSqlite{Path: path}
}

func writeNote(t *testing.T, storage *XJBStorage, text string) {
	t.Helper()
	db, err := storage.DB(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&note{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&note{Text: text}).Error; err != nil {
		t.Fatal(err)
	}
}

func readNotes(t *testing.T, storage *XJBStorage) string {
	t.Helper()
	db, err := storage.DB(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	if err = db.Model(&note{}).Order("id").Pluck("text", &texts).Error; err != nil {
		t.Fatal(err)
	}
	return strings.Join(texts, ",")
}

// 初始化时传入的类型决定用哪个库，其他只配置未启用的不会去连接。
func TestDBTypeSelectsTheDatabase(t *testing.T) {
	cfg := XJBStorageConfig{
		Primary: XJBStorageDBTypeMysql, // 传入的类型优先于配置
		Sqlite:  sqliteConfig(filepath.Join(t.TempDir(), "nested", "dir", "app.db")),
		Mysql: &XJBStorageConfigMysql{DBAddress: "127.0.0.1", XJBORMMysqlConfig: xjb_orm_mysql.XJBORMMysqlConfig{
			DBName: "app", DBUser: "app", DBPort: 1,
		}},
	}
	storage, err := New(XJBStorageDBTypeSqlite, cfg)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = storage.Close() })
	if storage.DBType() != XJBStorageDBTypeSqlite {
		t.Fatalf("type = %s", storage.DBType())
	}
	writeNote(t, storage, "hello")
	if got := readNotes(t, storage); got != "hello" {
		t.Fatalf("notes = %s", got)
	}
	if _, err = storage.DBByType(context.Background(), XJBStorageDBTypeMysql); err == nil {
		t.Fatal("mysql handle returned although it was not enabled")
	}

	// 只换传入的枚举就切到 MySQL：这里端口不可用，必须明确报错，不能悄悄退回 SQLite。
	if _, err = New(XJBStorageDBTypeMysql, cfg); err == nil || !strings.Contains(err.Error(), "open mysql") {
		t.Fatalf("switching to an unreachable mysql returned %v", err)
	}
}

func TestInstancesAreIndependentAndReopenable(t *testing.T) {
	directory := t.TempDir()
	first, err := New(XJBStorageDBTypeSqlite, XJBStorageConfig{Sqlite: sqliteConfig(filepath.Join(directory, "a.db"))})
	if err != nil {
		t.Fatal(err)
	}
	second, err := New(XJBStorageDBTypeSqlite, XJBStorageConfig{Sqlite: sqliteConfig(filepath.Join(directory, "b.db"))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	writeNote(t, first, "a")
	writeNote(t, second, "b")

	if err = first.OpenWithConfig(XJBStorageDBTypeSqlite, XJBStorageConfig{Sqlite: sqliteConfig(filepath.Join(directory, "c.db"))}); err == nil {
		t.Fatal("an open storage was replaced")
	}
	if got := readNotes(t, first); got != "a" {
		t.Fatalf("rejected reopen changed the open database: %s", got)
	}
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	if err = first.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if _, err = first.DB(context.Background()); err == nil {
		t.Fatal("closed storage still returned a database")
	}
	if got := readNotes(t, second); got != "b" {
		t.Fatalf("closing one instance affected another: %s", got)
	}
	if err = first.OpenWithConfig(XJBStorageDBTypeSqlite, XJBStorageConfig{Sqlite: sqliteConfig(filepath.Join(directory, "a.db"))}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	if got := readNotes(t, first); got != "a" {
		t.Fatalf("reopened notes = %s", got)
	}
}

func TestDefaultInstance(t *testing.T) {
	if _, err := Instance().DB(context.Background()); err == nil {
		t.Fatal("unopened default instance returned a database")
	}
	if err := Instance().OpenWithConfig(XJBStorageDBTypeSqlite, XJBStorageConfig{Sqlite: sqliteConfig("file::memory:?cache=shared")}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Instance().Close() })
	writeNote(t, Instance(), "default")
	if got := readNotes(t, Instance()); got != "default" {
		t.Fatalf("notes = %s", got)
	}
}

func TestConfigRejectsUnclearSelections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	enabledSqlite := &XJBStorageConfigSqlite{Enabled: true, Path: path}
	enabledMysql := &XJBStorageConfigMysql{Enabled: true}
	for name, test := range map[string]struct {
		cfg  XJBStorageConfig
		want string
	}{
		"nothing enabled":          {XJBStorageConfig{Sqlite: sqliteConfig(path)}, "no database is enabled"},
		"unknown engine":           {XJBStorageConfig{Primary: 99}, "invalid database type"},
		"primary not configured":   {XJBStorageConfig{Primary: XJBStorageDBTypeMysql, Sqlite: enabledSqlite}, "storage_mysql is not configured"},
		"two engines, no primary":  {XJBStorageConfig{Sqlite: enabledSqlite, Mysql: enabledMysql}, "primary is required"},
		"redis only as a cache":    {XJBStorageConfig{Redis: &XJBStorageConfigRedis{Enabled: true}}, "no database is enabled"},
		"conflicting sqlite paths": {XJBStorageConfig{Sqlite: &XJBStorageConfigSqlite{Enabled: true, Path: path, XJBORMSqliteConfig: xjb_orm_sqlite.XJBORMSqliteConfig{DBFilePath: "other.db"}}}, "storage_sqlite.path conflicts"},
	} {
		t.Run(name, func(t *testing.T) {
			storage, err := New(XJBStorageDBTypeUnknown, test.cfg)
			if err == nil {
				_ = storage.Close()
				t.Fatal("unclear config was accepted")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

// 密码写了两份且不一致时要报错，但错误里不能出现密码。
func TestConflictErrorsDoNotRevealPasswords(t *testing.T) {
	_, err := New(XJBStorageDBTypeUnknown, XJBStorageConfig{Redis: &XJBStorageConfigRedis{
		Enabled: true, Database: true, Password: "secret-one",
		RedisConfig: xjb_redis.RedisConfig{Addr: "127.0.0.1:1", Pwd: "secret-two"},
	}})
	if err == nil || strings.Contains(err.Error(), "secret-") {
		t.Fatalf("error = %v", err)
	}
}

// project_template_go 的 storage_cfg 键名可以原样沿用。
func TestTemplateConfigKeysAreAccepted(t *testing.T) {
	var cfg XJBStorageConfig
	if err := json.Unmarshal([]byte(`{
		"primary": "mysql",
		"storage_sqlite": {"enabled": true, "path": "./data/app.db"},
		"storage_mysql": {"enabled": true, "dbname": "app", "dbuser": "u", "dbpwd": "p", "dbaddress": "db.internal", "dbport": 3306},
		"storage_postgresql": {"enabled": true, "dbname": "app", "dbuser": "u", "dbpwd": "p", "dbaddress": "pg.internal", "dbport": 5432, "sslmode": "disable"},
		"storage_redis": {"enabled": true, "addr": "127.0.0.1:6379", "password": "p", "db_index": 3, "database": false}
	}`), &cfg); err != nil {
		t.Fatal(err)
	}
	resolved, err := cfg.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Primary != XJBStorageDBTypeMysql || resolved.Mysql.DBHost != "db.internal" || resolved.Mysql.DBPort != 3306 ||
		resolved.Sqlite.DBFilePath != "./data/app.db" ||
		resolved.Postgres.DBHost != "pg.internal" || resolved.Postgres.DBSSLMode != "disable" ||
		resolved.Redis.Pwd != "p" || resolved.Redis.SocketBuck != 3 {
		t.Fatalf("resolved = %+v %+v %+v %+v", resolved.Mysql, resolved.Sqlite, resolved.Postgres, resolved.Redis)
	}
	if cfg.Mysql.DBHost != "" {
		t.Fatal("Resolve changed the host's config")
	}
	if encoded, err := json.Marshal(cfg.Primary); err != nil || string(encoded) != `"mysql"` {
		t.Fatalf("encoded type = %s %v", encoded, err)
	}
	if err = json.Unmarshal([]byte(`{"primary": "oracle"}`), &cfg); err == nil || !strings.Contains(err.Error(), "oracle") {
		t.Fatalf("misspelled database type returned %v", err)
	}
}

func TestRedisCanBeTheOnlyDatabase(t *testing.T) {
	server := miniredis.RunT(t)
	cfg := XJBStorageConfig{Redis: &XJBStorageConfigRedis{Enabled: true, Database: true, RedisConfig: xjb_redis.RedisConfig{Addr: server.Addr()}}}
	storage, err := New(XJBStorageDBTypeUnknown, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storage.Close() })
	redis, err := storage.RedisDatabase()
	if err != nil {
		t.Fatal(err)
	}
	if err = redis.Set("key", "value"); err != nil {
		t.Fatal(err)
	}
	if _, err = storage.DB(context.Background()); err == nil {
		t.Fatal("relational database returned although none is enabled")
	}

	cfg.Redis.Database = false
	cfg.Sqlite = sqliteConfig(filepath.Join(t.TempDir(), "app.db"))
	cached, err := New(XJBStorageDBTypeSqlite, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cached.Close() })
	if _, err = cached.Redis(); err != nil {
		t.Fatal(err)
	}
	if _, err = cached.RedisDatabase(); err == nil {
		t.Fatal("cache-only redis was returned as a database")
	}
}
