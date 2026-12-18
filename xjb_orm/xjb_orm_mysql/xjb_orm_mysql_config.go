package xjb_orm_mysql

import (
	"fmt"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_config"
	sqldriver "github.com/go-sql-driver/mysql"
)

// 空闲连接的默认保留数量和回收时间。
const (
	defaultMysqlConnMaxIdle     = 2
	defaultMysqlConnMaxIdleTime = time.Minute
)

// XJBORMMysqlConfig 一个 mysql 数据源的连接身份与连接池参数。
// 连接身份字段(DBUser/DBName/DBHost/DBPort)无默认值，零值直接报错——公用层不兜底 localhost/3306。
// ConnMaxOpen 零值不限制连接总数；ConnMaxLifetime 零值不限制连接存活时间。
type XJBORMMysqlConfig struct {
	DBUser          string
	DBPwd           string // 允许为空，对应无密码账号
	DBName          string
	DBHost          string
	DBPort          int
	DBTimeZone      xjb_orm_config.XJBORMTimeZone
	ConnMaxOpen     int
	ConnMaxIdle     int
	ConnMaxIdleTime time.Duration
	ConnMaxLifetime time.Duration
}

// validate 参数校验；ConnMaxIdle > ConnMaxOpen 时 database/sql 会静默把 idle 压到 open，
// 这里改为直接拒绝，避免配置写错却查不出来。
func (cfg *XJBORMMysqlConfig) validate() error {
	if cfg.DBUser == "" {
		return fmt.Errorf("xjb_orm_mysql: DBUser is required")
	}
	if cfg.DBName == "" {
		return fmt.Errorf("xjb_orm_mysql: DBName is required")
	}
	if cfg.DBHost == "" {
		return fmt.Errorf("xjb_orm_mysql: DBHost is required")
	}
	if cfg.DBPort <= 0 || cfg.DBPort > 65535 {
		return fmt.Errorf("xjb_orm_mysql: DBPort must be in 1-65535, got %d", cfg.DBPort)
	}
	if cfg.ConnMaxOpen < 0 {
		return fmt.Errorf("xjb_orm_mysql: ConnMaxOpen must be >= 0, got %d", cfg.ConnMaxOpen)
	}
	if cfg.ConnMaxIdle < 0 {
		return fmt.Errorf("xjb_orm_mysql: ConnMaxIdle must be >= 0, got %d", cfg.ConnMaxIdle)
	}
	if cfg.ConnMaxIdleTime < 0 {
		return fmt.Errorf("xjb_orm_mysql: ConnMaxIdleTime must be >= 0, got %s", cfg.ConnMaxIdleTime)
	}
	if cfg.ConnMaxLifetime < 0 {
		return fmt.Errorf("xjb_orm_mysql: ConnMaxLifetime must be >= 0, got %s", cfg.ConnMaxLifetime)
	}
	if cfg.ConnMaxOpen > 0 && cfg.ConnMaxIdle > cfg.ConnMaxOpen {
		return fmt.Errorf("xjb_orm_mysql: ConnMaxIdle(%d) must be <= ConnMaxOpen(%d)", cfg.ConnMaxIdle, cfg.ConnMaxOpen)
	}
	return nil
}

// poolParams 返回补齐默认值后的池参数
func (cfg *XJBORMMysqlConfig) poolParams() (maxOpen int, maxIdle int, idleTime time.Duration) {
	maxOpen, maxIdle, idleTime = cfg.ConnMaxOpen, cfg.ConnMaxIdle, cfg.ConnMaxIdleTime
	if maxIdle == 0 {
		maxIdle = defaultMysqlConnMaxIdle
		if maxOpen > 0 && maxIdle > maxOpen {
			maxIdle = maxOpen
		}
	}
	if idleTime == 0 {
		idleTime = defaultMysqlConnMaxIdleTime
	}
	return maxOpen, maxIdle, idleTime
}

// mysqlTimeZoneLocation XJBORMTimeZone 到 *time.Location 的映射。
// XJBORMTimeZone.String() 产出的是 DSN 转义形式(Asia%2FShanghai)，不能直接喂 time.LoadLocation。
// 宿主缺 tzdata 时返回 error，不静默退回 UTC——时区错位比连不上更难查。
func mysqlTimeZoneLocation(timeZone xjb_orm_config.XJBORMTimeZone) (*time.Location, error) {
	switch timeZone {
	case xjb_orm_config.XJBORMTimeZoneShangHai:
		return time.LoadLocation("Asia/Shanghai")
	default:
		return time.UTC, nil
	}
}

// buildMysqlDSN 由 driver 自己的 Config.FormatDSN 生成 DSN。
// 密码含 @ : / 等字符不需要转义——driver 的 ParseDSN 按「最后一个 @」「最后一个 /」切分,
// 用 Config 是为了参数编码归 driver 管:loc 由 Loc 字段带 URL 转义写出,
// 不依赖 XJBORMTimeZone.String() 里那份手写的 %2F。
func buildMysqlDSN(cfg *XJBORMMysqlConfig, loc *time.Location) string {
	dsnCfg := sqldriver.NewConfig()
	dsnCfg.User = cfg.DBUser
	dsnCfg.Passwd = cfg.DBPwd
	dsnCfg.Net = "tcp"
	dsnCfg.Addr = fmt.Sprintf("%s:%d", cfg.DBHost, cfg.DBPort)
	dsnCfg.DBName = cfg.DBName
	dsnCfg.ParseTime = true
	dsnCfg.Loc = loc
	return dsnCfg.FormatDSN()
}
