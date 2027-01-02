package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// dashscopeVoiceClone 阿里百炼音色复刻（声音注册）：上传样音换取可复用音色 ID。
type dashscopeVoiceClone struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *dashscopeVoiceClone) Name() string { return "dashscope" }

const dashscopeVoiceEnrollPath = "/api/v1/services/audio/tts/customization"

func (p *dashscopeVoiceClone) CloneVoice(ctx context.Context, req VoiceCloneRequest) (*VoiceCloneResult, error) {
	mime := strings.TrimSpace(req.Mime)
	if mime == "" {
		mime = "audio/wav"
	}
	prefix := "cs" + strings.ToLower(strconv.FormatInt(time.Now().UnixNano(), 36))
	if len(prefix) > 10 {
		prefix = prefix[:10]
	}
	targetModel := strings.TrimSpace(req.TargetModel)
	if targetModel == "" {
		if v, ok := p.params["target_model"].(string); ok && strings.TrimSpace(v) != "" {
			targetModel = strings.TrimSpace(v)
		}
	}
	if targetModel == "" {
		targetModel = "qwen-audio-3.1-tts-plus"
	}
	input := map[string]any{
		"action":       "create_voice",
		"target_model": targetModel,
		"prefix":       prefix,
		"audio":        "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(req.Audio),
	}
	for k, v := range p.params {
		if _, exists := input[k]; !exists {
			input[k] = v
		}
	}
	body := map[string]any{"model": "voice-enrollment", "input": input}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	url := apiURL(nativeRoot(p.baseURL), p.endpoint, dashscopeVoiceEnrollPath)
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
		return nil, fmt.Errorf("音色复刻请求失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("音色复刻响应读取失败：%w", err)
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
			VoiceID string `json:"voice_id"`
		} `json:"output"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("音色复刻响应解析失败：%w", err)
	}
	if out.Code != "" {
		return nil, fmt.Errorf("音色复刻失败：%s %s", out.Code, out.Message)
	}
	if strings.TrimSpace(out.Output.VoiceID) == "" {
		return nil, fmt.Errorf("音色复刻失败：未返回 voice_id")
	}
	return &VoiceCloneResult{VoiceID: out.Output.VoiceID, Provider: "dashscope", TargetModel: targetModel}, nil
}

// DesignVoice 阿里百炼声音设计：通过音色描述生成音色，并返回试听音频。
func (p *dashscopeVoiceClone) DesignVoice(ctx context.Context, req VoiceDesignRequest) (*VoiceDesignResult, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("请输入音色描述")
	}
	preview := strings.TrimSpace(req.PreviewText)
	targetModel := strings.TrimSpace(req.TargetModel)
	if targetModel == "" {
		if v, ok := p.params["target_model"].(string); ok && strings.TrimSpace(v) != "" {
			targetModel = strings.TrimSpace(v)
		}
	}
	if targetModel == "" {
		targetModel = "qwen-audio-4-tts"
	}
	prefix := "vd" + strings.ToLower(strconv.FormatInt(time.Now().UnixNano(), 36))
	if len(prefix) > 10 {
		prefix = prefix[:10]
	}
	input := map[string]any{
		"action":       "create_voice",
		"target_model": targetModel,
		"prefix":       prefix,
		"voice_prompt": prompt,
		"preview_text": preview,
	}
	if lang := strings.TrimSpace(req.Language); lang != "" {
		input["language_hints"] = []string{lang}
	}
	format := "wav"
	if v, ok := p.params["response_format"].(string); ok && strings.TrimSpace(v) != "" {
		format = strings.ToLower(strings.TrimSpace(v))
	}
	sampleRate := 24000
	if v, ok := p.params["sample_rate"].(float64); ok && v > 0 {
		sampleRate = int(v)
	}
	body := map[string]any{
		"model": "voice-enrollment",
		"input": input,
		"parameters": map[string]any{
			"response_format": format,
			"sample_rate":     sampleRate,
		},
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	url := apiURL(nativeRoot(p.baseURL), p.endpoint, dashscopeVoiceEnrollPath)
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
		return nil, fmt.Errorf("音色设计请求失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("音色设计响应读取失败：%w", err)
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
			VoiceID      string          `json:"voice_id"`
			PreviewAudio json.RawMessage `json:"preview_audio"`
		} `json:"output"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("音色设计响应解析失败：%w", err)
	}
	if out.Code != "" {
		return nil, fmt.Errorf("音色设计失败：%s %s", out.Code, out.Message)
	}
	if strings.TrimSpace(out.Output.VoiceID) == "" {
		return nil, fmt.Errorf("音色设计失败：未返回 voice_id")
	}
	var previewData string
	previewFormat := format
	if len(out.Output.PreviewAudio) > 0 {
		var obj struct {
			Data           string `json:"data"`
			ResponseFormat string `json:"response_format"`
		}
		if err := json.Unmarshal(out.Output.PreviewAudio, &obj); err == nil && obj.Data != "" {
			previewData = obj.Data
			if obj.ResponseFormat != "" {
				previewFormat = strings.ToLower(obj.ResponseFormat)
			}
		} else {
			var b64 string
			if err := json.Unmarshal(out.Output.PreviewAudio, &b64); err == nil {
				previewData = b64
			}
		}
	}
	var audio []byte
	if previewData != "" {
		if decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(previewData)); err == nil {
			audio = decoded
		}
	}
	return &VoiceDesignResult{
		VoiceID: out.Output.VoiceID, Provider: "dashscope", TargetModel: targetModel,
		PreviewAudio: audio, PreviewMime: speechMimeForFormat(previewFormat),
	}, nil
}

func speechMimeForFormat(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "wav":
		return "audio/wav"
	case "mp3":
		return "audio/mpeg"
	case "pcm":
		return "audio/pcm"
	case "ogg", "opus":
		return "audio/ogg"
	default:
		return "audio/mpeg"
	}
}
