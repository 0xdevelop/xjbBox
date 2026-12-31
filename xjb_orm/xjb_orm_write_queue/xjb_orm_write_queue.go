/*
Package xjb_orm_write_queue 让同一个 SQLite 库的写入在进程内先来先得地排队。

SQLite 同一时刻只允许一个写入者，它自带的等待是“睡一会儿再试”，没有先后顺序：
写盘慢或协程多时，总有写入一直抢不到，等满时限后报 database is locked。
排队后每个写入依次执行，不再互相争抢；读取不排队。
*/
package xjb_orm_write_queue

import (
	"context"
	"database/sql"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
)

// DefaultWait 与 SQLite 驱动缺省的等待时限一致。
const DefaultWait = 5 * time.Second

// Pool 是带写队列的连接池，可直接作为 gorm.ConnPool 使用。
// 同一个库的各个 GORM 句柄要共用同一个 Pool，才在同一条队里。
type Pool struct {
	*sql.DB
	wait     time.Duration
	turn     chan struct{} // 容量为 1；阻塞在发送上的协程按先后顺序被唤醒
	finished atomic.Uint64 // 已完成的写入数，用来区分“队伍长”和“前面卡住了”
}

// New 给连接池加上写队列。wait 是前一个写入毫无进展时的等待时限，为 0 时不等。
func New(db *sql.DB, wait time.Duration) *Pool {
	return &Pool{DB: db, wait: wait, turn: make(chan struct{}, 1)}
}

// Of 返回句柄正在用的写队列，没有时按缺省时限新建一个。
func Of(db *gorm.DB) (*Pool, error) {
	if pool, ok := db.ConnPool.(*Pool); ok {
		return pool, nil
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	return New(sqlDB, DefaultWait), nil
}

// acquire 排队等轮到自己。队伍在前进就一直等；前一个写入超过时限还没结束时不再排队，
// 直接交给 SQLite 判断，由它返回 database is locked，避免事务里误用其他句柄时永久卡死。
func (pool *Pool) acquire(ctx context.Context) (release func(), err error) {
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case pool.turn <- struct{}{}:
		return pool.release(), nil
	default:
	}
	timer := time.NewTimer(pool.wait)
	defer timer.Stop()
	seen := pool.finished.Load()
	for {
		select {
		case pool.turn <- struct{}{}:
			return pool.release(), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			finished := pool.finished.Load()
			if finished == seen {
				return func() {}, nil
			}
			seen = finished
			timer.Reset(pool.wait)
		}
	}
}

func (pool *Pool) release() func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			pool.finished.Add(1)
			<-pool.turn
		})
	}
}

// ExecContext 执行事务外的写入。
func (pool *Pool) ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	release, err := pool.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	return pool.DB.ExecContext(ctx, query, args...)
}

// BeginTx 轮到自己才开始事务，提交或回滚后让给下一个。
func (pool *Pool) BeginTx(ctx context.Context, options *sql.TxOptions) (gorm.ConnPool, error) {
	release, err := pool.acquire(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := pool.DB.BeginTx(ctx, options)
	if err != nil {
		release()
		return nil, err
	}
	// 上下文取消时 database/sql 会自动回滚，这里跟着让出，不依赖调用方再收尾。
	stop := context.AfterFunc(ctx, release)
	return &transaction{Tx: tx, pool: pool, release: func() { stop(); release() }}, nil
}

// GetDBConn 让 gorm.DB.DB() 仍能取到原来的连接池。
func (pool *Pool) GetDBConn() (*sql.DB, error) {
	return pool.DB, nil
}

type transaction struct {
	*sql.Tx
	pool    *Pool
	release func()
}

func (tx *transaction) Commit() error {
	defer tx.release()
	return tx.Tx.Commit()
}

func (tx *transaction) Rollback() error {
	defer tx.release()
	return tx.Tx.Rollback()
}

func (tx *transaction) GetDBConn() (*sql.DB, error) {
	return tx.pool.DB, nil
}
