package iam_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/iam"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"github.com/gin-gonic/gin"
)

type envelope struct {
	Data json.RawMessage `json:"data"`
}

func doIAMRequest(r http.Handler, method, path, body string, ctx context.Context) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if ctx != nil {
		req = req.WithContext(ctx)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decodeIAMData(t *testing.T, w *httptest.ResponseRecorder, out any) {
	t.Helper()
	var env envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response %q: %v", w.Body.String(), err)
	}
	if out == nil {
		return
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		t.Fatalf("decode data %q: %v", string(env.Data), err)
	}
}

func expectStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status=%d want=%d body=%s", w.Code, want, w.Body.String())
	}
}

func newIAMEngine(svc *iam.Service) *gin.Engine {
	h := iam.NewHandler(svc, iam.NewMenuCatalog())
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		if core.TenantFrom(ctx) == nil {
			ctx = core.WithTenant(ctx, &core.TenantContext{ID: "ta", Code: "alpha", Name: "alpha", Mode: "shared", AIMode: "platform"})
			c.Request = c.Request.WithContext(ctx)
		}
		c.Next()
	})
	r.POST("/platform/auth/login", h.LoginPlatform)
	r.POST("/platform/auth/refresh", h.Refresh)
	r.GET("/platform/auth/profile", h.Profile)
	r.GET("/platform/menus", h.Menus)
	r.POST("/admin/auth/login", h.LoginAdmin)
	r.POST("/admin/auth/refresh", h.Refresh)
	r.GET("/admin/auth/profile", h.Profile)
	r.GET("/admin/menus", h.Menus)
	r.POST("/admin/auth/logout", h.Logout)
	r.POST("/client/auth/register", h.ClientRegister)
	r.POST("/client/auth/login", h.ClientLogin)
	r.GET("/client/auth/profile", h.ClientProfile)
	r.GET("/admin/end-users", h.ListEndUsers)
	r.GET("/admin/end-users/summary", h.EndUserSummary)
	r.PUT("/admin/end-users/:id", h.UpdateEndUser)
	r.POST("/admin/end-users/:id/reset-password", h.ResetEndUserPassword)
	r.DELETE("/admin/end-users/:id", h.DeleteEndUser)
	r.GET("/admin/members", h.ListMembers)
	r.POST("/admin/members", h.CreateMember)
	r.PUT("/admin/members/:id", h.UpdateMember)
	r.PUT("/admin/members/:id/roles", h.SetMemberRoles)
	r.POST("/admin/members/:id/reset-password", h.ResetMemberPassword)
	r.POST("/admin/members/:id/kick", h.KickMember)
	r.DELETE("/admin/members/:id", h.DeleteMember)
	r.GET("/admin/roles", h.ListRoles)
	r.POST("/admin/roles", h.CreateRole)
	r.PUT("/admin/roles/:id", h.UpdateRole)
	r.DELETE("/admin/roles/:id", h.DeleteRole)
	r.PUT("/admin/roles/:id/permissions", h.SetRolePermissions)
	r.GET("/admin/permissions", h.ListPermissions)
	r.GET("/admin/depts", h.ListDepts)
	r.POST("/admin/depts", h.CreateDept)
	r.PUT("/admin/depts/:id", h.UpdateDept)
	r.DELETE("/admin/depts/:id", h.DeleteDept)
	r.GET("/admin/audit-logs", h.ListAuditLogs)
	r.GET("/admin/login-logs", h.ListLoginLogs)
	return r
}

