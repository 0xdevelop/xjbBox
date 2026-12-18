// Package xjb_orm_postgres 提供 PostgreSQL 默认单例与独立实例，业务操作使用 PostgresDB。
package xjb_orm_postgres

import (
	"fmt"
	"sync"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type XJBORMPostgres struct {
	PostgresDB    *gorm.DB
	PostgresError error
	mux           sync.Mutex
}

var (
	postgresOnce     sync.Once
	postgresInstance *XJBORMPostgres
)

// Instance 返回默认单例句柄。
func Instance() *XJBORMPostgres {
	postgresOnce.Do(func() {
		postgresInstance = &XJBORMPostgres{}
	})
	return postgresInstance
}

// New 创建独立连接池；参数非法或首次连接失败时返回错误。
func New(cfg XJBORMPostgresConfig) (*XJBORMPostgres, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	db, err := openPostgresDB(&cfg)
	if err != nil {
		return nil, err
	}
	return &XJBORMPostgres{PostgresDB: db}, nil
}

func openPostgresDB(cfg *XJBORMPostgresConfig) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(buildPostgresDSN(cfg)), &gorm.Config{
		Logger:  logger.Default.LogMode(logger.Silent),
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	maxOpen, maxIdle, idleTime := cfg.poolParams()
	sqlDB.SetMaxOpenConns(maxOpen)
	sqlDB.SetMaxIdleConns(maxIdle)
	sqlDB.SetConnMaxIdleTime(idleTime)
	sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	return db, nil
}

// OpenWithConfig 打开当前句柄；已打开时拒绝替换连接池。
func (gtPostgres *XJBORMPostgres) OpenWithConfig(cfg XJBORMPostgresConfig) error {
	gtPostgres.mux.Lock()
	defer gtPostgres.mux.Unlock()

	if err := cfg.validate(); err != nil {
		gtPostgres.PostgresError = err
		return err
	}
	if gtPostgres.PostgresDB != nil {
		err := fmt.Errorf("xjb_orm_postgres: instance already opened, close it before reopen")
		gtPostgres.PostgresError = err
		return err
	}
	db, err := openPostgresDB(&cfg)
	gtPostgres.PostgresDB, gtPostgres.PostgresError = db, err
	return err
}

// Close 关闭连接池；调用前须停止使用公开句柄，重复关闭返回 nil。
func (gtPostgres *XJBORMPostgres) Close() error {
	gtPostgres.mux.Lock()
	defer gtPostgres.mux.Unlock()

	if gtPostgres.PostgresDB == nil {
		return nil
	}
	sqlDB, err := gtPostgres.PostgresDB.DB()
	if err != nil {
		return err
	}
	if err := sqlDB.Close(); err != nil {
		return err
	}
	gtPostgres.PostgresDB = nil
	return nil
}
