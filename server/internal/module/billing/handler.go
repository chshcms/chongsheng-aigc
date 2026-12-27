package billing

import (
	"strconv"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// Handler 计费模块 HTTP 入口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func pageQuery(c *gin.Context) core.PageQuery {
	q := core.PageQuery{}
	_ = c.ShouldBindQuery(&q)
	q.Normalize()
	return q
}

// ---------- 平台：套餐 ----------

func (h *Handler) PlatformPlans(c *gin.Context) {
	list, err := h.svc.ListPlans(c.Request.Context(), false)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

type planRequest struct {
	Code        string             `json:"code"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Price       float64            `json:"price"`
	PeriodDays  int                `json:"periodDays"`
	Quota       map[string]float64 `json:"quota"`
	Features    []string           `json:"features"`
	Status      string             `json:"status"`
	Sort        int                `json:"sort"`
}

func (r planRequest) toInput() PlanInput {
	return PlanInput{
		Code: r.Code, Name: r.Name, Description: r.Description, Price: r.Price,
		PeriodDays: r.PeriodDays, Quota: r.Quota, Features: r.Features, Status: r.Status, Sort: r.Sort,
	}
}

func (h *Handler) SavePlan(c *gin.Context) {
	var req planRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SavePlan(c.Request.Context(), c.Param("id"), req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) DeletePlan(c *gin.Context) {
	if err := h.svc.DeletePlan(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// ---------- 平台：价目 ----------

func (h *Handler) PlatformPrices(c *gin.Context) {
	list, err := h.svc.ListPrices(c.Request.Context(), c.Query("capability"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

type priceRequest struct {
	Capability   string  `json:"capability"`
	Model        string  `json:"model"`
	Variant      string  `json:"variant"`
	Unit         string  `json:"unit"`
	CostPrice    float64 `json:"costPrice"`
	InboundPrice float64 `json:"inboundPrice"`
	RetailPrice  float64 `json:"retailPrice"`
	SuggestPrice float64 `json:"suggestPrice"`
	Status       string  `json:"status"`
}

func (r priceRequest) toInput() PriceInput {
	return PriceInput{
		Capability: r.Capability, Model: r.Model, Variant: r.Variant, Unit: r.Unit,
		CostPrice: r.CostPrice, InboundPrice: r.InboundPrice, RetailPrice: r.RetailPrice,
		SuggestPrice: r.SuggestPrice, Status: r.Status,
	}
}

func (h *Handler) SavePrice(c *gin.Context) {
	var req priceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	item, err := h.svc.SavePrice(c.Request.Context(), c.Param("id"), req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, item)
}

// ---------- 租户：价目 ----------

// TenantPrices 租户价目列表，支持 ?capability= 过滤。
func (h *Handler) TenantPrices(c *gin.Context) {
	list, err := h.svc.TenantListPrices(c.Request.Context(), c.Query("capability"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// SaveTenantPrice 保存当前租户的价目（仅 BYOK 模式可写）。
func (h *Handler) SaveTenantPrice(c *gin.Context) {
	var req priceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	item, err := h.svc.TenantSavePrice(c.Request.Context(), c.Param("id"), req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, item)
}

// ---------- 平台：订单与看板 ----------

func (h *Handler) PlatformOrders(c *gin.Context) {
	q := OrderQuery{PageQuery: pageQuery(c), Status: c.Query("status"), Kind: c.Query("kind"), TenantID: c.Query("tenantId")}
	list, total, err := h.svc.ListOrders(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

func (h *Handler) PayOrder(c *gin.Context) {
	var req struct {
		Remark string `json:"remark"`
	}
	_ = c.ShouldBindJSON(&req)
	order, err := h.svc.PayOrderWithRemark(c.Request.Context(), c.Param("id"), req.Remark)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, order)
}

func (h *Handler) CancelOrder(c *gin.Context) {
	if err := h.svc.CancelOrder(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) PlatformOverview(c *gin.Context) {
	data, err := h.svc.OverviewData(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, data)
}

func (h *Handler) PlatformUsage(c *gin.Context) {
	q := UsageQuery{PageQuery: pageQuery(c), Capability: c.Query("capability"), TenantID: c.Query("tenantId")}
	list, total, err := h.svc.ListUsage(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

// ---------- 租户端 ----------

func (h *Handler) Summary(c *gin.Context) {
	data, err := h.svc.Summary(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, data)
}

// Trend 租户最近 N 天用量趋势。
func (h *Handler) Trend(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	data, err := h.svc.Trend(c.Request.Context(), days)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, data)
}

// PlatformTrend 全平台调用与收入趋势。
func (h *Handler) PlatformTrend(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "14"))
	data, err := h.svc.PlatformTrend(c.Request.Context(), days)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, data)
}

func (h *Handler) TenantPlans(c *gin.Context) {
	list, err := h.svc.ListPlans(c.Request.Context(), true)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) Subscribe(c *gin.Context) {
	var req struct {
		PlanCode string `json:"planCode" binding:"required"`
		Channel  string `json:"channel"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请选择套餐"))
		return
	}
	if err := h.svc.EnsurePayChannel(c.Request.Context(), req.Channel); err != nil {
		core.Fail(c, err)
		return
	}
	order, err := h.svc.Subscribe(c.Request.Context(), req.PlanCode, req.Channel)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, order)
}

