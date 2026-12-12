package iam

import "time"

// AuthSession 持久化的登录会话。
// 未配置 Redis 时会话只存在进程内存中，重启会导致全体掉线，因此落库一份用于恢复。
type AuthSession struct {
	SID         string    `gorm:"column:sid;primaryKey;size:40"`
	SubjectType string    `gorm:"index;size:32"`
	SubjectID   string    `gorm:"index;size:40"`
	AccountID   string    `gorm:"size:40"`
	TenantID    string    `gorm:"size:40"`
	TenantCode  string    `gorm:"size:64"`
	ExpiresAt   time.Time `gorm:"index"`
	CreatedAt   time.Time
}

func (AuthSession) TableName() string { return "iam_session" }

// AuthRefreshToken 持久化的刷新令牌，只保存令牌哈希，轮换时立即删除。
type AuthRefreshToken struct {
	TokenHash   string    `gorm:"column:token_hash;primaryKey;size:64"`
	SID         string    `gorm:"column:sid;index;size:40"`
	SubjectType string    `gorm:"index;size:32"`
	SubjectID   string    `gorm:"index;size:40"`
	AccountID   string    `gorm:"size:40"`
	TenantID    string    `gorm:"size:40"`
	TenantCode  string    `gorm:"size:64"`
	ExpiresAt   time.Time `gorm:"index"`
	CreatedAt   time.Time
}

func (AuthRefreshToken) TableName() string { return "iam_refresh_token" }
