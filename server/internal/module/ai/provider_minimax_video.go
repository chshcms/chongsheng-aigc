package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// minimaxVideo MiniMax 海螺视频（H3 系列）：v2 异步接口，提交后用 task_id 轮询。
// 文档：https://platform.minimax.cn/docs/guides/video-generation
type minimaxVideo struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (m *minimaxVideo) Name() string { return "minimax-video" }

// apiBase 归一接口根地址：模型参数 base_url 优先，其次去掉配置里的 /v1、/v2 版本后缀。
// 旧目录默认是国际站 api.minimax.chat，国内账号不可用，统一走国内开放平台。
func (m *minimaxVideo) apiBase() string {
	base := strings.TrimSpace(paramText(m.params, "base_url"))
	if base == "" {
		base = strings.TrimSpace(m.baseURL)
	}
	if base == "" {
		return "https://api.minimax.cn"
	}
	base = strings.TrimRight(base, "/")
	lower := strings.ToLower(base)
	for _, suffix := range []string{"/v1", "/v2"} {
		if strings.HasSuffix(lower, suffix) {
			base = base[:len(base)-len(suffix)]
			break
		}
	}
	lower = strings.ToLower(base)
	if strings.Contains(lower, "api.minimax.chat") || strings.Contains(lower, "api.minimax.io") {
		return "https://api.minimax.cn"
	}
	return base
}

func (m *minimaxVideo) createURL() string {
	if ep := strings.TrimSpace(m.endpoint); strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
		return ep
	}
	return m.apiBase() + "/v2/video_generation"
}

func (m *minimaxVideo) queryURL(taskID string) string {
	return m.apiBase() + "/v2/query/video_generation/" + url.PathEscape(taskID)
}

// GenerateVideo 提交任务并轮询结果。
func (m *minimaxVideo) GenerateVideo(ctx context.Context, req VideoRequest) (*VideoResult, error) {
	return m.GenerateVideoWithJob(ctx, req, nil)
}

// GenerateVideoWithJob 提交任务并通过 onJob 回传 task_id，便于服务中断后恢复轮询。
func (m *minimaxVideo) GenerateVideoWithJob(ctx context.Context, req VideoRequest, onJob func(string)) (*VideoResult, error) {
	taskID, err := m.SubmitVideo(ctx, req)
	if err != nil {
		return nil, err
	}
	if onJob != nil {
		onJob(taskID)
	}
	return m.PollVideoTask(ctx, taskID, req.Duration)
}

