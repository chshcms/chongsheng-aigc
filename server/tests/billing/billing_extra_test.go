package billing_test

import (
	"context"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/ai"
	"github.com/chongsheng-aigc/server/internal/module/billing"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
)

// TestSavePriceValidationAndVersion 验证三层价格校验、重复冲突与版本自增。
func TestSavePriceValidationAndVersion(t *testing.T) {
	svc, _, _ := setupBilling(t)
	ctx := context.Background()

	if _, err := svc.SavePrice(ctx, "", billing.PriceInput{}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("空能力应拒绝: %v", err)
	}
	if _, err := svc.SavePrice(ctx, "", billing.PriceInput{Capability: "image", CostPrice: -1}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("负价格应拒绝: %v", err)
	}
	badTiers := []billing.PriceInput{
		{Capability: "image", CostPrice: 1, InboundPrice: 0.5, SuggestPrice: 1.5},
		{Capability: "image", CostPrice: 1, InboundPrice: 1.5, SuggestPrice: 1.2},
	}
	for _, in := range badTiers {
		if _, err := svc.SavePrice(ctx, "", in); err == nil ||
			core.AsAppError(err).Code != core.CodeBadRequest {
			t.Fatalf("零售>=进件>=成本校验失效: %+v", in)
		} else if !strings.Contains(err.Error(), "零售价") {
			t.Fatalf("错误信息不明确: %v", err)
		}
	}

	created, err := svc.SavePrice(ctx, "", billing.PriceInput{
		Capability: "image", Model: "custom-img", CostPrice: 0.1, InboundPrice: 0.2, SuggestPrice: 0.3,
	})
	if err != nil {
		t.Fatalf("save price: %v", err)
	}
	if created.Unit != "张" || created.Version != "v1" || created.Status != billing.PlanActive {
		t.Fatalf("新价目默认值异常: %+v", created)
	}
	if _, err := svc.SavePrice(ctx, "", billing.PriceInput{
		Capability: "image", Model: "custom-img", Unit: "张", CostPrice: 0.1, InboundPrice: 0.2, SuggestPrice: 0.3,
	}); err == nil || core.AsAppError(err).Code != core.CodeConflict {
		t.Fatalf("重复价目应冲突: %v", err)
	}

	updated, err := svc.SavePrice(ctx, created.ID, billing.PriceInput{
		Capability: "image", Model: "custom-img", Unit: "张", CostPrice: 0.1, InboundPrice: 0.25, SuggestPrice: 0.4,
	})
	if err != nil {
		t.Fatalf("update price: %v", err)
	}
	if updated.Version != "v2" || updated.SuggestPrice != 0.4 {
		t.Fatalf("价目更新异常: %+v", updated)
	}
	if _, err := svc.SavePrice(ctx, "missing", billing.PriceInput{
		Capability: "image", CostPrice: 0.1, InboundPrice: 0.2, SuggestPrice: 0.3,
	}); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("更新不存在价目应 404: %v", err)
	}
}

// TestQuoteValidation 验证报价入参边界与未配置价目的错误。
func TestQuoteValidation(t *testing.T) {
	svc, _, _ := setupBilling(t)
	ctx := context.Background()

	if _, err := svc.Quote(ctx, billing.QuoteInput{}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("空能力应拒绝: %v", err)
	}
	if _, err := svc.Quote(ctx, billing.QuoteInput{Capability: "unknowncap"}); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("未配置价目应 404: %v", err)
	}

	view, err := svc.Quote(ctx, billing.QuoteInput{Capability: "chat", Quantity: 0})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	if view.Quantity != 1 || view.Unit != "1K tokens" {
		t.Fatalf("数量<=0 应归一为 1: %+v", view)
	}
	if view.RetailAmount < view.InboundAmount || view.InboundAmount < view.CostAmount ||
		math.Abs(view.GrossMargin-(view.InboundAmount-view.CostAmount)) > 1e-9 {
		t.Fatalf("三层价格与毛利异常: %+v", view)
	}
}

