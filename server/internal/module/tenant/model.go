package tenant

import (
	"time"

	"gorm.io/gorm"
)

// Tenant 租户，即一个独立站点（Site）。ai_mode 创建后不可修改。
type Tenant struct {
	ID            string `gorm:"column:id;size:26;primaryKey" json:"id"`
	Code          string `gorm:"column:code;size:32;not null;uniqueIndex:uk_tenant_code" json:"code"`
	Name          string `gorm:"column:name;size:64;not null" json:"name"`
	Logo          string `gorm:"column:logo;size:255" json:"logo"`
	SiteTitle     string `gorm:"column:site_title;size:128" json:"siteTitle"`
	SiteDesc      string `gorm:"column:site_desc;size:255" json:"siteDesc"`
	SiteLogo      string `gorm:"column:site_logo;size:255" json:"siteLogo"`
	ThemeColor    string `gorm:"column:theme_color;size:32" json:"themeColor"`
	ICPFiling     string `gorm:"column:icp_filing;size:64" json:"icpFiling"`
	PoliceFiling  string `gorm:"column:police_filing;size:64" json:"policeFiling"`
	Announcement  string `gorm:"column:announcement;size:255" json:"announcement"`
	SiteConfigRaw string `gorm:"column:site_config_json;type:text;not null;default:'{}'" json:"-"`
	IsolationMode string `gorm:"column:isolation_mode;size:16;not null;default:shared" json:"isolationMode"`
	AIMode        string `gorm:"column:ai_mode;size:16;not null;default:platform" json:"aiMode"`
	// C 端计费：shared 沿用租户套餐钱包，independent 租户自建会员钱包，free 仅记用量。
	ClientBillingMode    string `gorm:"column:client_billing_mode;size:16;not null;default:shared" json:"clientBillingMode"`
	ClientAllowRecharge  bool   `gorm:"column:client_allow_recharge;not null;default:true" json:"clientAllowRecharge"`
	ClientFallbackShared bool   `gorm:"column:client_fallback_shared;not null;default:false" json:"clientFallbackShared"`
	// 额度用完后的处理策略：block 拒绝 / notify 放行并告警 / degrade 放行并提示降级 / throttle 限流放行。
	OverLimitPolicy string         `gorm:"column:over_limit_policy;size:16;not null;default:block" json:"overLimitPolicy"`
	SchemaName      string         `gorm:"column:schema_name;size:64" json:"schemaName"`
	DBDSNEnc        string         `gorm:"column:db_dsn_enc;type:text" json:"-"`
	ContactName     string         `gorm:"column:contact_name;size:64" json:"contactName"`
	ContactPhone    string         `gorm:"column:contact_phone;size:32" json:"contactPhone"`
	Status          string         `gorm:"column:status;size:16;not null;default:provisioning;index" json:"status"`
	PlanCode        string         `gorm:"column:plan_code;size:32" json:"planCode"`
	ExpireAt        *time.Time     `gorm:"column:expire_at" json:"expireAt"`
	QuotaJSON       string         `gorm:"column:quota_json;type:text;not null" json:"quota"`
	CreatedAt       time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt       time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt       gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`

	// 到期状态由服务层计算，不落库：normal 正常 / expiring 即将到期 / grace 宽限期 / expired 已过期。
	ExpireState string     `gorm:"-" json:"expireState"`
	GraceUntil  *time.Time `gorm:"-" json:"graceUntil,omitempty"`
	// PrimaryDomain 主域名，由服务层在列表查询时补充，不落库。
	PrimaryDomain string `gorm:"-" json:"primaryDomain,omitempty"`
	// 当前套餐与钱包余额由服务层补充（仅平台托管站点），不落库。
	PlanName string   `gorm:"-" json:"planName,omitempty"`
	Balance  *float64 `gorm:"-" json:"balance,omitempty"`
}

func (Tenant) TableName() string { return "tenant" }

// Setting 平台级键值配置，供系统设置页读写。
type Setting struct {
	Key       string    `gorm:"column:key;size:64;primaryKey" json:"key"`
	Value     string    `gorm:"column:value;type:text;not null" json:"value"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (Setting) TableName() string { return "platform_setting" }

// Domain 站点域名。
type Domain struct {
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	TenantID  string    `gorm:"column:tenant_id;size:32;not null;index" json:"tenantId"`
	Domain    string    `gorm:"column:domain;size:255;not null;uniqueIndex:uk_tenant_domain" json:"domain"`
	Type      string    `gorm:"column:type;size:16;not null;default:sub" json:"type"`
	Primary   bool      `gorm:"column:is_primary;not null;default:false" json:"primary"`
	Verified  bool      `gorm:"column:verified;not null;default:false" json:"verified"`
	Remark    string    `gorm:"column:remark;size:128" json:"remark"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (Domain) TableName() string { return "tenant_domain" }

// SiteConfig 站点级开关与扩展配置。
type SiteConfig struct {
	AllowRegister bool `json:"allowRegister"`
	AllowGuest    bool `json:"allowGuest"`
	// RegisterType C 端注册方式：phone / email，默认 phone。
	RegisterType string `json:"registerType,omitempty"`
	// Agreements 站点自定义协议，C 端登录注册页统一展示并勾选同意。
	Agreements []Agreement `json:"agreements,omitempty"`
	// FAQs 站点常见问题，C 端常见问题页展示。
	FAQs []SiteFAQ `json:"faqs,omitempty"`
	// Support 客服信息，C 端「联系我们」与帮助中心展示。
	Support SiteSupport `json:"support,omitempty"`
	// ShowUnreadBadge 顶部导航消息是否展示未读数，nil 视为展示（兼容旧配置）。
	ShowUnreadBadge *bool `json:"showUnreadBadge,omitempty"`
	// TermsContent / PrivacyContent 早期单协议字段，读取时兼容合并进 Agreements。
	TermsContent   string `json:"termsContent,omitempty"`
	PrivacyContent string `json:"privacyContent,omitempty"`
	// SMS 短信发送配置，密钥字段加密存储。
	SMS SMSConfig `json:"sms"`
	// Mail 邮箱发送配置（SMTP），密码字段加密存储。
	Mail MailConfig `json:"mail"`
	// Storage 站点附件存储配置，密钥字段加密存储；为空时回退全局默认存储。
	Storage StorageConfig `json:"storage"`
	// Invite 邀请有礼配置。
	Invite InviteConfig `json:"invite"`
	// Watermark AI 生成内容合规水印配置。
	Watermark WatermarkConfig `json:"watermark"`
}

// WatermarkConfig AI 生成内容合规水印配置。
type WatermarkConfig struct {
	// ExplicitEnabled 显示水印（可见文字）总开关，nil 视为开启（默认合规要求）。
	ExplicitEnabled *bool `json:"explicitEnabled,omitempty"`
	// ExplicitText 水印文字，支持 {site} 站点名称与 {date} 日期占位符。
	ExplicitText string `json:"explicitText"`
	// ImplicitEnabled 隐式水印（写入文件元数据）开关，nil 视为开启。
	ImplicitEnabled *bool `json:"implicitEnabled,omitempty"`
	// MemberShow 会员是否默认显示水印，nil 视为显示（兼容旧配置）。
	MemberShow *bool `json:"memberShow,omitempty"`
	// CloseScope C 端可关闭显示水印的范围：all 所有用户，member 仅会员（默认）。
	CloseScope string `json:"closeScope,omitempty"`
	// MemberCanClose 旧版会员关闭开关，仅用于兼容历史配置。
	MemberCanClose *bool `json:"memberCanClose,omitempty"`
}

// InviteConfig 邀请有礼配置：好友通过专属邀请链接注册后，邀请人与被邀请人各得钱包余额奖励。
type InviteConfig struct {
	Enabled bool `json:"enabled"`
	// InviterReward 邀请人奖励金额（元）。
	InviterReward float64 `json:"inviterReward"`
	// InviteeReward 被邀请人奖励金额（元）。
	InviteeReward float64 `json:"inviteeReward"`
	// Rule 邀请规则说明，C 端邀请页展示。
	Rule string `json:"rule"`
}

// Agreement 站点协议配置项，C 端登录注册页逐个展示并可查看全文。
type Agreement struct {
	Key     string `json:"key"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

// SMSConfig 短信发送配置。
type SMSConfig struct {
	Enabled      bool   `json:"enabled"`
	Provider     string `json:"provider"`
	AccessKeyID  string `json:"accessKeyId"`
	Region       string `json:"region"`
	SignName     string `json:"signName"`
	TemplateCode string `json:"templateCode"`
	// 密钥明文不落库，仅保存加密值。
	AccessKeySecret string `json:"-"`
	SecretEnc       string `json:"secretEnc,omitempty"`
}

// MailConfig 邮箱发送配置（SMTP）。
type MailConfig struct {
	Enabled     bool   `json:"enabled"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Encryption  string `json:"encryption"`
	Username    string `json:"username"`
	FromName    string `json:"fromName"`
	FromAddress string `json:"fromAddress"`
	// 密码明文不落库，仅保存加密值。
	Password    string `json:"-"`
	PasswordEnc string `json:"passwordEnc,omitempty"`
}

// StorageConfig 站点附件存储配置。SecretKey / FTPPass 明文不落库，仅保存加密值。
type StorageConfig struct {
	Driver        string `json:"driver"`
	Endpoint      string `json:"endpoint,omitempty"`
	Region        string `json:"region,omitempty"`
	Bucket        string `json:"bucket,omitempty"`
	AccessKey     string `json:"accessKey,omitempty"`
	UseSSL        bool   `json:"useSSL,omitempty"`
	PublicBaseURL string `json:"publicBaseURL,omitempty"`
	// 云对象存储密钥：明文不落库，仅保存加密值。
	SecretKey string `json:"-"`
	SecretEnc string `json:"secretEnc,omitempty"`
	// FTP 专属字段。
	FTPHost    string `json:"ftpHost,omitempty"`
	FTPPort    int    `json:"ftpPort,omitempty"`
	FTPUser    string `json:"ftpUser,omitempty"`
	FTPPrefix  string `json:"ftpPrefix,omitempty"`
	FTPPass    string `json:"-"`
	FtpPassEnc string `json:"ftpPassEnc,omitempty"`
}

// 租户状态。
const (
	StatusProvisioning = "provisioning"
	StatusActive       = "active"
	StatusSuspended    = "suspended"
	StatusArchived     = "archived"
)

// 隔离模式。
const (
	ModeShared   = "shared"
	ModeSchema   = "schema"
	ModeDatabase = "database"
)

// 超额策略。
const (
	OverLimitBlock    = "block"
	OverLimitNotify   = "notify"
	OverLimitDegrade  = "degrade"
	OverLimitThrottle = "throttle"
)

// AI 接入模式。
const (
	AIModePlatform = "platform"
	AIModeBYOK     = "byok"
)
