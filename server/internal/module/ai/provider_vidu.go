package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	viduDefaultBaseURL = "https://api.vidu.cn"
	// Vidu S3 Avatar 离线版：单图 + 音频/文本异步生成数字人视频。
	viduOfflineAvatarPath = "/ent/s_avatar/offline"
	viduTaskQueryFmt      = "/ent/v2/tasks/%s/creations"
)

// vidu Vidu S3 数字人适配器：提交离线任务后轮询 creations 获取视频。
type vidu struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *vidu) Name() string { return "vidu" }

func (p *vidu) base() string {
	base := strings.TrimRight(strings.TrimSpace(p.baseURL), "/")
	if base == "" {
		base = viduDefaultBaseURL
	}
	if strings.HasSuffix(strings.ToLower(base), "/ent") {
		base = base[:len(base)-4]
	}
	return base
}

// authToken 统一补全 Token 前缀，兼容用户直接粘贴 vda_ 密钥或完整请求头值。
func (p *vidu) authToken() string {
	key := strings.TrimSpace(p.apiKey)
	key = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(key, "Token "), "token "))
	return key
}

func (p *vidu) submitURL() string {
	ep := strings.TrimSpace(p.endpoint)
	if ep == "" || strings.EqualFold(ep, viduDefaultBaseURL) {
		return p.base() + viduOfflineAvatarPath
	}
	if isHTTPMediaURL(ep) {
		return ep
	}
	if !strings.HasPrefix(ep, "/") {
		ep = "/" + ep
	}
	return p.base() + ep
}

func (p *vidu) queryURL(taskID string) string {
	return p.base() + fmt.Sprintf(viduTaskQueryFmt, url.PathEscape(taskID))
}

// upstreamModel 解析实际提交给 Vidu 的模型标识，S3 必须显式传 vidu-s3。
func (p *vidu) upstreamModel(reqModel string) string {
	if v, ok := p.params["model"].(string); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	model := strings.TrimSpace(reqModel)
	switch model {
	case "", "vidu-s3-realtime":
		return "vidu-s3"
	}
	if strings.HasPrefix(model, "vidu-s") && model != "vidu-s2" && model != "vidu-s3" {
		return "vidu-s3"
	}
	return model
}

// resolution 把平台清晰度档位映射为 Vidu 分辨率枚举（720p / 1080p / 2k）。
func (p *vidu) resolution(mode string) string {
	if v, ok := p.params["resolution"].(string); ok {
		if r := normViduResolution(v); r != "" {
			return r
		}
	}
	if v, ok := p.params["mode"].(string); ok && strings.TrimSpace(v) != "" {
		mode = v
	}
	switch normalizeDigitalHumanMode(mode) {
	case "standard":
		return "1080p"
	case "2k", "4k":
		return "2k"
	default:
		return "720p"
	}
}

func normViduResolution(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "720p", "720":
		return "720p"
	case "1080p", "1080":
		return "1080p"
	case "2k":
		return "2k"
	}
	return ""
}

func (p *vidu) boolParam(key string, def bool) bool {
	if v, ok := p.params[key].(bool); ok {
		return v
	}
	return def
}

// applyParams 合并模型级专属参数（voice、payload、wm_position 等），不覆盖业务字段。
func (p *vidu) applyParams(body map[string]any) {
	for k, v := range p.params {
		if k == "model" || k == "req_key" || k == "resolution" {
			continue
		}
		if _, exists := body[k]; !exists {
			body[k] = v
		}
	}
}

// GenerateDigitalHuman 提交 Vidu S3 离线任务并轮询，完成后下载视频字节。
func (p *vidu) GenerateDigitalHuman(ctx context.Context, req DigitalHumanRequest) (*DigitalHumanResult, error) {
	taskID, err := p.SubmitDigitalHuman(ctx, req)
	if err != nil {
		return nil, err
	}
	return p.pollDigitalHuman(ctx, taskID, req.Duration)
}

