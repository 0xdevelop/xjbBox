/*
Package xjb_storage 统一存储：初始化时传入数据库类型，业务代码只认 DB(ctx)，换库不改代码。

默认单例 + 多实例并存（对齐 xjb_orm_xxx）：
  - 单例：Instance() 取默认句柄，OpenWithConfig 打开
  - 多实例：New 创建独立句柄，数量不限，各有主库类型和 GORM 句柄，由创建方负责 Close

连接池属于数据库，不属于实例：配置相同的实例共用一个连接池，连接数上限对它们合计生效，
最后一个实例 Close 时才真正断开。需要单独的连接池时，给出不同的连接池参数即可。
一个程序有多个功能域时各建一个实例，关闭或换库只影响自己；连不同的库，同名表也不冲突。

在一个事务里只用这个事务的句柄。再用别的实例访问同一个库，会等待自己占着的锁或连接。

MySQL、SQLite、PostgreSQL 和 Redis 可以同时打开，传入的类型决定 DB(ctx) 返回哪一个。
*/
package xjb_storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_mysql"
	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_postgres"
	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_sqlite"
	"github.com/0xdevelop/xjbBox/xjb_redis"
	"github.com/0xdevelop/xjbBox/xjb_storage/xjb_storage_config"
	"gorm.io/gorm"
)

// 只引用本包即可完成配置。
type (
	XJBStorageDBType         = xjb_storage_config.XJBStorageDBType
	XJBStorageConfig         = xjb_storage_config.XJBStorageConfig
	XJBStorageConfigMysql    = xjb_storage_config.XJBStorageConfigMysql
	XJBStorageConfigSqlite   = xjb_storage_config.XJBStorageConfigSqlite
	XJBStorageConfigPostgres = xjb_storage_config.XJBStorageConfigPostgres
	XJBStorageConfigRedis    = xjb_storage_config.XJBStorageConfigRedis
)

// 数据库类型枚举，初始化时传入。
const (
	XJBStorageDBTypeUnknown  = xjb_storage_config.XJBStorageDBTypeUnknown
	XJBStorageDBTypeMysql    = xjb_storage_config.XJBStorageDBTypeMysql
	XJBStorageDBTypeSqlite   = xjb_storage_config.XJBStorageDBTypeSqlite
	XJBStorageDBTypePostgres = xjb_storage_config.XJBStorageDBTypePostgres
)

// XJBStorage 持有一组已打开的存储。零值可用，打开前取库返回错误。
type XJBStorage struct {
	mux       sync.RWMutex
	opened    bool
	primary   XJBStorageDBType
	databases map[XJBStorageDBType]*gorm.DB
	redis     *xjb_redis.XJBRedis
	redisAsDB bool
	closers   []func() error
}

var defaultStorage = &XJBStorage{}

// Instance 返回默认单例。
func Instance() *XJBStorage {
	return defaultStorage
}

// New 打开一个独立实例。dbType 指定主库类型，传 XJBStorageDBTypeUnknown 时用配置里的 primary。
// 任一数据库打开失败时，已打开的连接会先关闭再返回错误。
func New(dbType XJBStorageDBType, cfg XJBStorageConfig) (*XJBStorage, error) {
	storage := &XJBStorage{}
	if err := storage.OpenWithConfig(dbType, cfg); err != nil {
		return nil, err
	}
	return storage, nil
}

// OpenWithConfig 打开当前句柄，参数同 New。已打开时返回错误，换库须先 Close：直接替换会让已取走的 DB 指向无人关闭的旧连接池。
func (storage *XJBStorage) OpenWithConfig(dbType XJBStorageDBType, cfg XJBStorageConfig) error {
	if dbType != XJBStorageDBTypeUnknown {
		cfg.Primary = dbType
	}
	resolved, err := cfg.Resolve()
	if err != nil {
		return err
	}
	storage.mux.Lock()
	defer storage.mux.Unlock()
	if storage.opened {
		return errors.New("xjb_storage: already opened, close it before reopening")
	}
	if err = storage.open(resolved); err != nil {
		return errors.Join(err, storage.close())
	}
	storage.opened = true
	return nil
}

