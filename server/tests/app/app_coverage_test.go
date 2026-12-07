package app_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	app "github.com/chongsheng-aigc/server/internal/module/app"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

const testPackageFormat = "csapp/v1"

// signPackage 复刻离线包签名算法，用于构造可通过校验的测试包。
func signPackage(pkg *app.Package) string {
	unsigned := *pkg
	unsigned.Signature = ""
	raw, _ := json.Marshal(unsigned)
	secret := strings.TrimSpace(os.Getenv("APP_PACKAGE_SECRET"))
	if secret == "" {
		secret = "cs-dev-app-package-secret"
	}
	return hmacHex(secret, string(raw))
}

func newAppEngine(svc *app.Service) *gin.Engine {
	h := app.NewHandler(svc)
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
	r.GET("/catalog", h.List)
	r.POST("/catalog", h.Save)
	r.GET("/stats", h.Stats)
	r.POST("/sync", h.Sync)
	r.POST("/registry/sync", h.RegistrySync)
	r.GET("/registry/status", h.RegistryStatus)
	r.POST("/import", h.ImportPackage)
	r.GET("/package/:id", h.ExportPackage)
	r.GET("/app/:id", h.Get)
	r.PUT("/app/:id", h.Save)
	r.DELETE("/app/:id", h.Delete)
	r.GET("/market", h.Market)
	r.GET("/installed", h.Installed)
	r.POST("/install/:id", h.Install)
	r.PUT("/settings/:id", h.UpdateSettings)
	r.POST("/status/:id", h.SetStatus)
	r.DELETE("/uninstall/:id", h.Uninstall)
	r.GET("/site/apps", h.PublicEnabled)
	return r
}

func doAppRequest(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func expectAppStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status=%d want=%d body=%s", w.Code, want, w.Body.String())
	}
}

func decodeAppData(t *testing.T, w *httptest.ResponseRecorder, out any) {
	t.Helper()
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
	if out == nil {
		return
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		t.Fatalf("decode data %q: %v", string(env.Data), err)
	}
}

func TestAppCatalogManagement(t *testing.T) {
	svc, ctx := setupApp(t)
	if svc.DB() == nil {
		t.Fatal("db accessor nil")
	}

	if _, err := svc.Save(ctx, "", app.Input{Code: "x"}); err == nil {
		t.Fatal("empty name should fail")
	}
	if _, err := svc.Save(ctx, "", app.Input{Name: "无标识"}); err == nil {
		t.Fatal("empty code should fail")
	}
	entitled := false
	view, err := svc.Save(ctx, "", app.Input{
		Code: "custom-app", Name: "自定义应用", Category: "效率", Summary: "摘要",
		Icon: "Star", Source: app.SourcePrivate, Settings: []app.SettingField{{Key: "k", Label: "K", Default: "v"}},
		Entitled: &entitled, EntitleNote: "未采购",
	})
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	if view.Entitled || view.Version != "1.0.0" || view.Status != app.StatusPublished || view.Source != app.SourcePrivate {
		t.Fatalf("defaults unexpected: %+v", view.App)
	}
	if _, err := svc.Save(ctx, "", app.Input{Code: "custom-app", Name: "重复"}); err == nil {
		t.Fatal("duplicate code should fail")
	}

	updated, err := svc.Save(ctx, view.ID, app.Input{Name: "改名应用", Source: app.SourcePrivate})
	if err != nil {
		t.Fatalf("update app: %v", err)
	}
	if updated.Code != "custom-app" || updated.Name != "改名应用" {
		t.Fatalf("update result unexpected: %+v", updated.App)
	}
	if _, err := svc.Save(ctx, "missing", app.Input{Name: "x"}); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("update missing should 404: %v", err)
	}

	list, err := svc.List(ctx)
	if err != nil || len(list) != 7 {
		t.Fatalf("list: len=%d err=%v", len(list), err)
	}
	got, err := svc.Get(ctx, view.ID)
	if err != nil || got.Code != "custom-app" {
		t.Fatalf("get: %+v err=%v", got, err)
	}
	if _, err := svc.Get(ctx, "missing"); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("get missing should 404: %v", err)
	}
	byCode, err := svc.FindByCode(ctx, "custom-app")
	if err != nil || byCode.ID != view.ID {
		t.Fatalf("find by code: %+v err=%v", byCode, err)
	}
	if _, err := svc.FindByCode(ctx, "missing"); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("find missing should 404: %v", err)
	}

	// 官方目录重复同步与配置声明补齐。
	if _, err := svc.SyncOfficial(ctx); err != nil {
		t.Fatalf("sync official again: %v", err)
	}
	var target app.App
	if err := svc.DB().Where("code = ?", "ai-drawing").First(&target).Error; err != nil {
		t.Fatalf("load app: %v", err)
	}
	if err := svc.DB().Model(&app.App{}).Where("id = ?", target.ID).Update("settings_schema", "[]").Error; err != nil {
		t.Fatalf("clear settings: %v", err)
	}
	count, err := svc.SyncOfficial(ctx)
	if err != nil || count == 0 {
		t.Fatalf("sync should backfill settings: count=%d err=%v", count, err)
	}

	stats, err := svc.Stats(ctx)
	if err != nil || len(stats) != 7 {
		t.Fatalf("stats: len=%d err=%v", len(stats), err)
	}
	if err := svc.Delete(ctx, view.ID); err == nil {
		t.Fatal("published app should not be deleted")
	}
	if err := svc.DB().Model(&app.App{}).Where("id = ?", view.ID).Update("status", app.StatusOffline).Error; err != nil {
		t.Fatalf("offline app: %v", err)
	}
	if err := svc.Delete(ctx, view.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := svc.Delete(ctx, "missing"); err != nil {
		t.Fatalf("delete missing should be idempotent: %v", err)
	}
}

