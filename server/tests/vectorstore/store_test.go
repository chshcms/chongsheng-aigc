package vectorstore_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/chongsheng-aigc/server/internal/infra/vectorstore"
)

func TestLocalStore(t *testing.T) {
	store := vectorstore.NewLocal()
	ctx := context.Background()
	if err := store.Upsert(ctx, "knowledge", []vectorstore.Vector{
		{ID: "c1", Values: []float64{1, 0}, Metadata: map[string]string{"baseId": "b1"}},
		{ID: "c2", Values: []float64{0, 1}, Metadata: map[string]string{"baseId": "b2"}},
	}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	results, err := store.Search(ctx, "knowledge", []float64{1, 0}, 5, vectorstore.Filter{"baseId": []string{"b1"}})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) != 1 || results[0].ID != "c1" || results[0].Score <= 0 {
		t.Fatalf("unexpected results: %+v", results)
	}
	all, err := store.Search(ctx, "knowledge", []float64{0.2, 1}, 5, nil)
	if err != nil || len(all) != 2 {
		t.Fatalf("expected 2 results, got %+v (%v)", all, err)
	}
	if all[0].ID != "c2" {
		t.Fatalf("expected c2 first, got %+v", all)
	}
	if err := store.Delete(ctx, "knowledge", []string{"c1"}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	results, _ = store.Search(ctx, "knowledge", []float64{1, 0}, 5, vectorstore.Filter{"baseId": []string{"b1"}})
	if len(results) != 0 {
		t.Fatalf("expected deleted vector gone, got %+v", results)
	}
}

func TestQdrantStore(t *testing.T) {
	var (
		collectionCreated bool
		upserted          int
		deleted           int
		apiKey            string
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/collections/knowledge", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			collectionCreated = true
		}
		_, _ = w.Write([]byte(`{"result":true}`))
	})
	mux.HandleFunc("/collections/knowledge/points", func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("api-key")
		var body struct {
			Points []struct {
				ID      string         `json:"id"`
				Vector  []float64      `json:"vector"`
				Payload map[string]any `json:"payload"`
			} `json:"points"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		upserted = len(body.Points)
		if upserted > 0 {
			if len(body.Points[0].ID) != 36 {
				t.Errorf("expected uuid point id, got %q", body.Points[0].ID)
			}
			if body.Points[0].Payload["chunkId"] != "c1" {
				t.Errorf("unexpected payload: %+v", body.Points[0].Payload)
			}
		}
		_, _ = w.Write([]byte(`{"result":true}`))
	})
	mux.HandleFunc("/collections/knowledge/points/search", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Limit  int            `json:"limit"`
			Filter map[string]any `json:"filter"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Limit != 3 {
			t.Errorf("unexpected limit: %d", body.Limit)
		}
		if _, ok := body.Filter["must"]; !ok {
			t.Errorf("expected filter must, got %+v", body.Filter)
		}
		_, _ = w.Write([]byte(`{"result":[{"id":"4d7f1f1a-0000-5000-8000-000000000000","score":0.93,"payload":{"chunkId":"c1"}}]}`))
	})
	mux.HandleFunc("/collections/knowledge/points/delete", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Points []string `json:"points"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		deleted = len(body.Points)
		_, _ = w.Write([]byte(`{"result":true}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	t.Setenv("CS_QDRANT_URL", srv.URL)
	t.Setenv("CS_QDRANT_API_KEY", "secret-key")
	store := vectorstore.NewQdrant()
	if store == nil {
		t.Fatalf("expected qdrant store")
	}
	ctx := context.Background()
	if err := store.Upsert(ctx, "knowledge", []vectorstore.Vector{
		{ID: "c1", Values: []float64{1, 0}, Metadata: map[string]string{"baseId": "b1"}},
	}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if !collectionCreated || upserted != 1 || apiKey != "secret-key" {
		t.Fatalf("unexpected upsert: created=%v points=%d apiKey=%q", collectionCreated, upserted, apiKey)
	}
	results, err := store.Search(ctx, "knowledge", []float64{1, 0}, 3, vectorstore.Filter{"baseId": []string{"b1"}})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) != 1 || results[0].ID != "c1" || results[0].Score != 0.93 {
		t.Fatalf("unexpected results: %+v", results)
	}
	if err := store.Delete(ctx, "knowledge", []string{"c1"}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 deleted point, got %d", deleted)
	}
}

func TestQdrantRequiresURL(t *testing.T) {
	t.Setenv("CS_QDRANT_URL", "")
	if store := vectorstore.NewQdrant(); store != nil {
		t.Fatalf("expected nil store without URL")
	}
}

func TestQdrantSearchFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	t.Setenv("CS_QDRANT_URL", srv.URL)
	store := vectorstore.NewQdrant()
	if _, err := store.Search(context.Background(), "knowledge", []float64{1}, 5, nil); err == nil {
		t.Fatalf("expected search failure")
	}
}
