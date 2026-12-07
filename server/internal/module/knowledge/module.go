package knowledge

import (
	"context"
	"net/http"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// Module 知识库模块：文档入库、分块索引与检索。
type Module struct {
	core.BaseModule
	svc     *Service
	handler *Handler
}

func NewModule(db *gorm.DB) *Module {
	svc := NewService(db)
	return &Module{svc: svc, handler: NewHandler(svc)}
}

func (m *Module) Name() string { return "knowledge" }

// Service 返回知识库服务，供对话检索注入。
func (m *Module) Service() *Service { return m.svc }

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "knowledge",
			Version: 1,
			Name:    "init_knowledge",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Base{}, &Document{}, &Chunk{})
			},
		},
		{
			Module:  "knowledge",
			Version: 2,
			Name:    "chunk_embedding",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Chunk{})
			},
		},
		{
			Module:  "knowledge",
			Version: 3,
			Name:    "base_default",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Base{})
			},
		},
	}
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "admin:knowledge:view", Name: "知识库", Module: "knowledge", Type: "menu"},
		{Code: "admin:knowledge:manage", Name: "知识库管理", Module: "knowledge", Type: "button"},
	}
}

func (m *Module) Menus() []core.Menu {
	return []core.Menu{
		{
			Key:      "admin-group-ai-apps",
			Title:    "应用管理",
			Icon:     "MagicStick",
			Path:     "/group/ai-apps",
			Audience: core.AudienceAdmin,
			Sort:     25,
		},
		{
			Key:        "admin-knowledge",
			Parent:     "admin-group-ai-apps",
			Title:      "知识库",
			Icon:       "Collection",
			Path:       "/knowledge",
			Component:  "tenant/knowledge/index",
			Permission: "admin:knowledge:view",
			Audience:   core.AudienceAdmin,
			Sort:       20,
		},
	}
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	h := m.handler
	r.Add(core.AudienceAdmin, http.MethodGet, "/knowledge/bases", h.Bases, core.Perm("admin:knowledge:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/knowledge/bases", h.SaveBase, core.Perm("admin:knowledge:manage"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/knowledge/bases/:id", h.SaveBase, core.Perm("admin:knowledge:manage"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/knowledge/bases/:id", h.DeleteBase, core.Perm("admin:knowledge:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/knowledge/bases/:id/default", h.SetDefault, core.Perm("admin:knowledge:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/knowledge/bases/:id/documents", h.Documents, core.Perm("admin:knowledge:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/knowledge/bases/:id/documents", h.CreateDocument, core.Perm("admin:knowledge:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/knowledge/bases/:id/search", h.Search, core.Perm("admin:knowledge:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/knowledge/documents/:id/reindex", h.ReindexDocument, core.Perm("admin:knowledge:manage"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/knowledge/documents/:id", h.DeleteDocument, core.Perm("admin:knowledge:manage"))
}
