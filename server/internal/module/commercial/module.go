package commercial

import (
	"context"
	"net/http"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/app"
	"gorm.io/gorm"
)

// Module 商业授权模块：在平台总后台兑换崇胜AIGC商业授权。
type Module struct {
	core.BaseModule
	svc     *Service
	handler *Handler
}

func NewModule(db *gorm.DB, market *app.Service) *Module {
	svc := NewService(db, market)
	return &Module{svc: svc, handler: NewHandler(svc)}
}

func (m *Module) Name() string { return "commercial" }

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "commercial",
			Version: 1,
			Name:    "init_commercial_license",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&License{})
			},
		},
		{
			Module:  "commercial",
			Version: 2,
			Name:    "add_commercial_license_domain",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&License{})
			},
		},
	}
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "platform:commercial:view", Name: "商业授权", Module: "commercial", Type: "menu"},
		{Code: "platform:commercial:manage", Name: "商业授权兑换", Module: "commercial", Type: "button"},
	}
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	h := m.handler
	r.Add(core.AudiencePlatform, http.MethodGet, "/commercial/status", h.Status, core.Perm("platform:commercial:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/commercial/licenses", h.List, core.Perm("platform:commercial:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/commercial/summary", h.Summary, core.Perm("platform:commercial:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/commercial/redeem", h.Redeem, core.Perm("platform:commercial:manage"))
}
