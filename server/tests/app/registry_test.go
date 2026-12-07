package app_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	app "github.com/chongsheng-aigc/server/internal/module/app"
)

const testRegistryFormat = "cs-market-catalog/v1"

// hmacHex 与官方 Registry 签名算法一致，供测试构造合法目录。
func hmacHex(secret, payload string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func testRegistryCatalog(t *testing.T) *app.RegistryCatalog {
	t.Helper()
	return &app.RegistryCatalog{
		Format:   testRegistryFormat,
		Version:  "2026.11.18",
		IssuedAt: "2026-11-18T00:00:00Z",
		Apps: []app.RegistryApp{
			{
				Code: "registry-demo", Name: "Registry 示例应用", Icon: "Star",
				Category: "效率", Author: "崇胜 AIGC 官方", Version: "1.2.0",
				Summary: "来自官方 Registry 的示例应用。", EntryPath: "/chat",
				Settings: []app.SettingField{{Key: "mode", Label: "模式", Type: "text", Default: "auto"}},
			},
		},
	}
}

func signTestCatalog(t *testing.T, catalog *app.RegistryCatalog, secret string) {
	t.Helper()
	unsigned := *catalog
	unsigned.Signature = ""
	raw, err := json.Marshal(unsigned)
	if err != nil {
		t.Fatalf("marshal catalog: %v", err)
	}
	catalog.Signature = hmacHex(secret, string(raw))
}

func TestSyncRegistryFromRemote(t *testing.T) {
	svc, ctx := setupApp(t)
	secret := "test-registry-secret"
	cacheDir := t.TempDir()

	catalog := testRegistryCatalog(t)
	signTestCatalog(t, catalog, secret)

	var gotSite, gotLicense, gotSignature string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSite = r.URL.Query().Get("siteId")
		gotLicense = r.URL.Query().Get("license")
		gotSignature = r.Header.Get("X-CS-Signature")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(catalog)
	}))
	defer srv.Close()

	t.Setenv("CS_MARKET_REGISTRY_URL", srv.URL)
	t.Setenv("CS_MARKET_REGISTRY_SECRET", secret)
	t.Setenv("CS_MARKET_SITE_ID", "site-alpha")
	t.Setenv("CS_MARKET_SITE_LICENSE", "license-001")
	t.Setenv("CS_MARKET_CACHE_DIR", cacheDir)

	result, err := svc.SyncRegistry(ctx)
	if err != nil {
		t.Fatalf("sync registry: %v", err)
	}
	if result.Source != "remote" || result.Synced != 1 || result.Total != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if gotSite != "site-alpha" || gotLicense != "license-001" || gotSignature == "" {
		t.Fatalf("registry request headers missing: site=%q license=%q signature=%q", gotSite, gotLicense, gotSignature)
	}
	market, err := svc.Market(ctx)
	if err != nil {
		t.Fatalf("market: %v", err)
	}
	var found *app.View
	for i := range market {
		if market[i].Code == "registry-demo" {
			found = &market[i]
		}
	}
	if found == nil {
		t.Fatalf("registry app not synced")
	}
	if found.Source != app.SourceOfficial || found.Version != "1.2.0" {
		t.Fatalf("unexpected app: %+v", found)
	}
	status := svc.RegistryStatus()
	if !status.Configured || status.LastSyncAt == "" || status.Source != "remote" || status.Apps != 1 {
		t.Fatalf("unexpected status: %+v", status)
	}
	if status.CachedAt == "" {
		t.Fatalf("expected cache file written")
	}
}

func TestSyncRegistryFallsBackToCache(t *testing.T) {
	svc, ctx := setupApp(t)
	secret := "test-registry-secret"
	cacheDir := filepath.Join(t.TempDir(), "cache")

	catalog := testRegistryCatalog(t)
	signTestCatalog(t, catalog, secret)
	var tampered atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := *catalog
		if tampered.Load() {
			body.Signature = "deadbeef"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}))
	defer srv.Close()

	t.Setenv("CS_MARKET_REGISTRY_URL", srv.URL)
	t.Setenv("CS_MARKET_REGISTRY_SECRET", secret)
	t.Setenv("CS_MARKET_CACHE_DIR", cacheDir)

	// 第一次远程正常，写入本地缓存。
	if _, err := svc.SyncRegistry(ctx); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	// 第二次远程签名被篡改，应回退缓存。
	tampered.Store(true)
	result, err := svc.SyncRegistry(ctx)
	if err != nil {
		t.Fatalf("fallback sync: %v", err)
	}
	if result.Source != "cache" || result.Warning == "" {
		t.Fatalf("expected cache fallback, got %+v", result)
	}
	status := svc.RegistryStatus()
	if status.Source != "cache" || status.LastWarning == "" || status.LastError != "" {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestSyncRegistryRejectsUnsignedWithoutCache(t *testing.T) {
	svc, ctx := setupApp(t)
	secret := "test-registry-secret"
	catalog := testRegistryCatalog(t)
	signTestCatalog(t, catalog, secret)
	catalog.Signature = "deadbeef"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(catalog)
	}))
	defer srv.Close()

	t.Setenv("CS_MARKET_REGISTRY_URL", srv.URL)
	t.Setenv("CS_MARKET_REGISTRY_SECRET", secret)
	t.Setenv("CS_MARKET_CACHE_DIR", filepath.Join(t.TempDir(), "empty"))

	if _, err := svc.SyncRegistry(ctx); err == nil {
		t.Fatalf("expected signature failure")
	}
	status := svc.RegistryStatus()
	if status.LastError == "" {
		t.Fatalf("expected last error recorded")
	}
}

