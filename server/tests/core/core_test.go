package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

func TestNewID(t *testing.T) {
	seen := make(map[string]struct{}, 100)
	for i := 0; i < 100; i++ {
		id := core.NewID()
		if len(id) != 26 {
			t.Fatalf("id %q length = %d, want 26", id, len(id))
		}
		if _, ok := seen[id]; ok {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = struct{}{}
	}
}

func TestAppError(t *testing.T) {
	err := core.BadRequest("bad request")
	if err.Code != core.CodeBadRequest || err.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("unexpected error %+v", err)
	}
	if got := err.Error(); got != "10001 bad request" {
		t.Fatalf("Error() = %q", got)
	}
	if err.Unwrap() != nil {
		t.Fatal("expected nil cause")
	}

	cause := errors.New("db down")
	withCause := core.Internal(cause)
	if withCause.Code != core.CodeInternal || withCause.HTTPStatus != http.StatusInternalServerError {
		t.Fatalf("unexpected error %+v", withCause)
	}
	if !strings.Contains(withCause.Error(), "db down") {
		t.Fatalf("Error() should include cause: %q", withCause.Error())
	}
	if !errors.Is(withCause, cause) {
		t.Fatal("Unwrap should expose cause")
	}
}

func TestErrorConstructors(t *testing.T) {
	cases := []struct {
		err    *core.AppError
		code   int
		status int
	}{
		{core.NotFound("x"), core.CodeNotFound, http.StatusNotFound},
		{core.Conflict("x"), core.CodeConflict, http.StatusConflict},
		{core.Unauthorized("x"), core.CodeUnauthorized, http.StatusUnauthorized},
		{core.Forbidden("x"), core.CodeForbidden, http.StatusForbidden},
		{core.TooManyRequests("x"), core.CodeTooManyRequest, http.StatusTooManyRequests},
		{core.TenantRequired(), core.CodeTenantNotFound, http.StatusForbidden},
		{core.TenantMismatch(), core.CodeTenantMismatch, http.StatusForbidden},
		{core.AIUnavailable("x"), core.CodeAIUnavailable, http.StatusServiceUnavailable},
		{core.AIQuota("x"), core.CodeAIQuota, http.StatusForbidden},
		{core.AIBlocked("x"), core.CodeAIBlocked, http.StatusBadRequest},
		{core.AIProviderMissing("x"), core.CodeAIProviderMiss, http.StatusBadRequest},
		{core.AITaskNotFound("x"), core.CodeAITaskNotFound, http.StatusNotFound},
		{core.AITaskStatus("x"), core.CodeAITaskStatus, http.StatusConflict},
		{core.AIModeLimited("x"), core.CodeAIModeImmutable, http.StatusForbidden},
	}
	for _, c := range cases {
		if c.err.Code != c.code || c.err.HTTPStatus != c.status {
			t.Fatalf("%+v: got code=%d status=%d", c.err, c.err.Code, c.err.HTTPStatus)
		}
	}
}

func TestAsAppErrorWrapsGeneric(t *testing.T) {
	appErr := core.AsAppError(errors.New("boom"))
	if appErr.Code != core.CodeInternal || appErr.HTTPStatus != http.StatusInternalServerError {
		t.Fatalf("unexpected conversion %+v", appErr)
	}
	if !strings.Contains(appErr.Error(), "boom") {
		t.Fatal("cause should be preserved")
	}
}

func TestTenantContext(t *testing.T) {
	if core.TenantFrom(nil) != nil {
		t.Fatal("nil ctx should yield nil tenant")
	}
	if core.TenantFrom(context.Background()) != nil {
		t.Fatal("empty ctx should yield nil tenant")
	}

	tc := &core.TenantContext{ID: "t1", Code: "demo", Mode: "shared"}
	ctx := core.WithTenant(context.Background(), tc)
	got := core.TenantFrom(ctx)
	if got == nil || got.ID != "t1" || got.Code != "demo" {
		t.Fatalf("tenant = %+v", got)
	}
}

func TestPlatformContext(t *testing.T) {
	if core.IsPlatform(nil) || core.IsPlatform(context.Background()) {
		t.Fatal("empty ctx should not be platform")
	}
	if !core.IsPlatform(core.WithPlatform(context.Background())) {
		t.Fatal("platform ctx not detected")
	}
}

func TestTraceIDContext(t *testing.T) {
	if core.TraceIDFrom(nil) != "" {
		t.Fatal("nil ctx should yield empty trace id")
	}
	ctx := core.WithTraceID(context.Background(), "trace-1")
	if got := core.TraceIDFrom(ctx); got != "trace-1" {
		t.Fatalf("trace = %q", got)
	}
}

func TestAuthContextHasPermission(t *testing.T) {
	var nilAuth *core.AuthContext
	if nilAuth.HasPermission("any") {
		t.Fatal("nil auth should deny")
	}
	auth := &core.AuthContext{Permissions: map[string]struct{}{"a:b": {}}}
	if !auth.HasPermission("a:b") {
		t.Fatal("expected permission")
	}
	if auth.HasPermission("a:c") {
		t.Fatal("unexpected permission")
	}
	auth.Permissions["*"] = struct{}{}
	if !auth.HasPermission("anything") {
		t.Fatal("wildcard should allow")
	}

	ctx := core.WithAuth(context.Background(), auth)
	if core.AuthFrom(ctx) != auth {
		t.Fatal("auth not stored")
	}
	if core.AuthFrom(nil) != nil || core.AuthFrom(context.Background()) != nil {
		t.Fatal("missing auth should be nil")
	}
}

