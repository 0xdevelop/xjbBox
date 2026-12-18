package xjb_orm_sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	sqliteDriver "github.com/mattn/go-sqlite3"
)

func TestXJBORMSqliteParallelConnections(t *testing.T) {
	instance := newTestSqlite(t, "parallel.db")
	pool, err := instance.SqliteDB.DB()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var connections []*sql.Conn
	defer func() {
		for _, conn := range connections {
			_ = conn.Close()
		}
	}()
	for i := 0; i < 16; i++ {
		conn, err := pool.Conn(ctx)
		if err != nil {
			t.Fatalf("acquiring concurrent connection %d: %v", i+1, err)
		}
		connections = append(connections, conn)
		var count int
		if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM orm_test_users").Scan(&count); err != nil {
			t.Fatal(err)
		}
	}
	if stats := pool.Stats(); stats.MaxOpenConnections != 0 || stats.InUse != 16 || stats.WaitCount != 0 {
		t.Fatalf("unexpected connection pool wait or limit: %+v", stats)
	}
}

func TestXJBORMSqlitePrivateMemoryCompatibility(t *testing.T) {
	for _, dsn := range []string{":memory:", "file::memory:", "file:%3Amemory%3A", "file:private?mode=memory", "file:private?mode=memory&cache=private"} {
		t.Run(dsn, func(t *testing.T) {
			instance, err := New(XJBORMSqliteConfig{DBFilePath: dsn})
			if err != nil {
				t.Fatal(err)
			}
			defer instance.Close()
			if err := instance.SqliteDB.AutoMigrate(&ormTestUser{}); err != nil {
				t.Fatal(err)
			}
			if err := instance.InsertData(&ormTestUser{Name: "existing"}); err != nil {
				t.Fatal(err)
			}
			pool, err := instance.SqliteDB.DB()
			if err != nil {
				t.Fatal(err)
			}
			if pool.Stats().MaxOpenConnections != 1 {
				t.Fatal("private memory database must keep its original connection")
			}
		})
	}
	for _, dsn := range []string{"file::memory:?cache=shared", "file:named?mode=memory&cache=shared", "normal.db"} {
		maxOpen, _, _ := (&XJBORMSqliteConfig{DBFilePath: dsn}).poolParams()
		if maxOpen != 0 {
			t.Fatalf("unexpected connection limit for %s", dsn)
		}
	}
}

func TestXJBORMSqliteWriteConflictReturns(t *testing.T) {
	instance, err := New(XJBORMSqliteConfig{DBFilePath: filepath.Join(t.TempDir(), "conflict.db") + "?_busy_timeout=0"})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	if err := instance.SqliteDB.AutoMigrate(&ormTestUser{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tx := instance.SqliteDB.WithContext(ctx).Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := tx.Create(&ormTestUser{Name: "held"}).Error; err != nil {
		t.Fatal(err)
	}
	err = instance.SqliteDB.WithContext(ctx).Create(&ormTestUser{Name: "conflict"}).Error
	var sqliteErr sqliteDriver.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code != sqliteDriver.ErrBusy {
		t.Fatalf("want SQLite busy instead of pool wait or deadlock, got %v", err)
	}
}
