package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// defaultRefVideoModel 参考生视频默认模型：万相 3.0 全能参考，支持图片/视频/音频素材。
const defaultRefVideoModel = "wan3.0-video"

// dashscopeVideo 阿里百炼万相视频：原生异步接口，提交任务后轮询结果。
// 万相 3.0 走 input.media（参考图片/视频/音频）；旧模型走 prompt + size。
type dashscopeVideo struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (d *dashscopeVideo) Name() string { return "dashscope-video" }

func (d *dashscopeVideo) nativeBase() string {
	base := strings.TrimRight(strings.TrimSpace(d.baseURL), "/")
	if base == "" {
		return "https://dashscope.aliyuncs.com"
	}
	if i := strings.Index(base, "/compatible-mode"); i >= 0 {
		base = base[:i]
	}
	return base
}

func (d *dashscopeVideo) nativeURL(defPath string) string {
	ep := strings.TrimSpace(d.endpoint)
	if ep == "" {
		return d.nativeBase() + defPath
	}
	if strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
		return ep
	}
	if !strings.HasPrefix(ep, "/") {
		ep = "/" + ep
	}
	return d.nativeBase() + ep
}

// isAllInOneVideo 判断是否参考生视频模型（使用 input.media 协议）。
// HappyWan 同样支持图片/视频/音频参考，走全能参考协议。
func isAllInOneVideo(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(m, "wan3") || strings.Contains(m, "-r2v") || strings.Contains(m, "happywan")
}

// videoMaxDuration 各模型支持的视频时长上限（秒），HappyWan 最长 45 秒，万相 3.0 为 30 秒。
func videoMaxDuration(model string) int {
	m := strings.ToLower(strings.TrimSpace(model))
	if strings.Contains(m, "happywan") {
		return 45
	}
	if strings.HasPrefix(m, "wan3") {
		return 30
	}
	return 15
}

// GenerateVideo 提交视频任务并轮询，成功后下载视频字节。
// 带参考素材时自动切换到万相 3.0 全能参考模型。
func (d *dashscopeVideo) GenerateVideo(ctx context.Context, req VideoRequest) (*VideoResult, error) {
	return d.generateVideo(ctx, req, nil)
}

// GenerateVideoWithJob 提交任务并通过 onJob 回传上游任务 ID，便于服务中断后恢复轮询。
func (d *dashscopeVideo) GenerateVideoWithJob(ctx context.Context, req VideoRequest, onJob func(string)) (*VideoResult, error) {
	return d.generateVideo(ctx, req, onJob)
}

// PollVideoTask 按上游任务 ID 查询结果，用于任务恢复。
func (d *dashscopeVideo) PollVideoTask(ctx context.Context, jobID string, duration int) (*VideoResult, error) {
	return d.pollVideo(ctx, jobID, duration)
}

func (d *dashscopeVideo) generateVideo(ctx context.Context, req VideoRequest, onJob func(string)) (*VideoResult, error) {
	model := strings.TrimSpace(req.Model)
	hasRefs := len(req.RefImages) > 0 || len(req.RefVideos) > 0 || len(req.RefAudios) > 0
	if hasRefs && !isAllInOneVideo(model) {
		model = defaultRefVideoModel
	}
	if isAllInOneVideo(model) {
		return d.generateAllInOne(ctx, model, req, onJob)
	}
	return d.generateLegacy(ctx, model, req, onJob)
}

// dashscopeVideoSizes 万相视频接口允许的尺寸档位。
var dashscopeVideoSizes = [][2]int{
	{1280, 720}, {960, 960}, {720, 1280}, {1088, 832}, {832, 1088}, {832, 480}, {624, 624}, {480, 832},
}

// normalizeVideoSize 把任意宽高的尺寸归一为接口允许的档位，优先保持宽高比最接近。
func normalizeVideoSize(size string) string {
	s := strings.ToLower(strings.TrimSpace(size))
	s = strings.ReplaceAll(s, "x", "*")
	parts := strings.Split(s, "*")
	w, h := 0, 0
	if len(parts) == 2 {
		w, _ = strconv.Atoi(strings.TrimSpace(parts[0]))
		h, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
	}
	if w <= 0 || h <= 0 {
		return "1280*720"
	}
	for _, item := range dashscopeVideoSizes {
		if item[0] == w && item[1] == h {
			return fmt.Sprintf("%d*%d", w, h)
		}
	}
	target := float64(w) / float64(h)
	best := dashscopeVideoSizes[0]
	bestDiff := math.MaxFloat64
	for _, item := range dashscopeVideoSizes {
		diff := math.Abs(float64(item[0])/float64(item[1]) - target)
		if diff < bestDiff {
			best, bestDiff = item, diff
		}
	}
	return fmt.Sprintf("%d*%d", best[0], best[1])
}

