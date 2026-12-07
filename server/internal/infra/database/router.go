package database

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// Router 按租户隔离模式路由数据库连接。
// shared 使用默认连接池；schema 使用 search_path（SQLite 开发环境退化为独立文件）；
// database 使用租户独立 DSN 的懒加载连接池。
type Router struct {
	cfg   config.DBConfig
	max   int
	mu    sync.Mutex
	pools map[string]*gorm.DB
	order []string
}

func NewRouter(cfg config.DBConfig) *Router {
	return &Router{cfg: cfg, max: 50, pools: make(map[string]*gorm.DB)}
}

var defaultRouter *Router

// SetDefaultRouter 注册全局路由，供 database.Scoped 使用。
func SetDefaultRouter(r *Router) { defaultRouter = r }

// DefaultRouter 返回全局路由。
func DefaultRouter() *Router { return defaultRouter }

// Pool 获取/创建命名连接池。
func (r *Router) Pool(key, dsn string) (*gorm.DB, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if db, ok := r.pools[key]; ok {
		return db, nil
	}
	db, err := OpenDSN(r.cfg.Driver, dsn)
	if err != nil {
		return nil, err
	}
	if len(r.order) >= r.max {
		oldest := r.order[0]
		r.order = r.order[1:]
		if old, ok := r.pools[oldest]; ok {
			if sqlDB, err := old.DB(); err == nil {
				_ = sqlDB.Close()
			}
			delete(r.pools, oldest)
		}
	}
	r.pools[key] = db
	r.order = append(r.order, key)
	return db, nil
}

// For 返回租户对应的数据库连接。
func (r *Router) For(tc *core.TenantContext) (*gorm.DB, error) {
	switch tc.Mode {
	case "schema":
		dsn, err := r.SchemaDSN(tc.DBKey)
		if err != nil {
			return nil, err
		}
		return r.Pool("schema:"+tc.DBKey, dsn)
	case "database":
		if strings.TrimSpace(tc.DSN) == "" {
			return nil, fmt.Errorf("tenant %s missing database dsn", tc.Code)
		}
		return r.Pool("db:"+tc.ID, tc.DSN)
	default:
		return nil, fmt.Errorf("tenant mode %q has no dedicated connection", tc.Mode)
	}
}

// SchemaDSN 生成 schema 模式连接串。SQLite 开发环境退化为独立文件库。
func (r *Router) SchemaDSN(schema string) (string, error) {
	if schema == "" {
		return "", fmt.Errorf("schema name is empty")
	}
	switch r.cfg.Driver {
	case "sqlite":
		path := filepath.Join("data", "tenants", schema+".db")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		return "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", nil
	case "postgres":
		return postgresSearchPath(r.cfg.DSN, schema)
	default:
		return "", fmt.Errorf("schema isolation requires postgres, current driver is %s", r.cfg.Driver)
	}
}

func postgresSearchPath(dsn, schema string) (string, error) {
	options := "search_path=" + schema + ",public"
	if strings.Contains(dsn, "://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return "", fmt.Errorf("parse postgres dsn: %w", err)
		}
		q := u.Query()
		q.Set("search_path", schema+",public")
		u.RawQuery = q.Encode()
		return u.String(), nil
	}
	return dsn + " " + options, nil
}

// Remove 关闭并移除指定连接池，用于站点删除后释放连接。
func (r *Router) Remove(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if db, ok := r.pools[key]; ok {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		delete(r.pools, key)
	}
	order := make([]string, 0, len(r.order))
	for _, k := range r.order {
		if k != key {
			order = append(order, k)
		}
	}
	r.order = order
}

// Close 关闭全部租户连接池。
func (r *Router) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, db := range r.pools {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		delete(r.pools, key)
	}
	r.order = nil
	return nil
}

// Scoped 按租户上下文选择连接。schema/database 模式返回独立连接，shared 返回默认连接。
func Scoped(ctx context.Context, db *gorm.DB) *gorm.DB {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.Mode == "" || tc.Mode == "shared" {
		return db.WithContext(ctx)
	}
	router := DefaultRouter()
	if router == nil {
		return db.WithContext(ctx)
	}
	routed, err := router.For(tc)
	if err != nil {
		tx := db.WithContext(ctx)
		_ = tx.AddError(err)
		return tx
	}
	return routed.WithContext(ctx)
}
