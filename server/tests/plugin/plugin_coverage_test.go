package plugin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/app"
	"github.com/chongsheng-aigc/server/internal/module/plugin"
	"github.com/gin-gonic/gin"
)

func doPluginRequest(r http.Handler, method, path, body, token string, ctx context.Context) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-CS-Plugin-Token", token)
	}
	if ctx != nil {
		req = req.WithContext(ctx)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func newPluginEngine(h *plugin.Handler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if core.TenantFrom(c.Request.Context()) == nil {
			ctx := core.WithTenant(c.Request.Context(), &core.TenantContext{
				ID: "t1", Code: "alpha", Name: "Alpha", Mode: "shared", AIMode: "platform",
			})
			c.Request = c.Request.WithContext(ctx)
		}
		c.Next()
	})
	registerPluginRoutes(r, h)
	return r
}

func newRawPluginEngine(h *plugin.Handler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	registerPluginRoutes(r, h)
	return r
}

func registerPluginRoutes(r *gin.Engine, h *plugin.Handler) {
	r.Any("/plugins/:code/proxy/*path", h.Proxy)
	r.GET("/plugins/:code/context", h.Context)
	r.POST("/plugins/:code/quota/consume", h.Consume)
	r.GET("/plugins/:code/instance", h.Instance)
	r.POST("/plugins/:code/restart", h.Restart)
}

func expectPluginStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status=%d want=%d body=%s", w.Code, want, w.Body.String())
	}
}

