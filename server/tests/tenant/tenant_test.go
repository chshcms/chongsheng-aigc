package tenant_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type stubProvisioner struct {
	err          error
	calls        int
	lastPassword string
	lastPhone    string
}

func (p *stubProvisioner) Deprovision(_ context.Context, _ *tenant.Tenant) error { return p.err }

func (p *stubProvisioner) Provision(_ context.Context, t *tenant.Tenant, phone, password string) (string, string, error) {
	p.calls++
	p.lastPhone = phone
	p.lastPassword = password
	if p.err != nil {
		return "", "", p.err
	}
	if t.IsolationMode == tenant.ModeSchema {
		return tenant.SchemaName(t.Code), "", nil
	}
	return "", "", nil
}

type stubImpersonator struct {
	err error
}

func (s stubImpersonator) Impersonate(_ context.Context, _ *core.TenantContext, actorID string) (any, error) {
	if s.err != nil {
		return nil, s.err
	}
	return map[string]any{"accessToken": "token", "actor": actorID}, nil
}

func setupTenant(t *testing.T) (*tenant.Service, *gorm.DB, *stubProvisioner) {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	mod := tenant.NewModule(db, nil)
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	p := &stubProvisioner{}
	mod.SetProvisioner(p)
	return mod.Service(), db, p
}

// TestCreateValidationAndProvisioningFailure 验证开户参数校验、默认值与开户失败状态。
func TestCreateValidationAndProvisioningFailure(t *testing.T) {
	svc, db, p := setupTenant(t)
	ctx := core.WithPlatform(context.Background())

	cases := []struct {
		name string
		in   tenant.CreateInput
		code int
	}{
		{"非法编码", tenant.CreateInput{Code: "9bad", Name: "x", AIMode: tenant.AIModePlatform}, core.CodeBadRequest},
		{"编码过短", tenant.CreateInput{Code: "a", Name: "x", AIMode: tenant.AIModePlatform}, core.CodeBadRequest},
		{"空名称", tenant.CreateInput{Code: "acme", Name: "  ", AIMode: tenant.AIModePlatform}, core.CodeBadRequest},
		{"非法 aiMode", tenant.CreateInput{Code: "acme", Name: "Acme", AIMode: "auto"}, core.CodeBadRequest},
		{"空 aiMode", tenant.CreateInput{Code: "acme", Name: "Acme"}, core.CodeBadRequest},
		{"非法隔离模式", tenant.CreateInput{Code: "acme", Name: "Acme", IsolationMode: "cluster", AIMode: tenant.AIModePlatform}, core.CodeBadRequest},
	}
	for _, tc := range cases {
		if _, err := svc.Create(ctx, tc.in); err == nil {
			t.Fatalf("%s: 期望失败", tc.name)
		} else if code := core.AsAppError(err).Code; code != tc.code {
			t.Fatalf("%s: 期望 %d 实际 %d (%v)", tc.name, tc.code, code, err)
		}
	}
	if p.calls != 0 {
		t.Fatalf("参数校验失败不应触达 provisioner，实际 %d 次", p.calls)
	}

	created, err := svc.Create(ctx, tenant.CreateInput{Code: "acme", Name: " Acme ", AIMode: tenant.AIModePlatform})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Status != tenant.StatusActive || created.Name != "Acme" || created.IsolationMode != tenant.ModeShared {
		t.Fatalf("开户结果异常: %+v", created)
	}
	if p.lastPassword != tenant.DefaultAdminPassword {
		t.Fatalf("默认管理员密码未生效: %q", p.lastPassword)
	}
	if _, err := svc.Create(ctx, tenant.CreateInput{Code: "acme", Name: "重复", AIMode: tenant.AIModePlatform}); err == nil ||
		core.AsAppError(err).Code != core.CodeConflict {
		t.Fatalf("重复编码应冲突: %v", err)
	}

	p.err = errors.New("schema isolation requires postgres")
	if _, err := svc.Create(ctx, tenant.CreateInput{Code: "badprov", Name: "开户失败", IsolationMode: tenant.ModeSchema, AIMode: tenant.AIModePlatform}); err == nil {
		t.Fatal("provisioner 失败应返回错误")
	} else if !strings.Contains(err.Error(), "开户失败") {
		t.Fatalf("错误信息不明确: %v", err)
	}
	failed, err := svc.ResolveByCode(ctx, "badprov")
	if err == nil && failed != nil {
		t.Fatalf("失败租户不应可解析为上下文: %+v", failed)
	}
	list, _, err := svc.List(ctx, tenant.Query{Keyword: "badprov"})
	if err != nil || len(list) != 1 || list[0].Status != "failed" {
		t.Fatalf("失败租户应保留 failed 状态: %+v err=%v", list, err)
	}

	noProv := tenant.NewService(db, nil)
	if _, err := noProv.Create(ctx, tenant.CreateInput{Code: "noprov", Name: "无执行器", AIMode: tenant.AIModePlatform}); err == nil ||
		core.AsAppError(err).Code != core.CodeInternal {
		t.Fatalf("未配置 provisioner 应明确报错: %v", err)
	}
}

