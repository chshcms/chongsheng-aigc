package billing

import (
	"time"

	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/ai"
)

// 套餐状态。
const (
	PlanActive   = "active"
	PlanDisabled = "disabled"
)

// 订阅状态。
const (
	SubActive  = "active"
	SubExpired = "expired"
)

// 订单类型与状态。
const (
	OrderKindRecharge     = "recharge"
	OrderKindSubscription = "subscription"

	OrderPending  = "pending"
	OrderPaid     = "paid"
	OrderCanceled = "canceled"
)

// 订单支付渠道。
const (
	OrderChannelWallet = "wallet"
	OrderChannelAlipay = "alipay"
	OrderChannelWechat = "wechat"
	OrderChannelManual = "manual"
	OrderChannelFree   = "free"
	// OrderChannelMiniApp 小程序虚拟支付。
	OrderChannelMiniApp = "miniapp"
)

// 账本维度。
const (
	ScopeTenant   = "tenant"
	ScopePlatform = "platform"

	LedgerRecharge     = "recharge"
	LedgerConsume      = "consume"
	LedgerRefund       = "refund"
	LedgerSubscription = "subscription"
	LedgerAppSale      = "app_sale"
)

// 计费用量状态：held 为提交前的预扣占用，成功后转 charged，失败/超时转 expired。
const (
	UsageHeld     = "held"
	UsageCharged  = "charged"
	UsageRefunded = "refunded"
	UsageExpired  = "expired"
)

// 用量来源：platform 走平台计费体系；byok 由租户自备厂商密钥，仅记用量。
const (
	SourcePlatform = "platform"
	SourceBYOK     = "byok"
)

// C 端计费模式。
const (
	ClientModeShared      = "shared"      // 沿用租户套餐与钱包
	ClientModeIndependent = "independent" // 租户自建会员与钱包
	ClientModeFree        = "free"        // C 端免费使用，仅记用量
)

// C 端账本类型。
const (
	ClientLedgerRecharge = "recharge"
	ClientLedgerConsume  = "consume"
	ClientLedgerRefund   = "refund"
	ClientLedgerGrant    = "grant"
)

// 卡密状态。
const (
	RedeemUnused   = "unused"
	RedeemUsed     = "used"
	RedeemDisabled = "disabled"
)

// 卡密类型：余额卡直接入钱包，会员卡兑换后开通对应会员套餐。
const (
	RedeemKindBalance = "balance"
	RedeemKindMember  = "member"
)

