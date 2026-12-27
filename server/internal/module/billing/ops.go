package billing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/ai"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"gorm.io/gorm"
)

// ---------- 报价模拟 ----------

// QuoteInput 报价入参：按能力、模型、规格与用量试算，不产生扣费。
type QuoteInput struct {
	Capability        string            `json:"capability"`
	Provider          string            `json:"provider"`
	Model             string            `json:"model"`
	Variant           string            `json:"variant"`
	Unit              string            `json:"unit"`
	Quantity          float64           `json:"quantity"`
	Params            map[string]string `json:"params,omitempty"`
	TokensIn          int               `json:"tokensIn,omitempty"`
	TokensOut         int               `json:"tokensOut,omitempty"`
	InputImages       int               `json:"inputImages,omitempty"`
	InputVideoSeconds float64           `json:"inputVideoSeconds,omitempty"`
	InputAudioSeconds float64           `json:"inputAudioSeconds,omitempty"`
}

// QuoteView 报价结果，三层价格快照。
type QuoteView struct {
	Capability    string  `json:"capability"`
	Model         string  `json:"model"`
	Variant       string  `json:"variant"`
	Unit          string  `json:"unit"`
	Quantity      float64 `json:"quantity"`
	PriceItemID   string  `json:"priceItemId"`
	PriceVersion  string  `json:"priceVersion"`
	UnitCost      float64 `json:"unitCost"`
	UnitInbound   float64 `json:"unitInbound"`
	UnitRetail    float64 `json:"unitRetail"`
	CostAmount    float64 `json:"costAmount"`
	InboundAmount float64 `json:"inboundAmount"`
	RetailAmount  float64 `json:"retailAmount"`
	GrossMargin   float64 `json:"grossMargin"`
}

// Quote 按当前生效价目试算金额；只读，不扣费、不落库。
func (s *Service) Quote(ctx context.Context, in QuoteInput) (*QuoteView, error) {
	in.Capability = strings.TrimSpace(in.Capability)
	in.Model = strings.TrimSpace(in.Model)
	in.Variant = strings.TrimSpace(in.Variant)
	in.Unit = strings.TrimSpace(in.Unit)
	if in.Capability == "" {
		return nil, core.BadRequest("能力类型不能为空")
	}
	qty := in.Quantity
	if qty <= 0 {
		qty = 1
	}
	tenantID, _ := tenantIDOf(ctx)
	meterIn := ai.MeterInput{
		Capability: in.Capability, Provider: strings.TrimSpace(in.Provider),
		Model: in.Model, Variant: in.Variant, Unit: in.Unit, Quantity: qty,
		Params: in.Params, TokensIn: in.TokensIn, TokensOut: in.TokensOut,
		InputImages: in.InputImages, InputVideoSeconds: in.InputVideoSeconds, InputAudioSeconds: in.InputAudioSeconds,
	}
	price, err := s.findPrice(ctx, tenantID, meterIn)
	if err != nil {
		return nil, err
	}
	if price == nil {
		return nil, core.NotFound("该能力尚未配置价目，请先在价目配置中维护")
	}
	fullCost, fullInbound, fullRetail, _ := priceAmounts(price, meterIn, qty)
	unitRetail := price.RetailPrice
	if unitRetail <= 0 {
		unitRetail = price.SuggestPrice
	}
	view := &QuoteView{
		Capability: in.Capability, Model: in.Model, Variant: price.Variant, Unit: price.Unit, Quantity: qty,
		PriceItemID: price.ID, PriceVersion: price.Version,
		UnitCost: price.CostPrice, UnitInbound: price.InboundPrice, UnitRetail: unitRetail,
		CostAmount:    round4(fullCost),
		InboundAmount: round4(fullInbound),
		RetailAmount:  round4(fullRetail),
	}
	view.GrossMargin = round4(view.InboundAmount - view.CostAmount)
	return view, nil
}

// ---------- 超额策略 ----------

const (
	throttlePerMinute = 120
	alertDedupeWindow = 10 * time.Minute
)

// addAlert 写入计费告警；同租户同类型在去重窗口内只保留一条。
func (s *Service) addAlert(ctx context.Context, tenantID, kind, level, message, refID string) {
	db := s.platform(ctx)
	var count int64
	if err := db.Model(&Alert{}).Where("tenant_id = ? AND kind = ? AND created_at >= ?", tenantID, kind, nowUTC().Add(-alertDedupeWindow)).
		Count(&count).Error; err == nil && count > 0 {
		return
	}
	_ = db.Create(&Alert{
		TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(),
		Kind: kind, Level: level, Message: message, RefID: refID,
		Status: AlertOpen, CreatedAt: nowUTC(),
	}).Error
}

// throttled 粗粒度限流：单租户每分钟用量条数超阈值即判定为受限。
func (s *Service) throttled(ctx context.Context, tenantID string) bool {
	var count int64
	if err := s.platform(ctx).Model(&Usage{}).
		Where("tenant_id = ? AND created_at >= ?", tenantID, nowUTC().Add(-time.Minute)).
		Count(&count).Error; err != nil {
		return false
	}
	return count >= throttlePerMinute
}

