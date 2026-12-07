package user

import (
	"time"

	"github.com/chongsheng-aigc/server/internal/infra/database"
)

// Favorite 用户收藏：可收藏作品、应用、页面等任意目标。
type Favorite struct {
	database.TenantBase
	ID         string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	OwnerID    string    `gorm:"column:owner_id;size:26;not null;index" json:"ownerId"`
	TargetType string    `gorm:"column:target_type;size:32;not null" json:"targetType"`
	TargetID   string    `gorm:"column:target_id;size:64;not null" json:"targetId"`
	Title      string    `gorm:"column:title;size:128" json:"title"`
	MetaJSON   string    `gorm:"column:meta_json;type:text;not null;default:'{}'" json:"-"`
	CreatedAt  time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (Favorite) TableName() string { return "user_favorite" }

// Feedback 用户反馈。
type Feedback struct {
	database.TenantBase
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	OwnerID   string    `gorm:"column:owner_id;size:26;not null;index" json:"ownerId"`
	Content   string    `gorm:"column:content;type:text;not null" json:"content"`
	Contact   string    `gorm:"column:contact;size:128" json:"contact"`
	Page      string    `gorm:"column:page;size:128" json:"page"`
	Status    string    `gorm:"column:status;size:16;not null;default:pending" json:"status"`
	Reply     string    `gorm:"column:reply;type:text" json:"reply"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (Feedback) TableName() string { return "user_feedback" }

// Event 轻量埋点事件。
type Event struct {
	database.TenantBase
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	OwnerID   string    `gorm:"column:owner_id;size:26;index" json:"ownerId"`
	Name      string    `gorm:"column:name;size:64;not null;index" json:"name"`
	Page      string    `gorm:"column:page;size:128" json:"page"`
	MetaJSON  string    `gorm:"column:meta_json;type:text;not null;default:'{}'" json:"-"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (Event) TableName() string { return "user_event" }

// 反馈状态。
const (
	FeedbackPending  = "pending"
	FeedbackResolved = "resolved"
)
