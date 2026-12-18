package xjb_orm_mysql

import (
	"testing"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_config"
)

func TestXJBORMMysqlOpenCallbackCanClose(t *testing.T) {
	instance := &XJBORMMysql{}
	done := make(chan error, 1)
	go instance.OPenMysql("", "", "", "", 0, xjb_orm_config.XJBORMTimeZoneUTC, func(err error) {
		if err == nil {
			t.Error("invalid configuration must fail")
		}
		done <- instance.Close()
	})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("open callback deadlocked while closing the same instance")
	}
}

func TestXJBORMMysqlExplicitPoolLimit(t *testing.T) {
	cfg := XJBORMMysqlConfig{ConnMaxOpen: 1}
	maxOpen, maxIdle, _ := cfg.poolParams()
	if maxOpen != 1 || maxIdle != 1 {
		t.Fatalf("pool = %d/%d; want caller limit 1/1", maxOpen, maxIdle)
	}
}
