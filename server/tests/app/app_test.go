package app_test

import (
	"context"
	"strings"
	"testing"

	app "github.com/chongsheng-aigc/server/internal/module/app"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
)

func setupApp(t *testing.T) (*app.Service, context.Context) {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	mod := app.NewModule(db)
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := mod.Service().SyncOfficial(context.Background()); err != nil {
		t.Fatalf("sync: %v", err)
	}
	ctx := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t1", Code: "alpha", Name: "Alpha", Mode: "shared", AIMode: "platform",
	})
	return mod.Service(), ctx
}

func TestInstallLifecycle(t *testing.T) {
	svc, ctx := setupApp(t)
	market, err := svc.Market(ctx)
	if err != nil {
		t.Fatalf("market: %v", err)
	}
	if len(market) != 6 {
		t.Fatalf("expected 6 official apps, got %d", len(market))
	}
	chat := pickApp(t, market, "ai-chat")
	view, err := svc.Install(ctx, chat.ID, nil)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if view.Install == nil || view.Install.Status != app.InstallEnabled {
		t.Fatalf("unexpected install: %+v", view.Install)
	}
	if got := view.Install.Settings["welcome"]; got != "有什么可以帮你？" {
		t.Fatalf("expected default welcome, got %v", got)
	}
	installs, err := svc.Installed(ctx)
	if err != nil || len(installs) != 1 {
		t.Fatalf("expected 1 install, got %d (%v)", len(installs), err)
	}
	disabled, err := svc.SetStatus(ctx, view.Install.ID, app.InstallDisabled)
	if err != nil || disabled.Status != app.InstallDisabled {
		t.Fatalf("disable: %v", err)
	}
	enabled, err := svc.EnabledApps(ctx)
	if err != nil || len(enabled) != 0 {
		t.Fatalf("expected no enabled apps, got %d (%v)", len(enabled), err)
	}
	if err := svc.Uninstall(ctx, view.Install.ID); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	installs, err = svc.Installed(ctx)
	if err != nil || len(installs) != 0 {
		t.Fatalf("expected 0 installs after uninstall, got %d (%v)", len(installs), err)
	}
}

type stubAppGateway struct {
	walletCalls int
	intent      *app.PaymentResult
}

func (g *stubAppGateway) PayWithWallet(_ context.Context, _ string, _ float64, _, _, _ string) error {
	g.walletCalls++
	return nil
}

func (g *stubAppGateway) RefundWallet(_ context.Context, _ string, _ float64, _, _, _ string) error {
	return nil
}

func (g *stubAppGateway) CreatePaymentIntent(_ context.Context, _ app.PaymentRequest) (*app.PaymentResult, error) {
	return g.intent, nil
}

func pickApp(t *testing.T, list []app.View, code string) app.View {
	t.Helper()
	for _, item := range list {
		if item.Code == code {
			return item
		}
	}
	t.Fatalf("app %s missing", code)
	return app.View{}
}

