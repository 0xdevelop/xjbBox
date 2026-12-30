// Package xjb_storage_config 定义统一存储的配置。连接参数直接复用各引擎包的配置，不维护第二份。
package xjb_storage_config

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_mysql"
	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_postgres"
	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_sqlite"
	"github.com/0xdevelop/xjbBox/xjb_redis"
)

// XJBStorageDBType 是关系数据库类型枚举。配置文件里写 mysql、sqlite 或 postgresql，解码时转成枚举，写错会报错。
type XJBStorageDBType int

const (
	XJBStorageDBTypeUnknown  XJBStorageDBType = iota // 未指定，由配置决定
	XJBStorageDBTypeMysql                            // MySQL
	XJBStorageDBTypeSqlite                           // SQLite
	XJBStorageDBTypePostgres                         // PostgreSQL
)

func (dbType XJBStorageDBType) String() string {
	switch dbType {
	case XJBStorageDBTypeMysql:
		return "mysql"
	case XJBStorageDBTypeSqlite:
		return "sqlite"
	case XJBStorageDBTypePostgres:
		return "postgresql"
	default:
		return "unknown"
	}
}

// MarshalText 按配置文件的写法输出，未指定时为空。
func (dbType XJBStorageDBType) MarshalText() ([]byte, error) {
	switch dbType {
	case XJBStorageDBTypeUnknown:
		return []byte{}, nil
	case XJBStorageDBTypeMysql, XJBStorageDBTypeSqlite, XJBStorageDBTypePostgres:
		return []byte(dbType.String()), nil
	default:
		return nil, fmt.Errorf("xjb_storage: invalid database type %d", int(dbType))
	}
}

// UnmarshalText 解析配置文件里的写法。
func (dbType *XJBStorageDBType) UnmarshalText(text []byte) error {
	name := strings.TrimSpace(string(text))
	if name == "" {
		*dbType = XJBStorageDBTypeUnknown
		return nil
	}
	for _, candidate := range []XJBStorageDBType{XJBStorageDBTypeMysql, XJBStorageDBTypeSqlite, XJBStorageDBTypePostgres} {
		if candidate.String() == name {
			*dbType = candidate
			return nil
		}
	}
	return fmt.Errorf("xjb_storage: database type %q is not supported, use mysql, sqlite or postgresql", name)
}

// XJBStorageConfig 选择并配置存储。键名与 project_template_go 的 storage_cfg 一致。
//
// Primary 指定主库，被指定的数据库自动启用；初始化方法传入类型时以传入的为准。
// 其他数据库设 enabled 后同时打开。只启用一个关系库时可以省略 Primary。
type XJBStorageConfig struct {
	Primary  XJBStorageDBType          `yaml:"primary" json:"primary" toml:"primary" comment:"主关系库：mysql、sqlite、postgresql；启用多个关系库时必填"`
	Sqlite   *XJBStorageConfigSqlite   `yaml:"storage_sqlite" json:"storage_sqlite" toml:"storage_sqlite" comment:"SQLite"`
	Mysql    *XJBStorageConfigMysql    `yaml:"storage_mysql" json:"storage_mysql" toml:"storage_mysql" comment:"MySQL"`
	Postgres *XJBStorageConfigPostgres `yaml:"storage_postgresql" json:"storage_postgresql" toml:"storage_postgresql" comment:"PostgreSQL"`
	Redis    *XJBStorageConfigRedis    `yaml:"storage_redis" json:"storage_redis" toml:"storage_redis" comment:"Redis"`
}

// XJBStorageConfigSqlite 的 Path 等同 DBFilePath，二选一。
type XJBStorageConfigSqlite struct {
	Enabled                           bool   `yaml:"enabled" json:"enabled" toml:"enabled"`
	Path                              string `yaml:"path" json:"path" toml:"path"`
	xjb_orm_sqlite.XJBORMSqliteConfig `yaml:",inline"`
}

// XJBStorageConfigMysql 的 DBAddress 等同 DBHost，二选一。
type XJBStorageConfigMysql struct {
	Enabled                         bool   `yaml:"enabled" json:"enabled" toml:"enabled"`
	DBAddress                       string `yaml:"dbaddress" json:"dbaddress" toml:"dbaddress"`
	xjb_orm_mysql.XJBORMMysqlConfig `yaml:",inline"`
}

// XJBStorageConfigPostgres 的 DBAddress 等同 DBHost，SSLMode 等同 DBSSLMode，各自二选一。
type XJBStorageConfigPostgres struct {
	Enabled                               bool   `yaml:"enabled" json:"enabled" toml:"enabled"`
	DBAddress                             string `yaml:"dbaddress" json:"dbaddress" toml:"dbaddress"`
	SSLMode                               string `yaml:"sslmode" json:"sslmode" toml:"sslmode"`
	xjb_orm_postgres.XJBORMPostgresConfig `yaml:",inline"`
}

