package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// openAIVideo OpenAI 兼容视频接口（/videos 创建、/videos/{id} 查询、/videos/{id}/content 取文件）。
// 三方中转（如 a6api）普遍按这套协议实现视频生成，字段兼容 duration/width/height 写法。
type openAIVideo struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
	// strictOpenAI 为 true 时按官方 Sora 字段（seconds + size）提交，聚合站按 new-api 字段提交。
	strictOpenAI bool
	// jsonBody 为 true 时按聚合站的 JSON 协议提交（images / reference_videos /
	// reference_audios + metadata），部分中转站只接受 JSON，multipart 会被判为格式不完整。
	jsonBody bool
}

func (m *openAIVideo) Name() string { return "openai-video" }

func (m *openAIVideo) apiBase() string {
	base := strings.TrimSpace(paramText(m.params, "base_url"))
	if base == "" {
		base = strings.TrimSpace(m.baseURL)
	}
	if base == "" {
		return "https://api.openai.com/v1"
	}
	base = strings.TrimRight(base, "/")
	lower := strings.ToLower(base)
	if strings.HasSuffix(lower, "/v1") || strings.HasSuffix(lower, "/v4") {
		return base
	}
	return base + "/v1"
}

func (m *openAIVideo) createURL() string {
	if ep := strings.TrimSpace(m.endpoint); strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
		return ep
	}
	return m.apiBase() + "/videos"
}

func (m *openAIVideo) queryURL(taskID string) string {
	return m.apiBase() + "/videos/" + url.PathEscape(taskID)
}

func (m *openAIVideo) contentURL(taskID string) string {
	return m.apiBase() + "/videos/" + url.PathEscape(taskID) + "/content"
}

func (m *openAIVideo) GenerateVideo(ctx context.Context, req VideoRequest) (*VideoResult, error) {
	return m.GenerateVideoWithJob(ctx, req, nil)
}

func (m *openAIVideo) GenerateVideoWithJob(ctx context.Context, req VideoRequest, onJob func(string)) (*VideoResult, error) {
	taskID, err := m.SubmitVideo(ctx, req)
	if err != nil {
		return nil, err
	}
	if onJob != nil {
		onJob(taskID)
	}
	return m.PollVideoTask(ctx, taskID, req.Duration)
}

// SubmitVideo 以 multipart 提交视频任务：图片作为参考首帧，音视频参考按聚合站扩展字段附带。
func (m *openAIVideo) SubmitVideo(ctx context.Context, req VideoRequest) (string, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return "", fmt.Errorf("视频提示词不能为空")
	}
	if m.strictOpenAI && (len(req.RefVideos) > 0 || len(req.RefAudios) > 0) {
		return "", fmt.Errorf("OpenAI Sora 不支持参考视频与参考音频，请改用支持全模态参考的视频模型")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		return "", fmt.Errorf("视频模型不能为空")
	}

	if m.jsonBody {
		return m.submitJSON(ctx, req, model, prompt)
	}

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	writeField := func(key, value string) error {
		if strings.TrimSpace(value) == "" {
			return nil
		}
		return writer.WriteField(key, value)
	}
	if err := writeField("model", model); err != nil {
		return "", err
	}
	if err := writeField("prompt", prompt); err != nil {
		return "", err
	}
	width, height := mediaSizeWH(req.Size)
	if m.strictOpenAI {
		if err := writeField("seconds", strconv.Itoa(openAIVideoSeconds(req.Duration))); err != nil {
			return "", err
		}
		if err := writeField("size", openAIVideoSize(width, height)); err != nil {
			return "", err
		}
	} else {
		if err := writeField("duration", strconv.Itoa(req.Duration)); err != nil {
			return "", err
		}
		if err := writeField("width", strconv.Itoa(width)); err != nil {
			return "", err
		}
		if err := writeField("height", strconv.Itoa(height)); err != nil {
			return "", err
		}
		if err := writeField("fps", "30"); err != nil {
			return "", err
		}
		if err := writeField("n", "1"); err != nil {
			return "", err
		}
		if err := writeField("response_format", "url"); err != nil {
			return "", err
		}
	}
	if len(req.RefImages) > 0 {
		// 图片允许 Base64 内联，聚合站普遍支持；视频与音频必须是公网地址。
		imageURL, err := vendorMediaURL(ctx, "image", req.RefImages[0], req.Upload, true)
		if err != nil {
			return "", err
		}
		if err := writeField("image", imageURL); err != nil {
			return "", err
		}
	}
	// 聚合站的扩展参考素材：不支持的实现会忽略未知表单字段。
	if !m.strictOpenAI {
		for _, raw := range req.RefVideos {
			mediaURL, err := vendorMediaURL(ctx, "video", raw, req.Upload, false)
			if err != nil {
				return "", err
			}
			if mediaURL == "" {
				continue
			}
			if err := writer.WriteField("video_urls", mediaURL); err != nil {
				return "", err
			}
		}
		for _, raw := range req.RefAudios {
			mediaURL, err := vendorMediaURL(ctx, "audio", raw, req.Upload, false)
			if err != nil {
				return "", err
			}
			if mediaURL == "" {
				continue
			}
			if err := writer.WriteField("audio_urls", mediaURL); err != nil {
				return "", err
			}
		}
	}
	if err := writer.Close(); err != nil {
		return "", err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, m.createURL(), &buf)
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	if m.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+m.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("视频任务提交失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	return parseOpenAIVideoCreate(resp.StatusCode, raw)
}

