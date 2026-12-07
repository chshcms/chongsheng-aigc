package ai

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// ListPrompts 租户提示词模板列表（含平台默认模板）。
func (h *Handler) ListPrompts(c *gin.Context) {
	rows, err := h.svc.ListPrompts(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, rows)
}

func (h *Handler) SavePrompt(c *gin.Context) {
	var in SavePromptInput
	if err := c.ShouldBindJSON(&in); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SavePrompt(c.Request.Context(), in)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) DeletePrompt(c *gin.Context) {
	if err := h.svc.DeletePrompt(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) ListModerationRules(c *gin.Context) {
	rows, err := h.svc.ListModerationRules(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, rows)
}

func (h *Handler) SaveModerationRule(c *gin.Context) {
	var in SaveModerationInput
	if err := c.ShouldBindJSON(&in); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	row, err := h.svc.SaveModerationRule(c.Request.Context(), in)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, row)
}

func (h *Handler) DeleteModerationRule(c *gin.Context) {
	if err := h.svc.DeleteModerationRule(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}
