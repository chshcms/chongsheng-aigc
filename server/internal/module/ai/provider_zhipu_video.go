package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// zhipuVideo 智谱 CogVideoX 视频：/videos/generations 异步提交，/async-result/{id} 查询结果。
// 文档：https://docs.bigmodel.cn/api-reference/模型-api/视频生成异步
type zhipuVideo struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (m *zhipuVideo) Name() string { return "zhipu-video" }

// apiBase 归一接口根地址：目录默认是 /api/paas/v4，实例里可能只填域名或带 /v4。
func (m *zhipuVideo) apiBase() string {
	base := strings.TrimSpace(paramText(m.params, "base_url"))
	if base == "" {
		base = strings.TrimSpace(m.baseURL)
	}
	if base == "" {
		return "https://open.bigmodel.cn/api/paas/v4"
	}
	base = strings.TrimRight(base, "/")
	lower := strings.ToLower(base)
	if strings.HasSuffix(lower, "/api/paas/v4") {
		return base
	}
	if strings.HasSuffix(lower, "/v4") {
		return base
	}
	if strings.HasSuffix(lower, "/api/paas") {
		return base + "/v4"
	}
	return base + "/api/paas/v4"
}

func (m *zhipuVideo) createURL() string {
	if ep := strings.TrimSpace(m.endpoint); strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
		return ep
	}
	return m.apiBase() + "/videos/generations"
}

func (m *zhipuVideo) queryURL(taskID string) string {
	return m.apiBase() + "/async-result/" + url.PathEscape(taskID)
}

func (m *zhipuVideo) GenerateVideo(ctx context.Context, req VideoRequest) (*VideoResult, error) {
	return m.GenerateVideoWithJob(ctx, req, nil)
}

// GenerateVideoWithJob 提交任务并回传任务 ID，便于服务中断后恢复查询。
func (m *zhipuVideo) GenerateVideoWithJob(ctx context.Context, req VideoRequest, onJob func(string)) (*VideoResult, error) {
	taskID, err := m.SubmitVideo(ctx, req)
	if err != nil {
		return nil, err
	}
	if onJob != nil {
		onJob(taskID)
	}
	return m.PollVideoTask(ctx, taskID, req.Duration)
}