func TestTenantAppEntitlementAndPurchase(t *testing.T) {
	svc, ctx := setupApp(t)
	platform := core.WithPlatform(context.Background())

	market, err := svc.Market(ctx)
	if err != nil || len(market) != 6 {
		t.Fatalf("market: %d %v", len(market), err)
	}
	chat := pickApp(t, market, "ai-chat")
	speech := pickApp(t, market, "voice-studio")
	if !chat.Entitled || !speech.Entitled {
		t.Fatal("legacy tenant should inherit global entitlement before scoping")
	}

	// 平台只为站点开通 AI 对话。
	if err := svc.GrantApps(ctx, "t1", []string{chat.ID}); err != nil {
		t.Fatalf("grant apps: %v", err)
	}
	market, _ = svc.Market(ctx)
	chat, speech = pickApp(t, market, "ai-chat"), pickApp(t, market, "voice-studio")
	if !chat.Entitled || chat.EntitleSource != app.EntitleSourceGrant {
		t.Fatalf("chat should be granted: %+v", chat)
	}
	if speech.Entitled {
		t.Fatal("speech should not be entitled for scoped tenant")
	}
	if _, err := svc.Install(ctx, speech.ID, nil); err == nil {
		t.Fatal("install without entitlement should fail")
	}
	if _, err := svc.Install(ctx, chat.ID, nil); err != nil {
		t.Fatalf("install granted app: %v", err)
	}

	// 付费购买：必须选择支付方式；未注入网关时余额不可用。
	if err := svc.DB().Model(&app.App{}).Where("id = ?", speech.ID).Update("price", 99).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Purchase(ctx, speech.ID, ""); err == nil {
		t.Fatal("paid app without channel should fail")
	}
	if _, err := svc.Purchase(ctx, speech.ID, app.PayChannelWallet); err == nil {
		t.Fatal("wallet purchase without gateway should fail")
	}

	// 余额支付直接开通。
	gw := &stubAppGateway{}
	svc.SetPaymentGateway(gw)
	res, err := svc.Purchase(ctx, speech.ID, app.PayChannelWallet)
	if err != nil {
		t.Fatalf("wallet purchase: %v", err)
	}
	if !res.Granted || res.Order.Status != app.OrderStatusPaid || gw.walletCalls != 1 {
		t.Fatalf("unexpected wallet purchase: %+v calls=%d", res, gw.walletCalls)
	}
	if _, err := svc.Purchase(ctx, speech.ID, app.PayChannelWallet); err == nil {
		t.Fatal("purchasing entitled app should fail")
	}

	// 支付宝生成待确认订单，平台确认后开通。
	music := pickApp(t, market, "music-studio")
	if err := svc.DB().Model(&app.App{}).Where("id = ?", music.ID).Update("price", 50).Error; err != nil {
		t.Fatal(err)
	}
	gw.intent = &app.PaymentResult{Channel: app.PayChannelAlipay, Enabled: false, Remark: "渠道未开通"}
	res, err = svc.Purchase(ctx, music.ID, app.PayChannelAlipay)
	if err != nil {
		t.Fatalf("alipay purchase: %v", err)
	}
	if res.Granted || res.Payment == nil || res.Payment.Enabled || res.Order.Status != app.OrderStatusPending {
		t.Fatalf("unexpected alipay result: %+v", res)
	}

	// 平台订单列表带站点名称。
	if err := svc.DB().Exec("CREATE TABLE IF NOT EXISTS tenant (id varchar(32) PRIMARY KEY, name varchar(64))").Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DB().Exec("INSERT INTO tenant (id, name) VALUES ('t1', 'Alpha')").Error; err != nil {
		t.Fatal(err)
	}
	orders, err := svc.ListOrders(platform, app.OrderQuery{Status: app.OrderStatusPending})
	if err != nil || len(orders) != 1 || orders[0].TenantName != "Alpha" {
		t.Fatalf("list orders: %+v %v", orders, err)
	}
	confirmed, err := svc.ConfirmOrder(platform, res.Order.ID)
	if err != nil || confirmed.Status != app.OrderStatusPaid {
		t.Fatalf("confirm order: %+v %v", confirmed, err)
	}
	if _, err := svc.ConfirmOrder(platform, res.Order.ID); err == nil {
		t.Fatal("confirming paid order should fail")
	}
	market, _ = svc.Market(ctx)
	if !pickApp(t, market, "music-studio").Entitled {
		t.Fatal("music should be entitled after confirmation")
	}

	// 免费应用点击即开通。
	free := pickApp(t, market, "short-video")
	res, err = svc.Purchase(ctx, free.ID, "")
	if err != nil {
		t.Fatalf("free purchase: %v", err)
	}
	// 免费应用直接开通，不再生成 0 元订单。
	if !res.Granted || res.Order.ID != "" {
		t.Fatalf("unexpected free purchase: %+v", res)
	}

	// 取消待确认订单。
	drawing := pickApp(t, market, "ai-drawing")
	if err := svc.DB().Model(&app.App{}).Where("id = ?", drawing.ID).Update("price", 30).Error; err != nil {
		t.Fatal(err)
	}
	pending, err := svc.Purchase(ctx, drawing.ID, app.PayChannelWechat)
	if err != nil {
		t.Fatalf("wechat purchase: %v", err)
	}
	if err := svc.CancelOrder(platform, pending.Order.ID); err != nil {
		t.Fatalf("cancel order: %v", err)
	}
	if err := svc.CancelOrder(platform, pending.Order.ID); err == nil {
		t.Fatal("canceling canceled order should fail")
	}
	// 免费应用不生成 0 元订单：余额、支付宝、微信三笔付费订单。
	myOrders, err := svc.MyOrders(ctx)
	if err != nil || len(myOrders) != 3 {
		t.Fatalf("my orders: %d %v", len(myOrders), err)
	}
}

