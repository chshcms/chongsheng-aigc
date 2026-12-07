package vectorstore

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Qdrant 通过 HTTP REST 接入 Qdrant 向量库。
type Qdrant struct {
	baseURL string
	apiKey  string
	client  *http.Client
	mu      sync.Mutex
	sizes   map[string]int
}

type qdrantConfig struct {
	URL    string
	APIKey string
}

func qdrantConfigFromEnv() qdrantConfig {
	return qdrantConfig{
		URL:    strings.TrimSpace(os.Getenv("CS_QDRANT_URL")),
		APIKey: strings.TrimSpace(os.Getenv("CS_QDRANT_API_KEY")),
	}
}

// NewQdrant 创建 Qdrant 客户端；未配置 CS_QDRANT_URL 时返回 nil。
func NewQdrant() *Qdrant {
	cfg := qdrantConfigFromEnv()
	if cfg.URL == "" {
		return nil
	}
	return &Qdrant{
		baseURL: strings.TrimRight(cfg.URL, "/"),
		apiKey:  cfg.APIKey,
		client:  &http.Client{Timeout: 8 * time.Second},
		sizes:   map[string]int{},
	}
}

func (q *Qdrant) Name() string { return "qdrant" }

// pointID Qdrant 仅接受 UUID 或整数主键，这里把业务 ID 稳定映射为 UUID。
func pointID(id string) string {
	sum := md5.Sum([]byte(id))
	h := hex.EncodeToString(sum[:])
	return fmt.Sprintf("%s-%s-5%s-8%s-%s", h[0:8], h[8:12], h[13:16], h[17:20], h[20:32])
}

func (q *Qdrant) do(ctx context.Context, method, path string, body any) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, q.baseURL+path, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if q.apiKey != "" {
		req.Header.Set("api-key", q.apiKey)
	}
	resp, err := q.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return raw, resp.StatusCode, nil
}

func (q *Qdrant) ensureCollection(ctx context.Context, collection string, size int) error {
	q.mu.Lock()
	if q.sizes[collection] == size {
		q.mu.Unlock()
		return nil
	}
	q.mu.Unlock()
	raw, status, err := q.do(ctx, http.MethodPut, "/collections/"+url.PathEscape(collection), map[string]any{
		"vectors": map[string]any{"size": size, "distance": "Cosine"},
	})
	if err != nil {
		return err
	}
	if status >= 300 && !strings.Contains(strings.ToLower(string(raw)), "already exists") {
		return fmt.Errorf("qdrant create collection: %s", strings.TrimSpace(string(raw)))
	}
	q.mu.Lock()
	q.sizes[collection] = size
	q.mu.Unlock()
	return nil
}

func (q *Qdrant) Upsert(ctx context.Context, collection string, vectors []Vector) error {
	if len(vectors) == 0 {
		return nil
	}
	if err := q.ensureCollection(ctx, collection, len(vectors[0].Values)); err != nil {
		return err
	}
	points := make([]map[string]any, 0, len(vectors))
	for _, v := range vectors {
		if v.ID == "" || len(v.Values) == 0 {
			continue
		}
		payload := map[string]any{"chunkId": v.ID}
		for key, value := range v.Metadata {
			payload[key] = value
		}
		points = append(points, map[string]any{
			"id": pointID(v.ID), "vector": v.Values, "payload": payload,
		})
	}
	raw, status, err := q.do(ctx, http.MethodPut, "/collections/"+url.PathEscape(collection)+"/points?wait=true",
		map[string]any{"points": points})
	if err != nil {
		return err
	}
	if status >= 300 {
		return fmt.Errorf("qdrant upsert: %s", strings.TrimSpace(string(raw)))
	}
	return nil
}

func (q *Qdrant) Delete(ctx context.Context, collection string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	points := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != "" {
			points = append(points, pointID(id))
		}
	}
	if len(points) == 0 {
		return nil
	}
	raw, status, err := q.do(ctx, http.MethodPost, "/collections/"+url.PathEscape(collection)+"/points/delete?wait=true",
		map[string]any{"points": points})
	if err != nil {
		return err
	}
	if status >= 300 {
		return fmt.Errorf("qdrant delete: %s", strings.TrimSpace(string(raw)))
	}
	return nil
}

func (q *Qdrant) Search(ctx context.Context, collection string, vector []float64, topK int, filter Filter) ([]Result, error) {
	if len(vector) == 0 {
		return nil, errors.New("qdrant search: empty vector")
	}
	if topK <= 0 {
		topK = 5
	}
	body := map[string]any{"vector": vector, "limit": topK, "with_payload": true}
	if must := qdrantFilter(filter); len(must) > 0 {
		body["filter"] = map[string]any{"must": must}
	}
	raw, status, err := q.do(ctx, http.MethodPost, "/collections/"+url.PathEscape(collection)+"/points/search", body)
	if err != nil {
		return nil, err
	}
	if status >= 300 {
		return nil, fmt.Errorf("qdrant search: %s", strings.TrimSpace(string(raw)))
	}
	var resp struct {
		Result []struct {
			Score   float64        `json:"score"`
			Payload map[string]any `json:"payload"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(resp.Result))
	for _, item := range resp.Result {
		id, _ := item.Payload["chunkId"].(string)
		if id == "" || item.Score <= 0 {
			continue
		}
		out = append(out, Result{ID: id, Score: item.Score})
	}
	return out, nil
}

func qdrantFilter(filter Filter) []map[string]any {
	keys := make([]string, 0, len(filter))
	for key := range filter {
		keys = append(keys, key)
	}
	sortStrings(keys)
	must := make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		values := filter[key]
		if len(values) == 0 {
			continue
		}
		must = append(must, map[string]any{
			"key": key, "match": map[string]any{"any": values},
		})
	}
	return must
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
