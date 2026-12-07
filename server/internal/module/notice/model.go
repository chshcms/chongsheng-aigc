package notice

import (
	"time"

	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// 通知类型、级别与状态。
const (
	KindNotice   = "notice"
	KindActivity = "activity"
	KindSystem   = "system"

	LevelInfo    = "info"
	LevelWarning = "warning"

	StatusDraft     = "draft"
	StatusPublished = "published"
)

// Notice 站点公告（租户级）。
type Notice struct {
	database.TenantBase
	ID      string `gorm:"column:id;size:26;primaryKey" json:"id"`
	Title   string `gorm:"column:title;size:128;not null" json:"title"`
	Content string `gorm:"column:content;type:text" json:"content"`
	Kind    string `gorm:"column:kind;size:16;not null;default:notice" json:"kind"`
	Level   string `gorm:"column:level;size:16;not null;default:info" json:"level"`
	Status  string `gorm:"column:status;size:16;not null;default:draft" json:"status"`
	Pinned  bool   `gorm:"column:pinned;not null;default:false" json:"pinned"`
	// Popup 是否在站点首页以弹窗形式展示，用户关闭后视为已读。
	Popup       bool           `gorm:"column:popup;not null;default:false" json:"popup"`
	PublishedAt *time.Time     `gorm:"column:published_at" json:"publishedAt"`
	Sort        int            `gorm:"column:sort;not null;default:0" json:"sort"`
	CreatedAt   time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt   time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt   gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (Notice) TableName() string { return "notice" }

// NoticeRead C 端用户阅读记录。
type NoticeRead struct {
	database.TenantBase
	ID       string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	NoticeID string    `gorm:"column:notice_id;size:26;not null;index:idx_notice_read_notice" json:"noticeId"`
	UserType string    `gorm:"column:user_type;size:16;not null;index:idx_notice_read_user" json:"userType"`
	UserID   string    `gorm:"column:user_id;size:32;not null;index:idx_notice_read_user" json:"userId"`
	ReadAt   time.Time `gorm:"column:read_at;not null" json:"readAt"`
}

func (NoticeRead) TableName() string { return "notice_read" }
