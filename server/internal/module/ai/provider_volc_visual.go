package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 火山引擎即梦（视觉智能）接口：异步任务提交后按 task_id 轮询结果。
// 文档：OmniHuman 2.0 数字人 / 动作模仿 2.0。
const (
	// volcVisualHost 即梦 API Key 模式专用入口；visual.volcengineapi.com 仅支持 AK/SK 签名。
	volcVisualHost       = "https://openapi.cv.volces.com"
	volcVisualSubmitPath = "/api/common/v3/submit_task_v2"
	volcVisualResultPath = "/api/common/v3/get_result_v2"
	volcVisualSubmitTask = "CVSync2AsyncSubmitTask"
	volcVisualGetResult  = "CVSync2AsyncGetResult"

	// volcOmniHumanReqKey OmniHuman 2.0：图片 + 音频驱动生成数字人视频。
	volcOmniHumanReqKey = "realman_avatar_picture_omni20_cvtob"
	// volcActionImitateReqKey 动作模仿 2.0：图片 + 模版视频驱动。
	volcActionImitateReqKey = "jimeng_dreamactor_m20_gen_video"
)

// volcVisual 即梦视觉接口适配器，同时提供数字人与视频（动作模仿）能力。
type volcVisual struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *volcVisual) Name() string { return "volc-visual" }

// volcVisualReqKey 解析即梦接口的 req_key：模型参数优先，其次模型标识，最后回落到默认值。
func volcVisualReqKey(model string, params map[string]any, fallback string) string {
	if v, ok := params["req_key"].(string); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	if m := strings.TrimSpace(model); m != "" {
		return m
	}
	return fallback
}

func (p *volcVisual) reqKey(model, fallback string) string {
	return volcVisualReqKey(model, p.params, fallback)
}

// host 返回视觉服务域名：模型配置的自定义地址优先，方舟地址与旧版签名域名回落到 API Key 专用域名。
func (p *volcVisual) host() string {
	base := strings.TrimSpace(p.endpoint)
	if base == "" {
		base = strings.TrimSpace(p.baseURL)
	}
	if base == "" || strings.Contains(base, "ark.cn-beijing.volces.com") || strings.Contains(base, "visual.volcengineapi.com") {
		return volcVisualHost
	}
	if u, err := url.Parse(base); err == nil && u.Scheme != "" && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	return volcVisualHost
}

// actionURL 返回 API Key 模式的固定调用路径。
func (p *volcVisual) actionURL(action string) string {
	if action == volcVisualSubmitTask {
		return p.host() + volcVisualSubmitPath
	}
	return p.host() + volcVisualResultPath
}

// volcVisualEnvelope 即梦统一响应包裹：code=10000 表示成功；
// 网关级错误放在 ResponseMetadata.Error 中。
type volcVisualEnvelope struct {
	Code             int             `json:"code"`
	Message          string          `json:"message"`
	Data             json.RawMessage `json:"data"`
	ResponseMetadata *struct {
		RequestID string `json:"RequestId"`
		Error     *struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		} `json:"Error"`
	} `json:"ResponseMetadata"`
}

