package app

import (
	"time"

	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// 应用来源与状态。
const (
	SourceOfficial = "official"
	SourcePrivate  = "private"
	SourceBuiltin  = "builtin"
	SourceMarket   = "market"

	StatusPublished = "published"
	StatusOffline   = "offline"

	InstallEnabled  = "enabled"
	InstallDisabled = "disabled"
)

// 平台应用授权（框架平台向官方市场购买应用）状态与来源。
const (
	LicenseStatusActive  = "active"
	LicenseStatusRevoked = "revoked"

	LicenseSourceHub    = "hub"    // 从官方市场购买
	LicenseSourceLegacy = "legacy" // 升级前存量应用
	LicenseSourceLocal  = "local"  // 平台自建/导入应用
)

// 站点应用来源与订单状态。
const (
	EntitleSourceGrant    = "grant"    // 平台开通时赠送/授权
	EntitleSourcePurchase = "purchase" // 租户购买

	OrderStatusPending  = "pending"
	OrderStatusPaid     = "paid"
	OrderStatusCanceled = "canceled"

	PayChannelWallet = "wallet"
	PayChannelAlipay = "alipay"
	PayChannelWechat = "wechat"
	PayChannelFree   = "free"
	PayChannelManual = "manual"
)

// App 应用目录条目（平台级）。
type App struct {
	ID                 string         `gorm:"column:id;size:26;primaryKey" json:"id"`
	Code               string         `gorm:"column:code;size:64;uniqueIndex;not null" json:"code"`
	Name               string         `gorm:"column:name;size:64;not null" json:"name"`
	Icon               string         `gorm:"column:icon;size:64" json:"icon"`
	Cover              string         `gorm:"column:cover;size:512" json:"cover"`
	Category           string         `gorm:"column:category;size:32" json:"category"`
	Source             string         `gorm:"column:source;size:16;not null;default:official" json:"source"`
	Summary            string         `gorm:"column:summary;size:255" json:"summary"`
	Description        string         `gorm:"column:description;type:text" json:"description"`
	Author             string         `gorm:"column:author;size:64" json:"author"`
	Version            string         `gorm:"column:version;size:32;not null;default:1.0.0" json:"version"`
	Status             string         `gorm:"column:status;size:16;not null;default:published" json:"status"`
	WholesalePrice     float64        `gorm:"column:wholesale_price;not null;default:0" json:"wholesalePrice"`
	Price              float64        `gorm:"column:price;not null;default:0" json:"price"`
	EntryPath          string         `gorm:"column:entry_path;size:128" json:"entryPath"`
	ManifestJSON       string         `gorm:"column:manifest_json;type:text;not null;default:'{}'" json:"-"`
	Entitled           bool           `gorm:"column:entitled;not null;default:true" json:"entitled"`
	EntitleReason      string         `gorm:"column:entitle_reason;size:255" json:"entitleReason,omitempty"`
	SettingsSchemaJSON string         `gorm:"column:settings_schema;type:text;not null;default:'[]'" json:"-"`
	CreatedAt          time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt          time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt          gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (App) TableName() string { return "app" }

// AppVersion 应用版本快照：仅记录可回滚的展示与运行配置，不包含价格、状态、来源与授权等商业字段。
type AppVersion struct {
	ID                 string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	AppID              string    `gorm:"column:app_id;size:26;not null;index:idx_app_version_app_created,priority:1" json:"appId"`
	AppCode            string    `gorm:"column:app_code;size:64;not null" json:"appCode"`
	Version            string    `gorm:"column:version;size:32;not null" json:"version"`
	Name               string    `gorm:"column:name;size:64;not null" json:"name"`
	Icon               string    `gorm:"column:icon;size:64" json:"icon"`
	Cover              string    `gorm:"column:cover;size:512" json:"cover"`
	Category           string    `gorm:"column:category;size:32" json:"category"`
	Summary            string    `gorm:"column:summary;size:255" json:"summary"`
	Description        string    `gorm:"column:description;type:text" json:"description"`
	Author             string    `gorm:"column:author;size:64" json:"author"`
	EntryPath          string    `gorm:"column:entry_path;size:128" json:"entryPath"`
	ManifestJSON       string    `gorm:"column:manifest_json;type:text;not null;default:'{}'" json:"-"`
	SettingsSchemaJSON string    `gorm:"column:settings_schema;type:text;not null;default:'[]'" json:"-"`
	CreatedAt          time.Time `gorm:"column:created_at;not null;index:idx_app_version_app_created,priority:2" json:"createdAt"`
}

func (AppVersion) TableName() string { return "app_version" }

// PlatformLicense 平台应用授权：框架平台从官方市场购买应用后生成，一次性买断。
// 授权状态用于展示与插件授权数据；运行时的拦截由市场注入到插件内的授权守卫负责。
type PlatformLicense struct {
	ID      string `gorm:"column:id;size:26;primaryKey" json:"id"`
	AppID   string `gorm:"column:app_id;size:26;not null;uniqueIndex:uk_platform_app" json:"appId"`
	AppCode string `gorm:"column:app_code;size:64;not null" json:"appCode"`
	Status  string `gorm:"column:status;size:16;not null;default:active" json:"status"`
	Source  string `gorm:"column:source;size:16;not null;default:hub" json:"source"`
	// 市场签发的授权码与试用标记：本地据此判断授权是否有效、何时到期。
	LicenseKey string `gorm:"column:license_key;size:128" json:"licenseKey"`
	// MarketAppID 市场侧应用 ID（app_xxx）；本地应用 ID 由框架生成，验签时需用它匹配令牌。
	MarketAppID string     `gorm:"column:market_app_id;size:64" json:"-"`
	Trial       bool       `gorm:"column:trial;not null;default:false" json:"trial"`
	AcquiredAt  *time.Time `gorm:"column:acquired_at" json:"acquiredAt"`
	ExpireAt    *time.Time `gorm:"column:expire_at" json:"expireAt"`
	// 授权防护：市场签发的 Ed25519 令牌、最近一次联网校验时间、单调时间水位（防时间回拨）。
	ActivationToken string     `gorm:"column:activation_token;type:text" json:"-"`
	VerifiedAt      *time.Time `gorm:"column:verified_at" json:"-"`
	LastSeenAt      *time.Time `gorm:"column:last_seen_at" json:"-"`
	CreatedAt       time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt       time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (PlatformLicense) TableName() string { return "app_platform_license" }

// SettingField 应用配置项声明。
type SettingField struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Type        string `json:"type"`
	Placeholder string `json:"placeholder"`
	Required    bool   `json:"required"`
	Default     string `json:"default"`
}

// AppInstall 租户安装记录。
type AppInstall struct {
	database.TenantBase
	ID           string         `gorm:"column:id;size:26;primaryKey" json:"id"`
	AppID        string         `gorm:"column:app_id;size:26;not null;index:idx_app_install_app" json:"appId"`
	AppCode      string         `gorm:"column:app_code;size:64;not null" json:"appCode"`
	Version      string         `gorm:"column:version;size:32" json:"version"`
	Status       string         `gorm:"column:status;size:16;not null;default:enabled" json:"status"`
	SettingsJSON string         `gorm:"column:settings_json;type:text;not null;default:'{}'" json:"-"`
	// Cover 租户自定义的应用封面（站点应用列表展示），为空时回退平台目录封面。
	Cover       string         `gorm:"column:cover;size:512" json:"cover"`
	InstalledAt time.Time      `gorm:"column:installed_at;not null" json:"installedAt"`
	UpdatedAt    time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt    gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (AppInstall) TableName() string { return "app_install" }

// AppTenantScope 站点应用范围标记：存在该行表示站点已按平台选择显式开通应用。
// 用于兼容升级前的存量站点（无该行时沿用全局授权，见 Service.tenantScopedApps）。
type AppTenantScope struct {
	TenantID  string    `gorm:"column:tenant_id;size:32;primaryKey" json:"tenantId"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (AppTenantScope) TableName() string { return "app_tenant_scope" }

// AppEntitlement 站点应用授权：平台开通时授予或租户购买后生成，一次性买断永久有效。
type AppEntitlement struct {
	database.TenantBase
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	AppID     string    `gorm:"column:app_id;size:26;not null;index" json:"appId"`
	AppCode   string    `gorm:"column:app_code;size:64;not null" json:"appCode"`
	Source    string    `gorm:"column:source;size:16;not null;default:grant" json:"source"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (AppEntitlement) TableName() string { return "app_entitlement" }

// AppOrder 站点应用购买订单。
type AppOrder struct {
	database.TenantBase
	ID        string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	OrderNo   string     `gorm:"column:order_no;size:40;not null;uniqueIndex:uk_app_order_no" json:"orderNo"`
	AppID     string     `gorm:"column:app_id;size:26;not null;index" json:"appId"`
	AppCode   string     `gorm:"column:app_code;size:64;not null" json:"appCode"`
	AppName   string     `gorm:"column:app_name;size:64" json:"appName"`
	Amount    float64    `gorm:"column:amount;not null;default:0" json:"amount"`
	Channel   string     `gorm:"column:channel;size:16;not null;default:manual" json:"channel"`
	Status    string     `gorm:"column:status;size:16;not null;default:pending;index" json:"status"`
	Remark    string     `gorm:"column:remark;size:255" json:"remark"`
	PaidAt    *time.Time `gorm:"column:paid_at" json:"paidAt"`
	CreatedAt time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (AppOrder) TableName() string { return "app_order" }
