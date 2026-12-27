package billing

import (
	"context"
	"net/http"
	"os"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// Module 计费模块：套餐、订阅、钱包、双账本、订单与用量。
type Module struct {
	core.BaseModule
	svc     *Service
	handler *Handler
	db      *gorm.DB
}

func NewModule(db *gorm.DB) *Module {
	svc := NewService(db)
	// 默认使用后台收款配置对接支付宝/微信；本地联调可用 BILLING_PAYMENT_PROVIDER=mock 打开模拟收银台。
	svc.SetPayment(NewOnlinePaymentProvider(svc))
	svc.SetExternalPayment(NewOnlinePaymentProvider(svc))
	if os.Getenv("BILLING_PAYMENT_PROVIDER") == "mock" {
		svc.SetPayment(MockPaymentProvider{})
		svc.SetExternalPayment(MockPaymentProvider{})
	}
	return &Module{svc: svc, handler: NewHandler(svc), db: db}
}

func (m *Module) Name() string { return "billing" }

// Service 返回计费服务，供 AI 结算注入。
func (m *Module) Service() *Service { return m.svc }

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "billing",
			Version: 1,
			Name:    "init_billing",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(
					&Plan{},
					&PriceItem{},
					&Subscription{},
					&Wallet{},
					&Ledger{},
					&Order{},
					&Usage{},
				)
			},
		},
		{
			Module:  "billing",
			Version: 2,
			Name:    "add_redeem_code",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&RedeemCode{})
			},
		},
		{
			Module:  "billing",
			Version: 3,
			Name:    "client_billing",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(
					&Usage{},
					&ClientPlan{},
					&ClientSubscription{},
					&ClientWallet{},
					&ClientLedger{},
					&ClientOrder{},
					&ClientRedeemCode{},
				)
			},
		},
		{
			Module:  "billing",
			Version: 4,
			Name:    "billing_ops",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Alert{})
			},
		},
		{
			Module:  "billing",
			Version: 5,
			Name:    "payment_channels",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&PaymentSetting{})
			},
		},
		{
			Module:  "billing",
			Version: 6,
			Name:    "tenant_payment_channels",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&PaymentSetting{})
			},
		},
		{
			Module:  "billing",
			Version: 7,
			Name:    "tenant_price_items",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&PriceItem{})
			},
		},
		{
			Module:  "billing",
			Version: 8,
			Name:    "price_suggest_retail_split",
			Up: func(ctx context.Context, db *gorm.DB) error {
				if err := db.AutoMigrate(&PriceItem{}); err != nil {
					return err
				}
				// 历史上平台的零售价即建议零售价，迁移到新字段，零售价留给租户自行设置。
				if err := db.Exec("UPDATE billing_price_item SET suggest_price = retail_price WHERE tenant_id = '' AND suggest_price = 0").Error; err != nil {
					return err
				}
				return db.Exec("UPDATE billing_price_item SET retail_price = 0 WHERE tenant_id = ''").Error
			},
		},
		{
			Module:  "billing",
			Version: 9,
			Name:    "price_variant",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&PriceItem{})
			},
		},
		{
			Module:  "billing",
			Version: 10,
			Name:    "payment_txn",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&PaymentTxn{})
			},
		},
		{
			Module:  "billing",
			Version: 11,
			Name:    "client_redeem_member_card",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&ClientRedeemCode{})
			},
		},
		{
			Module:  "billing",
			Version: 12,
			Name:    "fix_client_plan_features",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 早期演示套餐把对话额度误写成“次”，图片额度也少写一位，按实际额度修正。
				oldFeatures := map[string]string{
					"member-free":  `["每月 100 次对话额度","每月 10 张图片"]`,
					"member-month": `["每月 3000 次对话额度","每月 200 张图片","10 万字符语音合成"]`,
					"member-year":  `["每月 5000 次对话额度","每月 300 张图片","每月 30 分钟视频"]`,
				}
				newFeatures := map[string]string{
					"member-free":  `["每月 10 万 tokens 对话额度","每月 10 张图片"]`,
					"member-month": `["每月 300 万 tokens 对话额度","每月 200 张图片","10 万字符语音合成"]`,
					"member-year":  `["每月 5000 万 tokens 对话额度","每月 3000 张图片","30 分钟视频生成"]`,
				}
				for code, oldValue := range oldFeatures {
					if err := db.Exec(
						"UPDATE billing_client_plan SET features_json = ? WHERE code = ? AND features_json = ?",
						newFeatures[code], code, oldValue,
					).Error; err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			Module:  "billing",
			Version: 13,
			Name:    "tenant_model_price",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&TenantModelPrice{})
			},
		},
		{
			Module:  "billing",
			Version: 14,
			Name:    "tenant_model_input_retail",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 新增输入类型零售价覆盖字段。
				return db.AutoMigrate(&TenantModelPrice{})
			},
		},
		{
			Module:  "billing",
			Version: 15,
			Name:    "payment_txn_setting_and_usage_unique",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 支付交易绑定收款配置与业务场景；用量按租户+能力+请求号保证结算幂等。
				if err := db.AutoMigrate(&PaymentTxn{}, &Usage{}); err != nil {
					return err
				}
				return database.CreateIndexIfNotExists(db, "billing_usage", "uk_billing_usage_tenant_cap_req", "tenant_id, capability, request_id", true)
			},
		},
	}
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "platform:billing:overview:view", Name: "计费看板", Module: "billing", Type: "menu"},
		{Code: "platform:billing:plan:list", Name: "套餐管理", Module: "billing", Type: "menu"},
		{Code: "platform:billing:plan:save", Name: "保存套餐", Module: "billing", Type: "button"},
		{Code: "platform:billing:price:list", Name: "价目配置", Module: "billing", Type: "menu"},
		{Code: "platform:billing:price:save", Name: "保存价目", Module: "billing", Type: "button"},
		{Code: "platform:billing:order:list", Name: "订单管理", Module: "billing", Type: "menu"},
		{Code: "platform:billing:order:review", Name: "订单确认", Module: "billing", Type: "button"},
		{Code: "platform:billing:usage:list", Name: "平台用量", Module: "billing", Type: "api"},
		{Code: "platform:billing:redeem:list", Name: "卡密管理", Module: "billing", Type: "menu"},
		{Code: "platform:billing:redeem:manage", Name: "生成卡密", Module: "billing", Type: "button"},
		{Code: "platform:billing:ops:manage", Name: "对账与告警", Module: "billing", Type: "button"},
		{Code: "platform:billing:payment:manage", Name: "收款接口配置", Module: "billing", Type: "button"},

		{Code: "admin:billing:plan:view", Name: "进件套餐", Module: "billing", Type: "menu"},
		{Code: "admin:billing:order:create", Name: "下单与充值", Module: "billing", Type: "button"},
		{Code: "admin:billing:order:confirm", Name: "订单确认到账", Module: "billing", Type: "button"},
		{Code: "admin:billing:wallet:view", Name: "钱包与账单", Module: "billing", Type: "menu"},
		{Code: "admin:billing:usage:view", Name: "用量报表", Module: "billing", Type: "menu"},
		{Code: "admin:billing:price:view", Name: "价目配置", Module: "billing", Type: "menu"},
		{Code: "admin:billing:price:save", Name: "保存价目", Module: "billing", Type: "button"},
		{Code: "admin:billing:client:view", Name: "C 端计费", Module: "billing", Type: "menu"},
		{Code: "admin:billing:client:manage", Name: "C 端计费配置", Module: "billing", Type: "button"},
	}
}