// TestSuspendResumeListAndContext 验证停用/恢复、分页筛选与租户上下文边界。
func TestSuspendResumeListAndContext(t *testing.T) {
	svc, _, _ := setupTenant(t)
	ctx := core.WithPlatform(context.Background())

	alpha, err := svc.Create(ctx, tenant.CreateInput{Code: "alpha", Name: "Alpha", AIMode: tenant.AIModePlatform})
	if err != nil {
		t.Fatalf("create alpha: %v", err)
	}
	beta, err := svc.Create(ctx, tenant.CreateInput{Code: "beta", Name: "Beta", AIMode: tenant.AIModeBYOK})
	if err != nil {
		t.Fatalf("create beta: %v", err)
	}

	page1, total, err := svc.List(ctx, tenant.Query{PageQuery: core.PageQuery{Page: 1, PageSize: 1}})
	if err != nil || total != 2 || len(page1) != 1 {
		t.Fatalf("分页异常: total=%d len=%d err=%v", total, len(page1), err)
	}
	page2, _, err := svc.List(ctx, tenant.Query{PageQuery: core.PageQuery{Page: 2, PageSize: 1}})
	if err != nil || len(page2) != 1 || page2[0].ID == page1[0].ID {
		t.Fatalf("第二页异常: %+v err=%v", page2, err)
	}
	if list, total, err := svc.List(ctx, tenant.Query{Keyword: "alp"}); err != nil || total != 1 || list[0].ID != alpha.ID {
		t.Fatalf("关键词筛选异常: total=%d err=%v", total, err)
	}
	if list, total, err := svc.List(ctx, tenant.Query{Status: tenant.StatusActive}); err != nil || total != 2 || len(list) != 2 {
		t.Fatalf("状态筛选异常: total=%d err=%v", total, err)
	}
	if _, err := svc.Get(ctx, "missing"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("不存在租户应 404: %v", err)
	}

	if err := svc.Suspend(ctx, alpha.ID); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if _, err := svc.Context(ctx, alpha.ID); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("停用租户上下文应不可用: %v", err)
	}
	if err := svc.Resume(ctx, alpha.ID); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if err := svc.Resume(ctx, alpha.ID); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("重复恢复应 404: %v", err)
	}
	if err := svc.Suspend(ctx, "missing"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("停用不存在租户应 404: %v", err)
	}

	tc, err := svc.ResolveByCode(ctx, beta.Code)
	if err != nil {
		t.Fatalf("resolve by code: %v", err)
	}
	if tc.ID != beta.ID || tc.AIMode != tenant.AIModeBYOK {
		t.Fatalf("解析上下文异常: %+v", tc)
	}
	if _, err := svc.ResolveByCode(ctx, "nope"); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("未知编码应 404: %v", err)
	}
	if _, err := svc.ResolveByDomain(ctx, "unknown.example.com"); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("未绑定域名应 404: %v", err)
	}
}

