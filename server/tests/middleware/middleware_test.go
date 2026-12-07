package middleware_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	mw "github.com/chongsheng-aigc/server/internal/middleware"
	"github.com/gin-gonic/gin"
)

type stubVerifier struct {
	fn func(token string) (*core.AuthContext, error)
}

func (s stubVerifier) Verify(token string) (*core.AuthContext, error) {
	if s.fn == nil {
		return nil, errors.New("invalid token")
	}
	return s.fn(token)
}

type stubResolver struct {
	byID     func(ctx context.Context, id string) (*core.TenantContext, error)
	byCode   func(ctx context.Context, code string) (*core.TenantContext, error)
	byDomain func(ctx context.Context, domain string) (*core.TenantContext, error)
}

func (s stubResolver) ResolveByID(ctx context.Context, id string) (*core.TenantContext, error) {
	if s.byID == nil {
		return nil, errors.New("tenant not found")
	}
	return s.byID(ctx, id)
}

func (s stubResolver) ResolveByCode(ctx context.Context, code string) (*core.TenantContext, error) {
	if s.byCode == nil {
		return nil, errors.New("tenant not found")
	}
	return s.byCode(ctx, code)
}

func (s stubResolver) ResolveByDomain(ctx context.Context, domain string) (*core.TenantContext, error) {
	if s.byDomain == nil {
		return nil, errors.New("tenant not found")
	}
	return s.byDomain(ctx, domain)
}

type stubEnricher struct {
	err   error
	calls int
}

func (s *stubEnricher) EnrichAuth(context.Context) error {
	s.calls++
	return s.err
}

func newTestRouter(mwFuncs ...gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(mwFuncs...)
	return r
}

func decodeResponse(t *testing.T, w *httptest.ResponseRecorder) core.Response {
	t.Helper()
	var resp core.Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response %q: %v", w.Body.String(), err)
	}
	return resp
}

func TestCORS(t *testing.T) {
	r := newTestRouter(mw.CORS([]string{"https://app.example.com/", "http://localhost:5173"}))
	r.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong") })

	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Set("Origin", "https://app.example.com")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Fatalf("allow origin = %q", got)
	}
	if w.Header().Get("Vary") != "Origin" {
		t.Fatal("missing Vary header")
	}
	if w.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatal("missing credentials header")
	}

	req = httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("disallowed origin should not receive CORS headers")
	}

	req = httptest.NewRequest(http.MethodOptions, "/ping", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d", w.Code)
	}
}

func TestCORSWildcard(t *testing.T) {
	r := newTestRouter(mw.CORS([]string{"*"}))
	r.GET("/ping", func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Set("Origin", "https://anything.example.com")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://anything.example.com" {
		t.Fatalf("allow origin = %q", got)
	}
}

func TestRecovery(t *testing.T) {
	r := newTestRouter(mw.Recovery())
	r.GET("/panic", func(c *gin.Context) {
		panic("boom")
	})

	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	req = req.WithContext(core.WithTraceID(req.Context(), "trace-panic"))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", w.Code)
	}
	resp := decodeResponse(t, w)
	if resp.Code != core.CodeInternal || resp.Message != "服务内部错误" || resp.TraceID != "trace-panic" {
		t.Fatalf("unexpected response %+v", resp)
	}
	if resp.Timestamp == 0 {
		t.Fatal("timestamp should be set")
	}
}

func TestTraceID(t *testing.T) {
	r := newTestRouter(mw.TraceID())
	var ctxTrace string
	r.GET("/x", func(c *gin.Context) { ctxTrace = core.TraceIDFrom(c.Request.Context()) })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if len(ctxTrace) != 26 {
		t.Fatalf("generated trace id = %q", ctxTrace)
	}
	if got := w.Header().Get("X-Request-Id"); got != ctxTrace {
		t.Fatalf("response header = %q, ctx = %q", got, ctxTrace)
	}

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("X-Request-Id", "given-trace")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if ctxTrace != "given-trace" {
		t.Fatalf("trace id not propagated: %q", ctxTrace)
	}
	if got := w.Header().Get("X-Request-Id"); got != "given-trace" {
		t.Fatalf("header = %q", got)
	}
}

func TestAccessLog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := core.WithTenant(c.Request.Context(), &core.TenantContext{ID: "t1"})
		ctx = core.WithAuth(ctx, &core.AuthContext{SubjectID: "u1"})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}, mw.AccessLog())
	r.GET("/logged", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/logged", nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d", w.Code)
	}
}