func (storage *XJBStorage) open(cfg XJBStorageConfig) error {
	storage.primary = cfg.Primary
	storage.databases = map[XJBStorageDBType]*gorm.DB{}
	if cfg.Sqlite != nil {
		db, release, err := openSqlite(cfg.Sqlite.XJBORMSqliteConfig)
		if err != nil {
			return fmt.Errorf("xjb_storage: open sqlite: %w", err)
		}
		storage.add(XJBStorageDBTypeSqlite, db, release)
	}
	if cfg.Mysql != nil {
		engine := cfg.Mysql.XJBORMMysqlConfig
		db, release, err := openDatabase(engine, func() (*gorm.DB, func() error, error) {
			mysql, err := xjb_orm_mysql.New(engine)
			if err != nil {
				return nil, nil, err
			}
			return mysql.MysqlDB, mysql.Close, nil
		})
		if err != nil {
			return fmt.Errorf("xjb_storage: open mysql: %w", err)
		}
		storage.add(XJBStorageDBTypeMysql, db, release)
	}
	if cfg.Postgres != nil {
		engine := cfg.Postgres.XJBORMPostgresConfig
		db, release, err := openDatabase(engine, func() (*gorm.DB, func() error, error) {
			postgres, err := xjb_orm_postgres.New(engine)
			if err != nil {
				return nil, nil, err
			}
			return postgres.PostgresDB, postgres.Close, nil
		})
		if err != nil {
			return fmt.Errorf("xjb_storage: open postgresql: %w", err)
		}
		storage.add(XJBStorageDBTypePostgres, db, release)
	}
	if cfg.Redis != nil {
		type redisKey struct {
			config xjb_redis.RedisConfig
			prefix string
		}
		key := redisKey{cfg.Redis.RedisConfig, cfg.Redis.Prefix}
		redis, release, err := usePool(key, func() (*xjb_redis.XJBRedis, func() error, error) {
			redis, err := xjb_redis.New(key.config, key.prefix)
			if err != nil {
				return nil, nil, err
			}
			return redis, redis.Close, nil
		})
		if err != nil {
			return fmt.Errorf("xjb_storage: open redis: %w", err)
		}
		storage.redis = redis
		storage.redisAsDB = cfg.Redis.Database
		storage.closers = append(storage.closers, release)
	}
	return nil
}

func (storage *XJBStorage) add(dbType XJBStorageDBType, db *gorm.DB, closer func() error) {
	storage.databases[dbType] = db
	storage.closers = append(storage.closers, closer)
}

// Close 关闭全部连接，重复关闭返回 nil。调用前须停止使用已取走的句柄。关闭后可以换配置重新打开。
func (storage *XJBStorage) Close() error {
	storage.mux.Lock()
	defer storage.mux.Unlock()
	return storage.close()
}

func (storage *XJBStorage) close() error {
	var failures []error
	for _, closer := range storage.closers {
		failures = append(failures, closer())
	}
	storage.opened = false
	storage.primary = XJBStorageDBTypeUnknown
	storage.databases = nil
	storage.redis = nil
	storage.redisAsDB = false
	storage.closers = nil
	return errors.Join(failures...)
}

// DBType 返回当前主库类型。未打开或只用 Redis 时为 XJBStorageDBTypeUnknown。
func (storage *XJBStorage) DBType() XJBStorageDBType {
	storage.mux.RLock()
	defer storage.mux.RUnlock()
	return storage.primary
}

// DB 返回主库，业务代码统一用它。事务内只用事务句柄。
func (storage *XJBStorage) DB(ctx context.Context) (*gorm.DB, error) {
	storage.mux.RLock()
	defer storage.mux.RUnlock()
	return storage.database(ctx, storage.primary)
}

// DBByType 返回指定类型的数据库。只在同时打开多个关系库、确实要用某一个时使用。
func (storage *XJBStorage) DBByType(ctx context.Context, dbType XJBStorageDBType) (*gorm.DB, error) {
	storage.mux.RLock()
	defer storage.mux.RUnlock()
	return storage.database(ctx, dbType)
}

func (storage *XJBStorage) database(ctx context.Context, dbType XJBStorageDBType) (*gorm.DB, error) {
	if !storage.opened {
		return nil, errors.New("xjb_storage: not opened")
	}
	db, ok := storage.databases[dbType]
	if !ok {
		return nil, fmt.Errorf("xjb_storage: relational database %s is not enabled", dbType)
	}
	return db.WithContext(ctx), nil
}

// Redis 返回已启用的 Redis。连接在首次命令时建立。
func (storage *XJBStorage) Redis() (*xjb_redis.XJBRedis, error) {
	storage.mux.RLock()
	defer storage.mux.RUnlock()
	if storage.redis == nil {
		return nil, errors.New("xjb_storage: redis is not enabled")
	}
	return storage.redis, nil
}

// RedisDatabase 返回当作库使用的 Redis。database 没有打开时拒绝，避免把缓存误当成持久存储。
func (storage *XJBStorage) RedisDatabase() (*xjb_redis.XJBRedis, error) {
	storage.mux.RLock()
	defer storage.mux.RUnlock()
	if storage.redis == nil || !storage.redisAsDB {
		return nil, errors.New("xjb_storage: redis is not enabled as a database")
	}
	return storage.redis, nil
}

func openSqlite(engine xjb_orm_sqlite.XJBORMSqliteConfig) (*gorm.DB, func() error, error) {
	inMemory := sqliteInMemory(engine.DBFilePath)
	if !inMemory {
		path, _, _ := strings.Cut(engine.DBFilePath, "?")
		if err := os.MkdirAll(filepath.Dir(strings.TrimPrefix(path, "file:")), 0o755); err != nil {
			return nil, nil, err
		}
		engine.DBFilePath = sqliteWaitForLock(engine.DBFilePath)
	}
	var key interface{} = engine
	if inMemory {
		key = new(int) // 每次都不同，不与其他实例共用
	}
	return openDatabase(key, func() (*gorm.DB, func() error, error) {
		sqlite, err := xjb_orm_sqlite.New(engine)
		if err != nil {
			return nil, nil, err
		}
		return sqlite.SqliteDB, sqlite.Close, nil
	})
}
