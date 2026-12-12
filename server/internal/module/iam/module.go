package iam

import (
	"context"
	"net/http"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"gorm.io/gorm"
)

// Module IAM 模块：账号、成员、角色、权限、登录。
type Module struct {
	core.BaseModule
	svc     *Service
	handler *Handler
	cache   cache.Cache
}

func NewModule(db *gorm.DB, jwt *JWTManager, c cache.Cache, menus *MenuCatalog) *Module {
	svc := NewService(db, jwt, c)
	return &Module{svc: svc, handler: NewHandler(svc, menus), cache: c}
}

func (m *Module) Name() string { return "iam" }

func (m *Module) Service() *Service { return m.svc }

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "iam",
			Version: 1,
			Name:    "init_iam",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(
					&PlatformUser{},
					&Account{},
					&Member{},
					&Role{},
					&MemberRole{},
					&Permission{},
					&RolePermission{},
					&Dept{},
					&LoginLog{},
					&AuditLog{},
				)
			},
		},
		{
			Module:  "iam",
			Version: 2,
			Name:    "end_user_identity",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&AccountIdentity{}, &EndUser{}, &EndUserIdentity{})
			},
		},
		{
			Module:  "iam",
			Version: 3,
			Name:    "end_user_auth",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&EndUser{})
			},
		},
		{
			// 更新记录功能已下线（改为按仓库提交判断），保留原名称与空迁移以兼容已上线的库校验和。
			Module:  "iam",
			Version: 4,
			Name:    "system_update",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return nil
			},
		},
		{
			Module:  "iam",
			Version: 5,
			Name:    "update_record_notes",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return nil
			},
		},
		{
			Module:  "iam",
			Version: 6,
			Name:    "client_verify_code",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&ClientVerifyCode{})
			},
		},
		{
			Module:  "iam",
			Version: 7,
			Name:    "end_user_invite",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 邀请有礼：C 端用户邀请码与邀请关系。
				return db.AutoMigrate(&EndUser{}, &EndUserInvite{})
			},
		},
		{
			Module:  "iam",
			Version: 8,
			Name:    "end_user_watermark",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// AI 合规水印：会员可手动关闭显示水印的偏好。
				return db.AutoMigrate(&EndUser{})
			},
		},
		{
			Module:  "iam",
			Version: 9,
			Name:    "auth_session",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 会话与刷新令牌落库，未启用 Redis 时重启后仍保持登录。
				return db.AutoMigrate(&AuthSession{}, &AuthRefreshToken{})
			},
		},
	}
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "platform:dashboard:view", Name: "平台工作台", Module: "platform", Type: "menu"},
		{Code: "platform:system:update:view", Name: "系统更新", Module: "platform", Type: "menu"},
		{Code: "platform:system:update:manage", Name: "检查系统更新", Module: "platform", Type: "button"},
		{Code: "platform:user:list", Name: "管理员列表", Module: "platform", Type: "menu"},
		{Code: "platform:user:create", Name: "新增管理员", Module: "platform", Type: "button"},
		{Code: "platform:user:update", Name: "编辑管理员", Module: "platform", Type: "button"},
		{Code: "platform:user:reset", Name: "重置管理员密码", Module: "platform", Type: "button"},
		{Code: "platform:user:delete", Name: "删除管理员", Module: "platform", Type: "button"},

		{Code: "admin:dashboard:view", Name: "站点工作台", Module: "iam", Type: "menu"},
		{Code: "admin:enduser:list", Name: "C 端用户列表", Module: "iam", Type: "menu"},
		{Code: "admin:enduser:update", Name: "编辑 C 端用户", Module: "iam", Type: "button"},
		{Code: "admin:enduser:delete", Name: "删除 C 端用户", Module: "iam", Type: "button"},
		{Code: "admin:member:list", Name: "成员列表", Module: "iam", Type: "menu"},
		{Code: "admin:member:create", Name: "新增成员", Module: "iam", Type: "button"},
		{Code: "admin:member:update", Name: "编辑成员", Module: "iam", Type: "button"},
		{Code: "admin:member:delete", Name: "删除成员", Module: "iam", Type: "button"},
		{Code: "admin:member:assign", Name: "分配角色", Module: "iam", Type: "button"},
		{Code: "admin:member:kick", Name: "踢下线", Module: "iam", Type: "button"},
		{Code: "admin:role:list", Name: "角色列表", Module: "iam", Type: "menu"},
		{Code: "admin:role:create", Name: "新增角色", Module: "iam", Type: "button"},
		{Code: "admin:role:update", Name: "编辑角色", Module: "iam", Type: "button"},
		{Code: "admin:role:delete", Name: "删除角色", Module: "iam", Type: "button"},
		{Code: "admin:role:assign", Name: "配置权限", Module: "iam", Type: "button"},
		{Code: "admin:audit:list", Name: "审计日志", Module: "iam", Type: "menu"},
	}
}

