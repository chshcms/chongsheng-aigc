package tenant_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
)

func TestSiteProfileAndDomains(t *testing.T) {
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	mod := tenant.NewModule(db, nil)
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := time.Now().UTC()
	row := tenant.Tenant{ID: "t1", Code: "acme", Name: "Acme", Logo: "/storage/logo.png", AIMode: "platform", Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := db.WithContext(core.WithPlatform(context.Background())).Create(&row).Error; err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	ctx := core.WithTenant(context.Background(), &core.TenantContext{ID: "t1", Code: "acme", Name: "Acme"})

	title := "Acme AI"
	desc := "面向创作者的 AI 站点"
	allow := false
	view, err := mod.Service().UpdateSite(ctx, "t1", tenant.SiteInput{Title: &title, Description: &desc, AllowRegister: &allow})
	if err != nil {
		t.Fatalf("update site: %v", err)
	}
	if view.Title != title || view.Description != desc || view.AllowRegister {
		t.Fatalf("unexpected site view: %+v", view)
	}
	if view.Logo != row.Logo {
		t.Fatalf("logo fallback expected %q, got %q", row.Logo, view.Logo)
	}
	if allowed, err := mod.Service().AllowEndUserRegister(ctx); err != nil || allowed {
		t.Fatalf("register should be disabled: allowed=%v err=%v", allowed, err)
	}

	domain, err := mod.Service().AddDomain(ctx, "t1", tenant.DomainInput{Domain: "https://AI.Example.com/path"})
	if err != nil {
		t.Fatalf("add domain: %v", err)
	}
	if domain.Domain != "ai.example.com" || !domain.Primary || domain.Verified {
		t.Fatalf("unexpected domain: %+v", domain)
	}
	if _, err := mod.Service().AddDomain(ctx, "t1", tenant.DomainInput{Domain: "ai.example.com"}); err == nil {
		t.Fatal("duplicate domain should be rejected")
	} else if core.AsAppError(err).Code != core.CodeConflict {
		t.Fatalf("unexpected duplicate error: %v", err)
	}

	domains, err := mod.Service().ListDomains(ctx, "")
	if err != nil || len(domains) != 1 {
		t.Fatalf("list domains: len=%d err=%v", len(domains), err)
	}
	if err := mod.Service().DeleteDomain(ctx, domain.ID); err != nil {
		t.Fatalf("delete domain: %v", err)
	}
	if domains, err := mod.Service().ListDomains(ctx, "t1"); err != nil || len(domains) != 0 {
		t.Fatalf("domains should be empty: len=%d err=%v", len(domains), err)
	}
}
