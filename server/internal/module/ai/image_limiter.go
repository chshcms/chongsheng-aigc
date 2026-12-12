package ai

import (
	"context"
	"strings"
	"sync"
)

// imageConcurrency 同一厂商模型允许的并发生图数。
// 百炼（dashscope）同步生图对并发/QPS 限制较严，放开并发会触发 429，限制为 2 路更稳。
func imageConcurrency(providerKey string) int {
	if strings.EqualFold(providerKey, "dashscope") {
		return 2
	}
	return 3
}

// imageSlots 按「厂商|模型」限制并发生图请求，配合上游限流重试削峰。
type imageSlots struct {
	mu    sync.Mutex
	slots map[string]chan struct{}
}

func newImageSlots() *imageSlots {
	return &imageSlots{slots: make(map[string]chan struct{})}
}

// acquire 获取一个并发槽位，ctx 取消时返回 false。
func (s *imageSlots) acquire(ctx context.Context, key string, size int) bool {
	if s == nil {
		return true
	}
	if size < 1 {
		size = 1
	}
	s.mu.Lock()
	ch := s.slots[key]
	if ch == nil {
		ch = make(chan struct{}, size)
		s.slots[key] = ch
	}
	s.mu.Unlock()
	select {
	case ch <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *imageSlots) release(key string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	ch := s.slots[key]
	s.mu.Unlock()
	if ch == nil {
		return
	}
	select {
	case <-ch:
	default:
	}
}
