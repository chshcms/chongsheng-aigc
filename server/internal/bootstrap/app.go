package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/infra/database"
)

// App 应用生命周期。
type App struct {
	container *Container
	engine    http.Handler
	server    *http.Server
	role      string
}

// NewApp 构建依赖、校验模块并装配路由。
func NewApp(ctx context.Context, cfg *config.Config, role string) (*App, error) {
	container, err := NewContainer(ctx, cfg)
	if err != nil {
		return nil, err
	}
	engine := container.NewRouter()
	server := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      300 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	return &App{container: container, engine: engine, server: server, role: role}, nil
}

func (a *App) Container() *Container { return a.container }
func (a *App) Handler() http.Handler { return a.engine }

// Init 执行迁移、校验并启动模块与队列。
func (a *App) Init(ctx context.Context) error {
	modules := a.container.Registry.Modules()
	count, err := database.Migrate(ctx, a.container.DB, modules, a.container.Config.AutoMigrate)
	if err != nil {
		return err
	}
	if count > 0 {
		slog.Info("migrations applied", "count", count)
	}
	if err := a.migrateTenantDatabases(ctx); err != nil {
		return err
	}
	if err := a.container.IAM.Service().SyncPermissionCatalog(ctx, a.container.Registry.Permissions()); err != nil {
		return fmt.Errorf("sync permission catalog: %w", err)
	}
	for _, mod := range modules {
		if err := mod.Start(ctx); err != nil {
			return err
		}
	}
	// 模块启动后内置/Registry 应用已入库，再同步一次插件清单声明的权限。
	if a.container.SyncPermissions != nil {
		if err := a.container.SyncPermissions(ctx); err != nil {
			slog.Warn("sync plugin permissions failed", "error", err)
		}
	}
	if a.serveWorker() {
		if err := a.container.Queue.Start(); err != nil {
			return err
		}
		if a.container.Queue.Enabled() {
			slog.Info("queue worker started")
		}
	}
	return nil
}

func (a *App) serveHTTP() bool {
	return a.role == "" || a.role == "all" || a.role == "api"
}

func (a *App) serveWorker() bool {
	return a.role == "" || a.role == "all" || a.role == "worker"
}

// Run 启动应用并阻塞直到 ctx 取消或服务异常。
func (a *App) Run(ctx context.Context) error {
	if err := a.Init(ctx); err != nil {
		return err
	}
	errCh := make(chan error, 1)
	if a.serveHTTP() {
		go func() {
			slog.Info("http server listening", "addr", a.server.Addr, "role", a.role)
			if err := a.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
		}()
	}

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errCh:
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if a.serveHTTP() {
		if err := a.server.Shutdown(shutdownCtx); err != nil {
			slog.Warn("http shutdown error", "error", err)
		}
	}
	a.container.Queue.Stop()
	for i := len(a.container.Registry.Modules()) - 1; i >= 0; i-- {
		_ = a.container.Registry.Modules()[i].Stop(shutdownCtx)
	}
	_ = a.container.Close()
	slog.Info("application stopped")
	return runErr
}

// RoleSet 校验启动角色。
func RoleSet(role string) bool {
	switch strings.ToLower(role) {
	case "all", "api", "worker", "scheduler":
		return true
	default:
		return false
	}
}