func TestSyncRegistryRequiresConfig(t *testing.T) {
	svc, _ := setupApp(t)
	t.Setenv("CS_MARKET_REGISTRY_URL", "")
	t.Setenv("CS_MARKET_REGISTRY_SECRET", "")
	if _, err := svc.SyncRegistry(context.Background()); err == nil {
		t.Fatalf("expected config error")
	}
	if status := svc.RegistryStatus(); status.Configured {
		t.Fatalf("expected unconfigured status")
	}
}

func TestSyncRegistryIncrementalAndEntitlement(t *testing.T) {
	svc, ctx := setupApp(t)
	secret := "test-registry-secret"
	denied := false
	full := &app.RegistryCatalog{
		Format: testRegistryFormat, Version: "1.0.0", IssuedAt: "2026-11-18T00:00:00Z", Cursor: "c1",
		Apps: []app.RegistryApp{
			{Code: "incremental-demo", Name: "增量示例", Version: "1.0.0", Category: "效率"},
			{Code: "removed-demo", Name: "将下架应用", Version: "1.0.0", Category: "效率"},
		},
	}
	delta := &app.RegistryCatalog{
		Format: testRegistryFormat, Version: "1.1.0", IssuedAt: "2026-11-18T01:00:00Z",
		Cursor: "c2", SiteStatus: "active", Deleted: []string{"removed-demo"},
		Apps: []app.RegistryApp{{
			Code: "incremental-demo", Name: "增量示例", Version: "1.1.0", Category: "效率",
			Entitled: &denied, EntitleReason: "站点未购买该应用",
		}},
	}
	signTestCatalog(t, full, secret)
	signTestCatalog(t, delta, secret)
	var calls int
	var gotCursor, gotSince string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body := full
		if calls > 1 {
			gotCursor = r.Header.Get("X-CS-Cursor")
			gotSince = r.URL.Query().Get("since")
			body = delta
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}))
	defer srv.Close()

	t.Setenv("CS_MARKET_REGISTRY_URL", srv.URL)
	t.Setenv("CS_MARKET_REGISTRY_SECRET", secret)
	t.Setenv("CS_MARKET_SITE_ID", "site-alpha")
	t.Setenv("CS_MARKET_SITE_LICENSE", "license-001")
	t.Setenv("CS_MARKET_CACHE_DIR", t.TempDir())

	first, err := svc.SyncRegistry(ctx)
	if err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if first.Synced != 2 || first.Cursor != "c1" || first.Incremental {
		t.Fatalf("unexpected first result: %+v", first)
	}
	second, err := svc.SyncRegistry(ctx)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if gotCursor != "c1" || gotSince != "c1" {
		t.Fatalf("expected incremental cursor, header=%q since=%q", gotCursor, gotSince)
	}
	if second.Synced != 1 || second.Deleted != 1 || second.Cursor != "c2" || !second.Incremental {
		t.Fatalf("unexpected second result: %+v", second)
	}
	if second.Activation != "active" {
		t.Fatalf("unexpected activation: %s", second.Activation)
	}
	market, err := svc.Market(ctx)
	if err != nil {
		t.Fatalf("market: %v", err)
	}
	var found, removed *app.View
	for i := range market {
		switch market[i].Code {
		case "incremental-demo":
			found = &market[i]
		case "removed-demo":
			removed = &market[i]
		}
	}
	if removed != nil {
		t.Fatalf("removed app should be deleted")
	}
	if found == nil || found.Version != "1.1.0" || found.Entitled || found.EntitleReason == "" {
		t.Fatalf("unexpected incremental app: %+v", found)
	}
	if _, err := svc.Install(ctx, found.ID, nil); err == nil {
		t.Fatalf("expected unauthorized app rejected")
	}
	status := svc.RegistryStatus()
	if status.Cursor != "c2" || status.Deleted != 1 || status.Activation != "active" {
		t.Fatalf("unexpected status: %+v", status)
	}
}
