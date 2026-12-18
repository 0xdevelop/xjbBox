package xjb_orm_postgres

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_config"
)

const (
	defaultPostgresConnMaxIdle     = 2
	defaultPostgresConnMaxIdleTime = time.Minute
	defaultPostgresTimeoutConnect  = 5 * time.Second
)

// XJBORMPostgresConfig 配置一个 PostgreSQL 数据源；连接身份与 DBSSLMode 必填。
type XJBORMPostgresConfig struct {
	DBUser          string
	DBPwd           string // 允许空密码。
	DBName          string
	DBHost          string
	DBPort          int
	DBSSLMode       string // disable、allow、prefer、require、verify-ca、verify-full。
	DBTimeZone      xjb_orm_config.XJBORMTimeZone
	ConnMaxOpen     int           // 零值不限制连接总数。
	ConnMaxIdle     int           // 零值为 2。
	ConnMaxIdleTime time.Duration // 零值为 1 分钟。
	ConnMaxLifetime time.Duration // 零值不限制连接存活时间。
	TimeoutConnect  time.Duration // 零值为 5 秒；驱动以整秒计，非整秒向上取整。
}

func (cfg *XJBORMPostgresConfig) validate() error {
	if strings.TrimSpace(cfg.DBUser) == "" {
		return fmt.Errorf("xjb_orm_postgres: DBUser is required")
	}
	if strings.TrimSpace(cfg.DBName) == "" {
		return fmt.Errorf("xjb_orm_postgres: DBName is required")
	}
	if strings.TrimSpace(cfg.DBHost) == "" {
		return fmt.Errorf("xjb_orm_postgres: DBHost is required")
	}
	if cfg.DBPort <= 0 || cfg.DBPort > 65535 {
		return fmt.Errorf("xjb_orm_postgres: DBPort must be in 1-65535")
	}
	switch cfg.DBSSLMode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	default:
		return fmt.Errorf("xjb_orm_postgres: DBSSLMode must be disable, allow, prefer, require, verify-ca or verify-full")
	}
	switch cfg.DBTimeZone {
	case xjb_orm_config.XJBORMTimeZoneUTC, xjb_orm_config.XJBORMTimeZoneShangHai:
	default:
		return fmt.Errorf("xjb_orm_postgres: unsupported DBTimeZone")
	}
	if cfg.ConnMaxOpen < 0 || cfg.ConnMaxIdle < 0 {
		return fmt.Errorf("xjb_orm_postgres: ConnMaxOpen and ConnMaxIdle must be >= 0")
	}
	if cfg.ConnMaxIdleTime < 0 || cfg.ConnMaxLifetime < 0 || cfg.TimeoutConnect < 0 {
		return fmt.Errorf("xjb_orm_postgres: ConnMaxIdleTime, ConnMaxLifetime and TimeoutConnect must be >= 0")
	}
	if cfg.TimeoutConnect > time.Duration(math.MaxInt64)/time.Second*time.Second {
		return fmt.Errorf("xjb_orm_postgres: TimeoutConnect exceeds driver timeout range")
	}
	if cfg.ConnMaxOpen > 0 && cfg.ConnMaxIdle > cfg.ConnMaxOpen {
		return fmt.Errorf("xjb_orm_postgres: ConnMaxIdle(%d) must be <= ConnMaxOpen(%d)", cfg.ConnMaxIdle, cfg.ConnMaxOpen)
	}
	return nil
}

func (cfg *XJBORMPostgresConfig) poolParams() (maxOpen int, maxIdle int, idleTime time.Duration) {
	maxOpen, maxIdle, idleTime = cfg.ConnMaxOpen, cfg.ConnMaxIdle, cfg.ConnMaxIdleTime
	if maxIdle == 0 {
		maxIdle = defaultPostgresConnMaxIdle
		if maxOpen > 0 && maxIdle > maxOpen {
			maxIdle = maxOpen
		}
	}
	if idleTime == 0 {
		idleTime = defaultPostgresConnMaxIdleTime
	}
	return maxOpen, maxIdle, idleTime
}

func buildPostgresDSN(cfg *XJBORMPostgresConfig) string {
	quote := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	timeZone := "UTC"
	if cfg.DBTimeZone == xjb_orm_config.XJBORMTimeZoneShangHai {
		timeZone = "Asia/Shanghai"
	}
	timeout := cfg.TimeoutConnect
	if timeout == 0 {
		timeout = defaultPostgresTimeoutConnect
	}
	seconds := timeout / time.Second
	if timeout%time.Second != 0 {
		seconds++
	}
	return fmt.Sprintf("timezone=%s sslmode=%s connect_timeout=%d host='%s' port=%d user='%s' password='%s' dbname='%s'",
		timeZone, cfg.DBSSLMode, seconds, quote.Replace(cfg.DBHost), cfg.DBPort, quote.Replace(cfg.DBUser),
		quote.Replace(cfg.DBPwd), quote.Replace(cfg.DBName))
}
