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

// Status 当前实例的授权状态。带上当前访问域名，本地授权未绑域名时用它向市场核对。
// 域名优先取前端显式传入的 ?domain=（开发代理会改写 Host），其次反向代理透传的 X-Forwarded-Host，最后取 Host。
func (h *Handler) Status(c *gin.Context) {
	domain := c.Query("domain")
	if domain == "" {
		domain = c.GetHeader("X-Forwarded-Host")
	}
	if domain == "" {
		domain = c.Request.Host
	}
	view, err := h.svc.Status(c.Request.Context(), domain)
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
