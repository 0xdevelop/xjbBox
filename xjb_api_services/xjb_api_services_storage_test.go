package xjb_api_services

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_storage"
	"gorm.io/gorm"
)

// 与 SDK 的 users 表同名但结构不同，放在同一个库里会互相破坏。
type domainUser struct {
	Badge string `gorm:"primaryKey"`
}

func (domainUser) TableName() string { return "users" }

// API 服务和业务功能域各用一个 xjb_storage 实例：API 只动传给它的库，同名表互不影响。
func TestAPIServicesAndBusinessUseSeparateStorages(t *testing.T) {
	open := func(name string) (*xjb_storage.XJBStorage, *gorm.DB) {
		storage, err := xjb_storage.New(xjb_storage.XJBStorageDBTypeSqlite, xjb_storage.XJBStorageConfig{
			Sqlite: &xjb_storage.XJBStorageConfigSqlite{Path: filepath.Join(t.TempDir(), name+".db")},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = storage.Close() })
		db, err := storage.DB(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return storage, db
	}
	_, apiDB := open("api")
	staff, staffDB := open("staff")
	if err := staffDB.AutoMigrate(&domainUser{}); err != nil {
		t.Fatal(err)
	}

	port := freePorts(t, 1)[0]
	startAsync(t, asyncOptions(apiDB, port, LoginMethod("staff.add", "登记工牌", func(ctx context.Context, input struct {
		Badge string `json:"badge"`
	}) (map[string]int64, error) {
		db, err := staff.DB(ctx)
		if err != nil {
			return nil, err
		}
		if err = db.Create(&domainUser{Badge: input.Badge}).Error; err != nil {
			return nil, err
		}
		var count int64
		err = db.Model(&domainUser{}).Count(&count).Error
		return map[string]int64{"count": count}, err
	})))
	token := login(t, apiDB, port, "alice")
	if got := callOK(t, port, token, "staff.add", map[string]interface{}{"badge": "A-1"}); got["count"] != float64(1) {
		t.Fatalf("staff.add = %v", got)
	}
	assertTables(t, staffDB, "users")
	assertTables(t, apiDB, "async_task_steps", "async_tasks", "auth_api_keys", "auth_sessions", "auth_verify_codes", "users")

	// 停掉 API 服务不能连带关掉业务自己的库。
	StopAPIServices()
	var badges []string
	if err := staffDB.Model(&domainUser{}).Pluck("badge", &badges).Error; err != nil || len(badges) != 1 || badges[0] != "A-1" {
		t.Fatalf("staff after stop = %v %v", badges, err)
	}
}