// SubmitVideo 创建视频任务：CogVideoX 只接受图片参考，参考视频/音频需要换用支持全模态参考的厂商。
func (m *zhipuVideo) SubmitVideo(ctx context.Context, req VideoRequest) (string, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return "", fmt.Errorf("视频提示词不能为空")
	}
	if len(req.RefVideos) > 0 || len(req.RefAudios) > 0 {
		return "", fmt.Errorf("智谱 CogVideoX 不支持参考视频与参考音频，请改用支持全模态参考的视频模型")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "cogvideox-3"
	}
	images := make([]string, 0, 2)
	for _, raw := range req.RefImages {
		if len(images) >= 2 {
			break
		}
		mediaURL, err := minimaxMediaURL(ctx, "image", raw, req.Upload)
		if err != nil {
			return "", err
		}
		if mediaURL != "" {
			images = append(images, mediaURL)
		}
	}
	body := map[string]any{
		"model":             model,
		"prompt":            prompt,
		"quality":           zhipuQuality(m.params),
		"with_audio":        true,
		"size":              zhipuSize(req.Size, m.params),
		"fps":               30,
		"duration":          zhipuDuration(req.Duration),
		"watermark_enabled": false,
	}
	if len(images) == 1 {
		body["image_url"] = images[0]
	} else if len(images) > 1 {
		body["image_url"] = images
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
		return "", fmt.Errorf("智谱视频任务提交失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	var out struct {
		ID         string `json:"id"`
		TaskStatus string `json:"task_status"`
		Error      struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("智谱视频任务提交失败: 响应解析错误 %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("智谱视频任务提交失败: %s", zhipuFailText(out.Error.Message, out.Message, resp.StatusCode, raw))
	}
	taskID := strings.TrimSpace(out.ID)
	if taskID == "" {
		return "", fmt.Errorf("智谱视频任务提交失败: %s", zhipuFailText(out.Error.Message, out.Message, resp.StatusCode, raw))
	}
	return taskID, nil
}

// PollVideoTask 轮询异步结果，成功后下载视频字节。
func (m *zhipuVideo) PollVideoTask(ctx context.Context, jobID string, duration int) (*VideoResult, error) {
	deadline := time.Now().Add(30 * time.Minute)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("智谱视频生成超时，请稍后在资产列表查看结果")
		}
		task, err := m.queryTask(ctx, jobID)
		if err != nil {
			return nil, err
		}
		switch strings.ToUpper(strings.TrimSpace(task.TaskStatus)) {
		case "SUCCESS":
			videoURL := ""
			if len(task.VideoResult) > 0 {
				videoURL = strings.TrimSpace(task.VideoResult[0].URL)
			}
			if videoURL == "" {
				return nil, fmt.Errorf("智谱任务已完成但未返回视频地址")
			}
			data, mime, err := downloadMediaBytes(ctx, videoURL)
			if err != nil {
				return nil, err
			}
			out := duration
			if out <= 0 {
				out = zhipuDuration(duration)
			}
			return &VideoResult{Data: data, Mime: mime, Duration: out}, nil
		case "FAIL", "FAILED":
			return nil, fmt.Errorf("智谱视频生成失败: %s", zhipuFailText(task.Error.Message, task.Message, 0, nil))
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

type zhipuTaskData struct {
	ID          string `json:"id"`
	TaskStatus  string `json:"task_status"`
	VideoResult []struct {
		URL string `json:"url"`
	} `json:"video_result"`
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	Message string `json:"message"`
}

func (m *zhipuVideo) queryTask(ctx context.Context, taskID string) (*zhipuTaskData, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.queryURL(taskID), nil)
	if err != nil {
		return nil, err
	}
	if m.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("查询智谱视频任务失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var out zhipuTaskData
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("查询智谱视频任务失败: 响应解析错误 %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("查询智谱视频任务失败: %s", zhipuFailText(out.Error.Message, out.Message, resp.StatusCode, raw))
	}
	if strings.TrimSpace(out.TaskStatus) == "" {
		return nil, fmt.Errorf("查询智谱视频任务失败: 响应缺少任务状态")
	}
	return &out, nil
}

// zhipuSize 把画幅与清晰度映射到 CogVideoX 支持的输出尺寸。
func zhipuSize(size string, params map[string]any) string {
	res := strings.ToLower(strings.TrimSpace(paramText(params, "resolution")))
	ratio := mediaAspectRatio(size)
	if v := strings.TrimSpace(paramText(params, "ratio")); v != "" {
		switch v {
		case "16:9":
			ratio = 16.0 / 9
		case "9:16":
			ratio = 9.0 / 16
		case "1:1":
			ratio = 1
		}
	}
	high := strings.Contains(res, "1080") || strings.Contains(res, "4k") || minimaxSizeHeight(size) >= 1080
	if ratio <= 0 {
		ratio = 16.0 / 9
	}
	switch {
	case ratio > 1.8:
		if high {
			return "1920x1080"
		}
		return "1280x720"
	case ratio > 1.15:
		return "1024x1024"
	case ratio > 0.87:
		return "1024x1024"
	case ratio > 0.55:
		if high {
			return "1080x1920"
		}
		return "720x1280"
	default:
		return "720x1280"
	}
}

// zhipuDuration CogVideoX 只支持 5 / 10 秒，就近取整。
func zhipuDuration(seconds int) int {
	if seconds >= 8 {
		return 10
	}
	return 5
}

// zhipuQuality 输出模式：质量优先，模型参数可覆盖。
func zhipuQuality(params map[string]any) string {
	if v := strings.ToLower(strings.TrimSpace(paramText(params, "quality"))); v == "speed" || v == "quality" {
		return v
	}
	return "quality"
}

func zhipuFailText(errMessage, message string, status int, raw []byte) string {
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
