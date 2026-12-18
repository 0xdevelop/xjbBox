package xjb_orm_postgres

import (
	"context"
	"database/sql"
	"math"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_config"
	"github.com/jackc/pgx/v5"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func postgresTestConfig() XJBORMPostgresConfig {
	return XJBORMPostgresConfig{DBUser: "tester", DBPwd: "pwd", DBName: "testdb", DBHost: "127.0.0.1", DBPort: 5432, DBSSLMode: "disable"}
}

func TestXJBORMPostgresRejectInvalidConfig(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*XJBORMPostgresConfig)
	}{
		{"user", func(cfg *XJBORMPostgresConfig) { cfg.DBUser = " " }},
		{"database", func(cfg *XJBORMPostgresConfig) { cfg.DBName = "" }},
		{"host", func(cfg *XJBORMPostgresConfig) { cfg.DBHost = "" }},
		{"port zero", func(cfg *XJBORMPostgresConfig) { cfg.DBPort = 0 }},
		{"port overflow", func(cfg *XJBORMPostgresConfig) { cfg.DBPort = 65536 }},
		{"ssl missing", func(cfg *XJBORMPostgresConfig) { cfg.DBSSLMode = "" }},
		{"ssl invalid", func(cfg *XJBORMPostgresConfig) { cfg.DBSSLMode = "unknown" }},
		{"timezone", func(cfg *XJBORMPostgresConfig) { cfg.DBTimeZone = -1 }},
		{"open negative", func(cfg *XJBORMPostgresConfig) { cfg.ConnMaxOpen = -1 }},
		{"idle negative", func(cfg *XJBORMPostgresConfig) { cfg.ConnMaxIdle = -1 }},
		{"idle exceeds open", func(cfg *XJBORMPostgresConfig) { cfg.ConnMaxOpen, cfg.ConnMaxIdle = 2, 3 }},
		{"idle time negative", func(cfg *XJBORMPostgresConfig) { cfg.ConnMaxIdleTime = -time.Second }},
		{"lifetime negative", func(cfg *XJBORMPostgresConfig) { cfg.ConnMaxLifetime = -time.Second }},
		{"timeout negative", func(cfg *XJBORMPostgresConfig) { cfg.TimeoutConnect = -time.Second }},
		{"timeout overflow", func(cfg *XJBORMPostgresConfig) { cfg.TimeoutConnect = time.Duration(math.MaxInt64) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := postgresTestConfig()
			tc.mutate(&cfg)
			if instance, err := New(cfg); err == nil || instance != nil {
				t.Fatalf("New() = %v, %v; want nil instance and validation error", instance, err)
			}
		})
	}
}

func TestXJBORMPostgresDSNRoundTrip(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "::1"} {
		for _, zone := range []xjb_orm_config.XJBORMTimeZone{xjb_orm_config.XJBORMTimeZoneUTC, xjb_orm_config.XJBORMTimeZoneShangHai} {
			cfg := postgresTestConfig()
			cfg.DBHost, cfg.DBTimeZone = host, zone
			cfg.DBUser, cfg.DBPwd, cfg.DBName = `user ' \ @`, `p@ss:w/ord ' \ ?&=`, `db / ' \ ?&%`
			parsed, err := pgx.ParseConfig(buildPostgresDSN(&cfg))
			if err != nil {
				t.Fatal(err)
			}
			if parsed.Host != host || parsed.Port != uint16(cfg.DBPort) || parsed.User != cfg.DBUser || parsed.Password != cfg.DBPwd || parsed.Database != cfg.DBName {
				t.Fatal("driver parsed different connection identity")
			}
			wantZone := "UTC"
			if zone == xjb_orm_config.XJBORMTimeZoneShangHai {
				wantZone = "Asia/Shanghai"
			}
			if parsed.RuntimeParams["timezone"] != wantZone || parsed.ConnectTimeout != 5*time.Second || parsed.TLSConfig != nil {
				t.Fatalf("unexpected timezone, timeout or TLS: %s, %s, %v", parsed.RuntimeParams["timezone"], parsed.ConnectTimeout, parsed.TLSConfig)
			}
		}
	}
	cfg := postgresTestConfig()
	cfg.TimeoutConnect = time.Second + time.Millisecond
	parsed, err := pgx.ParseConfig(buildPostgresDSN(&cfg))
	if err != nil || parsed.ConnectTimeout != 2*time.Second {
		t.Fatalf("timeout must round up to 2s, err=%v", err)
	}
}

func TestXJBORMPostgresConnectionFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	cfg := postgresTestConfig()
	cfg.DBPort = listener.Addr().(*net.TCPAddr).Port
	instance := &XJBORMPostgres{}
	if err := instance.OpenWithConfig(cfg); err == nil || instance.PostgresDB != nil || instance.PostgresError != err {
		t.Fatalf("failed open published a handle or lost error: %v", err)
	}
	if opened, err := New(cfg); err == nil || opened != nil {
		t.Fatalf("New() = %v, %v; want connection failure", opened, err)
	}
	_ = listener.Close()
	<-done
	if err := instance.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestXJBORMPostgresConnectTimeout(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			accepted <- conn
		}
		close(accepted)
	}()
	cfg := postgresTestConfig()
	cfg.DBPort = listener.Addr().(*net.TCPAddr).Port
	cfg.TimeoutConnect = time.Second
	result := make(chan error, 1)
	go func() { _, err := New(cfg); result <- err }()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("unresponsive handshake must fail")
		}
	case <-time.After(4 * time.Second):
		t.Error("connection handshake exceeded configured timeout")
	}
	_ = listener.Close()
	if conn := <-accepted; conn != nil {
		_ = conn.Close()
	}
}

func TestXJBORMPostgresCloseAndReopenGuard(t *testing.T) {
	cfg := postgresTestConfig()
	sqlDB, err := sql.Open("pgx", buildPostgresDSN(&cfg))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	instance := &XJBORMPostgres{PostgresDB: db}
	if err := instance.OpenWithConfig(cfg); err == nil || !strings.Contains(err.Error(), "already opened") || instance.PostgresDB != db {
		t.Fatalf("reopen must preserve existing handle: %v", err)
	}
	if err := instance.Close(); err != nil || instance.PostgresDB != nil {
		t.Fatalf("Close() failed: %v", err)
	}
	if err := sqlDB.PingContext(context.Background()); err == nil {
		t.Fatal("Close() did not close underlying pool")
	}
	if err := instance.Close(); err != nil {
		t.Fatalf("repeated Close() failed: %v", err)
	}
	if err := instance.OpenWithConfig(XJBORMPostgresConfig{}); err == nil || strings.Contains(err.Error(), "already opened") {
		t.Fatalf("closed instance did not return to config validation: %v", err)
	}
}

func TestXJBORMPostgresInstanceConcurrent(t *testing.T) {
	want := Instance()
	var workers sync.WaitGroup
	for i := 0; i < 16; i++ {
		workers.Go(func() {
			if Instance() != want {
				t.Error("Instance() returned a different handle")
			}
		})
	}
	workers.Wait()
}