func TestAppVersionSnapshotAndRollback(t *testing.T) {
	svc, ctx := setupApp(t)

	first := app.Input{
		Code: "versioned-app", Name: "版本应用", Version: "1.0.0", EntryPath: "/v1",
		Manifest: map[string]any{"permissions": []string{"plugin:version:read"}},
		Settings: []app.SettingField{{Key: "k", Label: "K"}},
	}
	created, err := svc.Save(ctx, "", first)
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	versions, err := svc.ListVersions(ctx, created.ID)
	if err != nil || len(versions) != 1 {
		t.Fatalf("create should snapshot once: len=%d err=%v", len(versions), err)
	}
	if versions[0].Version != "1.0.0" || versions[0].EntryPath != "/v1" || versions[0].AppCode != "versioned-app" {
		t.Fatalf("unexpected snapshot: %+v", versions[0])
	}
	if perms, _ := versions[0].Manifest["permissions"].([]any); len(perms) != 1 || perms[0] != "plugin:version:read" {
		t.Fatalf("manifest not parsed: %+v", versions[0].Manifest)
	}

	// 内容完全相同的保存不应重复生成快照。
	if _, err := svc.Save(ctx, created.ID, first); err != nil {
		t.Fatalf("save same content: %v", err)
	}
	versions, _ = svc.ListVersions(ctx, created.ID)
	if len(versions) != 1 {
		t.Fatalf("duplicate content should not snapshot again: %d", len(versions))
	}

	// 内容变更后生成“更新后状态”的新快照，并按创建时间倒序返回。
	second := first
	second.Version = "1.1.0"
	second.EntryPath = "/v2"
	second.Manifest = map[string]any{"permissions": []string{"plugin:version:write"}}
	if _, err := svc.Save(ctx, created.ID, second); err != nil {
		t.Fatalf("update app: %v", err)
	}
	versions, _ = svc.ListVersions(ctx, created.ID)
	if len(versions) != 2 {
		t.Fatalf("update should snapshot: %d", len(versions))
	}
	if versions[0].Version != "1.1.0" || versions[0].EntryPath != "/v2" {
		t.Fatalf("latest snapshot should reflect updated state: %+v", versions[0])
	}

	// 回滚恢复版本、入口与清单；不改变价格等商业字段。
	if err := svc.DB().Model(&app.App{}).Where("id = ?", created.ID).Update("price", 99).Error; err != nil {
		t.Fatalf("set price: %v", err)
	}
	rolled, err := svc.Rollback(ctx, created.ID, versions[1].ID)
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if rolled.Version != "1.0.0" || rolled.EntryPath != "/v1" || rolled.Price != 99 {
		t.Fatalf("rollback result unexpected: %+v", rolled.App)
	}
	if perms, _ := rolled.Manifest["permissions"].([]any); len(perms) != 1 || perms[0] != "plugin:version:read" {
		t.Fatalf("rollback should restore manifest: %+v", rolled.Manifest)
	}

	// 其他应用的快照不能用于回滚当前应用。
	other, err := svc.Save(ctx, "", app.Input{Code: "other-versioned", Name: "另一应用", Version: "2.0.0"})
	if err != nil {
		t.Fatalf("create other app: %v", err)
	}
	otherVersions, err := svc.ListVersions(ctx, other.ID)
	if err != nil || len(otherVersions) != 1 {
		t.Fatalf("other versions: %d err=%v", len(otherVersions), err)
	}
	if _, err := svc.Rollback(ctx, created.ID, otherVersions[0].ID); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("cross app rollback should 404: %v", err)
	}
	if _, err := svc.Rollback(ctx, "missing", otherVersions[0].ID); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("rollback missing app should 404: %v", err)
	}
	if _, err := svc.Rollback(ctx, created.ID, "missing"); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("rollback missing version should 404: %v", err)
	}
}