// generateLegacy 旧版万相文生视频：input.prompt + parameters.size。
func (d *dashscopeVideo) generateLegacy(ctx context.Context, model string, req VideoRequest, onJob func(string)) (*VideoResult, error) {
	size := normalizeVideoSize(req.Size)
	duration := req.Duration
	if duration <= 0 {
		duration = 5
	}
	params := map[string]any{"size": size, "duration": duration}
	for k, v := range d.params {
		if _, exists := params[k]; !exists {
			params[k] = v
		}
	}
	body := map[string]any{
		"model":      model,
		"input":      map[string]any{"prompt": req.Prompt},
		"parameters": params,
	}
	return d.submitAndPoll(ctx, body, duration, false, onJob)
}

// generateAllInOne 万相 3.0：参考图片/视频/音频通过 input.media 传入。
func (d *dashscopeVideo) generateAllInOne(ctx context.Context, model string, req VideoRequest, onJob func(string)) (*VideoResult, error) {
	media := make([]any, 0, len(req.RefImages)+len(req.RefVideos)+len(req.RefAudios))
	for _, raw := range req.RefImages {
		if u := strings.TrimSpace(raw); u != "" {
			media = append(media, map[string]any{"type": "reference_image", "url": u})
		}
	}
	for i, raw := range req.RefVideos {
		u, err := d.resolveMediaRef(ctx, model, raw, "video", i)
		if err != nil {
			return nil, err
		}
		if u != "" {
			media = append(media, map[string]any{"type": "reference_video", "url": u})
		}
	}
	for i, raw := range req.RefAudios {
		u, err := d.resolveMediaRef(ctx, model, raw, "audio", i)
		if err != nil {
			return nil, err
		}
		if u != "" {
			media = append(media, map[string]any{"type": "reference_audio", "url": u})
		}
	}
	duration := req.Duration
	if duration <= 0 {
		duration = 5
	}
	if duration < 2 {
		duration = 2
	}
	if max := videoMaxDuration(model); duration > max {
		duration = max
	}
	resolution, ratio := videoResolutionAndRatio(req.Size)
	params := map[string]any{"resolution": resolution, "ratio": ratio, "duration": duration}
	// 音频开关：万相 3.0 与 HappyWan 均支持有声视频。
	lowerModel := strings.ToLower(strings.TrimSpace(model))
	if strings.HasPrefix(lowerModel, "wan3") || strings.Contains(lowerModel, "happywan") {
		params["audio"] = true
	}
	for k, v := range d.params {
		if k == "size" {
			continue
		}
		if _, exists := params[k]; !exists {
			params[k] = v
		}
	}
	input := map[string]any{"prompt": req.Prompt}
	if len(media) > 0 {
		input["media"] = media
	}
	body := map[string]any{"model": model, "input": input, "parameters": params}
	return d.submitAndPoll(ctx, body, duration, len(media) > 0, onJob)
}

// videoResolutionAndRatio 把 1280x720 之类的尺寸换算为万相 3.0 的分辨率档位与比例。
func videoResolutionAndRatio(size string) (string, string) {
	s := strings.ToLower(strings.TrimSpace(size))
	s = strings.ReplaceAll(s, "*", "x")
	s = strings.ReplaceAll(s, " ", "")
	parts := strings.Split(s, "x")
	if len(parts) != 2 {
		return "720P", "adaptive"
	}
	w, errW := strconv.Atoi(parts[0])
	h, errH := strconv.Atoi(parts[1])
	if errW != nil || errH != nil || w <= 0 || h <= 0 {
		return "720P", "adaptive"
	}
	longest := w
	if h > longest {
		longest = h
	}
	resolution := "480P"
	if longest >= 3840 {
		resolution = "4K"
	} else if longest >= 1920 {
		resolution = "1080P"
	} else if longest >= 1280 {
		resolution = "720P"
	}
	value := float64(w) / float64(h)
	ratios := []struct {
		name  string
		value float64
	}{
		{"16:9", 16.0 / 9}, {"9:16", 9.0 / 16}, {"1:1", 1},
		{"4:3", 4.0 / 3}, {"3:4", 3.0 / 4}, {"21:9", 21.0 / 9},
	}
	for _, item := range ratios {
		if math.Abs(value-item.value) < 0.02 {
			return resolution, item.name
		}
	}
	return resolution, "adaptive"
}

