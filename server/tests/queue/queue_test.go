package queue_test

import (
	"context"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/queue"
)

func TestEnqueueErrorPathsWithoutRedis(t *testing.T) {
	m := queue.NewManager(config.RedisConfig{Addr: "127.0.0.1:1"})
	if !m.Enabled() {
		t.Fatal("client/server should be constructed when redis addr is set")
	}
	defer func() { _ = m.Close() }()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tenantCtx := core.WithTenant(ctx, &core.TenantContext{ID: "t1", Code: "demo", Mode: "database", DBKey: "db_t1"})
	tenantCtx = core.WithPlatform(tenantCtx)

	if err := m.Enqueue(tenantCtx, queue.QueueDefault, "demo:task", map[string]string{"a": "b"}); err == nil {
		t.Fatal("cancelled context should fail enqueue")
	}
	if err := m.EnqueueAfter(tenantCtx, queue.QueueLow, "demo:task", nil, time.Second); err == nil {
		t.Fatal("cancelled context should fail delayed enqueue")
	}
	// 无法序列化的载荷应在触达 Redis 之前返回错误。
	if err := m.Enqueue(context.Background(), queue.QueueDefault, "demo:task", make(chan int)); err == nil {
		t.Fatal("unmarshalable payload should fail")
	}
}

func TestQueueNames(t *testing.T) {
	if queue.QueueCritical != "critical" || queue.QueueDefault != "default" || queue.QueueLow != "low" {
		t.Fatal("unexpected queue names")
	}
	if queue.QueueImage != "gen:image" || queue.QueueVideo != "gen:video" || queue.QueueAudio != "gen:audio" {
		t.Fatal("unexpected generation queue names")
	}
}
