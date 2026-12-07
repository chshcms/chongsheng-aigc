package billing

import (
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// ---------- 报价模拟 ----------

func (h *Handler) PlatformQuote(c *gin.Context) { h.quote(c, "platform") }
func (h *Handler) TenantQuote(c *gin.Context)   { h.quote(c, "tenant") }
func (h *Handler) ClientQuote(c *gin.Context)   { h.quote(c, "client") }

func (h *Handler) quote(c *gin.Context, role string) {
	var req QuoteInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.Quote(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	// 按角色裁剪价格层级：平台看三层，租户看进件/零售，C 端只看零售。
	if role != "platform" {
		view.UnitCost = 0
		view.CostAmount = 0
		view.GrossMargin = 0
	}
	if role == "client" {
		view.UnitInbound = 0
		view.InboundAmount = 0
		view.PriceItemID = ""
		view.PriceVersion = ""
	}
	core.OK(c, view)
}

// ---------- 对账与告警 ----------

func (h *Handler) PlatformReconcile(c *gin.Context) {
	view, err := h.svc.Reconcile(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) PlatformAlerts(c *gin.Context) {
	list, err := h.svc.ListAlerts(c.Request.Context(), c.Query("status"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) CloseAlert(c *gin.Context) {
	if err := h.svc.CloseAlert(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// ---------- 支付意图 ----------

func (h *Handler) PlatformPaymentIntent(c *gin.Context) {
	h.paymentIntent(c, false)
}

func (h *Handler) TenantPaymentIntent(c *gin.Context) {
	h.paymentIntent(c, true)
}

func (h *Handler) paymentIntent(c *gin.Context, tenantScoped bool) {
	intent, err := h.svc.PaymentIntentFor(c.Request.Context(), c.Param("id"), tenantScoped, paymentOptions(c))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, intent)
}

// paymentOptions 从当前请求推导回调域名与终端类型：
// 回调域名需为公网可访问地址，反向代理场景优先读取 X-Forwarded-*。
func paymentOptions(c *gin.Context) PaymentOptions {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if proto := c.GetHeader("X-Forwarded-Proto"); proto != "" {
		scheme = strings.TrimSpace(strings.Split(proto, ",")[0])
	}
	host := c.Request.Host
	if forwarded := c.GetHeader("X-Forwarded-Host"); forwarded != "" {
		host = strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	clientType := "pc"
	if strings.Contains(strings.ToLower(c.GetHeader("User-Agent")), "mobile") || c.GetHeader("X-Client-Type") == "mobile" {
		clientType = "mobile"
	}
	return PaymentOptions{
		NotifyBaseURL: scheme + "://" + host,
		ClientIP:      c.ClientIP(),
		ClientType:    clientType,
	}
}
