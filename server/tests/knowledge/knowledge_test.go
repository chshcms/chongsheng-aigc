package knowledge_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/infra/vectorstore"
	"github.com/chongsheng-aigc/server/internal/module/knowledge"
	"gorm.io/gorm"
)

func setupKnowledge(t *testing.T) (*knowledge.Service, context.Context, *gorm.DB) {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	mod := knowledge.NewModule(db)
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ctx := core.WithTenant(context.Background(), &core.TenantContext{ID: "t1", Code: "alpha", Mode: "shared"})
	return mod.Service(), ctx, db
}

func TestDocumentIngestAndSearch(t *testing.T) {
	svc, ctx, _ := setupKnowledge(t)
	base, err := svc.SaveBase(ctx, "", "售后政策", "退换货与保修说明")
	if err != nil {
		t.Fatalf("base: %v", err)
	}
	content := strings.Repeat("普通商品支持七天无理由退货，需保持商品完好并保留包装。\n", 30) +
		"大家电类商品如出现质量问题，可在签收后十五天内申请换货，运费由商家承担。\n" +
		"保修期内非人为损坏免费维修，人为损坏按成本收取配件费用。"
	doc, err := svc.CreateDocument(ctx, base.ID, knowledge.CreateDocumentInput{Title: "退换货规则", Content: content})
	if err != nil {
		t.Fatalf("doc: %v", err)
	}
	if doc.Status != knowledge.DocReady || doc.ChunkCount == 0 {
		t.Fatalf("unexpected doc state: %s chunks=%d", doc.Status, doc.ChunkCount)
	}
	if doc.CharCount == 0 {
		t.Fatalf("expected char count")
	}

	res, err := svc.Search(ctx, base.ID, "大家电 换货 运费", 5)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Hits) == 0 {
		t.Fatalf("expected hits")
	}
	if !strings.Contains(res.Hits[0].Content, "换货") {
		t.Fatalf("expected relevant top hit, got %q", res.Hits[0].Content)
	}

	list, err := svc.ListBases(ctx)
	if err != nil || len(list) != 1 || list[0].DocCount != 1 || list[0].ChunkCount == 0 {
		t.Fatalf("base counts not refreshed: %+v err=%v", list, err)
	}

	if err := svc.DeleteDocument(ctx, doc.ID); err != nil {
		t.Fatalf("delete doc: %v", err)
	}
	list, _ = svc.ListBases(ctx)
	if list[0].DocCount != 0 || list[0].ChunkCount != 0 {
		t.Fatalf("counts not refreshed after delete: %+v", list[0])
	}
}

func TestHybridSearchWithEmbedder(t *testing.T) {
	svc, ctx, _ := setupKnowledge(t)
	svc.SetEmbedder(func(_ context.Context, texts []string) ([][]float64, error) {
		out := make([][]float64, len(texts))
		for i, text := range texts {
			vec := make([]float64, 8)
			for j, r := range text {
				vec[j%8] += float64(r % 97)
			}
			out[i] = vec
		}
		return out, nil
	})
	base, err := svc.SaveBase(ctx, "", "产品手册", "功能与计费说明")
	if err != nil {
		t.Fatalf("base: %v", err)
	}
	if _, err := svc.CreateDocument(ctx, base.ID, knowledge.CreateDocumentInput{
		Title:   "计费说明",
		Content: "平台按进件价结算，租户按零售价向终端用户收费。\n退款会在三个工作日内退回钱包。",
	}); err != nil {
		t.Fatalf("doc: %v", err)
	}
	res, err := svc.Search(ctx, base.ID, "零售价 结算", 5)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if res.Mode != "hybrid" {
		t.Fatalf("expected hybrid mode, got %s", res.Mode)
	}
	if len(res.Hits) == 0 || res.Hits[0].VectorScore == 0 {
		t.Fatalf("expected vector scores, got %+v", res.Hits)
	}
}

func testEmbedder(_ context.Context, texts []string) ([][]float64, error) {
	out := make([][]float64, len(texts))
	for i, text := range texts {
		vec := make([]float64, 8)
		for j, r := range text {
			vec[j%8] += float64(r % 97)
		}
		out[i] = vec
	}
	return out, nil
}

func TestVectorStoreIndexAndSearch(t *testing.T) {
	svc, ctx, _ := setupKnowledge(t)
	svc.SetEmbedder(testEmbedder)
	store := vectorstore.NewLocal()
	svc.SetVectorStore(store, "knowledge")

	base, err := svc.SaveBase(ctx, "", "产品手册", "功能与计费说明")
	if err != nil {
		t.Fatalf("base: %v", err)
	}
	doc, err := svc.CreateDocument(ctx, base.ID, knowledge.CreateDocumentInput{
		Title:   "计费说明",
		Content: "平台按进件价结算，租户按零售价向终端用户收费。\n退款会在三个工作日内退回钱包。",
	})
	if err != nil {
		t.Fatalf("doc: %v", err)
	}
	hits, err := store.Search(ctx, "knowledge", []float64{1, 2, 3, 4, 5, 6, 7, 8}, 10,
		vectorstore.Filter{"baseId": []string{base.ID}})
	if err != nil || len(hits) == 0 {
		t.Fatalf("expected indexed vectors, got %d (%v)", len(hits), err)
	}
	res, err := svc.Search(ctx, base.ID, "零售价 结算", 5)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if res.Mode != "hybrid" || len(res.Hits) == 0 || res.Hits[0].VectorScore == 0 {
		t.Fatalf("expected hybrid hits from vector store, got %+v", res)
	}
	if err := svc.DeleteDocument(ctx, doc.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	hits, _ = store.Search(ctx, "knowledge", []float64{1, 2, 3, 4, 5, 6, 7, 8}, 10,
		vectorstore.Filter{"baseId": []string{base.ID}})
	if len(hits) != 0 {
		t.Fatalf("expected vectors removed with document, got %d", len(hits))
	}
}

// brokenStore 模拟外部向量库不可用，检索应回退数据库 JSON 向量。
type brokenStore struct{}

func (brokenStore) Name() string { return "broken" }

func (brokenStore) Upsert(context.Context, string, []vectorstore.Vector) error {
	return errors.New("vector store down")
}

func (brokenStore) Delete(context.Context, string, []string) error {
	return errors.New("vector store down")
}

func (brokenStore) Search(context.Context, string, []float64, int, vectorstore.Filter) ([]vectorstore.Result, error) {
	return nil, errors.New("vector store down")
}

func TestVectorStoreFailureFallsBackToJSON(t *testing.T) {
	svc, ctx, _ := setupKnowledge(t)
	svc.SetEmbedder(testEmbedder)
	svc.SetVectorStore(brokenStore{}, "")

	base, err := svc.SaveBase(ctx, "", "降级验证", "")
	if err != nil {
		t.Fatalf("base: %v", err)
	}
	if _, err := svc.CreateDocument(ctx, base.ID, knowledge.CreateDocumentInput{
		Title:   "降级说明",
		Content: "外部向量库不可用时，检索自动回退数据库内 JSON 向量。\n关键词召回保持可用。",
	}); err != nil {
		t.Fatalf("doc: %v", err)
	}
	res, err := svc.Search(ctx, base.ID, "向量 回退", 5)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Hits) == 0 {
		t.Fatalf("expected fallback hits")
	}
	if res.Mode != "hybrid" {
		t.Fatalf("expected hybrid fallback, got %s", res.Mode)
	}
}