// TestIAMHandlerAuthFlow 覆盖登录/刷新/资料/菜单/登出与 C 端注册登录的 HTTP 边界。
func TestIAMHandlerAuthFlow(t *testing.T) {
	svc, db, jwtMgr := setupP1(t)
	ctxA := tenantCtxA()
	hash, err := iam.HashPassword("pass123")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	now := time.Now().UTC()
	if err := db.Create(&iam.PlatformUser{
		ID: core.NewID(), Username: "admin", PasswordHash: hash, Nickname: "平台管理员",
		Status: "active", CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create platform user: %v", err)
	}
	r := newIAMEngine(svc)

	// 参数校验与错误凭据。
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/platform/auth/login", `{"identifier":"admin","password":"123"}`, nil), http.StatusBadRequest)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/platform/auth/login", `{"identifier":"admin","password":"badpass"}`, nil), http.StatusUnauthorized)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/platform/auth/login", `{"identifier":"missing","password":"pass123"}`, nil), http.StatusUnauthorized)

	w := doIAMRequest(r, http.MethodPost, "/platform/auth/login", `{"identifier":"admin","password":"pass123"}`, nil)
	expectStatus(t, w, http.StatusOK)
	var login iam.LoginResult
	decodeIAMData(t, w, &login)
	if login.AccessToken == "" || login.RefreshToken == "" {
		t.Fatalf("platform login tokens empty: %+v", login)
	}

	auth, err := jwtMgr.Verify(login.AccessToken)
	if err != nil {
		t.Fatalf("verify platform token: %v", err)
	}
	platformCtx := core.WithAuth(ctxA, auth)
	w = doIAMRequest(r, http.MethodGet, "/platform/auth/profile", "", platformCtx)
	expectStatus(t, w, http.StatusOK)

	// 刷新令牌轮换。
	w = doIAMRequest(r, http.MethodPost, "/platform/auth/refresh", fmt.Sprintf(`{"refreshToken":%q}`, login.RefreshToken), nil)
	expectStatus(t, w, http.StatusOK)
	var refreshed iam.LoginResult
	decodeIAMData(t, w, &refreshed)
	if refreshed.AccessToken == "" {
		t.Fatal("refresh returned empty access token")
	}
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/platform/auth/refresh", `{}`, nil), http.StatusBadRequest)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/platform/auth/refresh", `{"refreshToken":"invalid"}`, nil), http.StatusUnauthorized)

	// 登出撤销会话。
	newAuth, err := jwtMgr.Verify(refreshed.AccessToken)
	if err != nil {
		t.Fatalf("verify refreshed token: %v", err)
	}
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/auth/logout", "", core.WithAuth(ctxA, newAuth)), http.StatusOK)
	if svc.Sessions().Valid(ctxA, newAuth.SID) {
		t.Fatal("logout should revoke session")
	}

	// 未登录访问资料。
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/auth/profile", "", ctxA), http.StatusUnauthorized)

	// 租户后台登录、资料与菜单。
	w = doIAMRequest(r, http.MethodPost, "/admin/auth/login", `{"identifier":"13800000001","password":"pass123"}`, nil)
	expectStatus(t, w, http.StatusOK)
	var adminLogin iam.LoginResult
	decodeIAMData(t, w, &adminLogin)
	adminAuth, err := jwtMgr.Verify(adminLogin.AccessToken)
	if err != nil {
		t.Fatalf("verify admin token: %v", err)
	}
	adminCtx := core.WithAuth(ctxA, adminAuth)
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/auth/profile", "", adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/menus", "", adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/auth/refresh", fmt.Sprintf(`{"refreshToken":%q}`, adminLogin.RefreshToken), nil), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/auth/logout", "", adminCtx), http.StatusOK)

	// C 端注册、登录、资料。
	w = doIAMRequest(r, http.MethodPost, "/client/auth/register", `{"phone":"13700000011","email":"c@example.com","password":"pass123","nickname":"C端用户"}`, nil)
	expectStatus(t, w, http.StatusOK)
	var reg iam.LoginResult
	decodeIAMData(t, w, &reg)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/client/auth/register", `{"phone":"13700000011","password":"pass123"}`, nil), http.StatusConflict)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/client/auth/login", `{"account":"13700000011","password":"bad"}`, nil), http.StatusUnauthorized)
	w = doIAMRequest(r, http.MethodPost, "/client/auth/login", `{"phone":"13700000011","password":"pass123"}`, nil)
	expectStatus(t, w, http.StatusOK)
	var clientLogin iam.LoginResult
	decodeIAMData(t, w, &clientLogin)
	clientAuth, err := jwtMgr.Verify(clientLogin.AccessToken)
	if err != nil {
		t.Fatalf("verify client token: %v", err)
	}
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/client/auth/profile", "", core.WithAuth(ctxA, clientAuth)), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/client/auth/profile", "", ctxA), http.StatusUnauthorized)
}

