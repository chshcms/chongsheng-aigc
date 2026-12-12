package ai_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/infra/queue"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
	"github.com/chongsheng-aigc/server/internal/module/ai"
	"gorm.io/gorm"
)

type aiEnv struct {
	svc *ai.Service
	mod *ai.Module
	db  *gorm.DB
	ctx context.Context
}

func setupAI(t *testing.T) *aiEnv {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	key := []byte("0123456789abcdef0123456789abcdef")
	cipher, err := core.NewCipher(key)
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	st, err := storage.New(config.StorageConfig{Driver: "local", LocalRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("storage: %v", err)
	}
	mod := ai.NewModule(db, cipher, queue.NewManager(config.RedisConfig{}), st, cache.New(config.RedisConfig{}))
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ctx := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t1", Code: "alpha", Name: "alpha", Mode: "shared", AIMode: "platform",
	})
	return &aiEnv{svc: mod.Service(), mod: mod, db: db, ctx: ctx}
}

func contains(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func TestCatalogSeeded(t *testing.T) {
	env := setupAI(t)
	svc := env.svc
	list, err := svc.ListCatalog(context.Background(), ai.CapChat)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if len(list) < 5 {
		t.Fatalf("expected seeded catalog, got %d", len(list))
	}
	if len(list[0].Models) == 0 {
		t.Fatalf("catalog entry missing models: %+v", list[0])
	}
}

func TestChatMockStreamAndUsage(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx
	auth := &core.AuthContext{SubjectType: core.SubjectMember, SubjectID: "m1"}
	sess, err := svc.PrepareChat(ctx, ai.ChatInput{
		RequestID: "req-chat-1",
		UserID:    "m1",
		Messages: []ai.ChatMessage{
			{Role: "system", Content: "你是助手"},
			{Role: "user", Content: "你好，介绍一下自己"},
		},
	})
	if err != nil {
		t.Fatalf("prepare chat: %v", err)
	}
	if sess.ProviderKey != "mock" {
		t.Fatalf("expected mock provider fallback, got %s", sess.ProviderKey)
	}
	var content strings.Builder
	var usage *ai.Usage
	for chunk := range sess.Chunks {
		content.WriteString(chunk.Delta)
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
	}
	if content.Len() == 0 || usage == nil {
		t.Fatalf("mock stream incomplete, content=%q usage=%v", content.String(), usage)
	}
	if err := svc.CompleteChat(ctx, sess, auth, content.String(), "", usage); err != nil {
		t.Fatalf("complete chat: %v", err)
	}
	msgs, total, err := svc.ListMessages(ctx, sess.ConversationID, core.PageQuery{Page: 1, PageSize: 20}, nil)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if total != 2 || len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", total)
	}
	var usageRows int64
	if err := env.db.WithContext(ctx).Model(&ai.UsageLog{}).Count(&usageRows).Error; err != nil {
		t.Fatalf("count usage: %v", err)
	}
	if usageRows != 1 {
		t.Fatalf("expected 1 usage row, got %d", usageRows)
	}
}

func TestImageTaskIdempotentAndAsset(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx
	in := ai.CreateImageInput{Prompt: "一只在星空下奔跑的柴犬", RequestID: "req-img-1", N: 1}
	task, created, err := svc.CreateImageTask(ctx, in)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if !created || task.ID == "" {
		t.Fatalf("expected new task, got %+v", task)
	}
	again, createdAgain, err := svc.CreateImageTask(ctx, in)
	if err != nil {
		t.Fatalf("create task again: %v", err)
	}
	if createdAgain || again.ID != task.ID {
		t.Fatalf("expected idempotent task, got %s vs %s", again.ID, task.ID)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		view, err := svc.GetTask(ctx, task.ID, nil)
		if err != nil {
			t.Fatalf("get task: %v", err)
		}
		if view.Status == ai.TaskSucceeded {
			if len(view.Assets) != 1 || !strings.HasPrefix(view.Assets[0].URL, "/api/media/") {
				t.Fatalf("unexpected assets: %+v", view.Assets)
			}
			return
		}
		if view.Status == ai.TaskFailed {
			t.Fatalf("task failed: %s", view.ErrorMsg)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("task did not finish in time")
}

func TestTenantProviderRequiresBYOK(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx
	enabled := true
	_, err := svc.SaveTenantProvider(ctx, ai.SaveProviderInput{
		ProviderKey: "openai", APIKey: "sk-test", Enabled: &enabled,
	})
	if err == nil {
		t.Fatalf("expected ai mode limitation for platform tenant")
	}
	appErr, ok := err.(*core.AppError)
	if !ok || appErr.Code != core.CodeAIModeImmutable {
		t.Fatalf("expected 30007, got %v", err)
	}

	byokCtx := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t2", Code: "beta", Name: "beta", Mode: "shared", AIMode: "byok",
	})
	view, err := svc.SaveTenantProvider(byokCtx, ai.SaveProviderInput{
		ProviderKey: "openai", APIKey: "sk-test-123456", Enabled: &enabled,
	})
	if err != nil {
		t.Fatalf("save tenant provider: %v", err)
	}
	if !view.HasAPIKey || !strings.Contains(view.APIKeyMasked, "****") {
		t.Fatalf("expected masked key, got %+v", view)
	}
}
