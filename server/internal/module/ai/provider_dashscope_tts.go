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

// dashscopeTTS 阿里百炼 CosyVoice 语音合成：原生同步接口，返回音频地址后下载。
type dashscopeTTS struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (d *dashscopeTTS) Name() string { return "dashscope-tts" }

func (d *dashscopeTTS) nativeBase() string {
	base := strings.TrimRight(strings.TrimSpace(d.baseURL), "/")
	if base == "" {
		return "https://dashscope.aliyuncs.com"
	}
	if i := strings.Index(base, "/compatible-mode"); i >= 0 {
		base = base[:i]
	}
	return base
}

const (
	dashscopeTTSMultimodalPath = "/api/v1/services/aigc/multimodal-generation/generation"
	dashscopeCosyVoicePath     = "/api/v1/services/audio/tts/SpeechSynthesizer"
)

func isCosyVoiceModel(model string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "cosyvoice")
}

// absolute 把相对地址拼接为完整地址。
func (d *dashscopeTTS) absolute(ep string) string {
	if strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
		return ep
	}
	if !strings.HasPrefix(ep, "/") {
		ep = "/" + ep
	}
	return d.nativeBase() + ep
}

// resolveURL 按模型能力选择接口：Qwen-TTS 走多模态生成接口，CosyVoice 走语音合成接口。
func (d *dashscopeTTS) resolveURL(model string) string {
	ep := strings.TrimSpace(d.endpoint)
	// 已配置地址与模型不匹配时忽略（例如 CosyVoice 误配了多模态生成接口）。
	if ep != "" && (!isCosyVoiceModel(model) || strings.Contains(ep, "/audio/tts")) {
		return d.absolute(ep)
	}
	if isCosyVoiceModel(model) {
		return d.nativeBase() + dashscopeCosyVoicePath
	}
	return d.nativeBase() + dashscopeTTSMultimodalPath
}

// Speech 调用百炼语音合成，返回音频字节。
func (d *dashscopeTTS) Speech(ctx context.Context, req SpeechRequest) (*SpeechResult, error) {
	text := strings.TrimSpace(req.Input)
	if text == "" {
		return nil, fmt.Errorf("合成文本不能为空")
	}
	voice := strings.TrimSpace(req.Voice)
	if v, ok := d.params["voice"].(string); ok && strings.TrimSpace(v) != "" {
		voice = v
	}
	voice = normalizeDashscopeVoice(req.Model, voice)
	input := map[string]any{"text": text, "voice": voice}
	// CosyVoice 支持直接指定输出编码格式，Qwen-TTS 不支持该参数。
	if isCosyVoiceModel(req.Model) {
		if format := strings.TrimSpace(req.Format); format != "" {
			input["format"] = format
		}
	}
	body := map[string]any{
		"model": req.Model,
		"input": input,
	}
	// 其余模型级参数合并到 input（如语速、音量），不覆盖文本与音色。
	for k, v := range d.params {
		if k == "voice" {
			continue
		}
		if _, exists := input[k]; !exists {
			input[k] = v
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, d.resolveURL(req.Model), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if d.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+d.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("上游返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	var out struct {
		Output struct {
			Audio struct {
				URL string `json:"url"`
			} `json:"audio"`
		} `json:"output"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, err
	}
	if out.Output.Audio.URL == "" {
		if out.Message != "" {
			return nil, fmt.Errorf("语音合成失败: %s", out.Message)
		}
		return nil, fmt.Errorf("语音合成未返回音频地址")
	}
	data, mime, err := downloadAudio(ctx, out.Output.Audio.URL)
	if err != nil {
		return nil, err
	}
	return &SpeechResult{Data: data, Mime: mime}, nil
}

// dashscopeVoiceMap 把客户端通用音色名映射为百炼 Qwen-TTS 音色。
var dashscopeVoiceMap = map[string]string{
	"alloy": "Cherry", "echo": "Ethan", "fable": "Serena",
	"onyx": "Dylan", "nova": "Chelsie", "shimmer": "Jada",
}

// normalizeDashscopeVoice 按模型族归一化音色：
// CosyVoice 只接受 longxiaochun 等原生音色，Qwen-TTS 使用 Cherry 等音色。
func normalizeDashscopeVoice(model, voice string) string {
	voice = strings.TrimSpace(voice)
	if isCosyVoiceModel(model) {
		if voice == "" {
			return defaultCosyVoiceVoice(model)
		}
		lower := strings.ToLower(voice)
		// 通用音色名（alloy/Cherry 等）不能直接用于 CosyVoice，回落到默认中文音色。
		if _, ok := dashscopeVoiceMap[lower]; ok {
			return defaultCosyVoiceVoice(model)
		}
		for _, qwenVoice := range dashscopeVoiceMap {
			if strings.ToLower(qwenVoice) == lower {
				return defaultCosyVoiceVoice(model)
			}
		}
		// 其他厂商（如火山 bigtts）的音色标识不能用于 CosyVoice，回落到默认音色。
		if strings.Contains(lower, "bigtts") || strings.HasPrefix(lower, "multi_") {
			return defaultCosyVoiceVoice(model)
		}
		return voice
	}
	if voice == "" {
		return "Cherry"
	}
	if mapped, ok := dashscopeVoiceMap[strings.ToLower(voice)]; ok {
		return mapped
	}
	return voice
}

// defaultCosyVoiceVoice 按模型版本返回可用的默认音色。
func defaultCosyVoiceVoice(model string) string {
	lower := strings.ToLower(model)
	if strings.Contains(lower, "v3") {
		// cosyvoice-v3 系列只接受 v3 音色，longanyang 为通用男声。
		return "longanyang"
	}
	if strings.Contains(lower, "v2") {
		return "longxiaochun_v2"
	}
	return "longxiaochun"
}

// downloadAudio 下载语音合成结果，限制 50MB。
func downloadAudio(ctx context.Context, url string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("下载合成音频失败: 上游返回 %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
	if err != nil {
		return nil, "", err
	}
	mime := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if mime == "" {
		mime = "audio/wav"
	}
	if i := strings.Index(mime, ";"); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	return data, mime, nil
}