// TestAppImportZip 校验插件 zip 包导入：解压落盘、写入目录、同 code 升级、缺清单拒绝。
func TestAppImportZip(t *testing.T) {
	svc, ctx := setupApp(t)
	root := t.TempDir()
	svc.SetStorageRoot(root)

	build := func(manifest, module string) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		files := map[string]string{"module.mjs": module}
		if manifest != "" {
			files["manifest.json"] = manifest
		}
		for name, body := range files {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatalf("zip create: %v", err)
			}
			_, _ = w.Write([]byte(body))
		}
		if err := zw.Close(); err != nil {
			t.Fatalf("zip close: %v", err)
		}
		return buf.Bytes()
	}

	row, action, err := svc.ImportZip(ctx, build(`{"code":"zip-app","name":"Zip 应用","version":"1.0.0","runtime":"none"}`, "export default 1"))
	if err != nil || action != "created" || row.Code != "zip-app" {
		t.Fatalf("import zip: action=%s row=%+v err=%v", action, row, err)
	}
	if row.EntryPath != "/storage/apps/zip-app/module.mjs" {
		t.Fatalf("unexpected entry path: %s", row.EntryPath)
	}
	if _, err := os.Stat(filepath.Join(root, "apps", "zip-app", "module.mjs")); err != nil {
		t.Fatalf("module.mjs not extracted: %v", err)
	}
	if _, action, err = svc.ImportZip(ctx, build(`{"code":"zip-app","name":"Zip 应用","version":"1.1.0","runtime":"none"}`, "export default 2")); err != nil || action != "upgraded" {
		t.Fatalf("upgrade zip: action=%s err=%v", action, err)
	}
	if _, _, err := svc.ImportZip(ctx, build(`{"name":"缺少 code"}`, "")); err == nil {
		t.Fatal("zip without code should fail")
	}
	if _, _, err := svc.ImportZip(ctx, build("", "")); err == nil {
		t.Fatal("zip without manifest should fail")
	}
}

