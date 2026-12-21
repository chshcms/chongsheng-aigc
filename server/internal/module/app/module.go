package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Module 应用市场模块：官方目录、租户安装与配置。
type Module struct {
	core.BaseModule
	svc     *Service
	handler *Handler
}

func NewModule(db *gorm.DB) *Module {
	svc := NewService(db)
	return &Module{svc: svc, handler: NewHandler(svc)}
}

func (m *Module) Name() string { return "app" }

func (m *Module) Service() *Service { return m.svc }

// Start 启动时同步内置官方目录（离线幂等）；已配置 Registry 时尝试远程同步，失败不阻塞启动。
func (m *Module) Start(ctx context.Context) error {
	if _, err := m.svc.SyncOfficial(ctx); err != nil {
		return err
	}
	if m.svc.RegistryStatus().Configured {
		_, _ = m.svc.SyncRegistry(ctx)
	}
	// 升级兼容：存量站点未配置应用范围时，沿用全部已上架应用。
	_ = m.svc.BackfillScopes(ctx)
	// 启动授权守护：立即联网校验一次市场授权，之后定时续签。
	m.svc.StartLicenseGuard(ctx)
	return nil
}

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "app",
			Version: 1,
			Name:    "init_app_market",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&App{}, &AppInstall{})
			},
		},
		{
			Module:  "app",
			Version: 2,
			Name:    "app_plugin_manifest",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&App{}, &AppInstall{})
			},
		},
		{
			Module:  "app",
			Version: 3,
			Name:    "app_tenant_entitlement",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&App{}, &AppInstall{}, &AppTenantScope{}, &AppEntitlement{}, &AppOrder{})
			},
		},
		{
			Module:  "app",
			Version: 4,
			Name:    "app_entitlement_tenant_index",
			Up: func(ctx context.Context, db *gorm.DB) error {
				if err := db.AutoMigrate(&AppEntitlement{}); err != nil {
					return err
				}
				// 早期索引仅约束 app_id，会导致同一应用无法授权给多个站点。
				if err := database.DropIndexIfExists(db, "app_entitlement", "uk_tenant_app"); err != nil {
					return err
				}
				return database.CreateIndexIfNotExists(db, "app_entitlement", "uk_tenant_app", "tenant_id, app_id", true)
			},
		},
		{
			Module:  "app",
			Version: 5,
			Name:    "app_platform_license",
			Up: func(ctx context.Context, db *gorm.DB) error {
				if err := db.AutoMigrate(&App{}, &PlatformLicense{}); err != nil {
					return err
				}
				// 升级兼容：存量应用视为平台已获得授权，避免历史站点应用对租户消失。
				var apps []App
				if err := db.Find(&apps).Error; err != nil {
					return err
				}
				now := time.Now().UTC()
				for _, item := range apps {
					row := PlatformLicense{
						ID: core.NewID(), AppID: item.ID, AppCode: item.Code,
						Status: LicenseStatusActive, Source: LicenseSourceLegacy, AcquiredAt: &now,
						CreatedAt: now, UpdatedAt: now,
					}
					if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			Module:  "app",
			Version: 6,
			Name:    "app_registry_setting",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&RegistrySetting{})
			},
		},
		{
			Module:  "app",
			Version: 7,
			Name:    "weather_app_localize",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 天气助手转为本地私有应用：不再参与官方目录同步，平台可自由编辑与删除。
				item, ok := catalogApp("weather-assistant")
				if !ok {
					return nil
				}
				item.Source = SourcePrivate
				var row App
				err := db.Unscoped().Where("code = ?", item.Code).First(&row).Error
				if errors.Is(err, gorm.ErrRecordNotFound) {
					_, err := NewService(db).Save(core.WithPlatform(ctx), "", item)
					return err
				}
				if err != nil {
					return err
				}
				if row.DeletedAt.Valid {
					// 已被删除视为用户意图，保持删除状态。
					return nil
				}
				if err := db.Model(&App{}).Where("id = ?", row.ID).Update("source", SourcePrivate).Error; err != nil {
					return err
				}
				return db.Model(&PlatformLicense{}).Where("app_id = ?", row.ID).
					Update("source", LicenseSourceLocal).Error
			},
		},
		{
			Module:  "app",
			Version: 8,
			Name:    "app_versions",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 应用版本快照表，含 (app_id, created_at) 组合索引，用于按应用倒序查询版本历史。
				return db.AutoMigrate(&AppVersion{})
			},
		},
		{
			Module:  "app",
			Version: 9,
			// 名称沿用首次发布时的标识以通过迁移校验；市场地址已固定在服务端常量，
			// 该表不再使用，新库执行时直接清理。
			Name: "app_market_open_setting",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.Exec("DROP TABLE IF EXISTS app_market_open_setting").Error
			},
		},
		{
			Module:  "app",
			Version: 10,
			Name:    "platform_license_market_fields",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 平台授权增加市场授权码与试用标记，用于到期失效判断。
				return db.AutoMigrate(&PlatformLicense{})
			},
		},
		{
			Module:  "app",
			Version: 11,
			Name:    "builtin_app_source",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 内置应用来源由 official 调整为 builtin，前端据此显示「内置」。
				return db.Exec(`UPDATE app SET source = ? WHERE source = ? AND code IN (
					'ai-drawing','short-video','voice-studio',
					'music-studio','ai-chat','digital-human')`, SourceBuiltin, SourceOfficial).Error
			},
		},
		{
			Module:  "app",
			Version: 12,
			Name:    "platform_license_guard_fields",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 平台授权增加签名令牌、最近校验时间与单调时间水位，用于防改库、防回拨与离线宽限。
				return db.AutoMigrate(&PlatformLicense{})
			},
		},
		{
			Module:  "app",
			Version: 13,
			Name:    "platform_license_market_app_id",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 记录市场侧应用 ID，用于校验签名令牌中的应用归属。
				return db.AutoMigrate(&PlatformLicense{})
			},
		},
		{
			Module:  "app",
			Version: 14,
			Name:    "remove_weather_assistant",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 天气助手不再作为内置应用提供，清理历史库中的目录、版本与站点安装/授权记录。
				// 用原生 SQL 绕过租户作用域：迁移同时运行在主库与各站点库，此时没有租户上下文。
				const code = "weather-assistant"
				for _, table := range []string{"app_version", "app_install", "app_entitlement", "app_platform_license"} {
					if err := db.Exec("DELETE FROM "+table+" WHERE app_code = ?", code).Error; err != nil {
						return err
					}
				}
				return db.Exec("DELETE FROM app WHERE code = ?", code).Error
			},
		},
		{
			Module:  "app",
			Version: 15,
			Name:    "app_cover",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 应用增加封面图，用于应用市场与应用卡片展示。
				return db.AutoMigrate(&App{}, &AppVersion{})
			},
		},
		{
			Module:  "app",
			Version: 16,
			Name:    "app_install_cover",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 租户可自定义已安装应用在站点应用列表中的封面图。
				return db.AutoMigrate(&AppInstall{})
			},
		},
	}
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "platform:app:view", Name: "应用目录", Module: "app", Type: "menu"},
		{Code: "platform:app:market:view", Name: "应用商城", Module: "app", Type: "menu"},
		{Code: "platform:app:manage", Name: "应用目录管理", Module: "app", Type: "button"},
		{Code: "admin:app:view", Name: "应用市场", Module: "app", Type: "menu"},
		{Code: "admin:app:manage", Name: "应用安装", Module: "app", Type: "button"},
		{Code: "admin:app:purchase", Name: "应用购买", Module: "app", Type: "button"},
		{Code: "platform:app:order:view", Name: "应用订单", Module: "app", Type: "menu"},
		{Code: "platform:app:order:manage", Name: "应用订单确认", Module: "app", Type: "button"},
	}
}

