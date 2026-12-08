package iam

import (
	"time"

	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// AccountIdentity 全局账号第三方绑定（微信等）。
type AccountIdentity struct {
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	AccountID string    `gorm:"column:account_id;size:26;not null;index:idx_account_identity_account" json:"accountId"`
	Provider  string    `gorm:"column:provider;size:32;not null" json:"provider"`
	OpenID    string    `gorm:"column:open_id;size:128;not null" json:"openId"`
	UnionID   string    `gorm:"column:union_id;size:128" json:"unionId"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (AccountIdentity) TableName() string { return "account_identity" }

// EndUser C 端用户（站点内独立）。
type EndUser struct {
	database.TenantBase
	ID           string `gorm:"column:id;size:26;primaryKey" json:"id"`
	Phone        string `gorm:"column:phone;size:32;index" json:"phone"`
	Email        string `gorm:"column:email;size:128" json:"email"`
	PasswordHash string `gorm:"column:password_hash;size:255" json:"-"`
	Nickname     string `gorm:"column:nickname;size:64" json:"nickname"`
	Avatar       string `gorm:"column:avatar;size:255" json:"avatar"`
	Level        string `gorm:"column:level;size:32" json:"level"`
	TagsJSON     string `gorm:"column:tags_json;type:text" json:"tags"`
	// WatermarkDisabled 会员手动关闭显示水印的偏好，非会员始终显示水印。
	WatermarkDisabled bool `gorm:"column:watermark_disabled;not null;default:false" json:"-"`
	// InviteCode 专属邀请码，用于生成邀请链接；注册后首次进入邀请页时生成。
	InviteCode  string         `gorm:"column:invite_code;size:32;index" json:"inviteCode"`
	Status      string         `gorm:"column:status;size:16;not null;default:active" json:"status"`
	LastLoginAt *time.Time     `gorm:"column:last_login_at" json:"lastLoginAt"`
	CreatedAt   time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt   time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt   gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (EndUser) TableName() string { return "end_user" }

// ClientVerifyCode C 端验证码，按租户隔离存储，注册等场景校验后生效。
type ClientVerifyCode struct {
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	TenantID  string    `gorm:"column:tenant_id;size:32;not null;index:idx_verify_code_account" json:"tenantId"`
	Scene     string    `gorm:"column:scene;size:32;not null" json:"scene"`
	Account   string    `gorm:"column:account;size:128;not null" json:"account"`
	Code      string    `gorm:"column:code;size:8;not null" json:"-"`
	Attempts  int       `gorm:"column:attempts;not null;default:0" json:"attempts"`
	Used      bool      `gorm:"column:used;not null;default:false" json:"used"`
	ExpireAt  time.Time `gorm:"column:expire_at;not null" json:"expireAt"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (ClientVerifyCode) TableName() string { return "client_verify_code" }

// EndUserIdentity C 端第三方绑定。
type EndUserIdentity struct {
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	EndUserID string    `gorm:"column:end_user_id;size:26;not null;index:idx_end_user_identity_user" json:"endUserId"`
	Provider  string    `gorm:"column:provider;size:32;not null" json:"provider"`
	OpenID    string    `gorm:"column:open_id;size:128;not null" json:"openId"`
	UnionID   string    `gorm:"column:union_id;size:128" json:"unionId"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (EndUserIdentity) TableName() string { return "end_user_identity" }

// EndUserInvite 邀请关系：好友通过邀请码注册后记录邀请人与奖励金额。
type EndUserInvite struct {
	database.TenantBase
	ID            string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	InviterID     string    `gorm:"column:inviter_id;size:26;not null;index" json:"inviterId"`
	InviteeID     string    `gorm:"column:invitee_id;size:26;not null;uniqueIndex:uk_end_user_invite_invitee" json:"inviteeId"`
	Code          string    `gorm:"column:code;size:32;not null" json:"code"`
	InviterReward float64   `gorm:"column:inviter_reward;not null;default:0" json:"inviterReward"`
	InviteeReward float64   `gorm:"column:invitee_reward;not null;default:0" json:"inviteeReward"`
	CreatedAt     time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (EndUserInvite) TableName() string { return "end_user_invite" }

// PlatformUser 平台管理员。
type PlatformUser struct {
	ID           string     `gorm:"column:id;size:26;primaryKey" json:"id"`
	Username     string     `gorm:"column:username;size:64;not null;uniqueIndex:uk_platform_user_username" json:"username"`
	PasswordHash string     `gorm:"column:password_hash;size:255;not null" json:"-"`
	Nickname     string     `gorm:"column:nickname;size:64" json:"nickname"`
	Avatar       string     `gorm:"column:avatar;size:255" json:"avatar"`
	Status       string     `gorm:"column:status;size:16;not null;default:active" json:"status"`
	MFAEnabled   bool       `gorm:"column:mfa_enabled;not null;default:false" json:"mfaEnabled"`
	MFASecretEnc string     `gorm:"column:mfa_secret_enc;type:text" json:"-"`
	LastLoginAt  *time.Time `gorm:"column:last_login_at" json:"lastLoginAt"`
	CreatedAt    time.Time  `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt    time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (PlatformUser) TableName() string { return "platform_user" }

// Account 全局账号（手机号/邮箱/密码），跨租户复用。
type Account struct {
	ID           string         `gorm:"column:id;size:26;primaryKey" json:"id"`
	Phone        string         `gorm:"column:phone;size:32;index" json:"phone"`
	Email        string         `gorm:"column:email;size:128;index" json:"email"`
	PasswordHash string         `gorm:"column:password_hash;size:255" json:"-"`
	Nickname     string         `gorm:"column:nickname;size:64" json:"nickname"`
	Avatar       string         `gorm:"column:avatar;size:255" json:"avatar"`
	Status       string         `gorm:"column:status;size:16;not null;default:active" json:"status"`
	MFAEnabled   bool           `gorm:"column:mfa_enabled;not null;default:false" json:"mfaEnabled"`
	MFASecretEnc string         `gorm:"column:mfa_secret_enc;type:text" json:"-"`
	LastLoginAt  *time.Time     `gorm:"column:last_login_at" json:"lastLoginAt"`
	CreatedAt    time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt    time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt    gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (Account) TableName() string { return "account" }

// Member 租户成员。
type Member struct {
	database.TenantBase
	ID        string         `gorm:"column:id;size:26;primaryKey" json:"id"`
	AccountID string         `gorm:"column:account_id;size:26;not null;index:idx_member_account" json:"accountId"`
	Nickname  string         `gorm:"column:nickname;size:64;not null" json:"nickname"`
	Avatar    string         `gorm:"column:avatar;size:255" json:"avatar"`
	DeptID    string         `gorm:"column:dept_id;size:26" json:"deptId"`
	Status    string         `gorm:"column:status;size:16;not null;default:active" json:"status"`
	CreatedAt time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (Member) TableName() string { return "tenant_member" }

// Role 租户角色（platform 角色 tenant_id=0，P1 完善）。
type Role struct {
	database.TenantBase
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	Code      string    `gorm:"column:code;size:64;not null" json:"code"`
	Name      string    `gorm:"column:name;size:64;not null" json:"name"`
	DataScope string    `gorm:"column:data_scope;size:24;not null;default:SELF" json:"dataScope"`
	Builtin   bool      `gorm:"column:builtin;not null;default:false" json:"builtin"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (Role) TableName() string { return "role" }

// MemberRole 成员角色。
type MemberRole struct {
	database.TenantBase
	MemberID string `gorm:"column:member_id;size:26;not null;primaryKey" json:"memberId"`
	RoleID   string `gorm:"column:role_id;size:26;not null;primaryKey" json:"roleId"`
}

func (MemberRole) TableName() string { return "member_role" }

// Permission 权限码。
type Permission struct {
	Code     string `gorm:"column:code;size:64;primaryKey" json:"code"`
	Name     string `gorm:"column:name;size:64;not null" json:"name"`
	Module   string `gorm:"column:module;size:32;not null" json:"module"`
	Type     string `gorm:"column:type;size:16;not null;default:api" json:"type"`
	ParentID string `gorm:"column:parent_id;size:64" json:"parentId"`
}

func (Permission) TableName() string { return "permission" }

// RolePermission 角色权限。
type RolePermission struct {
	database.TenantBase
	RoleID         string `gorm:"column:role_id;size:26;not null;primaryKey" json:"roleId"`
	PermissionCode string `gorm:"column:permission_code;size:64;not null;primaryKey" json:"permissionCode"`
}

func (RolePermission) TableName() string { return "role_permission" }

// Dept 部门。
type Dept struct {
	database.TenantBase
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	ParentID  string    `gorm:"column:parent_id;size:26" json:"parentId"`
	Name      string    `gorm:"column:name;size:64;not null" json:"name"`
	Path      string    `gorm:"column:path;size:255" json:"path"`
	Sort      int       `gorm:"column:sort;not null;default:0" json:"sort"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (Dept) TableName() string { return "dept" }

// LoginLog 登录日志。
type LoginLog struct {
	ID          string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	TenantID    string    `gorm:"column:tenant_id;size:32;index" json:"tenantId"`
	SubjectType string    `gorm:"column:subject_type;size:16;not null" json:"subjectType"`
	SubjectID   string    `gorm:"column:subject_id;size:26" json:"subjectId"`
	IP          string    `gorm:"column:ip;size:64" json:"ip"`
	UA          string    `gorm:"column:ua;size:255" json:"ua"`
	Result      string    `gorm:"column:result;size:16;not null" json:"result"`
	CreatedAt   time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (LoginLog) TableName() string { return "login_log" }

// AuditLog 操作审计。
type AuditLog struct {
	ID         string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	TenantID   string    `gorm:"column:tenant_id;size:32;index" json:"tenantId"`
	ActorType  string    `gorm:"column:actor_type;size:16" json:"actorType"`
	ActorID    string    `gorm:"column:actor_id;size:26" json:"actorId"`
	Module     string    `gorm:"column:module;size:32" json:"module"`
	Action     string    `gorm:"column:action;size:64" json:"action"`
	Object     string    `gorm:"column:object;size:128" json:"object"`
	DetailJSON string    `gorm:"column:detail_json;type:text" json:"detail"`
	Result     string    `gorm:"column:result;size:16" json:"result"`
	TraceID    string    `gorm:"column:trace_id;size:64" json:"traceId"`
	CreatedAt  time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (AuditLog) TableName() string { return "audit_log" }
