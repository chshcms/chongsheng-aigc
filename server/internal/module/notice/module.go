package notice

import (
	"context"
	"net/http"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// Module 站点通知模块：公告维护与 C 端阅读状态。
type Module struct {
	core.BaseModule
	svc     *Service
	handler *Handler
}

func NewModule(db *gorm.DB) *Module {
	svc := NewService(db)
	return &Module{svc: svc, handler: NewHandler(svc)}
}

func (m *Module) Name() string { return "notice" }

func (m *Module) Service() *Service { return m.svc }

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "notice",
			Version: 1,
			Name:    "init_notice",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Notice{}, &NoticeRead{})
			},
		},
		{
			Module:  "notice",
			Version: 2,
			Name:    "notice_popup",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 公告增加首页弹窗开关。
				return db.AutoMigrate(&Notice{})
			},
		},
	}
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "admin:notice:view", Name: "消息通知", Module: "notice", Type: "menu"},
		{Code: "admin:notice:manage", Name: "公告管理", Module: "notice", Type: "button"},
	}
}

func (m *Module) Menus() []core.Menu {
	return []core.Menu{
		{
			Key:        "admin-notices",
			Parent:     "admin-group-site",
			Title:      "消息通知",
			Icon:       "Bell",
			Path:       "/notices",
			Component:  "tenant/notice/index",
			Permission: "admin:notice:view",
			Audience:   core.AudienceAdmin,
			Sort:       30,
		},
	}
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	h := m.handler
	r.Add(core.AudienceAdmin, http.MethodGet, "/notices", h.List, core.Perm("admin:notice:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/notices", h.Save, core.Perm("admin:notice:manage"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/notices/:id", h.Save, core.Perm("admin:notice:manage"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/notices/:id", h.Delete, core.Perm("admin:notice:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/notices/:id/publish", h.Publish, core.Perm("admin:notice:manage"))

	r.Add(core.AudienceClient, http.MethodGet, "/notices", h.ClientList)
	r.Add(core.AudienceClient, http.MethodGet, "/notices/unread", h.ClientUnread)
	r.Add(core.AudienceClient, http.MethodGet, "/notices/popup", h.ClientPopup, core.Public())
	r.Add(core.AudienceClient, http.MethodPost, "/notices/read-all", h.ClientReadAll)
	r.Add(core.AudienceClient, http.MethodPost, "/notices/:id/read", h.ClientRead)
}
