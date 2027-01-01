package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
)

// StreamSpeech 火山豆包语音合成流式透传：上游每返回一段音频立即回调，避免整段等待。
func (v *volcTTS) StreamSpeech(ctx context.Context, req SpeechRequest, emit func([]byte) error) (string, error) {
	text := strings.TrimSpace(req.Input)
	if text == "" {
		return "", fmt.Errorf("合成文本不能为空")
	}
	voice := normalizeVolcVoice(req.Voice)
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = volcTTSDefaultModel
	}
	format, mime := volcAudioFormat(req.Format)
	audioParams := map[string]any{"format": format}
	switch format {
	case "pcm":
		audioParams["sample_rate"] = 24000
	case "ogg_opus":
		audioParams["sample_rate"] = 48000
	default:
		audioParams["sample_rate"] = 24000
		audioParams["bit_rate"] = 64000
	}
	body := map[string]any{
		"text":            text,
		"model_id":        model,
		"enable_subtitle": false,
		"output_format":   audioParams,
	}
	applyVolcVoiceOptions(body, req)
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, v.resolveURL(voice), bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Api-Key", v.apiKey)
	httpReq.Header.Set("X-Request-Id", core.NewID())
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		payload, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		detail := strings.TrimSpace(string(payload))
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return "", fmt.Errorf("火山语音合成鉴权失败，请在平台后台为 volcengine 配置语音技术控制台的 API Key（能力勾选语音合成）：%s", detail)
		}
		return "", fmt.Errorf("上游返回 %d: %s", resp.StatusCode, detail)
	}
	emitted := 0
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var event struct {
			Event string `json:"event"`
			Audio string `json:"audio"`
			Error *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(line, &event); err != nil {
			continue
		}
		switch event.Event {
		case "audio":
			chunk, err := base64.StdEncoding.DecodeString(event.Audio)
			if err != nil {
				return "", fmt.Errorf("解析合成音频失败: %w", err)
			}
			if len(chunk) == 0 {
				continue
			}
			emitted += len(chunk)
			if emitted > 50<<20 {
				return "", fmt.Errorf("合成音频超过 50MB 限制")
			}
			if err := emit(chunk); err != nil {
				return "", err
			}
		case "final":
			if emitted == 0 {
				return "", fmt.Errorf("语音合成未返回音频数据")
			}
			return mime, nil
		case "error":
			message := "语音合成失败"
			if event.Error != nil && strings.TrimSpace(event.Error.Message) != "" {
				message = event.Error.Message
			}
			return "", fmt.Errorf("%s", message)
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	if emitted == 0 {
		return "", fmt.Errorf("语音合成未返回音频数据")
	}
	return mime, nil
}

// StreamSpeech OpenAI 兼容语音合成流式读取：按上游响应体分片透传，上游一次性返回时也能渐进下发。
func (p *openAICompat) StreamSpeech(ctx context.Context, req SpeechRequest, emit func([]byte) error) (string, error) {
	format := strings.TrimSpace(req.Format)
	if format == "" {
		format = "mp3"
	}
	voice := strings.TrimSpace(req.Voice)
	if voice == "" {
		voice = "alloy"
	}
	body := map[string]any{
		"model":           req.Model,
		"input":           req.Input,
		"voice":           voice,
		"response_format": format,
	}
	if req.Speed > 0 {
		body["speed"] = req.Speed
	}
	p.mergeParams(body)
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.resolveURL("/audio/speech"), bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("上游返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	mime := "audio/mpeg"
	switch format {
	case "wav":
		mime = "audio/wav"
	case "opus":
		mime = "audio/ogg"
	case "aac":
		mime = "audio/aac"
	case "flac":
		mime = "audio/flac"
	}
	buf := make([]byte, 8<<10)
	total := 0
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			total += n
			if total > 20<<20 {
				return "", fmt.Errorf("合成音频超过限制")
			}
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			if err := emit(chunk); err != nil {
				return "", err
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			return "", rerr
		}
	}
	if total == 0 {
		return "", fmt.Errorf("上游未返回音频数据")
	}
	return mime, nil
}
