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

// arkEmbedding 火山方舟多模态向量：/embeddings/multimodal 一次只返回一个向量，
// 批量文本需逐条提交后合并。
type arkEmbedding struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *arkEmbedding) Name() string { return "volcengine" }

func (p *arkEmbedding) Embed(ctx context.Context, req EmbeddingRequest) (*EmbeddingResult, error) {
	result := &EmbeddingResult{Vectors: make([][]float64, 0, len(req.Input))}
	for _, text := range req.Input {
		body := map[string]any{
			"model":           req.Model,
			"encoding_format": "float",
			"input":           []map[string]any{{"type": "text", "text": text}},
		}
		for k, v := range p.params {
			if _, exists := body[k]; !exists {
				body[k] = v
			}
		}
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
			apiURL(p.baseURL, p.endpoint, "/embeddings/multimodal"), bytes.NewReader(raw))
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
		payload, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("向量化响应读取失败：%w", readErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			snippet := strings.TrimSpace(string(payload))
			if len(snippet) > 400 {
				snippet = snippet[:400]
			}
			return nil, fmt.Errorf("上游返回 %d：%s", resp.StatusCode, snippet)
		}
		var out struct {
			Data struct {
				Embedding []float64 `json:"embedding"`
			} `json:"data"`
			Usage struct {
				TotalTokens int `json:"total_tokens"`
			} `json:"usage"`
			Error *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(payload, &out); err != nil {
			return nil, fmt.Errorf("向量化响应解析失败：%w", err)
		}
		if out.Error != nil && out.Error.Message != "" {
			return nil, fmt.Errorf("向量化失败：%s %s", out.Error.Code, out.Error.Message)
		}
		if len(out.Data.Embedding) == 0 {
			return nil, fmt.Errorf("向量化失败：未返回向量")
		}
		result.Vectors = append(result.Vectors, out.Data.Embedding)
		result.Tokens += out.Usage.TotalTokens
	}
	return result, nil
}
