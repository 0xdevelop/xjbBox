/*
Package xjb_orm_sqlite en: sqlite handle, zh-cn: sqlite 封装处理

默认单例 + 多实例并存(对齐 xjb_orm_mysql / xjb_redis 模式):
  - 单例:Instance() 取默认句柄,OpenSqlite / OpenWithConfig 打开连接
  - 多实例:New 创建独立句柄(独立 gorm.DB / 独立连接池),方法集与单例完全一致,
    用于一个进程同时接多个 sqlite 库文件

写入在进程内先来先得地排队，见 xjb_orm_write_queue。
*/
package xjb_orm_sqlite

import (
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_write_queue"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type XJBORMSqlite struct {
	SqliteDB    *gorm.DB
	SqliteError error
	mux         sync.RWMutex
}

var (
	gtSqliteOnce   sync.Once
	sqliteInstance *XJBORMSqlite
)

// Instance 默认单例句柄
func Instance() *XJBORMSqlite {
	gtSqliteOnce.Do(func() {
		sqliteInstance = &XJBORMSqlite{}
	})
	return sqliteInstance
}

// New 创建独立 sqlite 实例:独立 gorm.DB、独立连接池,与 Instance() 默认单例互不影响。
// error 既包含参数校验失败,也包含首次打开库文件失败(gorm.Open 内部默认带 Ping)。
func New(cfg XJBORMSqliteConfig) (*XJBORMSqlite, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	db, err := openSqliteDB(&cfg)
	if err != nil {
		return nil, err
	}
	return &XJBORMSqlite{SqliteDB: db}, nil
}

// openSqliteDB 打开库文件 + 连接池配置,New 与 OpenSqlite / OpenWithConfig 共用这一条路径
func openSqliteDB(cfg *XJBORMSqliteConfig) (*gorm.DB, error) {
	sqlDB, err := sql.Open(sqlite.DriverName, cfg.DBFilePath)
	if err != nil {
		return nil, err
	}
	db, err := gorm.Open(sqlite.New(sqlite.Config{
		DSN:  cfg.DBFilePath,
		Conn: xjb_orm_write_queue.New(sqlDB, cfg.busyTimeout()),
	}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, errors.Join(err, sqlDB.Close())
	}
	maxOpen, maxIdle, idleTime := cfg.poolParams()
	sqlDB.SetMaxOpenConns(maxOpen)
	sqlDB.SetMaxIdleConns(maxIdle)
	if idleTime > 0 {
		sqlDB.SetConnMaxIdleTime(idleTime)
	}
	return db, nil
}

// OpenWithConfig 用配置打开当前句柄的连接(默认单例走 Instance().OpenWithConfig(cfg))。
// 句柄已打开时直接返回 error:替换句柄会让已持有 SqliteDB 的调用方指向旧池,旧池又无人关闭。
func (gtSqlite *XJBORMSqlite) OpenWithConfig(cfg XJBORMSqliteConfig) error {
	gtSqlite.mux.Lock()
	defer gtSqlite.mux.Unlock()

	if err := cfg.validate(); err != nil {
		gtSqlite.SqliteError = err
		return err
	}

	if gtSqlite.SqliteDB != nil {
		err := fmt.Errorf("xjb_orm_sqlite: instance already opened, close it before reopen")
		gtSqlite.SqliteError = err
		return err
	}

	db, err := openSqliteDB(&cfg)
	gtSqlite.SqliteDB, gtSqlite.SqliteError = db, err
	return err
}

// OpenSqlite 使用默认连接池配置打开当前句柄的库文件。
func (gtSqlite *XJBORMSqlite) OpenSqlite(sqlitePath string) {
	if err := gtSqlite.OpenWithConfig(XJBORMSqliteConfig{DBFilePath: sqlitePath}); err != nil {
		println("连接数据库失败==", err.Error())
	}
}

// Close 关闭连接池；调用前须停止使用公开句柄，重复关闭返回 nil。
func (gtSqlite *XJBORMSqlite) Close() error {
	gtSqlite.mux.Lock()
	defer gtSqlite.mux.Unlock()

	if gtSqlite.SqliteDB == nil {
		return nil
	}
	sqlDB, err := gtSqlite.SqliteDB.DB()
	if err != nil {
		return err
	}
	if err := sqlDB.Close(); err != nil {
		return err
	}
	gtSqlite.SqliteDB = nil
	return nil
}

// sqliteDB 返回当前 GORM 句柄，不持锁执行 SQL。
func (gtSqlite *XJBORMSqlite) sqliteDB() (*gorm.DB, error) {
	gtSqlite.mux.RLock()
	defer gtSqlite.mux.RUnlock()

	if gtSqlite.SqliteDB == nil {
		return nil, fmt.Errorf("xjb_orm_sqlite: instance not opened")
	}
	return gtSqlite.SqliteDB, nil
}

// InsertData 按 dataModel 的非零字段查询，不存在时插入，已存在时把记录读回 dataModel。可并发调用。
func (gtSqlite *XJBORMSqlite) InsertData(dataModel interface{}) error {
	db, err := gtSqlite.sqliteDB()
	if err != nil {
		return err
	}

	result := db.Where(dataModel).Limit(1).Find(dataModel)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		if cuerr := db.Create(dataModel).Error; cuerr != nil {
			return cuerr
		}
	}
	return nil
}

// QueryData 按 dataModel 条件查询
func (gtSqlite *XJBORMSqlite) QueryData(dataModel interface{}, conditions ...interface{}) error {
	db, err := gtSqlite.sqliteDB()
	if err != nil {
		return err
	}
	return db.Where(dataModel, conditions...).Find(dataModel).Error
}
