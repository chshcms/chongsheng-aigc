package iam

import (
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

type clientRegisterRequest struct {
	Phone      string `json:"phone"`
	Email      string `json:"email"`
	Password   string `json:"password"`
	Nickname   string `json:"nickname"`
	Code       string `json:"code"`
	InviteCode string `json:"inviteCode"`
}

type clientLoginRequest struct {
	Identifier string `json:"identifier"`
	Account    string `json:"account"`
	Phone      string `json:"phone"`
	Password   string `json:"password"`
}

func (r clientLoginRequest) identifier() string {
	for _, v := range []string{r.Identifier, r.Account, r.Phone} {
		if v != "" {
			return v
		}
	}
	return ""
}

// ClientRegister 站点 C 端注册。
func (h *Handler) ClientRegister(c *gin.Context) {
	var req clientRegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	result, err := h.svc.RegisterEndUser(c.Request.Context(), EndUserRegisterInput{
		Phone: req.Phone, Email: req.Email, Password: req.Password, Nickname: req.Nickname,
		Code: req.Code, InviteCode: req.InviteCode,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, result)
}

type clientVerifyCodeRequest struct {
	Account string `json:"account"`
	Phone   string `json:"phone"`
	Email   string `json:"email"`
}

// ClientSendVerifyCode 发送注册验证码（短信 / 邮箱）。
func (h *Handler) ClientSendVerifyCode(c *gin.Context) {
	var req clientVerifyCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	account := firstNonEmptyText(req.Account, req.Phone, req.Email)
	view, err := h.svc.SendRegisterVerifyCode(c.Request.Context(), account)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func firstNonEmptyText(values ...string) string {
	for _, value := range values {
		if v := strings.TrimSpace(value); v != "" {
			return v
		}
	}
	return ""
}

// ClientSendResetCode 发送找回密码验证码（短信 / 邮箱）。
func (h *Handler) ClientSendResetCode(c *gin.Context) {
	var req clientVerifyCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	account := firstNonEmptyText(req.Account, req.Phone, req.Email)
	view, err := h.svc.SendResetVerifyCode(c.Request.Context(), account)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// ClientResetPassword 通过验证码重置登录密码。
func (h *Handler) ClientResetPassword(c *gin.Context) {
	var req struct {
		Account  string `json:"account"`
		Phone    string `json:"phone"`
		Email    string `json:"email"`
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	account := firstNonEmptyText(req.Account, req.Phone, req.Email)
	err := h.svc.ResetEndUserPasswordByCode(c.Request.Context(), EndUserResetInput{
		Account: account, Code: req.Code, Password: req.Password,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"ok": true})
}

// ClientLogin 站点 C 端登录。
func (h *Handler) ClientLogin(c *gin.Context) {
	var req clientLoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	result, err := h.svc.LoginEndUser(c.Request.Context(), LoginInput{
		Identifier: req.identifier(),
		Password:   req.Password,
		IP:         c.ClientIP(),
		UA:         c.GetHeader("User-Agent"),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, result)
}

// ClientWxPhoneLogin 小程序手机号快捷登录。
func (h *Handler) ClientWxPhoneLogin(c *gin.Context) {
	var req struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	result, err := h.svc.LoginEndUserByWxPhone(c.Request.Context(), req.Code, LoginInput{
		IP: c.ClientIP(),
		UA: c.GetHeader("User-Agent"),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, result)
}

// ClientInviteSummary 当前用户的邀请码与邀请统计。
func (h *Handler) ClientInviteSummary(c *gin.Context) {
	view, err := h.svc.InviteSummary(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// ClientProfile 当前 C 端用户资料。
func (h *Handler) ClientProfile(c *gin.Context) {
	view, err := h.svc.EndUserProfile(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// ClientUpdateProfile 当前 C 端用户修改昵称与头像。
func (h *Handler) ClientUpdateProfile(c *gin.Context) {
	var req struct {
		Nickname string `json:"nickname"`
		Avatar   string `json:"avatar"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.UpdateEndUserProfile(c.Request.Context(), EndUserProfileInput{Nickname: req.Nickname, Avatar: req.Avatar})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// ClientWatermark 当前用户的水印偏好与可操作性。
func (h *Handler) ClientWatermark(c *gin.Context) {
	view, err := h.svc.ClientWatermark(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// ClientUpdateWatermark 会员手动开启/关闭显示水印。
func (h *Handler) ClientUpdateWatermark(c *gin.Context) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	view, err := h.svc.UpdateClientWatermark(c.Request.Context(), req.Enabled)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// ClientChangePassword 当前 C 端用户修改密码。
func (h *Handler) ClientChangePassword(c *gin.Context) {
	var req struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if err := h.svc.ChangeEndUserPassword(c.Request.Context(), req.OldPassword, req.NewPassword); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"ok": true})
}

// ListEndUsers 站点运营端 C 端用户列表。
func (h *Handler) ListEndUsers(c *gin.Context) {
	var req struct {
		Page        int    `form:"page"`
		PageSize    int    `form:"pageSize"`
		Keyword     string `form:"keyword"`
		Status      string `form:"status"`
		PlanCode    string `form:"planCode"`
		CreatedFrom string `form:"createdFrom"`
		CreatedTo   string `form:"createdTo"`
	}
	_ = c.ShouldBindQuery(&req)
	q := EndUserQuery{
		PageQuery:   core.PageQuery{Page: req.Page, PageSize: req.PageSize},
		Keyword:     req.Keyword,
		Status:      req.Status,
		PlanCode:    req.PlanCode,
		CreatedFrom: req.CreatedFrom,
		CreatedTo:   req.CreatedTo,
	}
	rows, total, err := h.svc.ListEndUsers(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	q.Normalize()
	core.OK(c, core.NewPageResult(rows, total, q.PageQuery))
}

// EndUserSummary 站点 C 端用户统计。
func (h *Handler) EndUserSummary(c *gin.Context) {
	stats, err := h.svc.EndUserSummary(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, stats)
}

type endUserUpdateRequest struct {
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar"`
	Status   string `json:"status"`
}

// UpdateEndUser 更新 C 端用户。
func (h *Handler) UpdateEndUser(c *gin.Context) {
	var req endUserUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.UpdateEndUser(c.Request.Context(), c.Param("id"), UpdateEndUserInput{
		Nickname: req.Nickname, Avatar: req.Avatar, Status: req.Status,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

type resetPasswordRequest struct {
	Password string `json:"password"`
}

// ResetEndUserPassword 重置 C 端用户密码。
func (h *Handler) ResetEndUserPassword(c *gin.Context) {
	var req resetPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if err := h.svc.ResetEndUserPassword(c.Request.Context(), c.Param("id"), req.Password); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// DeleteEndUser 删除 C 端用户。
func (h *Handler) DeleteEndUser(c *gin.Context) {
	if err := h.svc.DeleteEndUser(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}
