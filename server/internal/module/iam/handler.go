package iam

import (
	"sort"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"github.com/chongsheng-aigc/server/internal/middleware"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	svc   *Service
	menus *MenuCatalog
}

func NewHandler(svc *Service, menus *MenuCatalog) *Handler {
	return &Handler{svc: svc, menus: menus}
}

type loginRequest struct {
	Identifier string `json:"identifier" binding:"required"`
	Password   string `json:"password" binding:"required,min=6,max=64"`
}

func (h *Handler) login(c *gin.Context, platform bool) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("账号或密码格式错误"))
		return
	}
	in := LoginInput{
		Identifier: strings.TrimSpace(req.Identifier),
		Password:   req.Password,
		IP:         c.ClientIP(),
		UA:         c.Request.UserAgent(),
	}
	var (
		result *LoginResult
		err    error
	)
	if platform {
		result, err = h.svc.LoginPlatform(c.Request.Context(), in)
	} else {
		result, err = h.svc.LoginAdmin(c.Request.Context(), in)
	}
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, result)
}

func (h *Handler) LoginPlatform(c *gin.Context) { h.login(c, true) }
func (h *Handler) LoginAdmin(c *gin.Context)    { h.login(c, false) }

func (h *Handler) Profile(c *gin.Context) {
	auth := core.AuthFrom(c.Request.Context())
	if auth == nil {
		core.Fail(c, core.Unauthorized("未登录"))
		return
	}
	perms := make([]string, 0, len(auth.Permissions))
	for code := range auth.Permissions {
		perms = append(perms, code)
	}
	sort.Strings(perms)
	tc := core.TenantFrom(c.Request.Context())
	var tenant *TenantInfo
	if tc != nil && auth.TenantID != "" {
		tenant = &TenantInfo{ID: tc.ID, Code: tc.Code, Name: tc.Name, AIMode: tc.AIMode}
	}
	core.OK(c, map[string]any{
		"user": UserInfo{
			ID:          auth.SubjectID,
			Name:        auth.Name,
			Avatar:      auth.Avatar,
			Roles:       auth.Roles,
			Permissions: perms,
		},
		"tenant": tenant,
	})
}

func (h *Handler) Menus(c *gin.Context) {
	auth := core.AuthFrom(c.Request.Context())
	audience := core.Audience(c.GetHeader("X-Client"))
	if audience != core.AudiencePlatform {
		audience = core.AudienceAdmin
	}
	list := h.menus.Menus(audience, auth)
	if audience == core.AudienceAdmin && auth != nil && auth.TenantID != "" {
		var mode string
		if err := h.svc.db.Table("tenant").Select("ai_mode").Where("id = ?", auth.TenantID).Scan(&mode).Error; err == nil && mode == tenant.AIModeBYOK {
			// BYOK 租户的模型价格直接在模型管理中维护，不展示财务的价目配置。
			list = dropMenu(list, "admin-billing-price")
		}
	}
	core.OK(c, list)
}

// dropMenu 递归移除指定菜单项，用于按租户能力裁剪导航。
func dropMenu(list []core.Menu, key string) []core.Menu {
	out := make([]core.Menu, 0, len(list))
	for _, menu := range list {
		if menu.Key == key {
			continue
		}
		if len(menu.Children) > 0 {
			menu.Children = dropMenu(menu.Children, key)
		}
		out = append(out, menu)
	}
	return out
}

func (h *Handler) ChangePassword(c *gin.Context) {
	auth := core.AuthFrom(c.Request.Context())
	if auth == nil {
		core.Fail(c, core.Unauthorized("未登录"))
		return
	}
	var req struct {
		OldPassword string `json:"oldPassword" binding:"required"`
		NewPassword string `json:"newPassword" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数不合法"))
		return
	}
	if auth.SubjectType == core.SubjectPlatform {
		if err := h.svc.ChangePlatformPassword(c.Request.Context(), auth.SubjectID, req.OldPassword, req.NewPassword); err != nil {
			core.Fail(c, err)
			return
		}
		core.OK(c, nil)
		return
	}
	if err := h.svc.ChangeOwnPassword(c.Request.Context(), auth.SubjectID, req.OldPassword, req.NewPassword); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) Logout(c *gin.Context) {
	h.svc.Logout(c.Request.Context(), core.AuthFrom(c.Request.Context()))
	core.OK(c, nil)
}

func (h *Handler) Refresh(c *gin.Context) {
	var req struct {
		RefreshToken string `json:"refreshToken" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("缺少刷新令牌"))
		return
	}
	result, err := h.svc.Refresh(c.Request.Context(), req.RefreshToken)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, result)
}

func (h *Handler) routeOptions(c cache.Cache, login bool) []core.RouteOption {
	if login {
		return []core.RouteOption{
			core.Public(),
			core.Use(middleware.RateLimit(c, 10, time.Minute)),
		}
	}
	return nil
}