func TestPluginHandlers(t *testing.T) {
	mod, appSvc, platformCtx, tenantCtx := setupPlugin(t)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("X-Backend-Path", r.URL.Path)
		_, _ = fmt.Fprintf(w, `{"tenant":"%s","code":"%s"}`, r.Header.Get("X-CS-Tenant-Id"), r.Header.Get("X-CS-App-Code"))
	}))
	defer backend.Close()

	view, err := appSvc.Save(platformCtx, "", app.Input{
		Code: "handler-app", Name: "接口插件", Status: app.StatusPublished, Version: "1.0.0",
		Manifest: map[string]any{"runtime": "http", "baseUrl": backend.URL, "dailyQuota": 2},
	})
	if err != nil {
		t.Fatalf("save app: %v", err)
	}
	if _, err := appSvc.Install(tenantCtx, view.ID, map[string]any{"city": "上海"}); err != nil {
		t.Fatalf("install: %v", err)
	}

	// 无安装记录的应用。
	if _, err := appSvc.Save(platformCtx, "", app.Input{
		Code: "idle-app", Name: "未安装", Status: app.StatusPublished, Version: "1.0.0",
		Manifest: map[string]any{"runtime": "none"},
	}); err != nil {
		t.Fatalf("save idle app: %v", err)
	}

	h := plugin.NewHandler(appSvc, mod.Host(), nil, nil)
	r := newPluginEngine(h)
	noTenant := context.Background()

	// 代理：成功与各失败分支。成功路径需要真实 ResponseWriter 支持 CloseNotify。
	gateway := httptest.NewServer(newPluginEngine(h))
	defer gateway.Close()
	resp, err := http.Get(gateway.URL + "/plugins/handler-app/proxy/echo?q=1")
	if err != nil {
		t.Fatalf("proxy request: %v", err)
	}
	body := readBody(resp)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("proxy status=%d body=%s", resp.StatusCode, body)
	}
	if resp.Header.Get("X-Backend-Path") != "/echo" {
		t.Fatalf("unexpected backend path: %s", resp.Header.Get("X-Backend-Path"))
	}
	expectPluginStatus(t, doPluginRequest(r, http.MethodGet, "/plugins/idle-app/proxy/x", "", "", tenantCtx), http.StatusNotFound)
	expectPluginStatus(t, doPluginRequest(r, http.MethodGet, "/plugins/missing/proxy/x", "", "", tenantCtx), http.StatusNotFound)

	// Host API 上下文。
	token := plugin.SignToken(mod.Host().Secret(), "t1", "handler-app", time.Now().Add(time.Minute))
	w := doPluginRequest(r, http.MethodGet, "/plugins/handler-app/context", "", token, tenantCtx)
	expectPluginStatus(t, w, http.StatusOK)
	var ctxPayload struct {
		Data struct {
			AppCode  string         `json:"appCode"`
			Settings map[string]any `json:"settings"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &ctxPayload); err != nil {
		t.Fatalf("decode context: %v", err)
	}
	if ctxPayload.Data.AppCode != "handler-app" || ctxPayload.Data.Settings["city"] != "上海" {
		t.Fatalf("unexpected context payload: %+v", ctxPayload.Data)
	}
	expectPluginStatus(t, doPluginRequest(r, http.MethodGet, "/plugins/handler-app/context", "", "bad-token", tenantCtx), http.StatusUnauthorized)
	expectPluginStatus(t, doPluginRequest(newRawPluginEngine(h), http.MethodGet, "/plugins/handler-app/context", "", token, noTenant), http.StatusForbidden)
	expectPluginStatus(t, doPluginRequest(r, http.MethodGet, "/plugins/idle-app/context", "", plugin.SignToken(mod.Host().Secret(), "t1", "idle-app", time.Now().Add(time.Minute)), tenantCtx), http.StatusNotFound)

	// 额度：1 + 1 成功，第三次超额。
	for i := 0; i < 2; i++ {
		expectPluginStatus(t, doPluginRequest(r, http.MethodPost, "/plugins/handler-app/quota/consume", `{"calls":1}`, token, tenantCtx), http.StatusOK)
	}
	expectPluginStatus(t, doPluginRequest(r, http.MethodPost, "/plugins/handler-app/quota/consume", `{}`, token, tenantCtx), http.StatusTooManyRequests)
	expectPluginStatus(t, doPluginRequest(r, http.MethodPost, "/plugins/handler-app/quota/consume", `{}`, "bad", tenantCtx), http.StatusUnauthorized)
	expectPluginStatus(t, doPluginRequest(newRawPluginEngine(h), http.MethodPost, "/plugins/handler-app/quota/consume", `{}`, token, noTenant), http.StatusForbidden)

	// 实例状态与重启。
	expectPluginStatus(t, doPluginRequest(r, http.MethodGet, "/plugins/handler-app/instance", "", "", tenantCtx), http.StatusOK)
	expectPluginStatus(t, doPluginRequest(r, http.MethodGet, "/plugins/missing/instance", "", "", tenantCtx), http.StatusNotFound)
	expectPluginStatus(t, doPluginRequest(r, http.MethodPost, "/plugins/handler-app/restart", "", "", tenantCtx), http.StatusOK)
	expectPluginStatus(t, doPluginRequest(r, http.MethodPost, "/plugins/missing/restart", "", "", tenantCtx), http.StatusNotFound)

	// 非 http 运行时：代理由 404，重启为 no-op。
	noneApp, err := appSvc.Save(platformCtx, "", app.Input{
		Code: "none-app", Name: "纯前端", Status: app.StatusPublished, Version: "1.0.0",
		Manifest: map[string]any{"runtime": "none"},
	})
	if err != nil {
		t.Fatalf("save none app: %v", err)
	}
	if _, err := appSvc.Install(tenantCtx, noneApp.ID, nil); err != nil {
		t.Fatalf("install none app: %v", err)
	}
	expectPluginStatus(t, doPluginRequest(r, http.MethodPost, "/plugins/none-app/restart", "", "", tenantCtx), http.StatusOK)
	expectPluginStatus(t, doPluginRequest(r, http.MethodGet, "/plugins/none-app/proxy/x", "", "", tenantCtx), http.StatusNotFound)

	// 非法清单：代理与实例查询均报参数错误。
	badApp, err := appSvc.Save(platformCtx, "", app.Input{
		Code: "bad-manifest", Name: "坏清单", Status: app.StatusPublished, Version: "1.0.0",
		Manifest: map[string]any{"runtime": "http"},
	})
	if err != nil {
		t.Fatalf("save bad app: %v", err)
	}
	if _, err := appSvc.Install(tenantCtx, badApp.ID, nil); err != nil {
		t.Fatalf("install bad app: %v", err)
	}
	expectPluginStatus(t, doPluginRequest(r, http.MethodGet, "/plugins/bad-manifest/proxy/x", "", "", tenantCtx), http.StatusBadRequest)
	expectPluginStatus(t, doPluginRequest(r, http.MethodGet, "/plugins/bad-manifest/instance", "", "", tenantCtx), http.StatusBadRequest)

	// 后端不可达：代理返回 502。
	downApp, err := appSvc.Save(platformCtx, "", app.Input{
		Code: "down-app", Name: "不可达", Status: app.StatusPublished, Version: "1.0.0",
		Manifest: map[string]any{"runtime": "http", "baseUrl": "http://127.0.0.1:1", "timeoutSeconds": 1},
	})
	if err != nil {
		t.Fatalf("save down app: %v", err)
	}
	if _, err := appSvc.Install(tenantCtx, downApp.ID, nil); err != nil {
		t.Fatalf("install down app: %v", err)
	}
	expectPluginStatus(t, doPluginRequest(r, http.MethodGet, "/plugins/down-app/proxy/x", "", "", tenantCtx), http.StatusBadGateway)
}

func TestManifestSSRFProtection(t *testing.T) {
	t.Setenv("CS_PLUGIN_ALLOW_PRIVATE", "")
	for _, raw := range []string{
		`{"runtime":"http","baseUrl":"http://localhost:8080"}`,
		`{"runtime":"http","baseUrl":"http://127.0.0.1:8080"}`,
		`{"runtime":"http","baseUrl":"http://10.1.2.3:8080"}`,
		`{"runtime":"http","baseUrl":"http://172.16.0.1:8080"}`,
		`{"runtime":"http","baseUrl":"http://192.168.1.10:8080"}`,
		`{"runtime":"http","baseUrl":"http://169.254.1.1:8080"}`,
		`{"runtime":"http","baseUrl":"http://[::1]:8080"}`,
		`{"runtime":"http","baseUrl":"http://[fc00::1]:8080"}`,
	} {
		if _, err := plugin.ParseManifest(raw); err == nil {
			t.Fatalf("private baseUrl should be rejected: %s", raw)
		}
	}
	if _, err := plugin.ParseManifest(`{"runtime":"http","baseUrl":"http://user:pass@example.com"}`); err == nil {
		t.Fatal("baseUrl with userinfo should be rejected")
	}
	if _, err := plugin.ParseManifest(`{"runtime":"http","baseUrl":"https://api.example.com"}`); err != nil {
		t.Fatalf("public baseUrl should pass: %v", err)
	}
	// 内部服务运行方式允许内网/本机地址，无需全局放行开关。
	for _, raw := range []string{
		`{"runtime":"internal","baseUrl":"http://localhost:9001"}`,
		`{"runtime":"internal","baseUrl":"http://127.0.0.1:9001"}`,
		`{"runtime":"internal","baseUrl":"http://10.1.2.3:9001"}`,
	} {
		if _, err := plugin.ParseManifest(raw); err != nil {
			t.Fatalf("internal baseUrl should pass: %s, err=%v", raw, err)
		}
	}
	if _, err := plugin.ParseManifest(`{"runtime":"internal","baseUrl":"http://user:pass@10.0.0.1"}`); err == nil {
		t.Fatal("internal baseUrl with userinfo should be rejected")
	}
	t.Setenv("CS_PLUGIN_ALLOW_PRIVATE", "1")
	if _, err := plugin.ParseManifest(`{"runtime":"http","baseUrl":"http://127.0.0.1:9000"}`); err != nil {
		t.Fatalf("private baseUrl should pass when allowed: %v", err)
	}
}

func TestPluginModuleDefinition(t *testing.T) {
	mod, _, _, _ := setupPlugin(t)
	if mod.Name() != "plugin" || mod.Host() == nil {
		t.Fatal("plugin module metadata invalid")
	}
	if len(mod.Permissions()) != 2 {
		t.Fatalf("permissions = %d", len(mod.Permissions()))
	}
	registrar := core.NewRouteRegistrar()
	mod.RegisterRoutes(registrar)
	if len(registrar.All()) != 24 {
		t.Fatalf("plugin routes = %d", len(registrar.All()))
	}
	if err := mod.Start(context.Background()); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := mod.Stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
}

// TestPluginPlatformRouteRegistration 验证静态路由 /plugins/instances 与参数路由 /plugins/:code/* 可共存。
func TestPluginPlatformRouteRegistration(t *testing.T) {
	mod, _, _, _ := setupPlugin(t)
	registrar := core.NewRouteRegistrar()
	mod.RegisterRoutes(registrar)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	want := map[string]bool{"GET /plugins/instances": false, "GET /plugins/:code/logs": false}
	for _, item := range registrar.All() {
		if item.Audience != core.AudiencePlatform {
			continue
		}
		r.Handle(item.Route.Method, item.Route.Path, item.Route.Handler)
		if _, ok := want[item.Route.MethodPath()]; ok {
			want[item.Route.MethodPath()] = true
		}
	}
	for route, found := range want {
		if !found {
			t.Fatalf("platform route %s not registered", route)
		}
	}
}