func TestResponseOK(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Request = c.Request.WithContext(core.WithTraceID(c.Request.Context(), "trace-ok"))

	core.OK(c, gin.H{"foo": "bar"})

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var resp core.Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Code != core.CodeOK || resp.Message != "ok" || resp.TraceID != "trace-ok" || resp.Timestamp == 0 {
		t.Fatalf("unexpected response %+v", resp)
	}
	data, ok := resp.Data.(map[string]any)
	if !ok || data["foo"] != "bar" {
		t.Fatalf("unexpected data %v", resp.Data)
	}
}

func TestResponseFail(t *testing.T) {
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	core.Fail(c, core.NotFound("missing"))
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d", w.Code)
	}
	var resp core.Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Code != core.CodeNotFound || resp.Message != "missing" {
		t.Fatalf("unexpected response %+v", resp)
	}
	if !c.IsAborted() {
		t.Fatal("Fail should abort context")
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	core.Fail(c, errors.New("boom"))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("generic error status = %d", w.Code)
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	core.Fail(c, core.NewError(42, "no status", 0))
	if w.Code != http.StatusOK {
		t.Fatalf("zero http status should fall back to 200, got %d", w.Code)
	}
}

func TestPageQueryHelpers(t *testing.T) {
	q := core.PageQuery{Page: 3, PageSize: 20}
	if got := q.Offset(); got != 40 {
		t.Fatalf("Offset() = %d", got)
	}
	if got := q.String(); got != "page=3&pageSize=20" {
		t.Fatalf("String() = %q", got)
	}

	empty := core.NewPageResult[string](nil, 0, core.PageQuery{Page: 1, PageSize: 10})
	if empty.List == nil || len(empty.List) != 0 {
		t.Fatalf("nil list should become empty slice: %+v", empty)
	}
	filled := core.NewPageResult([]string{"a"}, 1, core.PageQuery{Page: 2, PageSize: 5})
	if len(filled.List) != 1 || filled.Total != 1 || filled.Page != 2 || filled.PageSize != 5 {
		t.Fatalf("unexpected page result %+v", filled)
	}
}

func TestAudienceBasePath(t *testing.T) {
	cases := map[core.Audience]string{
		core.AudiencePlatform: "/api/v1/platform",
		core.AudienceAdmin:    "/api/v1/admin",
		core.AudienceClient:   "/api/v1/client",
		core.AudienceOpen:     "/api/v1/open",
		core.AudienceAny:      "/api/v1",
	}
	for audience, want := range cases {
		if got := audience.BasePath(); got != want {
			t.Fatalf("%s BasePath() = %q, want %q", audience, got, want)
		}
	}
}

func TestRouteOptionsAndRegistrar(t *testing.T) {
	mw := func(*gin.Context) {}
	r := core.Route{Method: http.MethodGet, Path: "/x"}
	core.Public()(&r)
	core.Perm("x:view")(&r)
	core.Use(mw)(&r)
	if !r.Public || r.Permission != "x:view" || len(r.Middlewares) != 1 {
		t.Fatalf("options not applied: %+v", r)
	}
	if got := r.MethodPath(); got != "GET /x" {
		t.Fatalf("MethodPath() = %q", got)
	}

	reg := core.NewRouteRegistrar()
	reg.Add(core.AudienceAdmin, http.MethodPost, "/y", func(*gin.Context) {}, core.Perm("y:create"))
	all := reg.All()
	if len(all) != 1 {
		t.Fatalf("routes = %d", len(all))
	}
	if all[0].Audience != core.AudienceAdmin || all[0].Route.Permission != "y:create" {
		t.Fatalf("unexpected route %+v", all[0])
	}
}

func TestEventBus(t *testing.T) {
	bus := core.NewEventBus()
	var calls int
	failing := errors.New("handler failed")
	bus.Subscribe("user.created", func(context.Context, core.Event) error {
		calls++
		return failing
	})
	bus.Subscribe("user.created", func(context.Context, core.Event) error {
		calls++
		return nil
	})

	bus.Publish(context.Background(), core.Event{Name: "user.created", Payload: 1})
	if calls != 2 {
		t.Fatalf("expected 2 handler calls, got %d", calls)
	}
	bus.Publish(context.Background(), core.Event{Name: "unknown"})
	if calls != 2 {
		t.Fatalf("unknown event should not dispatch, got %d", calls)
	}
}

func TestCipherRoundTrip(t *testing.T) {
	if _, err := core.NewCipher([]byte("short")); err == nil {
		t.Fatal("expected key length error")
	}
	key := []byte(strings.Repeat("k", 32))
	cipher, err := core.NewCipher(key)
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	encoded, err := cipher.Encrypt("secret-value")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if encoded == "secret-value" {
		t.Fatal("ciphertext should differ from plaintext")
	}
	decoded, err := cipher.Decrypt(encoded)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if decoded != "secret-value" {
		t.Fatalf("decoded = %q", decoded)
	}

	if _, err := cipher.Decrypt("not-base64!"); err == nil {
		t.Fatal("expected base64 error")
	}
	if _, err := cipher.Decrypt("c2hvcnQ="); err == nil {
		t.Fatal("expected short ciphertext error")
	}
	tampered := []byte(encoded)
	tampered[len(tampered)-1] ^= 'A'
	if _, err := cipher.Decrypt(string(tampered)); err == nil {
		t.Fatal("expected authentication error for tampered ciphertext")
	}
}
