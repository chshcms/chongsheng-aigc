package tenant

import (
	"context"
	"net/http"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// Module 租户模块。
type Module struct {
	core.BaseModule
	svc     *Service
	handler *Handler
}

func NewModule(db *gorm.DB, cipher *core.Cipher) *Module {
	svc := NewService(db, cipher)
	return &Module{svc: svc, handler: NewHandler(svc)}
}

func (m *Module) Name() string { return "tenant" }

func (m *Module) Service() *Service { return m.svc }

// Start 启动时为存量站点补齐到期时间，保证每个站点都有明确有效期。
func (m *Module) Start(ctx context.Context) error {
	now := nowUTC()
	if err := m.svc.db.WithContext(core.WithPlatform(ctx)).Model(&Tenant{}).
		Where("expire_at IS NULL AND deleted_at IS NULL").
		Updates(map[string]any{"expire_at": now.AddDate(0, 0, DefaultTenantDays), "updated_at": now}).Error; err != nil {
		return err
	}
	// 编码区分模式下清理历史上自动生成的子域名（切换模式时可能残留）。
	if settings, err := m.svc.Settings(ctx); err == nil && settings.ResolveMode == ResolveModeCode {
		_ = m.svc.removeAutoDomains(ctx)
	}
	return nil
}

// SetProvisioner 注入开户执行器（由 bootstrap 装配，避免包依赖环）。
func (m *Module) SetProvisioner(p Provisioner) { m.svc.SetProvisioner(p) }

// SetAppProvisioner 注入站点应用开通执行器。
func (m *Module) SetAppProvisioner(p AppProvisioner) { m.svc.SetAppProvisioner(p) }

// SetBillingProvider 注入站点计费快照提供方。
func (m *Module) SetBillingProvider(p BillingProvider) { m.svc.SetBillingProvider(p) }

// SetImpersonator 注入代管登录实现。
func (m *Module) SetImpersonator(imp Impersonator) { m.handler.SetImpersonator(imp) }

// SetSelfRegister 配置自助注册开关。
func (m *Module) SetSelfRegister(enabled bool) { m.handler.SetSelfRegister(enabled) }

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "tenant",
			Version: 1,
			Name:    "init_tenant",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Tenant{}, &Domain{})
			},
		},
		{
			Module:  "tenant",
			Version: 2,
			Name:    "site_profile_and_domain",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Tenant{}, &Domain{})
			},
		},
		{
			Module:  "tenant",
			Version: 3,
			Name:    "client_billing_config",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Tenant{})
			},
		},
		{
			Module:  "tenant",
			Version: 4,
			Name:    "over_limit_policy",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Tenant{})
			},
		},
		{
			Module:  "tenant",
			Version: 5,
			Name:    "platform_setting",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Tenant{}, &Setting{})
			},
		},
		{
			Module:  "tenant",
			Version: 6,
			Name:    "site_police_filing",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Tenant{})
			},
		},
		{
			Module:  "tenant",
			Version: 7,
			Name:    "miniapp_setting",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&MiniAppSetting{}, &MiniAppRelease{})
			},
		},
	}
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "tenant:tenant:list", Name: "站点列表", Module: "tenant", Type: "menu"},
		{Code: "tenant:tenant:create", Name: "开通站点", Module: "tenant", Type: "button"},
		{Code: "tenant:tenant:read", Name: "站点详情", Module: "tenant", Type: "api"},
		{Code: "tenant:tenant:update", Name: "停用/恢复站点", Module: "tenant", Type: "button"},
		{Code: "tenant:tenant:impersonate", Name: "代管登录", Module: "tenant", Type: "button"},
		{Code: "tenant:site:manage", Name: "站点域名管理", Module: "tenant", Type: "button"},
		{Code: "admin:site:view", Name: "站点设置", Module: "tenant", Type: "menu"},
		{Code: "admin:site:update", Name: "编辑站点设置", Module: "tenant", Type: "button"},
		{Code: "platform:setting:view", Name: "系统设置", Module: "tenant", Type: "menu"},
		{Code: "platform:setting:update", Name: "保存系统设置", Module: "tenant", Type: "button"},
	}
}

