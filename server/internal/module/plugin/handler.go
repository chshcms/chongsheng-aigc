package plugin

import (
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
	"github.com/chongsheng-aigc/server/internal/module/app"
	"github.com/chongsheng-aigc/server/internal/module/billing"
	"github.com/gin-gonic/gin"
)

// Handler 插件宿主 HTTP 入口：路由代理、Host API 与实例管理。
type Handler struct {
	svc     *app.Service
	host    *Host
	storage storage.Storage
	billing *billing.Service
}

func NewHandler(svc *app.Service, host *Host, st storage.Storage, billingSvc *billing.Service) *Handler {
	return &Handler{svc: svc, host: host, storage: st, billing: billingSvc}
}

// Proxy 将 /plugins/:code/proxy/*path 转发到插件后端。
func (h *Handler) Proxy(c *gin.Context) {
	ctx := c.Request.Context()
	code := strings.TrimSpace(c.Param("code"))
	view, err := h.svc.EnabledInstallByCode(ctx, code)
	if err != nil {
		core.Fail(c, err)
		return
	}
	manifest, err := ParseManifest(view.ManifestJSON)
	if err != nil {
		core.Fail(c, err)
		return
	}
	if manifest.Runtime == RuntimeNone {
		core.Fail(c, core.NotFound("应用没有可用的后端服务"))
		return
	}
	if err := h.host.Ensure(ctx, code, manifest); err != nil {
		core.Fail(c, core.AsAppError(err))
		return
	}
	// process 运行时由宿主分配端口，实际地址以实例为准。
	baseURL := h.host.BaseURL(code, manifest)
	if baseURL == "" {
		core.Fail(c, core.NotFound("应用没有可用的后端服务"))
		return
	}
	target, err := url.Parse(baseURL)
	if err != nil {
		core.Fail(c, core.BadRequest("插件 baseUrl 不合法"))
		return
	}
	tenant := core.TenantFrom(ctx)
	auth := core.AuthFrom(ctx)
	proxy := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.URL.Path = joinPath(target.Path, c.Param("path"))
			req.URL.RawQuery = c.Request.URL.RawQuery
			req.Host = target.Host
			// 先清除客户端可能伪造的宿主身份头，再写入宿主可信值。
			for _, key := range []string{
				"X-CS-Tenant-Id", "X-CS-Tenant-Code",
				"X-CS-User-Type", "X-CS-User-Id", "X-CS-User-Name",
				"X-CS-Plugin-Token",
			} {
				req.Header.Del(key)
			}
			req.Header.Set("X-CS-App-Code", code)
			if tenant != nil {
				req.Header.Set("X-CS-Tenant-Id", tenant.ID)
				req.Header.Set("X-CS-Tenant-Code", tenant.Code)
			}
			if auth != nil {
				req.Header.Set("X-CS-User-Type", string(auth.SubjectType))
				req.Header.Set("X-CS-User-Id", auth.SubjectID)
				req.Header.Set("X-CS-User-Name", auth.Name)
			}
			req.Header.Set("X-CS-Plugin-Token", SignToken(h.host.Secret(), tenantID(ctx), code, time.Now().Add(5*time.Minute)))
			req.Header.Del("X-CS-Plugin-Secret")
		},
		ErrorHandler: func(_ http.ResponseWriter, _ *http.Request, err error) {
			core.Fail(c, core.NewError(core.CodeDependency, "插件服务不可用", http.StatusBadGateway).WithCause(err))
		},
	}
	proxy.ServeHTTP(c.Writer, c.Request)
}

// Context 插件启动时拉取宿主上下文。
func (h *Handler) Context(c *gin.Context) {
	ctx := c.Request.Context()
	code := strings.TrimSpace(c.Param("code"))
	tenant := core.TenantFrom(ctx)
	if tenant == nil {
		core.Fail(c, core.TenantRequired())
		return
	}
	if err := VerifyToken(h.host.Secret(), c.GetHeader("X-CS-Plugin-Token"), tenant.ID, code); err != nil {
		core.Fail(c, err)
		return
	}
	view, err := h.svc.EnabledInstallByCode(ctx, code)
	if err != nil {
		core.Fail(c, err)
		return
	}
	manifest, err := ParseManifest(view.ManifestJSON)
	if err != nil {
		core.Fail(c, err)
		return
	}
	settings := map[string]any{}
	if view.Install != nil {
		settings = view.Install.Settings
	}
	core.OK(c, gin.H{
		"appCode":  code,
		"version":  view.Version,
		"settings": settings,
		"manifest": manifest,
		"tenant": gin.H{
			"id": tenant.ID, "code": tenant.Code, "name": tenant.Name,
		},
	})
}