// resolveMediaRef 参考视频/音频：公网地址直接使用，data URL 先上传到百炼临时存储换取 oss:// 地址。
func (d *dashscopeVideo) resolveMediaRef(ctx context.Context, model, raw, kind string, index int) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !strings.HasPrefix(raw, "data:") {
		return raw, nil
	}
	data, mime, err := decodeRefDataURL(raw)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("ref-%s-%d-%d%s", kind, time.Now().UnixNano(), index, refFileExt(kind, mime))
	return d.uploadTempFile(ctx, model, name, data)
}

// decodeRefDataURL 解析 data URL，返回字节与 MIME。
func decodeRefDataURL(raw string) ([]byte, string, error) {
	comma := strings.Index(raw, ",")
	if comma < 0 {
		return nil, "", fmt.Errorf("参考素材格式不正确")
	}
	header := raw[len("data:"):comma]
	mime := "application/octet-stream"
	if i := strings.Index(header, ";"); i >= 0 {
		mime = strings.TrimSpace(header[:i])
	}
	payload := raw[comma+1:]
	var data []byte
	var err error
	if strings.Contains(header, "base64") {
		data, err = base64.StdEncoding.DecodeString(payload)
		if err != nil {
			data, err = base64.RawStdEncoding.DecodeString(payload)
		}
	} else {
		data = []byte(payload)
	}
	if err != nil {
		return nil, "", fmt.Errorf("参考素材解析失败")
	}
	return data, mime, nil
}

// refFileExt 按 MIME 推断参考素材扩展名，百炼按扩展名校验格式。
func refFileExt(kind, mime string) string {
	m := strings.ToLower(mime)
	switch {
	case strings.Contains(m, "mp4"):
		return ".mp4"
	case strings.Contains(m, "quicktime"):
		return ".mov"
	case strings.Contains(m, "mpeg"), strings.Contains(m, "mp3"):
		return ".mp3"
	case strings.Contains(m, "wav"):
		return ".wav"
	case strings.Contains(m, "png"):
		return ".png"
	case strings.Contains(m, "jpeg"), strings.Contains(m, "jpg"):
		return ".jpg"
	}
	if kind == "video" {
		return ".mp4"
	}
	if kind == "audio" {
		return ".mp3"
	}
	return ".png"
}

