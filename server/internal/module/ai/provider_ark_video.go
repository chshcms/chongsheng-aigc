package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// arkVideo 火山方舟 Seedance 视频：/contents/generations/tasks 异步提交，按任务 ID 查询。
// 文档：https://ark.volcengine.com/region:cn-beijing/docs/create-video-generation-task-api
type arkVideo struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (m *arkVideo) Name() string { return "volcengine-ark-video" }

// apiBase 归一接口根地址：方舟控制台给的是 /api/v3，实例里可能只填域名。
func (m *arkVideo) apiBase() string {
	base := strings.TrimSpace(paramText(m.params, "base_url"))
	if base == "" {
		base = strings.TrimSpace(m.baseURL)
	}
	if base == "" {
		return "https://ark.cn-beijing.volces.com/api/v3"
	}
	base = strings.TrimRight(base, "/")
	lower := strings.ToLower(base)
	if strings.HasSuffix(lower, "/api") {
		return base + "/v3"
	}
	if !strings.Contains(lower, "/api/v3") {
		return base + "/api/v3"
	}
	return base
}

func (m *arkVideo) createURL() string {
	if ep := strings.TrimSpace(m.endpoint); strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
		return ep
	}
	return m.apiBase() + "/contents/generations/tasks"
}

func (m *arkVideo) queryURL(taskID string) string {
	return strings.TrimRight(m.createURL(), "/") + "/" + url.PathEscape(taskID)
}

func (m *arkVideo) GenerateVideo(ctx context.Context, req VideoRequest) (*VideoResult, error) {
	return m.GenerateVideoWithJob(ctx, req, nil)
}

// GenerateVideoWithJob 提交任务并回传 task_id，便于服务中断后恢复查询。
func (m *arkVideo) GenerateVideoWithJob(ctx context.Context, req VideoRequest, onJob func(string)) (*VideoResult, error) {
	taskID, err := m.SubmitVideo(ctx, req)
	if err != nil {
		return nil, err
	}
	if onJob != nil {
		onJob(taskID)
	}
	return m.PollVideoTask(ctx, taskID, req.Duration)
}

// SubmitVideo 创建视频任务：参考素材统一按 reference_* 角色提交，让模型沿用原片人物、运镜与音色。
func (m *arkVideo) SubmitVideo(ctx context.Context, req VideoRequest) (string, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return "", fmt.Errorf("视频提示词不能为空")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		return "", fmt.Errorf("视频模型不能为空")
	}
	content := []map[string]any{{"type": "text", "text": prompt}}
	imageCount := 0
	for _, raw := range req.RefImages {
		if imageCount >= 10 {
			break
		}
		mediaURL, err := arkMediaURL(ctx, "image", raw, req.Upload)
		if err != nil {
			return "", err
		}
		if mediaURL == "" {
			continue
		}
		content = append(content, map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": mediaURL},
			"role":      "reference_image",
		})
		imageCount++
	}
	for i, raw := range req.RefVideos {
		if i >= 3 {
			break
		}
		// 参考视频用于延续运镜、人物与说话人特征，必须由厂商可访问的地址提交。
		mediaURL, err := arkMediaURL(ctx, "video", raw, req.Upload)
		if err != nil {
			return "", err
		}
		if mediaURL == "" {
			continue
		}
		content = append(content, map[string]any{
			"type":      "video_url",
			"video_url": map[string]any{"url": mediaURL},
			"role":      "reference_video",
		})
	}
	for i, raw := range req.RefAudios {
		if i >= 3 {
			break
		}
		mediaURL, err := arkMediaURL(ctx, "audio", raw, req.Upload)
		if err != nil {
			// 参考音频只影响音色，失败不阻塞整条视频。
			continue
		}
		if mediaURL == "" {
			continue
		}
		content = append(content, map[string]any{
			"type":      "audio_url",
			"audio_url": map[string]any{"url": mediaURL},
			"role":      "reference_audio",
		})
	}

	body := map[string]any{
		"model":      model,
		"content":    content,
		"resolution": arkResolution(req.Size, m.params, model),
		"ratio":      arkRatio(req.Size, m.params),
		"duration":   arkDuration(req.Duration),
		"watermark":  false,
	}
	if v, ok := m.params["generate_audio"]; ok && v != nil {
		body["generate_audio"] = v
	}

	raw, status, err := m.postJSON(ctx, m.createURL(), body)
	if err != nil {
		return "", err
	}
	var out struct {
		ID    string `json:"id"`
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("方舟视频任务提交失败: 响应解析错误 %w", err)
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("方舟视频任务提交失败: %s", arkFailText(out.Error.Message, status, raw))
	}
	taskID := strings.TrimSpace(out.ID)
	if taskID == "" {
		return "", fmt.Errorf("方舟视频任务提交失败: %s", arkFailText(out.Error.Message, status, raw))
	}
	return taskID, nil
}