// quotaError 依据租户超额策略决定是否放行；放行时返回 nil。
func (s *Service) quotaError(ctx context.Context, cfg *tenant.Tenant, message string) error {
	policy := cfg.OverLimitPolicy
	switch policy {
	case tenant.OverLimitNotify:
		s.addAlert(ctx, cfg.ID, AlertQuotaExceeded, "warning", "租户额度已耗尽，按 notify 策略放行", cfg.Code)
		return nil
	case tenant.OverLimitDegrade:
		s.addAlert(ctx, cfg.ID, AlertDegraded, "warning", "租户额度已耗尽，建议降级到低成本模型", cfg.Code)
		return nil
	case tenant.OverLimitThrottle:
		if s.throttled(ctx, cfg.ID) {
			s.addAlert(ctx, cfg.ID, AlertThrottled, "warning", "租户调用频率超限，已触发限流", cfg.Code)
			return core.AIQuota("请求过于频繁，已触发限流，请稍后重试")
		}
		return nil
	default:
		return core.AIQuota(message)
	}
}

// ---------- 对账 ----------

// ReconcileRow 单个租户的钱包对账结果。
type ReconcileRow struct {
	TenantID      string  `json:"tenantId"`
	TenantName    string  `json:"tenantName"`
	WalletBalance float64 `json:"walletBalance"`
	LedgerNet     float64 `json:"ledgerNet"`
	Diff          float64 `json:"diff"`
}

// ReconcileView 对账结果：租户钱包流水与实际余额、平台账本与用量金额。
type ReconcileView struct {
	CheckedAt      time.Time      `json:"checkedAt"`
	WalletRows     []ReconcileRow `json:"walletRows"`
	WalletIssues   int            `json:"walletIssues"`
	PlatformLedger float64        `json:"platformLedger"`
	PlatformUsage  float64        `json:"platformUsage"`
	PlatformDiff   float64        `json:"platformDiff"`
	Healthy        bool           `json:"healthy"`
	Alerts         []Alert        `json:"alerts"`
}

// Reconcile 校验双账本一致性，并对差异写入告警。
func (s *Service) Reconcile(ctx context.Context) (*ReconcileView, error) {
	db := s.platform(ctx)
	out := &ReconcileView{CheckedAt: nowUTC(), WalletRows: []ReconcileRow{}}

	var wallets []Wallet
	if err := db.Find(&wallets).Error; err != nil {
		return nil, core.Internal(err)
	}
	type sumRow struct {
		TenantID string
		Amount   float64
	}
	var ledgerSums []sumRow
	if err := db.Model(&Ledger{}).Where("account_scope = ?", ScopeTenant).
		Select("tenant_id, COALESCE(SUM(amount),0) as amount").Group("tenant_id").Scan(&ledgerSums).Error; err != nil {
		return nil, core.Internal(err)
	}
	netByTenant := make(map[string]float64, len(ledgerSums))
	for _, row := range ledgerSums {
		netByTenant[row.TenantID] = round4(row.Amount)
	}
	names := s.tenantNames(ctx)
	for _, wallet := range wallets {
		net := netByTenant[wallet.TenantID]
		diff := round4(wallet.Balance - net)
		if diff > 0.01 || diff < -0.01 {
			out.WalletRows = append(out.WalletRows, ReconcileRow{
				TenantID: wallet.TenantID, TenantName: names[wallet.TenantID],
				WalletBalance: round4(wallet.Balance), LedgerNet: net, Diff: diff,
			})
			s.addAlert(ctx, wallet.TenantID, AlertReconcileDiff, "error",
				fmt.Sprintf("钱包余额与流水不一致：余额 %.4f，流水净额 %.4f", wallet.Balance, net), wallet.TenantID)
		}
	}
	out.WalletIssues = len(out.WalletRows)

	// 平台 AI 对账只统计 AI 消耗产生的流水，排除套餐、应用销售等非 AI 交易。
	if err := db.Model(&Ledger{}).
		Where("account_scope = ? AND type IN ? AND ref_type = ?", ScopePlatform, []string{LedgerConsume, LedgerRefund}, "usage").
		Select("COALESCE(SUM(amount),0)").Scan(&out.PlatformLedger).Error; err != nil {
		return nil, core.Internal(err)
	}
	if err := db.Model(&Usage{}).Where("status = ?", UsageCharged).
		Select("COALESCE(SUM(inbound_amount),0)").Scan(&out.PlatformUsage).Error; err != nil {
		return nil, core.Internal(err)
	}
	out.PlatformLedger = round4(out.PlatformLedger)
	out.PlatformUsage = round4(out.PlatformUsage)
	out.PlatformDiff = round4(out.PlatformUsage - out.PlatformLedger)
	if out.PlatformDiff > 0.01 || out.PlatformDiff < -0.01 {
		s.addAlert(ctx, "", AlertReconcileDiff, "error",
			fmt.Sprintf("平台收入与用量金额不一致：用量 %.4f，账本 %.4f", out.PlatformUsage, out.PlatformLedger), "platform")
	}

	var alerts []Alert
	if err := db.Where("status = ?", AlertOpen).Order("created_at desc").Limit(50).Find(&alerts).Error; err != nil {
		return nil, core.Internal(err)
	}
	out.Alerts = alerts
	out.Healthy = out.WalletIssues == 0 && out.PlatformDiff == 0
	return out, nil
}