func TestAppInstallLifecycle(t *testing.T) {
	svc, ctx := setupApp(t)
	entitled := false
	market, err := svc.Market(ctx)
	if err != nil || len(market) != 6 {
		t.Fatalf("market: len=%d err=%v", len(market), err)
	}
	chat := pickApp(t, market, "ai-chat")
	if _, err := svc.Install(ctx, "missing", nil); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("install missing app should 404: %v", err)
	}
	view, err := svc.Install(ctx, chat.ID, nil)
	if err != nil || view.Install == nil {
		t.Fatalf("install: %+v err=%v", view, err)
	}
	// 空配置（nil map）应自动套用默认值而不是 panic。
	if view.Install.Settings["welcome"] != "有什么可以帮你？" {
		t.Fatalf("install with nil settings should apply defaults: %+v", view.Install)
	}
	installID := view.Install.ID
	if _, err := svc.Install(ctx, chat.ID, map[string]any{"welcome": "你好"}); err != nil {
		t.Fatalf("reinstall should update: %v", err)
	}
	install, err := svc.UpdateSettings(ctx, installID, map[string]any{"welcome": "你好呀"})
	if err != nil || install.Settings["welcome"] != "你好呀" {
		t.Fatalf("update settings: %+v err=%v", install, err)
	}
	if _, err := svc.UpdateSettings(ctx, "missing", nil); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("update missing install should 404: %v", err)
	}
	if _, err := svc.SetStatus(ctx, installID, "bogus"); err == nil {
		t.Fatal("invalid status should fail")
	}
	if _, err := svc.SetStatus(ctx, installID, app.InstallDisabled); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := svc.EnabledInstallByCode(ctx, "ai-chat"); err == nil {
		t.Fatal("disabled install should not be enabled")
	}
	if _, err := svc.EnabledInstallByCode(ctx, "missing"); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("unknown app should 404: %v", err)
	}
	apps, err := svc.EnabledApps(ctx)
	if err != nil || len(apps) != 0 {
		t.Fatalf("no enabled apps expected: %d err=%v", len(apps), err)
	}
	installed, err := svc.Installed(ctx)
	if err != nil || len(installed) != 1 {
		t.Fatalf("installed: %d err=%v", len(installed), err)
	}

	if _, err := svc.SetStatus(ctx, installID, app.InstallEnabled); err != nil {
		t.Fatalf("enable: %v", err)
	}
	enabled, err := svc.EnabledInstallByCode(ctx, "ai-chat")
	if err != nil || enabled.Install == nil {
		t.Fatalf("enabled install view: %+v err=%v", enabled, err)
	}

	// 下架后不可安装、不可启用。
	offline := app.StatusOffline
	if _, err := svc.Save(ctx, chat.ID, app.Input{Name: chat.Name, Code: chat.Code, Status: offline}); err != nil {
		t.Fatalf("offline app: %v", err)
	}
	if _, err := svc.EnabledInstallByCode(ctx, "ai-chat"); err == nil {
		t.Fatal("offline app should fail enabled lookup")
	}
	if _, err := svc.Install(ctx, chat.ID, nil); err == nil {
		t.Fatal("offline app should not install")
	}
	// 重新上架但取消授权。
	if _, err := svc.Save(ctx, chat.ID, app.Input{Name: chat.Name, Code: chat.Code, Entitled: &entitled, EntitleNote: "授权到期"}); err != nil {
		t.Fatalf("revoke entitlement: %v", err)
	}
	if _, err := svc.EnabledInstallByCode(ctx, "ai-chat"); err == nil {
		t.Fatal("unentitled app should fail enabled lookup")
	}
	if _, err := svc.SetStatus(ctx, installID, app.InstallEnabled); err == nil {
		t.Fatal("unentitled app should not enable")
	}
	if _, err := svc.Install(ctx, chat.ID, nil); err == nil {
		t.Fatal("unentitled app should not install")
	}
	apps, err = svc.EnabledApps(ctx)
	if err != nil || len(apps) != 0 {
		t.Fatalf("unentitled app should be hidden: %d err=%v", len(apps), err)
	}

	if err := svc.Uninstall(ctx, installID); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if err := svc.Uninstall(ctx, installID); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("uninstall twice should 404: %v", err)
	}
}