func TestAuthN(t *testing.T) {
	member := &core.AuthContext{SubjectType: core.SubjectMember, SubjectID: "u1"}
	verifier := stubVerifier{fn: func(token string) (*core.AuthContext, error) {
		if token == "good" {
			return member, nil
		}
		return nil, errors.New("bad token")
	}}

	r := newTestRouter(mw.AuthN(verifier, core.AudienceAdmin))
	var gotAuth *core.AuthContext
	r.GET("/x", func(c *gin.Context) {
		gotAuth = core.AuthFrom(c.Request.Context())
		c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusUnauthorized || decodeResponse(t, w).Code != core.CodeUnauthorized {
		t.Fatalf("missing token: status=%d body=%s", w.Code, w.Body.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer bad")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token status = %d", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer good")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("valid token status = %d body=%s", w.Code, w.Body.String())
	}
	if gotAuth != member {
		t.Fatal("auth context not written")
	}

	// 受众不匹配：admin 接口拒绝平台用户。
	platformRouter := newTestRouter(mw.AuthN(verifier, core.AudiencePlatform))
	platformRouter.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
	req = httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer good")
	w = httptest.NewRecorder()
	platformRouter.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden || decodeResponse(t, w).Code != core.CodeForbidden {
		t.Fatalf("audience mismatch: status=%d body=%s", w.Code, w.Body.String())
	}

	// 空受众允许任意主体类型（AI 网关）。
	anyRouter := newTestRouter(mw.AuthN(verifier, ""))
	anyRouter.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
	req = httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer good")
	w = httptest.NewRecorder()
	anyRouter.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("any audience status = %d", w.Code)
	}
}

func TestAuthNEnricher(t *testing.T) {
	auth := &core.AuthContext{SubjectType: core.SubjectMember, SubjectID: "u1"}
	verifier := stubVerifier{fn: func(string) (*core.AuthContext, error) { return auth, nil }}

	ok := &stubEnricher{}
	r := newTestRouter(mw.AuthN(verifier, core.AudienceAdmin, ok))
	r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer any")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || ok.calls != 1 {
		t.Fatalf("status=%d calls=%d", w.Code, ok.calls)
	}

	failing := &stubEnricher{err: core.Unauthorized("会话已失效")}
	r = newTestRouter(mw.AuthN(verifier, core.AudienceAdmin, failing))
	r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("enricher failure status = %d", w.Code)
	}
}

func TestAuthOptional(t *testing.T) {
	member := &core.AuthContext{SubjectType: core.SubjectMember, SubjectID: "u1", Name: "张三"}
	verifier := stubVerifier{fn: func(token string) (*core.AuthContext, error) {
		if token == "good" {
			return member, nil
		}
		return nil, errors.New("bad token")
	}}
	enricher := &stubEnricher{}
	r := newTestRouter(mw.AuthOptional(verifier, enricher))
	var got *core.AuthContext
	r.GET("/x", func(c *gin.Context) {
		got = core.AuthFrom(c.Request.Context())
		c.Status(http.StatusOK)
	})

	// 无 token：匿名放行，不执行 enricher。
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusOK || got != nil || enricher.calls != 0 {
		t.Fatalf("anonymous: status=%d auth=%v calls=%d", w.Code, got, enricher.calls)
	}

	// 无效 token：401。
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer bad")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized || decodeResponse(t, w).Code != core.CodeUnauthorized {
		t.Fatalf("invalid token: status=%d body=%s", w.Code, w.Body.String())
	}

	// 有效 token：写入认证上下文并执行 enricher，不限受众类型。
	req = httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer good")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || got != member || enricher.calls != 1 {
		t.Fatalf("valid token: status=%d auth=%v calls=%d", w.Code, got, enricher.calls)
	}
}

func TestRequirePerm(t *testing.T) {
	gin.SetMode(gin.TestMode)
	build := func(auth *core.AuthContext) *gin.Engine {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			if auth != nil {
				c.Request = c.Request.WithContext(core.WithAuth(c.Request.Context(), auth))
			}
			c.Next()
		}, mw.RequirePerm("iam:user:list"))
		r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
		return r
	}

	w := httptest.NewRecorder()
	build(nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing auth status = %d", w.Code)
	}

	w = httptest.NewRecorder()
	build(&core.AuthContext{Permissions: map[string]struct{}{"other": {}}}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("denied status = %d", w.Code)
	}

	w = httptest.NewRecorder()
	build(&core.AuthContext{Permissions: map[string]struct{}{"iam:user:list": {}}}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("allowed status = %d", w.Code)
	}

	w = httptest.NewRecorder()
	build(&core.AuthContext{Permissions: map[string]struct{}{"*": {}}}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("wildcard status = %d", w.Code)
	}
}

