package decoration

import (
	"context"
	"net/http"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
	"gorm.io/gorm"
)

// Module 页面装修模块：物料草稿、发布版本与前台渲染数据。
type Module struct {
	core.BaseModule
	svc     *Service
	handler *Handler
}

func NewModule(db *gorm.DB) *Module {
	svc := NewService(db)
	return &Module{svc: svc, handler: NewHandler(svc)}
}

// SetStorage 注入对象存储，供模版封面上传使用。
func (m *Module) SetStorage(st storage.Storage) { m.svc.SetStorage(st) }

// SetSiteAccess 注入站点域名与小程序码能力，供页面扫码入口使用。
func (m *Module) SetSiteAccess(p SiteAccessProvider) { m.svc.SetSiteAccess(p) }

func (m *Module) Name() string { return "decoration" }

func (m *Module) Service() *Service { return m.svc }

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "decoration",
			Version: 1,
			Name:    "init_decoration",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Page{}, &Version{})
			},
		},
		{
			Module:  "decoration",
			Version: 2,
			Name:    "decoration_gray_release",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Page{}, &Version{})
			},
		},
		{
			Module:  "decoration",
			Version: 3,
			Name:    "platform_templates",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&PlatformTemplate{})
			},
		},
		{
			Module:  "decoration",
			Version: 4,
			Name:    "template_cover",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&PlatformTemplate{})
			},
		},
		{
			Module:  "decoration",
			Version: 5,
			Name:    "template_terminal",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&PlatformTemplate{})
			},
		},
		{
			Module:  "decoration",
			Version: 6,
			Name:    "template_style",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&PlatformTemplate{})
			},
		},
		{
			Module:  "decoration",
			Version: 7,
			Name:    "tenant_templates",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&PlatformTemplate{})
			},
		},
		{
			Module:  "decoration",
			Version: 8,
			Name:    "page_style",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Page{})
			},
		},
		{
			Module:  "decoration",
			Version: 9,
			Name:    "tenant_default_template",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&TenantDefaultTemplate{})
			},
		},
		{
			Module:  "decoration",
			Version: 10,
			Name:    "page_terminal",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Page{})
			},
		},
		{
			Module:  "decoration",
			Version: 11,
			Name:    "page_home_flag",
			Up: func(ctx context.Context, db *gorm.DB) error {
				if err := db.AutoMigrate(&Page{}); err != nil {
					return err
				}
				// 历史首页按 page_key=home 回填为当前首页；迁移在无租户上下文时执行，使用原生 SQL。
				return db.Exec("UPDATE deco_page SET is_home = ? WHERE page_key = ?", true, "home").Error
			},
		},
		{
			Module:  "decoration",
			Version: 12,
			Name:    "restore_home_swap",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return restoreHomeSwap(db)
			},
		},
		{
			Module:  "decoration",
			Version: 13,
			Name:    "global_component",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&GlobalComponent{})
			},
		},
		{
			Module:  "decoration",
			Version: 14,
			Name:    "seed_default_templates",
			Up:      seedDefaultTemplates,
		},
		{
			Module:  "decoration",
			Version: 15,
			Name:    "seed_tenant_default_selections",
			Up: func(_ context.Context, db *gorm.DB) error {
				return seedTenantDefaultSelections(db)
			},
		},
	}
}

// restoreHomeSwap 修复历史「设为首页」交换 page_key 造成的数据错位：
// 标题为“首页”但标识不是 home 的页面，其 home 标识曾被自定义页占用，此处交换回原标识。
func restoreHomeSwap(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	type item struct {
		ID       string
		Key      string
		Terminal string
	}
	rows, err := sqlDB.Query("SELECT id, page_key, terminal FROM deco_page WHERE title = ? AND page_key <> ?", "首页", "home")
	if err != nil {
		return err
	}
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.ID, &it.Key, &it.Terminal); err != nil {
			_ = rows.Close()
			return err
		}
		items = append(items, it)
	}
	_ = rows.Close()
	for _, it := range items {
		var homeID, homeTitle string
		if err := sqlDB.QueryRow("SELECT id, title FROM deco_page WHERE page_key = ? AND terminal = ?", "home", it.Terminal).
			Scan(&homeID, &homeTitle); err != nil {
			continue
		}
		if homeTitle == "首页" {
			continue
		}
		tmp := "__home_tmp_" + it.ID
		if _, err := sqlDB.Exec("UPDATE deco_page SET page_key = ? WHERE id = ?", tmp, homeID); err != nil {
			return err
		}
		if _, err := sqlDB.Exec("UPDATE deco_page SET page_key = ? WHERE id = ?", "home", it.ID); err != nil {
			return err
		}
		if _, err := sqlDB.Exec("UPDATE deco_page SET page_key = ? WHERE id = ?", it.Key, homeID); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "platform:template:view", Name: "平台模版管理", Module: "decoration", Type: "menu"},
		{Code: "platform:template:manage", Name: "维护平台模版", Module: "decoration", Type: "button"},
		{Code: "platform:decoration:view", Name: "平台页面装修", Module: "decoration", Type: "menu"},
		{Code: "platform:decoration:manage", Name: "平台装修编辑", Module: "decoration", Type: "button"},
		{Code: "admin:decoration:view", Name: "页面装修", Module: "decoration", Type: "menu"},
		{Code: "admin:decoration:manage", Name: "装修编辑", Module: "decoration", Type: "button"},
	}
}

