package decoration

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// ListTenantTemplates 租户可用模板列表（平台已上架，只读）。
func (h *Handler) ListTenantTemplates(c *gin.Context) {
	list, err := h.svc.ListTenantTemplates(c.Request.Context(), c.Query("keyword"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// SetTenantDefaultTemplate 将模板设为租户对应端的当前模板。
func (h *Handler) SetTenantDefaultTemplate(c *gin.Context) {
	view, err := h.svc.SetTenantDefaultTemplate(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}
