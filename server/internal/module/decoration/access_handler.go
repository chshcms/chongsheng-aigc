package decoration

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// PageAccessList 页面访问入口列表（指定端的内置页、自定义页与固定页）。
func (h *Handler) PageAccessList(c *gin.Context) {
	list, err := h.svc.PageAccessList(c.Request.Context(), c.Query("terminal"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// PageMiniAppCode 生成指定页面的小程序码。
func (h *Handler) PageMiniAppCode(c *gin.Context) {
	image, err := h.svc.MiniAppCode(c.Request.Context(), c.Query("key"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"image": image})
}
