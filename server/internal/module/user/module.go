package user

import (
	"context"
	"net/http"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// Module 用户端模块：收藏、反馈与埋点。
type Module struct {
	core.BaseModule
	svc     *Service
	handler *Handler
}

func NewModule(db *gorm.DB) *Module {
	svc := NewService(db)
	return &Module{svc: svc, handler: NewHandler(svc)}
}

func (m *Module) Name() string { return "user" }

// Service 返回用户端服务。
func (m *Module) Service() *Service { return m.svc }

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "user",
			Version: 1,
			Name:    "init_user_center",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Favorite{}, &Feedback{}, &Event{})
			},
		},
	}
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "admin:user:feedback:view", Name: "用户反馈", Module: "user", Type: "menu"},
		{Code: "admin:user:feedback:reply", Name: "回复用户反馈", Module: "user", Type: "button"},
	}
}

func (m *Module) Menus() []core.Menu {
	return []core.Menu{
		{
			Key:        "admin-user-feedback",
			Parent:     "admin-group-users",
			Title:      "反馈列表",
			Icon:       "ChatDotRound",
			Path:       "/user/feedback",
			Component:  "tenant/user/feedback/index",
			Permission: "admin:user:feedback:view",
			Audience:   core.AudienceAdmin,
			Sort:       40,
		},
	}
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	h := m.handler
	r.Add(core.AudienceClient, http.MethodGet, "/favorites", h.Favorites)
	r.Add(core.AudienceClient, http.MethodPost, "/favorites", h.AddFavorite)
	r.Add(core.AudienceClient, http.MethodDelete, "/favorites/:id", h.RemoveFavorite)
	r.Add(core.AudienceClient, http.MethodGet, "/feedback", h.Feedback)
	r.Add(core.AudienceClient, http.MethodPost, "/feedback", h.CreateFeedback)
	r.Add(core.AudienceClient, http.MethodPost, "/events", h.TrackEvent)

	r.Add(core.AudienceAdmin, http.MethodGet, "/user-feedbacks", h.AdminFeedbacks, core.Perm("admin:user:feedback:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/user-feedbacks/:id/reply", h.ReplyFeedback, core.Perm("admin:user:feedback:reply"))
}
