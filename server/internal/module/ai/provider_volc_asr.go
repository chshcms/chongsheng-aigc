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

	"github.com/google/uuid"
)

// volcASR 火山引擎豆包语音识别（大模型录音文件极速版）。
// 方舟（ark）兼容接口不提供语音转写，这里走豆包语音技术域名，
// 与语音合成一样使用语音控制台的 API Key。
type volcASR struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (v *volcASR) Name() string { return "volcengine-asr" }

const (
	volcASRHost            = "https://openspeech.bytedance.com"
	volcASRDefaultEndpoint = "/api/v3/auc/bigmodel/recognize/flash"
	volcASRResourceID      = "volc.bigasr.auc_turbo"
)

// host 取语音服务域名：配置了方舟地址时忽略，回落到语音技术默认域名。
func (v *volcASR) host() string {
	base := strings.TrimRight(strings.TrimSpace(v.baseURL), "/")
	if base == "" || strings.Contains(base, "ark.cn-beijing.volces.com") {
		return volcASRHost
	}
	if i := strings.Index(base, "/api/"); i >= 0 {
		base = base[:i]
	}
	return base
}

// resolveURL 拼接识别接口地址；endpoint 可配置为完整地址覆盖默认路径。
func (v *volcASR) resolveURL() string {
	ep := strings.TrimSpace(v.endpoint)
	if strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
		return ep
	}
	if ep == "" {
		ep = volcASRDefaultEndpoint
	}
	if !strings.HasPrefix(ep, "/") {
		ep = "/" + ep
	}
	return v.host() + ep
}

func volcParamString(params map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := params[key]; ok {
			if text := strings.TrimSpace(fmt.Sprintf("%v", value)); text != "" {
				return text
			}
		}
	}
	return ""
}

// Transcribe 调用录音文件极速版识别，一次请求返回转写结果。
func (v *volcASR) Transcribe(ctx context.Context, req TranscriptionRequest) (*TranscriptionResult, error) {
	if len(req.Data) == 0 {
		return nil, fmt.Errorf("音频内容不能为空")
	}
	body := map[string]any{
		"user":    map[string]any{"uid": v.apiKey},
		"audio":   map[string]any{"data": base64.StdEncoding.EncodeToString(req.Data)},
		"request": map[string]any{"model_name": "bigmodel", "show_utterances": true},
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, v.resolveURL(), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	// 新版控制台只需 API Key；旧版控制台的 App ID / Access Token 可通过模型参数补充。
	httpReq.Header.Set("X-Api-Key", v.apiKey)
	httpReq.Header.Set("X-Api-Resource-Id", volcASRResourceID)
	httpReq.Header.Set("X-Api-Request-Id", uuid.NewString())
	httpReq.Header.Set("X-Api-Sequence", "-1")
	if appKey := volcParamString(v.params, "appId", "appKey"); appKey != "" {
		httpReq.Header.Set("X-Api-App-Key", appKey)
	}
	if accessKey := volcParamString(v.params, "accessKey", "accessToken"); accessKey != "" {
		httpReq.Header.Set("X-Api-Access-Key", accessKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	statusCode := strings.TrimSpace(resp.Header.Get("X-Api-Status-Code"))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || (statusCode != "" && statusCode != "20000000") {
		detail := strings.TrimSpace(string(payload))
		if message := strings.TrimSpace(resp.Header.Get("X-Api-Message")); message != "" {
			detail = message + " " + detail
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, fmt.Errorf("火山语音识别鉴权失败，请在平台后台为 volcengine 配置语音技术控制台的 API Key（能力勾选语音识别）：%s", detail)
		}
		return nil, fmt.Errorf("上游返回 %d: %s", resp.StatusCode, detail)
	}
	type volcUtterance struct {
		StartTime float64 `json:"start_time"`
		EndTime   float64 `json:"end_time"`
		Start     float64 `json:"start"`
		End       float64 `json:"end"`
		Text      string  `json:"text"`
	}
	var out struct {
		AudioInfo struct {
			Duration float64 `json:"duration"`
		} `json:"audio_info"`
		Result struct {
			Text       string          `json:"text"`
			Utterances []volcUtterance `json:"utterances"`
			Utts       []volcUtterance `json:"utts"`
		} `json:"result"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("解析转写结果失败: %w", err)
	}
	text := strings.TrimSpace(out.Result.Text)
	utts := out.Result.Utterances
	if len(utts) == 0 {
		utts = out.Result.Utts
	}
	segments := make([]TranscriptionSegment, 0, len(utts))
	for _, u := range utts {
		t := strings.TrimSpace(u.Text)
		if t == "" {
			continue
		}
		start, end := u.StartTime, u.EndTime
		if start == 0 && end == 0 {
			start, end = u.Start, u.End
		}
		if start == 0 && end == 0 {
			continue
		}
		// 大模型接口的 start_time/end_time 为毫秒。
		if u.StartTime != 0 || u.EndTime != 0 {
			start /= 1000
			end /= 1000
		}
		if end <= start {
			continue
		}
		segments = append(segments, TranscriptionSegment{Start: start, End: end, Text: t})
		if text == "" {
			if len(segments) == 1 {
				text = t
			} else {
				text += " " + t
			}
		}
	}
	if text == "" {
		return nil, fmt.Errorf("上游未返回转写文本")
	}
	// 上游时长单位为毫秒，计价按秒使用。
	return &TranscriptionResult{Text: text, Duration: out.AudioInfo.Duration / 1000, Segments: segments}, nil
}