// SubmitDigitalHuman 提交 Vidu S3 离线数字人任务并返回 task_id。
func (p *vidu) SubmitDigitalHuman(ctx context.Context, req DigitalHumanRequest) (string, error) {
	if p.authToken() == "" {
		return "", fmt.Errorf("Vidu 未配置 API Key，请在 AI 厂商配置中填写 Vidu 开放平台 API Key")
	}
	image, err := viduMediaField(ctx, "image", req.ImageURL, req.ImageData, req.ImageMime, req.Upload)
	if err != nil {
		return "", err
	}
	if image == "" {
		return "", fmt.Errorf("请先上传人物形象图片")
	}
	audio, err := viduMediaField(ctx, "audio", req.AudioURL, req.AudioData, req.AudioMime, req.Upload)
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"model":      p.upstreamModel(req.Model),
		"image":      image,
		"resolution": p.resolution(req.Mode),
		"watermark":  p.boolParam("watermark", false),
	}
	if audio != "" {
		body["audio"] = audio
	} else if text := strings.TrimSpace(req.Prompt); text != "" {
		body["text"] = text
	} else {
		return "", fmt.Errorf("Vidu 数字人需要驱动音频或口播文本")
	}
	p.applyParams(body)

	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, p.submitURL(), bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Token "+p.authToken())
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("请求 Vidu 服务失败: %v", err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", viduHTTPError("提交数字人任务", resp.StatusCode, payload)
	}
	var task viduTaskResp
	if err := json.Unmarshal(payload, &task); err != nil {
		return "", fmt.Errorf("Vidu 返回无法解析: %s", truncateRunes(string(payload), 200))
	}
	taskID := strings.TrimSpace(task.TaskID)
	if taskID == "" {
		taskID = strings.TrimSpace(task.ID)
	}
	if taskID == "" {
		if msg := viduErrText(task.ErrCode, task.ErrMsg); msg != "" {
			return "", fmt.Errorf("Vidu 数字人任务提交失败：%s", msg)
		}
		return "", fmt.Errorf("Vidu 数字人任务提交失败：未返回 task_id")
	}
	if strings.EqualFold(strings.TrimSpace(task.State), "failed") {
		if msg := viduErrText(task.ErrCode, task.ErrMsg); msg != "" {
			return "", fmt.Errorf("Vidu 数字人任务提交失败：%s", msg)
		}
		return "", fmt.Errorf("Vidu 数字人任务提交失败，请检查素材后重试")
	}
	return taskID, nil
}

// PollDigitalHuman 按上游 task_id 查询 Vidu 数字人结果，用于服务中断后恢复任务。
func (p *vidu) PollDigitalHuman(ctx context.Context, taskID string) (*DigitalHumanResult, error) {
	return p.pollDigitalHuman(ctx, taskID, 0)
}

func (p *vidu) pollDigitalHuman(ctx context.Context, taskID string, fallbackDuration int) (*DigitalHumanResult, error) {
	deadline := time.Now().Add(20 * time.Minute)
	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("Vidu 数字人生成超时，请稍后在任务列表查看")
		}
		task, err := p.queryTask(ctx, taskID)
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(strings.TrimSpace(task.State)) {
		case "success", "succeeded", "completed":
			videoURL := ""
			seconds := task.Duration
			if len(task.Creations) > 0 {
				c := task.Creations[0]
				videoURL = strings.TrimSpace(c.URL)
				if videoURL == "" {
					videoURL = strings.TrimSpace(c.WatermarkedURL)
				}
				if c.Duration > 0 {
					seconds = c.Duration
				}
			}
			if videoURL == "" {
				return nil, fmt.Errorf("Vidu 任务已完成但未返回视频地址")
			}
			if seconds <= 0 {
				seconds = float64(fallbackDuration)
			}
			data, mime, err := downloadMediaBytes(ctx, videoURL)
			if err != nil {
				return nil, fmt.Errorf("下载 Vidu 数字人视频失败：%w", err)
			}
			return &DigitalHumanResult{Data: data, Mime: mime, Duration: seconds}, nil
		case "failed", "error", "canceled", "cancelled", "expired":
			if msg := viduErrText(task.ErrCode, task.ErrMsg); msg != "" {
				return nil, fmt.Errorf("Vidu 数字人生成失败：%s", msg)
			}
			return nil, fmt.Errorf("Vidu 数字人生成失败，请调整素材后重试")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(4 * time.Second):
		}
	}
}

