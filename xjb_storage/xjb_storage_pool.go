package xjb_storage

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// sharedPool 是一个数据库的连接池，由使用它的各个实例共用，最后一个实例关闭时才真正关闭。
type sharedPool struct {
	users int // 由 sharedPoolsMutex 保护
	open  sync.Once
	pool  interface{}
	close func() error
	err   error
}

var (
	sharedPoolsMutex sync.Mutex
	sharedPools      = map[interface{}]*sharedPool{} // 键是引擎的完整配置
)

// usePool 返回 key 对应的连接池，没有时用 open 打开。release 归还使用权，每次取用只能调用一次。
// 打开过程不占全局锁：某个库连不上时，不会卡住其他库的打开和关闭。
func usePool[T any](key interface{}, open func() (T, func() error, error)) (pool T, release func() error, err error) {
	sharedPoolsMutex.Lock()
	shared, ok := sharedPools[key]
	if !ok {
		shared = &sharedPool{}
		sharedPools[key] = shared
	}
	shared.users++
	sharedPoolsMutex.Unlock()

	release = func() error {
		sharedPoolsMutex.Lock()
		shared.users--
		last := shared.users == 0
		if last {
			delete(sharedPools, key)
		}
		sharedPoolsMutex.Unlock()
		if last && shared.close != nil {
			return shared.close()
		}
		return nil
	}
	shared.open.Do(func() { shared.pool, shared.close, shared.err = open() })
	if shared.err != nil {
		return pool, nil, errors.Join(shared.err, release())
	}
	return shared.pool.(T), release, nil
}

// openDatabase 在共用的连接池上建立本实例自己的 GORM 句柄，实例各自注册的回调和插件互不影响。
func openDatabase(key interface{}, open func() (*gorm.DB, func() error, error)) (*gorm.DB, func() error, error) {
	base, release, err := usePool(key, open)
	if err != nil {
		return nil, nil, err
	}
	db, err := newHandle(base)
	if err != nil {
		return nil, nil, errors.Join(err, release())
	}
	return db, release, nil
}

func newHandle(base *gorm.DB) (*gorm.DB, error) {
	connPool, err := base.DB()
	if err != nil {
		return nil, err
	}
	var dialector gorm.Dialector
	switch opened := base.Dialector.(type) {
	case *mysql.Dialector:
		config := *opened.Config
		config.Conn = connPool
		dialector = mysql.New(config)
	case *postgres.Dialector:
		config := *opened.Config
		config.Conn = connPool
		dialector = postgres.New(config)
	case *sqlite.Dialector:
		dialector = sqlite.New(sqlite.Config{DriverName: opened.DriverName, DSN: opened.DSN, Conn: connPool})
	default:
		return nil, fmt.Errorf("unsupported database driver %s", base.Dialector.Name())
	}
	return gorm.Open(dialector, &gorm.Config{
		Logger: base.Logger,
		// 各数据库统一用 UTC 写自动时间列，换库后时间含义不变。
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
}

// sqliteInMemory 判断是否为内存库。私有内存库每次打开都是新库，不能共用。
func sqliteInMemory(dsn string) bool {
	path, query, _ := strings.Cut(dsn, "?")
	path = strings.TrimPrefix(path, "file:")
	return path == "" || path == ":memory:" || strings.Contains(query, "mode=memory")
}

// sqliteWaitForLock 让事务一开始就排队拿写锁。
// 缺省的事务先读后写时，遇到其他写入会立刻报 database is locked，不会等待。DSN 里已指定 _txlock 的保持原样。
func sqliteWaitForLock(dsn string) string {
	if strings.Contains(dsn, "_txlock=") {
		return dsn
	}
	if strings.Contains(dsn, "?") {
		return dsn + "&_txlock=immediate"
	}
	return dsn + "?_txlock=immediate"
}