func TestAppPackages(t *testing.T) {
	svc, ctx := setupApp(t)
	market, err := svc.Market(ctx)
	if err != nil || len(market) == 0 {
		t.Fatalf("market: %v", err)
	}
	appRow := market[0]
	pkg, err := svc.ExportPackage(ctx, appRow.ID)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if err := app.VerifyPackage(pkg); err != nil {
		t.Fatalf("verify exported package: %v", err)
	}
	if _, err := svc.ExportPackage(ctx, "missing"); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("export missing should 404: %v", err)
	}

	tampered := *pkg
	tampered.Name = "被篡改"
	if err := app.VerifyPackage(&tampered); err == nil {
		t.Fatal("tampered package should fail verification")
	}
	if err := app.VerifyPackage(nil); err == nil {
		t.Fatal("nil package should fail")
	}
	badFormat := *pkg
	badFormat.Format = "v0"
	if err := app.VerifyPackage(&badFormat); err == nil {
		t.Fatal("bad format should fail")
	}

	imported := app.Package{
		Format: testPackageFormat, Code: "imported-app", Name: "导入应用", Version: "2.0.0",
		Summary: "来自离线包", Settings: []app.SettingField{{Key: "k", Label: "K"}},
	}
	imported.Signature = signPackage(&imported)
	row, action, err := svc.ImportPackage(ctx, &imported)
	if err != nil || action != "created" || row.Code != "imported-app" {
		t.Fatalf("import create: action=%s row=%+v err=%v", action, row, err)
	}
	imported.Version = "2.1.0"
	imported.Settings = nil
	imported.Signature = signPackage(&imported)
	row, action, err = svc.ImportPackage(ctx, &imported)
	if err != nil || action != "upgraded" || row.Version != "2.1.0" {
		t.Fatalf("import upgrade: action=%s row=%+v err=%v", action, row, err)
	}
	missingCode := app.Package{Format: testPackageFormat, Name: "缺标识"}
	missingCode.Signature = signPackage(&missingCode)
	if _, _, err := svc.ImportPackage(ctx, &missingCode); err == nil {
		t.Fatal("package without code should fail")
	}
	if _, _, err := svc.ImportPackage(ctx, &tampered); err == nil {
		t.Fatal("tampered package should not import")
	}
}

func TestAppRegistrySync(t *testing.T) {
	svc, ctx := setupApp(t)
	secret := "registry-secret"
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits == 3 {
			http.Error(w, "registry down", http.StatusInternalServerError)
			return
		}
		version := "1.0.0"
		if hits == 2 {
			version = "1.1.0"
		}
		catalog := app.RegistryCatalog{
			Format: testRegistryFormat, Version: "v1", Cursor: "c1", SiteStatus: "active",
			Apps: []app.RegistryApp{{
				Code: "remote-app", Name: "远程应用", Version: version,
				Settings: []app.SettingField{{Key: "k", Label: "K", Default: "v"}},
			}},
		}
		if hits == 2 {
			catalog.Deleted = []string{"short-video"}
		}
		unsigned := catalog
		unsigned.Signature = ""
		raw, _ := json.Marshal(unsigned)
		catalog.Signature = hmacHex(secret, string(raw))
		_ = json.NewEncoder(w).Encode(catalog)
	}))
	defer server.Close()

	cacheDir := t.TempDir()
	t.Setenv("CS_MARKET_REGISTRY_URL", server.URL)
	t.Setenv("CS_MARKET_SITE_ID", "site-1")
	t.Setenv("CS_MARKET_SITE_LICENSE", "license-123456")
	t.Setenv("CS_MARKET_REGISTRY_SECRET", secret)
	t.Setenv("CS_MARKET_CACHE_DIR", cacheDir)
	t.Setenv("CS_MARKET_REGISTRY_TIMEOUT", "2s")

	result, err := svc.SyncRegistry(ctx)
	if err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if result.Source != "remote" || result.Synced != 1 {
		t.Fatalf("unexpected first sync: %+v", result)
	}
	status := svc.RegistryStatus()
	if !status.Configured || status.Activation != "active" || status.LastSyncAt == "" {
		t.Fatalf("unexpected registry status: %+v", status)
	}

	result, err = svc.SyncRegistry(ctx)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	// 内置应用不允许被远程目录下架，因此 Deleted 为 0，但增量同步仍应生效。
	if result.Synced != 1 || result.Deleted != 0 || !result.Incremental {
		t.Fatalf("unexpected second sync: %+v", result)
	}
	var remote app.App
	if err := svc.DB().Where("code = ?", "remote-app").First(&remote).Error; err != nil {
		t.Fatalf("remote app missing: %v", err)
	}
	if remote.Version != "1.1.0" {
		t.Fatalf("remote app not upgraded: %+v", remote)
	}

	result, err = svc.SyncRegistry(ctx)
	if err != nil {
		t.Fatalf("cache fallback sync: %v", err)
	}
	if result.Source != "cache" || result.Warning == "" {
		t.Fatalf("expected cache fallback: %+v", result)
	}

	t.Setenv("CS_MARKET_REGISTRY_SECRET", "")
	if _, err := svc.SyncRegistry(ctx); err == nil {
		t.Fatal("unconfigured registry should fail")
	}
	if st := svc.RegistryStatus(); st.Activation != "unconfigured" {
		t.Fatalf("activation should be unconfigured: %+v", st)
	}
}

