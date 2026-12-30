// Package xjb_api_database 保存调用方交给 SDK 的数据库句柄。
// API 包通过这里取 *gorm.DB，不打开连接，也不选择数据库驱动。
package xjb_api_database

import (
	"context"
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