// ListAlerts 平台侧查询计费告警。
func (s *Service) ListAlerts(ctx context.Context, status string) ([]Alert, error) {
	tx := s.platform(ctx).Order("created_at desc").Limit(200)
	if status != "" {
		tx = tx.Where("status = ?", status)
	}
	var rows []Alert
	if err := tx.Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	return rows, nil
}

// CloseAlert 关闭告警。
func (s *Service) CloseAlert(ctx context.Context, id string) error {
	res := s.platform(ctx).Model(&Alert{}).Where("id = ?", id).Update("status", AlertClosed)
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("告警不存在")
	}
	return nil
}

// ---------- 支付适配器 ----------

// PaymentRequest 在线支付下单上下文：订单、回调地址与终端信息。
type PaymentRequest struct {
	Order         *Order
	NotifyBaseURL string
	ClientIP      string
	ClientType    string // pc / mobile
	SettingID     string // 收款配置 ID：平台 default 或 tenant:<tenantID>
	ConfigVer     string // 下单时绑定的收款配置版本
	Scene         string // billing_order / client_order / app_order
}

// PaymentProvider 在线支付适配器；默认按后台收款配置选择渠道，未配置时返回未开启。
type PaymentProvider interface {
	Name() string
	Create(ctx context.Context, req PaymentRequest) (*PaymentIntent, error)
}

// PaymentIntent 支付意图：前端据此跳转收银台或展示二维码；未开启时 Enabled=false。
type PaymentIntent struct {
	Provider  string     `json:"provider"`
	OrderID   string     `json:"orderId"`
	OrderNo   string     `json:"orderNo"`
	Amount    float64    `json:"amount"`
	PayURL    string     `json:"payUrl"`
	QRCode    string     `json:"qrCode"`
	QRContent string     `json:"qrContent"`
	TradeNo   string     `json:"tradeNo"`
	Channel   string     `json:"channel"`
	Enabled   bool       `json:"enabled"`
	Remark    string     `json:"remark"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

// MockPaymentProvider 本地联调用的模拟收银台，通过环境变量
// BILLING_PAYMENT_PROVIDER=mock 启用，生产环境保持关闭。
type MockPaymentProvider struct{}

func (MockPaymentProvider) Name() string { return "mock" }

func (MockPaymentProvider) Create(_ context.Context, req PaymentRequest) (*PaymentIntent, error) {
	order := req.Order
	expire := nowUTC().Add(30 * time.Minute)
	return &PaymentIntent{
		Provider: "mock", OrderID: order.ID, OrderNo: order.OrderNo, Amount: order.Amount,
		PayURL: "/billing/mock-pay?orderNo=" + order.OrderNo, Channel: "mock",
		Enabled: true, Remark: "模拟支付：确认后立即到账", ExpiresAt: &expire,
	}, nil
}

// PaymentOptions 支付意图的终端上下文，由 HTTP 层传入。
type PaymentOptions struct {
	NotifyBaseURL string
	ClientIP      string
	ClientType    string
}

// PaymentIntentFor 生成订单支付意图；平台与租户订单共用，tenantScoped 控制数据范围。
func (s *Service) PaymentIntentFor(ctx context.Context, orderID string, tenantScoped bool, opts PaymentOptions) (*PaymentIntent, error) {
	var order Order
	db := s.platform(ctx)
	if tenantScoped {
		db = s.conn(ctx)
	}
	if err := db.Where("id = ?", orderID).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("订单不存在")
		}
		return nil, core.Internal(err)
	}
	if order.Status != OrderPending {
		return nil, core.BadRequest("仅待支付订单可发起支付")
	}
	if s.payment == nil {
		return &PaymentIntent{
			OrderID: order.ID, OrderNo: order.OrderNo, Amount: order.Amount,
			Channel: order.Channel, Enabled: false,
			Remark: "在线支付未开启，请线下打款后联系管理员确认到账",
		}, nil
	}
	tenantID := ""
	if tenantScoped {
		tenantID = order.TenantID
		if tc := core.TenantFrom(ctx); tc != nil {
			tenantID = tc.ID
		}
	}
	settingID, version, err := s.resolvePaymentSetting(ctx, tenantID, order.Channel)
	if err != nil {
		return nil, err
	}
	return s.payment.Create(ctx, PaymentRequest{
		Order: &order, NotifyBaseURL: opts.NotifyBaseURL, ClientIP: opts.ClientIP, ClientType: opts.ClientType,
		SettingID: settingID, ConfigVer: version, Scene: "billing_order",
	})
}