// TestRefundIdempotent 验证退款只回补一次，重复退款不重复加钱。
func TestRefundIdempotent(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	if err := scopedDB(ctx, db).Model(&billing.Wallet{}).Where("tenant_id = ?", "t1").Update("balance", 10).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if _, err := svc.Settle(ctx, ai.MeterInput{
		RequestID: "refund-1", Capability: "chat", Scene: "chat", Provider: "mock", Model: "mock-chat",
		UserType: "member", UserID: "m1", Quantity: 2, Unit: "1K tokens",
	}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if err := svc.Refund(ctx, "refund-1"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if err := svc.Refund(ctx, "refund-1"); err != nil {
		t.Fatalf("second refund: %v", err)
	}
	var wallet billing.Wallet
	if err := scopedDB(ctx, db).Where("tenant_id = ?", "t1").First(&wallet).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if math.Abs(wallet.Balance-10) > 1e-9 {
		t.Fatalf("重复退款导致余额异常: %v", wallet.Balance)
	}
	if err := svc.Refund(ctx, "not-exist"); err != nil {
		t.Fatalf("未知请求退款应为空操作: %v", err)
	}
}

// TestConcurrentWalletDeduction 并发结算验证钱包不会被扣成负数且扣费与成功数一致。
func TestConcurrentWalletDeduction(t *testing.T) {
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared&_pragma=busy_timeout(5000)"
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
	svc := mod.Service()
	if err := mod.Start(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := scopedDB(ctx, db).Model(&billing.Subscription{}).Where("tenant_id = ?", "t1").
		Update("quota_json", `{"chat":0}`).Error; err != nil {
		t.Fatalf("quota: %v", err)
	}
	if err := scopedDB(ctx, db).Model(&billing.Wallet{}).Where("tenant_id = ?", "t1").
		Update("balance", 0.01).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}

	const workers = 12
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	quotaErrs := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := svc.Settle(ctx, ai.MeterInput{
				RequestID: "concurrent-" + string(rune('a'+i)), Capability: "chat", Scene: "chat",
				Provider: "mock", Model: "mock-chat", UserType: "member", UserID: "m1",
				Quantity: 1, Unit: "1K tokens",
			})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				success++
				return
			}
			if appErr := core.AsAppError(err); appErr != nil && appErr.Code == core.CodeAIQuota {
				quotaErrs++
				return
			}
			t.Errorf("并发结算出现非额度错误: %v", err)
		}(i)
	}
	close(start)
	wg.Wait()

	if success == 0 || success > 2 {
		t.Fatalf("并发扣减成功数异常: success=%d quotaErrs=%d", success, quotaErrs)
	}
	if success+quotaErrs != workers {
		t.Fatalf("成功与额度不足之和应等于并发数: success=%d quota=%d", success, quotaErrs)
	}
	var wallet billing.Wallet
	if err := scopedDB(ctx, db).Where("tenant_id = ?", "t1").First(&wallet).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	want := 0.01 - 0.004*float64(success)
	if math.Abs(wallet.Balance-want) > 1e-9 || wallet.Balance < 0 {
		t.Fatalf("并发扣减后余额异常: got %v want %v", wallet.Balance, want)
	}
}