// TestIAMMemberRoleDeptHandlers 覆盖成员、角色、部门与日志查询 handler。
func TestIAMMemberRoleDeptHandlers(t *testing.T) {
	svc, _, jwtMgr := setupP1(t)
	ctxA := tenantCtxA()
	r := newIAMEngine(svc)

	adminLogin, err := svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13800000001", Password: "pass123"})
	if err != nil {
		t.Fatalf("admin login: %v", err)
	}
	adminAuth, _ := jwtMgr.Verify(adminLogin.AccessToken)
	adminCtx := core.WithAuth(ctxA, adminAuth)

	w := doIAMRequest(r, http.MethodGet, "/admin/roles", "", adminCtx)
	expectStatus(t, w, http.StatusOK)
	var roles []iam.RoleView
	decodeIAMData(t, w, &roles)
	var viewerID string
	for _, role := range roles {
		if role.Code == "viewer" {
			viewerID = role.ID
		}
	}
	if viewerID == "" {
		t.Fatal("viewer role not seeded")
	}

	// 成员创建参数校验。
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/members", `{"password":"pass123"}`, adminCtx), http.StatusBadRequest)
	w = doIAMRequest(r, http.MethodPost, "/admin/members",
		fmt.Sprintf(`{"phone":"13900000021","nickname":"新成员","password":"pass123","roleIds":[%q]}`, viewerID), adminCtx)
	expectStatus(t, w, http.StatusOK)
	var member iam.MemberView
	decodeIAMData(t, w, &member)
	if member.Nickname != "新成员" {
		t.Fatalf("unexpected member: %+v", member)
	}

	// 部门创建、子部门与删除保护。
	w = doIAMRequest(r, http.MethodPost, "/admin/depts", `{"name":"研发部","sort":2}`, adminCtx)
	expectStatus(t, w, http.StatusOK)
	var dept struct {
		ID string `json:"id"`
	}
	decodeIAMData(t, w, &dept)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/depts", `{"name":""}`, adminCtx), http.StatusBadRequest)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/depts", `{"parentId":"missing"}`, adminCtx), http.StatusBadRequest)
	w = doIAMRequest(r, http.MethodPost, "/admin/depts", fmt.Sprintf(`{"parentId":%q,"name":"前端组","sort":1}`, dept.ID), adminCtx)
	expectStatus(t, w, http.StatusOK)
	var child struct {
		ID string `json:"id"`
	}
	decodeIAMData(t, w, &child)
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/depts", "", adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/depts/"+child.ID, `{"name":"前端小组","sort":5}`, adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/depts/missing", `{"name":"x"}`, adminCtx), http.StatusNotFound)
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/depts/"+dept.ID, "", adminCtx), http.StatusConflict)
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/depts/"+child.ID, "", adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/depts/missing", "", adminCtx), http.StatusNotFound)

	// 成员更新、角色分配、重置密码与踢下线。
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/members/"+member.ID, `{"nickname":"改名","deptId":"`+dept.ID+`"}`, adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/members/"+member.ID, `{"status":"frozen"}`, adminCtx), http.StatusBadRequest)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/members/missing", `{"nickname":"x"}`, adminCtx), http.StatusNotFound)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/members/"+member.ID+"/roles", `{"roleIds":[]}`, adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/members/"+member.ID+"/reset-password", `{"password":"123"}`, adminCtx), http.StatusBadRequest)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/members/"+member.ID+"/reset-password", `{"password":"pass456"}`, adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/members/"+member.ID+"/kick", "", adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/members?keyword=13900000021", "", adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/members?deptId="+dept.ID, "", adminCtx), http.StatusOK)

	// 部门下仍有成员时不可删除。
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/depts/"+dept.ID, "", adminCtx), http.StatusConflict)
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/members/"+member.ID, "", adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/members/missing", "", adminCtx), http.StatusNotFound)
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/depts/"+dept.ID, "", adminCtx), http.StatusOK)

	// 角色 CRUD 与权限配置。
	w = doIAMRequest(r, http.MethodPost, "/admin/roles", `{"code":"ops","name":"运营","dataScope":"DEPT","permissions":["admin:member:list"]}`, adminCtx)
	expectStatus(t, w, http.StatusOK)
	var role iam.Role
	decodeIAMData(t, w, &role)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/roles", `{"code":"ops","name":"重复"}`, adminCtx), http.StatusConflict)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/roles", `{"code":"BAD","name":"非法"}`, adminCtx), http.StatusBadRequest)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/roles", `{"code":"ops2","name":""}`, adminCtx), http.StatusBadRequest)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/roles/"+role.ID, `{"name":"运营主管","dataScope":"ALL"}`, adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/roles/"+role.ID, `{"dataScope":"UNKNOWN"}`, adminCtx), http.StatusBadRequest)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/roles/missing", `{"name":"x"}`, adminCtx), http.StatusNotFound)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/roles/"+role.ID+"/permissions", `{"permissions":["admin:member:list"]}`, adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/permissions", "", adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/roles/"+viewerID, "", adminCtx), http.StatusForbidden)
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/roles/missing", "", adminCtx), http.StatusNotFound)
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/roles/"+role.ID, "", adminCtx), http.StatusOK)

	// 审计与登录日志。
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/audit-logs?module=iam", "", adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/audit-logs?action=member.create&result=success", "", adminCtx), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/login-logs", "", adminCtx), http.StatusOK)
}

