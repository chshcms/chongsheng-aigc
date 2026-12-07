package plugin

import (
	"context"
	"net/http"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
	"github.com/chongsheng-aigc/server/internal/module/app"
	"github.com/chongsheng-aigc/server/internal/module/billing"
	"gorm.io/gorm"
)

// Module 插件宿主模块：实例生命周期、路由代理、Host API 与调用额度。
type Module struct {
	core.BaseModule
	host    *Host
	handler *Handler
}

func NewModule(db *gorm.DB, appSvc *app.Service, st storage.Storage, billingSvc *billing.Service) *Module {
	host := NewHost()
	return &Module{host: host, handler: NewHandler(appSvc, host, st, billingSvc)}
}

func (m *Module) Name() string { return "plugin" }

func (m *Module) Host() *Host { return m.host }

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "plugin",
			Version: 1,
			Name:    "init_plugin_host",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Quota{})
			},
		},
		{
			Module:  "plugin",
			Version: 2,
			Name:    "plugin_files",
			Up: func(ctx context.Context, db *gorm.DB) error {
				if err := db.AutoMigrate(&File{}); err != nil {
					return err
				}
				return database.CreateIndexIfNotExists(db, "plugin_file", "idx_plugin_file_tenant_app", "tenant_id, app_code", false)
			},
		},
	}
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "platform:plugin:view", Name: "插件实例", Module: "plugin", Type: "menu"},
		{Code: "platform:plugin:manage", Name: "插件实例管理", Module: "plugin", Type: "button"},
	}
}

func (m *Module) Menus() []core.Menu {
	return []core.Menu{
		{
			Key:        "platform-plugin-instances",
			Parent:     "platform-group-apps",
			Title:      "插件实例",
			Icon:       "Connection",
			Path:       "/plugins",
			Component:  "platform/plugin/index",
			Permission: "platform:plugin:view",
			Audience:   core.AudiencePlatform,
			Sort:       1,
		},
	}
}

func (m *Module) Start(context.Context) error {
	return nil
}

func (m *Module) Stop(context.Context) error {
	m.host.StopAll()
	return nil
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	h := m.handler
	// 插件后端代理与 Host API：由插件令牌 / 租户上下文鉴权，匿名可用；
	// 可选鉴权用于把已登录用户身份（X-CS-User-*）透传给插件。
	r.Add(core.AudienceClient, http.MethodPost, "/plugins/:code/proxy/*path", h.Proxy, core.Public(), core.Optional())
	r.Add(core.AudienceClient, http.MethodGet, "/plugins/:code/proxy/*path", h.Proxy, core.Public(), core.Optional())
	r.Add(core.AudienceClient, http.MethodPut, "/plugins/:code/proxy/*path", h.Proxy, core.Public(), core.Optional())
	r.Add(core.AudienceClient, http.MethodPatch, "/plugins/:code/proxy/*path", h.Proxy, core.Public(), core.Optional())
	r.Add(core.AudienceClient, http.MethodDelete, "/plugins/:code/proxy/*path", h.Proxy, core.Public(), core.Optional())
	r.Add(core.AudienceClient, http.MethodGet, "/plugins/:code/context", h.Context, core.Public(), core.Optional())
	r.Add(core.AudienceClient, http.MethodPost, "/plugins/:code/quota/consume", h.Consume, core.Public(), core.Optional())

	// 通用插件代理：租户后台页面使用 member token 访问代理，允许任意已登录主体；
	// 未登录也放行，由插件令牌 / 租户上下文完成实际鉴权。
	r.Add(core.AudienceAny, http.MethodPost, "/plugins/:code/proxy/*path", h.Proxy, core.Public(), core.Optional())
	r.Add(core.AudienceAny, http.MethodGet, "/plugins/:code/proxy/*path", h.Proxy, core.Public(), core.Optional())
	r.Add(core.AudienceAny, http.MethodPut, "/plugins/:code/proxy/*path", h.Proxy, core.Public(), core.Optional())
	r.Add(core.AudienceAny, http.MethodPatch, "/plugins/:code/proxy/*path", h.Proxy, core.Public(), core.Optional())
	r.Add(core.AudienceAny, http.MethodDelete, "/plugins/:code/proxy/*path", h.Proxy, core.Public(), core.Optional())
	r.Add(core.AudienceAny, http.MethodGet, "/plugins/:code/context", h.Context, core.Public(), core.Optional())
	r.Add(core.AudienceAny, http.MethodPost, "/plugins/:code/quota/consume", h.Consume, core.Public(), core.Optional())

	// 插件文件能力：需登录主体，不接受匿名访问。
	r.Add(core.AudienceAny, http.MethodPost, "/plugins/:code/files", h.UploadFile)
	r.Add(core.AudienceAny, http.MethodGet, "/plugins/:code/files", h.ListFiles)
	r.Add(core.AudienceAny, http.MethodDelete, "/plugins/:code/files/:id", h.DeleteFile)

	// 插件计费 Host API：需登录主体，扣减当前用户 C 端钱包。
	r.Add(core.AudienceAny, http.MethodGet, "/plugins/:code/billing/wallet", h.BillingWallet)
	r.Add(core.AudienceAny, http.MethodPost, "/plugins/:code/billing/charge", h.BillingCharge)
	r.Add(core.AudienceAny, http.MethodGet, "/plugins/:code/billing/ledger", h.BillingLedger)

	r.Add(core.AudiencePlatform, http.MethodGet, "/plugins/instances", h.Instances, core.Perm("platform:plugin:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/plugins/:code/logs", h.Logs, core.Perm("platform:plugin:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/plugins/:code/instance", h.Instance, core.Perm("platform:plugin:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/plugins/:code/restart", h.Restart, core.Perm("platform:plugin:manage"))
}
