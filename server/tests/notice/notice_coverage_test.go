package notice_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/notice"
	"github.com/gin-gonic/gin"
)

func noticeCall(t *testing.T, h gin.HandlerFunc, method, target, body string, params map[string]string, ctx context.Context) (*httptest.ResponseRecorder, core.Response) {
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

func noticeDataID(t *testing.T, resp core.Response) string {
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

func TestNoticeHandlers(t *testing.T) {
	svc, _, ctxA, _ := setupNotice(t)
	h := notice.NewHandler(svc)
	authCtx := core.WithTenant(core.WithAuth(context.Background(), &core.AuthContext{
		SubjectType: core.SubjectMember, SubjectID: "u1",
	}), &core.TenantContext{ID: "t1", Mode: "shared"})

	if rec, resp := noticeCall(t, h.List, http.MethodGet, "/notices?page=1&pageSize=10", "", nil, authCtx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("list handler: %d/%d", rec.Code, resp.Code)
	}
	if rec, _ := noticeCall(t, h.List, http.MethodGet, "/notices?status=published&keyword=公告", "", nil, authCtx); rec.Code != http.StatusOK {
		t.Fatalf("list filtered handler: %d", rec.Code)
	}

	saveRec, saveResp := noticeCall(t, h.Save, http.MethodPost, "/notices",
		`{"title":"公告一","content":"内容","kind":"activity","level":"warning","status":"published","pinned":true,"sort":1}`, nil, authCtx)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("save handler: %d/%d", saveRec.Code, saveResp.Code)
	}
	publishedID := noticeDataID(t, saveResp)
	if rec, _ := noticeCall(t, h.Save, http.MethodPost, "/notices", `{`, nil, authCtx); rec.Code != http.StatusBadRequest {
		t.Fatalf("save bad json should 400: %d", rec.Code)
	}
	if rec, _ := noticeCall(t, h.Save, http.MethodPut, "/notices/missing", `{"title":"x"}`, map[string]string{"id": "missing"}, authCtx); rec.Code != http.StatusNotFound {
		t.Fatalf("save missing should 404: %d", rec.Code)
	}

	draftRec, draftResp := noticeCall(t, h.Save, http.MethodPost, "/notices", `{"title":"草稿"}`, nil, authCtx)
	if draftRec.Code != http.StatusOK {
		t.Fatalf("save draft: %d/%d", draftRec.Code, draftResp.Code)
	}
	draftID := noticeDataID(t, draftResp)
	if rec, _ := noticeCall(t, h.Publish, http.MethodPost, "/notices/"+draftID+"/publish", "", map[string]string{"id": draftID}, authCtx); rec.Code != http.StatusOK {
		t.Fatalf("publish handler: %d", rec.Code)
	}
	if rec, _ := noticeCall(t, h.Publish, http.MethodPost, "/notices/missing/publish", "", map[string]string{"id": "missing"}, authCtx); rec.Code != http.StatusNotFound {
		t.Fatalf("publish missing should 404: %d", rec.Code)
	}

	if rec, _ := noticeCall(t, h.ClientList, http.MethodGet, "/notices?page=1&pageSize=10", "", nil, authCtx); rec.Code != http.StatusOK {
		t.Fatalf("client list handler: %d", rec.Code)
	}
	if rec, _ := noticeCall(t, h.ClientList, http.MethodGet, "/notices", "", nil, ctxA); rec.Code != http.StatusOK {
		t.Fatalf("client list without auth handle: %d", rec.Code)
	}
	if rec, _ := noticeCall(t, h.ClientUnread, http.MethodGet, "/notices/unread", "", nil, authCtx); rec.Code != http.StatusOK {
		t.Fatalf("client unread handler: %d", rec.Code)
	}
	if rec, _ := noticeCall(t, h.ClientRead, http.MethodPost, "/notices/"+publishedID+"/read", "", map[string]string{"id": publishedID}, authCtx); rec.Code != http.StatusOK {
		t.Fatalf("client read handler: %d", rec.Code)
	}
	if rec, _ := noticeCall(t, h.ClientRead, http.MethodPost, "/notices/missing/read", "", map[string]string{"id": "missing"}, authCtx); rec.Code != http.StatusNotFound {
		t.Fatalf("client read missing should 404: %d", rec.Code)
	}
	if rec, _ := noticeCall(t, h.ClientReadAll, http.MethodPost, "/notices/read-all", "", nil, authCtx); rec.Code != http.StatusOK {
		t.Fatalf("client read all handler: %d", rec.Code)
	}

	if rec, _ := noticeCall(t, h.Delete, http.MethodDelete, "/notices/"+draftID, "", map[string]string{"id": draftID}, authCtx); rec.Code != http.StatusOK {
		t.Fatalf("delete handler: %d", rec.Code)
	}
	if rec, _ := noticeCall(t, h.Delete, http.MethodDelete, "/notices/"+draftID, "", map[string]string{"id": draftID}, authCtx); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing should 404: %d", rec.Code)
	}
}

func TestNoticeModuleRegistration(t *testing.T) {
	mod := notice.NewModule(nil)
	if len(mod.Permissions()) == 0 || len(mod.Menus()) == 0 {
		t.Fatal("module metadata should not be empty")
	}
	registrar := core.NewRouteRegistrar()
	mod.RegisterRoutes(registrar)
	if len(registrar.All()) != 10 {
		t.Fatalf("unexpected route count: %d", len(registrar.All()))
	}
}
