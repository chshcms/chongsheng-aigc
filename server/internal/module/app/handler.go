package app

import (
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// Handler 应用市场 HTTP 入口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// List 应用列表：带 page 参数时返回 {list,total,page,pageSize}，不带时保持返回数组。
func (h *Handler) List(c *gin.Context) {
	q := ListQuery{Keyword: c.Query("keyword"), Category: c.Query("category"), Status: c.Query("status")}
	if raw := strings.TrimSpace(c.Query("page")); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil || page < 1 {
			page = 1
		}
		size, err := strconv.Atoi(c.DefaultQuery("pageSize", "10"))
		if err != nil || size < 1 || size > 100 {
			size = 10
		}
		q.Page, q.PageSize = page, size
	}
	res, err := h.svc.ListPage(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	if q.PageSize <= 0 {
		core.OK(c, res.List)
		return
	}
	core.OK(c, res)
}

func (h *Handler) Get(c *gin.Context) {
	view, err := h.svc.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

type appRequest struct {
	Code           string         `json:"code"`
	Name           string         `json:"name" binding:"required"`
	Icon           string         `json:"icon"`
	Cover          string         `json:"cover"`
	Category       string         `json:"category"`
	Source         string         `json:"source"`
	Summary        string         `json:"summary"`
	Description    string         `json:"description"`
	Author         string         `json:"author"`
	Version        string         `json:"version"`
	Status         string         `json:"status"`
	WholesalePrice float64        `json:"wholesalePrice"`
	Price          float64        `json:"price"`
	EntryPath      string         `json:"entryPath"`
	Manifest       map[string]any `json:"manifest"`
	Entitled       *bool          `json:"entitled"`
	EntitleReason  string         `json:"entitleReason"`
	Settings       []SettingField `json:"settingsSchema"`
}

func (h *Handler) Save(c *gin.Context) {
	var req appRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.Save(c.Request.Context(), c.Param("id"), Input{
		Code: req.Code, Name: req.Name, Icon: req.Icon, Cover: req.Cover, Category: req.Category,
		Source: req.Source, Summary: req.Summary, Description: req.Description,
		Author: req.Author, Version: req.Version, Status: req.Status,
		WholesalePrice: req.WholesalePrice, Price: req.Price,
		EntryPath: req.EntryPath, Manifest: req.Manifest, Entitled: req.Entitled,
		EntitleNote: req.EntitleReason, Settings: req.Settings,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// Purge 彻底卸载应用：停止插件、删除安装文件与授权，并清理站点安装记录。
func (h *Handler) Purge(c *gin.Context) {
	if err := h.svc.Purge(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) Sync(c *gin.Context) {
	count, err := h.svc.SyncOfficial(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"synced": count})
}

// RegistrySync 拉取官方 Registry 并同步应用目录。
func (h *Handler) RegistrySync(c *gin.Context) {
	result, err := h.svc.SyncRegistry(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, result)
}

// RegistryStatus 查看官方 Registry 配置与最近同步状态。
func (h *Handler) RegistryStatus(c *gin.Context) {
	core.OK(c, h.svc.RegistryStatus())
}

// RegistryConfig 查看官方市场接入配置（敏感字段脱敏）。
func (h *Handler) RegistryConfig(c *gin.Context) {
	core.OK(c, h.svc.RegistryConfigView(c.Request.Context()))
}

// SaveRegistryConfig 保存官方市场接入配置。
func (h *Handler) SaveRegistryConfig(c *gin.Context) {
	var req RegistryConfigInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveRegistryConfig(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) Stats(c *gin.Context) {
	list, err := h.svc.Stats(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) Market(c *gin.Context) {
	list, err := h.svc.Market(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) Installed(c *gin.Context) {
	list, err := h.svc.Installed(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// PublicEnabled 前台：已启用应用。
func (h *Handler) PublicEnabled(c *gin.Context) {
	list, err := h.svc.EnabledApps(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// TenantApps 平台：查看指定站点的应用授权状态。
func (h *Handler) TenantApps(c *gin.Context) {
	list, err := h.svc.TenantApps(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

type tenantAppsRequest struct {
	AppIDs []string `json:"appIds"`
}

// SetTenantApps 平台：设置指定站点的应用授权。
func (h *Handler) SetTenantApps(c *gin.Context) {
	var req tenantAppsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if err := h.svc.SetTenantApps(c.Request.Context(), c.Param("id"), req.AppIDs); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

type installRequest struct {
	Settings map[string]any `json:"settings"`
}

func (h *Handler) Install(c *gin.Context) {
	var req installRequest
	_ = c.ShouldBindJSON(&req)
	view, err := h.svc.Install(c.Request.Context(), c.Param("id"), req.Settings)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) UpdateSettings(c *gin.Context) {
	var req installRequest
	_ = c.ShouldBindJSON(&req)
	view, err := h.svc.UpdateSettings(c.Request.Context(), c.Param("id"), req.Settings)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// UpdateCover 更新应用在站点应用列表中的封面图（租户自定义）。
func (h *Handler) UpdateCover(c *gin.Context) {
	var req struct {
		Cover string `json:"cover"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("封面地址不合法"))
		return
	}
	view, err := h.svc.UpdateCover(c.Request.Context(), c.Param("id"), req.Cover)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) SetStatus(c *gin.Context) {
	var req struct {
		Status string `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("状态不合法"))
		return
	}
	view, err := h.svc.SetStatus(c.Request.Context(), c.Param("id"), req.Status)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) Uninstall(c *gin.Context) {
	if err := h.svc.Uninstall(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// ExportPackage 导出离线应用包。
func (h *Handler) ExportPackage(c *gin.Context) {
	pkg, err := h.svc.ExportPackage(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, pkg)
}

// ImportPackage 导入离线应用包（自动验签，存在则升级）。
func (h *Handler) ImportPackage(c *gin.Context) {
	var pkg Package
	if err := c.ShouldBindJSON(&pkg); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	row, action, err := h.svc.ImportPackage(c.Request.Context(), &pkg)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, map[string]any{"action": action, "app": row})
}

// ImportZip 导入插件包（multipart zip）：解压到存储目录并写入应用目录。
func (h *Handler) ImportZip(c *gin.Context) {
	const maxSize = maxZipPackageSize
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSize+(1<<20))
	file, err := c.FormFile("file")
	if err != nil {
		core.Fail(c, core.BadRequest("请上传 zip 应用包: "+err.Error()))
		return
	}
	if file.Size <= 0 || file.Size > maxSize {
		core.Fail(c, core.BadRequest("应用包大小需在 200MB 以内"))
		return
	}
	src, err := file.Open()
	if err != nil {
		core.Fail(c, core.BadRequest("读取上传文件失败: "+err.Error()))
		return
	}
	defer src.Close()
	data, err := io.ReadAll(src)
	if err != nil {
		core.Fail(c, core.BadRequest("读取上传文件失败: "+err.Error()))
		return
	}
	row, action, err := h.svc.ImportZip(c.Request.Context(), data)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, map[string]any{"action": action, "app": row})
}

// Purchase 租户购买应用。
func (h *Handler) Purchase(c *gin.Context) {
	var req struct {
		Channel string `json:"channel"`
	}
	_ = c.ShouldBindJSON(&req)
	result, err := h.svc.Purchase(WithPaymentNotifyBase(c.Request.Context(), requestBaseURL(c)), c.Param("id"), req.Channel)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, result)
}

// requestBaseURL 从当前请求推导回调域名，反向代理场景优先读取 X-Forwarded-*。
func requestBaseURL(c *gin.Context) string {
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
	return scheme + "://" + host
}

// MyOrders 租户应用订单。
func (h *Handler) MyOrders(c *gin.Context) {
	// 带 page 时返回分页对象，不带时保持数组，兼容旧调用方。
	if raw := strings.TrimSpace(c.Query("page")); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil {
			page = 1
		}
		pageSize, err := strconv.Atoi(c.DefaultQuery("pageSize", "12"))
		if err != nil {
			pageSize = 12
		}
		res, err := h.svc.MyOrdersPage(c.Request.Context(), page, pageSize)
		if err != nil {
			core.Fail(c, err)
			return
		}
		core.OK(c, res)
		return
	}
	list, err := h.svc.MyOrders(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// Orders 平台应用订单列表。
func (h *Handler) Orders(c *gin.Context) {
	list, err := h.svc.ListOrders(c.Request.Context(), OrderQuery{
		Status:   c.Query("status"),
		TenantID: c.Query("tenantId"),
		Keyword:  c.Query("keyword"),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// ConfirmOrder 平台确认订单到账。
func (h *Handler) ConfirmOrder(c *gin.Context) {
	order, err := h.svc.ConfirmOrder(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, order)
}

// CancelOrder 平台取消待确认订单。
func (h *Handler) CancelOrder(c *gin.Context) {
	if err := h.svc.CancelOrder(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// PlatformMarket 平台应用商城目录（含平台授权状态）。
func (h *Handler) PlatformMarket(c *gin.Context) {
	list, err := h.svc.PlatformMarket(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// PlatformPurchase 平台购买应用授权。
func (h *Handler) PlatformPurchase(c *gin.Context) {
	result, err := h.svc.PurchaseLicense(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, result)
}

// CheckMarketUpdates 平台：检查应用市场已安装应用的最新版本。
// 默认命中缓存不请求市场，force=1 时强制刷新缓存。
func (h *Handler) CheckMarketUpdates(c *gin.Context) {
	force := c.Query("force") == "1" || strings.EqualFold(c.Query("force"), "true")
	cache, refreshed, err := h.svc.CheckMarketVersions(c.Request.Context(), force)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{
		"checkedAt": cache.CheckedAt,
		"count":     len(cache.Versions),
		"refreshed": refreshed,
	})
}

// Upgrade 将官方应用升级到官方目录中的最新版本。
func (h *Handler) Upgrade(c *gin.Context) {
	view, err := h.svc.Upgrade(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// ListVersions 平台：应用版本快照列表。
func (h *Handler) ListVersions(c *gin.Context) {
	list, err := h.svc.ListVersions(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// Rollback 平台：回滚应用到指定版本快照。
func (h *Handler) Rollback(c *gin.Context) {
	view, err := h.svc.Rollback(c.Request.Context(), c.Param("id"), c.Param("versionId"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// InstallFromMarket 平台：从应用市场安装应用到本框架（签发授权码 + 下载解压）。
func (h *Handler) InstallFromMarket(c *gin.Context) {
	var req struct {
		AppID   string `json:"appId"`
		OrderID string `json:"orderId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	res, err := h.svc.InstallFromMarket(
		c.Request.Context(),
		req.AppID,
		req.OrderID,
		siteDomainOf(c.GetHeader("X-Forwarded-Host"), c.Request.Host),
		c.GetHeader("X-User-Token"),
	)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, res)
}

// MarketProxy 平台：把前端请求转发到应用市场后端，域名取当前请求域名。
func (h *Handler) MarketProxy(c *gin.Context) {
	pathWithQuery := c.Param("path")
	if query := c.Request.URL.RawQuery; query != "" {
		pathWithQuery += "?" + query
	}
	siteDomain := siteDomainOf(c.GetHeader("X-Forwarded-Host"), c.Request.Host)
	userToken := c.GetHeader("X-User-Token")

	// 下载请求的响应体可能远超 JSON 上限（8MB），直接流式透传，避免被截断成损坏文件。
	if c.Request.Method == http.MethodGet && strings.HasPrefix(pathWithQuery, "/api/download/") {
		resp, err := h.svc.OpenMarketFileDownload(c.Request.Context(), pathWithQuery, siteDomain, userToken)
		if err != nil {
			core.Fail(c, err)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if ct := resp.Header.Get("Content-Type"); ct != "" {
			c.Header("Content-Type", ct)
		}
		if cd := resp.Header.Get("Content-Disposition"); cd != "" {
			c.Header("Content-Disposition", cd)
		}
		c.Status(resp.StatusCode)
		_, _ = io.Copy(c.Writer, resp.Body)
		return
	}

	body, err := io.ReadAll(io.LimitReader(c.Request.Body, marketOpenMaxBody+1))
	if err != nil {
		core.Fail(c, core.BadRequest("读取请求体失败"))
		return
	}
	if len(body) > marketOpenMaxBody {
		core.Fail(c, core.BadRequest("请求体超过 8MB 限制"))
		return
	}
	res, err := h.svc.ProxyMarket(
		c.Request.Context(),
		c.Request.Method,
		pathWithQuery,
		siteDomain,
		userToken,
		body,
	)
	if err != nil {
		core.Fail(c, err)
		return
	}
	c.Data(res.StatusCode, res.ContentType, res.Body)
}
