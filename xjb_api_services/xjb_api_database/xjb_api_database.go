// Package xjb_api_database 保存调用方交给 SDK 的数据库句柄。
// API 包通过这里取 *gorm.DB，不打开连接，也不选择数据库驱动。
package xjb_api_database

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

var (
	databaseMutex sync.RWMutex
	currentDB     *gorm.DB
)

// Set 保存宿主已经打开的主库。db 为空时拒绝。
// 使用独立 Session，不改宿主句柄上的 NowFunc。
func Set(db *gorm.DB) error {
	if db == nil {
		return errors.New("api database is required")
	}
	databaseMutex.Lock()
	defer databaseMutex.Unlock()
	configCopy := *db.Config
	configCopy.NowFunc = func() time.Time { return time.Now().UTC() }
	// 注册流程依赖保存点隔离唯一键冲突，宿主关闭嵌套事务时这里仍需开启。
	configCopy.DisableNestedTransaction = false
	session := db.Session(&gorm.Session{NewDB: true})
	session.Config = &configCopy
	currentDB = session
	return nil
}

// Clear 丢掉当前数据库句柄。停止服务后调用，避免下一次启动误用旧句柄。
func Clear() {
	databaseMutex.Lock()
	defer databaseMutex.Unlock()
	currentDB = nil
}

// GormDB 返回宿主提供的主库，并带上本次调用的 context。未设置时返回错误。
func GormDB(ctx context.Context) (*gorm.DB, error) {
	databaseMutex.RLock()
	defer databaseMutex.RUnlock()
	if currentDB == nil {
		return nil, errors.New("api database is not configured")
	}
	return currentDB.WithContext(ctx), nil
}

// WriteTransaction 执行一个会写库的事务，允许先读后写。model 是事务要写的任意一张表。
//
// SQLite 的事务从读升级为写时，遇到其他写入会立刻报 database is locked，不等待；
// 所以先发一条不匹配任何行的删除，开头就排队拿到写锁。
// MySQL 缺省的可重复读会给不存在的行加间隙锁，并发插入互相死锁；读已提交没有间隙锁。
func WriteTransaction(db *gorm.DB, model interface{}, run func(tx *gorm.DB) error) error {
	if db.Dialector.Name() == "sqlite" {
		return db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Unscoped().Where("1 = 0").Delete(model).Error; err != nil {
				return err
			}
			return run(tx)
		})
	}
	return db.Transaction(run, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

// IsDuplicateKeyError 判断唯一键冲突。覆盖 GORM、MySQL、PostgreSQL 和 SQLite。
func IsDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var mysqlError *mysqlDriver.MySQLError
	if errors.As(err, &mysqlError) && mysqlError.Number == 1062 {
		return true
	}
	var pgError *pgconn.PgError
	if errors.As(err, &pgError) && pgError.Code == "23505" {
		return true
	}
	return strings.Contains(err.Error(), "UNIQUE constraint failed")
}