func (m *Module) Menus() []core.Menu {
	return []core.Menu{
		{
			Key:        "platform-dashboard",
			Title:      "仪表盘",
			Icon:       "Odometer",
			Path:       "/dashboard",
			Component:  "platform/dashboard/index",
			Permission: "platform:dashboard:view",
			Audience:   core.AudiencePlatform,
			Sort:       1,
		},
		{
			Key:        "platform-system-update",
			Title:      "系统更新",
			Icon:       "Download",
			Path:       "/system/update",
			Component:  "platform/system/update/index",
			Permission: "platform:system:update:view",
			Audience:   core.AudiencePlatform,
			Sort:       8,
		},
		{
			Key:        "platform-admins",
			Title:      "管理员管理",
			Icon:       "UserFilled",
			Path:       "/admins",
			Component:  "platform/system/admin/index",
			Permission: "platform:user:list",
			Audience:   core.AudiencePlatform,
			Sort:       7,
		},
		{
			Key:        "admin-dashboard",
			Title:      "数据概括",
			Icon:       "HomeFilled",
			Path:       "/dashboard",
			Component:  "tenant/dashboard/index",
			Permission: "admin:dashboard:view",
			Audience:   core.AudienceAdmin,
			Sort:       10,
		},
		{
			Key:      "admin-group-site",
			Title:    "站点运营",
			Icon:     "Monitor",
			Path:     "/group/site",
			Audience: core.AudienceAdmin,
			Sort:     20,
		},
		{
			Key:      "admin-group-decoration",
			Title:    "模版装修",
			Icon:     "Brush",
			Path:     "/group/decoration",
			Audience: core.AudienceAdmin,
			Sort:     30,
		},
		{
			Key:      "admin-group-users",
			Title:    "用户管理",
			Icon:     "UserFilled",
			Path:     "/group/users",
			Audience: core.AudienceAdmin,
			Sort:     40,
		},
		{
			Key:      "admin-group-team",
			Title:    "管理权限",
			Icon:     "Lock",
			Path:     "/group/team",
			Audience: core.AudienceAdmin,
			Sort:     70,
		},
		{
			Key:        "admin-endusers",
			Parent:     "admin-group-users",
			Title:      "用户列表",
			Icon:       "Avatar",
			Path:       "/users",
			Component:  "tenant/user/index",
			Permission: "admin:enduser:list",
			Audience:   core.AudienceAdmin,
			Sort:       10,
		},
		{
			Key:        "admin-members",
			Parent:     "admin-group-team",
			Title:      "管理员列表",
			Icon:       "User",
			Path:       "/members",
			Component:  "tenant/member/index",
			Permission: "admin:member:list",
			Audience:   core.AudienceAdmin,
			Sort:       10,
		},
		{
			Key:        "admin-roles",
			Parent:     "admin-group-team",
			Title:      "角色权限",
			Icon:       "Key",
			Path:       "/roles",
			Component:  "tenant/role/index",
			Permission: "admin:role:list",
			Audience:   core.AudienceAdmin,
			Sort:       20,
		},
	}
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	loginOpts := m.handler.routeOptions(m.cache, true)
	refreshOpts := loginOpts

	r.Add(core.AudiencePlatform, http.MethodPost, "/auth/login", m.handler.LoginPlatform, loginOpts...)
	r.Add(core.AudiencePlatform, http.MethodPost, "/auth/refresh", m.handler.Refresh, refreshOpts...)
	r.Add(core.AudiencePlatform, http.MethodGet, "/auth/profile", m.handler.Profile)
	r.Add(core.AudiencePlatform, http.MethodPost, "/auth/password", m.handler.ChangePassword)
	r.Add(core.AudiencePlatform, http.MethodPost, "/auth/logout", m.handler.Logout)
	r.Add(core.AudiencePlatform, http.MethodGet, "/menus", m.handler.Menus)

	r.Add(core.AudiencePlatform, http.MethodGet, "/system/info", m.handler.SystemInfo, core.Perm("platform:system:update:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/system/update/check", m.handler.CheckUpdate, core.Perm("platform:system:update:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/system/commits", m.handler.SystemCommits, core.Perm("platform:system:update:view"))

	// 平台管理员管理：仅总后台使用，账号与租户隔离。
	r.Add(core.AudiencePlatform, http.MethodGet, "/users", m.handler.ListPlatformUsers, core.Perm("platform:user:list"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/users", m.handler.CreatePlatformUser, core.Perm("platform:user:create"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/users/:id", m.handler.UpdatePlatformUser, core.Perm("platform:user:update"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/users/:id/reset-password", m.handler.ResetPlatformUserPassword, core.Perm("platform:user:reset"))
	r.Add(core.AudiencePlatform, http.MethodDelete, "/users/:id", m.handler.DeletePlatformUser, core.Perm("platform:user:delete"))

	r.Add(core.AudienceAdmin, http.MethodPost, "/auth/login", m.handler.LoginAdmin, loginOpts...)
	r.Add(core.AudienceAdmin, http.MethodPost, "/auth/refresh", m.handler.Refresh, refreshOpts...)
	r.Add(core.AudienceAdmin, http.MethodGet, "/auth/profile", m.handler.Profile)
	r.Add(core.AudienceAdmin, http.MethodPost, "/auth/password", m.handler.ChangePassword)
	r.Add(core.AudienceAdmin, http.MethodPost, "/auth/logout", m.handler.Logout)
	r.Add(core.AudienceAdmin, http.MethodGet, "/menus", m.handler.Menus)

	// 站点前台：C 端注册登录与个人中心。
	r.Add(core.AudienceClient, http.MethodPost, "/auth/register", m.handler.ClientRegister, loginOpts...)
	r.Add(core.AudienceClient, http.MethodPost, "/auth/verify-code", m.handler.ClientSendVerifyCode, loginOpts...)
	r.Add(core.AudienceClient, http.MethodPost, "/auth/reset-code", m.handler.ClientSendResetCode, loginOpts...)
	r.Add(core.AudienceClient, http.MethodPost, "/auth/reset-password", m.handler.ClientResetPassword, loginOpts...)
	r.Add(core.AudienceClient, http.MethodPost, "/auth/login", m.handler.ClientLogin, loginOpts...)
	r.Add(core.AudienceClient, http.MethodPost, "/auth/wx-phone-login", m.handler.ClientWxPhoneLogin, loginOpts...)
	r.Add(core.AudienceClient, http.MethodPost, "/auth/refresh", m.handler.Refresh, refreshOpts...)
	r.Add(core.AudienceClient, http.MethodGet, "/auth/profile", m.handler.ClientProfile)
	r.Add(core.AudienceClient, http.MethodPut, "/auth/profile", m.handler.ClientUpdateProfile)
	r.Add(core.AudienceClient, http.MethodGet, "/auth/watermark", m.handler.ClientWatermark)
	r.Add(core.AudienceClient, http.MethodPut, "/auth/watermark", m.handler.ClientUpdateWatermark)
	r.Add(core.AudienceClient, http.MethodPost, "/auth/password", m.handler.ClientChangePassword)
	r.Add(core.AudienceClient, http.MethodPost, "/auth/logout", m.handler.Logout)

	// 站点前台：邀请有礼。
	r.Add(core.AudienceClient, http.MethodGet, "/invite/summary", m.handler.ClientInviteSummary)

	// 站点运营端：C 端用户管理。
	r.Add(core.AudienceAdmin, http.MethodGet, "/end-users", m.handler.ListEndUsers, core.Perm("admin:enduser:list"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/end-users/summary", m.handler.EndUserSummary, core.Perm("admin:enduser:list"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/end-users/:id", m.handler.UpdateEndUser, core.Perm("admin:enduser:update"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/end-users/:id/reset-password", m.handler.ResetEndUserPassword, core.Perm("admin:enduser:update"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/end-users/:id", m.handler.DeleteEndUser, core.Perm("admin:enduser:delete"))

	r.Add(core.AudienceAdmin, http.MethodGet, "/members", m.handler.ListMembers, core.Perm("admin:member:list"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/members", m.handler.CreateMember, core.Perm("admin:member:create"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/members/:id", m.handler.UpdateMember, core.Perm("admin:member:update"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/members/:id/roles", m.handler.SetMemberRoles, core.Perm("admin:member:assign"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/members/:id/reset-password", m.handler.ResetMemberPassword, core.Perm("admin:member:update"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/members/:id/kick", m.handler.KickMember, core.Perm("admin:member:kick"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/members/:id", m.handler.DeleteMember, core.Perm("admin:member:delete"))

	r.Add(core.AudienceAdmin, http.MethodGet, "/roles", m.handler.ListRoles, core.Perm("admin:role:list"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/roles", m.handler.CreateRole, core.Perm("admin:role:create"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/roles/:id", m.handler.UpdateRole, core.Perm("admin:role:update"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/roles/:id", m.handler.DeleteRole, core.Perm("admin:role:delete"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/roles/:id/permissions", m.handler.SetRolePermissions, core.Perm("admin:role:assign"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/permissions", m.handler.ListPermissions, core.Perm("admin:role:list"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/permissions/tree", m.handler.PermissionTree, core.Perm("admin:role:list"))

	r.Add(core.AudienceAdmin, http.MethodGet, "/audit-logs", m.handler.ListAuditLogs, core.Perm("admin:audit:list"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/login-logs", m.handler.ListLoginLogs, core.Perm("admin:audit:list"))
}
