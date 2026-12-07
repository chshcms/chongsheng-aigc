package user_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/user"
	"github.com/gin-gonic/gin"
)

func userRequest(t *testing.T, h gin.HandlerFunc, method, target, body string, params map[string]string, ctx context.Context) (*httptest.ResponseRecorder, core.Response) {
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

func userDataID(t *testing.T, resp core.Response) string {
	t.Helper()
	data, ok := resp.Data.(map[string]any)
	if !ok {
		t.Fatalf("unexpected response data: %+v", resp)
	}
	id, _ := data["id"].(string)
	if id == "" {
		t.Fatalf("response missing id: %+v", data)
	}
	return id
}

func TestUserHandlers(t *testing.T) {
	svc, ctxA, _ := setupUser(t)
	h := user.NewHandler(svc)
	authCtx := core.WithTenant(core.WithAuth(context.Background(), &core.AuthContext{
		SubjectType: core.SubjectEndUser, SubjectID: "u1",
	}), &core.TenantContext{ID: "t1", Mode: "shared"})

	if rec, _ := userRequest(t, h.Favorites, http.MethodGet, "/client/favorites", "", nil, ctxA); rec.Code != http.StatusUnauthorized {
		t.Fatalf("favorites without auth should 401: %d", rec.Code)
	}
	if rec, resp := userRequest(t, h.Favorites, http.MethodGet, "/client/favorites?targetType=work", "", nil, authCtx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("favorites handler: %d/%d", rec.Code, resp.Code)
	}

	if rec, _ := userRequest(t, h.AddFavorite, http.MethodPost, "/client/favorites", `{`, nil, authCtx); rec.Code != http.StatusBadRequest {
		t.Fatalf("add favorite bad json should 400: %d", rec.Code)
	}
	if rec, _ := userRequest(t, h.AddFavorite, http.MethodPost, "/client/favorites", `{"targetType":"work","targetId":"w1"}`, nil, ctxA); rec.Code != http.StatusUnauthorized {
		t.Fatalf("add favorite without auth should 401: %d", rec.Code)
	}
	addRec, addResp := userRequest(t, h.AddFavorite, http.MethodPost, "/client/favorites",
		`{"targetType":"work","targetId":"w1","title":"作品","meta":{"cover":"/a.png"}}`, nil, authCtx)
	if addRec.Code != http.StatusOK {
		t.Fatalf("add favorite handler: %d/%d", addRec.Code, addResp.Code)
	}
	favoriteID := userDataID(t, addResp)
	if rec, _ := userRequest(t, h.RemoveFavorite, http.MethodDelete, "/client/favorites/missing", "", map[string]string{"id": "missing"}, authCtx); rec.Code != http.StatusNotFound {
		t.Fatalf("remove missing favorite should 404: %d", rec.Code)
	}
	if rec, _ := userRequest(t, h.RemoveFavorite, http.MethodDelete, "/client/favorites/"+favoriteID, "", map[string]string{"id": favoriteID}, authCtx); rec.Code != http.StatusOK {
		t.Fatalf("remove favorite handler: %d", rec.Code)
	}

	accountCtx := core.WithTenant(core.WithAuth(context.Background(), &core.AuthContext{AccountID: "acct-1"}), &core.TenantContext{ID: "t1", Mode: "shared"})
	if rec, _ := userRequest(t, h.AddFavorite, http.MethodPost, "/client/favorites", `{"targetType":"app","targetId":"a1"}`, nil, accountCtx); rec.Code != http.StatusOK {
		t.Fatalf("account fallback owner should work: %d", rec.Code)
	}

	if rec, _ := userRequest(t, h.CreateFeedback, http.MethodPost, "/client/feedback", `{`, nil, authCtx); rec.Code != http.StatusBadRequest {
		t.Fatalf("feedback bad json should 400: %d", rec.Code)
	}
	if rec, _ := userRequest(t, h.CreateFeedback, http.MethodPost, "/client/feedback", `{"content":"打不开"}`, nil, ctxA); rec.Code != http.StatusUnauthorized {
		t.Fatalf("feedback without auth should 401: %d", rec.Code)
	}
	fbRec, fbResp := userRequest(t, h.CreateFeedback, http.MethodPost, "/client/feedback",
		`{"content":"页面打不开","contact":"a@b.com","page":"/work"}`, nil, authCtx)
	if fbRec.Code != http.StatusOK {
		t.Fatalf("create feedback handler: %d/%d", fbRec.Code, fbResp.Code)
	}
	feedbackID := userDataID(t, fbResp)
	if rec, _ := userRequest(t, h.Feedback, http.MethodGet, "/client/feedback", "", nil, authCtx); rec.Code != http.StatusOK {
		t.Fatalf("feedback list handler: %d", rec.Code)
	}
	if rec, _ := userRequest(t, h.Feedback, http.MethodGet, "/client/feedback", "", nil, ctxA); rec.Code != http.StatusUnauthorized {
		t.Fatalf("feedback list without auth should 401: %d", rec.Code)
	}

	if rec, _ := userRequest(t, h.TrackEvent, http.MethodPost, "/client/events", `{`, nil, authCtx); rec.Code != http.StatusBadRequest {
		t.Fatalf("track event bad json should 400: %d", rec.Code)
	}
	if rec, _ := userRequest(t, h.TrackEvent, http.MethodPost, "/client/events", `{"name":"page_view","page":"/home","meta":{"from":"test"}}`, nil, authCtx); rec.Code != http.StatusOK {
		t.Fatalf("track event handler: %d", rec.Code)
	}

	if rec, _ := userRequest(t, h.AdminFeedbacks, http.MethodGet, "/admin/user-feedbacks?status=pending", "", nil, authCtx); rec.Code != http.StatusOK {
		t.Fatalf("admin feedbacks handler: %d", rec.Code)
	}
	if rec, _ := userRequest(t, h.ReplyFeedback, http.MethodPost, "/admin/user-feedbacks/"+feedbackID+"/reply", `{`, map[string]string{"id": feedbackID}, authCtx); rec.Code != http.StatusBadRequest {
		t.Fatalf("reply bad json should 400: %d", rec.Code)
	}
	if rec, _ := userRequest(t, h.ReplyFeedback, http.MethodPost, "/admin/user-feedbacks/missing/reply", `{"reply":"ok"}`, map[string]string{"id": "missing"}, authCtx); rec.Code != http.StatusNotFound {
		t.Fatalf("reply missing should 404: %d", rec.Code)
	}
	if rec, resp := userRequest(t, h.ReplyFeedback, http.MethodPost, "/admin/user-feedbacks/"+feedbackID+"/reply",
		`{"reply":"已修复"}`, map[string]string{"id": feedbackID}, authCtx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("reply handler: %d/%d", rec.Code, resp.Code)
	}
}

func TestUserModuleRegistration(t *testing.T) {
	mod := user.NewModule(nil)
	if len(mod.Permissions()) == 0 || len(mod.Menus()) == 0 {
		t.Fatal("module metadata should not be empty")
	}
	registrar := core.NewRouteRegistrar()
	mod.RegisterRoutes(registrar)
	if len(registrar.All()) != 8 {
		t.Fatalf("unexpected route count: %d", len(registrar.All()))
	}
}
