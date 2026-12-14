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

// arkMusic 火山方舟音频/音乐生成：同步接口 /contents/generations，
// 结果中的音频地址位于 content.audios[].url，需下载后落库。
type arkMusic struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *arkMusic) Name() string { return "volcengine" }

const (
	arkMusicPath         = "/contents/generations"
	arkMusicDefaultModel = "doubao-seed-audio-1-5-261128"
)

func (p *arkMusic) GenerateMusic(ctx context.Context, req MusicRequest) (*MusicResult, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("音乐生成失败：提示词不能为空")
	}
	if style := strings.TrimSpace(req.Style); style != "" {
		prompt = prompt + "。风格：" + style
	}
	if req.Instrumental {
		prompt = prompt + "。纯音乐，无人声。"
	}
	if req.Duration > 0 {
		prompt = fmt.Sprintf("%s。时长约 %d 秒。", prompt, req.Duration)
	}
	data, mime, duration, err := arkGenerateAudio(ctx, p.baseURL, p.apiKey, p.endpoint, p.params,
		req.Model, prompt, "wav")
	if err != nil {
		return nil, err
	}
	if req.Duration > 0 {
		duration = float64(req.Duration)
	}
	return &MusicResult{Data: data, Mime: mime, Duration: int(duration)}, nil
}

// arkAudio 火山方舟音频生成（CapAudio）：与音乐共用同步 /contents/generations 接口。
type arkAudio struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *arkAudio) Name() string { return "volcengine" }

func (p *arkAudio) GenerateAudio(ctx context.Context, req AudioRequest) (*AudioResult, error) {
	format := strings.TrimSpace(req.Format)
	if format == "" {
		format = "wav"
	}
	prompt := req.Text
	if instruct := strings.TrimSpace(req.Instruct); instruct != "" {
		prompt = instruct + "：" + prompt
	}
	data, mime, duration, err := arkGenerateAudio(ctx, p.baseURL, p.apiKey, p.endpoint, p.params,
		req.Model, prompt, format)
	if err != nil {
		return nil, err
	}
	return &AudioResult{Data: data, Mime: mime, Duration: duration}, nil
}

// arkGenerateAudio 调用方舟同步音频生成接口并下载音频。
func arkGenerateAudio(ctx context.Context, baseURL, apiKey, endpoint string, params map[string]any,
	model, prompt, format string) ([]byte, string, float64, error) {
	if strings.TrimSpace(model) == "" {
		model = arkMusicDefaultModel
	}
	if strings.TrimSpace(format) == "" {
		format = "wav"
	}
	body := map[string]any{
		"model":         model,
		"content":       []map[string]any{{"type": "text", "text": prompt}},
		"output_format": format,
	}
	for k, v := range params {
		if _, exists := body[k]; !exists {
			body[k] = v
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, "", 0, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		apiURL(baseURL, endpoint, arkMusicPath), bytes.NewReader(raw))
	if err != nil {
		return nil, "", 0, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, "", 0, fmt.Errorf("音频生成请求失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, "", 0, fmt.Errorf("音频生成响应读取失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(payload))
		if len(snippet) > 400 {
			snippet = snippet[:400]
		}
		return nil, "", 0, fmt.Errorf("上游返回 %d：%s", resp.StatusCode, snippet)
	}
	var out struct {
		Content json.RawMessage `json:"content"`
		Error   *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, "", 0, fmt.Errorf("音频生成响应解析失败：%w", err)
	}
	if out.Error != nil && out.Error.Message != "" {
		return nil, "", 0, fmt.Errorf("音频生成失败：%s %s", out.Error.Code, out.Error.Message)
	}
	audioURL := arkContentMediaURL(out.Content, "audios")
	if audioURL == "" {
		return nil, "", 0, fmt.Errorf("音频生成失败：未返回音频地址")
	}
	data, mime, err := downloadMedia(ctx, audioURL, 60<<20)
	if err != nil {
		return nil, "", 0, err
	}
	return data, mime, float64(estimateAudioSeconds(len(data), mime)), nil
}

// arkContentMediaURL 解析 content 中指定键的媒体地址。
func arkContentMediaURL(raw json.RawMessage, key string) string {
	if len(raw) == 0 {
		return ""
	}
	var content map[string]any
	if err := json.Unmarshal(raw, &content); err != nil {
		return ""
	}
	if items, ok := content[key].([]any); ok {
		for _, item := range items {
			if url := firstMediaURL(item); url != "" {
				return url
			}
		}
	}
	return firstMediaURL(content)
}

// estimateAudioSeconds 按压缩格式粗略估算音频时长。
func estimateAudioSeconds(size int, mime string) int {
	bytesPerSecond := 16000 // mp3 128kbps
	if strings.Contains(mime, "wav") {
		bytesPerSecond = 96000
	}
	seconds := size / bytesPerSecond
	if seconds < 1 {
		seconds = 1
	}
	return seconds
}
