package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

// apiURL 按「模型级地址 > 默认路径」拼接请求地址，用于原生接口适配器。
func apiURL(baseURL, endpoint, defPath string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	ep := strings.TrimSpace(endpoint)
	if ep != "" {
		if strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
			return ep
		}
		if !strings.HasPrefix(ep, "/") {
			ep = "/" + ep
		}
		return base + ep
	}
	return base + defPath
}

// nativeRoot 去掉兼容模式后缀，得到厂商原生 OpenAPI 根地址。
func nativeRoot(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if i := strings.Index(base, "/compatible-mode"); i >= 0 {
		base = base[:i]
	}
	return base
}

// firstMediaURL 从上游响应里取第一个可用媒体地址。
func firstMediaURL(raw any) string {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		for _, item := range v {
			if url := firstMediaURL(item); url != "" {
				return url
			}
		}
	case map[string]any:
		for _, key := range []string{"url", "audio_url", "video_url", "music_url"} {
			if s, ok := v[key].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

// downloadMedia 下载上游媒体到内存。
func downloadMedia(ctx context.Context, url string, limit int64) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("媒体下载失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("媒体下载失败（%d）", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, "", fmt.Errorf("媒体读取失败：%w", err)
	}
	mime := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mime == "" || mime == "application/octet-stream" {
		mime = "audio/mpeg"
	}
	return data, mime, nil
}

// rerankDocument 兼容两种上游返回：document 为字符串或 {"text": "..."} 对象。
type rerankDocument struct {
	Text string `json:"text"`
}

func (d *rerankDocument) UnmarshalJSON(raw []byte) error {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "\"") {
		return json.Unmarshal(raw, &d.Text)
	}
	if trimmed == "null" {
		return nil
	}
	type alias rerankDocument
	var out alias
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	d.Text = out.Text
	return nil
}

// rerankCompat Cohere / Jina / 硅基流动 / 智谱通用的 /rerank 协议适配器。
type rerankCompat struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *rerankCompat) Name() string { return "rerank" }

func (p *rerankCompat) Rerank(ctx context.Context, req RerankRequest) (*RerankResult, error) {
	body := map[string]any{
		"model":            req.Model,
		"query":            req.Query,
		"documents":        req.Documents,
		"top_n":            req.TopN,
		"return_documents": req.ReturnDocuments,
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
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(p.baseURL, p.endpoint, "/rerank"), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("重排请求失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("上游返回 %d：%s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	var out struct {
		Results []struct {
			Index          int            `json:"index"`
			RelevanceScore float64        `json:"relevance_score"`
			Score          float64        `json:"score"`
			Document       rerankDocument `json:"document"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("重排响应解析失败：%w", err)
	}
	items := make([]RerankItem, 0, len(out.Results))
	for _, item := range out.Results {
		score := item.RelevanceScore
		if score == 0 {
			score = item.Score
		}
		items = append(items, RerankItem{Index: item.Index, Score: score, Document: item.Document.Text})
	}
	return &RerankResult{Items: items}, nil
}

// dashscopeRerank 阿里百炼原生文本重排。
type dashscopeRerank struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *dashscopeRerank) Name() string { return "dashscope" }

const dashscopeRerankPath = "/api/v1/services/rerank/text-rerank/text-rerank"

func (p *dashscopeRerank) Rerank(ctx context.Context, req RerankRequest) (*RerankResult, error) {
	params := map[string]any{
		"top_n":            req.TopN,
		"return_documents": req.ReturnDocuments,
	}
	for k, v := range p.params {
		if _, exists := params[k]; !exists {
			params[k] = v
		}
	}
	body := map[string]any{
		"model":      req.Model,
		"input":      map[string]any{"query": req.Query, "documents": req.Documents},
		"parameters": params,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	url := apiURL(nativeRoot(p.baseURL), p.endpoint, dashscopeRerankPath)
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
		return nil, fmt.Errorf("重排请求失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("上游返回 %d：%s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	var out struct {
		Output struct {
			Results []struct {
				Index          int            `json:"index"`
				RelevanceScore float64        `json:"relevance_score"`
				Document       rerankDocument `json:"document"`
			} `json:"results"`
		} `json:"output"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("重排响应解析失败：%w", err)
	}
	if out.Code != "" {
		return nil, fmt.Errorf("百炼重排失败：%s %s", out.Code, out.Message)
	}
	items := make([]RerankItem, 0, len(out.Output.Results))
	for _, item := range out.Output.Results {
		items = append(items, RerankItem{Index: item.Index, Score: item.RelevanceScore, Document: item.Document.Text})
	}
	return &RerankResult{Items: items}, nil
}

// sortRerankItems 按分数降序排列，同分保持原始下标顺序。
func sortRerankItems(items []RerankItem) {
	sort.SliceStable(items, func(i, j int) bool { return items[i].Score > items[j].Score })
}