// uploadTempFile 调百炼上传凭证接口并直传 OSS，返回有效期为 48 小时的 oss:// 临时地址。
func (d *dashscopeVideo) uploadTempFile(ctx context.Context, model, filename string, data []byte) (string, error) {
	policyURL := d.nativeBase() + "/api/v1/uploads?action=getPolicy&model=" + url.QueryEscape(model)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, policyURL, nil)
	if err != nil {
		return "", err
	}
	if d.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+d.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("获取上传凭证失败 %d: %s", resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	var policy struct {
		Data struct {
			Policy              string `json:"policy"`
			Signature           string `json:"signature"`
			UploadDir           string `json:"upload_dir"`
			UploadHost          string `json:"upload_host"`
			OSSAccessKeyID      string `json:"oss_access_key_id"`
			XOSSObjectACL       string `json:"x_oss_object_acl"`
			XOSSForbidOverwrite string `json:"x_oss_forbid_overwrite"`
		} `json:"data"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(payload, &policy); err != nil {
		return "", err
	}
	if policy.Data.UploadHost == "" {
		if policy.Message != "" {
			return "", fmt.Errorf("获取上传凭证失败: %s", policy.Message)
		}
		return "", fmt.Errorf("获取上传凭证失败")
	}

	key := strings.TrimRight(policy.Data.UploadDir, "/") + "/" + filename
	buf := &bytes.Buffer{}
	writer := multipart.NewWriter(buf)
	fields := [][2]string{
		{"OSSAccessKeyId", policy.Data.OSSAccessKeyID},
		{"Signature", policy.Data.Signature},
		{"policy", policy.Data.Policy},
		{"x-oss-object-acl", policy.Data.XOSSObjectACL},
		{"x-oss-forbid-overwrite", policy.Data.XOSSForbidOverwrite},
		{"key", key},
		{"success_action_status", "200"},
	}
	for _, field := range fields {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			return "", err
		}
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	uploadReq, err := http.NewRequestWithContext(ctx, http.MethodPost, policy.Data.UploadHost, buf)
	if err != nil {
		return "", err
	}
	uploadReq.Header.Set("Content-Type", writer.FormDataContentType())
	uploadResp, err := httpClient.Do(uploadReq)
	if err != nil {
		return "", err
	}
	uploadPayload, _ := io.ReadAll(io.LimitReader(uploadResp.Body, 4096))
	uploadResp.Body.Close()
	if uploadResp.StatusCode < 200 || uploadResp.StatusCode >= 300 {
		return "", fmt.Errorf("上传参考素材失败 %d: %s", uploadResp.StatusCode, strings.TrimSpace(string(uploadPayload)))
	}
	return "oss://" + key, nil
}

// submitAndPoll 提交异步视频任务并轮询结果。
// usedOSS 为 true 时携带 X-DashScope-OssResourceResolve 允许解析 oss:// 临时地址。
func (d *dashscopeVideo) submitAndPoll(ctx context.Context, submitBody map[string]any, duration int, usedOSS bool, onJob func(string)) (*VideoResult, error) {
	rawSubmit, err := json.Marshal(submitBody)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, d.nativeURL("/api/v1/services/aigc/video-generation/video-synthesis"), bytes.NewReader(rawSubmit))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-DashScope-Async", "enable")
	if usedOSS {
		httpReq.Header.Set("X-DashScope-OssResourceResolve", "enable")
	}
	if d.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+d.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("上游返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	var submitted struct {
		Output struct {
			TaskID string `json:"task_id"`
		} `json:"output"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(payload, &submitted); err != nil {
		return nil, err
	}
	if submitted.Output.TaskID == "" {
		if submitted.Message != "" {
			return nil, fmt.Errorf("万相视频生成失败: %s", submitted.Message)
		}
		return nil, fmt.Errorf("万相视频未返回任务 ID")
	}

	if onJob != nil {
		onJob(submitted.Output.TaskID)
	}
	return d.pollVideo(ctx, submitted.Output.TaskID, duration)
}

// pollVideo 轮询上游视频任务，完成后下载视频字节。
func (d *dashscopeVideo) pollVideo(ctx context.Context, taskID string, duration int) (*VideoResult, error) {
	deadline := time.Now().Add(8 * time.Minute)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("万相视频生成超时，请稍后在资产列表查看结果")
		}
		queryURL := d.nativeBase() + "/api/v1/tasks/" + taskID
		queryReq, err := http.NewRequestWithContext(ctx, http.MethodGet, queryURL, nil)
		if err != nil {
			return nil, err
		}
		if d.apiKey != "" {
			queryReq.Header.Set("Authorization", "Bearer "+d.apiKey)
		}
		queryResp, err := httpClient.Do(queryReq)
		if err != nil {
			return nil, err
		}
		queryPayload, err := io.ReadAll(io.LimitReader(queryResp.Body, 1<<20))
		queryResp.Body.Close()
		if err != nil {
			return nil, err
		}
		if queryResp.StatusCode < 200 || queryResp.StatusCode >= 300 {
			return nil, fmt.Errorf("上游返回 %d: %s", queryResp.StatusCode, strings.TrimSpace(string(queryPayload)))
		}
		var queried struct {
			Output struct {
				TaskStatus string `json:"task_status"`
				Message    string `json:"message"`
				VideoURL   string `json:"video_url"`
			} `json:"output"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(queryPayload, &queried); err != nil {
			return nil, err
		}
		switch strings.ToUpper(queried.Output.TaskStatus) {
		case "SUCCEEDED":
			if queried.Output.VideoURL == "" {
				return nil, fmt.Errorf("万相视频未返回视频地址")
			}
			data, mime, err := downloadVideo(ctx, queried.Output.VideoURL)
			if err != nil {
				return nil, err
			}
			return &VideoResult{Data: data, Mime: mime, Duration: duration}, nil
		case "FAILED", "CANCELED", "UNKNOWN":
			msg := queried.Output.Message
			if msg == "" {
				msg = queried.Message
			}
			if msg == "" {
				msg = "任务状态 " + queried.Output.TaskStatus
			}
			return nil, fmt.Errorf("万相视频生成失败: %s", msg)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// downloadVideo 下载厂商返回的视频地址，限制 200MB。
func downloadVideo(ctx context.Context, url string) ([]byte, string, error) {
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
		return nil, "", fmt.Errorf("下载生成视频失败: 上游返回 %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 200<<20))
	if err != nil {
		return nil, "", err
	}
	mime := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if mime == "" {
		mime = "video/mp4"
	}
	if i := strings.Index(mime, ";"); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	return data, mime, nil
}
