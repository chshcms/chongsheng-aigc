package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// moderationCompat OpenAI 兼容内容审核：支持 OpenAI /moderations 与智谱审核响应。
type moderationCompat struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *moderationCompat) Name() string { return "moderation" }

func (p *moderationCompat) Moderate(ctx context.Context, req ModerationRequest) (*ModerationResult, error) {
	body := map[string]any{"model": req.Model, "input": req.Input}
	for k, v := range p.params {
		if _, exists := body[k]; !exists {
			body[k] = v
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(p.baseURL, p.endpoint, "/moderations"), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("内容审核请求失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("内容审核响应读取失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(payload))
		if len(snippet) > 512 {
			snippet = snippet[:512]
		}
		return nil, fmt.Errorf("上游返回 %d：%s", resp.StatusCode, snippet)
	}
	return parseModerationPayload(payload, len(req.Input))
}

// parseModerationPayload 兼容 OpenAI results 与智谱 result_list 两种响应结构。
func parseModerationPayload(payload []byte, want int) (*ModerationResult, error) {
	var openai struct {
		Results []struct {
			Flagged        bool               `json:"flagged"`
			Categories     map[string]bool    `json:"categories"`
			CategoryScores map[string]float64 `json:"category_scores"`
		} `json:"results"`
	}
	if err := json.Unmarshal(payload, &openai); err == nil && len(openai.Results) > 0 {
		result := &ModerationResult{Items: make([]ModerationItem, 0, len(openai.Results))}
		for _, item := range openai.Results {
			result.Items = append(result.Items, ModerationItem{
				Flagged: item.Flagged, Categories: item.Categories, Scores: item.CategoryScores,
			})
		}
		return result, nil
	}
	var zhipu struct {
		ResultList []struct {
			ContentType string        `json:"content_type"`
			RiskLevel   string        `json:"risk_level"`
			RiskType    []interface{} `json:"risk_type"`
		} `json:"result_list"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &zhipu); err != nil {
		return nil, fmt.Errorf("内容审核响应解析失败：%w", err)
	}
	if zhipu.Error != nil && zhipu.Error.Message != "" {
		return nil, fmt.Errorf("内容审核失败：%s %s", zhipu.Error.Code, zhipu.Error.Message)
	}
	if len(zhipu.ResultList) == 0 {
		return nil, fmt.Errorf("内容审核失败：未返回审核结果")
	}
	result := &ModerationResult{Items: make([]ModerationItem, 0, len(zhipu.ResultList))}
	for _, item := range zhipu.ResultList {
		level := strings.ToUpper(strings.TrimSpace(item.RiskLevel))
		categories := map[string]bool{}
		for _, rt := range item.RiskType {
			switch v := rt.(type) {
			case string:
				categories[v] = true
			case float64:
				categories[strconv.Itoa(int(v))] = true
			}
		}
		result.Items = append(result.Items, ModerationItem{
			Flagged: level != "" && level != "PASS", Categories: categories,
		})
	}
	return result, nil
}
