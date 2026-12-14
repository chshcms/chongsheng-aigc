package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// dashscopeEmbedding 阿里百炼多模态向量：视觉向量模型不支持兼容模式 /embeddings，
// 需走原生 multimodal-embedding 接口。
type dashscopeEmbedding struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *dashscopeEmbedding) Name() string { return "dashscope" }

const dashscopeEmbeddingPath = "/api/v1/services/embeddings/multimodal-embedding/multimodal-embedding"

func (p *dashscopeEmbedding) Embed(ctx context.Context, req EmbeddingRequest) (*EmbeddingResult, error) {
	contents := make([]map[string]any, 0, len(req.Input))
	for _, text := range req.Input {
		contents = append(contents, map[string]any{"text": text})
	}
	input := map[string]any{"contents": contents}
	for k, v := range p.params {
		if _, exists := input[k]; !exists {
			input[k] = v
		}
	}
	body := map[string]any{"model": req.Model, "input": input}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	url := apiURL(nativeRoot(p.baseURL), p.endpoint, dashscopeEmbeddingPath)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("向量化请求失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("向量化响应读取失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(payload))
		if len(snippet) > 400 {
			snippet = snippet[:400]
		}
		return nil, fmt.Errorf("上游返回 %d：%s", resp.StatusCode, snippet)
	}
	var out struct {
		Output struct {
			Embeddings []struct {
				Index     int       `json:"index"`
				Embedding []float64 `json:"embedding"`
			} `json:"embeddings"`
		} `json:"output"`
		Usage struct {
			TotalTokens int `json:"total_tokens"`
			InputTokens int `json:"input_tokens"`
		} `json:"usage"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("向量化响应解析失败：%w", err)
	}
	if out.Code != "" {
		return nil, fmt.Errorf("百炼向量化失败：%s %s", out.Code, out.Message)
	}
	if len(out.Output.Embeddings) == 0 {
		return nil, fmt.Errorf("百炼向量化失败：未返回向量")
	}
	vectors := make([][]float64, len(out.Output.Embeddings))
	for i, item := range out.Output.Embeddings {
		idx := item.Index
		if idx < 0 || idx >= len(vectors) {
			idx = i
		}
		vectors[idx] = item.Embedding
	}
	tokens := out.Usage.TotalTokens
	if tokens == 0 {
		tokens = out.Usage.InputTokens
	}
	return &EmbeddingResult{Vectors: vectors, Tokens: tokens}, nil
}
