package iam

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

func (h *Handler) ListPlatformUsers(c *gin.Context) {
	var req struct {
		Page     int    `form:"page"`
		PageSize int    `form:"pageSize"`
		Keyword  string `form:"keyword"`
		Status   string `form:"status"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := core.PageQuery{Page: req.Page, PageSize: req.PageSize}
	list, total, err := h.svc.ListPlatformUsers(c.Request.Context(), q, req.Keyword, req.Status)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q))
}

func (h *Handler) CreatePlatformUser(c *gin.Context) {
	var req struct {
		Username string `json:"username" binding:"required"`
		Nickname string `json:"nickname"`
		Password string `json:"password" binding:"required,min=6,max=64"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("账号与密码不能为空，密码至少 6 位"))
		return
	}
	user, err := h.svc.CreatePlatformUser(c.Request.Context(), CreatePlatformUserInput{
		Username: req.Username, Nickname: req.Nickname, Password: req.Password,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, user)
}

func (h *Handler) UpdatePlatformUser(c *gin.Context) {
	var req struct {
		Nickname string `json:"nickname"`
		Avatar   string `json:"avatar"`
		Status   string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	if err := h.svc.UpdatePlatformUser(c.Request.Context(), c.Param("id"), UpdatePlatformUserInput{
		Nickname: req.Nickname, Avatar: req.Avatar, Status: req.Status,
	}); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) ResetPlatformUserPassword(c *gin.Context) {
	var req struct {
		Password string `json:"password" binding:"required,min=6,max=64"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("密码至少 6 位"))
		return
	}
	if err := h.svc.ResetPlatformUserPassword(c.Request.Context(), c.Param("id"), req.Password); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) DeletePlatformUser(c *gin.Context) {
	if err := h.svc.DeletePlatformUser(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}
