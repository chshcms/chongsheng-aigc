package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// openAIAudio OpenAI 兼容音频生成：部分中转提供 /audio/generations，
// 响应可能是直接音频字节，也可能是带 url / b64_json 的 JSON。
type openAIAudio struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *openAIAudio) Name() string { return "openai-compat" }

func (p *openAIAudio) GenerateAudio(ctx context.Context, req AudioRequest) (*AudioResult, error) {
	format := strings.TrimSpace(req.Format)
	if format == "" {
		format = "mp3"
	}
	body := map[string]any{
		"model":        req.Model,
		"input":        req.Text,
		"text":         req.Text,
		"voice":        req.Voice,
		"format":       format,
		"instructions": req.Instruct,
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
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(p.baseURL, p.endpoint, "/audio/generations"), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("音频生成请求失败：%w", err)
	}
	defer resp.Body.Close()
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("上游返回 %d：%s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	if strings.HasPrefix(contentType, "audio/") {
		data, err := io.ReadAll(io.LimitReader(resp.Body, 60<<20))
		if err != nil {
			return nil, fmt.Errorf("音频读取失败：%w", err)
		}
		return &AudioResult{Data: data, Mime: contentType, Duration: float64(estimateAudioSeconds(len(data), contentType))}, nil
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("音频响应读取失败：%w", err)
	}
	var out struct {
		Data []struct {
			URL     string `json:"url"`
			Audio   string `json:"audio"`
			B64JSON string `json:"b64_json"`
		} `json:"data"`
		AudioURL string  `json:"audio_url"`
		Duration float64 `json:"duration"`
		Error    *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("音频生成响应解析失败：%w", err)
	}
	if out.Error != nil && out.Error.Message != "" {
		return nil, fmt.Errorf("音频生成失败：%s", out.Error.Message)
	}
	for _, item := range out.Data {
		if strings.TrimSpace(item.URL) != "" {
			data, mime, err := downloadMedia(ctx, item.URL, 60<<20)
			if err != nil {
				return nil, err
			}
			return &AudioResult{Data: data, Mime: mime, Duration: out.Duration}, nil
		}
		if data := decodeBase64Audio(item.B64JSON); len(data) > 0 {
			return &AudioResult{Data: data, Mime: audioMimeOf(format), Duration: out.Duration}, nil
		}
		if data := decodeBase64Audio(item.Audio); len(data) > 0 {
			return &AudioResult{Data: data, Mime: audioMimeOf(format), Duration: out.Duration}, nil
		}
	}
	if strings.TrimSpace(out.AudioURL) != "" {
		data, mime, err := downloadMedia(ctx, out.AudioURL, 60<<20)
		if err != nil {
			return nil, err
		}
		return &AudioResult{Data: data, Mime: mime, Duration: out.Duration}, nil
	}
	return nil, fmt.Errorf("音频生成失败：未返回音频")
}

// decodeBase64Audio 兼容纯 base64 与 data URL 两种写法。
func decodeBase64Audio(raw string) []byte {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if i := strings.Index(raw, "base64,"); i >= 0 {
		raw = raw[i+len("base64,"):]
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil
	}
	return data
}

// dashscopeAudio 阿里百炼千问音频生成（qwen-audio-3.1-tts-next）。
type dashscopeAudio struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *dashscopeAudio) Name() string { return "dashscope" }

const dashscopeTTSPath = "/api/v1/services/audio/tts/SpeechSynthesizer"

func (p *dashscopeAudio) GenerateAudio(ctx context.Context, req AudioRequest) (*AudioResult, error) {
	format := strings.TrimSpace(req.Format)
	if format == "" {
		format = "wav"
	}
	text := req.Text
	if instruct := strings.TrimSpace(req.Instruct); instruct != "" {
		text = instruct + "：" + text
	}
	input := map[string]any{
		"text_prompt": text,
		"format":      format,
		"sample_rate": 48000,
		"channels":    1,
	}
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
	url := apiURL(nativeRoot(p.baseURL), p.endpoint, dashscopeTTSPath)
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
		return nil, fmt.Errorf("音频生成请求失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("音频生成响应读取失败：%w", err)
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
			Audio struct {
				Data     string  `json:"data"`
				URL      string  `json:"url"`
				Duration float64 `json:"duration"`
			} `json:"audio"`
		} `json:"output"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("音频生成响应解析失败：%w", err)
	}
	if out.Code != "" {
		return nil, fmt.Errorf("百炼音频生成失败：%s %s", out.Code, out.Message)
	}
	if data := decodeBase64Audio(out.Output.Audio.Data); len(data) > 0 {
		return &AudioResult{Data: data, Mime: audioMimeOf(format), Duration: out.Output.Audio.Duration}, nil
	}
	if strings.TrimSpace(out.Output.Audio.URL) != "" {
		data, mime, err := downloadMedia(ctx, out.Output.Audio.URL, 60<<20)
		if err != nil {
			return nil, err
		}
		return &AudioResult{Data: data, Mime: mime, Duration: out.Output.Audio.Duration}, nil
	}
	return nil, fmt.Errorf("百炼音频生成失败：未返回音频")
}
