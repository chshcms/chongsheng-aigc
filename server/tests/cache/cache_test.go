package cache_test

import (
	"context"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
)

func TestNamespacedKey(t *testing.T) {
	ctx := context.Background()
	if got := cache.NamespacedKey(ctx, "iam", "token:1"); got != "platform:iam:token:1" {
		t.Fatalf("platform key = %q", got)
	}

	tenantCtx := core.WithTenant(ctx, &core.TenantContext{ID: "t1", Code: "demo"})
	if got := cache.NamespacedKey(tenantCtx, "iam", "token:1"); got != "t:demo:iam:token:1" {
		t.Fatalf("tenant key = %q", got)
	}

	emptyCode := core.WithTenant(ctx, &core.TenantContext{ID: "t1"})
	if got := cache.NamespacedKey(emptyCode, "iam", "k"); got != "platform:iam:k" {
		t.Fatalf("empty tenant code key = %q", got)
	}
}

func TestMemoryBasic(t *testing.T) {
	ctx := context.Background()
	m := cache.NewMemory()

	if _, ok, err := m.Get(ctx, "missing"); ok || err != nil {
		t.Fatalf("missing key: ok=%v err=%v", ok, err)
	}
	if err := m.Set(ctx, " k ", " v ", 0); err != nil {
		t.Fatalf("set: %v", err)
	}
	val, ok, err := m.Get(ctx, "k")
	if err != nil || !ok || val != " v " {
		t.Fatalf("get = %q/%v/%v", val, ok, err)
	}
	if err := m.Delete(ctx, "k"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok, _ := m.Get(ctx, "k"); ok {
		t.Fatal("key should be deleted")
	}
	if err := m.Delete(ctx, "k"); err != nil {
		t.Fatalf("delete missing key: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestMemoryExpiry(t *testing.T) {
	ctx := context.Background()
	m := cache.NewMemory()
	if err := m.Set(ctx, "exp", "1", 20*time.Millisecond); err != nil {
		t.Fatalf("set: %v", err)
	}
	if _, ok, _ := m.Get(ctx, "exp"); !ok {
		t.Fatal("entry should be present before ttl")
	}
	time.Sleep(50 * time.Millisecond)
	if _, ok, _ := m.Get(ctx, "exp"); ok {
		t.Fatal("entry should expire")
	}

	// 过期条目在 Increment 时重新计数。
	m = cache.NewMemory()
	_ = m.Set(ctx, "counter", "9", 20*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	if n, err := m.Increment(ctx, "counter", time.Minute); err != nil || n != 1 {
		t.Fatalf("increment after expiry = %d/%v", n, err)
	}
}

func TestMemoryIncrement(t *testing.T) {
	ctx := context.Background()
	m := cache.NewMemory()
	if n, err := m.Increment(ctx, " k ", time.Minute); err != nil || n != 1 {
		t.Fatalf("first increment = %d/%v", n, err)
	}
	if n, err := m.Increment(ctx, "k", time.Minute); err != nil || n != 2 {
		t.Fatalf("second increment = %d/%v", n, err)
	}
	val, ok, _ := m.Get(ctx, "k")
	if !ok || val != "2" {
		t.Fatalf("value = %q/%v", val, ok)
	}
}

func TestNewFallsBackToMemory(t *testing.T) {
	if _, ok := cache.New(config.RedisConfig{}).(*cache.Memory); !ok {
		t.Fatal("disabled redis should use memory cache")
	}
	// 非法端口导致 Ping 失败，应降级为内存实现。
	fallback := cache.New(config.RedisConfig{Addr: "127.0.0.1:99999"})
	if _, ok := fallback.(*cache.Memory); !ok {
		t.Fatalf("unreachable redis should fall back to memory, got %T", fallback)
	}
	_ = fallback.Close()
}

func TestRedisErrorPaths(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	r := cache.NewRedis(config.RedisConfig{Addr: "127.0.0.1:6379"})
	if _, ok, err := r.Get(ctx, "k"); err == nil || ok {
		t.Fatalf("expected get error, got ok=%v err=%v", ok, err)
	}
	if err := r.Set(ctx, "k", "v", time.Minute); err == nil {
		t.Fatal("expected set error")
	}
	if err := r.Delete(ctx, "k"); err == nil {
		t.Fatal("expected delete error")
	}
	if _, err := r.Increment(ctx, "k", time.Minute); err == nil {
		t.Fatal("expected increment error")
	}
	if err := r.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}