// Plan 平台套餐：定义月费与各能力包含的额度。
type Plan struct {
	ID           string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	Code         string    `gorm:"column:code;size:32;not null;uniqueIndex:uk_plan_code" json:"code"`
	Name         string    `gorm:"column:name;size:64;not null" json:"name"`
	Description  string    `gorm:"column:description;size:255" json:"description"`
	Price        float64   `gorm:"column:price;not null;default:0" json:"price"`
	PeriodDays   int       `gorm:"column:period_days;not null;default:30" json:"periodDays"`
	QuotaJSON    string    `gorm:"column:quota_json;type:text;not null;default:'{}'" json:"-"`
	FeaturesJSON string    `gorm:"column:features_json;type:text;not null;default:'[]'" json:"-"`
	Status       string    `gorm:"column:status;size:16;not null;default:active" json:"status"`
	Sort         int       `gorm:"column:sort;not null;default:0" json:"sort"`
	CreatedAt    time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt    time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (Plan) TableName() string { return "billing_plan" }

// PriceItem 平台三层价目表：成本价 / 默认进件价 / 建议零售价。
// Model 为空字符串表示该能力的默认条目（通配）。
// Variant 为规格档位（分辨率 / 尺寸 / 音色等），为空表示该模型下的默认规格。
type PriceItem struct {
	ID           string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	TenantID     string    `gorm:"column:tenant_id;size:26;not null;default:'';index" json:"tenantId,omitempty"`
	Capability   string    `gorm:"column:capability;size:16;not null;index" json:"capability"`
	Model        string    `gorm:"column:model;size:64;not null;default:''" json:"model"`
	Variant      string    `gorm:"column:variant;size:64;not null;default:''" json:"variant"`
	Unit         string    `gorm:"column:unit;size:16;not null" json:"unit"`
	CostPrice    float64   `gorm:"column:cost_price;not null;default:0" json:"costPrice"`
	InboundPrice float64   `gorm:"column:inbound_price;not null;default:0" json:"inboundPrice"`
	RetailPrice  float64   `gorm:"column:retail_price;not null;default:0" json:"retailPrice"`
	SuggestPrice float64   `gorm:"column:suggest_price;not null;default:0" json:"suggestPrice"`
	Version      string    `gorm:"column:version;size:32;not null;default:v1" json:"version"`
	Status       string    `gorm:"column:status;size:16;not null;default:active" json:"status"`
	CreatedAt    time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt    time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
	// InputPrices 模型价目中的输入价格（text/image/video/audio），仅内存使用，不落库。
	InputPrices map[string]ai.PriceTier `gorm:"-" json:"-"`
}

func (PriceItem) TableName() string { return "billing_price_item" }

// Subscription 租户套餐订阅。
type Subscription struct {
	database.TenantBase
	ID        string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	PlanCode  string     `gorm:"column:plan_code;size:32;not null" json:"planCode"`
	PlanName  string     `gorm:"column:plan_name;size:64" json:"planName"`
	Status    string     `gorm:"column:status;size:16;not null;default:active" json:"status"`
	StartedAt time.Time  `gorm:"column:started_at;not null" json:"startedAt"`
	ExpireAt  *time.Time `gorm:"column:expire_at" json:"expireAt"`
	QuotaJSON string     `gorm:"column:quota_json;type:text;not null;default:'{}'" json:"-"`
	CreatedAt time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (Subscription) TableName() string { return "billing_subscription" }

// Wallet 租户钱包（人民币）。
type Wallet struct {
	database.TenantBase
	ID            string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	Balance       float64   `gorm:"column:balance;not null;default:0" json:"balance"`
	TotalRecharge float64   `gorm:"column:total_recharge;not null;default:0" json:"totalRecharge"`
	TotalSpend    float64   `gorm:"column:total_spend;not null;default:0" json:"totalSpend"`
	Currency      string    `gorm:"column:currency;size:8;not null;default:CNY" json:"currency"`
	CreatedAt     time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt     time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (Wallet) TableName() string { return "billing_wallet" }

// Ledger 双账本流水：租户钱包与平台收入各记一条。
type Ledger struct {
	database.TenantBase
	ID           string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	AccountScope string    `gorm:"column:account_scope;size:16;not null;default:tenant;index" json:"accountScope"`
	Type         string    `gorm:"column:type;size:16;not null;index" json:"type"`
	Amount       float64   `gorm:"column:amount;not null;default:0" json:"amount"`
	BalanceAfter float64   `gorm:"column:balance_after;not null;default:0" json:"balanceAfter"`
	Capability   string    `gorm:"column:capability;size:16" json:"capability"`
	RefType      string    `gorm:"column:ref_type;size:16" json:"refType"`
	RefID        string    `gorm:"column:ref_id;size:64;index" json:"refId"`
	Remark       string    `gorm:"column:remark;size:255" json:"remark"`
	CreatedAt    time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	// 用户信息，列表查询时填充，不落库。
	Nickname string `gorm:"-" json:"nickname,omitempty"`
	Phone    string `gorm:"-" json:"phone,omitempty"`
	Email    string `gorm:"-" json:"email,omitempty"`
}

func (Ledger) TableName() string { return "billing_ledger" }

// Order 充值 / 套餐订单，支付由平台线下确认。
type Order struct {
	database.TenantBase
	ID        string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	OrderNo   string     `gorm:"column:order_no;size:40;not null;uniqueIndex:uk_order_no" json:"orderNo"`
	Kind      string     `gorm:"column:kind;size:16;not null;default:recharge" json:"kind"`
	PlanCode  string     `gorm:"column:plan_code;size:32" json:"planCode"`
	PlanName  string     `gorm:"-" json:"planName,omitempty"`
	Amount    float64    `gorm:"column:amount;not null;default:0" json:"amount"`
	Status    string     `gorm:"column:status;size:16;not null;default:pending;index" json:"status"`
	Channel   string     `gorm:"column:channel;size:16;not null;default:manual" json:"channel"`
	Remark    string     `gorm:"column:remark;size:255" json:"remark"`
	PaidAt    *time.Time `gorm:"column:paid_at" json:"paidAt"`
	CreatedAt time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
	// 下单用户信息，列表查询时填充，不落库。
	Nickname string `gorm:"-" json:"nickname,omitempty"`
	Phone    string `gorm:"-" json:"phone,omitempty"`
	Email    string `gorm:"-" json:"email,omitempty"`
}

func (Order) TableName() string { return "billing_order" }

// PaymentTxn 在线支付交易索引：共享库记录，供支付回调按订单号反查租户与订单。
type PaymentTxn struct {
	ID        string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	OrderNo   string     `gorm:"column:order_no;size:40;not null;uniqueIndex:uk_payment_txn_order_no" json:"orderNo"`
	OrderID   string     `gorm:"column:order_id;size:26;not null;index" json:"orderId"`
	TenantID  string     `gorm:"column:tenant_id;size:26;not null;index" json:"tenantId"`
	Channel   string     `gorm:"column:channel;size:16;not null" json:"channel"`
	Provider  string     `gorm:"column:provider;size:16;not null;default:''" json:"provider"`
	SettingID string     `gorm:"column:setting_id;size:80;not null;default:''" json:"settingId"`
	ConfigVer string     `gorm:"column:config_ver;size:32;not null;default:''" json:"configVer"`
	Scene     string     `gorm:"column:scene;size:32;not null;default:''" json:"scene"`
	TradeNo   string     `gorm:"column:trade_no;size:64" json:"tradeNo"`
	Amount    float64    `gorm:"column:amount;not null;default:0" json:"amount"`
	Status    string     `gorm:"column:status;size:16;not null;default:pending" json:"status"`
	PaidAt    *time.Time `gorm:"column:paid_at" json:"paidAt"`
	CreatedAt time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (PaymentTxn) TableName() string { return "billing_payment_txn" }

// Usage 计费用量明细，保存三层价格快照，保证调价后可复算。
type Usage struct {
	database.TenantBase
	ID              string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	RequestID       string    `gorm:"column:request_id;size:64;not null;index" json:"requestId"`
	Capability      string    `gorm:"column:capability;size:16;not null;index" json:"capability"`
	Scene           string    `gorm:"column:scene;size:64" json:"scene"`
	Provider        string    `gorm:"column:provider;size:32" json:"provider"`
	Model           string    `gorm:"column:model;size:64" json:"model"`
	UserType        string    `gorm:"column:user_type;size:16" json:"userType"`
	UserID          string    `gorm:"column:user_id;size:26" json:"userId"`
	Quantity        float64   `gorm:"column:quantity;not null;default:0" json:"quantity"`
	Unit            string    `gorm:"column:unit;size:16" json:"unit"`
	QuotaUsed       float64   `gorm:"column:quota_used;not null;default:0" json:"quotaUsed"`
	TokensIn        int       `gorm:"column:tokens_in;not null;default:0" json:"tokensIn"`
	TokensOut       int       `gorm:"column:tokens_out;not null;default:0" json:"tokensOut"`
	Source          string    `gorm:"column:source;size:16;not null;default:platform;index" json:"source"`
	ClientQuotaUsed float64   `gorm:"column:client_quota_used;not null;default:0" json:"clientQuotaUsed"`
	ClientCharge    float64   `gorm:"column:client_charge;not null;default:0" json:"clientCharge"`
	PriceItemID     string    `gorm:"column:price_item_id;size:26" json:"priceItemId"`
	PriceVersion    string    `gorm:"column:price_version;size:32" json:"priceVersion"`
	UnitCost        float64   `gorm:"column:unit_cost;not null;default:0" json:"unitCost"`
	UnitInbound     float64   `gorm:"column:unit_inbound;not null;default:0" json:"unitInbound"`
	UnitRetail      float64   `gorm:"column:unit_retail;not null;default:0" json:"unitRetail"`
	CostAmount      float64   `gorm:"column:cost_amount;not null;default:0" json:"costAmount"`
	InboundAmount   float64   `gorm:"column:inbound_amount;not null;default:0" json:"inboundAmount"`
	RetailAmount    float64   `gorm:"column:retail_amount;not null;default:0" json:"retailAmount"`
	Status          string    `gorm:"column:status;size:16;not null;default:charged" json:"status"`
	CreatedAt       time.Time `gorm:"column:created_at;not null;index" json:"createdAt"`
	// 报表展示用：钱包实际扣费金额与扣费用量，不落库。
	WalletAmount   float64 `gorm:"-" json:"walletAmount,omitempty"`
	WalletQuantity float64 `gorm:"-" json:"walletQuantity,omitempty"`
}

func (Usage) TableName() string { return "billing_usage" }

// RedeemCode 平台发行的充值卡密，租户兑换后直接入钱包。
// 该表属于平台级数据，不参与租户隔离。
type RedeemCode struct {
	ID         string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	Code       string     `gorm:"column:code;size:32;not null;uniqueIndex:uk_redeem_code" json:"code"`
	Amount     float64    `gorm:"column:amount;not null;default:0" json:"amount"`
	Status     string     `gorm:"column:status;size:16;not null;default:unused;index" json:"status"`
	BatchNo    string     `gorm:"column:batch_no;size:32;index" json:"batchNo"`
	TenantID   string     `gorm:"column:tenant_id;size:32;index" json:"tenantId"`
	TenantName string     `gorm:"column:tenant_name;size:64" json:"tenantName"`
	UsedAt     *time.Time `gorm:"column:used_at" json:"usedAt"`
	ExpireAt   *time.Time `gorm:"column:expire_at" json:"expireAt"`
	Remark     string     `gorm:"column:remark;size:255" json:"remark"`
	CreatedAt  time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt  time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (RedeemCode) TableName() string { return "billing_redeem_code" }

// ClientPlan 租户自建的 C 端会员套餐。
type ClientPlan struct {
	database.TenantBase
	ID           string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	Code         string    `gorm:"column:code;size:32;not null;index" json:"code"`
	Name         string    `gorm:"column:name;size:64;not null" json:"name"`
	Description  string    `gorm:"column:description;size:255" json:"description"`
	Price        float64   `gorm:"column:price;not null;default:0" json:"price"`
	PeriodDays   int       `gorm:"column:period_days;not null;default:30" json:"periodDays"`
	QuotaJSON    string    `gorm:"column:quota_json;type:text;not null;default:'{}'" json:"-"`
	FeaturesJSON string    `gorm:"column:features_json;type:text;not null;default:'[]'" json:"-"`
	Status       string    `gorm:"column:status;size:16;not null;default:active" json:"status"`
	Sort         int       `gorm:"column:sort;not null;default:0" json:"sort"`
	CreatedAt    time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt    time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (ClientPlan) TableName() string { return "billing_client_plan" }

// ClientSubscription C 端用户会员订阅。
type ClientSubscription struct {
	database.TenantBase
	ID        string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	UserType  string     `gorm:"column:user_type;size:16;not null;index" json:"userType"`
	UserID    string     `gorm:"column:user_id;size:26;not null;index" json:"userId"`
	PlanCode  string     `gorm:"column:plan_code;size:32;not null" json:"planCode"`
	PlanName  string     `gorm:"column:plan_name;size:64" json:"planName"`
	Status    string     `gorm:"column:status;size:16;not null;default:active" json:"status"`
	StartedAt time.Time  `gorm:"column:started_at;not null" json:"startedAt"`
	ExpireAt  *time.Time `gorm:"column:expire_at" json:"expireAt"`
	QuotaJSON string     `gorm:"column:quota_json;type:text;not null;default:'{}'" json:"-"`
	CreatedAt time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (ClientSubscription) TableName() string { return "billing_client_subscription" }

// ClientWallet C 端用户钱包。
type ClientWallet struct {
	database.TenantBase
	ID            string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	UserType      string    `gorm:"column:user_type;size:16;not null;index" json:"userType"`
	UserID        string    `gorm:"column:user_id;size:26;not null;index" json:"userId"`
	Balance       float64   `gorm:"column:balance;not null;default:0" json:"balance"`
	TotalRecharge float64   `gorm:"column:total_recharge;not null;default:0" json:"totalRecharge"`
	TotalSpend    float64   `gorm:"column:total_spend;not null;default:0" json:"totalSpend"`
	Currency      string    `gorm:"column:currency;size:8;not null;default:CNY" json:"currency"`
	CreatedAt     time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt     time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (ClientWallet) TableName() string { return "billing_client_wallet" }

// ClientLedger C 端用户钱包流水。
type ClientLedger struct {
	database.TenantBase
	ID           string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	UserType     string    `gorm:"column:user_type;size:16;not null;index" json:"userType"`
	UserID       string    `gorm:"column:user_id;size:26;not null;index" json:"userId"`
	Type         string    `gorm:"column:type;size:16;not null;index" json:"type"`
	Amount       float64   `gorm:"column:amount;not null;default:0" json:"amount"`
	BalanceAfter float64   `gorm:"column:balance_after;not null;default:0" json:"balanceAfter"`
	Capability   string    `gorm:"column:capability;size:16" json:"capability"`
	RefType      string    `gorm:"column:ref_type;size:16" json:"refType"`
	RefID        string    `gorm:"column:ref_id;size:64;index" json:"refId"`
	Remark       string    `gorm:"column:remark;size:255" json:"remark"`
	CreatedAt    time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	// 用户信息，列表查询时填充，不落库。
	Nickname string `gorm:"-" json:"nickname,omitempty"`
	Phone    string `gorm:"-" json:"phone,omitempty"`
	Email    string `gorm:"-" json:"email,omitempty"`
}

func (ClientLedger) TableName() string { return "billing_client_ledger" }

// ClientOrder C 端充值 / 会员订单，支付由租户后台确认。
type ClientOrder struct {
	database.TenantBase
	ID        string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	OrderNo   string     `gorm:"column:order_no;size:40;not null;index" json:"orderNo"`
	UserType  string     `gorm:"column:user_type;size:16;not null;index" json:"userType"`
	UserID    string     `gorm:"column:user_id;size:26;not null;index" json:"userId"`
	Kind      string     `gorm:"column:kind;size:16;not null;default:recharge" json:"kind"`
	PlanCode  string     `gorm:"column:plan_code;size:32" json:"planCode"`
	PlanName  string     `gorm:"-" json:"planName,omitempty"`
	Amount    float64    `gorm:"column:amount;not null;default:0" json:"amount"`
	Status    string     `gorm:"column:status;size:16;not null;default:pending;index" json:"status"`
	Channel   string     `gorm:"column:channel;size:16;not null;default:manual" json:"channel"`
	Remark    string     `gorm:"column:remark;size:255" json:"remark"`
	PaidAt    *time.Time `gorm:"column:paid_at" json:"paidAt"`
	CreatedAt time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
	// 下单用户信息，列表查询时填充，不落库。
	Nickname string `gorm:"-" json:"nickname,omitempty"`
	Phone    string `gorm:"-" json:"phone,omitempty"`
	Email    string `gorm:"-" json:"email,omitempty"`
}

func (ClientOrder) TableName() string { return "billing_client_order" }

// ClientRedeemCode 租户自行发行的 C 端充值卡密，平台不参与分成。
type ClientRedeemCode struct {
	database.TenantBase
	ID        string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	Code      string     `gorm:"column:code;size:32;not null;index" json:"code"`
	Kind      string     `gorm:"column:kind;size:16;not null;default:balance;index" json:"kind"`
	Amount    float64    `gorm:"column:amount;not null;default:0" json:"amount"`
	PlanCode  string     `gorm:"column:plan_code;size:64" json:"planCode"`
	PlanName  string     `gorm:"column:plan_name;size:64" json:"planName"`
	Status    string     `gorm:"column:status;size:16;not null;default:unused;index" json:"status"`
	BatchNo   string     `gorm:"column:batch_no;size:32;index" json:"batchNo"`
	UserType  string     `gorm:"column:user_type;size:16" json:"userType"`
	UserID    string     `gorm:"column:user_id;size:26" json:"userId"`
	UsedAt    *time.Time `gorm:"column:used_at" json:"usedAt"`
	ExpireAt  *time.Time `gorm:"column:expire_at" json:"expireAt"`
	Remark    string     `gorm:"column:remark;size:255" json:"remark"`
	CreatedAt time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
	// 兑换人信息，列表查询时填充，不落库。
	Nickname string `gorm:"-" json:"nickname,omitempty"`
	Phone    string `gorm:"-" json:"phone,omitempty"`
	Email    string `gorm:"-" json:"email,omitempty"`
}

func (ClientRedeemCode) TableName() string { return "billing_client_redeem_code" }

// 账单告警类型与状态。
const (
	AlertQuotaExceeded = "quota_exceeded"
	AlertDegraded      = "degraded"
	AlertThrottled     = "throttled"
	AlertReconcileDiff = "reconcile_diff"

	AlertOpen   = "open"
	AlertClosed = "closed"
)

// Alert 计费告警：超额放行、限流、对账差异等运营信号。
type Alert struct {
	database.TenantBase
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	Kind      string    `gorm:"column:kind;size:32;not null;index" json:"kind"`
	Level     string    `gorm:"column:level;size:16;not null;default:warning" json:"level"`
	Message   string    `gorm:"column:message;size:255" json:"message"`
	RefID     string    `gorm:"column:ref_id;size:64;index" json:"refId"`
	Status    string    `gorm:"column:status;size:16;not null;default:open;index" json:"status"`
	CreatedAt time.Time `gorm:"column:created_at;not null;index" json:"createdAt"`
}

func (Alert) TableName() string { return "billing_alert" }
