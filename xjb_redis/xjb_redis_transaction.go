package xjb_redis

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	ErrXJBRedisKeyNotFound         = redis.Nil
	ErrXJBRedisTransactionConflict = redis.TxFailedErr
)

// CheckAccess 检查句柄是否初始化及是否允许写入，不探测网络。
func (gtr *XJBRedis) CheckAccess(write bool) error {
	if gtr == nil || gtr.redisClient == nil || gtr.cfg == nil {
		return fmt.Errorf("xjb_redis: instance is not initialized")
	}
	if write {
		return gtr.writeGuard()
	}
	return nil
}

func (gtr *XJBRedis) key(key string) string { return fmt.Sprintf("%s:%s", gtr.prefix, key) }

func (gtr *XJBRedis) GetContext(ctx context.Context, key string) (string, error) {
	if err := gtr.CheckAccess(false); err != nil {
		return "", err
	}
	return gtr.redisClient.Get(ctx, gtr.key(key)).Result()
}

func (gtr *XJBRedis) Incr(ctx context.Context, key string) (int64, error) {
	if err := gtr.CheckAccess(true); err != nil {
		return 0, err
	}
	return gtr.redisClient.Incr(ctx, gtr.key(key)).Result()
}

func (gtr *XJBRedis) ZRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	if err := gtr.CheckAccess(false); err != nil {
		return nil, err
	}
	return gtr.redisClient.ZRange(ctx, gtr.key(key), start, stop).Result()
}

func (gtr *XJBRedis) ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	if err := gtr.CheckAccess(false); err != nil {
		return nil, err
	}
	return gtr.redisClient.ZRevRange(ctx, gtr.key(key), start, stop).Result()
}

func (gtr *XJBRedis) SMembersContext(ctx context.Context, key string) ([]string, error) {
	if err := gtr.CheckAccess(false); err != nil {
		return nil, err
	}
	return gtr.redisClient.SMembers(ctx, gtr.key(key)).Result()
}

// Watch 条件事务复用本实例连接、前缀及只读约束；冲突交由调用方处理。
func (gtr *XJBRedis) Watch(ctx context.Context, fn func(*XJBRedisTransaction) error, keys ...string) error {
	if err := gtr.CheckAccess(true); err != nil {
		return err
	}
	if fn == nil {
		return fmt.Errorf("xjb_redis: Watch callback is required")
	}
	prefixed := make([]string, len(keys))
	for i, key := range keys {
		prefixed[i] = gtr.key(key)
	}
	return gtr.redisClient.Watch(ctx, func(tx *redis.Tx) error {
		return fn(&XJBRedisTransaction{owner: gtr, tx: tx})
	}, prefixed...)
}

// XJBRedisTransaction 仅在 Watch 回调内使用，不可跨 goroutine 共享。
type XJBRedisTransaction struct {
	owner *XJBRedis
	tx    *redis.Tx
}

func (tx *XJBRedisTransaction) Get(ctx context.Context, key string) (string, error) {
	return tx.tx.Get(ctx, tx.owner.key(key)).Result()
}

func (tx *XJBRedisTransaction) Exists(ctx context.Context, key string) (int64, error) {
	return tx.tx.Exists(ctx, tx.owner.key(key)).Result()
}

func (tx *XJBRedisTransaction) Type(ctx context.Context, key string) (string, error) {
	return tx.tx.Type(ctx, tx.owner.key(key)).Result()
}

// TxPipelined 在同一事务提交命令；回调返回错误时不提交。
func (tx *XJBRedisTransaction) TxPipelined(ctx context.Context, fn func(*XJBRedisPipeline) error) error {
	if err := tx.owner.CheckAccess(true); err != nil {
		return err
	}
	if fn == nil {
		return fmt.Errorf("xjb_redis: TxPipelined callback is required")
	}
	_, err := tx.tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		return fn(&XJBRedisPipeline{owner: tx.owner, pipe: pipe})
	})
	return err
}

// XJBRedisPipeline 仅在 TxPipelined 回调内排队命令，不可跨 goroutine 共享。
type XJBRedisPipeline struct {
	owner *XJBRedis
	pipe  redis.Pipeliner
}

func (pipe *XJBRedisPipeline) Set(ctx context.Context, key, value string, ttl time.Duration) {
	pipe.pipe.Set(ctx, pipe.owner.key(key), value, ttl)
}

func (pipe *XJBRedisPipeline) ZAdd(ctx context.Context, key string, score float64, member string) {
	pipe.pipe.ZAdd(ctx, pipe.owner.key(key), redis.Z{Score: score, Member: member})
}

func (pipe *XJBRedisPipeline) ZRem(ctx context.Context, key, member string) {
	pipe.pipe.ZRem(ctx, pipe.owner.key(key), member)
}

func (pipe *XJBRedisPipeline) SAdd(ctx context.Context, key, member string) {
	pipe.pipe.SAdd(ctx, pipe.owner.key(key), member)
}

func (pipe *XJBRedisPipeline) SRem(ctx context.Context, key, member string) {
	pipe.pipe.SRem(ctx, pipe.owner.key(key), member)
}
