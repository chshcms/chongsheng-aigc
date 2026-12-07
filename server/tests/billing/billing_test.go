package billing_test

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/ai"
	"github.com/chongsheng-aigc/server/internal/module/billing"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"gorm.io/gorm"
)

func nowUTC() time.Time { return time.Now().UTC() }

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

// scopedDB 返回当前租户上下文对应的连接，语义与计费服务内部一致。
func scopedDB(ctx context.Context, db *gorm.DB) *gorm.DB { return database.Scoped(ctx, db) }

// platformDB 返回平台上下文连接，绕过租户隔离。
func platformDB(ctx context.Context, db *gorm.DB) *gorm.DB {
	return db.WithContext(core.WithPlatform(ctx))
}

func setupBilling(t *testing.T) (*billing.Service, *gorm.DB, context.Context) {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	mod := billing.NewModule(db)
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.AutoMigrate(&tenant.Tenant{}); err != nil {
		t.Fatalf("migrate tenant: %v", err)
	}
	if err := db.Create(&tenant.Tenant{
		ID: "t1", Code: "alpha", Name: "Alpha", IsolationMode: "shared", AIMode: "platform", Status: "active",
	}).Error; err != nil {
		t.Fatalf("tenant: %v", err)
	}
	ctx := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t1", Code: "alpha", Name: "Alpha", Mode: "shared", AIMode: "platform",
	})
	if err := mod.Start(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return mod.Service(), db, ctx
}

func TestSeedDefaults(t *testing.T) {
	svc, _, _ := setupBilling(t)
	plans, err := svc.ListPlans(context.Background(), true)
	if err != nil {
		t.Fatalf("plans: %v", err)
	}
	if len(plans) < 4 {
		t.Fatalf("expected seeded plans, got %d", len(plans))
	}
	prices, err := svc.ListPrices(context.Background(), "chat")
	if err != nil {
		t.Fatalf("prices: %v", err)
	}
	if len(prices) == 0 {
		t.Fatalf("expected seeded chat price")
	}
}