func serveTenant(t *testing.T, v mw.TokenVerifier, res mw.TenantResolver, defaultCode string, req *http.Request) (*httptest.ResponseRecorder, *core.TenantContext) {
	t.Helper()
	var got *core.TenantContext
	r := gin.New()
	r.Use(mw.Tenant(v, res, defaultCode))
	r.GET("/x", func(c *gin.Context) {
		got = core.TenantFrom(c.Request.Context())
		c.Status(http.StatusOK)
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w, got
}

func TestTenantFromToken(t *testing.T) {
	verifier := stubVerifier{fn: func(token string) (*core.AuthContext, error) {
		return &core.AuthContext{TenantID: "t1"}, nil
	}}
	resolver := stubResolver{byID: func(_ context.Context, id string) (*core.TenantContext, error) {
		if id == "t1" {
			return &core.TenantContext{ID: "t1", Code: "demo"}, nil
		}
		return nil, errors.New("not found")
	}}

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer token")
	w, tc := serveTenant(t, verifier, resolver, "", req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if tc == nil || tc.ID != "t1" {
		t.Fatalf("tenant = %+v", tc)
	}
}

func TestTenantHeaderMismatch(t *testing.T) {
	var hookTenant, hookCode string
	mw.SetTenantMismatchHook(func(_ context.Context, jwtTenantID, headerCode string) {
		hookTenant, hookCode = jwtTenantID, headerCode
	})
	t.Cleanup(func() { mw.SetTenantMismatchHook(nil) })

	verifier := stubVerifier{fn: func(string) (*core.AuthContext, error) {
		return &core.AuthContext{TenantID: "t1"}, nil
	}}
	resolver := stubResolver{
		byID: func(context.Context, string) (*core.TenantContext, error) {
			return &core.TenantContext{ID: "t1", Code: "a"}, nil
		},
		byCode: func(context.Context, string) (*core.TenantContext, error) {
			return &core.TenantContext{ID: "t2", Code: "b"}, nil
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer token")
	req.Header.Set("X-Tenant-Code", "b")
	w, _ := serveTenant(t, verifier, resolver, "", req)
	if w.Code != http.StatusForbidden || decodeResponse(t, w).Code != core.CodeTenantMismatch {
		t.Fatalf("mismatch status=%d body=%s", w.Code, w.Body.String())
	}
	if hookTenant != "t1" || hookCode != "b" {
		t.Fatalf("hook args = %q/%q", hookTenant, hookCode)
	}
}

func TestTenantHeaderResolveError(t *testing.T) {
	verifier := stubVerifier{}
	resolver := stubResolver{byCode: func(context.Context, string) (*core.TenantContext, error) {
		return nil, core.NotFound("租户不存在")
	}}
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("X-Tenant-Code", "missing")
	w, _ := serveTenant(t, verifier, resolver, "", req)
	if w.Code != http.StatusNotFound || decodeResponse(t, w).Code != core.CodeNotFound {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestTenantSiteCodePriority(t *testing.T) {
	var resolved string
	resolver := stubResolver{byCode: func(_ context.Context, code string) (*core.TenantContext, error) {
		resolved = code
		return &core.TenantContext{ID: code, Code: code}, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("X-Site-Code", "site")
	req.Header.Set("X-Tenant-Code", "tenant")
	w, tc := serveTenant(t, stubVerifier{}, resolver, "", req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if resolved != "site" || tc == nil || tc.Code != "site" {
		t.Fatalf("resolved=%q tenant=%+v", resolved, tc)
	}
}

func TestTenantFromHost(t *testing.T) {
	resolver := stubResolver{byDomain: func(_ context.Context, domain string) (*core.TenantContext, error) {
		if domain == "shop.example.com" {
			return &core.TenantContext{ID: "t-host", Code: "shop"}, nil
		}
		return nil, errors.New("not found")
	}}
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Host = "shop.example.com:8080"
	w, tc := serveTenant(t, stubVerifier{}, resolver, "", req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if tc == nil || tc.ID != "t-host" {
		t.Fatalf("tenant = %+v", tc)
	}
}

func TestTenantDefaultFallback(t *testing.T) {
	resolver := stubResolver{byCode: func(_ context.Context, code string) (*core.TenantContext, error) {
		if code == "demo" {
			return &core.TenantContext{ID: "t-demo", Code: "demo"}, nil
		}
		return nil, errors.New("not found")
	}}
	// localhost 不参与域名解析，应回落到默认租户。
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Host = "localhost:5173"
	w, tc := serveTenant(t, stubVerifier{}, resolver, "demo", req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if tc == nil || tc.Code != "demo" {
		t.Fatalf("tenant = %+v", tc)
	}
}

func TestTenantUnresolved(t *testing.T) {
	w, tc := serveTenant(t, stubVerifier{}, stubResolver{}, "", httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if tc != nil {
		t.Fatalf("expected nil tenant, got %+v", tc)
	}
}

func TestRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(mw.RateLimit(cache.NewMemory(), 2, time.Minute))
	r.GET("/limited", func(c *gin.Context) { c.Status(http.StatusOK) })

	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/limited", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("request %d status = %d", i, w.Code)
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/limited", nil))
	if w.Code != http.StatusTooManyRequests || decodeResponse(t, w).Code != core.CodeTooManyRequest {
		t.Fatalf("rate limited status=%d body=%s", w.Code, w.Body.String())
	}
}

type failingCache struct{}

func (failingCache) Get(context.Context, string) (string, bool, error) { return "", false, nil }
func (failingCache) Set(context.Context, string, string, time.Duration) error {
	return nil
}
func (failingCache) Delete(context.Context, string) error { return nil }
func (failingCache) Increment(context.Context, string, time.Duration) (int64, error) {
	return 0, errors.New("cache down")
}
func (failingCache) Close() error { return nil }

func TestRateLimitCacheFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(mw.RateLimit(failingCache{}, 1, time.Minute))
	r.GET("/limited", func(c *gin.Context) { c.Status(http.StatusOK) })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/limited", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("cache failure should pass through, got %d", w.Code)
	}
}
