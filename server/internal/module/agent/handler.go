package agent

import (
	"strconv"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// Handler 智能体 HTTP 入口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) List(c *gin.Context) {
	list, err := h.svc.List(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) Get(c *gin.Context) {
	view, err := h.svc.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

type agentRequest struct {
	Name             string   `json:"name" binding:"required"`
	Description      string   `json:"description"`
	Kind             string   `json:"kind"`
	ProviderKey      string   `json:"providerKey"`
	Model            string   `json:"model"`
	Temperature      float64  `json:"temperature"`
	MaxTokens        int      `json:"maxTokens"`
	SystemPrompt     string   `json:"systemPrompt"`
	KnowledgeBaseIDs []string `json:"knowledgeBaseIds"`
	GraphJSON        string   `json:"graphJson"`
}

func (h *Handler) Save(c *gin.Context) {
	var req agentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.Save(c.Request.Context(), c.Param("id"), Input{
		Name:             req.Name,
		Description:      req.Description,
		Kind:             req.Kind,
		ProviderKey:      req.ProviderKey,
		Model:            req.Model,
		Temperature:      req.Temperature,
		MaxTokens:        req.MaxTokens,
		SystemPrompt:     req.SystemPrompt,
		KnowledgeBaseIDs: req.KnowledgeBaseIDs,
		GraphJSON:        req.GraphJSON,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) Publish(c *gin.Context) {
	view, err := h.svc.Publish(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) Versions(c *gin.Context) {
	list, err := h.svc.Versions(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) Rollback(c *gin.Context) {
	var req struct {
		Version int `json:"version" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请选择回滚版本"))
		return
	}
	view, err := h.svc.Rollback(c.Request.Context(), c.Param("id"), req.Version)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) Run(c *gin.Context) {
	var req struct {
		Input string `json:"input" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请输入运行内容"))
		return
	}
	auth := core.AuthFrom(c.Request.Context())
	row, err := h.svc.Run(c.Request.Context(), c.Param("id"), req.Input, agentUserType(auth), agentUserID(auth))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, runView{Run: row, Steps: StepsOf(row)})
}

func (h *Handler) Runs(c *gin.Context) {
	limit := 20
	if raw := c.Query("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	list, err := h.svc.Runs(c.Request.Context(), c.Param("id"), limit)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) GetRun(c *gin.Context) {
	row, err := h.svc.GetRun(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, runView{Run: row, Steps: StepsOf(row)})
}

func (h *Handler) Approve(c *gin.Context) {
	var req struct {
		Approved bool   `json:"approved"`
		Comment  string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	auth := core.AuthFrom(c.Request.Context())
	row, err := h.svc.Approve(c.Request.Context(), c.Param("id"), c.Param("runId"),
		req.Approved, req.Comment, agentUserType(auth), agentUserID(auth))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, runView{Run: row, Steps: StepsOf(row)})
}

func (h *Handler) Tools(c *gin.Context) {
	core.OK(c, h.svc.Tools())
}

// ClientList 站点前台：已发布智能体列表。
func (h *Handler) ClientList(c *gin.Context) {
	list, err := h.svc.ListPublished(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// ClientGet 站点前台：已发布智能体详情。
func (h *Handler) ClientGet(c *gin.Context) {
	view, err := h.svc.GetPublished(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// ClientRun 站点前台：运行已发布智能体。
func (h *Handler) ClientRun(c *gin.Context) {
	var req struct {
		Input string `json:"input" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请输入运行内容"))
		return
	}
	auth := core.AuthFrom(c.Request.Context())
	row, err := h.svc.RunPublished(c.Request.Context(), c.Param("id"), req.Input, agentUserType(auth), agentUserID(auth))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, runView{Run: row, Steps: StepsOf(row)})
}

// runView 在运行记录上附加解析后的轨迹。
type runView struct {
	*Run
	Steps []Step `json:"steps"`
}

func agentUserType(auth *core.AuthContext) string {
	if auth == nil {
		return "member"
	}
	switch auth.SubjectType {
	case core.SubjectEndUser:
		return "end_user"
	case core.SubjectMember:
		return "member"
	default:
		return string(auth.SubjectType)
	}
}

func agentUserID(auth *core.AuthContext) string {
	if auth == nil {
		return "agent"
	}
	if auth.SubjectID != "" {
		return auth.SubjectID
	}
	return auth.AccountID
}