func (m *Module) Menus() []core.Menu {
	return []core.Menu{
		{
			Key:        "platform-settings",
			Parent:     "platform-group-settings",
			Title:      "系统配置",
			Path:       "/settings",
			Component:  "platform/settings/index",
			Permission: "platform:setting:view",
			Audience:   core.AudiencePlatform,
			Sort:       1,
		},
		{
			Key:      "platform-group-settings",
			Title:    "系统设置",
			Icon:     "Setting",
			Path:     "/group/settings",
			Audience: core.AudiencePlatform,
			Sort:     2,
		},
		{
			Key:      "platform-tenant",
			Title:    "站点管理",
			Icon:     "OfficeBuilding",
			Path:     "/group/sites",
			Audience: core.AudiencePlatform,
			Sort:     3,
		},
		{
			Key:        "platform-tenant-list",
			Parent:     "platform-tenant",
			Title:      "站点列表",
			Path:       "/sites",
			Component:  "platform/tenant/index",
			Permission: "tenant:tenant:list",
			Audience:   core.AudiencePlatform,
			Sort:       1,
		},
		{
			Key:        "admin-site",
			Parent:     "admin-group-site",
			Title:      "站点配置",
			Icon:       "Setting",
			Path:       "/site",
			Component:  "tenant/site/index",
			Permission: "admin:site:view",
			Audience:   core.AudienceAdmin,
			Sort:       10,
		},
		{
			Key:        "admin-site-agreement",
			Parent:     "admin-group-site",
			Title:      "协议配置",
			Icon:       "Document",
			Path:       "/site/agreement",
			Component:  "tenant/site/agreement",
			Permission: "admin:site:update",
			Audience:   core.AudienceAdmin,
			Sort:       15,
		},
		{
			Key:        "admin-site-watermark",
			Parent:     "admin-group-site",
			Title:      "AI合规水印",
			Icon:       "Stamp",
			Path:       "/site/watermark",
			Component:  "tenant/site/watermark",
			Permission: "admin:site:view",
			Audience:   core.AudienceAdmin,
			Sort:       19,
		},
		{
			Key:        "admin-site-invite",
			Parent:     "admin-group-site",
			Title:      "邀请有礼",
			Icon:       "Present",
			Path:       "/site/invite",
			Component:  "tenant/site/invite",
			Permission: "admin:site:update",
			Audience:   core.AudienceAdmin,
			Sort:       18,
		},
		{
			Key:        "admin-site-faq",
			Parent:     "admin-group-site",
			Title:      "常见问题",
			Icon:       "QuestionFilled",
			Path:       "/site/faq",
			Component:  "tenant/site/faq",
			Permission: "admin:site:update",
			Audience:   core.AudienceAdmin,
			Sort:       16,
		},
		{
			Key:        "admin-site-storage",
			Parent:     "admin-group-site",
			Title:      "附件存储",
			Icon:       "FolderOpened",
			Path:       "/site/storage",
			Component:  "tenant/site/storage",
			Permission: "admin:site:update",
			Audience:   core.AudienceAdmin,
			Sort:       17,
		},
		{
			Key:        "admin-miniapp",
			Parent:     "admin-group-site",
			Title:      "小程序",
			Icon:       "Cellphone",
			Path:       "/miniapp",
			Component:  "tenant/miniapp/index",
			Permission: "admin:site:view",
			Audience:   core.AudienceAdmin,
			Sort:       20,
		},
	}
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	r.Add(core.AudienceAdmin, http.MethodPost, "/auth/register", m.handler.Register, core.Public())

	r.Add(core.AudiencePlatform, http.MethodGet, "/tenants", m.handler.List, core.Perm("tenant:tenant:list"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/tenants", m.handler.Create, core.Perm("tenant:tenant:create"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/tenants/:id", m.handler.Get, core.Perm("tenant:tenant:read"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/tenants/:id/suspend", m.handler.Suspend, core.Perm("tenant:tenant:update"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/tenants/:id/resume", m.handler.Resume, core.Perm("tenant:tenant:update"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/tenants/:id/expire", m.handler.Renew, core.Perm("tenant:tenant:update"))
	r.Add(core.AudiencePlatform, http.MethodDelete, "/tenants/:id", m.handler.Delete, core.Perm("tenant:tenant:update"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/tenants/:id/impersonate", m.handler.Impersonate, core.Perm("tenant:tenant:impersonate"))

	// 平台：系统设置（到期策略、租户区分方式与泛域名后缀）。
	r.Add(core.AudiencePlatform, http.MethodGet, "/settings/tenant", m.handler.GetSettings, core.Perm("platform:setting:view"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/settings/tenant", m.handler.SaveSettings, core.Perm("platform:setting:update"))

	// 平台：小程序构建产物目录与最新版本。
	r.Add(core.AudiencePlatform, http.MethodGet, "/settings/miniapp", m.handler.GetMiniAppSettings, core.Perm("platform:setting:view"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/settings/miniapp", m.handler.SaveMiniAppSettings, core.Perm("platform:setting:update"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/settings/miniapp/package", m.handler.UploadMiniAppPackage, core.Perm("platform:setting:update"))

	// 平台：自身附件存储配置（总后台上传的模板素材与平台资产，独立于租户存储）。
	r.Add(core.AudiencePlatform, http.MethodGet, "/settings/storage", m.handler.GetPlatformStorageConfig, core.Perm("platform:setting:view"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/settings/storage", m.handler.SavePlatformStorageConfig, core.Perm("platform:setting:update"))

	// 平台：站点资料与域名。
	r.Add(core.AudiencePlatform, http.MethodGet, "/tenants/:id/site", m.handler.PlatformGetSite, core.Perm("tenant:tenant:read"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/tenants/:id/site", m.handler.PlatformUpdateSite, core.Perm("tenant:site:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/tenants/:id/domains", m.handler.PlatformListDomains, core.Perm("tenant:tenant:read"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/tenants/:id/domains", m.handler.PlatformAddDomain, core.Perm("tenant:site:manage"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/domains/:id", m.handler.PlatformUpdateDomain, core.Perm("tenant:site:manage"))
	r.Add(core.AudiencePlatform, http.MethodDelete, "/domains/:id", m.handler.PlatformDeleteDomain, core.Perm("tenant:site:manage"))

	// 站点运营端：续期提醒所需的租户到期状态与平台客服信息。
	r.Add(core.AudienceAdmin, http.MethodGet, "/support", m.handler.Support)

	// 站点运营端：站点设置；域名仅可查看，绑定/解绑/验证由平台统一管理。
	r.Add(core.AudienceAdmin, http.MethodGet, "/site", m.handler.GetSite, core.Perm("admin:site:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/site", m.handler.UpdateSite, core.Perm("admin:site:update"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/site/domains", m.handler.ListDomains, core.Perm("admin:site:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/site/registration", m.handler.GetRegistration, core.Perm("admin:site:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/site/registration", m.handler.SaveRegistration, core.Perm("admin:site:update"))

	// 站点运营端：邀请有礼配置。
	r.Add(core.AudienceAdmin, http.MethodGet, "/site/invite", m.handler.GetInviteConfig, core.Perm("admin:site:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/site/invite", m.handler.SaveInviteConfig, core.Perm("admin:site:update"))

	// 站点运营端：附件存储方式（本机 / 阿里 OSS / 腾讯云 / 七牛云 / FTP），切换即时生效无需重启。
	r.Add(core.AudienceAdmin, http.MethodGet, "/site/storage", m.handler.GetStorageConfig, core.Perm("admin:site:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/site/storage", m.handler.SaveStorageConfig, core.Perm("admin:site:update"))

	// 站点运营端：AI 合规水印（显式文字水印 + 隐式元数据）与会员策略。
	r.Add(core.AudienceAdmin, http.MethodGet, "/site/watermark", m.handler.GetWatermark, core.Perm("admin:site:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/site/watermark", m.handler.SaveWatermark, core.Perm("admin:site:update"))

	// 站点运营端：小程序配置、版本与体验版上传。
	r.Add(core.AudienceAdmin, http.MethodGet, "/miniapp/config", m.handler.MiniAppConfig, core.Perm("admin:site:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/miniapp/config", m.handler.SaveMiniAppConfig, core.Perm("admin:site:update"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/miniapp/version", m.handler.MiniAppVersion, core.Perm("admin:site:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/miniapp/publish", m.handler.PublishMiniApp, core.Perm("admin:site:update"))

	// 站点前台：公开站点资料，由 Host / X-Site-Code 解析。
	r.Add(core.AudienceClient, http.MethodGet, "/site", m.handler.PublicSite, core.Public())
	// 站点前台：过期页公开信息，按站点编码读取到期时间与平台客服联系方式。
	r.Add(core.AudienceClient, http.MethodGet, "/site/support", m.handler.PublicSupport, core.Public())
}