// Consume 插件上报调用次数并校验额度。
func (h *Handler) Consume(c *gin.Context) {
	ctx := c.Request.Context()
	code := strings.TrimSpace(c.Param("code"))
	tenant := core.TenantFrom(ctx)
	if tenant == nil {
		core.Fail(c, core.TenantRequired())
		return
	}
	if err := VerifyToken(h.host.Secret(), c.GetHeader("X-CS-Plugin-Token"), tenant.ID, code); err != nil {
		core.Fail(c, err)
		return
	}
	view, err := h.svc.EnabledInstallByCode(ctx, code)
	if err != nil {
		core.Fail(c, err)
		return
	}
	manifest, err := ParseManifest(view.ManifestJSON)
	if err != nil {
		core.Fail(c, err)
		return
	}
	var req struct {
		Calls int64 `json:"calls"`
	}
	_ = c.ShouldBindJSON(&req)
	used, limit, err := ConsumeQuota(ctx, h.svc.DB(), code, manifest.DailyQuota, req.Calls)
	if err != nil {
		core.Fail(c, core.AsAppError(err))
		return
	}
	core.OK(c, gin.H{"used": used, "limit": limit, "remaining": max(limit-used, 0)})
}

// Instance 查询插件实例状态。
func (h *Handler) Instance(c *gin.Context) {
	code := strings.TrimSpace(c.Param("code"))
	view, err := h.svc.FindByCode(c.Request.Context(), code)
	if err != nil {
		core.Fail(c, err)
		return
	}
	manifest, err := ParseManifest(view.ManifestJSON)
	if err != nil {
		core.Fail(c, err)
		return
	}
	status := h.host.Status(code)
	status.Runtime = manifest.Runtime
	status.BaseURL = manifest.BaseURL
	status.HealthPath = manifest.HealthPath
	core.OK(c, gin.H{"instance": status, "manifest": manifest})
}

// Restart 重启插件实例（子进程重新拉起，外部服务重新健康检查）。
func (h *Handler) Restart(c *gin.Context) {
	ctx := c.Request.Context()
	code := strings.TrimSpace(c.Param("code"))
	view, err := h.svc.FindByCode(ctx, code)
	if err != nil {
		core.Fail(c, err)
		return
	}
	manifest, err := ParseManifest(view.ManifestJSON)
	if err != nil {
		core.Fail(c, err)
		return
	}
	h.host.appendLog(code, LogLevelInfo, "重启插件实例")
	h.host.Stop(code)
	if err := h.host.Ensure(ctx, code, manifest); err != nil {
		core.Fail(c, core.AsAppError(err))
		return
	}
	core.OK(c, h.host.Status(code))
}

// Instances 平台端列出全部插件实例状态，按应用标识排序。
// 插件子进程按需懒启动，这里会补全所有声明了 runtime 的应用（未启动的显示 idle），
// 避免只看到已访问过的实例而误解为应用未生效。
func (h *Handler) Instances(c *gin.Context) {
	started := h.host.List()
	byCode := make(map[string]InstanceView, len(started))
	for _, item := range started {
		byCode[item.Code] = item
	}
	items := make([]InstanceView, 0, len(started))
	seen := make(map[string]bool, len(started))
	if views, err := h.svc.List(c.Request.Context()); err == nil {
		for _, view := range views {
			manifest, err := ParseManifest(view.ManifestJSON)
			if err != nil || manifest.Runtime == RuntimeNone {
				continue
			}
			code := strings.TrimSpace(view.Code)
			if code == "" || seen[code] {
				continue
			}
			if inst, ok := byCode[code]; ok {
				items = append(items, inst)
			} else {
				items = append(items, InstanceView{
					Code: code, Runtime: manifest.Runtime, Status: "idle",
					BaseURL: manifest.BaseURL, HealthPath: manifest.HealthPath,
				})
			}
			seen[code] = true
		}
	}
	for _, inst := range started {
		if !seen[inst.Code] {
			items = append(items, inst)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Code < items[j].Code })
	core.OK(c, gin.H{"items": items})
}

