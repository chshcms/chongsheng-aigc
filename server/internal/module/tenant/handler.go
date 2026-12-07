package tenant

import (
	"context"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// Impersonator 代管登录：平台管理员以租户管理员身份进入租户后台。
type Impersonator interface {
	Impersonate(ctx context.Context, tc *core.TenantContext, actorID string) (any, error)
}

type Handler struct {
	svc          *Service
	impersonator Impersonator
	selfRegister bool
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) SetImpersonator(imp Impersonator) { h.impersonator = imp }

// SetSelfRegister 配置是否允许自助注册。
func (h *Handler) SetSelfRegister(enabled bool) { h.selfRegister = enabled }

type createRequest struct {
	Code          string   `json:"code" binding:"required,max=32"`
	Name          string   `json:"name" binding:"required,max=64"`
	IsolationMode string   `json:"isolationMode"`
	AIMode        string   `json:"aiMode" binding:"required"`
	ContactName   string   `json:"contactName"`
	ContactPhone  string   `json:"contactPhone"`
	AdminPhone    string   `json:"adminPhone" binding:"required,max=32"`
	AdminEmail    string   `json:"adminEmail"`
	AdminPassword string   `json:"adminPassword" binding:"required,min=6,max=64"`
	ExpireAt      string   `json:"expireAt"`
	AppIDs        []string `json:"appIds"`
}

// parseOptionalTime 解析 RFC3339 时间，空值返回 nil。
func parseOptionalTime(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, core.BadRequest("时间格式需为 RFC3339")
	}
	return &parsed, nil
}

func (h *Handler) List(c *gin.Context) {
	var req struct {
		Page     int    `form:"page"`
		PageSize int    `form:"pageSize"`
		Status   string `form:"status"`
		Keyword  string `form:"keyword"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := Query{
		PageQuery: core.PageQuery{Page: req.Page, PageSize: req.PageSize},
		Status:    req.Status,
		Keyword:   req.Keyword,
	}
	list, total, err := h.svc.List(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

func (h *Handler) Create(c *gin.Context) {
	var req createRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	expireAt, err := parseOptionalTime(req.ExpireAt)
	if err != nil {
		core.Fail(c, err)
		return
	}
	t, err := h.svc.Create(c.Request.Context(), CreateInput{
		Code:          req.Code,
		Name:          req.Name,
		IsolationMode: req.IsolationMode,
		AIMode:        req.AIMode,
		ContactName:   req.ContactName,
		ContactPhone:  req.ContactPhone,
		AdminPhone:    req.AdminPhone,
		AdminEmail:    req.AdminEmail,
		AdminPassword: req.AdminPassword,
		ExpireAt:      expireAt,
		AppIDs:        req.AppIDs,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, t)
}

func (h *Handler) Get(c *gin.Context) {
	t, err := h.svc.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, t)
}

func (h *Handler) Suspend(c *gin.Context) {
	if err := h.svc.Suspend(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// Delete 删除站点（仅停用状态可删除）。
func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) Resume(c *gin.Context) {
	if err := h.svc.Resume(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// Renew 站点续期。
func (h *Handler) Renew(c *gin.Context) {
	var req struct {
		ExpireAt string `json:"expireAt" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请填写新的到期时间"))
		return
	}
	expireAt, err := parseOptionalTime(req.ExpireAt)
	if err != nil || expireAt == nil {
		core.Fail(c, core.BadRequest("到期时间格式不正确"))
		return
	}
	if err := h.svc.Renew(c.Request.Context(), c.Param("id"), *expireAt); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// GetSettings 读取平台租户设置。
func (h *Handler) GetSettings(c *gin.Context) {
	settings, err := h.svc.Settings(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, settings)
}

// SaveSettings 保存平台租户设置。
func (h *Handler) SaveSettings(c *gin.Context) {
	var req struct {
		GraceDays       int    `json:"graceDays"`
		ResolveMode     string `json:"resolveMode"`
		WildcardDomain  string `json:"wildcardDomain"`
		SupportWechatQR string `json:"supportWechatQr"`
		SupportPhone    string `json:"supportPhone"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	settings, err := h.svc.SaveSettings(c.Request.Context(), SettingsInput{
		GraceDays:       req.GraceDays,
		ResolveMode:     req.ResolveMode,
		WildcardDomain:  req.WildcardDomain,
		SupportWechatQR: req.SupportWechatQR,
		SupportPhone:    req.SupportPhone,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, settings)
}

// Support 站点续期信息：租户到期状态与平台客服联系方式。
func (h *Handler) Support(c *gin.Context) {
	tc := core.TenantFrom(c.Request.Context())
	if tc == nil || tc.ID == "" {
		core.Fail(c, core.TenantRequired())
		return
	}
	t, err := h.svc.Get(c.Request.Context(), tc.ID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	settings, err := h.svc.Settings(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, map[string]any{
		"expireAt":        t.ExpireAt,
		"expireState":     t.ExpireState,
		"graceUntil":      t.GraceUntil,
		"supportWechatQr": settings.SupportWechatQR,
		"supportPhone":    settings.SupportPhone,
	})
}

// PublicSupport 过期页公开信息：租户过期后后台接口会被拦截，按编码读取到期时间与客服联系方式。
func (h *Handler) PublicSupport(c *gin.Context) {
	info, err := h.svc.SupportByCode(c.Request.Context(), c.Query("code"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, info)
}

// Register 自助注册：创建 shared 模式租户并初始化管理员。
func (h *Handler) Register(c *gin.Context) {
	if !h.selfRegister {
		core.Fail(c, core.Forbidden("自助注册已关闭，请联系平台开通"))
		return
	}
	var req struct {
		Code          string `json:"code" binding:"required,max=32"`
		Name          string `json:"name" binding:"required,max=64"`
		AdminPhone    string `json:"adminPhone" binding:"required"`
		AdminPassword string `json:"adminPassword" binding:"required,min=6,max=64"`
		ContactName   string `json:"contactName"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	t, err := h.svc.Create(c.Request.Context(), CreateInput{
		Code:          req.Code,
		Name:          req.Name,
		IsolationMode: ModeShared,
		AIMode:        AIModePlatform,
		AdminPhone:    req.AdminPhone,
		AdminPassword: req.AdminPassword,
		ContactName:   req.ContactName,
		ContactPhone:  req.AdminPhone,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, map[string]any{"tenantId": t.ID, "code": t.Code, "name": t.Name})
}

func (h *Handler) Impersonate(c *gin.Context) {
	if h.impersonator == nil {
		core.Fail(c, core.Internal(context.Canceled))
		return
	}
	auth := core.AuthFrom(c.Request.Context())
	tc, err := h.svc.Context(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	result, err := h.impersonator.Impersonate(c.Request.Context(), tc, auth.SubjectID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, result)
}
