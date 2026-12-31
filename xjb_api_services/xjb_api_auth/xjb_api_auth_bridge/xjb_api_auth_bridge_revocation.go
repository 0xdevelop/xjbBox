package xjb_api_auth_bridge

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// XJBAPIAuthBridgeRevocationStore 保存每个用户最近一次登出的时间，签发时间早于它的外部令牌会被拒绝。
// 实现须支持并发调用；多个服务实例要使用共享存储。
type XJBAPIAuthBridgeRevocationStore interface {
	// MarkLoggedOut 记录 userID 在 at 时刻登出；retain 是记录保留时长
	// （应 >= IdP access token 最长寿命，到期自动回收）。
	MarkLoggedOut(ctx context.Context, userID string, at time.Time, retain time.Duration) error
	// LoggedOutAt 返回该用户最近一次登出时刻；无记录返回零值。
	LoggedOutAt(ctx context.Context, userID string) (time.Time, error)
}

var currentRevocation XJBAPIAuthBridgeRevocationStore

// SetupRevocation 注入吊销存储（生产实例通常给 redis 等共享存储实现；
// 本包自带 XJBAPIAuthBridgeRevocationStoreMemory 供单进程/测试）。未注入时桥接层只验签，
// 登出到令牌自然过期之间存在可用窗口（启动期日志应明示）。
func SetupRevocation(store XJBAPIAuthBridgeRevocationStore) {
	currentRevocation = store
}

// RevocationConfigured 报告吊销存储是否已装配，供启动期日志与自检使用。
func RevocationConfigured() bool { return currentRevocation != nil }

// Revoked 判断令牌是否已被登出作废。查询失败按**拒绝**处理（fail-closed）：
// 存储不可用时宁可让用户重登，也不放行可能已登出的令牌。
// iat 缺席的令牌无法判定新旧，存在登出记录时按已吊销处理（IdP 必发 iat，缺席即异常令牌）。
func Revoked(ctx context.Context, userID string, issuedAt time.Time) (bool, error) {
	if currentRevocation == nil || userID == "" {
		return false, nil
	}
	loggedOutAt, err := currentRevocation.LoggedOutAt(ctx, userID)
	if err != nil {
		return true, fmt.Errorf("revocation lookup failed: %w", err)
	}
	if loggedOutAt.IsZero() {
		return false, nil
	}
	if issuedAt.IsZero() {
		return true, nil
	}
	return issuedAt.Before(loggedOutAt), nil
}

// RevokeUserTokens 记录一次登出。由业务的登出方法在转发 IdP 成功后调用。
func RevokeUserTokens(ctx context.Context, userID string, retain time.Duration) error {
	if currentRevocation == nil || userID == "" {
		return nil
	}
	return currentRevocation.MarkLoggedOut(ctx, userID, time.Now().UTC(), retain)
}

// XJBAPIAuthBridgeRevocationStoreMemory 是进程内参考实现：单实例部署与测试可用；
// 多实例部署必须换共享存储实现（如 redis），否则各实例吊销状态不一致。
type XJBAPIAuthBridgeRevocationStoreMemory struct {
	mu      sync.RWMutex
	entries map[string]memoryRevocationEntry
}

type memoryRevocationEntry struct {
	loggedOutAt time.Time
	expiresAt   time.Time
}

func NewMemoryRevocationStore() *XJBAPIAuthBridgeRevocationStoreMemory {
	return &XJBAPIAuthBridgeRevocationStoreMemory{entries: map[string]memoryRevocationEntry{}}
}

func (s *XJBAPIAuthBridgeRevocationStoreMemory) MarkLoggedOut(_ context.Context, userID string, at time.Time, retain time.Duration) error {
	if retain <= 0 {
		retain = 24 * time.Hour
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[userID] = memoryRevocationEntry{
		loggedOutAt: at.UTC(),
		expiresAt:   time.Now().UTC().Add(retain),
	}
	return nil
}

func (s *XJBAPIAuthBridgeRevocationStoreMemory) LoggedOutAt(_ context.Context, userID string) (time.Time, error) {
	s.mu.RLock()
	entry, ok := s.entries[userID]
	s.mu.RUnlock()
	if !ok {
		return time.Time{}, nil
	}
	if time.Now().UTC().After(entry.expiresAt) {
		s.mu.Lock()
		defer s.mu.Unlock()
		entry, ok = s.entries[userID]
		if ok && !time.Now().UTC().After(entry.expiresAt) {
			return entry.loggedOutAt, nil
		}
		delete(s.entries, userID)
		return time.Time{}, nil
	}
	return entry.loggedOutAt, nil
}
