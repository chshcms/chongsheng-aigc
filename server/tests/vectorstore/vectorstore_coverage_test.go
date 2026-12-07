package vectorstore_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/infra/vectorstore"
)

func TestLocalStoreEdges(t *testing.T) {
	ctx := context.Background()
	store := vectorstore.NewLocal()
	if store.Name() != "local" {
		t.Fatalf("unexpected name: %s", store.Name())
	}
	if err := store.Upsert(ctx, "kb", []vectorstore.Vector{
		{ID: "", Values: []float64{1}},
		{ID: "empty", Values: nil},
		{ID: "ok", Values: []float64{1, 0}, Metadata: map[string]string{"baseId": "b1"}},
	}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := store.Delete(ctx, "missing", []string{"x"}); err != nil {
		t.Fatalf("delete unknown collection: %v", err)
	}
	results, err := store.Search(ctx, "kb", []float64{1, 0}, 0, nil)
	if err != nil || len(results) != 1 || results[0].ID != "ok" {
		t.Fatalf("search default topk: %+v %v", results, err)
	}
	// 空过滤值视为不限制。
	results, err = store.Search(ctx, "kb", []float64{1, 0}, 5, vectorstore.Filter{"baseId": {}})
	if err != nil || len(results) != 1 {
		t.Fatalf("empty filter values should be ignored: %+v %v", results, err)
	}
	results, err = store.Search(ctx, "kb", []float64{1, 0}, 5, vectorstore.Filter{"baseId": []string{"b2"}})
	if err != nil || len(results) != 0 {
		t.Fatalf("filtered out: %+v %v", results, err)
	}
	if vectorstore.Cosine([]float64{1}, []float64{1, 2}) != 0 || vectorstore.Cosine(nil, nil) != 0 {
		t.Fatal("dimension mismatch should score 0")
	}
	if vectorstore.Cosine([]float64{0, 0}, []float64{1, 0}) != 0 {
		t.Fatal("zero vector should score 0")
	}
}

func TestQdrantSearchInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not-json`))
	}))
	defer srv.Close()
	t.Setenv("CS_QDRANT_URL", srv.URL)
	t.Setenv("CS_QDRANT_API_KEY", "")
	store := vectorstore.NewQdrant()
	if _, err := store.Search(context.Background(), "kb", []float64{1}, 0, vectorstore.Filter{"baseId": []string{"b1"}}); err == nil {
		t.Fatal("invalid response should fail")
	}
}

func TestFromEnvAdditionalBranches(t *testing.T) {
	t.Setenv("CS_VECTOR_DRIVER", "db")
	if store, mode := vectorstore.FromEnv(nil); store != nil || mode != "json" {
		t.Fatalf("db driver should use json: %v %q", store, mode)
	}
	t.Setenv("CS_VECTOR_DRIVER", "pgvector")
	if store, mode := vectorstore.FromEnv(nil); store != nil || !strings.Contains(mode, "非 Postgres") {
		t.Fatalf("nil db should degrade: %v %q", store, mode)
	}
}
