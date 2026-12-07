package decoration_test

import (
	"context"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/decoration"
)

func setupDecoration(t *testing.T) (*decoration.Service, context.Context) {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	mod := decoration.NewModule(db)
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ctx := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t1", Code: "alpha", Name: "Alpha", Mode: "shared", AIMode: "platform",
	})
	return mod.Service(), ctx
}

func TestDefaultPagesAndLifecycle(t *testing.T) {
	svc, ctx := setupDecoration(t)
	pages, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(pages) != 10 {
		t.Fatalf("expected 10 default pages, got %d", len(pages))
	}
	var home decoration.View
	for _, item := range pages {
		if item.Key == "home" && item.Terminal == decoration.TemplateTerminalWAP {
			home = item
		}
	}
	if home.ID == "" || len(home.Blocks) == 0 {
		t.Fatalf("home page not seeded: %+v", home)
	}
	if _, err := svc.PublicPage(ctx, "home"); err == nil {
		t.Fatalf("expected public 404 before publish")
	}

	saved, err := svc.Save(ctx, home.ID, decoration.PageInput{
		Title: "首页",
		Blocks: []decoration.Block{
			{Type: "hero", Props: map[string]any{"title": "第一版"}},
			{Type: "richText", Props: map[string]any{"content": "正文"}},
		},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if len(saved.Blocks) != 2 || saved.Blocks[0].ID == "" {
		t.Fatalf("unexpected saved blocks: %+v", saved.Blocks)
	}
	if _, err := svc.Publish(ctx, home.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	pub, err := svc.PublicPage(ctx, "home")
	if err != nil || pub.Version != 1 {
		t.Fatalf("public page: %+v (%v)", pub, err)
	}

	if _, err := svc.Save(ctx, home.ID, decoration.PageInput{
		Title:  "首页",
		Blocks: []decoration.Block{{Type: "hero", Props: map[string]any{"title": "第二版"}}},
	}); err != nil {
		t.Fatalf("save v2: %v", err)
	}
	if _, err := svc.Publish(ctx, home.ID); err != nil {
		t.Fatalf("publish v2: %v", err)
	}
	versions, err := svc.Versions(ctx, home.ID)
	if err != nil || len(versions) != 2 {
		t.Fatalf("expected 2 versions, got %d (%v)", len(versions), err)
	}
	rolled, err := svc.Rollback(ctx, home.ID, 1)
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if rolled.CurrentVersion != 1 || len(rolled.Blocks) != 2 {
		t.Fatalf("unexpected rollback: v%d blocks=%d", rolled.CurrentVersion, len(rolled.Blocks))
	}
	if err := svc.Delete(ctx, home.ID); err == nil {
		t.Fatalf("expected home delete rejected")
	}
	menu, err := svc.PublicMenu(ctx)
	if err != nil || len(menu) != 1 {
		t.Fatalf("expected 1 published page, got %d (%v)", len(menu), err)
	}
}

func TestGrayReleaseAndDuplicate(t *testing.T) {
	svc, ctx := setupDecoration(t)
	pages, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var home decoration.View
	for _, item := range pages {
		if item.Key == "home" && item.Terminal == decoration.TemplateTerminalWAP {
			home = item
		}
	}
	if _, err := svc.Save(ctx, home.ID, decoration.PageInput{
		Title:  "首页",
		Blocks: []decoration.Block{{Type: "hero", Props: map[string]any{"title": "v1"}}},
	}); err != nil {
		t.Fatalf("save v1: %v", err)
	}
	if _, err := svc.Publish(ctx, home.ID); err != nil {
		t.Fatalf("publish v1: %v", err)
	}
	if _, err := svc.Save(ctx, home.ID, decoration.PageInput{
		Title:  "首页",
		Blocks: []decoration.Block{{Type: "hero", Props: map[string]any{"title": "v2"}}, {Type: "richText", Props: map[string]any{"content": "灰度"}}},
	}); err != nil {
		t.Fatalf("save v2: %v", err)
	}
	published, err := svc.PublishWithRollout(ctx, home.ID, 50)
	if err != nil {
		t.Fatalf("gray publish: %v", err)
	}
	if published.GrayPercent != 50 || published.CurrentVersion != 1 {
		t.Fatalf("unexpected gray publish: percent=%d version=%d", published.GrayPercent, published.CurrentVersion)
	}
	visitor := "visitor-1"
	view, err := svc.PublicPageFor(ctx, "home", visitor)
	if err != nil {
		t.Fatalf("public: %v", err)
	}
	if view.Gray {
		if view.Version != 2 || len(view.Blocks) != 2 {
			t.Fatalf("expected gray draft, view=%+v", view)
		}
	} else if view.Version != 1 || len(view.Blocks) != 1 {
		t.Fatalf("expected stable version, view=%+v", view)
	}

	dup, err := svc.Duplicate(ctx, home.ID, "home-copy", "")
	if err != nil {
		t.Fatalf("duplicate: %v", err)
	}
	if dup.Key != "home-copy" || dup.Status != decoration.StatusDraft || len(dup.Blocks) != 2 || dup.CurrentVersion != 0 {
		t.Fatalf("unexpected duplicate: %+v", dup)
	}
	if dup.Blocks[0].ID == home.Blocks[0].ID {
		t.Fatalf("duplicate blocks should have new ids")
	}
	if _, err := svc.Duplicate(ctx, home.ID, "home-copy", ""); err == nil {
		t.Fatalf("expected duplicate key rejected")
	}
	if _, err := svc.PublicPage(ctx, "home-copy"); err == nil {
		t.Fatalf("duplicated page should stay draft")
	}
	if _, err := svc.PublishWithRollout(ctx, home.ID, 101); err == nil {
		t.Fatalf("expected invalid gray percent rejected")
	}
}

// 应用装修页（app-<编码>）应指向统一应用入口，而不是自定义页面路径 /p/<key>。
func TestPageAccessAppPagePath(t *testing.T) {
	svc, ctx := setupDecoration(t)
	if _, err := svc.Create(ctx, decoration.PageInput{Key: "app-ai-drawing", Title: "AI 生图", Terminal: "pc"}); err != nil {
		t.Fatalf("create app page: %v", err)
	}
	list, err := svc.PageAccessList(ctx, "pc")
	if err != nil {
		t.Fatalf("page access: %v", err)
	}
	for _, item := range list {
		if item.Key != "app-ai-drawing" {
			continue
		}
		if item.H5Path != "/app/ai-drawing" {
			t.Fatalf("unexpected h5 path: %s", item.H5Path)
		}
		if item.MiniAppPath != "pages/apps/detail?code=ai-drawing" {
			t.Fatalf("unexpected mini path: %s", item.MiniAppPath)
		}
		return
	}
	t.Fatal("app page not found in access list")
}
