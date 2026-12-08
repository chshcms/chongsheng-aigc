package tenant_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"github.com/gin-gonic/gin"
)

func tenRequest(t *testing.T, h gin.HandlerFunc, method, target, body string, params map[string]string, ctx context.Context) (*httptest.ResponseRecorder, core.Response) {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	req.Header.Set("Content-Type", "application/json")
	if ctx != nil {
		req = req.WithContext(ctx)
	}
	c.Request = req
	for key, value := range params {
		c.Params = append(c.Params, gin.Param{Key: key, Value: value})
	}
	h(c)
	var resp core.Response
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	return rec, resp
}

func tenDataID(t *testing.T, resp core.Response, field string) string {
	t.Helper()
	data, ok := resp.Data.(map[string]any)
	if !ok {
		t.Fatalf("unexpected response data: %+v", resp)
	}
	id, _ := data[field].(string)
	if id == "" {
		t.Fatalf("response missing %s: %+v", field, data)
	}
	return id
}

func TestTenantHandlers(t *testing.T) {
	svc, _, _ := setupTenant(t)
	h := tenant.NewHandler(svc)
	ctx := core.WithPlatform(context.Background())

	if rec, resp := tenRequest(t, h.List, http.MethodGet, "/tenants?page=1&pageSize=10&status=active&keyword=a", "", nil, ctx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("list handler: %d/%d", rec.Code, resp.Code)
	}
	if rec, _ := tenRequest(t, h.List, http.MethodGet, "/tenants?page=abc", "", nil, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid query should 400: %d", rec.Code)
	}

	createRec, createResp := tenRequest(t, h.Create, http.MethodPost, "/tenants",
		`{"code":"acme","name":"Acme","aiMode":"platform","adminPhone":"13800000001","adminPassword":"secret123"}`, nil, ctx)
	if createRec.Code != http.StatusOK {
		t.Fatalf("create handler: %d/%d", createRec.Code, createResp.Code)
	}
	tenantID := tenDataID(t, createResp, "id")
	if rec, _ := tenRequest(t, h.Create, http.MethodPost, "/tenants",
		`{"code":"acme","name":"Acme","aiMode":"platform","adminPhone":"13800000001","adminPassword":"secret123"}`, nil, ctx); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate code should 409: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.Create, http.MethodPost, "/tenants", `{"code":"bad2","name":"Bad"}`, nil, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing aiMode should 400: %d", rec.Code)
	}

	if rec, _ := tenRequest(t, h.Get, http.MethodGet, "/tenants/"+tenantID, "", map[string]string{"id": tenantID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("get handler: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.Get, http.MethodGet, "/tenants/missing", "", map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("get missing should 404: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.Suspend, http.MethodPost, "/tenants/"+tenantID+"/suspend", "", map[string]string{"id": tenantID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("suspend handler: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.Resume, http.MethodPost, "/tenants/"+tenantID+"/resume", "", map[string]string{"id": tenantID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("resume handler: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.Resume, http.MethodPost, "/tenants/"+tenantID+"/resume", "", map[string]string{"id": tenantID}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("resume twice should 404: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.Suspend, http.MethodPost, "/tenants/missing/suspend", "", map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("suspend missing should 404: %d", rec.Code)
	}

	// 仅停用的站点可以删除。
	if rec, _ := tenRequest(t, h.Delete, http.MethodDelete, "/tenants/"+tenantID, "", map[string]string{"id": tenantID}, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("delete active tenant should 400: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.Suspend, http.MethodPost, "/tenants/"+tenantID+"/suspend", "", map[string]string{"id": tenantID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("suspend before delete: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.Delete, http.MethodDelete, "/tenants/"+tenantID, "", map[string]string{"id": tenantID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("delete suspended tenant: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.Get, http.MethodGet, "/tenants/"+tenantID, "", map[string]string{"id": tenantID}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted tenant should be 404: %d", rec.Code)
	}

	h.SetSelfRegister(false)
	if rec, _ := tenRequest(t, h.Register, http.MethodPost, "/auth/register",
		`{"code":"self","name":"Self","adminPhone":"13800000000","adminPassword":"secret123"}`, nil, ctx); rec.Code != http.StatusForbidden {
		t.Fatalf("register disabled should 403: %d", rec.Code)
	}
	h.SetSelfRegister(true)
	if rec, _ := tenRequest(t, h.Register, http.MethodPost, "/auth/register", `{"code":"self"}`, nil, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("register invalid body should 400: %d", rec.Code)
	}
	if rec, resp := tenRequest(t, h.Register, http.MethodPost, "/auth/register",
		`{"code":"self","name":"Self","adminPhone":"13800000000","adminPassword":"secret123"}`, nil, ctx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("register handler: %d/%d", rec.Code, resp.Code)
	}
}

func TestTenantSiteHandlers(t *testing.T) {
	svc, _, _ := setupTenant(t)
	h := tenant.NewHandler(svc)
	platform := core.WithPlatform(context.Background())
	row, err := svc.Create(platform, tenant.CreateInput{Code: "siteh", Name: "SiteH", AIMode: tenant.AIModePlatform})
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	ctx := core.WithTenant(platform, &core.TenantContext{ID: row.ID, Code: row.Code, Name: row.Name})
	id := map[string]string{"id": row.ID}

	if rec, resp := tenRequest(t, h.PublicSite, http.MethodGet, "/site", "", nil, ctx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("public site handler: %d/%d", rec.Code, resp.Code)
	}
	if rec, _ := tenRequest(t, h.GetSite, http.MethodGet, "/site", "", nil, ctx); rec.Code != http.StatusOK {
		t.Fatalf("get site handler: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.UpdateSite, http.MethodPut, "/site", `{`, nil, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("update site bad json should 400: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.UpdateSite, http.MethodPut, "/site",
		`{"title":"T","description":"D","logo":"/l.png","themeColor":"#111111","icpFiling":"ICP","announcement":"A","allowRegister":false,"allowGuest":true}`,
		nil, ctx); rec.Code != http.StatusOK {
		t.Fatalf("update site handler: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.UpdateSite, http.MethodPut, "/site", `{"title":"T"}`, nil, core.WithPlatform(context.Background())); rec.Code != http.StatusForbidden {
		t.Fatalf("update site without tenant should 403: %d", rec.Code)
	}

	if rec, _ := tenRequest(t, h.PlatformGetSite, http.MethodGet, "/tenants/"+row.ID+"/site", "", id, ctx); rec.Code != http.StatusOK {
		t.Fatalf("platform get site: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.PlatformGetSite, http.MethodGet, "/tenants/missing/site", "", map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("platform get missing site should 404: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.PlatformUpdateSite, http.MethodPut, "/tenants/"+row.ID+"/site", `{`, id, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("platform update bad json should 400: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.PlatformUpdateSite, http.MethodPut, "/tenants/"+row.ID+"/site", `{"name":"SiteH2"}`, id, ctx); rec.Code != http.StatusOK {
		t.Fatalf("platform update site: %d", rec.Code)
	}

	if rec, _ := tenRequest(t, h.ListDomains, http.MethodGet, "/site/domains", "", nil, ctx); rec.Code != http.StatusOK {
		t.Fatalf("list domains handler: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.PlatformListDomains, http.MethodGet, "/tenants/"+row.ID+"/domains", "", id, ctx); rec.Code != http.StatusOK {
		t.Fatalf("platform list domains: %d", rec.Code)
	}
	domRec, domResp := tenRequest(t, h.PlatformAddDomain, http.MethodPost, "/tenants/"+row.ID+"/domains",
		`{"domain":"https://Shop.Example.com/x","type":"custom","primary":true,"remark":"主站"}`, id, ctx)
	if domRec.Code != http.StatusOK {
		t.Fatalf("platform add domain: %d/%d", domRec.Code, domResp.Code)
	}
	domainID := tenDataID(t, domResp, "id")
	if rec, _ := tenRequest(t, h.PlatformAddDomain, http.MethodPost, "/tenants/"+row.ID+"/domains", `{"domain":"not a domain"}`, id, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid domain should 400: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.PlatformAddDomain, http.MethodPost, "/tenants/"+row.ID+"/domains", `{"domain":"shop.example.com"}`, id, ctx); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate domain should 409: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.PlatformAddDomain, http.MethodPost, "/tenants/"+row.ID+"/domains", `{"domain":"shop2.example.com"}`, id, ctx); rec.Code != http.StatusOK {
		t.Fatalf("add second domain: %d", rec.Code)
	}

	domainParams := map[string]string{"id": domainID}
	if rec, _ := tenRequest(t, h.PlatformUpdateDomain, http.MethodPut, "/domains/"+domainID, `{`, domainParams, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("update domain bad json should 400: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.PlatformUpdateDomain, http.MethodPut, "/domains/"+domainID,
		`{"remark":"更新","verified":true}`, domainParams, ctx); rec.Code != http.StatusOK {
		t.Fatalf("update domain: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.PlatformUpdateDomain, http.MethodPut, "/domains/missing", `{"remark":"x"}`, map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("update missing domain should 404: %d", rec.Code)
	}
	if rec, _ := tenRequest(t, h.PlatformDeleteDomain, http.MethodDelete, "/domains/"+domainID, "", domainParams, ctx); rec.Code != http.StatusOK {
		t.Fatalf("delete domain: %d", rec.Code)
	}
	domains, err := svc.ListDomains(ctx, "")
	if err != nil || len(domains) != 1 || !domains[0].Primary {
		t.Fatalf("next domain should become primary: %+v err=%v", domains, err)
	}
	if rec, _ := tenRequest(t, h.PlatformDeleteDomain, http.MethodDelete, "/domains/"+domainID, "", domainParams, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing domain should 404: %d", rec.Code)
	}
}

func TestTenantServiceResolveEdges(t *testing.T) {
	svc, db, _ := setupTenant(t)
	ctx := core.WithPlatform(context.Background())

	if _, err := svc.ResolveByID(ctx, ""); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("empty id should require tenant: %v", err)
	}
	if _, err := svc.ResolveByCode(ctx, "  "); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("empty code should require tenant: %v", err)
	}
	if _, err := svc.ResolveByDomain(ctx, "  "); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("empty domain should require tenant: %v", err)
	}

	row, err := svc.Create(ctx, tenant.CreateInput{Code: "resolve", Name: "Resolve", AIMode: tenant.AIModePlatform})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.AddDomain(ctx, row.ID, tenant.DomainInput{Domain: "resolve.example.com"}); err != nil {
		t.Fatalf("add domain: %v", err)
	}
	if tc, err := svc.ResolveByDomain(ctx, " RESOLVE.example.com "); err != nil || tc.ID != row.ID {
		t.Fatalf("resolve by domain: %+v %v", tc, err)
	}
	if _, err := svc.ResolveByID(ctx, row.ID); err != nil {
		t.Fatalf("resolve by id: %v", err)
	}
	if err := svc.Suspend(ctx, row.ID); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if _, err := svc.ResolveByID(ctx, row.ID); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("suspended tenant should be rejected: %v", err)
	}
	if err := svc.Resume(ctx, row.ID); err != nil {
		t.Fatalf("resume: %v", err)
	}

	// 超过默认宽限期（7 天）才不可用。
	past := time.Now().AddDate(0, 0, -(tenant.DefaultGraceDays + 1))
	if err := db.WithContext(ctx).Model(&tenant.Tenant{}).Where("id = ?", row.ID).Update("expire_at", past).Error; err != nil {
		t.Fatalf("expire tenant: %v", err)
	}
	if _, err := svc.ResolveByID(ctx, row.ID); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("expired tenant should be rejected: %v", err)
	}

	now := time.Now().UTC()
	archived := tenant.Tenant{ID: "archived", Code: "archived", Name: "Archived", AIMode: tenant.AIModePlatform, Status: tenant.StatusArchived, CreatedAt: now, UpdatedAt: now}
	if err := db.WithContext(ctx).Create(&archived).Error; err != nil {
		t.Fatalf("seed archived: %v", err)
	}
	if _, err := svc.ResolveByID(ctx, "archived"); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("archived tenant should be rejected: %v", err)
	}

	cipher, err := core.NewCipher([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	enc, err := cipher.Encrypt("postgres://tenant-db")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	dbTenant := tenant.Tenant{
		ID: "tdb", Code: "tdbc", Name: "DB", IsolationMode: tenant.ModeDatabase, AIMode: tenant.AIModePlatform,
		Status: tenant.StatusActive, DBDSNEnc: enc, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.WithContext(ctx).Create(&dbTenant).Error; err != nil {
		t.Fatalf("seed db tenant: %v", err)
	}
	cipherSvc := tenant.NewService(db, cipher)
	tc, err := cipherSvc.ResolveByID(ctx, "tdb")
	if err != nil || tc.DSN != "postgres://tenant-db" {
		t.Fatalf("decrypt dsn: %+v %v", tc, err)
	}
	if err := db.WithContext(ctx).Model(&tenant.Tenant{}).Where("id = ?", "tdb").Update("db_dsn_enc", "broken").Error; err != nil {
		t.Fatalf("break dsn: %v", err)
	}
	if _, err := cipherSvc.ResolveByID(ctx, "tdb"); err == nil || core.AsAppError(err).Code != core.CodeInternal {
		t.Fatalf("broken dsn should be internal error: %v", err)
	}

	raw := tenant.Tenant{ID: "rawcfg", Code: "rawcfg", Name: "Raw", AIMode: tenant.AIModePlatform, Status: tenant.StatusActive,
		SiteConfigRaw: "{bad", CreatedAt: now, UpdatedAt: now}
	if err := db.WithContext(ctx).Create(&raw).Error; err != nil {
		t.Fatalf("seed raw config: %v", err)
	}
	site, err := svc.GetSite(ctx, "rawcfg")
	if err != nil || !site.AllowRegister {
		t.Fatalf("invalid site config should fall back to allow register: %+v %v", site, err)
	}

	if _, err := svc.GetSite(ctx, " "); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("blank site id should require tenant: %v", err)
	}
	if _, err := svc.GetSite(ctx, "missing"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("missing site should 404: %v", err)
	}
	if _, err := svc.ListDomains(context.Background(), ""); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("list domains without tenant should fail: %v", err)
	}
	if _, err := svc.AddDomain(context.Background(), "", tenant.DomainInput{Domain: "x.example.com"}); err == nil ||
		core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("add domain without tenant should fail: %v", err)
	}
	if _, err := svc.AllowEndUserRegister(context.Background()); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("allow register without tenant should fail: %v", err)
	}
}

func TestTenantModuleRegistration(t *testing.T) {
	mod := tenant.NewModule(nil, nil)
	mod.SetImpersonator(stubImpersonator{})
	mod.SetSelfRegister(true)
	if len(mod.Permissions()) == 0 || len(mod.Menus()) == 0 {
		t.Fatal("module metadata should not be empty")
	}
	registrar := core.NewRouteRegistrar()
	mod.RegisterRoutes(registrar)
	if len(registrar.All()) != 38 {
		t.Fatalf("unexpected route count: %d", len(registrar.All()))
	}
}

type stubAppProvisioner struct {
	tenantID string
	appIDs   []string
}

func (s *stubAppProvisioner) GrantApps(_ context.Context, tenantID string, appIDs []string) error {
	s.tenantID = tenantID
	s.appIDs = appIDs
	return nil
}

func TestTenantExpirePolicyAndProvisioning(t *testing.T) {
	svc, db, _ := setupTenant(t)
	ctx := core.WithPlatform(context.Background())
	prov := &stubAppProvisioner{}
	svc.SetAppProvisioner(prov)

	if got := svc.GraceDays(ctx); got != tenant.DefaultGraceDays {
		t.Fatalf("default grace days = %d", got)
	}
	if err := svc.SetGraceDays(ctx, 3); err != nil {
		t.Fatalf("set grace days: %v", err)
	}
	if got := svc.GraceDays(ctx); got != 3 {
		t.Fatalf("cached grace days = %d", got)
	}
	if err := svc.SetGraceDays(ctx, 999); err == nil {
		t.Fatal("out of range grace days should fail")
	}

	expire := time.Now().AddDate(0, 0, 60).UTC()
	row, err := svc.Create(ctx, tenant.CreateInput{
		Code: "grace", Name: "Grace", AIMode: tenant.AIModePlatform,
		ExpireAt: &expire, AppIDs: []string{"app-1", "app-2"},
	})
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if prov.tenantID != row.ID || len(prov.appIDs) != 2 {
		t.Fatalf("app provisioner not called: %+v", prov)
	}
	if row.ExpireState != tenant.ExpireNormal {
		t.Fatalf("expire state = %s", row.ExpireState)
	}

	// 到期后仍在宽限期内可用。
	inGrace := time.Now().AddDate(0, 0, -2)
	if err := db.Model(&tenant.Tenant{}).Where("id = ?", row.ID).Update("expire_at", inGrace).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResolveByID(ctx, row.ID); err != nil {
		t.Fatalf("tenant in grace should resolve: %v", err)
	}

	// 超过宽限期后不可用。
	beyond := time.Now().AddDate(0, 0, -4)
	if err := db.Model(&tenant.Tenant{}).Where("id = ?", row.ID).Update("expire_at", beyond).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResolveByID(ctx, row.ID); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("tenant beyond grace should be rejected: %v", err)
	}

	// 续期后恢复可用。
	renew := time.Now().AddDate(0, 0, 30).UTC()
	if err := svc.Renew(ctx, row.ID, renew); err != nil {
		t.Fatalf("renew: %v", err)
	}
	if _, err := svc.ResolveByID(ctx, row.ID); err != nil {
		t.Fatalf("renewed tenant should resolve: %v", err)
	}
	if err := svc.Renew(ctx, row.ID, time.Now().Add(-time.Hour)); err == nil {
		t.Fatal("past renew time should fail")
	}
	if err := svc.Renew(ctx, "missing", renew); err == nil {
		t.Fatal("renew missing tenant should fail")
	}
	past := time.Now().Add(-time.Hour)
	if _, err := svc.Create(ctx, tenant.CreateInput{Code: "past-expire", Name: "Past", AIMode: tenant.AIModePlatform, ExpireAt: &past}); err == nil {
		t.Fatal("past expire at create should fail")
	}
}

func TestTenantSettingsAndAutoDomains(t *testing.T) {
	svc, _, _ := setupTenant(t)
	ctx := core.WithPlatform(context.Background())
	svc.SetAppProvisioner(&stubAppProvisioner{})

	// 默认编码区分。
	settings, err := svc.Settings(ctx)
	if err != nil || settings.ResolveMode != tenant.ResolveModeCode || settings.WildcardDomain != "" || settings.GraceDays != tenant.DefaultGraceDays {
		t.Fatalf("default settings: %+v %v", settings, err)
	}
	if _, err := svc.SaveSettings(ctx, tenant.SettingsInput{GraceDays: 7, ResolveMode: tenant.ResolveModeDomain}); err == nil {
		t.Fatal("domain mode without wildcard suffix should fail")
	}
	if _, err := svc.SaveSettings(ctx, tenant.SettingsInput{GraceDays: 7, ResolveMode: tenant.ResolveModeDomain, WildcardDomain: "bad_suffix"}); err == nil {
		t.Fatal("invalid wildcard suffix should fail")
	}
	if _, err := svc.SaveSettings(ctx, tenant.SettingsInput{GraceDays: 999, ResolveMode: tenant.ResolveModeCode}); err == nil {
		t.Fatal("invalid grace days should fail")
	}

	first, err := svc.Create(ctx, tenant.CreateInput{Code: "auto-site", Name: "Auto Site", AIMode: tenant.AIModePlatform})
	if err != nil {
		t.Fatalf("create first tenant: %v", err)
	}

	// 保存域名区分：后缀归一化，并为存量站点生成子域名。
	saved, err := svc.SaveSettings(ctx, tenant.SettingsInput{
		GraceDays: 5, ResolveMode: tenant.ResolveModeDomain, WildcardDomain: "*.Example.com",
	})
	if err != nil {
		t.Fatalf("save settings: %v", err)
	}
	if saved.GraceDays != 5 || saved.ResolveMode != tenant.ResolveModeDomain || saved.WildcardDomain != "example.com" {
		t.Fatalf("saved settings: %+v", saved)
	}
	domains, err := svc.ListDomains(ctx, first.ID)
	if err != nil || len(domains) != 1 {
		t.Fatalf("auto domain not generated: %+v %v", domains, err)
	}
	auto := domains[0]
	if auto.Domain != "auto-site.example.com" || auto.Type != "sub" || !auto.Verified || !auto.Primary || auto.Remark != "系统自动生成" {
		t.Fatalf("unexpected auto domain: %+v", auto)
	}
	if tc, err := svc.ResolveByDomain(ctx, " auto-site.example.com "); err != nil || tc.ID != first.ID {
		t.Fatalf("resolve auto domain: %+v %v", tc, err)
	}
	if err := svc.DeleteDomain(ctx, auto.ID); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("auto domain should not be deletable: %v", err)
	}

	// 域名模式下新增租户也会自动生成子域名。
	second, err := svc.Create(ctx, tenant.CreateInput{Code: "late-site", Name: "Late Site", AIMode: tenant.AIModePlatform})
	if err != nil {
		t.Fatalf("create second tenant: %v", err)
	}
	if rows, err := svc.ListDomains(ctx, second.ID); err != nil || len(rows) != 1 || rows[0].Domain != "late-site.example.com" {
		t.Fatalf("new tenant auto domain: %+v %v", rows, err)
	}

	// 独立域名可继续绑定；变更后缀时自动域名更新，独立域名保留。
	if _, err := svc.AddDomain(ctx, first.ID, tenant.DomainInput{Domain: "ai.customer.com", Primary: true}); err != nil {
		t.Fatalf("add custom domain: %v", err)
	}
	if _, err := svc.SaveSettings(ctx, tenant.SettingsInput{
		GraceDays: 5, ResolveMode: tenant.ResolveModeDomain, WildcardDomain: "new-example.com",
	}); err != nil {
		t.Fatalf("change wildcard suffix: %v", err)
	}
	domains, err = svc.ListDomains(ctx, first.ID)
	if err != nil {
		t.Fatalf("list domains: %v", err)
	}
	var hasAuto, hasCustom bool
	for _, d := range domains {
		if d.Domain == "auto-site.new-example.com" && d.Type == "sub" {
			hasAuto = true
		}
		if d.Domain == "ai.customer.com" && d.Primary {
			hasCustom = true
		}
	}
	if !hasAuto || !hasCustom {
		t.Fatalf("domains after suffix change: %+v", domains)
	}

	// 切回编码区分：自动生成的子域名被清理，独立域名保留并补为主域名。
	if _, err := svc.SaveSettings(ctx, tenant.SettingsInput{
		GraceDays: 5, ResolveMode: tenant.ResolveModeCode, WildcardDomain: "new-example.com",
	}); err != nil {
		t.Fatalf("switch back to code mode: %v", err)
	}
	rows, err := svc.ListDomains(ctx, first.ID)
	if err != nil || len(rows) != 1 || rows[0].Domain != "ai.customer.com" || !rows[0].Primary {
		t.Fatalf("auto domains should be removed in code mode: %+v %v", rows, err)
	}
}
