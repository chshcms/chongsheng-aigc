package knowledge_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/infra/vectorstore"
	"github.com/chongsheng-aigc/server/internal/module/knowledge"
	"github.com/gin-gonic/gin"
)

func knowledgeCall(t *testing.T, h gin.HandlerFunc, method, target, body string, params map[string]string, ctx context.Context) (*httptest.ResponseRecorder, core.Response) {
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
	if req != nil && ctx != nil {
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

func knowledgeDataID(t *testing.T, resp core.Response) string {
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

func TestKnowledgeHandlers(t *testing.T) {
	svc, ctx, _ := setupKnowledge(t)
	h := knowledge.NewHandler(svc)

	if rec, resp := knowledgeCall(t, h.Bases, http.MethodGet, "/knowledge/bases", "", nil, ctx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("bases handler: %d/%d", rec.Code, resp.Code)
	}
	if rec, _ := knowledgeCall(t, h.SaveBase, http.MethodPost, "/knowledge/bases", `{`, nil, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("save base bad json should 400: %d", rec.Code)
	}
	baseRec, baseResp := knowledgeCall(t, h.SaveBase, http.MethodPost, "/knowledge/bases", `{"name":"手册","description":"desc"}`, nil, ctx)
	if baseRec.Code != http.StatusOK {
		t.Fatalf("save base handler: %d/%d", baseRec.Code, baseResp.Code)
	}
	baseID := knowledgeDataID(t, baseResp)
	if rec, _ := knowledgeCall(t, h.SaveBase, http.MethodPut, "/knowledge/bases/"+baseID, `{"name":"手册二"}`, map[string]string{"id": baseID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("update base handler: %d", rec.Code)
	}
	if rec, _ := knowledgeCall(t, h.SaveBase, http.MethodPut, "/knowledge/bases/missing", `{"name":"x"}`, map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("update missing base should 404: %d", rec.Code)
	}

	if rec, _ := knowledgeCall(t, h.Documents, http.MethodGet, "/knowledge/bases/"+baseID+"/documents", "", map[string]string{"id": baseID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("documents handler: %d", rec.Code)
	}
	if rec, _ := knowledgeCall(t, h.CreateDocument, http.MethodPost, "/knowledge/bases/"+baseID+"/documents", `{`, map[string]string{"id": baseID}, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("create document bad json should 400: %d", rec.Code)
	}
	if rec, _ := knowledgeCall(t, h.CreateDocument, http.MethodPost, "/knowledge/bases/missing/documents", `{"content":"x"}`, map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("create document missing base should 404: %d", rec.Code)
	}
	docRec, docResp := knowledgeCall(t, h.CreateDocument, http.MethodPost, "/knowledge/bases/"+baseID+"/documents",
		`{"title":"计费说明","content":"平台按进件价结算，租户按零售价收费。\n退款三个工作日到账。","sourceType":"text"}`,
		map[string]string{"id": baseID}, ctx)
	if docRec.Code != http.StatusOK {
		t.Fatalf("create document handler: %d/%d", docRec.Code, docResp.Code)
	}
	docID := knowledgeDataID(t, docResp)

	if rec, _ := knowledgeCall(t, h.Search, http.MethodPost, "/knowledge/bases/"+baseID+"/search", `{`, map[string]string{"id": baseID}, ctx); rec.Code != http.StatusBadRequest {
		t.Fatalf("search bad json should 400: %d", rec.Code)
	}
	if rec, resp := knowledgeCall(t, h.Search, http.MethodPost, "/knowledge/bases/"+baseID+"/search", `{"query":"零售价","topK":5}`, map[string]string{"id": baseID}, ctx); rec.Code != http.StatusOK || resp.Code != core.CodeOK {
		t.Fatalf("search handler: %d/%d", rec.Code, resp.Code)
	}
	if rec, _ := knowledgeCall(t, h.Search, http.MethodPost, "/knowledge/bases/missing/search", `{"query":"x"}`, map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("search missing base should 404: %d", rec.Code)
	}

	if rec, _ := knowledgeCall(t, h.ReindexDocument, http.MethodPost, "/knowledge/documents/"+docID+"/reindex", "", map[string]string{"id": docID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("reindex handler: %d", rec.Code)
	}
	if rec, _ := knowledgeCall(t, h.ReindexDocument, http.MethodPost, "/knowledge/documents/missing/reindex", "", map[string]string{"id": "missing"}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("reindex missing should 404: %d", rec.Code)
	}
	if rec, _ := knowledgeCall(t, h.DeleteDocument, http.MethodDelete, "/knowledge/documents/"+docID, "", map[string]string{"id": docID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("delete document handler: %d", rec.Code)
	}
	if rec, _ := knowledgeCall(t, h.DeleteDocument, http.MethodDelete, "/knowledge/documents/"+docID, "", map[string]string{"id": docID}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing document should 404: %d", rec.Code)
	}

	if rec, _ := knowledgeCall(t, h.DeleteBase, http.MethodDelete, "/knowledge/bases/"+baseID, "", map[string]string{"id": baseID}, ctx); rec.Code != http.StatusOK {
		t.Fatalf("delete base handler: %d", rec.Code)
	}
	if rec, _ := knowledgeCall(t, h.DeleteBase, http.MethodDelete, "/knowledge/bases/"+baseID, "", map[string]string{"id": baseID}, ctx); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing base should 404: %d", rec.Code)
	}
}

func TestKnowledgeDocumentEdges(t *testing.T) {
	svc, ctx, db := setupKnowledge(t)
	base, err := svc.SaveBase(ctx, "", "边界", "")
	if err != nil {
		t.Fatalf("base: %v", err)
	}
	if _, err := svc.CreateDocument(ctx, base.ID, knowledge.CreateDocumentInput{Content: "   "}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("empty content should fail: %v", err)
	}
	if _, err := svc.CreateDocument(ctx, base.ID, knowledge.CreateDocumentInput{Content: strings.Repeat("a", 500001)}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("oversized content should fail: %v", err)
	}
	if _, err := svc.CreateDocument(ctx, "missing", knowledge.CreateDocumentInput{Content: "内容"}); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("missing base should 404: %v", err)
	}

	doc, err := svc.CreateDocument(ctx, base.ID, knowledge.CreateDocumentInput{Content: "第一段内容。\n第二段内容。"})
	if err != nil {
		t.Fatalf("create doc: %v", err)
	}
	if doc.Title == "" || doc.SourceType != "text" || doc.ChunkCount == 0 {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	docs, err := svc.ListDocuments(ctx, base.ID)
	if err != nil || len(docs) != 1 || docs[0].ID != doc.ID {
		t.Fatalf("list documents: %+v %v", docs, err)
	}

	reindexed, err := svc.ReindexDocument(ctx, doc.ID)
	if err != nil || reindexed.ChunkCount == 0 || reindexed.Status != knowledge.DocReady {
		t.Fatalf("reindex: %+v %v", reindexed, err)
	}
	if _, err := svc.ReindexDocument(ctx, "missing"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("reindex missing should 404: %v", err)
	}
	emptyDoc := knowledge.Document{ID: "emptydoc", BaseID: base.ID, Title: "空", Status: knowledge.DocReady}
	if err := database.Scoped(ctx, db).Create(&emptyDoc).Error; err != nil {
		t.Fatalf("seed empty doc: %v", err)
	}
	if _, err := svc.ReindexDocument(ctx, emptyDoc.ID); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("empty doc reindex should fail: %v", err)
	}

	if _, err := svc.Search(ctx, base.ID, "   ", 5); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("blank query should fail: %v", err)
	}
	if _, err := svc.Search(ctx, "missing", "内容", 5); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("search missing base should 404: %v", err)
	}
	res, err := svc.Search(ctx, base.ID, "内容", 0)
	if err != nil || len(res.Hits) == 0 || res.Mode != "keyword" {
		t.Fatalf("search default topk: %+v %v", res, err)
	}

	passages, err := svc.Retrieve(ctx, []string{base.ID}, "内容", 0)
	if err != nil || len(passages) == 0 {
		t.Fatalf("retrieve: %d %v", len(passages), err)
	}
	if passages, err := svc.Retrieve(ctx, nil, "内容", 5); err != nil || len(passages) != 0 {
		t.Fatalf("retrieve empty bases: %d %v", len(passages), err)
	}

	if err := svc.DeleteDocument(ctx, doc.ID); err != nil {
		t.Fatalf("delete document: %v", err)
	}
	if err := svc.DeleteDocument(ctx, doc.ID); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("delete missing document should 404: %v", err)
	}
}

func TestKnowledgeBaseDeletionWithVectorStore(t *testing.T) {
	svc, ctx, _ := setupKnowledge(t)
	store := vectorstore.NewLocal()
	svc.SetEmbedder(testEmbedder)
	svc.SetVectorStore(store, "knowledge")

	base, err := svc.SaveBase(ctx, "", "带向量", "")
	if err != nil {
		t.Fatalf("base: %v", err)
	}
	if _, err := svc.CreateDocument(ctx, base.ID, knowledge.CreateDocumentInput{Content: "向量检索内容，包含计费与退款说明。"}); err != nil {
		t.Fatalf("doc: %v", err)
	}
	hits, err := store.Search(ctx, "knowledge", []float64{1, 2, 3, 4, 5, 6, 7, 8}, 10, nil)
	if err != nil || len(hits) == 0 {
		t.Fatalf("expected indexed vectors: %d %v", len(hits), err)
	}
	if err := svc.DeleteBase(ctx, base.ID); err != nil {
		t.Fatalf("delete base: %v", err)
	}
	hits, err = store.Search(ctx, "knowledge", []float64{1, 2, 3, 4, 5, 6, 7, 8}, 10, nil)
	if err != nil || len(hits) != 0 {
		t.Fatalf("vectors should be removed: %d %v", len(hits), err)
	}
	if err := svc.DeleteBase(ctx, base.ID); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("delete missing base should 404: %v", err)
	}
}

func TestKnowledgeEmbedderFailureDegrades(t *testing.T) {
	svc, ctx, _ := setupKnowledge(t)
	svc.SetEmbedder(func(_ context.Context, _ []string) ([][]float64, error) {
		return nil, context.DeadlineExceeded
	})
	base, err := svc.SaveBase(ctx, "", "降级", "")
	if err != nil {
		t.Fatalf("base: %v", err)
	}
	doc, err := svc.CreateDocument(ctx, base.ID, knowledge.CreateDocumentInput{Content: "向量化失败时仍可入库，关键词检索保持可用。"})
	if err != nil || doc.Status != knowledge.DocReady {
		t.Fatalf("doc should be ready: %+v %v", doc, err)
	}
	res, err := svc.Search(ctx, base.ID, "关键词", 5)
	if err != nil || res.Mode != "keyword" || len(res.Hits) == 0 {
		t.Fatalf("search should degrade to keyword: %+v %v", res, err)
	}
}

func TestKnowledgeModuleRegistration(t *testing.T) {
	mod := knowledge.NewModule(nil)
	if mod.Service() == nil {
		t.Fatal("module service should not be nil")
	}
	if len(mod.Permissions()) == 0 || len(mod.Menus()) == 0 {
		t.Fatal("module metadata should not be empty")
	}
	registrar := core.NewRouteRegistrar()
	mod.RegisterRoutes(registrar)
	if len(registrar.All()) != 10 {
		t.Fatalf("unexpected route count: %d", len(registrar.All()))
	}
}