func TestAppHandlers(t *testing.T) {
	svc, ctx := setupApp(t)
	_ = ctx
	r := newAppEngine(svc)
	t.Setenv("CS_MARKET_REGISTRY_URL", "")
	t.Setenv("CS_MARKET_REGISTRY_SECRET", "")

	expectAppStatus(t, doAppRequest(r, http.MethodPost, "/catalog", `{"name":""}`), http.StatusBadRequest)
	w := doAppRequest(r, http.MethodPost, "/catalog", `{"code":"handler-app","name":"接口应用","category":"效率","source":"private"}`)
	expectAppStatus(t, w, http.StatusOK)
	var created app.View
	decodeAppData(t, w, &created)

	expectAppStatus(t, doAppRequest(r, http.MethodGet, "/catalog", ""), http.StatusOK)
	expectAppStatus(t, doAppRequest(r, http.MethodGet, "/stats", ""), http.StatusOK)
	expectAppStatus(t, doAppRequest(r, http.MethodPost, "/sync", ""), http.StatusOK)
	expectAppStatus(t, doAppRequest(r, http.MethodPost, "/registry/sync", ""), http.StatusBadRequest)
	expectAppStatus(t, doAppRequest(r, http.MethodGet, "/registry/status", ""), http.StatusOK)

	expectAppStatus(t, doAppRequest(r, http.MethodPost, "/import", `{bad`), http.StatusBadRequest)
	pkg := app.Package{Format: testPackageFormat, Code: "api-imported", Name: "接口导入"}
	pkg.Signature = signPackage(&pkg)
	raw, _ := json.Marshal(pkg)
	expectAppStatus(t, doAppRequest(r, http.MethodPost, "/import", string(raw)), http.StatusOK)

	expectAppStatus(t, doAppRequest(r, http.MethodGet, "/app/"+created.ID, ""), http.StatusOK)
	expectAppStatus(t, doAppRequest(r, http.MethodGet, "/app/missing", ""), http.StatusNotFound)
	expectAppStatus(t, doAppRequest(r, http.MethodPut, "/app/"+created.ID, `{"name":"接口改名","source":"private"}`), http.StatusOK)
	expectAppStatus(t, doAppRequest(r, http.MethodGet, "/package/"+created.ID, ""), http.StatusOK)
	expectAppStatus(t, doAppRequest(r, http.MethodGet, "/package/missing", ""), http.StatusNotFound)

	market := doAppRequest(r, http.MethodGet, "/market", "")
	expectAppStatus(t, market, http.StatusOK)
	var marketList []app.View
	decodeAppData(t, market, &marketList)
	var chatID string
	for _, item := range marketList {
		if item.Code == "ai-chat" {
			chatID = item.ID
		}
	}
	if chatID == "" {
		t.Fatal("chat app missing in market")
	}
	expectAppStatus(t, doAppRequest(r, http.MethodGet, "/installed", ""), http.StatusOK)
	expectAppStatus(t, doAppRequest(r, http.MethodPost, "/install/missing", ""), http.StatusNotFound)
	w = doAppRequest(r, http.MethodPost, "/install/"+chatID, `{"settings":{}}`)
	expectAppStatus(t, w, http.StatusOK)
	var installed app.View
	decodeAppData(t, w, &installed)
	if installed.Install == nil {
		t.Fatalf("install handler returned no install: %+v", installed)
	}
	expectAppStatus(t, doAppRequest(r, http.MethodPut, "/settings/"+installed.Install.ID, `{"settings":{"welcome":"你好"}}`), http.StatusOK)
	expectAppStatus(t, doAppRequest(r, http.MethodPut, "/settings/missing", `{"settings":{}}`), http.StatusNotFound)
	expectAppStatus(t, doAppRequest(r, http.MethodPost, "/status/"+installed.Install.ID, `{}`), http.StatusBadRequest)
	expectAppStatus(t, doAppRequest(r, http.MethodPost, "/status/"+installed.Install.ID, `{"status":"disabled"}`), http.StatusOK)
	expectAppStatus(t, doAppRequest(r, http.MethodGet, "/site/apps", ""), http.StatusOK)
	expectAppStatus(t, doAppRequest(r, http.MethodDelete, "/uninstall/"+installed.Install.ID, ""), http.StatusOK)
	expectAppStatus(t, doAppRequest(r, http.MethodDelete, "/uninstall/missing", ""), http.StatusNotFound)
	expectAppStatus(t, doAppRequest(r, http.MethodDelete, "/app/"+created.ID, ""), http.StatusBadRequest)
	if err := svc.DB().Model(&app.App{}).Where("id = ?", created.ID).Update("status", app.StatusOffline).Error; err != nil {
		t.Fatalf("offline created app: %v", err)
	}
	expectAppStatus(t, doAppRequest(r, http.MethodDelete, "/app/"+created.ID, ""), http.StatusOK)
}

