package cache

import (
	"context"
	"sync"
	"time"
)

type memoryEntry struct {
	value     string
	expiresAt time.Time
}

// Memory 进程内缓存，单机开发与 Redis 不可用时使用。
type Memory struct {
	mu   sync.RWMutex
	data map[string]memoryEntry
}

func NewMemory() *Memory {
	return &Memory{data: make(map[string]memoryEntry)}
}

func (m *Memory) Get(_ context.Context, key string) (string, bool, error) {
	m.mu.RLock()
	entry, ok := m.data[normalizeKey(key)]
	m.mu.RUnlock()
	if !ok {
		return "", false, nil
	}
	if !entry.expiresAt.IsZero() && time.Now().After(entry.expiresAt) {
		m.mu.Lock()
		delete(m.data, normalizeKey(key))
		m.mu.Unlock()
		return "", false, nil
	}
	return entry.value, true, nil
}

func (m *Memory) Set(_ context.Context, key, value string, ttl time.Duration) error {
	entry := memoryEntry{value: value}
	if ttl > 0 {
		entry.expiresAt = time.Now().Add(ttl)
	}
	m.mu.Lock()
	m.data[normalizeKey(key)] = entry
	m.mu.Unlock()
	return nil
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.data, normalizeKey(key))
	m.mu.Unlock()
	return nil
}

func (m *Memory) Increment(_ context.Context, key string, ttl time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key = normalizeKey(key)
	entry, ok := m.data[key]
	now := time.Now()
	if !ok || (!entry.expiresAt.IsZero() && now.After(entry.expiresAt)) {
		entry = memoryEntry{value: "1"}
		if ttl > 0 {
			entry.expiresAt = now.Add(ttl)
		}
		m.data[key] = entry
		return 1, nil
	}
	entry.value = incrementString(entry.value)
	m.data[key] = entry
	return parseInt(entry.value), nil
}

func (m *Memory) Close() error { return nil }

func incrementString(v string) string {
	n := parseInt(v) + 1
	return formatInt(n)
}
