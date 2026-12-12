package storage

import (
	"context"
	"io"
	"sync"
	"time"
)

// Resolver 按请求上下文解析该站点的存储配置；返回运行时配置与错误。
// 配置为空（未覆盖）时由 Manager 回退到全局默认存储。
type Resolver func(ctx context.Context) (Config, error)

// Manager 动态存储解析器：按当前站点配置选择驱动，配置变更后自动重建，无需重启。
// 同时实现 Storage 接口，可直接注入业务模块，调用方无需感知多租户切换。
type Manager struct {
	fallback Storage
	resolve  Resolver

	mu    sync.RWMutex
	cache map[string]Storage // 按配置指纹缓存驱动实例
}

// NewManager 构造动态存储管理器，fallback 为未配置站点存储时的全局默认。
func NewManager(fallback Storage, resolve Resolver) *Manager {
	if resolve == nil {
		resolve = func(context.Context) (Config, error) { return Config{}, nil }
	}
	return &Manager{fallback: fallback, resolve: resolve, cache: make(map[string]Storage)}
}

// For 解析当前上下文对应的存储实例；未配置时回退到全局默认。
func (m *Manager) For(ctx context.Context) (Storage, error) {
	cfg, err := m.resolve(ctx)
	if err != nil {
		return &errorStorage{err: err}, nil
	}
	st, err := m.ForConfig(cfg)
	if err != nil {
		return &errorStorage{err: err}, nil
	}
	return st, nil
}

// ForConfig 按显式配置返回存储实例；空配置回退全局默认，实例按配置指纹缓存。
func (m *Manager) ForConfig(cfg Config) (Storage, error) {
	if cfg.IsEmpty() {
		return m.fallback, nil
	}
	fp := cfg.Fingerprint()
	m.mu.RLock()
	if st, ok := m.cache[fp]; ok {
		m.mu.RUnlock()
		return st, nil
	}
	m.mu.RUnlock()
	st, err := Build(cfg)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if exist, ok := m.cache[fp]; ok {
		st = exist
	} else {
		m.cache[fp] = st
	}
	m.mu.Unlock()
	return st, nil
}

func (m *Manager) Put(ctx context.Context, path string, r io.Reader, size int64, contentType string) error {
	st, err := m.For(ctx)
	if err != nil {
		return err
	}
	return st.Put(ctx, path, r, size, contentType)
}

func (m *Manager) Get(ctx context.Context, path string) (io.ReadCloser, error) {
	st, err := m.For(ctx)
	if err != nil {
		return nil, err
	}
	return st.Get(ctx, path)
}

func (m *Manager) Delete(ctx context.Context, path string) error {
	st, err := m.For(ctx)
	if err != nil {
		return err
	}
	return st.Delete(ctx, path)
}

func (m *Manager) URL(ctx context.Context, path string, ttl time.Duration) (string, error) {
	st, err := m.For(ctx)
	if err != nil {
		return "", err
	}
	return st.URL(ctx, path, ttl)
}

// errorStorage 将构造期错误延迟到具体操作时返回，避免静默回退掩盖配置错误。
type errorStorage struct{ err error }

func (e *errorStorage) Put(context.Context, string, io.Reader, int64, string) error { return e.err }
func (e *errorStorage) Get(context.Context, string) (io.ReadCloser, error) {
	return nil, e.err
}
func (e *errorStorage) Delete(context.Context, string) error { return e.err }
func (e *errorStorage) URL(context.Context, string, time.Duration) (string, error) {
	return "", e.err
}