// TestSiteUpdateAndRegisterSwitch 验证站点资料默认值、更新校验与注册开关。
func TestSiteUpdateAndRegisterSwitch(t *testing.T) {
	svc, _, _ := setupTenant(t)
	platform := core.WithPlatform(context.Background())
	row, err := svc.Create(platform, tenant.CreateInput{Code: "site", Name: "Site", AIMode: tenant.AIModePlatform})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	ctx := core.WithTenant(platform, &core.TenantContext{ID: row.ID, Code: row.Code, Name: row.Name, AIMode: row.AIMode})

	site, err := svc.Site(ctx)
	if err != nil {
		t.Fatalf("site: %v", err)
	}
	if site.Title != "Site" || site.ThemeColor != "#2f6bff" || !site.AllowRegister || len(site.Domains) != 0 {
		t.Fatalf("站点默认值异常: %+v", site)
	}
	if _, err := svc.GetSite(ctx, "missing"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("不存在站点应 404: %v", err)
	}
	if _, err := svc.UpdateSite(ctx, row.ID, tenant.SiteInput{Name: strPtr("  ")}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("空站点名应拒绝: %v", err)
	}
	title := "Site AI"
	desc := "描述"
	theme := "#123456"
	allow := false
	guest := true
	updated, err := svc.UpdateSite(ctx, row.ID, tenant.SiteInput{
		Title: &title, Description: &desc, ThemeColor: &theme, AllowRegister: &allow, AllowGuest: &guest,
	})
	if err != nil {
		t.Fatalf("update site: %v", err)
	}
	if updated.Title != title || updated.Description != desc || updated.ThemeColor != theme || updated.AllowRegister {
		t.Fatalf("更新站点异常: %+v", updated)
	}
	if allowed, err := svc.AllowEndUserRegister(ctx); err != nil || allowed {
		t.Fatalf("注册开关未生效: allowed=%v err=%v", allowed, err)
	}
	if _, err := svc.Site(context.Background()); err == nil || core.AsAppError(err).Code != core.CodeTenantNotFound {
		t.Fatalf("缺少租户上下文应报错: %v", err)
	}
}

// TestImpersonateHandlerBoundaries 验证代管登录缺依赖、成功与失败边界。
func TestImpersonateHandlerBoundaries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, _, _ := setupTenant(t)
	platform := core.WithPlatform(context.Background())
	row, err := svc.Create(platform, tenant.CreateInput{Code: "imp", Name: "Imp", AIMode: tenant.AIModePlatform})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	h := tenant.NewHandler(svc)

	call := func() (*httptest.ResponseRecorder, core.Response) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodPost, "/tenants/"+row.ID+"/impersonate", nil)
		req = req.WithContext(core.WithAuth(req.Context(), &core.AuthContext{
			SubjectType: core.SubjectPlatform, SubjectID: "actor-1",
		}))
		c.Request = req
		c.Params = gin.Params{{Key: "id", Value: row.ID}}
		h.Impersonate(c)
		var resp core.Response
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return rec, resp
	}

	rec, resp := call()
	if rec.Code != http.StatusInternalServerError || resp.Code != core.CodeInternal {
		t.Fatalf("未注入代管实现应 500/90000，实际 %d/%d", rec.Code, resp.Code)
	}

	h.SetImpersonator(stubImpersonator{err: core.Forbidden("无代管权限")})
	rec, resp = call()
	if rec.Code != http.StatusForbidden || resp.Code != core.CodeForbidden {
		t.Fatalf("代管失败应透传业务错误，实际 %d/%d", rec.Code, resp.Code)
	}

	h.SetImpersonator(stubImpersonator{})
	rec, resp = call()
	if rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("代管成功应 200，实际 %d/%d", rec.Code, resp.Code)
	}
	data, _ := json.Marshal(resp.Data)
	if !strings.Contains(string(data), "token") {
		t.Fatalf("代管结果缺失: %s", data)
	}

	rec = httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodPost, "/tenants/missing/impersonate", nil)
	req = req.WithContext(core.WithAuth(req.Context(), &core.AuthContext{SubjectID: "actor-1"}))
	c.Request = req
	c.Params = gin.Params{{Key: "id", Value: "missing"}}
	h.Impersonate(c)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在租户应 404，实际 %d", rec.Code)
	}
}

func strPtr(s string) *string { return &s }