// TestTenantUsageIsolation 验证跨租户结算互不影响、自有用量与概览隔离。
func TestTenantUsageIsolation(t *testing.T) {
	svc, db, ctxA := setupBilling(t)
	if err := platformDB(ctxA, db).Create(&tenant.Tenant{
		ID: "t2", Code: "beta", Name: "Beta", IsolationMode: "shared", AIMode: "platform", Status: "active",
	}).Error; err != nil {
		t.Fatalf("tenant t2: %v", err)
	}
	ctxB := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t2", Code: "beta", Name: "Beta", Mode: "shared", AIMode: "platform",
	})
	// 第二个租户在 seed 之后创建，需补建钱包与订阅。
	now := nowUTC()
	if err := platformDB(ctxA, db).Create(&billing.Wallet{
		TenantBase: database.TenantBase{TenantID: "t2"}, ID: core.NewID(), Currency: "CNY", CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("wallet t2: %v", err)
	}
	if err := platformDB(ctxA, db).Create(&billing.Subscription{
		TenantBase: database.TenantBase{TenantID: "t2"}, ID: core.NewID(), PlanCode: "free", PlanName: "体验版",
		Status: billing.SubActive, StartedAt: now, QuotaJSON: `{"chat":100}`, CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("subscription t2: %v", err)
	}
	for _, id := range []string{"t1", "t2"} {
		if err := platformDB(ctxA, db).Model(&billing.Wallet{}).Where("tenant_id = ?", id).Update("balance", 10).Error; err != nil {
			t.Fatalf("wallet %s: %v", id, err)
		}
		if err := platformDB(ctxA, db).Model(&billing.Subscription{}).Where("tenant_id = ?", id).
			Update("quota_json", `{"chat":0}`).Error; err != nil {
			t.Fatalf("quota %s: %v", id, err)
		}
	}
	if _, err := svc.Settle(ctxA, ai.MeterInput{
		RequestID: "iso-a", Capability: "chat", Scene: "chat", Provider: "mock", Model: "mock-chat",
		UserType: "member", UserID: "m1", Quantity: 1, Unit: "1K tokens",
	}); err != nil {
		t.Fatalf("settle A: %v", err)
	}
	if _, err := svc.Settle(ctxB, ai.MeterInput{
		RequestID: "iso-b", Capability: "chat", Scene: "chat", Provider: "mock", Model: "mock-chat",
		UserType: "member", UserID: "m1", Quantity: 1, Unit: "1K tokens",
	}); err != nil {
		t.Fatalf("settle B: %v", err)
	}

	ownA, totalA, err := svc.ListOwnUsage(ctxA, billing.UsageQuery{PageQuery: core.PageQuery{Page: 1, PageSize: 10}})
	if err != nil || totalA != 1 || ownA[0].TenantID != "t1" {
		t.Fatalf("租户 A 自有用量异常: total=%d err=%v", totalA, err)
	}
	ownB, totalB, err := svc.ListOwnUsage(ctxB, billing.UsageQuery{PageQuery: core.PageQuery{Page: 1, PageSize: 10}})
	if err != nil || totalB != 1 || ownB[0].TenantID != "t2" {
		t.Fatalf("租户 B 自有用量异常: total=%d err=%v", totalB, err)
	}
	all, totalAll, err := svc.ListUsage(ctxA, billing.UsageQuery{PageQuery: core.PageQuery{Page: 1, PageSize: 10}})
	if err != nil || totalAll != 2 || len(all) != 2 {
		t.Fatalf("平台用量明细异常: total=%d err=%v", totalAll, err)
	}
	if filtered, total, err := svc.ListUsage(ctxA, billing.UsageQuery{
		PageQuery: core.PageQuery{Page: 1, PageSize: 10}, TenantID: "t2",
	}); err != nil || total != 1 || filtered[0].TenantName != "Beta" {
		t.Fatalf("按租户筛选异常: total=%d err=%v", total, err)
	}

	var walletA, walletB billing.Wallet
	if err := platformDB(ctxA, db).Where("tenant_id = ?", "t1").First(&walletA).Error; err != nil {
		t.Fatalf("wallet A: %v", err)
	}
	if err := platformDB(ctxA, db).Where("tenant_id = ?", "t2").First(&walletB).Error; err != nil {
		t.Fatalf("wallet B: %v", err)
	}
	if math.Abs(walletA.Balance-9.996) > 1e-9 || math.Abs(walletB.Balance-9.996) > 1e-9 {
		t.Fatalf("租户钱包互相影响: A=%v B=%v", walletA.Balance, walletB.Balance)
	}
}

// TestClientRechargeStats 验证 C 端充值统计的今日/本月/累计口径与趋势补零。
func TestClientRechargeStats(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	today := nowUTC().Truncate(24 * time.Hour)
	yesterday := today.AddDate(0, 0, -1)
	lastMonth := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)

	rows := []billing.ClientOrder{
		{ID: "r1", OrderNo: "C1", UserType: "enduser", UserID: "u1", Kind: billing.OrderKindRecharge, Amount: 100, Status: billing.OrderPaid, PaidAt: &today, CreatedAt: today, UpdatedAt: today},
		{ID: "r2", OrderNo: "C2", UserType: "enduser", UserID: "u2", Kind: billing.OrderKindRecharge, Amount: 50.5, Status: billing.OrderPaid, PaidAt: &today, CreatedAt: today, UpdatedAt: today},
		{ID: "r3", OrderNo: "C3", UserType: "enduser", UserID: "u3", Kind: billing.OrderKindRecharge, Amount: 30, Status: billing.OrderPaid, PaidAt: &yesterday, CreatedAt: yesterday, UpdatedAt: yesterday},
		{ID: "r4", OrderNo: "C4", UserType: "enduser", UserID: "u4", Kind: billing.OrderKindRecharge, Amount: 20, Status: billing.OrderPaid, PaidAt: &lastMonth, CreatedAt: lastMonth, UpdatedAt: lastMonth},
		{ID: "r5", OrderNo: "C5", UserType: "enduser", UserID: "u5", Kind: billing.OrderKindRecharge, Amount: 99, Status: billing.OrderPending, CreatedAt: today, UpdatedAt: today},
	}
	for i := range rows {
		if err := scopedDB(ctx, db).Create(&rows[i]).Error; err != nil {
			t.Fatalf("create order: %v", err)
		}
	}

	stats, err := svc.ClientRechargeStats(ctx, 7)
	if err != nil {
		t.Fatalf("recharge stats: %v", err)
	}
	if stats.TodayAmount != 150.5 || stats.TodayCount != 2 {
		t.Fatalf("今日充值异常: %+v", stats)
	}
	wantMonth, wantUsers := 150.5, int64(2)
	if yesterday.Month() == today.Month() {
		wantMonth, wantUsers = 180.5, 3
	}
	if stats.MonthAmount != wantMonth || stats.MonthCount != int64(wantUsers) || stats.MonthUsers != wantUsers {
		t.Fatalf("本月充值异常: %+v", stats)
	}
	if stats.TotalAmount != 200.5 || stats.TotalCount != 4 {
		t.Fatalf("累计充值异常: %+v", stats)
	}
	if len(stats.Trend) != 7 {
		t.Fatalf("趋势应补零为 7 天: %d", len(stats.Trend))
	}
	last := stats.Trend[len(stats.Trend)-1]
	if last.Date != today.Format("2006-01-02") || last.Amount != 150.5 || last.Count != 2 {
		t.Fatalf("趋势末日异常: %+v", last)
	}
	start := today.AddDate(0, 0, -6)
	wantTrend := 180.5
	if !lastMonth.Before(start) {
		wantTrend += 20
	}
	var sum float64
	for _, point := range stats.Trend {
		sum += point.Amount
	}
	if round4(sum) != wantTrend {
		t.Fatalf("趋势金额合计异常: got=%v want=%v", sum, wantTrend)
	}
}