// XJBStorageConfigRedis 的 Password 等同 Pwd，DBIndex 等同 SocketBuck，各自二选一。
// Database 表示把 Redis 当库使用，此时可以不启用关系库。
type XJBStorageConfigRedis struct {
	Enabled               bool   `yaml:"enabled" json:"enabled" toml:"enabled"`
	Database              bool   `yaml:"database" json:"database" toml:"database"`
	Prefix                string `yaml:"prefix" json:"prefix" toml:"prefix"`
	Password              string `yaml:"password" json:"password" toml:"password"`
	DBIndex               *int   `yaml:"db_index" json:"db_index" toml:"db_index"`
	xjb_redis.RedisConfig `yaml:",inline"`
}

// Resolve 校验配置并返回可以直接打开的副本：别名已并入引擎配置，Primary 已确定，未启用的为 nil。
// 传入的配置不会被修改。
func (cfg XJBStorageConfig) Resolve() (XJBStorageConfig, error) {
	resolved := XJBStorageConfig{Primary: cfg.Primary}
	switch resolved.Primary {
	case XJBStorageDBTypeUnknown, XJBStorageDBTypeMysql, XJBStorageDBTypeSqlite, XJBStorageDBTypePostgres:
	default:
		return XJBStorageConfig{}, fmt.Errorf("xjb_storage: invalid database type %d", int(resolved.Primary))
	}

	var conflicts []error
	var dbTypes []XJBStorageDBType
	enabled := func(dbType XJBStorageDBType, flag bool) bool {
		if flag || resolved.Primary == dbType {
			dbTypes = append(dbTypes, dbType)
			return true
		}
		return false
	}
	if cfg.Mysql != nil && enabled(XJBStorageDBTypeMysql, cfg.Mysql.Enabled) {
		mysql := *cfg.Mysql
		conflicts = append(conflicts, alias("storage_mysql.dbaddress", mysql.DBAddress, &mysql.DBHost))
		resolved.Mysql = &mysql
	}
	if cfg.Sqlite != nil && enabled(XJBStorageDBTypeSqlite, cfg.Sqlite.Enabled) {
		sqlite := *cfg.Sqlite
		conflicts = append(conflicts, alias("storage_sqlite.path", sqlite.Path, &sqlite.DBFilePath))
		resolved.Sqlite = &sqlite
	}
	if cfg.Postgres != nil && enabled(XJBStorageDBTypePostgres, cfg.Postgres.Enabled) {
		postgres := *cfg.Postgres
		conflicts = append(conflicts,
			alias("storage_postgresql.dbaddress", postgres.DBAddress, &postgres.DBHost),
			alias("storage_postgresql.sslmode", postgres.SSLMode, &postgres.DBSSLMode))
		resolved.Postgres = &postgres
	}
	if cfg.Redis != nil && cfg.Redis.Enabled {
		redis := *cfg.Redis
		conflicts = append(conflicts, alias("storage_redis.password", redis.Password, &redis.Pwd))
		if redis.DBIndex != nil {
			if redis.SocketBuck != 0 && redis.SocketBuck != *redis.DBIndex {
				conflicts = append(conflicts, errors.New("xjb_storage: storage_redis.db_index conflicts with the redis config"))
			}
			redis.SocketBuck = *redis.DBIndex
		}
		resolved.Redis = &redis
	}
	if err := errors.Join(conflicts...); err != nil {
		return XJBStorageConfig{}, err
	}

	switch {
	case resolved.Primary != XJBStorageDBTypeUnknown && !slices.Contains(dbTypes, resolved.Primary):
		return XJBStorageConfig{}, fmt.Errorf("xjb_storage: primary is %s but storage_%s is not configured", resolved.Primary, resolved.Primary)
	case resolved.Primary == XJBStorageDBTypeUnknown && len(dbTypes) == 1:
		resolved.Primary = dbTypes[0]
	case resolved.Primary == XJBStorageDBTypeUnknown && len(dbTypes) > 1:
		return XJBStorageConfig{}, errors.New("xjb_storage: primary is required when multiple relational databases are enabled")
	case len(dbTypes) == 0 && (resolved.Redis == nil || !resolved.Redis.Database):
		return XJBStorageConfig{}, errors.New("xjb_storage: no database is enabled")
	}
	return resolved, nil
}

// alias 把别名并入目标字段。两处都填且不一致时报错，不猜用哪个；错误里不带具体值，避免带出密码。
func alias(name string, value string, target *string) error {
	if value == "" {
		return nil
	}
	if *target != "" && *target != value {
		return fmt.Errorf("xjb_storage: %s conflicts with the engine config", name)
	}
	*target = value
	return nil
}