// post 发起一次即梦接口调用。
func (p *volcVisual) post(ctx context.Context, action string, body map[string]any) (*volcVisualEnvelope, error) {
	if strings.TrimSpace(p.apiKey) == "" {
		return nil, fmt.Errorf("火山引擎未配置 API Key，请在厂商配置中填写即梦 API 访问密钥")
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.actionURL(action), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(p.apiKey))
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var env volcVisualEnvelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return nil, fmt.Errorf("即梦接口返回异常 %d: %s", resp.StatusCode, truncateRunes(string(payload), 200))
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("即梦接口鉴权失败（HTTP %d）：请在厂商配置中填写即梦 API 访问密钥", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || env.Code != 10000 {
		text := volcVisualErrorText(&env, resp.StatusCode, payload)
		slog.WarnContext(ctx, "volc visual request failed", "action", action, "status", resp.StatusCode,
			"error", text, "base64Len", volcBase64Len(body), "body", truncateRunes(volcLogBody(body), 500))
		return nil, fmt.Errorf("即梦接口调用失败: %s", text)
	}
	return &env, nil
}

// volcBase64Len 返回请求中 base64 图片的长度，便于排查素材问题。
func volcBase64Len(body map[string]any) int {
	if list, ok := body["binary_data_base64"].([]string); ok && len(list) > 0 {
		return len(list[0])
	}
	return 0
}

// volcLogBody 生成可读的请求体摘要（不含 base64 内容）。
func volcLogBody(body map[string]any) string {
	brief := make(map[string]any, len(body))
	for k, v := range body {
		if k == "binary_data_base64" {
			brief[k] = fmt.Sprintf("<base64 %d chars>", volcBase64Len(body))
			continue
		}
		brief[k] = v
	}
	raw, _ := json.Marshal(brief)
	return string(raw)
}

// volcVisualErrorText 提取可读的错误信息，兼容网关 ResponseMetadata 结构。
func volcVisualErrorText(env *volcVisualEnvelope, status int, payload []byte) string {
	msg := strings.TrimSpace(env.Message)
	requestID := ""
	if env.ResponseMetadata != nil {
		requestID = strings.TrimSpace(env.ResponseMetadata.RequestID)
		if msg == "" && env.ResponseMetadata.Error != nil {
			code := strings.TrimSpace(env.ResponseMetadata.Error.Code)
			detail := strings.TrimSpace(env.ResponseMetadata.Error.Message)
			if code != "" && detail != "" {
				msg = code + ": " + detail
			} else {
				msg = code + detail
			}
		}
	}
	if msg == "" {
		msg = fmt.Sprintf("HTTP %d: %s", status, truncateRunes(string(payload), 300))
	}
	if requestID != "" {
		msg += "（request_id=" + requestID + "）"
	}
	return msg
}

// applyParams 合并模型级专属参数，不覆盖已构造的业务字段。
func (p *volcVisual) applyParams(body map[string]any) {
	for k, v := range p.params {
		if k == "req_key" {
			continue
		}
		if _, exists := body[k]; !exists {
			body[k] = v
		}
	}
}

// boolParam 读取布尔参数，缺省使用默认值。
func (p *volcVisual) boolParam(key string, def bool) bool {
	if v, ok := p.params[key].(bool); ok {
		return v
	}
	return def
}

// GenerateDigitalHuman 提交数字人任务并轮询，完成后下载视频字节。
func (p *volcVisual) GenerateDigitalHuman(ctx context.Context, req DigitalHumanRequest) (*DigitalHumanResult, error) {
	taskID, err := p.SubmitDigitalHuman(ctx, req)
	if err != nil {
		return nil, err
	}
	return p.pollDigitalHuman(ctx, p.reqKey(req.Model, volcOmniHumanReqKey), taskID, req.Duration)
}

// SubmitDigitalHuman 提交 OmniHuman 2.0 任务并返回 task_id。
func (p *volcVisual) SubmitDigitalHuman(ctx context.Context, req DigitalHumanRequest) (string, error) {
	body := map[string]any{
		"req_key":          p.reqKey(req.Model, volcOmniHumanReqKey),
		"enable_watermark": p.boolParam("enable_watermark", false),
	}
	image, err := volcImagePayload(ctx, req.ImageURL, req.ImageData, req.ImageMime, req.Upload)
	if err != nil {
		return "", err
	}
	for k, v := range image {
		body[k] = v
	}
	audio, err := volcPublicMediaURL(ctx, "audio", req.AudioURL, req.AudioData, req.AudioMime, req.Upload)
	if err != nil {
		return "", err
	}
	if audio == "" {
		return "", fmt.Errorf("OmniHuman 需要驱动音频，请上传音频或使用文本驱动")
	}
	body["audio_url"] = audio
	if prompt := strings.TrimSpace(req.Prompt); prompt != "" {
		body["prompt"] = prompt
	}
	p.applyParams(body)
	env, err := p.post(ctx, volcVisualSubmitTask, body)
	if err != nil {
		return "", err
	}
	taskID := extractVolcVisualTaskID(env.Data)
	if taskID == "" {
		return "", fmt.Errorf("数字人任务提交失败：未返回 task_id")
	}
	return taskID, nil
}

// PollDigitalHuman 按上游 task_id 查询数字人结果，用于服务中断后恢复。
func (p *volcVisual) PollDigitalHuman(ctx context.Context, taskID string) (*DigitalHumanResult, error) {
	return p.pollDigitalHuman(ctx, p.reqKey("", volcOmniHumanReqKey), taskID, 0)
}

func (p *volcVisual) pollDigitalHuman(ctx context.Context, reqKey, taskID string, duration int) (*DigitalHumanResult, error) {
	deadline := time.Now().Add(20 * time.Minute)
	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("数字人生成超时，请稍后在任务列表查看")
		}
		task, err := p.queryTask(ctx, reqKey, taskID)
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(strings.TrimSpace(task.Status)) {
		case "done":
			if strings.TrimSpace(task.VideoURL) == "" {
				return nil, fmt.Errorf("即梦任务已完成但未返回视频地址")
			}
			seconds := volcRespDuration(task.RespData)
			if seconds <= 0 {
				seconds = float64(duration)
			}
			return p.download(ctx, task.VideoURL, seconds)
		case "expired", "not_found":
			return nil, fmt.Errorf("即梦任务已过期或不存在，请重新发起")
		case "failed", "error", "canceled", "cancelled":
			return nil, fmt.Errorf("数字人生成失败，请调整素材后重试")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

// GenerateVideo 动作模仿：提交任务并轮询。
func (p *volcVisual) GenerateVideo(ctx context.Context, req VideoRequest) (*VideoResult, error) {
	return p.GenerateVideoWithJob(ctx, req, func(string) {})
}

// GenerateVideoWithJob 提交动作模仿任务并上报 task_id，供任务恢复查询。
func (p *volcVisual) GenerateVideoWithJob(ctx context.Context, req VideoRequest, onJob func(jobID string)) (*VideoResult, error) {
	taskID, err := p.SubmitVideo(ctx, req)
	if err != nil {
		return nil, err
	}
	if onJob != nil {
		onJob(taskID)
	}
	return p.PollVideoTask(ctx, taskID, req.Duration)
}

// SubmitVideo 提交动作模仿 2.0 任务并返回 task_id。
func (p *volcVisual) SubmitVideo(ctx context.Context, req VideoRequest) (string, error) {
	if len(req.RefVideos) == 0 || strings.TrimSpace(req.RefVideos[0]) == "" {
		return "", fmt.Errorf("动作模仿需要上传一段模版视频")
	}
	if len(req.RefImages) == 0 || strings.TrimSpace(req.RefImages[0]) == "" {
		return "", fmt.Errorf("动作模仿需要上传一张人物图片")
	}
	image, err := volcVideoImagePayload(ctx, req.RefImages[0], req.Upload)
	if err != nil {
		return "", err
	}
	videoURL, err := volcPublicMediaURL(ctx, "video", req.RefVideos[0], nil, "", req.Upload)
	if err != nil {
		return "", err
	}
	if videoURL == "" {
		return "", fmt.Errorf("动作模仿需要上传一段模版视频")
	}
	body := map[string]any{
		"req_key":                        p.reqKey(req.Model, volcActionImitateReqKey),
		"video_url":                      videoURL,
		"cut_result_first_second_switch": p.boolParam("cut_result_first_second_switch", true),
	}
	for k, v := range image {
		body[k] = v
	}
	p.applyParams(body)
	env, err := p.post(ctx, volcVisualSubmitTask, body)
	if err != nil {
		return "", err
	}
	taskID := extractVolcVisualTaskID(env.Data)
	if taskID == "" {
		return "", fmt.Errorf("动作模仿任务提交失败：未返回 task_id")
	}
	return taskID, nil
}

// PollVideoTask 按上游 task_id 查询动作模仿结果，用于服务中断后恢复。
func (p *volcVisual) PollVideoTask(ctx context.Context, jobID string, duration int) (*VideoResult, error) {
	reqKey := p.reqKey("", volcActionImitateReqKey)
	deadline := time.Now().Add(15 * time.Minute)
	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("动作模仿生成超时，请稍后在任务列表查看")
		}
		task, err := p.queryTask(ctx, reqKey, jobID)
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(strings.TrimSpace(task.Status)) {
		case "done":
			if strings.TrimSpace(task.VideoURL) == "" {
				return nil, fmt.Errorf("即梦任务已完成但未返回视频地址")
			}
			data, mime, err := downloadMediaBytes(ctx, task.VideoURL)
			if err != nil {
				return nil, err
			}
			return &VideoResult{Data: data, Mime: mime, Duration: duration}, nil
		case "expired", "not_found":
			return nil, fmt.Errorf("即梦任务已过期或不存在，请重新发起")
		case "failed", "error", "canceled", "cancelled":
			return nil, fmt.Errorf("动作模仿生成失败，请调整素材后重试")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

// volcVisualTask 查询接口的 data 字段。
type volcVisualTask struct {
	Status   string `json:"status"`
	VideoURL string `json:"video_url"`
	RespData string `json:"resp_data"`
}

func (p *volcVisual) queryTask(ctx context.Context, reqKey, taskID string) (*volcVisualTask, error) {
	env, err := p.post(ctx, volcVisualGetResult, map[string]any{
		"req_key": reqKey,
		"task_id": taskID,
	})
	if err != nil {
		return nil, err
	}
	var task volcVisualTask
	if err := json.Unmarshal(env.Data, &task); err != nil {
		return nil, fmt.Errorf("解析即梦任务结果失败: %w", err)
	}
	return &task, nil
}

func (p *volcVisual) download(ctx context.Context, rawURL string, duration float64) (*DigitalHumanResult, error) {
	data, mime, err := downloadMediaBytes(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	return &DigitalHumanResult{Data: data, Mime: mime, Duration: duration}, nil
}

// volcImagePayload 构造形象图片入参：公网地址走 image_urls，否则用 base64。
// base64 超过 4.7MB 时优先转存为公网地址，避免上游拒绝。
func volcImagePayload(ctx context.Context, rawURL string, data []byte, mime string, up MediaUploadFunc) (map[string]any, error) {
	if isHTTPMediaURL(rawURL) {
		return map[string]any{"image_urls": []string{strings.TrimSpace(rawURL)}}, nil
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("请先上传人物形象图片")
	}
	if len(data) > 4*1024*1024 && up != nil {
		pub, err := up(ctx, "image", data, mime)
		if err != nil {
			return nil, err
		}
		if isHTTPMediaURL(pub) {
			return map[string]any{"image_urls": []string{pub}}, nil
		}
	}
	return map[string]any{"binary_data_base64": []string{base64.StdEncoding.EncodeToString(data)}}, nil
}

// volcVideoImagePayload 解析动作模仿的图片参考（data URL 或公网地址）。
func volcVideoImagePayload(ctx context.Context, raw string, up MediaUploadFunc) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if isHTTPMediaURL(raw) {
		return map[string]any{"image_urls": []string{raw}}, nil
	}
	data, mime, err := decodeRefDataURL(raw)
	if err != nil {
		return nil, fmt.Errorf("图片素材解析失败: %w", err)
	}
	return volcImagePayload(ctx, "", data, mime, up)
}

// volcPublicMediaURL 把音频 / 视频等素材转换为厂商要求的公网地址。
func volcPublicMediaURL(ctx context.Context, kind, rawURL string, data []byte, mime string, up MediaUploadFunc) (string, error) {
	if isHTTPMediaURL(rawURL) {
		return strings.TrimSpace(rawURL), nil
	}
	if len(data) == 0 && strings.TrimSpace(rawURL) != "" {
		decoded, decodedMime, err := decodeRefDataURL(rawURL)
		if err != nil {
			return "", fmt.Errorf("%s素材解析失败: %w", volcMediaKindLabel(kind), err)
		}
		data, mime = decoded, decodedMime
	}
	if len(data) == 0 {
		return "", nil
	}
	if up == nil {
		return "", fmt.Errorf("即梦接口要求%s使用公网地址，当前服务未配置素材转存", volcMediaKindLabel(kind))
	}
	pub, err := up(ctx, kind, data, mime)
	if err != nil {
		return "", err
	}
	if !isHTTPMediaURL(pub) {
		return "", fmt.Errorf("%s转存后的地址非公网可访问，请检查对象存储域名配置", volcMediaKindLabel(kind))
	}
	return pub, nil
}

func volcMediaKindLabel(kind string) string {
	switch kind {
	case "audio":
		return "驱动音频"
	case "video":
		return "模版视频"
	}
	return "图片"
}

// extractVolcVisualTaskID 解析提交接口返回的 task_id。
func extractVolcVisualTaskID(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var obj struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return strings.TrimSpace(obj.TaskID)
	}
	return ""
}

// volcRespDuration 解析 resp_data 中的 video_meta.Duration（秒）。
func volcRespDuration(raw string) float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	var payload struct {
		VideoMeta struct {
			Duration float64 `json:"Duration"`
		} `json:"video_meta"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return 0
	}
	return payload.VideoMeta.Duration
}

// isHTTPMediaURL 判断素材地址是否为公网 http(s) 地址。
func isHTTPMediaURL(raw string) bool {
	raw = strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://")
}

// downloadMediaBytes 下载上游视频（有效期 1 小时，需及时落盘）。
func downloadMediaBytes(ctx context.Context, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("下载即梦视频失败: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 {
		return nil, "", fmt.Errorf("即梦返回的视频为空")
	}
	mime := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if !strings.HasPrefix(mime, "video/") {
		mime = "video/mp4"
	}
	return data, mime, nil
}