// TestPriceVariantMatchingPriority 验证规格维度的匹配优先级与重复校验。
func TestPriceVariantMatchingPriority(t *testing.T) {
	svc, _, _ := setupBilling(t)
	ctx := context.Background()

	// 模型精确默认规格、模型精确规格、通配模型规格三类价目共存。
	mustSave := func(in billing.PriceInput) {
		t.Helper()
		if _, err := svc.SavePrice(ctx, "", in); err != nil {
			t.Fatalf("save price %+v: %v", in, err)
		}
	}
	mustSave(billing.PriceInput{Capability: "video", Model: "vidx", CostPrice: 0.1, InboundPrice: 0.2, SuggestPrice: 0.4})
	mustSave(billing.PriceInput{Capability: "video", Model: "vidx", Variant: "720p", CostPrice: 0.1, InboundPrice: 0.3, SuggestPrice: 0.6})
	mustSave(billing.PriceInput{Capability: "video", Variant: "720p", CostPrice: 0.1, InboundPrice: 0.25, SuggestPrice: 0.5})

	cases := []struct {
		name        string
		model       string
		variant     string
		wantInbound float64
		wantVariant string
	}{
		{"模型精确+规格精确", "vidx", "720p", 0.3, "720p"},
		{"模型精确+规格回落默认", "vidx", "1080p", 0.2, ""},
		{"模型通配+规格精确", "other", "720p", 0.25, "720p"},
		{"模型通配+规格回落默认", "other", "4K", 0.2, ""},
	}
	for _, c := range cases {
		view, err := svc.Quote(ctx, billing.QuoteInput{Capability: "video", Model: c.model, Variant: c.variant, Quantity: 1})
		if err != nil {
			t.Fatalf("%s quote: %v", c.name, err)
		}
		if view.UnitInbound != c.wantInbound || view.Variant != c.wantVariant {
			t.Fatalf("%s 匹配错误: %+v", c.name, view)
		}
	}

	if _, err := svc.SavePrice(ctx, "", billing.PriceInput{
		Capability: "video", Model: "vidx", Variant: "720p", CostPrice: 0.1, InboundPrice: 0.3, SuggestPrice: 0.6,
	}); err == nil || core.AsAppError(err).Code != core.CodeConflict {
		t.Fatalf("相同规格价目应冲突: %v", err)
	}
}

