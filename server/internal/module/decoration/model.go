package decoration

import (
	"time"

	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// 页面状态。
const (
	StatusDraft     = "draft"
	StatusPublished = "published"
)

// Page 站点页面：草稿与已发布内容分离。
type Page struct {
	database.TenantBase
	ID             string         `gorm:"column:id;size:26;primaryKey" json:"id"`
	Key            string         `gorm:"column:page_key;size:64;not null;index" json:"key"`
	Terminal       string         `gorm:"column:terminal;size:16;not null;default:wap;index" json:"terminal"`
	IsHome         bool           `gorm:"column:is_home;not null;default:false" json:"isHome"`
	Title          string         `gorm:"column:title;size:128;not null" json:"title"`
	Status         string         `gorm:"column:status;size:16;not null;default:draft" json:"status"`
	CurrentVersion int            `gorm:"column:current_version;not null;default:0" json:"currentVersion"`
	DraftJSON      string         `gorm:"column:draft_json;type:text;not null;default:'[]'" json:"-"`
	PublishedJSON  string         `gorm:"column:published_json;type:text;not null;default:'[]'" json:"-"`
	StyleJSON      string         `gorm:"column:style_json;type:text;not null;default:'{}'" json:"-"`
	GrayPercent    int            `gorm:"column:gray_percent;not null;default:100" json:"grayPercent"`
	CreatedAt      time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt      time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	PublishedAt    *time.Time     `gorm:"column:published_at" json:"publishedAt"`
	DeletedAt      gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (Page) TableName() string { return "deco_page" }

// Version 页面发布版本快照。
type Version struct {
	database.TenantBase
	ID         string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	PageID     string    `gorm:"column:page_id;size:26;not null;index" json:"pageId"`
	Version    int       `gorm:"column:version;not null" json:"version"`
	Title      string    `gorm:"column:title;size:128" json:"title"`
	BlocksJSON string    `gorm:"column:blocks_json;type:text;not null;default:'[]'" json:"-"`
	CreatedAt  time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (Version) TableName() string { return "deco_page_version" }

// Block 装修物料块。
type Block struct {
	ID    string         `json:"id"`
	Type  string         `json:"type"`
	Props map[string]any `json:"props"`
}

// TenantDefaultTemplate 租户按端选择的默认模板，每个端仅保留一条。
type TenantDefaultTemplate struct {
	TenantID   string    `gorm:"column:tenant_id;size:26;primaryKey"`
	Terminal   string    `gorm:"column:terminal;size:16;primaryKey"`
	TemplateID string    `gorm:"column:template_id;size:26;not null"`
	UpdatedAt  time.Time `gorm:"column:updated_at;not null"`
}

func (TenantDefaultTemplate) TableName() string { return "deco_tenant_default_template" }

// GlobalComponent 站点级全局组件配置（当前用于 WAP 底部标签栏），每端一条。
// 默认不启用，页面通过 style.showTabbar 决定是否展示。
type GlobalComponent struct {
	TenantID   string    `gorm:"column:tenant_id;size:32;primaryKey"`
	Terminal   string    `gorm:"column:terminal;size:16;primaryKey"`
	Enabled    bool      `gorm:"column:enabled;not null;default:false" json:"enabled"`
	BlocksJSON string    `gorm:"column:blocks_json;type:text;not null;default:'[]'" json:"-"`
	UpdatedAt  time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (GlobalComponent) TableName() string { return "deco_global_component" }

func (GlobalComponent) TenantField() string { return "tenant_id" }