func TestSettleUsesQuotaThenWallet(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	// 将套餐额度改为 1，确保第 2 个单位走钱包。
	if err := scopedDB(ctx, db).Model(&billing.Subscription{}).Where("tenant_id = ?", "t1").
		Update("quota_json", `{"chat":1}`).Error; err != nil {
		t.Fatalf("update quota: %v", err)
	}
	if err := scopedDB(ctx, db).Model(&billing.Wallet{}).Where("tenant_id = ?", "t1").
		Updates(map[string]any{"balance": 10}).Error; err != nil {
		t.Fatalf("update wallet: %v", err)
	}

	res, err := svc.Settle(ctx, ai.MeterInput{
		RequestID: "req-1", Capability: "chat", Scene: "chat", Provider: "mock", Model: "mock-chat",
		UserType: "member", UserID: "m1", Quantity: 2, Unit: "1K tokens",
	})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if res.QuotaUsed != 1 {
		t.Fatalf("expected 1 quota unit, got %v", res.QuotaUsed)
	}
	if res.InboundAmount != 0.004 {
		t.Fatalf("expected inbound 0.004, got %v", res.InboundAmount)
	}

	var wallet billing.Wallet
	if err := scopedDB(ctx, db).Where("tenant_id = ?", "t1").First(&wallet).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if math.Abs(wallet.Balance-9.996) > 1e-9 {
		t.Fatalf("expected balance 9.996, got %v", wallet.Balance)
	}

	var ledger []billing.Ledger
	if err := scopedDB(ctx, db).Where("ref_id = ?", "req-1").Find(&ledger).Error; err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if len(ledger) != 2 {
		t.Fatalf("expected double ledger entries, got %d", len(ledger))
	}

	if err := svc.Refund(ctx, "req-1"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if err := scopedDB(ctx, db).Where("tenant_id = ?", "t1").First(&wallet).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if math.Abs(wallet.Balance-10) > 1e-9 {
		t.Fatalf("expected refunded balance 10, got %v", wallet.Balance)
	}
}

// TestSettleBYOKRecordsUsageOnly 验证 BYOK 租户不产生任何扣费，仅记录用量。
func TestSettleBYOKRecordsUsageOnly(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	if err := platformDB(ctx, db).Model(&tenant.Tenant{}).Where("id = ?", "t1").
		Update("ai_mode", tenant.AIModeBYOK).Error; err != nil {
		t.Fatalf("update tenant: %v", err)
	}
	if err := scopedDB(ctx, db).Model(&billing.Wallet{}).Where("tenant_id = ?", "t1").
		Updates(map[string]any{"balance": 10}).Error; err != nil {
		t.Fatalf("update wallet: %v", err)
	}
	if _, err := svc.Settle(ctx, ai.MeterInput{
		RequestID: "byok-1", Capability: "chat", Scene: "chat", Provider: "mock", Model: "mock-chat",
		UserType: "member", UserID: "m1", Quantity: 2, Unit: "1K tokens",
	}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	var wallet billing.Wallet
	if err := scopedDB(ctx, db).Where("tenant_id = ?", "t1").First(&wallet).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if wallet.Balance != 10 {
		t.Fatalf("expected wallet untouched, got %v", wallet.Balance)
	}
	var row billing.Usage
	if err := scopedDB(ctx, db).Where("request_id = ?", "byok-1").First(&row).Error; err != nil {
		t.Fatalf("usage: %v", err)
	}
	if row.Source != billing.SourceBYOK || row.InboundAmount != 0 || row.QuotaUsed != 0 {
		t.Fatalf("unexpected byok usage: %+v", row)
	}
	var count int64
	if err := scopedDB(ctx, db).Model(&billing.Ledger{}).Where("ref_id = ?", "byok-1").Count(&count).Error; err != nil {
		t.Fatalf("ledger count: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no ledger entries, got %d", count)
	}
}

// TestSettleClientIndependent 验证 C 端独立计费：会员额度 → 个人钱包。
func TestSettleClientIndependent(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	if err := platformDB(ctx, db).Model(&tenant.Tenant{}).Where("id = ?", "t1").
		Update("client_billing_mode", billing.ClientModeIndependent).Error; err != nil {
		t.Fatalf("update tenant: %v", err)
	}
	if err := scopedDB(ctx, db).Create(&billing.ClientSubscription{
		ID: "cs1", UserType: "end_user", UserID: "u1", PlanCode: "member-month", PlanName: "月度会员",
		Status: billing.SubActive, StartedAt: nowUTC(), QuotaJSON: `{"chat":1}`,
	}).Error; err != nil {
		t.Fatalf("subscription: %v", err)
	}
	if err := scopedDB(ctx, db).Create(&billing.ClientWallet{
		ID: "cw1", UserType: "end_user", UserID: "u1", Balance: 10, Currency: "CNY",
	}).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	// 预检与结算必须使用同一个 RequestID，否则预扣记录无法与结算关联，
	// 已占用的会员额度会被重复计算，导致本应走额度的部分转扣钱包。
	if err := svc.Authorize(ctx, ai.MeterInput{
		RequestID: "client-1", Capability: "chat", UserType: "end_user", UserID: "u1", Quantity: 2, Unit: "1K tokens",
	}); err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if _, err := svc.Settle(ctx, ai.MeterInput{
		RequestID: "client-1", Capability: "chat", Scene: "chat", Provider: "mock", Model: "mock-chat",
		UserType: "end_user", UserID: "u1", Quantity: 2, Unit: "1K tokens",
	}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	var wallet billing.ClientWallet
	if err := scopedDB(ctx, db).Where("id = ?", "cw1").First(&wallet).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if math.Abs(wallet.Balance-9.99) > 1e-9 {
		t.Fatalf("expected client balance 9.99, got %v", wallet.Balance)
	}
	var row billing.Usage
	if err := scopedDB(ctx, db).Where("request_id = ?", "client-1").First(&row).Error; err != nil {
		t.Fatalf("usage: %v", err)
	}
	if row.ClientQuotaUsed != 1 || math.Abs(row.ClientCharge-0.01) > 1e-9 || row.InboundAmount != 0 {
		t.Fatalf("unexpected client usage: %+v", row)
	}
	if err := svc.Refund(ctx, "client-1"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if err := scopedDB(ctx, db).Where("id = ?", "cw1").First(&wallet).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if math.Abs(wallet.Balance-10) > 1e-9 {
		t.Fatalf("expected refunded client balance 10, got %v", wallet.Balance)
	}
}

func TestOrderLifecycle(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	order, err := svc.CreateRecharge(ctx, 50, "test", "")
	if err != nil {
		t.Fatalf("recharge: %v", err)
	}
	paid, err := svc.PayOrder(context.Background(), order.ID)
	if err != nil {
		t.Fatalf("pay: %v", err)
	}
	if paid.Status != billing.OrderPaid {
		t.Fatalf("expected paid, got %s", paid.Status)
	}
	var wallet billing.Wallet
	if err := scopedDB(ctx, db).Where("tenant_id = ?", "t1").First(&wallet).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if wallet.Balance != 50 {
		t.Fatalf("expected balance 50, got %v", wallet.Balance)
	}
	subOrder, err := svc.Subscribe(ctx, "pro", "")
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if _, err := svc.PayOrder(context.Background(), subOrder.ID); err != nil {
		t.Fatalf("pay subscription: %v", err)
	}
	summary, err := svc.Summary(ctx)
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.Subscription == nil || summary.Subscription.PlanCode != "pro" || !summary.Subscription.Active {
		raw, _ := json.Marshal(summary.Subscription)
		t.Fatalf("expected active pro subscription, got %s", raw)
	}
}

func TestSubscribeWithWallet(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	// 余额不足时应拒绝且不留下订单。
	if _, err := svc.Subscribe(ctx, "pro", billing.OrderChannelWallet); err == nil {
		t.Fatal("wallet subscribe without balance should fail")
	}
	recharge, err := svc.CreateRecharge(ctx, 500, "余额支付测试", billing.OrderChannelAlipay)
	if err != nil {
		t.Fatalf("recharge: %v", err)
	}
	if recharge.Channel != billing.OrderChannelAlipay {
		t.Fatalf("expected alipay channel, got %s", recharge.Channel)
	}
	if _, err := svc.PayOrder(context.Background(), recharge.ID); err != nil {
		t.Fatalf("pay recharge: %v", err)
	}
	var before billing.Wallet
	if err := scopedDB(ctx, db).Where("tenant_id = ?", "t1").First(&before).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	order, err := svc.Subscribe(ctx, "pro", billing.OrderChannelWallet)
	if err != nil {
		t.Fatalf("wallet subscribe: %v", err)
	}
	if order.Status != billing.OrderPaid || order.Channel != billing.OrderChannelWallet || order.PaidAt == nil {
		t.Fatalf("wallet subscription should be paid immediately: %+v", order)
	}
	summary, err := svc.Summary(ctx)
	if err != nil || summary.Subscription == nil || !summary.Subscription.Active {
		t.Fatalf("subscription should be active: %+v err=%v", summary, err)
	}
	var after billing.Wallet
	if err := scopedDB(ctx, db).Where("tenant_id = ?", "t1").First(&after).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if math.Abs(before.Balance-after.Balance-order.Amount) > 1e-9 {
		t.Fatalf("expected balance deducted by %v, before=%v after=%v", order.Amount, before.Balance, after.Balance)
	}
}

func TestOrderChannelValidation(t *testing.T) {
	svc, _, ctx := setupBilling(t)
	if _, err := svc.CreateRecharge(ctx, 10, "", billing.OrderChannelWallet); err == nil {
		t.Fatal("recharge should reject wallet channel")
	}
	if _, err := svc.CreateRecharge(ctx, 10, "", "bogus"); err == nil {
		t.Fatal("unknown channel should be rejected")
	}
	if _, err := svc.Subscribe(ctx, "pro", "bogus"); err == nil {
		t.Fatal("unknown subscribe channel should be rejected")
	}
}

func TestQuoteTiers(t *testing.T) {
	svc, _, _ := setupBilling(t)
	view, err := svc.Quote(context.Background(), billing.QuoteInput{Capability: "chat", Quantity: 100})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	if view.RetailAmount < view.InboundAmount || view.InboundAmount < view.CostAmount {
		t.Fatalf("expected retail >= inbound >= cost, got %+v", view)
	}
	if view.GrossMargin <= 0 {
		t.Fatalf("expected positive gross margin, got %+v", view)
	}
}

func TestOverLimitPolicyNotify(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	var sub billing.Subscription
	if err := scopedDB(ctx, db).Order("created_at desc").First(&sub).Error; err != nil {
		t.Fatalf("subscription: %v", err)
	}
	if err := scopedDB(ctx, db).Model(&billing.Subscription{}).Where("id = ?", sub.ID).Update("quota_json", `{"chat":0}`).Error; err != nil {
		t.Fatalf("reset quota: %v", err)
	}
	if err := scopedDB(ctx, db).Model(&billing.Wallet{}).Where("tenant_id = ?", "t1").Update("balance", 0).Error; err != nil {
		t.Fatalf("reset wallet: %v", err)
	}
	in := ai.MeterInput{Capability: "chat", Quantity: 1, RequestID: "limit-1"}
	if err := svc.Authorize(ctx, in); err == nil {
		t.Fatal("expected block policy to reject")
	}
	if err := platformDB(ctx, db).Model(&tenant.Tenant{}).Where("id = ?", "t1").
		Update("over_limit_policy", tenant.OverLimitNotify).Error; err != nil {
		t.Fatalf("update policy: %v", err)
	}
	if err := svc.Authorize(ctx, in); err != nil {
		t.Fatalf("notify policy should pass: %v", err)
	}
	var alerts int64
	if err := platformDB(ctx, db).Model(&billing.Alert{}).Where("kind = ?", billing.AlertQuotaExceeded).Count(&alerts).Error; err != nil {
		t.Fatalf("count alerts: %v", err)
	}
	if alerts == 0 {
		t.Fatal("expected quota alert")
	}
}

func TestReconcileDetectsDrift(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	view, err := svc.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if !view.Healthy {
		t.Fatalf("expected healthy ledger, got %+v", view)
	}
	if err := scopedDB(ctx, db).Model(&billing.Wallet{}).Where("tenant_id = ?", "t1").Update("balance", 5).Error; err != nil {
		t.Fatalf("inject drift: %v", err)
	}
	drift, err := svc.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("reconcile drift: %v", err)
	}
	if drift.WalletIssues == 0 {
		t.Fatal("expected wallet drift to be detected")
	}
}
