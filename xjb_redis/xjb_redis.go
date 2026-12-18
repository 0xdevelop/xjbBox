/*
Package xjb_redis en: Redis handle, zh-cn: Redis封装处理

默认单例 + 多实例并存(对齐 xjb_log 模式):
  - 单例:SetupRedisConnection 一次初始化,业务侧直接 OwnerRedis.Xxx 使用
  - 多实例:New 创建独立句柄(独立 prefix / 独立连接池),方法集与单例完全一致
*/
package xjb_redis

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"sync"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_log"
	"github.com/redis/go-redis/v9"
)

var (
	// OwnerRedis 默认单例,SetupRedisConnection 后可用
	OwnerRedis *XJBRedis
	ownerOnce  sync.Once
	ctx        = context.Background()
)

type RedisConfig struct {
	Addr       string // address
	Pwd        string // pwd
	SocketBuck int    // 插槽(redis DB index)
	Username   string // ACL 账号,空 = 传统 requirepass 鉴权
	ReadOnly   bool   // 句柄级只读防呆,写方法直接拒绝;权限边界靠服务端 ACL
	// PoolSizeMultiplier 连接池容量倍率，0 沿用 go-redis 默认值。
	PoolSizeMultiplier int

	// 三个超时按部署环境收紧用,0 = 交给 go-redis 默认(Dial 5s / Read 5s / Write 跟随 Read)。
	// 不设时行为与本字段引入前逐字一致;负值一律拒绝,「永不超时」不作为可配项。
	TimeoutDial  time.Duration
	TimeoutRead  time.Duration
	TimeoutWrite time.Duration
}

type XJBRedis struct {
	cfg         *RedisConfig
	prefix      string
	redisClient *redis.Client
}

// New 创建独立 Redis 实例。error 仅参数校验;redis.NewClient 纯内存构造不拨号,
// 真连接首次命令时懒建立,断线由连接池自动重连。
func New(redisCfg RedisConfig, prefixStr string) (*XJBRedis, error) {
	if redisCfg.Addr == "" {
		return nil, fmt.Errorf("xjb_redis: Addr is required")
	}
	if redisCfg.PoolSizeMultiplier < 0 {
		return nil, fmt.Errorf("xjb_redis: PoolSizeMultiplier must be >= 0, got %d", redisCfg.PoolSizeMultiplier)
	}
	if redisCfg.TimeoutDial < 0 || redisCfg.TimeoutRead < 0 || redisCfg.TimeoutWrite < 0 {
		return nil, fmt.Errorf("xjb_redis: timeouts must be >= 0, got dial=%s read=%s write=%s",
			redisCfg.TimeoutDial, redisCfg.TimeoutRead, redisCfg.TimeoutWrite)
	}
	if redisCfg.TimeoutRead > time.Duration(math.MaxInt64)-time.Second {
		return nil, fmt.Errorf("xjb_redis: TimeoutRead overflows driver pool timeout")
	}

	opts := &redis.Options{
		Addr:         redisCfg.Addr,
		Username:     redisCfg.Username,
		Password:     redisCfg.Pwd,
		DB:           redisCfg.SocketBuck,
		DialTimeout:  redisCfg.TimeoutDial,
		ReadTimeout:  redisCfg.TimeoutRead,
		WriteTimeout: redisCfg.TimeoutWrite,
	}
	if redisCfg.PoolSizeMultiplier > 0 {
		basePoolSize := int64(10) * int64(runtime.GOMAXPROCS(0))
		if int64(redisCfg.PoolSizeMultiplier) > math.MaxInt32/basePoolSize {
			return nil, fmt.Errorf("xjb_redis: PoolSizeMultiplier exceeds driver pool size range")
		}
		opts.PoolSize = int(int64(redisCfg.PoolSizeMultiplier) * basePoolSize)
	}

	return &XJBRedis{
		cfg:         &redisCfg,
		prefix:      prefixStr,
		redisClient: redis.NewClient(opts),
	}, nil
}

