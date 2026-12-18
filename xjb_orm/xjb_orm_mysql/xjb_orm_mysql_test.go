package xjb_orm_mysql

import (
	"strings"
	"testing"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_config"
	sqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

// TestXJBORMMysqlConfigValidate 连接身份缺失、池参数非法必须显式拒绝,不兜底默认值
func TestXJBORMMysqlConfigValidate(t *testing.T) {
	base := XJBORMMysqlConfig{DBUser: "root", DBPwd: "pwd", DBName: "shop", DBHost: "127.0.0.1", DBPort: 3306}

	cases := []struct {
		name    string
		mutate  func(cfg *XJBORMMysqlConfig)
		wantErr bool
	}{
		{"合法配置", func(cfg *XJBORMMysqlConfig) {}, false},
		{"空密码合法", func(cfg *XJBORMMysqlConfig) { cfg.DBPwd = "" }, false},
		{"缺 User", func(cfg *XJBORMMysqlConfig) { cfg.DBUser = "" }, true},
		{"缺 DBName", func(cfg *XJBORMMysqlConfig) { cfg.DBName = "" }, true},
		{"缺 Host", func(cfg *XJBORMMysqlConfig) { cfg.DBHost = "" }, true},
		{"Port 为 0", func(cfg *XJBORMMysqlConfig) { cfg.DBPort = 0 }, true},
		{"Port 越界", func(cfg *XJBORMMysqlConfig) { cfg.DBPort = 70000 }, true},
		{"ConnMaxOpen 负数", func(cfg *XJBORMMysqlConfig) { cfg.ConnMaxOpen = -1 }, true},
		{"ConnMaxIdle 超过 ConnMaxOpen", func(cfg *XJBORMMysqlConfig) { cfg.ConnMaxOpen, cfg.ConnMaxIdle = 4, 8 }, true},
		{"ConnMaxLifetime 负数", func(cfg *XJBORMMysqlConfig) { cfg.ConnMaxLifetime = -time.Second }, true},
	}

	for _, aCase := range cases {
		t.Run(aCase.name, func(t *testing.T) {
			cfg := base
			aCase.mutate(&cfg)
			err := cfg.validate()
			if (err != nil) != aCase.wantErr {
				t.Fatalf("validate() err=%v, wantErr=%v", err, aCase.wantErr)
			}
			// New 在校验不过时必须先返回 error,不能进到真实拨号
			if aCase.wantErr {
				if _, newErr := New(cfg); newErr == nil {
					t.Fatalf("New() 应在参数校验阶段失败")
				}
			}
		})
	}
}

// TestXJBORMMysqlConfigPoolParams 默认不限制连接总数，显式配置原样使用。
func TestXJBORMMysqlConfigPoolParams(t *testing.T) {
	zeroCfg := XJBORMMysqlConfig{}
	maxOpen, maxIdle, idleTime := zeroCfg.poolParams()
	if maxOpen != 0 || maxIdle != defaultMysqlConnMaxIdle || idleTime != defaultMysqlConnMaxIdleTime {
		t.Fatalf("零值池参数=%d/%d/%s, want %d/%d/%s", maxOpen, maxIdle, idleTime,
			0, defaultMysqlConnMaxIdle, defaultMysqlConnMaxIdleTime)
	}

	customCfg := XJBORMMysqlConfig{ConnMaxOpen: 32, ConnMaxIdle: 8, ConnMaxIdleTime: 30 * time.Second}
	maxOpen, maxIdle, idleTime = customCfg.poolParams()
	if maxOpen != 32 || maxIdle != 8 || idleTime != 30*time.Second {
		t.Fatalf("自定义池参数被改写=%d/%d/%s", maxOpen, maxIdle, idleTime)
	}
}

// TestBuildMysqlDSN 生成的 DSN 必须能被 driver 自己解回原值(密码含 @ : / 也不例外),
// 且时区非 UTC 时 loc 参数带 URL 转义
func TestBuildMysqlDSN(t *testing.T) {
	cfg := XJBORMMysqlConfig{DBUser: "root", DBPwd: "p@ss:w/ord", DBName: "shop", DBHost: "10.0.0.7", DBPort: 3307}
	loc, err := mysqlTimeZoneLocation(xjb_orm_config.XJBORMTimeZoneShangHai)
	if err != nil {
		t.Fatalf("mysqlTimeZoneLocation() err=%v", err)
	}
	dsn := buildMysqlDSN(&cfg, loc)

	if !strings.Contains(dsn, "parseTime=true") || !strings.Contains(dsn, "loc=Asia%2FShanghai") {
		t.Fatalf("DSN 缺 parseTime / loc: %s", dsn)
	}

	parsed, err := sqldriver.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("driver 解不动自己生成的 DSN: %s, err=%v", dsn, err)
	}
	if parsed.User != cfg.DBUser || parsed.Passwd != cfg.DBPwd || parsed.DBName != cfg.DBName ||
		parsed.Addr != "10.0.0.7:3307" || parsed.Net != "tcp" || !parsed.ParseTime ||
		parsed.Loc.String() != "Asia/Shanghai" {
		t.Fatalf("DSN 解析结果与配置不符: %+v", parsed)
	}
}

// TestMysqlTimeZoneLocation 上海时区映射到真实 Location,不是 DSN 转义串
func TestMysqlTimeZoneLocation(t *testing.T) {
	loc, err := mysqlTimeZoneLocation(xjb_orm_config.XJBORMTimeZoneShangHai)
	if err != nil {
		t.Fatalf("mysqlTimeZoneLocation() err=%v", err)
	}
	if loc.String() != "Asia/Shanghai" {
		t.Fatalf("loc=%s, want Asia/Shanghai", loc.String())
	}
}

// TestXJBORMMysqlOpenWithConfigRejectReopen 句柄已打开时重复 Open 必须显式拒绝,避免旧连接池悬空
func TestXJBORMMysqlOpenWithConfigRejectReopen(t *testing.T) {
	aMysql := &XJBORMMysql{MysqlDB: &gorm.DB{}}
	err := aMysql.OpenWithConfig(XJBORMMysqlConfig{DBUser: "root", DBName: "shop", DBHost: "127.0.0.1", DBPort: 3306})
	if err == nil || !strings.Contains(err.Error(), "already opened") {
		t.Fatalf("重复 Open err=%v, want already opened", err)
	}
}