// submitJSON 按聚合站文档的 JSON 协议提交视频任务：POST /v1/videos，
// body 只包含 model/prompt/duration/size/images/reference_videos 等已声明字段；
// 参考音频、fps、n、response_format 等字段不被支持，提交会被判为参数不正确。
func (m *openAIVideo) submitJSON(ctx context.Context, req VideoRequest, model, prompt string) (string, error) {
	body := map[string]any{"model": model, "prompt": prompt}
	if req.Duration > 0 {
		body["duration"] = openAIVideoJSONSeconds(model, req.Duration)
	}
	// 聚合站 size 只认像素尺寸（如 1280x720、720x1280），"9:16/720p" 会被判为无法识别视频规格。
	normalizedSize := normalizeOpenAIVideoSize(req.Size, model)
	if normalizedSize != "" {
		body["size"] = normalizedSize
	}
	images := make([]string, 0, len(req.RefImages))
	for _, raw := range req.RefImages {
		// 图片允许 Base64 内联，聚合站文档声明支持 URL 与 Base64。
		url, err := vendorMediaURL(ctx, "image", raw, req.Upload, true)
		if err != nil {
			return "", err
		}
		if url != "" {
			images = append(images, url)
		}
	}
	if len(images) > 0 {
		body["images"] = images
	}
	videos := make([]string, 0, len(req.RefVideos))
	for _, raw := range req.RefVideos {
		url, err := vendorMediaURL(ctx, "video", raw, req.Upload, false)
		if err != nil {
			return "", err
		}
		if url != "" {
			videos = append(videos, url)
		}
	}
	if len(videos) > 0 {
		body["reference_videos"] = videos
	}
	// 厂商扩展参数（如 negative_prompt、resolution）统一放进 metadata。
	metadata := map[string]any{}
	for k, v := range m.params {
		switch k {
		case "base_url", "duration", "size":
			continue
		}
		metadata[k] = v
	}
	// Seedance 系列按文档把分辨率、画幅与声音开关放在 metadata；
	// 顶层 generate_audio 不是文档字段，部分网关会直接判为声音参数无法识别。
	if isSeedanceModel(model) {
		if _, ok := metadata["resolution"]; !ok {
			metadata["resolution"] = videoResolutionOfSize(normalizedSize, model)
		}
		if _, ok := metadata["ratio"]; !ok {
			metadata["ratio"] = arkRatio(normalizedSize, m.params)
		}
		if _, ok := metadata["generate_audio"]; !ok {
			metadata["generate_audio"] = true
		}
		if _, ok := metadata["watermark"]; !ok {
			metadata["watermark"] = false
		}
	}
	if len(metadata) > 0 {
		body["metadata"] = metadata
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, m.createURL(), bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if m.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+m.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("视频任务提交失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	return parseOpenAIVideoCreate(resp.StatusCode, raw)
}

// parseOpenAIVideoCreate 解析创建任务响应，返回任务 ID（id 优先，兼容 task_id）。
func parseOpenAIVideoCreate(status int, raw []byte) (string, error) {
	var out struct {
		ID     string `json:"id"`
		TaskID string `json:"task_id"`
		Error  struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("视频任务提交失败: 响应解析错误 %w", err)
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("视频任务提交失败: %s", openAIVideoFailText(out.Error.Message, out.Message, status, raw))
	}
	taskID := strings.TrimSpace(out.ID)
	if taskID == "" {
		taskID = strings.TrimSpace(out.TaskID)
	}
	if taskID == "" {
		return "", fmt.Errorf("视频任务提交失败: %s", openAIVideoFailText(out.Error.Message, out.Message, status, raw))
	}
	return taskID, nil
}

// openAIVideoJSONSeconds 聚合站的时长上限因模型而异，Seedance 系列只支持 2~12 秒。
func openAIVideoJSONSeconds(model string, seconds int) int {
	if strings.Contains(strings.ToLower(model), "seedance") {
		if seconds < 2 {
			return 2
		}
		if seconds > 12 {
			return 12
		}
	}
	return seconds

}

// PollVideoTask 轮询任务状态，完成后优先取结果地址，缺失时按 /content 下载文件。
func (m *openAIVideo) PollVideoTask(ctx context.Context, jobID string, duration int) (*VideoResult, error) {
	deadline := time.Now().Add(30 * time.Minute)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("视频生成超时，请稍后在资产列表查看结果")
		}
		task, err := m.queryTask(ctx, jobID)
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(strings.TrimSpace(task.Status)) {
		case "completed", "succeeded", "success", "done":
			data, mime, err := m.fetchVideo(ctx, jobID, task.videoURL())
			if err != nil {
				return nil, err
			}
			out := duration
			if out <= 0 {
				out = 5
			}
			return &VideoResult{Data: data, Mime: mime, Duration: out}, nil
		case "failed", "cancelled", "canceled", "expired", "error":
			return nil, fmt.Errorf("视频生成失败: %s", openAIVideoFailText(task.Error.Message, task.Message, 0, nil))
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

type openAIVideoTask struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	URL    string `json:"url"`
	Output string `json:"output"`
	Error  struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
	Message  string         `json:"message"`
	Metadata map[string]any `json:"metadata"`
}

// videoURL 兼容各中转站把结果放在 url / output / metadata.url 的写法。
func (t *openAIVideoTask) videoURL() string {
	if v := strings.TrimSpace(t.URL); v != "" {
		return v
	}
	if v := strings.TrimSpace(t.Output); v != "" {
		return v
	}
	for _, key := range []string{"url", "video_url", "download_url"} {
		if raw, ok := t.Metadata[key]; ok {
			if v := strings.TrimSpace(fmt.Sprint(raw)); v != "" {
				return v
			}
		}
	}
	return ""
}

func (m *openAIVideo) queryTask(ctx context.Context, taskID string) (*openAIVideoTask, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.queryURL(taskID), nil)
	if err != nil {
		return nil, err
	}
	if m.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("查询视频任务失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var out openAIVideoTask
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("查询视频任务失败: 响应解析错误 %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("查询视频任务失败: %s", openAIVideoFailText(out.Error.Message, out.Message, resp.StatusCode, raw))
	}
	if strings.TrimSpace(out.Status) == "" {
		return nil, fmt.Errorf("查询视频任务失败: 响应缺少任务状态")
	}
	return &out, nil
}

// fetchVideo 优先下载结果地址；没有地址时按 OpenAI 协议取 /videos/{id}/content。
func (m *openAIVideo) fetchVideo(ctx context.Context, taskID, videoURL string) ([]byte, string, error) {
	if isHTTPMediaURL(videoURL) {
		return downloadMediaBytes(ctx, videoURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.contentURL(taskID), nil)
	if err != nil {
		return nil, "", err
	}
	if m.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("下载视频失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("下载视频失败: HTTP %d", resp.StatusCode)
	}
	mime := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if strings.HasPrefix(mime, "application/json") {
		var payload struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil || !isHTTPMediaURL(payload.URL) {
			return nil, "", fmt.Errorf("下载视频失败: 上游未返回视频内容")
		}
		return downloadMediaBytes(ctx, payload.URL)
	}
	if len(raw) == 0 {
		return nil, "", fmt.Errorf("下载视频失败: 上游返回内容为空")
	}
	if !strings.HasPrefix(mime, "video/") {
		mime = "video/mp4"
	}
	return raw, mime, nil
}

// openAIVideoSize 官方 Sora 的尺寸档位。
func openAIVideoSize(width, height int) string {
	if width > 0 && height > 0 && height > width {
		return "720x1280"
	}
	return "1280x720"
}

// openAIVideoSeconds 官方 Sora 只支持 4 / 8 / 12 秒。
func openAIVideoSeconds(seconds int) int {
	switch {
	case seconds <= 4:
		return 4
	case seconds <= 8:
		return 8
	default:
		return 12
	}
}

// mediaSizeWH 解析尺寸串，无法解析时回退 1280x720。
func mediaSizeWH(size string) (int, int) {
	if w, h, ok := parseVideoSize(size); ok {
		return w, h
	}
	return 1280, 720
}

// normalizeOpenAIVideoSize 把各种尺寸写法统一为聚合站可识别的像素尺寸：
// 支持 1280x720、1280*720，以及旧前端传来的 9:16/720p 这类「画幅/清晰度」写法。
func normalizeOpenAIVideoSize(size, model string) string {
	raw := strings.TrimSpace(size)
	if raw == "" {
		return ""
	}
	w, h, ok := parseVideoSize(raw)
	if !ok {
		w, h = 1280, 720
	}
	// Seedance Flash 只支持 480p/720p，1080p 会被上游判为分辨率非法。
	if isSeedanceFlash(model) {
		short := w
		if h < short {
			short = h
		}
		if short > 720 {
			w = evenSize((w*720 + short/2) / short)
			h = evenSize((h*720 + short/2) / short)
		}
	}
	return fmt.Sprintf("%dx%d", evenSize(w), evenSize(h))
}

// isSeedanceModel 判断是否为 Seedance 系列视频模型。
func isSeedanceModel(model string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(model)), "seedance")
}

// videoResolutionOfSize 按短边换算清晰度档位，竖屏 720x1280 仍为 720p。
func videoResolutionOfSize(size, model string) string {
	w, h, ok := parseVideoSize(size)
	if !ok {
		return "720p"
	}
	short := w
	if h < short {
		short = h
	}
	res := "480p"
	switch {
	case short >= 1080:
		res = "1080p"
	case short >= 720:
		res = "720p"
	}
	if isSeedanceFlash(model) && res != "480p" && res != "720p" {
		return "720p"
	}
	return res
}

// parseVideoSize 解析像素尺寸、画幅（9:16）或「画幅/清晰度」（9:16/720p）为宽高。
func parseVideoSize(size string) (int, int, bool) {
	s := strings.ToLower(strings.TrimSpace(size))
	s = strings.ReplaceAll(s, "*", "x")
	s = strings.ReplaceAll(s, "×", "x")
	if s == "" {
		return 0, 0, false
	}
	if idx := strings.Index(s, "/"); idx > 0 {
		rw, rh, ok := parseAspectRatio(s[:idx])
		if !ok {
			return 0, 0, false
		}
		rest := strings.TrimSpace(s[idx+1:])
		if w, h, ok := parsePixelSize(rest); ok {
			return w, h, true
		}
		short := leadingInt(rest)
		if short <= 0 {
			return 0, 0, false
		}
		w, h := sizeFromRatio(rw, rh, short)
		return w, h, true
	}
	if w, h, ok := parsePixelSize(s); ok {
		return w, h, true
	}
	if rw, rh, ok := parseAspectRatio(s); ok {
		w, h := sizeFromRatio(rw, rh, 720)
		return w, h, true
	}
	if short := leadingInt(s); short > 0 {
		w, h := sizeFromRatio(16, 9, short)
		return w, h, true
	}
	return 0, 0, false
}

func parsePixelSize(s string) (int, int, bool) {
	parts := strings.Split(strings.TrimSpace(s), "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

func parseAspectRatio(s string) (int, int, bool) {
	parts := strings.FieldsFunc(strings.TrimSpace(s), func(r rune) bool {
		return r == ':' || r == '：'
	})
	if len(parts) != 2 {
		return 0, 0, false
	}
	w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

// leadingInt 取清晰度前缀数字：720p → 720，4k → 2160，2k → 1440。
func leadingInt(s string) int {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "4k") {
		return 2160
	}
	if strings.HasPrefix(s, "2k") {
		return 1440
	}
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

// sizeFromRatio 以短边像素为基准换算宽高。
func sizeFromRatio(rw, rh, short int) (int, int) {
	if rw >= rh {
		return evenSize((short*rw + rh/2) / rh), evenSize(short)
	}
	return evenSize(short), evenSize((short*rh + rw/2) / rw)
}

func evenSize(v int) int {
	if v < 2 {
		return 2
	}
	if v%2 != 0 {
		v++
	}
	return v
}

func openAIVideoFailText(errMessage, message string, status int, raw []byte) string {
	if msg := strings.TrimSpace(errMessage); msg != "" {
		return msg
	}
	if msg := strings.TrimSpace(message); msg != "" {
		return msg
	}
	if status > 0 && raw != nil {
		text := strings.TrimSpace(string(raw))
		if len(text) > 200 {
			text = text[:200]
		}
		if text != "" {
			return fmt.Sprintf("HTTP %d %s", status, text)
		}
		return fmt.Sprintf("HTTP %d", status)
	}
	return "未知错误"
}