func (m *Module) Menus() []core.Menu {
	return []core.Menu{
		{
			Key:        "platform-templates",
			Title:      "模版管理",
			Icon:       "Files",
			Path:       "/templates",
			Component:  "platform/template/index",
			Permission: "platform:template:view",
			Audience:   core.AudiencePlatform,
			Sort:       5,
		},
		{
			Key:        "admin-decoration-templates",
			Parent:     "admin-group-decoration",
			Title:      "模版列表",
			Icon:       "Files",
			Path:       "/decoration/templates",
			Component:  "tenant/decoration/template/index",
			Permission: "admin:decoration:view",
			Audience:   core.AudienceAdmin,
			Sort:       10,
		},
		{
			Key:        "admin-decoration",
			Parent:     "admin-group-decoration",
			Title:      "页面列表",
			Icon:       "Brush",
			Path:       "/decoration",
			Component:  "tenant/decoration/pages/index",
			Permission: "admin:decoration:view",
			Audience:   core.AudienceAdmin,
			Sort:       20,
		},
	}
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	h := m.handler
	// 租户后台完整页面装修
	r.Add(core.AudienceAdmin, http.MethodGet, "/decoration/pages", h.List, core.Perm("admin:decoration:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/decoration/global", h.GetGlobal, core.Perm("admin:decoration:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/decoration/global", h.SaveGlobal, core.Perm("admin:decoration:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/decoration/pages", h.Create, core.Perm("admin:decoration:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/decoration/pages/:id", h.Get, core.Perm("admin:decoration:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/decoration/pages/:id", h.Save, core.Perm("admin:decoration:manage"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/decoration/pages/:id", h.Delete, core.Perm("admin:decoration:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/decoration/pages/:id/preview", h.Preview, core.Perm("admin:decoration:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/decoration/pages/:id/publish", h.Publish, core.Perm("admin:decoration:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/decoration/pages/:id/versions", h.Versions, core.Perm("admin:decoration:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/decoration/pages/:id/rollback", h.Rollback, core.Perm("admin:decoration:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/decoration/pages/:id/duplicate", h.Duplicate, core.Perm("admin:decoration:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/decoration/pages/:id/home", h.SetHome, core.Perm("admin:decoration:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/decoration/templates", h.ListTenantTemplates, core.Perm("admin:decoration:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/decoration/templates/assets", h.UploadTemplateAsset, core.Perm("admin:decoration:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/decoration/templates/default/:id", h.SetTenantDefaultTemplate, core.Perm("admin:decoration:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/decoration/page-access", h.PageAccessList, core.Perm("admin:decoration:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/decoration/page-access/miniapp", h.PageMiniAppCode, core.Perm("admin:decoration:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/decoration/qrcode", h.QRCode, core.Perm("admin:decoration:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/site/assets", h.UploadSiteImage, core.Perm("admin:site:update"))

	// 平台级页面装修（tenant_id 为空，维护默认/全局页面）
	r.Add(core.AudiencePlatform, http.MethodGet, "/decoration/pages", h.List, core.Perm("platform:decoration:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/decoration/global", h.GetGlobal, core.Perm("platform:decoration:view"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/decoration/global", h.SaveGlobal, core.Perm("platform:decoration:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/decoration/pages", h.Create, core.Perm("platform:decoration:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/decoration/pages/:id", h.Get, core.Perm("platform:decoration:view"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/decoration/pages/:id", h.Save, core.Perm("platform:decoration:manage"))
	r.Add(core.AudiencePlatform, http.MethodDelete, "/decoration/pages/:id", h.Delete, core.Perm("platform:decoration:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/decoration/pages/:id/preview", h.Preview, core.Perm("platform:decoration:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/decoration/pages/:id/publish", h.Publish, core.Perm("platform:decoration:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/decoration/pages/:id/versions", h.Versions, core.Perm("platform:decoration:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/decoration/pages/:id/rollback", h.Rollback, core.Perm("platform:decoration:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/decoration/pages/:id/duplicate", h.Duplicate, core.Perm("platform:decoration:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/decoration/pages/:id/home", h.SetHome, core.Perm("platform:decoration:manage"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/decoration/page-access", h.PageAccessList, core.Perm("platform:decoration:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/decoration/page-access/miniapp", h.PageMiniAppCode, core.Perm("platform:decoration:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/decoration/qrcode", h.QRCode, core.Perm("platform:decoration:view"))

	r.Add(core.AudiencePlatform, http.MethodGet, "/templates", h.ListTemplates, core.Perm("platform:template:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/templates/:id", h.GetTemplate, core.Perm("platform:template:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/templates", h.CreateTemplate, core.Perm("platform:template:manage"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/templates/assets", h.UploadTemplateAsset, core.Perm("platform:template:manage"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/templates/:id", h.SaveTemplate, core.Perm("platform:template:manage"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/templates/:id/status", h.SetTemplateStatus, core.Perm("platform:template:manage"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/templates/:id/blocks", h.SetTemplateBlocks, core.Perm("platform:template:manage"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/templates/:id/design", h.SaveTemplateDesign, core.Perm("platform:template:manage"))
	r.Add(core.AudiencePlatform, http.MethodDelete, "/templates/:id", h.DeleteTemplate, core.Perm("platform:template:manage"))

	r.Add(core.AudienceClient, http.MethodGet, "/site/pages", h.PublicMenu, core.Public())
	// C 端用户头像上传，复用站点图片存储。
	r.Add(core.AudienceClient, http.MethodPost, "/site/avatar", h.UploadSiteImage)
	r.Add(core.AudienceClient, http.MethodGet, "/site/pages/:key", h.PublicPage, core.Public())
	r.Add(core.AudienceClient, http.MethodGet, "/site/tabbar", h.PublicTabbar, core.Public())
}
