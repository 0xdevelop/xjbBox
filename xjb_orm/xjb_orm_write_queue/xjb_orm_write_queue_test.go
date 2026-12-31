package xjb_orm_write_queue

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type row struct {
	ID    uint
	Value int
}

// openQueued 用很短的 SQLite 等待时限：只要有写入在互相争抢而不是排队，就会立刻报错。
func openQueued(t *testing.T, wait time.Duration) *gorm.DB {
	t.Helper()
	config := &gorm.Config{Logger: logger.Discard}
	base, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "queue.db")+"?_journal_mode=WAL&_busy_timeout=1"), config)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := base.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(sqlite.New(sqlite.Config{Conn: New(sqlDB, wait)}), config)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&row{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&row{ID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

// 写盘很慢时也要一个不丢：每个事务占用 5 毫秒，总排队时间远超单次等待时限。
func TestSlowWritersWaitTheirTurn(t *testing.T) {
	const wait = time.Second
	db := openQueued(t, wait)
	const workers, rounds = 40, 8
	started := time.Now()
	var group sync.WaitGroup
	for worker := range workers {
		group.Go(func() {
			for range rounds {
				var err error
				if worker%4 == 0 {
					err = db.Exec("UPDATE rows SET value = value + 1 WHERE id = 1").Error
				} else {
					err = db.Transaction(func(tx *gorm.DB) error {
						var current row
						if err := tx.First(&current, 1).Error; err != nil {
							return err
						}
						time.Sleep(5 * time.Millisecond)
						return tx.Model(&current).Update("value", current.Value+1).Error
					})
				}
				if err != nil {
					t.Errorf("write: %v", err)
					return
				}
			}
		})
	}
	group.Wait()
	if spent := time.Since(started); spent < wait {
		t.Fatalf("writers only needed %s, the test must outlast one wait", spent)
	}
	var final row
	if err := db.First(&final, 1).Error; err != nil || final.Value != workers*rounds {
		t.Fatalf("value = %d %v, want %d", final.Value, err, workers*rounds)
	}
}

func TestWritersAreServedInOrder(t *testing.T) {
	pool := New(nil, time.Minute)
	first, err := pool.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	const waiting = 20
	order := make(chan int, waiting)
	for index := range waiting {
		go func() {
			release, err := pool.acquire(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			order <- index
			release()
		}()
		time.Sleep(5 * time.Millisecond) // 确保按编号先后进入队伍
	}
	first()
	for want := range waiting {
		if got := <-order; got != want {
			t.Fatalf("position %d served writer %d", want, got)
		}
	}
}

// 事务里误用别的句柄写同一个库：必须在时限内报错，不能永久卡死，之后也不能影响别人。
func TestWritingOutsideTheTransactionFailsInsteadOfHanging(t *testing.T) {
	db := openQueued(t, 50*time.Millisecond)
	err := db.Transaction(func(*gorm.DB) error {
		tx := db.Begin()
		defer tx.Rollback()
		return tx.Error
	})
	if err != nil {
		t.Fatalf("a second read transaction was refused: %v", err)
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&row{}).Where("id = 1").Update("value", 5).Error; err != nil {
			return err
		}
		return db.Model(&row{}).Where("id = 1").Update("value", 6).Error
	})
	if err == nil || !strings.Contains(err.Error(), "database is locked") {
		t.Fatalf("error = %v, want database is locked", err)
	}
	if err = db.Model(&row{}).Where("id = 1").Update("value", 7).Error; err != nil {
		t.Fatalf("queue is stuck after a failed transaction: %v", err)
	}
}

// 上下文取消：排队的立刻返回，占着队伍的自动让出，即使调用方忘了收尾。
func TestCancelledContextLeavesTheQueue(t *testing.T) {
	db := openQueued(t, time.Minute)
	holding, cancelHolding := context.WithCancel(context.Background())
	defer cancelHolding()
	if tx := db.WithContext(holding).Begin(); tx.Error != nil {
		t.Fatal(tx.Error)
	}
	waiting, cancelWaiting := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancelWaiting()
	if err := db.WithContext(waiting).Create(&row{}).Error; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting writer returned %v", err)
	}
	cancelHolding()
	next, cancelNext := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelNext()
	if err := db.WithContext(next).Create(&row{}).Error; err != nil {
		t.Fatalf("queue was not released: %v", err)
	}
}

func TestOfReusesTheQueue(t *testing.T) {
	db := openQueued(t, time.Second)
	first, err := Of(db)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := Of(db.WithContext(context.Background())); err != nil || second != first {
		t.Fatalf("a second queue was created for the same database: %v", err)
	}
}