// SetupRedisConnection 初始化默认单例(sync.Once 收口,并发安全)。
// 返回值为 PING 连通性告知:false 仅表示当前 PING 未通(或参数非法),单例仍已就绪,
// 后续操作由连接池懒拨号 + 自动重连;只读 ACL 账号可正常接入。
func SetupRedisConnection(redisCfg RedisConfig, prefixStr string) (success bool) {
	ownerOnce.Do(func() {
		aRedis, err := New(redisCfg, prefixStr)
		if err != nil {
			xjb_log.LogErrorf("[redis setup] error [%s]", err)
			return
		}
		OwnerRedis = aRedis
	})
	if OwnerRedis == nil {
		return false
	}
	if err := OwnerRedis.redisClient.Ping(ctx).Err(); err != nil {
		xjb_log.LogErrorf("[redis setup] ping error [%s]", err)
		return false
	}
	xjb_log.LogInfof("[redis setup] [%s]", "success")
	return true
}

// Close 关闭连接池,释放全部连接
func (gtr *XJBRedis) Close() error {
	return gtr.redisClient.Close()
}

// writeGuard ReadOnly 句柄的写防呆;返回 nil 表示允许写
func (gtr *XJBRedis) writeGuard() error {
	if gtr.cfg.ReadOnly {
		return fmt.Errorf("xjb_redis: write rejected, instance is read-only [prefix=%s]", gtr.prefix)
	}
	return nil
}

// Set 插入单条数据(持久键,无过期;需过期用 SetEX)
func (gtr *XJBRedis) Set(key string, value string) error {
	if err := gtr.writeGuard(); err != nil {
		return err
	}
	aKey := fmt.Sprintf("%s:%s", gtr.prefix, key)
	err := gtr.redisClient.Set(ctx, aKey, value, 0).Err()

	return err
}

// SetEX 插入单条数据并设置过期时间
func (gtr *XJBRedis) SetEX(key string, value string, ttl time.Duration) error {
	if err := gtr.writeGuard(); err != nil {
		return err
	}
	aKey := fmt.Sprintf("%s:%s", gtr.prefix, key)
	err := gtr.redisClient.Set(ctx, aKey, value, ttl).Err()

	return err
}

// SetNX 键不存在时才写入(SET key value NX),返回是否真的写进去了。
// ttl 为 0 = 持久键;做分布式锁必须给非 0 ttl,否则持锁方崩溃后这把锁永不释放。
// 返回 false 表示键已存在、本次未写入,不是错误。
func (gtr *XJBRedis) SetNX(key string, value string, ttl time.Duration) (bool, error) {
	if err := gtr.writeGuard(); err != nil {
		return false, err
	}
	aKey := fmt.Sprintf("%s:%s", gtr.prefix, key)

	return gtr.redisClient.SetNX(ctx, aKey, value, ttl).Result()
}

// Get 获取单条数据
func (gtr *XJBRedis) Get(key string) (string, error) {
	aKey := fmt.Sprintf("%s:%s", gtr.prefix, key)
	val, err := gtr.redisClient.Get(ctx, aKey).Result()

	return val, err
}

// Del 删除单条数据
func (gtr *XJBRedis) Del(key string) error {
	if err := gtr.writeGuard(); err != nil {
		return err
	}
	aKey := fmt.Sprintf("%s:%s", gtr.prefix, key)

	err := gtr.redisClient.Del(ctx, aKey).Err()

	return err
}

// Keys 按 pattern 查找键(pattern 支持 redis glob,如 "user:*")。
// 内部走 SCAN 迭代而非 KEYS 命令(KEYS O(N) 阻塞服务端,生产禁用);
// 语义与 KEYS 的差异:非时点快照——迭代期间新增/删除的键可能漏、结果去重后返回。
func (gtr *XJBRedis) Keys(key string) ([]string, error) {
	aKey := fmt.Sprintf("%s:%s", gtr.prefix, key)

	var cursor uint64
	seen := make(map[string]struct{})
	var keys []string
	for {
		scanKeys, newCursor, err := gtr.redisClient.Scan(ctx, cursor, aKey, 0).Result()
		if err != nil {
			return nil, err
		}
		for _, k := range scanKeys {
			if _, dup := seen[k]; !dup {
				seen[k] = struct{}{}
				keys = append(keys, k)
			}
		}
		cursor = newCursor
		if cursor == 0 {
			break
		}
	}
	return keys, nil
}