func (m *Module) Menus() []core.Menu {
	return []core.Menu{
		{
			Key:      "platform-group-billing",
			Title:    "财务管理",
			Icon:     "Coin",
			Path:     "/group/billing",
			Audience: core.AudiencePlatform,
			Sort:     6,
		},
		{
			Key:        "platform-billing-overview",
			Parent:     "platform-group-billing",
			Title:      "财务看板",
			Path:       "/billing/overview",
			Component:  "platform/billing/overview/index",
			Permission: "platform:billing:overview:view",
			Audience:   core.AudiencePlatform,
			Sort:       1,
		},
		{
			Key:        "platform-billing-plans",
			Parent:     "platform-group-billing",
			Title:      "套餐列表",
			Path:       "/billing/plans",
			Component:  "platform/billing/plan/index",
			Permission: "platform:billing:plan:list",
			Audience:   core.AudiencePlatform,
			Sort:       2,
		},
		{
			Key:        "platform-billing-orders",
			Parent:     "platform-group-billing",
			Title:      "订单管理",
			Path:       "/billing/orders",
			Component:  "platform/billing/order/index",
			Permission: "platform:billing:order:list",
			Audience:   core.AudiencePlatform,
			Sort:       4,
		},
		{
			Key:        "platform-billing-redeem",
			Parent:     "platform-group-billing",
			Title:      "卡密管理",
			Path:       "/billing/redeem-codes",
			Component:  "platform/billing/redeem/index",
			Permission: "platform:billing:redeem:list",
			Audience:   core.AudiencePlatform,
			Sort:       5,
		},
		{
			Key:      "admin-group-billing",
			Title:    "财务管理",
			Icon:     "Wallet",
			Path:     "/group/billing",
			Audience: core.AudienceAdmin,
			Sort:     50,
		},
		{
			Key:        "admin-billing-usage",
			Parent:     "admin-group-billing",
			Title:      "用量报表",
			Icon:       "TrendCharts",
			Path:       "/billing/usage",
			Component:  "tenant/billing/usage/index",
			Permission: "admin:billing:usage:view",
			Audience:   core.AudienceAdmin,
			Sort:       10,
		},
		{
			Key:        "admin-billing-package",
			Parent:     "admin-group-billing",
			Title:      "进件套餐",
			Icon:       "Box",
			Path:       "/billing/package",
			Component:  "tenant/billing/package/index",
			Permission: "admin:billing:plan:view",
			Audience:   core.AudienceAdmin,
			Sort:       20,
		},
		{
			Key:        "admin-billing-price",
			Parent:     "admin-group-billing",
			Title:      "价目配置",
			Icon:       "PriceTag",
			Path:       "/billing/price",
			Component:  "tenant/billing/price/index",
			Permission: "admin:billing:price:view",
			Audience:   core.AudienceAdmin,
			Sort:       30,
		},
		{
			Key:        "admin-billing-client",
			Parent:     "admin-group-billing",
			Title:      "用户套餐",
			Icon:       "User",
			Path:       "/billing/client",
			Component:  "tenant/billing/client/index",
			Permission: "admin:billing:client:view",
			Audience:   core.AudienceAdmin,
			Sort:       40,
		},
		{
			Key:        "admin-billing-client-ledger",
			Parent:     "admin-group-billing",
			Title:      "钱包流水",
			Icon:       "Coin",
			Path:       "/billing/client/ledger",
			Component:  "tenant/billing/client/ledger",
			Permission: "admin:billing:client:view",
			Audience:   core.AudienceAdmin,
			Sort:       42,
		},
		{
			Key:        "admin-billing-client-codes",
			Parent:     "admin-group-billing",
			Title:      "会员卡密",
			Icon:       "Ticket",
			Path:       "/billing/client/codes",
			Component:  "tenant/billing/client/codes",
			Permission: "admin:billing:client:view",
			Audience:   core.AudienceAdmin,
			Sort:       44,
		},
		{
			Key:        "admin-billing-order",
			Parent:     "admin-group-billing",
			Title:      "用户订单",
			Icon:       "List",
			Path:       "/billing/orders",
			Component:  "tenant/billing/order/index",
			Permission: "admin:billing:client:view",
			Audience:   core.AudienceAdmin,
			Sort:       50,
		},
	}
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	h := m.handler

	r.Add(core.AudiencePlatform, http.MethodGet, "/billing/overview", h.PlatformOverview, core.Perm("platform:billing:overview:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/billing/trend", h.PlatformTrend, core.Perm("platform:billing:overview:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/billing/plans", h.PlatformPlans, core.Perm("platform:billing:plan:list"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/billing/plans", h.SavePlan, core.Perm("platform:billing:plan:save"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/billing/plans/:id", h.SavePlan, core.Perm("platform:billing:plan:save"))
	r.Add(core.AudiencePlatform, http.MethodDelete, "/billing/plans/:id", h.DeletePlan, core.Perm("platform:billing:plan:save"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/billing/prices", h.PlatformPrices, core.Perm("platform:billing:price:list"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/billing/prices", h.SavePrice, core.Perm("platform:billing:price:save"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/billing/prices/:id", h.SavePrice, core.Perm("platform:billing:price:save"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/billing/orders", h.PlatformOrders, core.Perm("platform:billing:order:list"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/billing/orders/:id/pay", h.PayOrder, core.Perm("platform:billing:order:review"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/billing/orders/:id/cancel", h.CancelOrder, core.Perm("platform:billing:order:review"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/billing/usage", h.PlatformUsage, core.Perm("platform:billing:usage:list"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/billing/redeem-codes", h.PlatformRedeemCodes, core.Perm("platform:billing:redeem:list"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/billing/redeem-codes", h.GenerateRedeemCodes, core.Perm("platform:billing:redeem:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/billing/redeem-codes/:id/disable", h.DisableRedeemCode, core.Perm("platform:billing:redeem:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/billing/quote", h.PlatformQuote, core.Perm("platform:billing:price:list"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/billing/reconcile", h.PlatformReconcile, core.Perm("platform:billing:ops:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/billing/alerts", h.PlatformAlerts, core.Perm("platform:billing:ops:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/billing/alerts/:id/close", h.CloseAlert, core.Perm("platform:billing:ops:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/billing/orders/:id/pay-intent", h.PlatformPaymentIntent, core.Perm("platform:billing:order:list"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/billing/payment/config", h.PlatformPaymentConfig, core.Perm("platform:billing:payment:manage"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/billing/payment/config", h.SavePlatformPaymentConfig, core.Perm("platform:billing:payment:manage"))

	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/payment/config", h.TenantPaymentConfig, core.Perm("admin:site:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/billing/payment/config", h.SaveTenantPaymentConfig, core.Perm("admin:site:update"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/summary", h.Summary, core.Perm("admin:billing:plan:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/trend", h.Trend, core.Perm("admin:billing:usage:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/plans", h.TenantPlans, core.Perm("admin:billing:plan:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/subscribe", h.Subscribe, core.Perm("admin:billing:order:create"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/pay-channels", h.PayChannels, core.Perm("admin:billing:order:create"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/recharge", h.Recharge, core.Perm("admin:billing:order:create"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/redeem", h.Redeem, core.Perm("admin:billing:order:create"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/orders", h.TenantOrders, core.Perm("admin:billing:wallet:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/orders/:id", h.TenantOrder, core.Perm("admin:billing:order:create"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/prices", h.TenantPrices, core.Perm("admin:billing:price:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/prices", h.SaveTenantPrice, core.Perm("admin:billing:price:save"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/billing/prices/:id", h.SaveTenantPrice, core.Perm("admin:billing:price:save"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/model-prices", h.TenantModelPrices, core.Perm("admin:billing:price:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/billing/model-prices", h.SaveTenantModelPrice, core.Perm("admin:billing:price:save"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/orders/:id/cancel", h.CancelOwnOrder, core.Perm("admin:billing:order:create"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/orders/:id/confirm", h.ConfirmOrder, core.Perm("admin:billing:order:confirm"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/ledger", h.Ledger, core.Perm("admin:billing:wallet:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/quote", h.TenantQuote, core.Perm("admin:billing:usage:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/orders/:id/pay-intent", h.TenantPaymentIntent, core.Perm("admin:billing:order:create"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/usage", h.TenantUsage, core.Perm("admin:billing:usage:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/client/config", h.ClientConfig, core.Perm("admin:billing:client:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/billing/client/config", h.SaveClientConfig, core.Perm("admin:billing:client:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/client/plans", h.ClientPlans, core.Perm("admin:billing:client:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/client/plans", h.SaveClientPlan, core.Perm("admin:billing:client:manage"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/billing/client/plans/:id", h.SaveClientPlan, core.Perm("admin:billing:client:manage"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/billing/client/plans/:id", h.DeleteClientPlan, core.Perm("admin:billing:client:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/client/orders", h.ClientOrders, core.Perm("admin:billing:client:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/client/orders/:id/pay", h.PayClientOrder, core.Perm("admin:billing:client:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/client/redeem-codes", h.ClientRedeemCodes, core.Perm("admin:billing:client:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/client/redeem-codes", h.GenerateClientRedeemCodes, core.Perm("admin:billing:client:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/client/redeem-codes/:id/disable", h.DisableClientRedeemCode, core.Perm("admin:billing:client:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/client/redeem-codes/:id/enable", h.EnableClientRedeemCode, core.Perm("admin:billing:client:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/billing/client/wallet/grant", h.GrantClientWallet, core.Perm("admin:billing:client:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/client/users", h.SearchClientUsers, core.Perm("admin:billing:client:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/client/ledger", h.ClientLedger, core.Perm("admin:billing:client:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/client/overview", h.ClientOverview, core.Perm("admin:billing:client:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/billing/client/recharge-stats", h.ClientRechargeStats, core.Perm("admin:billing:client:view"))

	r.Add(core.AudienceClient, http.MethodGet, "/billing/summary", h.ClientSummary)
	r.Add(core.AudienceClient, http.MethodGet, "/billing/usage", h.ClientUsage)
	r.Add(core.AudienceClient, http.MethodPost, "/billing/quote", h.ClientQuote)
	r.Add(core.AudienceClient, http.MethodGet, "/billing/client/config", h.ClientPublicConfig, core.Public())
	r.Add(core.AudienceClient, http.MethodGet, "/billing/client/plans", h.ClientPublicPlans, core.Public())
	r.Add(core.AudienceClient, http.MethodPost, "/billing/client/orders", h.CreateClientOrder)
	r.Add(core.AudienceClient, http.MethodPost, "/billing/client/orders/:id/pay-intent", h.ClientPaymentIntent)
	r.Add(core.AudienceClient, http.MethodGet, "/billing/client/orders", h.MyClientOrders)
	r.Add(core.AudienceClient, http.MethodGet, "/billing/client/wallet", h.MyClientWallet)
	r.Add(core.AudienceClient, http.MethodGet, "/billing/client/ledger", h.MyClientLedger)
	r.Add(core.AudienceClient, http.MethodPost, "/billing/client/redeem", h.RedeemClientCode)

	// 支付渠道异步通知：公开回调，由渠道侧签名校验保证安全。
	r.Add(core.AudienceOpen, http.MethodPost, "/payment/alipay/notify", h.AlipayNotify, core.Public())
	r.Add(core.AudienceOpen, http.MethodPost, "/payment/wechat/notify", h.WechatNotify, core.Public())
}

func (m *Module) Start(ctx context.Context) error {
	return m.svc.seed(ctx)
}
