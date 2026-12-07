package iam_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/iam"
	"gorm.io/gorm"
)

type fakeTenantLoader struct {
	tenants map[string]*core.TenantContext
}

func (f fakeTenantLoader) ResolveByID(_ context.Context, id string) (*core.TenantContext, error) {
	if tc, ok := f.tenants[id]; ok {
		return tc, nil
	}
	return nil, core.TenantRequired()
}

func setupP1(t *testing.T) (*iam.Service, *gorm.DB, *iam.JWTManager) {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	jwt := iam.NewJWTManager(config.JWTConfig{
		Secret: strings.Repeat("k", 32), Issuer: "test",
		AccessTTL: time.Hour, RefreshTTL: 24 * time.Hour,
	})
	mod := iam.NewModule(db, jwt, cache.New(config.RedisConfig{}), iam.NewMenuCatalog())
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	perms := []core.Permission{
		{Code: "admin:member:list", Name: "成员列表", Module: "iam", Type: "menu"},
		{Code: "admin:role:list", Name: "角色列表", Module: "iam", Type: "menu"},
		{Code: "admin:dept:list", Name: "部门列表", Module: "iam", Type: "menu"},
	}
	for _, spec := range []struct{ id, code, phone string }{
		{"ta", "alpha", "13800000001"},
		{"tb", "beta", "13800000002"},
	} {
		err := iam.SeedTenant(context.Background(), db, iam.SeedTenantInput{
			TenantID: spec.id, TenantCode: spec.code, TenantName: spec.code,
			Mode: "shared", AIMode: "platform",
			AdminPhone: spec.phone, AdminPassword: "pass123", Permissions: perms,
		})
		if err != nil {
			t.Fatalf("seed %s: %v", spec.code, err)
		}
	}

	svc := mod.Service()
	svc.SetTenantLoader(fakeTenantLoader{tenants: map[string]*core.TenantContext{
		"ta": {ID: "ta", Code: "alpha", Name: "alpha", Mode: "shared", AIMode: "platform"},
		"tb": {ID: "tb", Code: "beta", Name: "beta", Mode: "shared", AIMode: "platform"},
	}})
	return svc, db, jwt
}

func tenantCtxA() context.Context {
	return core.WithTenant(context.Background(), &core.TenantContext{ID: "ta", Code: "alpha", Name: "alpha", Mode: "shared", AIMode: "platform"})
}

func tenantCtxB() context.Context {
	return core.WithTenant(context.Background(), &core.TenantContext{ID: "tb", Code: "beta", Name: "beta", Mode: "shared", AIMode: "platform"})
}

func TestMemberIsolationAndDataPermission(t *testing.T) {
	svc, db, jwtMgr := setupP1(t)
	ctxA := tenantCtxA()

	login, err := svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13800000001", Password: "pass123"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	auth, err := jwtMgr.Verify(login.AccessToken)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	actx := core.WithAuth(ctxA, auth)
	if err := svc.EnrichAuth(actx); err != nil {
		t.Fatalf("enrich: %v", err)
	}
	if _, ok := auth.Permissions["*"]; !ok {
		t.Fatalf("admin should have wildcard permission, got %v", auth.Permissions)
	}

	if _, err := svc.CreateMember(ctxA, iam.CreateMemberInput{Nickname: "成员甲", Phone: "13900000001", Password: "pass123"}); err != nil {
		t.Fatalf("create member: %v", err)
	}

	list, total, err := svc.ListMembers(ctxA, iam.MemberQuery{}, auth)
	if err != nil {
		t.Fatalf("list A: %v", err)
	}
	if total != 2 || len(list) != 2 {
		t.Fatalf("tenant A should see 2 members, got %d", total)
	}

	// 跨租户：B 上下文看不到 A 的成员
	bAuth := &core.AuthContext{SubjectType: core.SubjectMember, SubjectID: "x", TenantID: "tb"}
	if _, total, err := svc.ListMembers(tenantCtxB(), iam.MemberQuery{}, bAuth); err != nil || total != 0 {
		t.Fatalf("tenant B leaked members: total=%d err=%v", total, err)
	}

	// 跨租户访问：B 上下文 + A 的 Token 必须拒绝并写审计
	if err := svc.EnrichAuth(core.WithAuth(tenantCtxB(), auth)); err == nil {
		t.Fatal("cross tenant token accepted")
	} else if core.AsAppError(err).Code != core.CodeTenantMismatch {
		t.Fatalf("unexpected error %v", err)
	}
	var auditCount int64
	if err := db.Model(&iam.AuditLog{}).Where("action = ?", "tenant_mismatch").Count(&auditCount).Error; err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if auditCount == 0 {
		t.Fatal("tenant mismatch not audited")
	}
}

func TestPermissionCacheInvalidationAndKick(t *testing.T) {
	svc, _, jwtMgr := setupP1(t)
	ctxA := tenantCtxA()

	roles, err := svc.ListRoles(ctxA)
	if err != nil {
		t.Fatalf("list roles: %v", err)
	}
	var viewer iam.RoleView
	for _, r := range roles {
		if r.Code == "viewer" {
			viewer = r
		}
	}
	if viewer.ID == "" {
		t.Fatal("viewer role missing")
	}

	member, err := svc.CreateMember(ctxA, iam.CreateMemberInput{
		Nickname: "只读甲", Phone: "13900000002", Password: "pass123", RoleIDs: []string{viewer.ID},
	})
	if err != nil {
		t.Fatalf("create member: %v", err)
	}

	login, err := svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13900000002", Password: "pass123"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	auth, _ := jwtMgr.Verify(login.AccessToken)
	actx := core.WithAuth(ctxA, auth)
	if err := svc.EnrichAuth(actx); err != nil {
		t.Fatalf("enrich: %v", err)
	}
	if _, ok := auth.Permissions["admin:dept:delete"]; ok {
		t.Fatal("viewer should not have dept delete before change")
	}

	if err := svc.SetRolePermissions(ctxA, viewer.ID, []string{"admin:dept:delete"}); err != nil {
		t.Fatalf("set permissions: %v", err)
	}
	if err := svc.EnrichAuth(actx); err != nil {
		t.Fatalf("enrich after change: %v", err)
	}
	if _, ok := auth.Permissions["admin:dept:delete"]; !ok {
		t.Fatalf("permission change not effective immediately: %v", auth.Permissions)
	}

	sid := auth.SID
	svc.Sessions().RevokeSubject(ctxA, core.SubjectMember, member.ID)
	if svc.Sessions().Valid(ctxA, sid) {
		t.Fatal("session should be revoked after kick")
	}
	if err := svc.EnrichAuth(actx); err == nil {
		t.Fatal("kicked session still accepted")
	}
}

func TestRefreshTokenRotation(t *testing.T) {
	svc, _, jwtMgr := setupP1(t)
	ctxA := tenantCtxA()

	login, err := svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13800000001", Password: "pass123"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if login.RefreshToken == "" {
		t.Fatal("refresh token missing")
	}
	refreshed, err := svc.Refresh(ctxA, login.RefreshToken)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if refreshed.AccessToken == "" || refreshed.RefreshToken == login.RefreshToken {
		t.Fatal("refresh token not rotated")
	}
	if _, err := svc.Refresh(ctxA, login.RefreshToken); err == nil {
		t.Fatal("old refresh token still usable")
	}
	auth, _ := jwtMgr.Verify(refreshed.AccessToken)
	if auth.SubjectType != core.SubjectMember || auth.TenantID != "ta" {
		t.Fatalf("unexpected refreshed auth: %+v", auth)
	}
}