// TestTenantPriceStatusToggleKeepsVersion 验证 BYOK 仅启停价目时版本号不变，调整价格才自增。
func TestTenantPriceStatusToggleKeepsVersion(t *testing.T) {
	svc, _, _ := setupBilling(t)
	ctx := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t1", Code: "alpha", Name: "Alpha", Mode: "shared", AIMode: tenant.AIModeBYOK,
	})
	rows, err := svc.TenantListPrices(ctx, "")
	if err != nil || len(rows) == 0 {
		t.Fatalf("list tenant prices: err=%v len=%d", err, len(rows))
	}
	row := rows[0]
	toggled, err := svc.TenantSavePrice(ctx, row.ID, billing.PriceInput{
		Capability: row.Capability, Model: row.Model, Unit: row.Unit,
		CostPrice: row.CostPrice, RetailPrice: row.RetailPrice, Status: billing.PlanDisabled,
	})
	if err != nil {
		t.Fatalf("toggle status: %v", err)
	}
	if toggled.Version != row.Version || toggled.Status != billing.PlanDisabled {
		t.Fatalf("启停不应改变版本: before=%+v after=%+v", row, toggled)
	}
	repriced, err := svc.TenantSavePrice(ctx, row.ID, billing.PriceInput{
		Capability: row.Capability, Model: row.Model, Unit: row.Unit,
		CostPrice: row.CostPrice, RetailPrice: round4(row.RetailPrice + 1), Status: billing.PlanDisabled,
	})
	if err != nil {
		t.Fatalf("repricing: %v", err)
	}
	if repriced.Version == row.Version {
		t.Fatalf("调价应自增版本: %+v", repriced)
	}
}

