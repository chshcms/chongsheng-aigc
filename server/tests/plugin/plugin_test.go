package plugin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/app"
	"github.com/chongsheng-aigc/server/internal/module/plugin"
	"github.com/gin-gonic/gin"
)

func setupPlugin(t *testing.T) (*plugin.Module, *app.Service, context.Context, context.Context) {
	t.Helper()
	// 单元测试后端固定监听 127.0.0.1，需显式允许内网地址。
	t.Setenv("CS_PLUGIN_ALLOW_PRIVATE", "1")
	gin.SetMode(gin.TestMode)
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	appMod := app.NewModule(db)
	pluginMod := plugin.NewModule(db, appMod.Service(), nil, nil)
	if _, err := database.Migrate(context.Background(), db, []core.Module{appMod, pluginMod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	platformCtx := core.WithPlatform(context.Background())
	tenantCtx := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t1", Code: "alpha", Name: "Alpha", Mode: "shared", AIMode: "platform",
	})
	return pluginMod, appMod.Service(), platformCtx, tenantCtx
}

func TestManifestParseAndTableIsolation(t *testing.T) {
	t.Setenv("CS_PLUGIN_ALLOW_PRIVATE", "1")
	m, err := plugin.ParseManifest("")
	if err != nil || m.Runtime != plugin.RuntimeNone {
		t.Fatalf("default manifest: %+v (%v)", m, err)
	}
	if _, err := plugin.ParseManifest(`{"runtime":"wasm"}`); err == nil {
		t.Fatalf("expected unsupported runtime rejected")
	}
	if _, err := plugin.ParseManifest(`{"runtime":"http"}`); err == nil {
		t.Fatalf("expected missing baseUrl rejected")
	}
	m, err = plugin.ParseManifest(`{"runtime":"http","baseUrl":"http://127.0.0.1:9001/","materials":[{"type":"weather.card","label":"天气卡片"}]}`)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if m.BaseURL != "http://127.0.0.1:9001" || m.HealthPath != "/healthz" || len(m.Materials) != 1 {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	if plugin.TablePrefix("Weather-App!") != "ext_weatherapp_" {
		t.Fatalf("unexpected prefix: %s", plugin.TablePrefix("Weather-App!"))
	}
	if err := plugin.ValidateTable("weather", "ext_weather_notes"); err != nil {
		t.Fatalf("own table should pass: %v", err)
	}
	if err := plugin.ValidateTable("weather", "ext_other_notes"); err == nil {
		t.Fatalf("expected cross-app table rejected")
	}
	if err := plugin.ValidateTable("weather", "users"); err == nil {
		t.Fatalf("expected host table rejected")
	}
}

func TestProxyAndHostAPI(t *testing.T) {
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
		Code: "weather-app", Name: "天气助手", Status: app.StatusPublished, Version: "1.0.0",
		EntryPath: "index.html",
		Manifest: map[string]any{
			"runtime": "http", "baseUrl": backend.URL, "dailyQuota": 2,
			"materials": []map[string]any{{"type": "weather.card", "label": "天气卡片"}},
		},
	})
	if err != nil {
		t.Fatalf("save app: %v", err)
	}
	if _, err := appSvc.Install(tenantCtx, view.ID, map[string]any{"city": "上海"}); err != nil {
		t.Fatalf("install: %v", err)
	}

	h := plugin.NewHandler(appSvc, mod.Host(), nil, nil)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(tenantCtx)
		c.Next()
	})
	r.Any("/plugins/:code/proxy/*path", h.Proxy)
	r.GET("/plugins/:code/context", h.Context)
	gateway := httptest.NewServer(r)
	defer gateway.Close()

	resp, err := http.Get(gateway.URL + "/plugins/weather-app/proxy/echo?q=1")
	if err != nil {
		t.Fatalf("proxy request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body := readBody(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("proxy status=%d body=%s", resp.StatusCode, body)
	}
	if resp.Header.Get("X-Backend-Path") != "/echo" {
		t.Fatalf("unexpected backend path: %s", resp.Header.Get("X-Backend-Path"))
	}
	if !strings.Contains(body, `"tenant":"t1"`) || !strings.Contains(body, `"code":"weather-app"`) {
		t.Fatalf("missing injected headers: %s", body)
	}

	token := plugin.SignToken(mod.Host().Secret(), "t1", "weather-app", time.Now().Add(time.Minute))
	req, _ := http.NewRequest(http.MethodGet, gateway.URL+"/plugins/weather-app/context", nil)
	req.Header.Set("X-CS-Plugin-Token", token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("context request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw := readBody(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("context status=%d body=%s", resp.StatusCode, raw)
	}
	var payload struct {
		Data struct {
			Settings map[string]any `json:"settings"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if payload.Data.Settings["city"] != "上海" {
		t.Fatalf("unexpected settings: %+v", payload.Data.Settings)
	}

	bad := plugin.SignToken(mod.Host().Secret(), "t2", "weather-app", time.Now().Add(time.Minute))
	if err := plugin.VerifyToken(mod.Host().Secret(), bad, "t1", "weather-app"); err == nil {
		t.Fatalf("expected cross-tenant token rejected")
	}
	expired := plugin.SignToken(mod.Host().Secret(), "t1", "weather-app", time.Now().Add(-time.Minute))
	if err := plugin.VerifyToken(mod.Host().Secret(), expired, "t1", "weather-app"); err == nil {
		t.Fatalf("expected expired token rejected")
	}
}

func TestQuotaAndEntitlement(t *testing.T) {
	_, appSvc, platformCtx, tenantCtx := setupPlugin(t)
	db := appSvc.DB()
	ctx := tenantCtx
	for i := 0; i < 2; i++ {
		if _, _, err := plugin.ConsumeQuota(ctx, db, "weather-app", 2, 1); err != nil {
			t.Fatalf("consume #%d: %v", i+1, err)
		}
	}
	if _, _, err := plugin.ConsumeQuota(ctx, db, "weather-app", 2, 1); err == nil {
		t.Fatalf("expected quota exceeded")
	}
	if used, limit, err := plugin.ConsumeQuota(ctx, db, "unlimited-app", 0, 5); err != nil || used != 0 || limit != 0 {
		t.Fatalf("unlimited quota: used=%d limit=%d err=%v", used, limit, err)
	}

	entitled := false
	view, err := appSvc.Save(platformCtx, "", app.Input{
		Code: "paid-app", Name: "付费应用", Status: app.StatusPublished, Version: "1.0.0",
		Entitled: &entitled, EntitleNote: "站点未购买该应用",
	})
	if err != nil {
		t.Fatalf("save app: %v", err)
	}
	if _, err := appSvc.Install(tenantCtx, view.ID, nil); err == nil || !strings.Contains(err.Error(), "未授权") {
		t.Fatalf("expected unauthorized install rejected, got %v", err)
	}

	if err := plugin.ValidateTable("paid-app", "ext_paidapp_data"); err != nil {
		t.Fatalf("own table should pass: %v", err)
	}
}

func readBody(resp *http.Response) string {
	raw, _ := io.ReadAll(resp.Body)
	return string(raw)
}