// SubmitVideo 创建视频任务，返回 task_id。
// 素材全部按多模态参考（reference_*）提交；只有单张图片时退化为首帧图生视频。
func (m *minimaxVideo) SubmitVideo(ctx context.Context, req VideoRequest) (string, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return "", fmt.Errorf("视频提示词不能为空")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "MiniMax-H3"
	}
	content := []map[string]any{{"type": "text", "text": prompt}}
	multiRef := len(req.RefVideos) > 0 || len(req.RefAudios) > 0 || len(req.RefImages) > 1
	imageCount := 0
	for _, raw := range req.RefImages {
		mediaURL, err := minimaxMediaURL(ctx, "image", raw, req.Upload)
		if err != nil {
			return "", err
		}
		if mediaURL == "" {
			continue
		}
		role := "reference_image"
		if !multiRef && imageCount == 0 {
			// 只有一张图且没有其它参考素材：按首帧图生视频，画面与分镜更一致。
			role = "first_frame"
		}
		content = append(content, map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": mediaURL},
			"role":      role,
		})
		imageCount++
		if imageCount >= 9 {
			break
		}
	}
	// 图生视频与多模态参考互斥：只有一张图且没有其它参考素材时按首帧模式提交，不再追加参考素材。
	firstFrameMode := imageCount == 1 && !multiRef
	if !firstFrameMode {
		for i, raw := range req.RefVideos {
			if i >= 3 {
				break
			}
			mediaURL, err := minimaxRefMedia(ctx, "video", raw, req.Upload)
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
			mediaURL, err := minimaxRefMedia(ctx, "audio", raw, req.Upload)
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
	}

	body := map[string]any{
		"model":      model,
		"content":    content,
		"duration":   minimaxDuration(model, req.Duration),
		"resolution": m.resolution(model, req.Size),
	}
	// 文生视频必须显式比例，参考生视频可自适应。
	if imageCount == 0 && len(req.RefVideos) == 0 && len(req.RefAudios) == 0 {
		body["ratio"] = minimaxRatio(req.Size, m.params)
	} else if ratio := strings.TrimSpace(paramText(m.params, "ratio")); ratio != "" {
		body["ratio"] = ratio
	}
	// 允许模型参数覆盖生成开关。
	for _, key := range []string{"generate_audio", "aigc_watermark", "prompt_expansion_mode"} {
		if v, ok := m.params[key]; ok && v != nil {
			body[key] = v
		}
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
		return "", fmt.Errorf("海螺视频任务提交失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	var out minimaxCreateResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("海螺视频任务提交失败: 响应解析错误 %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("海螺视频任务提交失败: %s", minimaxFailText(out.Error, out.BaseResp, resp.StatusCode, raw))
	}
	taskID := strings.TrimSpace(out.TaskID)
	if taskID == "" && out.Task != nil {
		taskID = strings.TrimSpace(out.Task.ID)
	}
	if taskID == "" {
		return "", fmt.Errorf("海螺视频任务提交失败: %s", minimaxFailText(out.Error, out.BaseResp, resp.StatusCode, raw))
	}
	return taskID, nil
}

// PollVideoTask 轮询任务状态，成功后下载视频字节。
func (m *minimaxVideo) PollVideoTask(ctx context.Context, jobID string, duration int) (*VideoResult, error) {
	deadline := time.Now().Add(20 * time.Minute)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("海螺视频生成超时，请稍后在资产列表查看结果")
		}
		task, err := m.queryTask(ctx, jobID)
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(strings.TrimSpace(task.Status)) {
		case "succeeded", "success":
			videoURL := strings.TrimSpace(task.Content.URL)
			if videoURL == "" && task.FileID != "" {
				videoURL, err = m.retrieveFile(ctx, task.FileID)
				if err != nil {
					return nil, err
				}
			}
			if videoURL == "" {
				return nil, fmt.Errorf("海螺任务已完成但未返回视频地址")
			}
			data, mime, err := downloadMediaBytes(ctx, videoURL)
			if err != nil {
				return nil, err
			}
			out := duration
			if task.Duration > 0 {
				out = task.Duration
			}
			return &VideoResult{Data: data, Mime: mime, Duration: out}, nil
		case "failed", "fail", "cancelled", "canceled":
			return nil, fmt.Errorf("海螺视频生成失败: %s", minimaxFailText(task.Error, task.BaseResp, 0, nil))
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

// queryTask 查询任务状态：兼容 task 包裹与平铺两种响应结构。
func (m *minimaxVideo) queryTask(ctx context.Context, taskID string) (*minimaxTaskData, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, m.queryURL(taskID), nil)
	if err != nil {
		return nil, err
	}
	if m.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+m.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("查询海螺视频任务失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var out minimaxQueryResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("查询海螺视频任务失败: 响应解析错误 %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("查询海螺视频任务失败: %s", minimaxFailText(out.Error, out.BaseResp, resp.StatusCode, raw))
	}
	task := out.Task
	if task == nil {
		task = &minimaxTaskData{}
	}
	if task.Status == "" {
		task.Status = out.Status
	}
	if task.Duration == 0 {
		task.Duration = out.Duration
	}
	if task.FileID == "" {
		task.FileID = out.FileID
	}
	if task.Content.URL == "" {
		task.Content.URL = out.Content.URL
	}
	if task.Error.Message == "" {
		task.Error = out.Error
	}
	if task.BaseResp.StatusMsg == "" {
		task.BaseResp = out.BaseResp
	}
	if strings.TrimSpace(task.Status) == "" {
		return nil, fmt.Errorf("查询海螺视频任务失败: 响应缺少任务状态")
	}
	return task, nil
}

// retrieveFile 旧版接口：按 file_id 换取下载地址。
func (m *minimaxVideo) retrieveFile(ctx context.Context, fileID string) (string, error) {
	fileURL := m.apiBase() + "/v1/files/retrieve?file_id=" + url.QueryEscape(fileID)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return "", err
	}
	if m.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+m.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("获取海螺视频文件失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	var out struct {
		File struct {
			DownloadURL string `json:"download_url"`
		} `json:"file"`
		BaseResp minimaxBaseResp `json:"base_resp"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("获取海螺视频文件失败: 响应解析错误 %w", err)
	}
	download := strings.TrimSpace(out.File.DownloadURL)
	if download == "" {
		return "", fmt.Errorf("获取海螺视频文件失败: %s", minimaxFailText(minimaxError{}, out.BaseResp, resp.StatusCode, raw))
	}
	return download, nil
}

// resolution 分辨率档位：模型参数优先；H3 按请求高度升到 2K，其余模型只支持到 768P。
func (m *minimaxVideo) resolution(model, size string) string {
	if v := strings.TrimSpace(paramText(m.params, "resolution")); v != "" {
		return v
	}
	lower := strings.ToLower(model)
	supports2K := !strings.Contains(lower, "max") && !strings.Contains(lower, "lite") && !strings.Contains(lower, "highspeed")
	if supports2K && minimaxSizeHeight(size) >= 1080 {
		return "2K"
	}
	return "768P"
}

// minimaxSizeHeight 解析画幅尺寸里的高度，无法解析时返回 0。
func minimaxSizeHeight(size string) int {
	s := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(size)), "*", "x")
	parts := strings.Split(s, "x")
	if len(parts) != 2 {
		return 0
	}
	h, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
	return h
}

// minimaxDuration 时长收敛到模型允许区间：H3 系列 4~15 秒，Max 5~15 秒。
func minimaxDuration(model string, seconds int) int {
	minSeconds := 4
	if strings.Contains(strings.ToLower(model), "max") {
		minSeconds = 5
	}
	if seconds <= 0 {
		seconds = 5
	}
	if seconds < minSeconds {
		seconds = minSeconds
	}
	if seconds > 15 {
		seconds = 15
	}
	return seconds
}

// minimaxRatio 把画幅尺寸映射为接口支持的比例，未知时回退 16:9。
func minimaxRatio(size string, params map[string]any) string {
	if v := strings.TrimSpace(paramText(params, "ratio")); v != "" {
		return v
	}
	s := strings.ToLower(strings.TrimSpace(size))
	s = strings.ReplaceAll(s, "*", "x")
	parts := strings.Split(s, "x")
	if len(parts) == 2 {
		w, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
		h, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
		if w > 0 && h > 0 {
			r := float64(w) / float64(h)
			switch {
			case r > 1.9:
				return "21:9"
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
	}
	return "16:9"
}

// minimaxMediaURL 返回厂商可访问的素材地址：公网地址直接用，内联数据优先转存，其次用 data URL 兜底。
func minimaxMediaURL(ctx context.Context, kind, raw string, up MediaUploadFunc) (string, error) {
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
	if up != nil {
		data, mime, err := decodeRefDataURL(raw)
		if err != nil {
			return "", fmt.Errorf("%s素材解析失败: %w", minimaxMediaKindLabel(kind), err)
		}
		pub, err := up(ctx, kind, data, mime)
		if err != nil {
			return "", err
		}
		if isHTTPMediaURL(pub) {
			return pub, nil
		}
	}
	return raw, nil
}

// 海螺多模态参考素材的时长限制：上游要求 2000~15000 毫秒，超长会直接拒绝任务。
const (
	minimaxRefMinSeconds = 2.0
	minimaxRefMaxSeconds = 15.0
	// minimaxRefTrimSeconds 裁剪目标略小于 15 秒，避免容器时长取整后被判超限。
	minimaxRefTrimSeconds = "14.9"
)

// minimaxRefMedia 参考视频/音频统一入口：内联素材先按 2~15 秒裁剪，再转存为公网地址；
// 已是公网地址的素材没有本地文件可裁剪，直接透传交给上游校验。
func minimaxRefMedia(ctx context.Context, kind, raw string, up MediaUploadFunc) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !strings.HasPrefix(strings.ToLower(raw), "data:") {
		return minimaxMediaURL(ctx, kind, raw, up)
	}
	data, mime, err := decodeRefDataURL(raw)
	if err != nil {
		return "", fmt.Errorf("%s解析失败: %w", minimaxMediaKindLabel(kind), err)
	}
	data, mime, keep, err := trimRefMedia(ctx, kind, data, mime)
	if err != nil {
		return "", err
	}
	if !keep {
		return "", nil
	}
	if up == nil {
		return "", fmt.Errorf("参考%s需要上传为公网地址后提交，请配置可公网访问的存储", minimaxMediaKindLabel(kind))
	}
	pub, err := up(ctx, kind, data, mime)
	if err != nil {
		return "", err
	}
	if !isHTTPMediaURL(pub) {
		return "", fmt.Errorf("参考%s上传后未获得公网地址，请配置站点存储的公网地址", minimaxMediaKindLabel(kind))
	}
	return pub, nil
}

// trimRefMedia 用 ffprobe/ffmpeg 把超长素材裁剪到海螺允许的时长：
// keep=false 表示素材短于下限、应当跳过；缺少 ffmpeg 或探测失败时原样返回交给上游校验。
func trimRefMedia(ctx context.Context, kind string, data []byte, mime string) ([]byte, string, bool, error) {
	label := minimaxMediaKindLabel(kind)
	if len(data) == 0 {
		return nil, mime, false, nil
	}
	ffprobe, ffmpeg := resolveFFprobe(), resolveFFmpeg()
	if ffprobe == "" {
		return data, mime, true, nil
	}
	dir, err := os.MkdirTemp("", "minimax-ref-*")
	if err != nil {
		return data, mime, true, nil
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "in"+refFileExt(kind, mime))
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return data, mime, true, nil
	}
	seconds, err := probeDuration(ffprobe, in)
	if err != nil || seconds <= 0 {
		return data, mime, true, nil
	}
	if seconds < minimaxRefMinSeconds {
		return nil, mime, false, fmt.Errorf("%s只有 %.1f 秒，海螺要求 2~15 秒", label, seconds)
	}
	if seconds <= minimaxRefMaxSeconds || ffmpeg == "" {
		return data, mime, true, nil
	}
	out := filepath.Join(dir, "out.mp4")
	args := []string{"-y", "-i", in, "-t", minimaxRefTrimSeconds}
	outMime := "video/mp4"
	if kind == "audio" {
		out = filepath.Join(dir, "out.mp3")
		outMime = "audio/mpeg"
		args = append(args, "-vn", "-c:a", "libmp3lame", "-b:a", "128k", out)
	} else {
		args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-c:a", "aac", "-b:a", "128k", out)
	}
	if output, err := exec.CommandContext(ctx, ffmpeg, args...).CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(output))
		if i := strings.IndexByte(msg, '\n'); i > 0 {
			msg = msg[:i]
		}
		return nil, mime, false, fmt.Errorf("%s裁剪失败: %s", label, msg)
	}
	trimmed, err := os.ReadFile(out)
	if err != nil || len(trimmed) == 0 {
		return nil, mime, false, fmt.Errorf("%s裁剪失败", label)
	}
	return trimmed, outMime, true, nil
}

func minimaxMediaKindLabel(kind string) string {
	switch kind {
	case "audio":
		return "参考音频"
	case "video":
		return "参考视频"
	}
	return "参考图片"
}

func minimaxFailText(errObj minimaxError, baseResp minimaxBaseResp, status int, raw []byte) string {
	if msg := strings.TrimSpace(errObj.Message); msg != "" {
		return msg
	}
	if msg := strings.TrimSpace(baseResp.StatusMsg); msg != "" {
		return msg
	}
	if status > 0 {
		if raw != nil {
			text := strings.TrimSpace(string(raw))
			if len(text) > 200 {
				text = text[:200]
			}
			if text != "" {
				return fmt.Sprintf("HTTP %d %s", status, text)
			}
		}
		return fmt.Sprintf("HTTP %d", status)
	}
	return "未知错误"
}

func paramText(params map[string]any, key string) string {
	if params == nil {
		return ""
	}
	v, ok := params[key]
	if !ok || v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// minimaxError 接口错误对象。
type minimaxError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// minimaxBaseResp 旧版接口的 base_resp。
type minimaxBaseResp struct {
	StatusCode int    `json:"status_code"`
	StatusMsg  string `json:"status_msg"`
}

// minimaxTaskData 任务状态与结果。
type minimaxTaskData struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Duration int    `json:"duration"`
	FileID   string `json:"file_id"`
	Content  struct {
		URL string `json:"url"`
	} `json:"content"`
	Error    minimaxError    `json:"error"`
	BaseResp minimaxBaseResp `json:"base_resp"`
}

// minimaxCreateResponse 创建任务响应：task_id 或未声明的 task 对象。
type minimaxCreateResponse struct {
	TaskID   string           `json:"task_id"`
	Task     *minimaxTaskData `json:"task"`
	Error    minimaxError     `json:"error"`
	BaseResp minimaxBaseResp  `json:"base_resp"`
}

// minimaxQueryResponse 查询任务响应：兼容 task 包裹与平铺字段。
type minimaxQueryResponse struct {
	Task     *minimaxTaskData `json:"task"`
	Status   string           `json:"status"`
	Duration int              `json:"duration"`
	FileID   string           `json:"file_id"`
	Content  struct {
		URL string `json:"url"`
	} `json:"content"`
	Error    minimaxError    `json:"error"`
	BaseResp minimaxBaseResp `json:"base_resp"`
}
