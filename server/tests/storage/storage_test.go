package storage_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
)

func TestLocalRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := storage.NewLocal(dir, "")
	ctx := context.Background()

	if err := store.Put(ctx, "/tenants/t1/docs/a.txt", strings.NewReader("hello"), 5, "text/plain"); err != nil {
		t.Fatalf("put: %v", err)
	}
	rc, err := store.Get(ctx, "tenants/t1/docs/a.txt")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	body, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(body) != "hello" {
		t.Fatalf("body = %q", body)
	}

	url, err := store.URL(ctx, "/tenants/t1/docs/a.txt", time.Minute)
	if err != nil {
		t.Fatalf("url: %v", err)
	}
	if url != "/storage/tenants/t1/docs/a.txt" {
		t.Fatalf("url = %q", url)
	}

	if err := store.Delete(ctx, "tenants/t1/docs/a.txt"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.Get(ctx, "tenants/t1/docs/a.txt"); err == nil {
		t.Fatal("expected error for deleted object")
	}
}

func TestLocalURLWithPublicBase(t *testing.T) {
	store := storage.NewLocal(t.TempDir(), "https://static.example.com/")
	url, err := store.URL(context.Background(), "a/b.png", 0)
	if err != nil {
		t.Fatalf("url: %v", err)
	}
	if url != "https://static.example.com/a/b.png" {
		t.Fatalf("url = %q", url)
	}
}

func TestNewStorage(t *testing.T) {
	store, err := storage.New(config.StorageConfig{Driver: "local", LocalRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, ok := store.(*storage.Local); !ok {
		t.Fatalf("expected local storage, got %T", store)
	}
}

func TestBuildRejectsIncompleteCloudConfig(t *testing.T) {
	// 云存储缺少 region/endpoint/bucket 时应直接返回错误，不发起网络请求。
	if _, err := storage.Build(storage.Config{Driver: storage.DriverOSS}); err == nil {
		t.Fatal("oss without region/endpoint/bucket should be rejected")
	}
	if _, err := storage.Build(storage.Config{Driver: storage.DriverCOS, Region: "ap-guangzhou"}); err == nil {
		t.Fatal("cos without bucket should be rejected")
	}
}

func TestManagerFallback(t *testing.T) {
	fallback := storage.NewLocal(t.TempDir(), "")
	called := false
	mgr := storage.NewManager(fallback, func(ctx context.Context) (storage.Config, error) {
		called = true
		return storage.Config{}, nil // 未配置 → 回退
	})
	ctx := context.Background()
	st, err := mgr.For(ctx)
	if err != nil {
		t.Fatalf("for: %v", err)
	}
	if st != fallback {
		t.Fatal("expected fallback storage")
	}
	if !called {
		t.Fatal("resolver should be invoked")
	}
	// 相同配置应复用缓存实例；配置指纹变化后重建新实例。
	seq := 0
	dynamic := storage.NewManager(fallback, func(ctx context.Context) (storage.Config, error) {
		seq++
		if seq <= 2 {
			return storage.Config{Driver: storage.DriverLocal}, nil
		}
		return storage.Config{Driver: storage.DriverLocal, Region: "x"}, nil
	})
	a, _ := dynamic.For(ctx)
	b, _ := dynamic.For(ctx)
	c, _ := dynamic.For(ctx)
	if a != b {
		t.Fatal("same fingerprint should reuse cached instance")
	}
	if a == c {
		t.Fatal("changed fingerprint should rebuild instance")
	}
}

func TestTenantObjectPath(t *testing.T) {
	ctx := context.Background()
	month := time.Now().UTC().Format("200601")

	if got := storage.TenantObjectPath(ctx, "iam", "/file-1/", ".PNG"); got != "platform/iam/"+month+"/file-1.png" {
		t.Fatalf("platform path = %q", got)
	}
	tenantCtx := core.WithTenant(ctx, &core.TenantContext{ID: "t1", Code: "demo"})
	if got := storage.TenantObjectPath(tenantCtx, "/media/", "file-2", "jpg"); got != "tenants/t1/media/"+month+"/file-2.jpg" {
		t.Fatalf("tenant path = %q", got)
	}
	if got := storage.TenantObjectPath(tenantCtx, "", "file-3", ""); got != "tenants/t1/"+month+"/file-3" {
		t.Fatalf("path without module/ext = %q", got)
	}
	emptyIDTenant := core.WithTenant(ctx, &core.TenantContext{Code: "demo"})
	if got := storage.TenantObjectPath(emptyIDTenant, "m", "f", "txt"); !strings.HasPrefix(got, "platform/m/") {
		t.Fatalf("tenant without id should use platform prefix, got %q", got)
	}
}