func TestAppModuleDefinition(t *testing.T) {
	svc, _ := setupApp(t)
	db := svc.DB()
	mod := app.NewModule(db)
	if mod.Name() != "app" || mod.Service() == nil {
		t.Fatal("app module metadata invalid")
	}
	if len(mod.Permissions()) != 8 || len(mod.Menus()) != 4 {
		t.Fatalf("permissions/menus unexpected: %d/%d", len(mod.Permissions()), len(mod.Menus()))
	}
	registrar := core.NewRouteRegistrar()
	mod.RegisterRoutes(registrar)
	if len(registrar.All()) < 15 {
		t.Fatalf("app routes missing: %d", len(registrar.All()))
	}
	if err := mod.Start(context.Background()); err != nil {
		t.Fatalf("module start: %v", err)
	}
	if err := mod.Stop(context.Background()); err != nil {
		t.Fatalf("module stop: %v", err)
	}
}

func TestManifestPermissions(t *testing.T) {
	svc, ctx := setupApp(t)
	if _, err := svc.Save(ctx, "", app.Input{
		Code: "perm-app", Name: "权限应用", Status: app.StatusPublished,
		Manifest: map[string]any{"permissions": []string{"plugin:perm:b", "plugin:perm:a", " plugin:perm:a "}},
	}); err != nil {
		t.Fatalf("save app: %v", err)
	}
	perms, err := svc.ManifestPermissions(ctx)
	if err != nil {
		t.Fatalf("manifest permissions: %v", err)
	}
	if len(perms) != 2 {
		t.Fatalf("permissions = %+v", perms)
	}
	if perms[0].Code != "plugin:perm:a" || perms[1].Code != "plugin:perm:b" {
		t.Fatalf("permissions should be deduped and sorted: %+v", perms)
	}
	for _, p := range perms {
		if p.Name != p.Code || p.Module != "app" || p.Type != "api" {
			t.Fatalf("unexpected permission shape: %+v", p)
		}
	}

	called := 0
	svc.SetPermissionSyncer(func(context.Context) error {
		called++
		return nil
	})
	if _, err := svc.Save(ctx, "", app.Input{
		Code: "perm-app-2", Name: "权限应用二", Status: app.StatusPublished,
		Manifest: map[string]any{"permissions": []string{"plugin:perm:c"}},
	}); err != nil {
		t.Fatalf("save app with syncer: %v", err)
	}
	if called == 0 {
		t.Fatal("permission syncer should be called after save")
	}
}