// PollVideoTask 轮询任务状态，成功后下载视频字节。
func (m *arkVideo) PollVideoTask(ctx context.Context, jobID string, duration int) (*VideoResult, error) {
	deadline := time.Now().Add(30 * time.Minute)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("方舟视频生成超时，请稍后在资产列表查看结果")
		}
		task, err := m.queryTask(ctx, jobID)
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(strings.TrimSpace(task.Status)) {
		case "succeeded", "success":
			videoURL := strings.TrimSpace(task.Content.VideoURL)
			if videoURL == "" {
				return nil, fmt.Errorf("方舟任务已完成但未返回视频地址")
			}
			data, mime, err := downloadMediaBytes(ctx, videoURL)
			if err != nil {
				return nil, err
			}
			out := duration
			if out <= 0 {
				out = arkDuration(duration)
			}
			return &VideoResult{Data: data, Mime: mime, Duration: out}, nil
		case "failed", "cancelled", "canceled", "expired":
			return nil, fmt.Errorf("方舟视频生成失败: %s", arkFailText(task.Error.Message, 0, nil))
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

type arkTaskData struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Content struct {
		VideoURL string `json:"video_url"`
	} `json:"content"`
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (m *arkVideo) queryTask(ctx context.Context, taskID string) (*arkTaskData, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.queryURL(taskID), nil)
	if err != nil {
		return nil, err
	}
	if m.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("查询方舟视频任务失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var out arkTaskData
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("查询方舟视频任务失败: 响应解析错误 %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("查询方舟视频任务失败: %s", arkFailText(out.Error.Message, resp.StatusCode, raw))
	}
	if strings.TrimSpace(out.Status) == "" {
		return nil, fmt.Errorf("查询方舟视频任务失败: 响应缺少任务状态")
	}
	return &out, nil
}

func (m *arkVideo) postJSON(ctx context.Context, endpoint string, body map[string]any) ([]byte, int, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if m.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("方舟视频任务提交失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return raw, resp.StatusCode, nil
}

// arkMediaURL 返回方舟可访问的素材地址：公网地址直接用，内联图片允许 data URL，音视频必须转存公网。
func arkMediaURL(ctx context.Context, kind, raw string, up MediaUploadFunc) (string, error) {
	return vendorMediaURL(ctx, kind, raw, up, kind == "image")
}

// vendorMediaURL 把内联素材转成厂商可访问的地址。
// allowData 为 true 时上传失败可退回 data URL（厂商支持内联图片），否则必须拿到公网地址。
func vendorMediaURL(ctx context.Context, kind, raw string, up MediaUploadFunc, allowData bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if isHTTPMediaURL(raw) {
		return raw, nil
	}
	if !strings.HasPrefix(strings.ToLower(raw), "data:") {
		return "", fmt.Errorf("%s素材地址无效", minimaxMediaKindLabel(kind))
	}
	if up == nil {
		if allowData {
			return raw, nil
		}
		return "", fmt.Errorf("参考%s需要上传为公网地址后提交，请配置可公网访问的存储", minimaxMediaKindLabel(kind))
	}
	data, mime, err := decodeRefDataURL(raw)
	if err != nil {
		return "", fmt.Errorf("%s素材解析失败: %w", minimaxMediaKindLabel(kind), err)
	}
	pub, err := up(ctx, kind, data, mime)
	if err != nil {
		if allowData {
			return raw, nil
		}
		return "", err
	}
	if !isHTTPMediaURL(pub) {
		if allowData {
			return raw, nil
		}
		return "", fmt.Errorf("参考%s上传后未获得公网地址，请配置站点存储的公网地址", minimaxMediaKindLabel(kind))
	}
	return pub, nil
}

// arkResolution 输出清晰度：模型参数优先，其次按目标高度归档。
// Seedance 2.5 Flash 只支持 480p/720p，传 1080p 会被上游判为参数非法，这里统一压到 720p。
func arkResolution(size string, params map[string]any, model string) string {
	res := ""
	if v := strings.ToLower(strings.TrimSpace(paramText(params, "resolution"))); v != "" {
		res = v
	} else {
		switch h := minimaxSizeHeight(size); {
		case h >= 1080:
			res = "1080p"
		case h >= 720:
			res = "720p"
		default:
			res = "480p"
		}
	}
	if isSeedanceFlash(model) && res != "480p" && res != "720p" {
		return "720p"
	}
	return res
}

// isSeedanceFlash 判断是否为只支持 480p/720p 的 Seedance Flash 系列模型。
func isSeedanceFlash(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return strings.Contains(m, "seedance") && strings.Contains(m, "flash")
}

// arkRatio 把画幅尺寸映射为方舟支持的比例。
func arkRatio(size string, params map[string]any) string {
	if v := strings.TrimSpace(paramText(params, "ratio")); v != "" {
		return v
	}
	switch r := mediaAspectRatio(size); {
	case r <= 0:
		return "16:9"
	case r > 1.5:
		return "16:9"
	case r > 1.15:
		return "4:3"
	case r > 0.87:
		return "1:1"
	case r > 0.65:
		return "3:4"
	default:
		return "9:16"
	}
}

// arkDuration 时长收敛到方舟允许区间 2~30 秒，默认 5 秒。
func arkDuration(seconds int) int {
	if seconds <= 0 {
		return 5
	}
	if seconds < 2 {
		return 2
	}
	if seconds > 30 {
		return 30
	}
	return seconds
}

// mediaAspectRatio 解析 "1280x720" / "1280*720" 这类尺寸的宽高比，解析失败返回 0。
func mediaAspectRatio(size string) float64 {
	s := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(size)), "*", "x")
	parts := strings.Split(s, "x")
	if len(parts) != 2 {
		return 0
	}
	w, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
	if w <= 0 || h <= 0 {
		return 0
	}
	return float64(w) / float64(h)
}

func arkFailText(message string, status int, raw []byte) string {
	text := "未知错误"
	if msg := strings.TrimSpace(message); msg != "" {
		text = msg
	} else if status > 0 && raw != nil {
		body := strings.TrimSpace(string(raw))
		if len(body) > 200 {
			body = body[:200]
		}
		if body != "" {
			text = fmt.Sprintf("HTTP %d %s", status, body)
		} else {
			text = fmt.Sprintf("HTTP %d", status)
		}
	}
	if strings.Contains(strings.ToLower(text), "real person") {
		text += "（方舟检测到参考图可能包含真实人物：请将口播人物参考图换成虚拟人物/卡通形象，或不上传人物参考图；如需使用真人形象，请在方舟控制台完成真人素材授权后使用已授权素材）"
	}
	return text
}
