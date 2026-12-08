package iam

import (
	"strconv"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// SystemInfo 系统版本与迁移信息。
func (h *Handler) SystemInfo(c *gin.Context) {
	view, err := h.svc.SystemInfo(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// CheckUpdate 检查更新。
func (h *Handler) CheckUpdate(c *gin.Context) {
	view, err := h.svc.CheckUpdate(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// UpdateRecords 更新记录列表。
func (h *Handler) UpdateRecords(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	rows, err := h.svc.ListUpdateRecords(c.Request.Context(), limit)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, rows)
}

// SystemCommits 仓库最近提交记录。
func (h *Handler) SystemCommits(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	rows, err := h.svc.ListCommits(c.Request.Context(), limit)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, rows)
}
