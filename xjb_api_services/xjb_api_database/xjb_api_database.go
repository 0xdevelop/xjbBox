// Package xjb_api_database 保存调用方交给 SDK 的数据库句柄。
// API 包通过这里取 *gorm.DB，不打开连接，也不选择数据库驱动。
package xjb_api_database

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_write_queue"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
	configCopy.DisableNestedTransaction = false
	session := db.Session(&gorm.Session{NewDB: true})
	session.Config = &configCopy
	if db.Dialector.Name() == "sqlite" {
		pool, err := xjb_orm_write_queue.Of(db)
		if err != nil {
			return err
		}
		configCopy.ConnPool = pool
		session.Statement = &gorm.Statement{DB: session, ConnPool: pool, Context: context.Background(), Clauses: map[string]clause.Clause{}}
	}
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
// API 包里先读后写的事务都要用它，不直接用 db.Transaction。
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
