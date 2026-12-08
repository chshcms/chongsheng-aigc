package commercial

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// Handler 商业授权接口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Status 当前实例的授权状态。
func (h *Handler) Status(c *gin.Context) {
	view, err := h.svc.Status(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// List 已兑换的授权记录。
func (h *Handler) List(c *gin.Context) {
	rows, err := h.svc.List(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"list": rows})
}

// Redeem 输入兑换码 + 授权域名，由市场开通授权并返回公私钥。
func (h *Handler) Redeem(c *gin.Context) {
	var req struct {
		Code   string `json:"code"`
		Domain string `json:"domain"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请求参数有误"))
		return
	}
	row, err := h.svc.Redeem(c.Request.Context(), req.Code, req.Domain)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"license": row})
}

// Summary 授权状态 + 市场最新产品动态。
func (h *Handler) Summary(c *gin.Context) {
	data, err := h.svc.Summary(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, data)
}