// TestIAMEndUserHandlers 覆盖 C 端用户运营端管理 handler。
func TestIAMEndUserHandlers(t *testing.T) {
	svc, _, jwtMgr := setupP1(t)
	ctxA := tenantCtxA()
	r := newIAMEngine(svc)

	w := doIAMRequest(r, http.MethodPost, "/client/auth/register", `{"phone":"13700000031","email":"d@example.com","password":"pass123","nickname":"运营对象"}`, nil)
	expectStatus(t, w, http.StatusOK)
	var reg iam.LoginResult
	decodeIAMData(t, w, &reg)
	clientAuth, err := jwtMgr.Verify(reg.AccessToken)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	profileW := doIAMRequest(r, http.MethodGet, "/client/auth/profile", "", core.WithAuth(ctxA, clientAuth))
	expectStatus(t, profileW, http.StatusOK)
	var profile iam.EndUserView
	decodeIAMData(t, profileW, &profile)

	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/end-users?keyword=13700000031", "", ctxA), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodGet, "/admin/end-users/summary", "", ctxA), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/end-users/"+profile.ID, `{"status":"frozen"}`, ctxA), http.StatusBadRequest)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/end-users/missing", `{"nickname":"x"}`, ctxA), http.StatusNotFound)
	expectStatus(t, doIAMRequest(r, http.MethodPut, "/admin/end-users/"+profile.ID, `{"nickname":"改名","level":"vip","status":"disabled"}`, ctxA), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/end-users/"+profile.ID+"/reset-password", `{"password":"12"}`, ctxA), http.StatusBadRequest)
	expectStatus(t, doIAMRequest(r, http.MethodPost, "/admin/end-users/"+profile.ID+"/reset-password", `{"password":"pass789"}`, ctxA), http.StatusOK)
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/end-users/missing", "", ctxA), http.StatusNotFound)
	expectStatus(t, doIAMRequest(r, http.MethodDelete, "/admin/end-users/"+profile.ID, "", ctxA), http.StatusOK)
}

// TestIAMImpersonateAndSeedDemo 覆盖代管登录与演示数据幂等初始化。
func TestIAMImpersonateAndSeedDemo(t *testing.T) {
	svc, _, jwtMgr := setupP1(t)
	ctxA := tenantCtxA()
	tc := core.TenantFrom(ctxA)
	if tc == nil {
		t.Fatal("tenant context missing")
	}
	result, err := svc.Impersonate(ctxA, tc, "platform-1")
	if err != nil {
		t.Fatalf("impersonate: %v", err)
	}
	imp, ok := result.(*iam.ImpersonateResult)
	if !ok || imp.AccessToken == "" {
		t.Fatalf("unexpected impersonate result: %#v", result)
	}
	auth, err := jwtMgr.Verify(imp.AccessToken)
	if err != nil || auth.SubjectType != core.SubjectMember {
		t.Fatalf("impersonate token invalid: %+v err=%v", auth, err)
	}
	// 缺少管理员数据的历史站点：代管时自动补建占位管理员。
	tcEmpty := &core.TenantContext{ID: "tz", Code: "zeta", Mode: "shared"}
	emptyCtx := core.WithTenant(context.Background(), tcEmpty)
	patched, err := svc.Impersonate(emptyCtx, tcEmpty, "platform-1")
	if err != nil {
		t.Fatalf("tenant without admin should be repaired: %v", err)
	}
	impPatched, ok := patched.(*iam.ImpersonateResult)
	if !ok || impPatched.AccessToken == "" {
		t.Fatalf("unexpected repaired impersonate result: %#v", patched)
	}

	// 独立的演示数据初始化（需要 tenant 模块表）。
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: "file:iam_seed_demo?mode=memory&cache=shared"})
	if err != nil {
		t.Fatalf("open demo db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db handle: %v", err)
	}
	defer sqlDB.Close()
	jwt := iam.NewJWTManager(config.JWTConfig{
		Secret: strings.Repeat("s", 32), Issuer: "test",
		AccessTTL: time.Hour, RefreshTTL: 24 * time.Hour,
	})
	iamMod := iam.NewModule(db, jwt, cache.New(config.RedisConfig{}), iam.NewMenuCatalog())
	tenantMod := tenant.NewModule(db, nil)
	if _, err := database.Migrate(context.Background(), db, []core.Module{tenantMod, iamMod}, true); err != nil {
		t.Fatalf("migrate demo db: %v", err)
	}
	seed, err := iam.SeedDemo(context.Background(), db, "")
	if err != nil {
		t.Fatalf("seed demo: %v", err)
	}
	if seed.TenantCode != "demo" || seed.TenantAdmin != "13800000000" {
		t.Fatalf("unexpected seed result: %+v", seed)
	}
	if _, err := iam.SeedDemo(context.Background(), db, ""); err != nil {
		t.Fatalf("seed demo twice: %v", err)
	}
	var count int64
	var demo tenant.Tenant
	if err := db.WithContext(core.WithPlatform(context.Background())).Where("code = ?", "demo").First(&demo).Error; err != nil {
		t.Fatalf("load demo tenant: %v", err)
	}
	demoCtx := core.WithTenant(context.Background(), &core.TenantContext{
		ID: demo.ID, Code: demo.Code, Name: demo.Name, Mode: demo.IsolationMode, AIMode: demo.AIMode,
	})
	if err := db.WithContext(demoCtx).Model(&iam.Member{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("demo seed not idempotent: count=%d err=%v", count, err)
	}
}
