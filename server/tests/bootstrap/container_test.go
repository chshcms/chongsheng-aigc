package bootstrap_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/bootstrap"
	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
)

func newBootstrapConfig(t *testing.T) *config.Config {
	t.Helper()
	root := t.TempDir()
	return &config.Config{
		Env:         "test",
		AutoMigrate: true,
		HTTP:        config.HTTPConfig{Addr: "127.0.0.1:0"},
		DB: config.DBConfig{
			Driver: "sqlite",
			DSN:    "file:" + filepath.ToSlash(filepath.Join(root, "base.db")) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)",
		},
		JWT: config.JWTConfig{
			Secret: strings.Repeat("k", 32), Issuer: "test",
			AccessTTL: time.Hour, RefreshTTL: 24 * time.Hour,
		},
		Crypto:  config.CryptoConfig{MasterKey: strings.Repeat("m", 32)},
		Storage: config.StorageConfig{Driver: "local", LocalRoot: filepath.Join(root, "storage")},
		Tenant:  config.TenantConfig{AdminPassword: "pass123"},
	}
}

func TestContainerAssembly(t *testing.T) {
	t.Setenv("CS_MARKET_REGISTRY_URL", "")
	t.Setenv("CS_MARKET_REGISTRY_SECRET", "")
	cfg := newBootstrapConfig(t)
	container, err := bootstrap.NewContainer(context.Background(), cfg)
	if err != nil {
		t.Fatalf("new container: %v", err)
	}
	t.Cleanup(func() {
		_ = container.Close()
		database.SetDefaultRouter(nil)
	})
	if container.Config != cfg || container.DB == nil || container.Cache == nil || container.Queue == nil ||
		container.Storage == nil || container.JWT == nil || container.Menus == nil || container.Registry == nil ||
		container.Tenant == nil || container.IAM == nil || container.Router == nil || container.Cipher == nil {
		t.Fatalf("container fields not wired: %+v", container)
	}
	if len(container.Registry.Modules()) == 0 || len(container.Registry.Permissions()) == 0 || len(container.Registry.Menus()) == 0 {
		t.Fatalf("registry aggregation empty: modules=%d perms=%d menus=%d",
			len(container.Registry.Modules()), len(container.Registry.Permissions()), len(container.Registry.Menus()))
	}
	if len(container.Registry.Registrar().All()) == 0 {
		t.Fatal("no routes registered")
	}

	router := container.NewRouter()
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/healthz", http.StatusOK},
		{"/api/metrics", http.StatusOK},
		{"/api/readyz", http.StatusOK},
		{"/api/not-found", http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != tc.want {
			t.Fatalf("%s status=%d want=%d body=%s", tc.path, w.Code, tc.want, w.Body.String())
		}
	}
}

func TestContainerErrors(t *testing.T) {
	t.Run("unsupported driver", func(t *testing.T) {
		cfg := newBootstrapConfig(t)
		cfg.DB.Driver = "oracle"
		if _, err := bootstrap.NewContainer(context.Background(), cfg); err == nil {
			t.Fatal("unsupported driver should fail")
		}
	})
	t.Run("invalid master key", func(t *testing.T) {
		cfg := newBootstrapConfig(t)
		// 使用内存库避免错误路径遗留的文件句柄影响临时目录清理。
		cfg.DB.DSN = "file:container_invalid_key?mode=memory&cache=shared"
		cfg.Crypto.MasterKey = "short"
		if _, err := bootstrap.NewContainer(context.Background(), cfg); err == nil {
			t.Fatal("invalid master key should fail")
		}
	})
}

func TestAppInitAndRun(t *testing.T) {
	t.Setenv("CS_MARKET_REGISTRY_URL", "")
	t.Setenv("CS_MARKET_REGISTRY_SECRET", "")
	cfg := newBootstrapConfig(t)
	app, err := bootstrap.NewApp(context.Background(), cfg, "scheduler")
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	if app.Container() == nil || app.Handler() == nil {
		t.Fatal("app not assembled")
	}
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/healthz", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("app handler healthz=%d body=%s", w.Code, w.Body.String())
	}
	if err := app.Init(context.Background()); err != nil {
		t.Fatalf("init: %v", err)
	}

	// scheduler 角色不监听端口；迁移已完成后 Run 可快速进入优雅退出。
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := app.Run(ctx); err != nil {
		t.Fatalf("run: %v", err)
	}
	database.SetDefaultRouter(nil)
}

func TestRoleSet(t *testing.T) {
	for _, role := range []string{"all", "api", "worker", "scheduler", "ALL", "Worker"} {
		if !bootstrap.RoleSet(role) {
			t.Fatalf("role %q should be valid", role)
		}
	}
	for _, role := range []string{"", "bad", "cron"} {
		if bootstrap.RoleSet(role) {
			t.Fatalf("role %q should be invalid", role)
		}
	}
}

func TestRegistryMenusAndRegistrar(t *testing.T) {
	m1 := &fakeModule{name: "a", perms: []core.Permission{{Code: "a:read"}}}
	m1.routes = []fakeRoute{{core.AudienceAdmin, http.MethodGet, "/items"}}
	m2 := &fakeModule{name: "b"}
	registry := bootstrap.NewRegistry(m1, m2)
	if len(registry.Modules()) != 2 {
		t.Fatalf("modules = %d", len(registry.Modules()))
	}
	if len(registry.Permissions()) != 1 {
		t.Fatalf("permissions = %d", len(registry.Permissions()))
	}
	_ = registry.Menus()
	if len(registry.Registrar().All()) != 1 {
		t.Fatalf("routes = %d", len(registry.Registrar().All()))
	}
}
