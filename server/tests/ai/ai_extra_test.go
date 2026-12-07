package ai_test

import (
	"context"
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/ai"
)

// TestPlatformProviderSaveValidationAndAccess 验证厂商保存校验、密钥脱敏与接入概览。
func TestPlatformProviderSaveValidationAndAccess(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx

	if _, err := svc.SavePlatformProvider(ctx, ai.SaveProviderInput{}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("缺少厂商标识应拒绝: %v", err)
	}
	if _, err := svc.SavePlatformProvider(ctx, ai.SaveProviderInput{ProviderKey: "unknown"}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("未知厂商应拒绝: %v", err)
	}

	view, err := svc.SavePlatformProvider(ctx, ai.SaveProviderInput{
		ProviderKey: "openai", APIKey: "sk-platform-12345678",
	})
	if err != nil {
		t.Fatalf("save platform provider: %v", err)
	}
	if view.BaseURL != "https://api.openai.com/v1" || !view.HasAPIKey ||
		view.APIKeyMasked != "sk-p****5678" || len(view.Models) == 0 || view.Scope != "platform" {
		t.Fatalf("平台厂商视图异常: %+v", view)
	}

	access, err := svc.Access(ctx)
	if err != nil {
		t.Fatalf("access: %v", err)
	}
	if access.AIMode != "platform" || access.BYOKEditable || access.ProviderCount != 1 ||
		len(access.TenantProviders) != 0 || !contains(access.Capabilities, ai.CapChat) {
		t.Fatalf("接入概览异常: %+v", access)
	}
	if _, err := svc.Access(context.Background()); err == nil ||
		core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("缺少租户上下文应报错: %v", err)
	}

	enabled := false
	disabled, err := svc.SavePlatformProvider(ctx, ai.SaveProviderInput{ProviderKey: "openai", Enabled: &enabled})
	if err != nil {
		t.Fatalf("disable provider: %v", err)
	}
	if disabled.Enabled || !disabled.HasAPIKey {
		t.Fatalf("禁用后应保留密钥且关闭启用: %+v", disabled)
	}
	if access, err := svc.Access(ctx); err != nil || len(access.Capabilities) != 0 {
		t.Fatalf("禁用厂商后能力应为空: %+v err=%v", access, err)
	}
}