func (h *Handler) Recharge(c *gin.Context) {
	var req struct {
		Amount  float64 `json:"amount" binding:"required"`
		Remark  string  `json:"remark"`
		Channel string  `json:"channel"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请输入充值金额"))
		return
	}
	if err := h.svc.EnsurePayChannel(c.Request.Context(), req.Channel); err != nil {
		core.Fail(c, err)
		return
	}
	order, err := h.svc.CreateRecharge(c.Request.Context(), req.Amount, req.Remark, req.Channel)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, order)
}

// PayChannels 返回租户可用的在线支付渠道，用于前端置灰未开启的支付方式。
func (h *Handler) PayChannels(c *gin.Context) {
	core.OK(c, h.svc.PayChannels(c.Request.Context()))
}

func (h *Handler) TenantOrders(c *gin.Context) {
	q := OrderQuery{PageQuery: pageQuery(c), Status: c.Query("status"), Kind: c.Query("kind")}
	list, total, err := h.svc.ListOwnOrders(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

// TenantOrder 租户查询单笔订单，用于支付后轮询到账状态。
func (h *Handler) TenantOrder(c *gin.Context) {
	order, err := h.svc.OrderDetail(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, order)
}

func (h *Handler) CancelOwnOrder(c *gin.Context) {
	if err := h.svc.CancelOwnOrder(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) ConfirmOrder(c *gin.Context) {
	var req struct {
		Remark string `json:"remark"`
	}
	_ = c.ShouldBindJSON(&req)
	order, err := h.svc.ConfirmOrder(c.Request.Context(), c.Param("id"), req.Remark)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, order)
}

func (h *Handler) Ledger(c *gin.Context) {
	q := LedgerQuery{PageQuery: pageQuery(c), Type: c.Query("type"), Scope: c.Query("scope")}
	if q.Scope == "" {
		q.Scope = ScopeTenant
	}
	list, total, err := h.svc.ListLedger(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

func (h *Handler) TenantUsage(c *gin.Context) {
	q := UsageQuery{PageQuery: pageQuery(c), Capability: c.Query("capability")}
	list, total, err := h.svc.ListOwnUsage(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

// ---------- 卡密 ----------

func (h *Handler) PlatformRedeemCodes(c *gin.Context) {
	q := pageQuery(c)
	list, total, err := h.svc.ListRedeemCodes(c.Request.Context(), q, c.Query("status"), c.Query("batchNo"), c.Query("keyword"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q))
}

func (h *Handler) GenerateRedeemCodes(c *gin.Context) {
	var req struct {
		Count    int     `json:"count" binding:"required"`
		Amount   float64 `json:"amount" binding:"required"`
		Remark   string  `json:"remark"`
		ExpireAt string  `json:"expireAt"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请输入生成数量与面额"))
		return
	}
	var expireAt *time.Time
	if strings.TrimSpace(req.ExpireAt) != "" {
		parsed, err := time.Parse(time.RFC3339, req.ExpireAt)
		if err != nil {
			core.Fail(c, core.BadRequest("过期时间格式错误"))
			return
		}
		expireAt = &parsed
	}
	list, err := h.svc.GenerateRedeemCodes(c.Request.Context(), RedeemGenerateInput{
		Count: req.Count, Amount: req.Amount, Remark: req.Remark, ExpireAt: expireAt,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) DisableRedeemCode(c *gin.Context) {
	if err := h.svc.DisableRedeemCode(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) Redeem(c *gin.Context) {
	var req struct {
		Code string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请输入兑换码"))
		return
	}
	res, err := h.svc.Redeem(c.Request.Context(), req.Code)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, res)
}

// ---------- C 端 ----------

func clientSubject(c *gin.Context) (string, string) {
	auth := core.AuthFrom(c.Request.Context())
	if auth == nil {
		return "", ""
	}
	return string(auth.SubjectType), auth.SubjectID
}

func (h *Handler) ClientSummary(c *gin.Context) {
	userType, userID := clientSubject(c)
	data, err := h.svc.ClientSummary(c.Request.Context(), userType, userID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, data)
}

func (h *Handler) ClientUsage(c *gin.Context) {
	userType, userID := clientSubject(c)
	q := UsageQuery{PageQuery: pageQuery(c), Capability: c.Query("capability")}
	list, total, err := h.svc.ListMyUsage(c.Request.Context(), q, userType, userID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

// ---------- 租户：C 端计费 ----------

func (h *Handler) ClientConfig(c *gin.Context) {
	view, err := h.svc.ClientConfig(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) SaveClientConfig(c *gin.Context) {
	var req ClientConfigInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveClientConfig(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

type clientPlanRequest struct {
	Code        string             `json:"code"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Price       float64            `json:"price"`
	PeriodDays  int                `json:"periodDays"`
	Quota       map[string]float64 `json:"quota"`
	Features    []string           `json:"features"`
	Status      string             `json:"status"`
	Sort        int                `json:"sort"`
}

func (h *Handler) ClientPlans(c *gin.Context) {
	list, err := h.svc.ListClientPlans(c.Request.Context(), false)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) SaveClientPlan(c *gin.Context) {
	var req clientPlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveClientPlan(c.Request.Context(), c.Param("id"), ClientPlanInput{
		Code: req.Code, Name: req.Name, Description: req.Description, Price: req.Price,
		PeriodDays: req.PeriodDays, Quota: req.Quota, Features: req.Features, Status: req.Status, Sort: req.Sort,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) DeleteClientPlan(c *gin.Context) {
	if err := h.svc.DeleteClientPlan(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) ClientOrders(c *gin.Context) {
	q := pageQuery(c)
	list, total, err := h.svc.ListClientOrders(c.Request.Context(), q, c.Query("userType"), c.Query("keyword"), c.Query("status"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q))
}

func (h *Handler) PayClientOrder(c *gin.Context) {
	order, err := h.svc.PayClientOrder(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, order)
}

func (h *Handler) ClientRedeemCodes(c *gin.Context) {
	q := pageQuery(c)
	list, total, err := h.svc.ListClientRedeemCodes(c.Request.Context(), q, c.Query("status"), c.Query("keyword"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q))
}

func (h *Handler) GenerateClientRedeemCodes(c *gin.Context) {
	var req struct {
		Count    int     `json:"count" binding:"required"`
		Kind     string  `json:"kind"`
		Amount   float64 `json:"amount"`
		PlanCode string  `json:"planCode"`
		Remark   string  `json:"remark"`
		ExpireAt string  `json:"expireAt"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请输入生成数量"))
		return
	}
	var expireAt *time.Time
	if strings.TrimSpace(req.ExpireAt) != "" {
		parsed, err := time.Parse(time.RFC3339, req.ExpireAt)
		if err != nil {
			core.Fail(c, core.BadRequest("过期时间格式错误"))
			return
		}
		expireAt = &parsed
	}
	list, err := h.svc.GenerateClientRedeemCodes(c.Request.Context(), RedeemGenerateInput{
		Count: req.Count, Kind: req.Kind, Amount: req.Amount, PlanCode: req.PlanCode, Remark: req.Remark, ExpireAt: expireAt,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) DisableClientRedeemCode(c *gin.Context) {
	if err := h.svc.DisableClientRedeemCode(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// EnableClientRedeemCode 重新启用已停用的 C 端卡密。
func (h *Handler) EnableClientRedeemCode(c *gin.Context) {
	if err := h.svc.EnableClientRedeemCode(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) GrantClientWallet(c *gin.Context) {
	var req struct {
		UserType string  `json:"userType"`
		UserID   string  `json:"userId" binding:"required"`
		Amount   float64 `json:"amount" binding:"required"`
		Remark   string  `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请选择用户并填写赠送金额"))
		return
	}
	wallet, err := h.svc.GrantClientWallet(c.Request.Context(), req.UserType, req.UserID, req.Amount, req.Remark)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, wallet)
}

func (h *Handler) ClientLedger(c *gin.Context) {
	q := pageQuery(c)
	list, total, err := h.svc.ListClientLedger(c.Request.Context(), c.Query("userType"), c.Query("userId"), c.Query("keyword"), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q))
}

func (h *Handler) SearchClientUsers(c *gin.Context) {
	list, err := h.svc.SearchClientUsers(c.Request.Context(), c.Query("keyword"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) ClientOverview(c *gin.Context) {
	data, err := h.svc.ClientOverviewData(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, data)
}

// ClientRechargeStats C 端用户充值统计与趋势。
func (h *Handler) ClientRechargeStats(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	data, err := h.svc.ClientRechargeStats(c.Request.Context(), days)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, data)
}

// ---------- C 端：C 端计费 ----------

// ClientPublicConfig 公开的 C 端计费配置，用于站点展示。
func (h *Handler) ClientPublicConfig(c *gin.Context) {
	view, err := h.svc.ClientConfig(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) ClientPublicPlans(c *gin.Context) {
	list, err := h.svc.ListClientPlans(c.Request.Context(), true)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) CreateClientOrder(c *gin.Context) {
	var req struct {
		Kind     string  `json:"kind" binding:"required"`
		PlanCode string  `json:"planCode"`
		Amount   float64 `json:"amount"`
		Channel  string  `json:"channel"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	userType, userID := clientSubject(c)
	order, err := h.svc.CreateClientOrder(c.Request.Context(), userType, userID, ClientOrderInput{
		Kind: req.Kind, PlanCode: req.PlanCode, Amount: req.Amount, Channel: req.Channel,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, order)
}

// ClientPaymentIntent 为待支付的 C 端订单发起支付宝 / 微信在线支付。
func (h *Handler) ClientPaymentIntent(c *gin.Context) {
	userType, userID := clientSubject(c)
	intent, err := h.svc.ClientPaymentIntent(c.Request.Context(), userType, userID, c.Param("id"), paymentOptions(c))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, intent)
}

func (h *Handler) MyClientOrders(c *gin.Context) {
	userType, userID := clientSubject(c)
	q := pageQuery(c)
	list, total, err := h.svc.ListClientOrders(c.Request.Context(), q, userType, userID, c.Query("status"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q))
}

func (h *Handler) MyClientWallet(c *gin.Context) {
	userType, userID := clientSubject(c)
	wallet, err := h.svc.ClientWalletOf(c.Request.Context(), userType, userID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, wallet)
}

func (h *Handler) MyClientLedger(c *gin.Context) {
	userType, userID := clientSubject(c)
	q := pageQuery(c)
	list, total, err := h.svc.ListClientLedger(c.Request.Context(), userType, userID, "", q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q))
}

func (h *Handler) RedeemClientCode(c *gin.Context) {
	var req struct {
		Code string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请输入兑换码"))
		return
	}
	userType, userID := clientSubject(c)
	res, err := h.svc.RedeemClientCode(c.Request.Context(), userType, userID, req.Code)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, res)
}

// PlatformPaymentConfig 读取收款渠道配置（密钥脱敏）。
func (h *Handler) PlatformPaymentConfig(c *gin.Context) {
	view, err := h.svc.PaymentConfigView(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SavePlatformPaymentConfig 保存支付宝/微信收款渠道配置。
func (h *Handler) SavePlatformPaymentConfig(c *gin.Context) {
	var req PaymentConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("收款配置格式错误"))
		return
	}
	view, err := h.svc.SavePaymentConfig(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// TenantPaymentConfig 读取当前站点的收款渠道配置（密钥脱敏）。
func (h *Handler) TenantPaymentConfig(c *gin.Context) {
	view, err := h.svc.TenantPaymentConfigView(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SaveTenantPaymentConfig 保存当前站点的支付宝/微信收款渠道配置。
func (h *Handler) SaveTenantPaymentConfig(c *gin.Context) {
	var req PaymentConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("收款配置格式错误"))
		return
	}
	view, err := h.svc.SaveTenantPaymentConfig(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}