func (p *vidu) queryTask(ctx context.Context, taskID string) (*viduTaskResp, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, p.queryURL(taskID), nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Token "+p.authToken())
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("查询 Vidu 任务失败: %v", err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, viduHTTPError("查询数字人任务", resp.StatusCode, payload)
	}
	var task viduTaskResp
	if err := json.Unmarshal(payload, &task); err != nil {
		return nil, fmt.Errorf("Vidu 查询结果无法解析: %s", truncateRunes(string(payload), 200))
	}
	return &task, nil
}

// viduTaskResp 兼容创建与查询接口的返回字段（创建返回 task_id，查询返回 id）。
type viduTaskResp struct {
	ID        string  `json:"id"`
	TaskID    string  `json:"task_id"`
	State     string  `json:"state"`
	Model     string  `json:"model"`
	Progress  any     `json:"progress"`
	ErrCode   string  `json:"err_code"`
	ErrMsg    string  `json:"err_msg"`
	Duration  float64 `json:"duration"`
	Creations []struct {
		ID             string  `json:"id"`
		URL            string  `json:"url"`
		CoverURL       string  `json:"cover_url"`
		WatermarkedURL string  `json:"watermarked_url"`
		Duration       float64 `json:"duration"`
	} `json:"creations"`
}

// viduMediaField 构造 image/audio 字段：公网地址原样透传，其余优先转存公网地址，
// 转存不可用时回退 data URI。
func viduMediaField(ctx context.Context, kind, rawURL string, data []byte, mime string, up MediaUploadFunc) (string, error) {
	if isHTTPMediaURL(rawURL) {
		return strings.TrimSpace(rawURL), nil
	}
	if len(data) == 0 && strings.TrimSpace(rawURL) != "" {
		decoded, decodedMime, err := decodeRefDataURL(rawURL)
		if err != nil {
			return "", fmt.Errorf("%s素材解析失败: %w", viduMediaLabel(kind), err)
		}
		data, mime = decoded, decodedMime
	}
	if len(data) == 0 {
		return "", nil
	}
	mime = strings.TrimSpace(strings.Split(mime, ";")[0])
	if mime == "" {
		if kind == "image" {
			mime = "image/png"
		} else {
			mime = "audio/mpeg"
		}
	}
	// 优先转存为公网地址（Vidu 明确支持 URL，且不受请求体大小限制），失败时回退 data URI。
	if up != nil {
		if pub, err := up(ctx, kind, data, mime); err == nil && isHTTPMediaURL(pub) {
			return strings.TrimSpace(pub), nil
		}
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func viduMediaLabel(kind string) string {
	switch kind {
	case "image":
		return "形象图片"
	case "audio":
		return "驱动音频"
	}
	return "素材"
}

func viduHTTPError(action string, status int, payload []byte) error {
	detail := ""
	var obj struct {
		ErrCode string `json:"err_code"`
		ErrMsg  string `json:"err_msg"`
		Code    any    `json:"code"`
		Message string `json:"message"`
		Msg     string `json:"msg"`
		Detail  string `json:"detail"`
	}
	if err := json.Unmarshal(payload, &obj); err == nil {
		code := obj.ErrCode
		if code == "" && obj.Code != nil {
			code = strings.TrimSpace(fmt.Sprint(obj.Code))
		}
		msg := strings.TrimSpace(obj.ErrMsg)
		if msg == "" {
			msg = strings.TrimSpace(obj.Message)
		}
		if msg == "" {
			msg = strings.TrimSpace(obj.Msg)
		}
		if msg == "" {
			msg = strings.TrimSpace(obj.Detail)
		}
		detail = viduErrText(code, msg)
	}
	if detail == "" {
		detail = truncateRunes(strings.TrimSpace(string(payload)), 240)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return fmt.Errorf("Vidu 接口鉴权失败（HTTP %d）：请检查开放平台 API Key 与国内/海外环境是否匹配", status)
	}
	if detail == "" {
		return fmt.Errorf("Vidu %s失败（HTTP %d）", action, status)
	}
	return fmt.Errorf("Vidu %s失败（HTTP %d）：%s", action, status, detail)
}

func viduErrText(code, msg string) string {
	code = strings.TrimSpace(code)
	msg = strings.TrimSpace(msg)
	switch {
	case code != "" && msg != "":
		return msg + "（" + code + "）"
	case msg != "":
		return msg
	case code != "":
		return code
	}
	return ""
}
