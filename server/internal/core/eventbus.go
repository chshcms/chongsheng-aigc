package core

import (
	"context"
	"log/slog"
	"sync"
)

// Event 领域事件，命名规范 {domain}.{entity}.{action}。
type Event struct {
	Name    string
	Payload any
}

// EventHandler 事件处理器。
type EventHandler func(ctx context.Context, evt Event) error

// EventBus 进程内事件总线（同步分发 + 异步订阅）。
type EventBus struct {
	mu       sync.RWMutex
	handlers map[string][]EventHandler
}

func NewEventBus() *EventBus {
	return &EventBus{handlers: make(map[string][]EventHandler)}
}

func (b *EventBus) Subscribe(name string, handler EventHandler) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handlers[name] = append(b.handlers[name], handler)
}

// Publish 同步分发；单个处理器失败不影响其他处理器。
func (b *EventBus) Publish(ctx context.Context, evt Event) {
	b.mu.RLock()
	handlers := append([]EventHandler(nil), b.handlers[evt.Name]...)
	b.mu.RUnlock()
	for _, h := range handlers {
		if err := h(ctx, evt); err != nil {
			slog.ErrorContext(ctx, "event handler failed", "event", evt.Name, "error", err)
		}
	}
}
