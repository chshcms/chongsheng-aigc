package decoration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/decoration"
	"github.com/gin-gonic/gin"
)

func decRequest(t *testing.T, h gin.HandlerFunc, method, target, body string, params map[string]string, ctx context.Context) (*httptest.ResponseRecorder, core.Response) {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	var req *http.Request
	if reader == nil {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, reader)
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

func decPageID(t *testing.T, resp core.Response) string {
	t.Helper()
	data, ok := resp.Data.(map[string]any)
	if !ok {
		t.Fatalf("unexpected response data: %+v", resp)
	}
	id, _ := data["id"].(string)
	if id == "" {
		t.Fatalf("response missing page id: %+v", data)
	}
	return id
}

func TestDecorationHandlers(t *testing.T) {
	svc, ctx := setupDecoration(t)
	h := decoration.NewHandler(svc)
	pages, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var home decoration.View
	for _, item := range pages {
		if item.Key == "home" && item.Terminal == decoration.TemplateTerminalWAP {
			home = item
		}
	}
	if home.ID == "" {
		t.Fatal("home page not seeded")
	}

	if rec, resp := decRequest(t, h.List, http.MethodGet, "/decoration/pages", "", nil, ctx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("list handler: %d/%d", rec.Code, resp.Code)
	}
	if rec, _ := decRequest(t, h.Get, http.MethodGet, "/decoration/pages/"+home.ID, "", map[string]string{"id": home.ID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("get handler: %d", rec.Code)
	}
	if rec, _ := decRequest(t, h.Get, http.MethodGet, "/decoration/pages/missing", "", map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("get missing handler: %d", rec.Code)
	}

	createdRec, createdResp := decRequest(t, h.Create, http.MethodPost, "/decoration/pages",
		`{"key":"promo","title":"活动页","blocks":[{"type":"hero","props":{"title":"hi"}}]}`, nil, ctx)
	if createdRec.Code != http.StatusOK {
		t.Fatalf("create handler: %d/%d", createdRec.Code, createdResp.Code)
	}
	promoID := decPageID(t, createdResp)
	if rec, _ := decRequest(t, h.Create, http.MethodPost, "/decoration/pages", `{"key":"promo"}`, nil, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate create should 400: %d", rec.Code)
	}
	if rec, _ := decRequest(t, h.Create, http.MethodPost, "/decoration/pages", `{`, nil, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json create should 400: %d", rec.Code)
	}
	if rec, _ := decRequest(t, h.Create, http.MethodPost, "/decoration/pages", `{"key":"Bogus Key"}`, nil, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid key create should 400: %d", rec.Code)
	}

	if rec, resp := decRequest(t, h.Save, http.MethodPut, "/decoration/pages/"+home.ID,
		`{"title":"首页","blocks":[{"type":"hero","props":{"title":"v1"}},{"type":"richText","props":{"content":"正文"}}]}`,
		map[string]string{"id": home.ID}, ctx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("save handler: %d/%d", rec.Code, resp.Code)
	}
	if rec, _ := decRequest(t, h.Save, http.MethodPut, "/decoration/pages/missing", `{}`, map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("save missing should 404: %d", rec.Code)
	}
	if rec, _ := decRequest(t, h.Save, http.MethodPut, "/decoration/pages/"+home.ID, `{`, map[string]string{"id": home.ID}, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json save should 400: %d", rec.Code)
	}

	if rec, _ := decRequest(t, h.Publish, http.MethodPost, "/decoration/pages/"+home.ID+"/publish", `{"grayPercent":50}`, map[string]string{"id": home.ID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("publish handler: %d", rec.Code)
	}
	if rec, _ := decRequest(t, h.Publish, http.MethodPost, "/decoration/pages/missing/publish", "", map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("publish missing should 404: %d", rec.Code)
	}

	if rec, resp := decRequest(t, h.Versions, http.MethodGet, "/decoration/pages/"+home.ID+"/versions", "", map[string]string{"id": home.ID}, ctx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("versions handler: %d/%d", rec.Code, resp.Code)
	}
	if rec, _ := decRequest(t, h.Rollback, http.MethodPost, "/decoration/pages/"+home.ID+"/rollback", `{"version":1}`, map[string]string{"id": home.ID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("rollback handler: %d", rec.Code)
	}
	if rec, _ := decRequest(t, h.Rollback, http.MethodPost, "/decoration/pages/"+home.ID+"/rollback", `{}`, map[string]string{"id": home.ID}, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("rollback without version should 400: %d", rec.Code)
	}

	if rec, resp := decRequest(t, h.Preview, http.MethodGet, "/decoration/pages/"+home.ID+"/preview", "", map[string]string{"id": home.ID}, ctx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("preview handler: %d/%d", rec.Code, resp.Code)
	}
	if rec, _ := decRequest(t, h.Preview, http.MethodGet, "/decoration/pages/missing/preview", "", map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("preview missing should 404: %d", rec.Code)
	}

	dupRec, dupResp := decRequest(t, h.Duplicate, http.MethodPost, "/decoration/pages/"+home.ID+"/duplicate", `{"key":"home-two"}`, map[string]string{"id": home.ID}, ctx)
	if dupRec.Code != http.StatusOK {
		t.Fatalf("duplicate handler: %d/%d", dupRec.Code, dupResp.Code)
	}
	if rec, _ := decRequest(t, h.Duplicate, http.MethodPost, "/decoration/pages/missing/duplicate", `{}`, map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("duplicate missing should 404: %d", rec.Code)
	}
	if rec, _ := decRequest(t, h.Delete, http.MethodDelete, "/decoration/pages/"+promoID, "", map[string]string{"id": promoID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("delete handler: %d", rec.Code)
	}
	if rec, _ := decRequest(t, h.Delete, http.MethodDelete, "/decoration/pages/"+home.ID, "", map[string]string{"id": home.ID}, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("delete home should 400: %d", rec.Code)
	}

	if rec, _ := decRequest(t, h.PublicPage, http.MethodGet, "/site/pages/home", "", map[string]string{"key": "home"}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("public page handler: %d", rec.Code)
	}
	if rec, _ := decRequest(t, h.PublicPage, http.MethodGet, "/site/pages/missing", "", map[string]string{"key": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("public page missing should 404: %d", rec.Code)
	}
	if rec, _ := decRequest(t, h.PublicMenu, http.MethodGet, "/site/pages", "", nil, ctx); rec.Code != http.StatusOK {
		t.Fatalf("public menu handler: %d", rec.Code)
	}
}

func TestDecorationServiceEdges(t *testing.T) {
	svc, ctx := setupDecoration(t)
	if pages, err := svc.List(ctx); err != nil || len(pages) != 10 {
		t.Fatalf("first list: %d %v", len(pages), err)
	}
	// 第二次调用走 ensureDefaults 已有数据分支。
	if _, err := svc.List(ctx); err != nil {
		t.Fatalf("second list: %v", err)
	}

	if _, err := svc.Create(ctx, decoration.PageInput{Key: "  "}); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("empty key should fail: %v", err)
	}
	if _, err := svc.Create(ctx, decoration.PageInput{Key: "Bad Key!"}); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("invalid key should fail: %v", err)
	}
	created, err := svc.Create(ctx, decoration.PageInput{Key: "Promo", Blocks: []decoration.Block{{Type: "hero"}}})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Key != "promo" || created.Title != "promo" || len(created.Blocks) != 1 {
		t.Fatalf("unexpected created page: %+v", created)
	}
	if _, err := svc.Create(ctx, decoration.PageInput{Key: "promo"}); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("duplicate key should fail: %v", err)
	}
	if _, err := svc.Create(ctx, decoration.PageInput{Key: "broken", Blocks: []decoration.Block{{Type: "x", Props: map[string]any{"bad": make(chan int)}}}}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("unmarshalable blocks should fail: %v", err)
	}

	if _, err := svc.Get(ctx, "missing"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("get missing should 404: %v", err)
	}
	got, err := svc.Get(ctx, created.ID)
	if err != nil || got.Key != "promo" || len(got.Blocks) != 1 {
		t.Fatalf("get: %+v %v", got, err)
	}
	preview, err := svc.PreviewDraft(ctx, created.ID)
	if err != nil || preview.Key != "promo" || len(preview.Blocks) != 1 {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	if _, err := svc.PreviewDraft(ctx, "missing"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("preview missing should 404: %v", err)
	}

	// 保存边界：类型为空、无法序列化、标题为空保留原值、空 ID 自动生成。
	if _, err := svc.Save(ctx, created.ID, decoration.PageInput{Blocks: []decoration.Block{{Type: "  "}}}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("empty block type should fail: %v", err)
	}
	if _, err := svc.Save(ctx, created.ID, decoration.PageInput{Blocks: []decoration.Block{{Type: "hero", Props: map[string]any{"bad": make(chan int)}}}}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("unmarshalable props should fail: %v", err)
	}
	saved, err := svc.Save(ctx, created.ID, decoration.PageInput{Blocks: []decoration.Block{{Type: "hero", Props: map[string]any{"title": "v1"}}}, Title: ""})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if saved.Title != "promo" || len(saved.Blocks) != 1 || saved.Blocks[0].ID == "" || saved.Blocks[0].Props == nil {
		t.Fatalf("unexpected save result: %+v", saved)
	}
	if _, err := svc.Save(ctx, "missing", decoration.PageInput{Blocks: []decoration.Block{{Type: "hero"}}}); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("save missing should 404: %v", err)
	}

	if published, err := svc.Publish(ctx, created.ID); err != nil || published.CurrentVersion != 1 || published.Status != decoration.StatusPublished {
		t.Fatalf("publish: %+v %v", published, err)
	}
	if _, err := svc.PublishWithRollout(ctx, created.ID, -1); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("negative percent should fail: %v", err)
	}
	if _, err := svc.Publish(ctx, "missing"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("publish missing should 404: %v", err)
	}
	if versions, err := svc.Versions(ctx, created.ID); err != nil || len(versions) != 1 {
		t.Fatalf("versions: %d %v", len(versions), err)
	}
	if versions, err := svc.Versions(ctx, "missing"); err != nil || len(versions) != 0 {
		t.Fatalf("missing versions should be empty: %d %v", len(versions), err)
	}
	if _, err := svc.Rollback(ctx, created.ID, 9); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("rollback missing version should 404: %v", err)
	}
	if rolled, err := svc.Rollback(ctx, created.ID, 1); err != nil || rolled.CurrentVersion != 1 {
		t.Fatalf("rollback: %+v %v", rolled, err)
	}
	if _, err := svc.Rollback(ctx, "missing", 1); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("rollback missing page should 404: %v", err)
	}

	// 空草稿不能发布。
	empty, err := svc.Create(ctx, decoration.PageInput{Key: "empty"})
	if err != nil {
		t.Fatalf("create empty: %v", err)
	}
	if _, err := svc.Save(ctx, empty.ID, decoration.PageInput{}); err != nil {
		t.Fatalf("save empty: %v", err)
	}
	if _, err := svc.Publish(ctx, empty.ID); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("empty publish should fail: %v", err)
	}

	if dup, err := svc.Duplicate(ctx, created.ID, "", ""); err != nil || dup.Key != "promo-copy" || !strings.HasSuffix(dup.Title, "副本") {
		t.Fatalf("default duplicate: %+v %v", dup, err)
	}
	if _, err := svc.Duplicate(ctx, created.ID, "promo-copy", ""); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("duplicate conflict should fail: %v", err)
	}
	if _, err := svc.Duplicate(ctx, "missing", "", ""); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("duplicate missing should 404: %v", err)
	}

	if menu, err := svc.PublicMenu(ctx); err != nil || len(menu) != 1 {
		t.Fatalf("public menu: %d %v", len(menu), err)
	}
	if _, err := svc.PublicPage(ctx, "empty"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("unpublished page should 404: %v", err)
	}

	if err := svc.Delete(ctx, empty.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := svc.Delete(ctx, empty.ID); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("delete missing should 404: %v", err)
	}
}

func TestDecorationModuleRoutes(t *testing.T) {
	mod := decoration.NewModule(nil)
	if len(mod.Permissions()) == 0 || len(mod.Menus()) == 0 {
		t.Fatal("module metadata should not be empty")
	}
	registrar := core.NewRouteRegistrar()
	mod.RegisterRoutes(registrar)
	if len(registrar.All()) != 48 {
		t.Fatalf("unexpected route count: %d", len(registrar.All()))
	}
}
