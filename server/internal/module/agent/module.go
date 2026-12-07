package agent

import (
	"context"
	"net/http"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// Module 智能体模块：对话型智能体与可视化工作流。
type Module struct {
	core.BaseModule
	svc     *Service
	handler *Handler
}

func NewModule(db *gorm.DB) *Module {
	svc := NewService(db)
	return &Module{svc: svc, handler: NewHandler(svc)}
}

func (m *Module) Name() string { return "agent" }

// Service 返回智能体服务。
func (m *Module) Service() *Service { return m.svc }

// SetExecutor 注入执行器（依赖 AI 网关与知识库检索）。
func (m *Module) SetExecutor(exec *Executor) { m.svc.SetExecutor(exec) }

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "agent",
			Version: 1,
			Name:    "init_agent",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Agent{}, &Version{}, &Run{})
			},
		},
		{
			Module:  "agent",
			Version: 2,
			Name:    "workflow_approval",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Run{})
			},
		},
	}
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "admin:agent:view", Name: "智能体", Module: "agent", Type: "menu"},
		{Code: "admin:agent:manage", Name: "智能体管理", Module: "agent", Type: "button"},
	}
}

func (m *Module) Menus() []core.Menu {
	return []core.Menu{
		{
			Key:        "admin-agents",
			Parent:     "admin-group-ai-apps",
			Title:      "智能体",
			Icon:       "Cpu",
			Path:       "/agents",
			Component:  "tenant/agent/index",
			Permission: "admin:agent:view",
			Audience:   core.AudienceAdmin,
			Sort:       30,
		},
	}
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	h := m.handler
	r.Add(core.AudienceAdmin, http.MethodGet, "/agents", h.List, core.Perm("admin:agent:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/agents", h.Save, core.Perm("admin:agent:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/agents/:id", h.Get, core.Perm("admin:agent:view"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/agents/:id", h.Save, core.Perm("admin:agent:manage"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/agents/:id", h.Delete, core.Perm("admin:agent:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/agents/:id/publish", h.Publish, core.Perm("admin:agent:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/agents/:id/versions", h.Versions, core.Perm("admin:agent:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/agents/:id/rollback", h.Rollback, core.Perm("admin:agent:manage"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/agents/:id/run", h.Run, core.Perm("admin:agent:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/agents/:id/runs", h.Runs, core.Perm("admin:agent:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/agent-runs/:id", h.GetRun, core.Perm("admin:agent:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/agents/:id/runs/:runId/approve", h.Approve, core.Perm("admin:agent:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/agent-tools", h.Tools, core.Perm("admin:agent:view"))

	// 站点前台：仅暴露已发布智能体，运行记录按调用用户写入 AI 日志并计费。
	r.Add(core.AudienceClient, http.MethodGet, "/agents", h.ClientList)
	r.Add(core.AudienceClient, http.MethodGet, "/agents/:id", h.ClientGet)
	r.Add(core.AudienceClient, http.MethodPost, "/agents/:id/run", h.ClientRun)
}
