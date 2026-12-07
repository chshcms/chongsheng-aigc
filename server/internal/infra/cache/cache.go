package cache

import (
	"context"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

// Cache 缓存接口，Redis 不可用时降级为进程内实现。
type Cache interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	Increment(ctx context.Context, key string, ttl time.Duration) (int64, error)
	Close() error
}

// NamespacedKey 生成带租户前缀的缓存键：t:{tenantCode}:{module}:{biz}。
func NamespacedKey(ctx context.Context, module, key string) string {
	if tc := core.TenantFrom(ctx); tc != nil && tc.Code != "" {
		return "t:" + tc.Code + ":" + module + ":" + key
	}
	return "platform:" + module + ":" + key
}

func normalizeKey(key string) string { return strings.TrimSpace(key) }