// TestClientChargeForApp 验证插件应用计费：首次扣款、幂等、余额不足与流水过滤。
func TestClientChargeForApp(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	wallet, err := svc.ClientWalletOf(ctx, "end_user", "u-app")
	if err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if err := scopedDB(ctx, db).Model(&billing.ClientWallet{}).Where("id = ?", wallet.ID).Updates(map[string]any{
		"balance": 10, "total_recharge": 10,
	}).Error; err != nil {
		t.Fatalf("recharge: %v", err)
	}

	// 首次扣款成功。
	after, ledgerID, err := svc.ClientChargeForApp(ctx, "end_user", "u-app", "weather-app", 3.5, "", "ref-1")
	if err != nil {
		t.Fatalf("charge: %v", err)
	}
	if ledgerID == "" || after.Balance != 6.5 || after.TotalSpend != 3.5 {
		t.Fatalf("unexpected charge result: %+v ledger=%s", after, ledgerID)
	}

	// 同一 refId 幂等：不重复扣款，返回已有流水。
	again, dupID, err := svc.ClientChargeForApp(ctx, "end_user", "u-app", "weather-app", 3.5, "", "ref-1")
	if err != nil {
		t.Fatalf("charge again: %v", err)
	}
	if dupID != ledgerID || again.Balance != 6.5 || again.TotalSpend != 3.5 {
		t.Fatalf("idempotent charge broken: %+v ledger=%s", again, dupID)
	}

	// 流水字段：capability / ref_type / 金额 / 备注 / 余额快照。
	var row billing.ClientLedger
	if err := scopedDB(ctx, db).Where("id = ?", ledgerID).First(&row).Error; err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if row.Capability != "app:weather-app" || row.RefType != "app" || row.RefID != "ref-1" ||
		row.Amount != -3.5 || row.BalanceAfter != 6.5 || row.Remark != "应用消费" || row.Type != billing.ClientLedgerConsume {
		t.Fatalf("ledger fields unexpected: %+v", row)
	}

	// 其他应用的流水不应混入。
	if _, _, err := svc.ClientChargeForApp(ctx, "end_user", "u-app", "other-app", 1, "订阅", "ref-2"); err != nil {
		t.Fatalf("charge other app: %v", err)
	}
	rows, total, err := svc.ListClientAppLedger(ctx, "end_user", "u-app", "weather-app", core.PageQuery{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("list ledger: %v", err)
	}
	if total != 1 || len(rows) != 1 || rows[0].RefID != "ref-1" {
		t.Fatalf("app ledger filter broken: total=%d rows=%+v", total, rows)
	}

	// 余额不足：返回额度不足错误且不再扣款。
	if _, _, err := svc.ClientChargeForApp(ctx, "end_user", "u-app", "weather-app", 100, "", "ref-3"); err == nil ||
		core.AsAppError(err).Code != core.CodeAIQuota {
		t.Fatalf("expected quota error, got %v", err)
	}
	// 未开户钱包同样按余额不足处理。
	if _, _, err := svc.ClientChargeForApp(ctx, "end_user", "u-new", "weather-app", 1, "", "ref-4"); err == nil ||
		core.AsAppError(err).Code != core.CodeAIQuota {
		t.Fatalf("expected quota error for empty wallet, got %v", err)
	}

	// 未登录直接拒绝。
	if _, _, err := svc.ClientChargeForApp(ctx, "end_user", "", "weather-app", 1, "", "ref-5"); err == nil ||
		core.AsAppError(err).Code != core.CodeUnauthorized {
		t.Fatalf("empty user should be unauthorized: %v", err)
	}
	// 其余参数校验。
	cases := []struct {
		name, userID, appCode, refID string
		amount                       float64
	}{
		{"应用为空", "u-app", "", "r", 1},
		{"流水号为空", "u-app", "weather-app", "", 1},
		{"金额为零", "u-app", "weather-app", "r", 0},
		{"金额过大", "u-app", "weather-app", "r", 100001},
	}
	for _, c := range cases {
		if _, _, err := svc.ClientChargeForApp(ctx, "end_user", c.userID, c.appCode, c.amount, "", c.refID); err == nil ||
			core.AsAppError(err).Code != core.CodeBadRequest {
			t.Fatalf("%s 应返回参数错误: %v", c.name, err)
		}
	}
}