// Logs 平台端查询指定插件实例的最近日志；日志仅在内存中保留，最多 500 条。
func (h *Handler) Logs(c *gin.Context) {
	code := strings.TrimSpace(c.Param("code"))
	tail := parsePositiveInt(c.Query("tail"), defaultLogTail)
	if tail > maxLogLines {
		tail = maxLogLines
	}
	core.OK(c, gin.H{"items": h.host.Logs(code, tail)})
}

// ---------- 插件计费 Host API ----------

// billingSubject 取当前登录主体，未登录返回 401。
func billingSubject(c *gin.Context) (string, string, error) {
	auth := core.AuthFrom(c.Request.Context())
	if auth == nil || strings.TrimSpace(auth.SubjectID) == "" {
		return "", "", core.Unauthorized("请先登录")
	}
	return string(auth.SubjectType), auth.SubjectID, nil
}

// billingApp 校验租户上下文与插件安装状态，返回规范化后的应用标识。
func (h *Handler) billingApp(c *gin.Context) (string, error) {
	ctx := c.Request.Context()
	if core.TenantFrom(ctx) == nil {
		return "", core.TenantRequired()
	}
	code := strings.TrimSpace(c.Param("code"))
	view, err := h.svc.EnabledInstallByCode(ctx, code)
	if err != nil {
		return "", err
	}
	if h.billing == nil {
		return "", core.Internal(errors.New("计费服务未启用"))
	}
	return view.Code, nil
}

// BillingWallet 查询当前用户在该插件应用下的钱包余额。
func (h *Handler) BillingWallet(c *gin.Context) {
	ctx := c.Request.Context()
	if _, err := h.billingApp(c); err != nil {
		core.Fail(c, err)
		return
	}
	userType, userID, err := billingSubject(c)
	if err != nil {
		core.Fail(c, err)
		return
	}
	wallet, err := h.billing.ClientWalletOf(ctx, userType, userID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{
		"balance": wallet.Balance, "currency": wallet.Currency,
		"totalRecharge": wallet.TotalRecharge, "totalSpend": wallet.TotalSpend,
	})
}

// BillingCharge 插件服务为当前用户扣费；同一 refId 幂等，不重复扣款。
func (h *Handler) BillingCharge(c *gin.Context) {
	ctx := c.Request.Context()
	code, err := h.billingApp(c)
	if err != nil {
		core.Fail(c, err)
		return
	}
	userType, userID, err := billingSubject(c)
	if err != nil {
		core.Fail(c, err)
		return
	}
	var req struct {
		Amount  float64 `json:"amount"`
		Subject string  `json:"subject"`
		RefID   string  `json:"refId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	wallet, ledgerID, err := h.billing.ClientChargeForApp(ctx, userType, userID, code, req.Amount, req.Subject, req.RefID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{
		"balance": wallet.Balance, "currency": wallet.Currency,
		"ledgerId": ledgerID, "amount": req.Amount,
	})
}

// BillingLedger 查询当前用户在该插件应用下的钱包流水。
func (h *Handler) BillingLedger(c *gin.Context) {
	ctx := c.Request.Context()
	code, err := h.billingApp(c)
	if err != nil {
		core.Fail(c, err)
		return
	}
	userType, userID, err := billingSubject(c)
	if err != nil {
		core.Fail(c, err)
		return
	}
	q := core.PageQuery{}
	_ = c.ShouldBindQuery(&q)
	q.Normalize()
	rows, total, err := h.billing.ListClientAppLedger(ctx, userType, userID, code, q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		items = append(items, gin.H{
			"id": row.ID, "amount": row.Amount, "balanceAfter": row.BalanceAfter,
			"remark": row.Remark, "refId": row.RefID, "createdAt": row.CreatedAt,
		})
	}
	core.OK(c, gin.H{"items": items, "total": total, "page": q.Page, "pageSize": q.PageSize})
}

func joinPath(base, sub string) string {
	base = strings.TrimRight(base, "/")
	if sub == "" {
		if base == "" {
			return "/"
		}
		return base
	}
	if !strings.HasPrefix(sub, "/") {
		sub = "/" + sub
	}
	return base + sub
}
