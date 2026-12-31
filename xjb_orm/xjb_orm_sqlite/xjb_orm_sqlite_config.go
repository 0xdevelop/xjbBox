package xjb_orm_sqlite

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_write_queue"
)

const defaultSqliteConnMaxIdle = 1

// XJBORMSqliteConfig 一个 sqlite 数据源的文件路径与连接池参数。
// DBFilePath 无默认值,零值直接报错;其内容原样交给 driver,可带 driver 的 DSN 参数,
// 例如 "app.db?_journal_mode=WAL&_busy_timeout=5000" 或 "file::memory:?cache=shared"。
// ConnMaxOpen 零值不限制文件库连接总数；私有内存库默认复用唯一连接。
// ConnMaxIdle 零值保留一个空闲连接；ConnMaxIdleTime 零值不回收空闲连接。
type XJBORMSqliteConfig struct {
	DBFilePath      string
	ConnMaxOpen     int
	ConnMaxIdle     int
	ConnMaxIdleTime time.Duration
}

// validate 参数校验;ConnMaxIdle > ConnMaxOpen 时 database/sql 会静默把 idle 压到 open,
// 这里改为直接拒绝,避免配置写错却查不出来。
func (cfg *XJBORMSqliteConfig) validate() error {
	if cfg.DBFilePath == "" {
		return fmt.Errorf("xjb_orm_sqlite: DBFilePath is required")
	}
	if cfg.ConnMaxOpen < 0 {
		return fmt.Errorf("xjb_orm_sqlite: ConnMaxOpen must be >= 0, got %d", cfg.ConnMaxOpen)
	}
	if cfg.ConnMaxIdle < 0 {
		return fmt.Errorf("xjb_orm_sqlite: ConnMaxIdle must be >= 0, got %d", cfg.ConnMaxIdle)
	}
	if cfg.ConnMaxIdleTime < 0 {
		return fmt.Errorf("xjb_orm_sqlite: ConnMaxIdleTime must be >= 0, got %s", cfg.ConnMaxIdleTime)
	}
	if cfg.ConnMaxOpen > 0 && cfg.ConnMaxIdle > cfg.ConnMaxOpen {
		return fmt.Errorf("xjb_orm_sqlite: ConnMaxIdle(%d) must be <= ConnMaxOpen(%d)", cfg.ConnMaxIdle, cfg.ConnMaxOpen)
	}
	return nil
}

// poolParams 返回补齐默认值后的池参数
func (cfg *XJBORMSqliteConfig) poolParams() (maxOpen int, maxIdle int, idleTime time.Duration) {
	maxOpen, maxIdle, idleTime = cfg.ConnMaxOpen, cfg.ConnMaxIdle, cfg.ConnMaxIdleTime
	if maxOpen == 0 && sqliteMemoryPrivate(cfg.DBFilePath) {
		maxOpen = 1
	}
	if maxIdle == 0 {
		maxIdle = defaultSqliteConnMaxIdle
	}
	return maxOpen, maxIdle, idleTime
}

// busyTimeout 返回 DSN 里的 _busy_timeout（或 _timeout），没写时用缺省值。写错的值由 driver 打开时报错。
func (cfg *XJBORMSqliteConfig) busyTimeout() time.Duration {
	_, query, _ := strings.Cut(cfg.DBFilePath, "?")
	params, err := url.ParseQuery(query)
	if err != nil {
		return xjb_orm_write_queue.DefaultWait
	}
	for _, name := range []string{"_timeout", "_busy_timeout"} {
		if milliseconds, err := strconv.Atoi(params.Get(name)); err == nil {
			return max(0, time.Duration(milliseconds)*time.Millisecond)
		}
	}
	return xjb_orm_write_queue.DefaultWait
}

// sqliteMemoryPrivate 判断每个连接各自持有数据库的内存 DSN。
func sqliteMemoryPrivate(dsn string) bool {
	name, query, _ := strings.Cut(dsn, "?")
	if name == ":memory:" {
		return true
	}
	if !strings.HasPrefix(name, "file:") {
		return false
	}
	path, err := url.PathUnescape(strings.TrimPrefix(name, "file:"))
	if err != nil {
		return false
	}
	params, err := url.ParseQuery(query)
	if err != nil {
		return false
	}
	return (path == ":memory:" || params.Get("mode") == "memory") && params.Get("cache") != "shared"
}
