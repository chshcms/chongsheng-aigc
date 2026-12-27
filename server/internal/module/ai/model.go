package ai

import (
	"time"

	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// 能力枚举，见 docs/02-backend.md 5.1。
const (
	CapChat         = "chat"
	CapImage        = "image"
	CapVideo        = "video"
	CapTTS          = "tts"
	CapASR          = "asr"
	CapMusic        = "music"
	CapDigitalHuman = "digital_human"
	// CapRealtimeDigitalHuman 实时数字人：与普通数字人独立的能力、模型目录与价目，按分段口播按秒计费。
	CapRealtimeDigitalHuman = "realtime_digital_human"
	CapVoiceClone           = "voice_clone"
	CapAudio                = "audio"
	CapEmbedding            = "embedding"
	CapRerank               = "rerank"
	CapModerate             = "moderation"
)

// 任务状态。
const (
	TaskQueued     = "queued"
	TaskRunning    = "running"
	TaskProcessing = "processing"
	TaskSucceeded  = "succeeded"
	TaskFailed     = "failed"
	TaskCanceled   = "canceled"
	TaskBlocked    = "blocked"
	TaskCanceling  = "canceling"
)

// 任务计费状态：生成结果与计费结果分开记录，结算失败交由巡检重试或释放预扣。
const (
	BillingPending = "pending"
	BillingSettled = "settled"
	BillingFailed  = "failed"
)

// PlatformTenantID 平台级厂商实例的 tenant_id 占位。
const PlatformTenantID = "0"

// ProviderCatalog 内置厂商目录（只读，随版本发布）。
type ProviderCatalog struct {
	ID               string `gorm:"column:id;size:26;primaryKey" json:"id"`
	ProviderKey      string `gorm:"column:provider_key;size:32;not null;uniqueIndex:uk_catalog_provider" json:"providerKey"`
	Name             string `gorm:"column:name;size:64;not null" json:"name"`
	Adapter          string `gorm:"column:adapter;size:32;not null" json:"adapter"`
	DefaultBaseURL   string `gorm:"column:default_base_url;size:255" json:"defaultBaseUrl"`
	Logo             string `gorm:"column:logo;type:text" json:"logo"`
	CapabilitiesJSON string `gorm:"column:capabilities_json;type:text;not null" json:"-"`
	SpecsJSON        string `gorm:"column:specs_json;type:text;not null;default:'{}'" json:"-"`
	BYOKSupported    bool   `gorm:"column:byok_supported;not null;default:true" json:"byokSupported"`
	CatalogVersion   string `gorm:"column:catalog_version;size:32;not null" json:"catalogVersion"`
	// Overridden 内置目录被平台修改后置为 true，版本更新时不再覆盖。
	Overridden bool      `gorm:"column:overridden;not null;default:false" json:"overridden"`
	Enabled    bool      `gorm:"column:enabled;not null;default:true" json:"enabled"`
	CreatedAt  time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt  time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (ProviderCatalog) TableName() string { return "ai_provider_catalog" }

// ProviderInstance 厂商密钥实例：平台级 tenant_id=0，租户级为租户 ID（BYOK）。
type ProviderInstance struct {
	database.TenantBase
	ID               string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	ProviderKey      string    `gorm:"column:provider_key;size:32;not null;index" json:"providerKey"`
	Adapter          string    `gorm:"column:adapter;size:32;not null" json:"adapter"`
	BaseURL          string    `gorm:"column:base_url;size:255" json:"baseUrl"`
	APIKeyEnc        string    `gorm:"column:api_key_enc;type:text" json:"-"`
	APIKeysJSON      string    `gorm:"column:api_keys_json;type:text;not null;default:'[]'" json:"-"`
	CapabilitiesJSON string    `gorm:"column:capabilities_json;type:text;not null;default:'[]'" json:"-"`
	ModelsJSON       string    `gorm:"column:models_json;type:text;not null;default:'[]'" json:"-"`
	Enabled          bool      `gorm:"column:enabled;not null;default:true" json:"enabled"`
	CreatedAt        time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt        time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (ProviderInstance) TableName() string { return "ai_provider" }

// Conversation AI 会话。
type Conversation struct {
	database.TenantBase
	ID           string         `gorm:"column:id;size:26;primaryKey" json:"id"`
	UserType     string         `gorm:"column:user_type;size:16;not null;default:member" json:"userType"`
	UserID       string         `gorm:"column:user_id;size:26;not null;index" json:"userId"`
	AgentID      string         `gorm:"column:agent_id;size:26" json:"agentId"`
	AppID        string         `gorm:"column:app_id;size:64" json:"appId"`
	Title        string         `gorm:"column:title;size:128" json:"title"`
	Model        string         `gorm:"column:model;size:64" json:"model"`
	SettingsJSON string         `gorm:"column:settings_json;type:text;not null;default:'{}'" json:"-"`
	MessageCount int            `gorm:"column:message_count;not null;default:0" json:"messageCount"`
	Pinned       bool           `gorm:"column:pinned;not null;default:false" json:"pinned"`
	CreatedAt    time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt    time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt    gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (Conversation) TableName() string { return "ai_conversation" }

// Message AI 消息。
type Message struct {
	database.TenantBase
	ID             string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	ConversationID string     `gorm:"column:conversation_id;size:26;not null;index" json:"conversationId"`
	Role           string     `gorm:"column:role;size:16;not null" json:"role"`
	Content        string     `gorm:"column:content;type:text" json:"content"`
	Reasoning      string     `gorm:"column:reasoning;type:text" json:"reasoning"`
	ToolCallsJSON  string     `gorm:"column:tool_calls_json;type:text" json:"-"`
	CitationsJSON  string     `gorm:"column:citations_json;type:text" json:"-"`
	Citations      []Citation `gorm:"-" json:"citations,omitempty"`
	TokensIn       int        `gorm:"column:tokens_in;not null;default:0" json:"tokensIn"`
	TokensOut      int        `gorm:"column:tokens_out;not null;default:0" json:"tokensOut"`
	Cost           float64    `gorm:"column:cost;not null;default:0" json:"cost"`
	LatencyMs      int        `gorm:"column:latency_ms" json:"latencyMs"`
	Status         string     `gorm:"column:status;size:16;not null;default:success" json:"status"`
	CreatedAt      time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
}

func (Message) TableName() string { return "ai_message" }

// UsageLog 用量明细，价格快照为计费阶段预留。
type UsageLog struct {
	database.TenantBase
	ID              string  `gorm:"column:id;size:26;primaryKey" json:"id"`
	Capability      string  `gorm:"column:capability;size:16;not null;index" json:"capability"`
	Scene           string  `gorm:"column:scene;size:64;not null" json:"scene"`
	Provider        string  `gorm:"column:provider;size:32;not null" json:"provider"`
	Model           string  `gorm:"column:model;size:64;not null" json:"model"`
	UserType        string  `gorm:"column:user_type;size:16" json:"userType"`
	UserID          string  `gorm:"column:user_id;size:26" json:"userId"`
	Nickname        string  `gorm:"-" json:"nickname,omitempty"`
	Phone           string  `gorm:"-" json:"phone,omitempty"`
	Email           string  `gorm:"-" json:"email,omitempty"`
	AppID           string  `gorm:"column:app_id;size:64" json:"appId"`
	Quantity        float64 `gorm:"column:quantity;not null;default:0" json:"quantity"`
	Unit            string  `gorm:"column:unit;size:16;not null" json:"unit"`
	TokensIn        int     `gorm:"column:tokens_in;not null;default:0" json:"tokensIn"`
	TokensOut       int     `gorm:"column:tokens_out;not null;default:0" json:"tokensOut"`
	PriceBookVer    string  `gorm:"column:price_book_version;size:64" json:"priceBookVersion"`
	PriceItemID     string  `gorm:"column:price_item_id;size:26" json:"priceItemId"`
	UnitPriceCost   float64 `gorm:"column:unit_price_cost;not null;default:0" json:"unitPriceCost"`
	UnitPriceIn     float64 `gorm:"column:unit_price_inbound;not null;default:0" json:"unitPriceInbound"`
	UnitPriceRetail float64 `gorm:"column:unit_price_retail;not null;default:0" json:"unitPriceRetail"`
	CostAmount      float64 `gorm:"column:cost_amount;not null;default:0" json:"costAmount"`
	InboundAmount   float64 `gorm:"column:inbound_amount;not null;default:0" json:"inboundAmount"`
	RetailAmount    float64 `gorm:"column:retail_amount;not null;default:0" json:"retailAmount"`
	Currency        string  `gorm:"column:currency;size:8;not null;default:CNY" json:"currency"`
	LatencyMs       int     `gorm:"column:latency_ms" json:"latencyMs"`
	RequestID       string  `gorm:"column:request_id;size:64;not null;index" json:"requestId"`
	TraceID         string  `gorm:"column:trace_id;size:64" json:"traceId"`
	// UpstreamJobID 上游异步任务 ID，便于追溯厂商侧任务。
	UpstreamJobID string `gorm:"column:upstream_job_id;size:128" json:"upstreamJobId"`
	// RequestJSON / ResponseJSON 记录本次调用的请求参数与返回结果，超长会截断。
	RequestJSON  string `gorm:"column:request_json;type:text" json:"requestJson"`
	ResponseJSON string `gorm:"column:response_json;type:text" json:"responseJson"`
	// Status 调用结果：success / failed；失败的调用同样记录请求参数与错误信息。
	Status    string    `gorm:"column:status;size:16;not null;default:success;index" json:"status"`
	ErrorMsg  string    `gorm:"column:error_msg;type:text" json:"errorMsg"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (UsageLog) TableName() string { return "ai_usage_log" }

// PlatformAILog 平台统一 AI 调用日志：各站点调用都会镜像一份到平台库，供总后台跨站点查询。
// 不嵌入 TenantBase，避免被多租户回调自动过滤。
type PlatformAILog struct {
	ID           string  `gorm:"column:id;size:26;primaryKey" json:"id"`
	TenantID     string  `gorm:"column:tenant_id;size:32;not null;default:'';index" json:"tenantId"`
	TenantCode   string  `gorm:"column:tenant_code;size:64;not null;default:''" json:"tenantCode"`
	TenantName   string  `gorm:"column:tenant_name;size:128;not null;default:''" json:"tenantName"`
	Capability   string  `gorm:"column:capability;size:16;not null;index" json:"capability"`
	Scene        string  `gorm:"column:scene;size:64;not null" json:"scene"`
	Provider     string  `gorm:"column:provider;size:32;not null" json:"provider"`
	Model        string  `gorm:"column:model;size:64;not null" json:"model"`
	UserType     string  `gorm:"column:user_type;size:16" json:"userType"`
	UserID       string  `gorm:"column:user_id;size:26;index" json:"userId"`
	Nickname     string  `gorm:"column:nickname;size:64" json:"nickname"`
	Quantity     float64 `gorm:"column:quantity;not null;default:0" json:"quantity"`
	Unit         string  `gorm:"column:unit;size:16;not null" json:"unit"`
	TokensIn     int     `gorm:"column:tokens_in;not null;default:0" json:"tokensIn"`
	TokensOut    int     `gorm:"column:tokens_out;not null;default:0" json:"tokensOut"`
	CostAmount   float64 `gorm:"column:cost_amount;not null;default:0" json:"costAmount"`
	RetailAmount float64 `gorm:"column:retail_amount;not null;default:0" json:"retailAmount"`
	Currency     string  `gorm:"column:currency;size:8;not null;default:CNY" json:"currency"`
	LatencyMs    int     `gorm:"column:latency_ms" json:"latencyMs"`
	RequestID    string  `gorm:"column:request_id;size:64;not null;index" json:"requestId"`
	TraceID      string  `gorm:"column:trace_id;size:64" json:"traceId"`
	// UpstreamJobID 上游异步任务 ID，便于跨站点追溯厂商侧任务。
	UpstreamJobID string    `gorm:"column:upstream_job_id;size:128" json:"upstreamJobId"`
	RequestJSON   string    `gorm:"column:request_json;type:text" json:"requestJson"`
	ResponseJSON  string    `gorm:"column:response_json;type:text" json:"responseJson"`
	Status        string    `gorm:"column:status;size:16;not null;default:success;index" json:"status"`
	ErrorMsg      string    `gorm:"column:error_msg;type:text" json:"errorMsg"`
	CreatedAt     time.Time `gorm:"column:created_at;not null;index" json:"createdAt"`
}

func (PlatformAILog) TableName() string { return "platform_ai_log" }

// GenerationTask 生成任务（图像/视频/音频）。
type GenerationTask struct {
	database.TenantBase
	ID                string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	Capability        string     `gorm:"column:capability;size:16;not null;index" json:"capability"`
	Scene             string     `gorm:"column:scene;size:64;not null" json:"scene"`
	Provider          string     `gorm:"column:provider;size:32;not null" json:"provider"`
	Model             string     `gorm:"column:model;size:64;not null" json:"model"`
	UserType          string     `gorm:"column:user_type;size:16;not null;default:member" json:"userType"`
	UserID            string     `gorm:"column:user_id;size:26;not null;default:'';index" json:"userId"`
	ParamsJSON        string     `gorm:"column:params_json;type:text;not null;default:'{}'" json:"-"`
	Status            string     `gorm:"column:status;size:16;not null;default:queued;index" json:"status"`
	Progress          int        `gorm:"column:progress;not null;default:0" json:"progress"`
	Attempts          int        `gorm:"column:attempts;not null;default:0" json:"attempts"`
	MaxAttempts       int        `gorm:"column:max_attempts;not null;default:3" json:"maxAttempts"`
	WebhookURL        string     `gorm:"column:webhook_url;size:512" json:"-"`
	UpstreamJobID     string     `gorm:"column:upstream_job_id;size:128" json:"upstreamJobId"`
	ResultJSON        string     `gorm:"column:result_json;type:text" json:"-"`
	ErrorCode         string     `gorm:"column:error_code;size:32" json:"errorCode"`
	ErrorMsg          string     `gorm:"column:error_msg;type:text" json:"errorMsg"`
	Cost              float64    `gorm:"column:cost;not null;default:0" json:"cost"`
	PriceSnapshotJSON string     `gorm:"column:price_snapshot_json;type:text" json:"-"`
	// BillingStatus 待结算流程状态：pending 待结算 / settled 已结算 / failed 重试耗尽待对账。
	BillingStatus   string `gorm:"column:billing_status;size:16;not null;default:''" json:"billingStatus,omitempty"`
	BillingAttempts int    `gorm:"column:billing_attempts;not null;default:0" json:"-"`
	BillingError    string `gorm:"column:billing_error;type:text" json:"-"`
	BillingJSON     string `gorm:"column:billing_json;type:text" json:"-"`
	RequestID       string `gorm:"column:request_id;size:64;not null;index" json:"requestId"`
	ExpiresAt         *time.Time `gorm:"column:expires_at" json:"expiresAt"`
	CreatedAt         time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt         time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (GenerationTask) TableName() string { return "ai_generation_task" }

// Asset 媒体资产。
type Asset struct {
	database.TenantBase
	ID               string `gorm:"column:id;size:26;primaryKey" json:"id"`
	Kind             string `gorm:"column:kind;size:16;not null;index" json:"kind"`
	UserType         string `gorm:"column:user_type;size:16;not null;default:member" json:"userType"`
	UserID           string `gorm:"column:user_id;size:26;not null;default:'';index" json:"userId"`
	FileID           string `gorm:"column:file_id;size:26;not null" json:"fileId"`
	URL              string `gorm:"column:url;size:512;not null" json:"url"`
	ThumbURL         string `gorm:"column:thumb_url;size:512" json:"thumbUrl"`
	Width            int    `gorm:"column:width" json:"width"`
	Height           int    `gorm:"column:height" json:"height"`
	DurationMs       int    `gorm:"column:duration_ms" json:"durationMs"`
	SizeBytes        int64  `gorm:"column:size_bytes;not null;default:0" json:"sizeBytes"`
	Mime             string `gorm:"column:mime;size:64;not null" json:"mime"`
	Source           string `gorm:"column:source;size:16;not null;default:generated" json:"source"`
	TaskID           string `gorm:"column:task_id;size:26;index" json:"taskId"`
	ModerationStatus string `gorm:"column:moderation_status;size:16;not null;default:pending" json:"moderationStatus"`
	// Public 是否在站点作品列表公开：新资产默认隐藏，需在后台资产列表手动公开。
	Public    bool       `gorm:"column:is_public;not null;index" json:"public"`
	MetaJSON  string     `gorm:"column:meta_json;type:text;not null;default:'{}'" json:"-"`
	ExpiresAt *time.Time `gorm:"column:expires_at" json:"expiresAt"`
	CreatedAt time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	// DeletedAt 软删除时间，删除后不再出现在列表，文件与记录保留。
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (Asset) TableName() string { return "ai_asset" }

// PromptTemplate 提示词模板，支持平台默认 + 租户覆盖两层。
type PromptTemplate struct {
	database.TenantBase
	ID            string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	Key           string    `gorm:"column:prompt_key;size:64;not null;index" json:"key"`
	Name          string    `gorm:"column:name;size:120;not null" json:"name"`
	Content       string    `gorm:"column:content;type:text;not null" json:"content"`
	VariablesJSON string    `gorm:"column:variables_json;type:text" json:"-"`
	Enabled       bool      `gorm:"column:enabled;not null;default:true" json:"enabled"`
	CreatedAt     time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt     time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (PromptTemplate) TableName() string { return "ai_prompt_template" }

// ModerationRule 内容审核关键词规则，命中后拒绝生成。
type ModerationRule struct {
	database.TenantBase
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	Keyword   string    `gorm:"column:keyword;size:120;not null" json:"keyword"`
	Level     string    `gorm:"column:level;size:16;not null;default:block" json:"level"`
	Scene     string    `gorm:"column:scene;size:32" json:"scene"`
	Enabled   bool      `gorm:"column:enabled;not null;default:true" json:"enabled"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (ModerationRule) TableName() string { return "ai_moderation_rule" }

// SiteTranslation 站点装修文案翻译缓存。
// 同一租户、同一语言下相同原文只翻译一次，译文服务端共享给所有访客。
type SiteTranslation struct {
	TenantID   string    `gorm:"column:tenant_id;size:32;not null;uniqueIndex:uk_site_translation" json:"tenantId"`
	ID         string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	Locale     string    `gorm:"column:locale;size:16;not null;uniqueIndex:uk_site_translation" json:"locale"`
	SourceHash string    `gorm:"column:source_hash;size:64;not null;uniqueIndex:uk_site_translation" json:"sourceHash"`
	Source     string    `gorm:"column:source;type:text;not null" json:"source"`
	Target     string    `gorm:"column:target;type:text;not null" json:"target"`
	CreatedAt  time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt  time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (SiteTranslation) TableName() string { return "ai_site_translation" }

// TenantField 实现 database.TenantScoped，缓存按站点隔离。
func (SiteTranslation) TenantField() string { return "tenant_id" }
