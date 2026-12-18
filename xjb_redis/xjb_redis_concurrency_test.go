package xjb_redis

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestXJBRedisPoolMultiplierOverflow(t *testing.T) {
	if instance, err := New(RedisConfig{Addr: "127.0.0.1:0", PoolSizeMultiplier: math.MaxInt}, "overflow"); err == nil || instance != nil {
		t.Fatal("overflowing pool multiplier must return an error before driver allocation")
	}
}

func TestXJBRedisReadTimeoutOverflow(t *testing.T) {
	if instance, err := New(RedisConfig{Addr: "127.0.0.1:0", TimeoutRead: time.Duration(math.MaxInt64)}, "overflow"); err == nil || instance != nil {
		t.Fatal("overflowing read timeout must return an error before driver allocation")
	}
}

func TestXJBRedisTransactionCallbacksRequired(t *testing.T) {
	_, instance := newTestRedis(t, nil, "callbacks")
	ctx := context.Background()
	if err := instance.Watch(ctx, nil, "count"); err == nil {
		t.Fatal("nil Watch callback accepted")
	}
	if err := instance.Watch(ctx, func(tx *XJBRedisTransaction) error {
		return tx.TxPipelined(ctx, nil)
	}, "count"); err == nil {
		t.Fatal("nil TxPipelined callback accepted")
	}
}

func TestXJBRedisConcurrentTransactions(t *testing.T) {
	_, instance := newTestRedis(t, nil, "transactions")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := instance.Set("count", "0"); err != nil {
		t.Fatal(err)
	}
	const workers = 16
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		go func() {
			for attempt := 0; attempt < 100 && ctx.Err() == nil; attempt++ {
				err := instance.Watch(ctx, func(tx *XJBRedisTransaction) error {
					value, err := tx.Get(ctx, "count")
					if err != nil {
						return err
					}
					count, err := strconv.Atoi(value)
					if err != nil {
						return err
					}
					return tx.TxPipelined(ctx, func(pipe *XJBRedisPipeline) error {
						pipe.Set(ctx, "count", strconv.Itoa(count+1), 0)
						return nil
					})
				}, "count")
				if !errors.Is(err, ErrXJBRedisTransactionConflict) {
					results <- err
					return
				}
			}
			results <- fmt.Errorf("transaction retries exhausted: %v", ctx.Err())
		}()
	}
	for i := 0; i < workers; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if value, err := instance.GetContext(ctx, "count"); err != nil || value != strconv.Itoa(workers) {
		t.Fatalf("transaction updates lost: value=%s, err=%v", value, err)
	}
}

func TestXJBRedisWatchDoesNotSerializeOtherCommands(t *testing.T) {
	_, instance := newTestRedis(t, nil, "parallel")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseWatch := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseWatch()
	watchDone := make(chan error, 1)
	go func() {
		watchDone <- instance.Watch(ctx, func(*XJBRedisTransaction) error {
			close(entered)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}, "watched")
	}()
	select {
	case <-entered:
	case err := <-watchDone:
		t.Fatalf("Watch() failed: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	const workers = 64
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		go func() {
			_, err := instance.Incr(ctx, "count")
			results <- err
		}()
	}
	for i := 0; i < workers; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("held transaction serialized other commands")
		}
	}
	if value, err := instance.GetContext(ctx, "count"); err != nil || value != "64" {
		t.Fatalf("concurrent updates lost: value=%s, err=%v", value, err)
	}
	releaseWatch()
	select {
	case err := <-watchDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("transaction did not release its connection")
	}
}
