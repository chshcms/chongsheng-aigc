package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/hibiken/asynq"
)

// 队列名称，按 docs/02-backend.md 11.2 约定。
const (
	QueueCritical = "critical"
	QueueDefault  = "default"
	QueueLow      = "low"
	QueueImage    = "gen:image"
	QueueVideo    = "gen:video"
	QueueAudio    = "gen:audio"
)

// ErrDisabled Redis 未配置，异步队列不可用。
var ErrDisabled = errors.New("queue disabled: redis is not configured")

// Envelope 任务信封，worker 执行前用于恢复租户上下文。
type Envelope struct {
	TenantID   string          `json:"tenantId"`
	TenantCode string          `json:"tenantCode"`
	Mode       string          `json:"mode,omitempty"`
	DBKey      string          `json:"dbKey,omitempty"`
	Platform   bool            `json:"platform"`
	Payload    json.RawMessage `json:"payload"`
}

// Handler 任务处理器。
type Handler func(ctx context.Context, payload json.RawMessage) error

// Manager 统一封装 Asynq 客户端与服务端。
type Manager struct {
	client   *asynq.Client
	server   *asynq.Server
	mux      *asynq.ServeMux
	handlers map[string]Handler
	mu       sync.RWMutex
	enabled  bool

	tenantResolver func(ctx context.Context, tenantID string) (*core.TenantContext, error)
}

func NewManager(cfg config.RedisConfig) *Manager {
	m := &Manager{handlers: make(map[string]Handler)}
	if !cfg.Enabled() {
		return m
	}
	opts := asynq.RedisClientOpt{Addr: cfg.Addr, Password: cfg.Password, DB: cfg.DB}
	m.client = asynq.NewClient(opts)
	m.mux = asynq.NewServeMux()
	m.server = asynq.NewServer(opts, asynq.Config{
		Concurrency: 10,
		Queues: map[string]int{
			QueueCritical: 6,
			QueueDefault:  4,
			QueueImage:    3,
			QueueVideo:    2,
			QueueAudio:    2,
			QueueLow:      1,
		},
	})
	m.enabled = true
	return m
}

func (m *Manager) Enabled() bool { return m.enabled }

// SetTenantResolver 注入租户解析器，worker 处理 database 模式任务时恢复完整上下文。
func (m *Manager) SetTenantResolver(fn func(ctx context.Context, tenantID string) (*core.TenantContext, error)) {
	m.tenantResolver = fn
}

func (m *Manager) Enqueue(ctx context.Context, queueName, taskType string, payload any) error {
	return m.enqueue(ctx, queueName, taskType, payload, nil)
}

// EnqueueAfter 延迟投递任务，用于失败重试退避。
func (m *Manager) EnqueueAfter(ctx context.Context, queueName, taskType string, payload any, delay time.Duration) error {
	opts := []asynq.Option{asynq.ProcessIn(delay)}
	return m.enqueue(ctx, queueName, taskType, payload, opts)
}

func (m *Manager) enqueue(ctx context.Context, queueName, taskType string, payload any, extra []asynq.Option) error {
	if !m.enabled {
		return ErrDisabled
	}
	env := Envelope{Payload: nil}
	if tc := core.TenantFrom(ctx); tc != nil {
		env.TenantID = tc.ID
		env.TenantCode = tc.Code
		env.Mode = tc.Mode
		env.DBKey = tc.DBKey
	}
	env.Platform = core.IsPlatform(ctx)
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		env.Payload = raw
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	opts := []asynq.Option{asynq.Queue(queueName), asynq.MaxRetry(3), asynq.Timeout(10 * time.Minute)}
	opts = append(opts, extra...)
	task := asynq.NewTask(taskType, raw, opts...)
	_, err = m.client.EnqueueContext(ctx, task)
	return err
}

func (m *Manager) Handle(taskType string, h Handler) {
	m.mu.Lock()
	m.handlers[taskType] = h
	m.mu.Unlock()
	if m.mux != nil {
		m.mux.HandleFunc(taskType, m.wrap(taskType, h))
	}
}

func (m *Manager) wrap(taskType string, h Handler) asynq.HandlerFunc {
	return func(ctx context.Context, task *asynq.Task) error {
		var env Envelope
		if err := json.Unmarshal(task.Payload(), &env); err != nil {
			return fmt.Errorf("%s: invalid payload: %w", taskType, err)
		}
		if env.Platform {
			ctx = core.WithPlatform(ctx)
		} else if env.TenantID != "" {
			mode := env.Mode
			if mode == "" {
				mode = "shared"
			}
			tc := &core.TenantContext{ID: env.TenantID, Code: env.TenantCode, Mode: mode, DBKey: env.DBKey}
			if mode != "shared" && m.tenantResolver != nil {
				if resolved, err := m.tenantResolver(ctx, env.TenantID); err == nil && resolved != nil {
					tc = resolved
				}
			}
			ctx = core.WithTenant(ctx, tc)
		}
		slog.InfoContext(ctx, "queue task started", "type", taskType, "tenant", env.TenantCode)
		return h(ctx, env.Payload)
	}
}

func (m *Manager) Start() error {
	if !m.enabled {
		return nil
	}
	return m.server.Start(m.mux)
}

func (m *Manager) Stop() {
	if m.enabled {
		m.server.Shutdown()
	}
}

func (m *Manager) Close() error {
	if m.client != nil {
		return m.client.Close()
	}
	return nil
}