func TestAppUpgradeSnapshots(t *testing.T) {
	svc, ctx := setupApp(t)
	platform := core.WithPlatform(context.Background())
	views, err := svc.List(platform)
	if err != nil {
		t.Fatalf("list apps: %v", err)
	}
	weather := pickApp(t, views, "ai-drawing")
	// 模拟旧版本应用：直接改库，避免额外快照。
	if err := svc.DB().Model(&app.App{}).Where("id = ?", weather.ID).Update("version", "1.0.0").Error; err != nil {
		t.Fatalf("downgrade app: %v", err)
	}
	before, err := svc.ListVersions(ctx, weather.ID)
	if err != nil {
		t.Fatalf("list versions: %v", err)
	}
	if _, err := svc.Upgrade(ctx, weather.ID); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	after, err := svc.ListVersions(ctx, weather.ID)
	if err != nil || len(after) != len(before)+2 {
		t.Fatalf("upgrade should snapshot before and after: before=%d after=%d err=%v", len(before), len(after), err)
	}
	if after[0].Version != "1.1.0" || after[1].Version != "1.0.0" {
		t.Fatalf("upgrade snapshots unexpected: %+v", after)
	}
}

func TestPlatformSetTenantApps(t *testing.T) {
	svc, ctx := setupApp(t)
	platform := core.WithPlatform(context.Background())

	views, err := svc.List(platform)
	if err != nil {
		t.Fatalf("list apps: %v", err)
	}
	chat := pickApp(t, views, "ai-chat")
	speech := pickApp(t, views, "voice-studio")

	// 平台为站点勾选 AI 对话，未勾选的应用对站点不可见。
	if err := svc.SetTenantApps(platform, "t1", []string{chat.ID}); err != nil {
		t.Fatalf("set tenant apps: %v", err)
	}
	market, _ := svc.Market(ctx)
	if !pickApp(t, market, "ai-chat").Entitled {
		t.Fatal("chat should be granted")
	}
	if pickApp(t, market, "voice-studio").Entitled {
		t.Fatal("speech should be hidden after scoping")
	}

	// 站点安装后再取消授权，应同时卸载。
	if _, err := svc.Install(ctx, chat.ID, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	if err := svc.SetTenantApps(platform, "t1", nil); err != nil {
		t.Fatalf("revoke apps: %v", err)
	}
	var ents int64
	if err := svc.DB().WithContext(platform).Model(&app.AppEntitlement{}).Where("tenant_id = ?", "t1").Count(&ents).Error; err != nil || ents != 0 {
		t.Fatalf("entitlements should be cleared: %d %v", ents, err)
	}
	var installs int64
	if err := svc.DB().WithContext(platform).Model(&app.AppInstall{}).Where("tenant_id = ?", "t1").Count(&installs).Error; err != nil || installs != 0 {
		t.Fatalf("installs should be removed: %d %v", installs, err)
	}

	// 未获得平台授权的应用不可下发给站点。
	if err := svc.DB().Where("app_id = ?", speech.ID).Delete(&app.PlatformLicense{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.SetTenantApps(platform, "t1", []string{speech.ID}); err == nil {
		t.Fatal("granting unlicensed app should fail")
	}
}