func (m *Module) Menus() []core.Menu {
	return []core.Menu{
		{
			Key:      "platform-group-apps",
			Title:    "应用管理",
			Icon:     "Grid",
			Path:     "/group/apps",
			Audience: core.AudiencePlatform,
			Sort:     4,
		},
		{
			Key:        "platform-apps",
			Parent:     "platform-group-apps",
			Title:      "应用列表",
			Icon:       "Grid",
			Path:       "/apps",
			Component:  "platform/app/index",
			Permission: "platform:app:view",
			Audience:   core.AudiencePlatform,
			Sort:       1,
		},
		{
			Key:        "platform-app-market",
			Parent:     "platform-group-apps",
			Title:      "应用商城",
			Icon:       "Shop",
			Path:       "/app-market",
			Component:  "platform/app-market/index",
			Permission: "platform:app:market:view",
			Audience:   core.AudiencePlatform,
			Sort:       2,
		},
		{
			Key:        "admin-apps",
			Parent:     "admin-group-ai-apps",
			Title:      "应用列表",
			Icon:       "Shop",
			Path:       "/apps",
			Component:  "tenant/app/index",
			Permission: "admin:app:view",
			Audience:   core.AudienceAdmin,
			Sort:       10,
		},
	}
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	h := m.handler
	r.Add(core.AudiencePlatform, http.MethodGet, "/apps", h.List, core.Perm("platform:app:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/apps", h.Save, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/apps/stats", h.Stats, core.Perm("platform:app:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/apps/market", h.PlatformMarket, core.Perm("platform:app:market:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/apps/:id/upgrade", h.Upgrade, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/apps/:id/purchase", h.PlatformPurchase, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/apps/sync", h.Sync, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/apps/registry/sync", h.RegistrySync, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/apps/registry/status", h.RegistryStatus, core.Perm("platform:app:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/apps/registry/config", h.RegistryConfig, core.Perm("platform:app:view"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/apps/registry/config", h.SaveRegistryConfig, core.Perm("platform:app:manage"))

	// 平台：开放接口统一由本后端代理转发，市场地址固定在服务端，浏览器不直接访问市场域名。
	r.Add(core.AudiencePlatform, http.MethodGet, "/market/*path", h.MarketProxy, core.Perm("platform:app:market:view"))
	// 写操作（下单/支付/安装等）单独要求管理权限，避免只读用户借代理执行市场写操作。
	r.Add(core.AudiencePlatform, http.MethodPost, "/market/*path", h.MarketProxy, core.Perm("platform:app:manage"))
	// 平台：从市场安装应用到本框架（市场签发授权码 → 服务端下载版本包 → 解压安装）。
	r.Add(core.AudiencePlatform, http.MethodPost, "/apps/market/install", h.InstallFromMarket, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/apps/market/check-updates", h.CheckMarketUpdates, core.Perm("platform:app:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/apps/:id/package", h.ExportPackage, core.Perm("platform:app:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/apps/import", h.ImportPackage, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/apps/import/zip", h.ImportZip, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/apps/:id", h.Get, core.Perm("platform:app:view"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/apps/:id", h.Save, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodDelete, "/apps/:id", h.Delete, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodDelete, "/apps/:id/purge", h.Purge, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/apps/:id/versions", h.ListVersions, core.Perm("platform:app:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/apps/:id/versions/:versionId/rollback", h.Rollback, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/app-orders", h.Orders, core.Perm("platform:app:order:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/app-orders/:id/confirm", h.ConfirmOrder, core.Perm("platform:app:order:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/app-orders/:id/cancel", h.CancelOrder, core.Perm("platform:app:order:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/tenants/:id/apps", h.TenantApps, core.Perm("platform:app:manage"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/tenants/:id/apps", h.SetTenantApps, core.Perm("platform:app:manage"))

	r.Add(core.AudienceAdmin, http.MethodGet, "/apps/market", h.Market, core.Perm("admin:app:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/apps/:id/purchase", h.Purchase, core.Perm("admin:app:purchase"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/app-orders", h.MyOrders, core.Perm("admin:app:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/apps/installed", h.Installed, core.Perm("admin:app:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/apps/:id/install", h.Install, core.Perm("admin:app:manage"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/app-installs/:id/settings", h.UpdateSettings, core.Perm("admin:app:manage"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/app-installs/:id/cover", h.UpdateCover, core.Perm("admin:app:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/app-installs/:id/status", h.SetStatus, core.Perm("admin:app:manage"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/app-installs/:id", h.Uninstall, core.Perm("admin:app:manage"))

	r.Add(core.AudienceClient, http.MethodGet, "/site/apps", h.PublicEnabled, core.Public())
}
