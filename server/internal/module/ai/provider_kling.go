package ai

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// klingClient 可灵开放平台公共部分：AK/SK 生成 JWT 鉴权，任务式异步接口。
type klingClient struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

const (
	klingDefaultBase = "https://api-beijing.klingai.com"
	// 旧版 /v1 接口只接受旧枚举模型名，默认用 V2.1；图像接口支持 v2-1 / v3，默认 V3。
	klingDefaultVideoMode = "kling-v2-1"
	klingDefaultImageMode = "kling-v3"
)

func (c klingClient) name() string { return "kling" }

// url 拼接可灵接口地址。
func (c klingClient) url(path string) string {
	base := strings.TrimRight(strings.TrimSpace(c.baseURL), "/")
	if base == "" {
		base = klingDefaultBase
	}
	if strings.HasSuffix(base, "/v1") {
		base = strings.TrimSuffix(base, "/v1")
	}
	if ep := strings.TrimSpace(c.endpoint); ep != "" {
		if strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
			return ep
		}
		if !strings.HasPrefix(ep, "/") {
			ep = "/" + ep
		}
		return base + ep
	}
	return base + path
}

// credentials 解析 AK/SK：支持 JSON、ak:sk、ak|sk 三种写法。
func (c klingClient) credentials() (string, string, error) {
	raw := strings.TrimSpace(c.apiKey)
	if raw == "" {
		return "", "", fmt.Errorf("可灵需要 AccessKey/SecretKey，请在密钥中按 AK:SK 填写")
	}
	if strings.HasPrefix(raw, "{") {
		var obj struct {
			AccessKey string `json:"accessKey"`
			SecretKey string `json:"secretKey"`
			AK        string `json:"ak"`
			SK        string `json:"sk"`
		}
		if err := json.Unmarshal([]byte(raw), &obj); err != nil {
			return "", "", fmt.Errorf("可灵密钥解析失败：%w", err)
		}
		ak := firstNonEmpty(obj.AccessKey, obj.AK)
		sk := firstNonEmpty(obj.SecretKey, obj.SK)
		if ak != "" && sk != "" {
			return ak, sk, nil
		}
		return "", "", fmt.Errorf("可灵密钥需包含 accessKey 与 secretKey")
	}
	for _, sep := range []string{":", "|", ","} {
		if parts := strings.SplitN(raw, sep, 2); len(parts) == 2 {
			ak := strings.TrimSpace(parts[0])
			sk := strings.TrimSpace(parts[1])
			if ak != "" && sk != "" {
				return ak, sk, nil
			}
		}
	}
	return "", "", fmt.Errorf("可灵密钥格式应为 AK:SK")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// token 生成 HS256 JWT，有效期 30 分钟。
func (c klingClient) token() (string, error) {
	ak, sk, err := c.credentials()
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()
	header := map[string]any{"alg": "HS256", "typ": "JWT"}
	payload := map[string]any{"iss": ak, "exp": now + 1800, "nbf": now - 5}
	headerRaw, _ := json.Marshal(header)
	payloadRaw, _ := json.Marshal(payload)
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString(headerRaw) + "." + enc.EncodeToString(payloadRaw)
	mac := hmac.New(sha256.New, []byte(sk))
	mac.Write([]byte(signing))
	return signing + "." + enc.EncodeToString(mac.Sum(nil)), nil
}

// do 发起 JSON 请求，返回原始响应体。
func (c klingClient) do(ctx context.Context, method, path string, body map[string]any) ([]byte, error) {
	token, err := c.token()
	if err != nil {
		return nil, err
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.url(path), reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("可灵请求失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("可灵响应读取失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(payload))
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return nil, fmt.Errorf("可灵返回 %d：%s", resp.StatusCode, snippet)
	}
	return payload, nil
}

// klingTask 提交任务响应。
type klingTask struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		TaskID     string `json:"task_id"`
		TaskStatus string `json:"task_status"`
	} `json:"data"`
}

// submit 提交任务并返回 task_id。
func (c klingClient) submit(ctx context.Context, path string, body map[string]any) (string, error) {
	payload, err := c.do(ctx, http.MethodPost, path, body)
	if err != nil {
		return "", err
	}
	var out klingTask
	if err := json.Unmarshal(payload, &out); err != nil {
		return "", fmt.Errorf("可灵任务响应解析失败：%w", err)
	}
	if out.Code != 0 {
		return "", fmt.Errorf("可灵任务提交失败：%s（%d）", out.Message, out.Code)
	}
	if strings.TrimSpace(out.Data.TaskID) == "" {
		return "", fmt.Errorf("可灵任务提交失败：未返回 task_id")
	}
	return out.Data.TaskID, nil
}

// waitTask 轮询任务直到完成，返回 data 节点。
func (c klingClient) waitTask(ctx context.Context, path string) (json.RawMessage, error) {
	deadline := time.Now().Add(12 * time.Minute)
	for {
		payload, err := c.do(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, err
		}
		var out struct {
			Code    int             `json:"code"`
			Message string          `json:"message"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(payload, &out); err != nil {
			return nil, fmt.Errorf("可灵任务查询解析失败：%w", err)
		}
		if out.Code != 0 {
			return nil, fmt.Errorf("可灵任务查询失败：%s（%d）", out.Message, out.Code)
		}
		var status struct {
			TaskStatus    string `json:"task_status"`
			TaskStatusMsg string `json:"task_status_msg"`
		}
		_ = json.Unmarshal(out.Data, &status)
		switch strings.ToLower(status.TaskStatus) {
		case "succeed":
			return out.Data, nil
		case "failed":
			msg := strings.TrimSpace(status.TaskStatusMsg)
			if msg == "" {
				msg = "上游任务失败"
			}
			return nil, fmt.Errorf("可灵生成失败：%s", msg)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("可灵生成超时，请稍后重试")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// klingImage 可图图像生成。
type klingImage struct {
	klingClient
}

func (p *klingImage) Name() string { return "kling" }

func (p *klingImage) Generate(ctx context.Context, req ImageRequest) (*ImageResult, error) {
	return p.GenerateWithJob(ctx, req, nil)
}

// GenerateWithJob 提交生图任务并回传上游 task_id，服务中断后可恢复查询。
func (p *klingImage) GenerateWithJob(ctx context.Context, req ImageRequest, onJob func(string)) (*ImageResult, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = klingDefaultImageMode
	}
	body := map[string]any{
		"model_name":      model,
		"prompt":          req.Prompt,
		"negative_prompt": "",
		"n":               clampInt(req.N, 1, 9),
		"aspect_ratio":    klingAspectRatio(req.Size),
	}
	for k, v := range p.params {
		if _, exists := body[k]; !exists {
			body[k] = v
		}
	}
	// 有参考图时提交图生图所需的 image；image_reference 是主体/人脸参考枚举，不传图片地址。
	if refs := imageRefsOf(req); len(refs) > 0 {
		body["image"] = klingImageRef(refs[0])
	}
	taskID, err := p.submit(ctx, "/v1/images/generations", body)
	if err != nil {
		return nil, err
	}
	if onJob != nil {
		onJob(taskID)
	}
	return p.pollImage(ctx, taskID)
}

// PollImageTask 按上游 task_id 恢复查询可图任务。
func (p *klingImage) PollImageTask(ctx context.Context, jobID string) (*ImageResult, error) {
	return p.pollImage(ctx, strings.TrimSpace(jobID))
}

func (p *klingImage) pollImage(ctx context.Context, taskID string) (*ImageResult, error) {
	data, err := p.waitTask(ctx, "/v1/images/generations/"+taskID)
	if err != nil {
		return nil, err
	}
	var result struct {
		TaskResult struct {
			Images []struct {
				URL string `json:"url"`
			} `json:"images"`
		} `json:"task_result"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("可灵生图结果解析失败：%w", err)
	}
	out := &ImageResult{}
	for _, item := range result.TaskResult.Images {
		if strings.TrimSpace(item.URL) != "" {
			out.Outputs = append(out.Outputs, ImageOutput{URL: item.URL, Mime: "image/jpeg"})
		}
	}
	if len(out.Outputs) == 0 {
		return nil, fmt.Errorf("可灵未返回图像")
	}
	return out, nil
}

// klingImageRef 可图参考图：公网地址原样提交，data URL 只取 base64 载荷。
func klingImageRef(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(strings.ToLower(raw), "data:") {
		return raw
	}
	if comma := strings.Index(raw, ","); comma >= 0 {
		return raw[comma+1:]
	}
	return raw
}

// klingAspectRatio 把平台尺寸转换为可灵画幅比例。
func klingAspectRatio(size string) string {
	s := strings.ToLower(strings.TrimSpace(size))
	if s == "" {
		return "16:9"
	}
	if strings.Contains(s, ":") {
		return s
	}
	return minimaxAspectRatio(s)
}

// clampInt 把数值限制在区间内。
func clampInt(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// klingVideo 可灵视频生成：文生视频与图生视频共用任务查询。
type klingVideo struct {
	klingClient
}

func (p *klingVideo) Name() string { return "kling" }

func (p *klingVideo) GenerateVideo(ctx context.Context, req VideoRequest) (*VideoResult, error) {
	return p.GenerateVideoWithJob(ctx, req, nil)
}

// GenerateVideoWithJob 提交任务并通过 onJob 回传「任务类型:task_id」，服务中断后可恢复轮询。
func (p *klingVideo) GenerateVideoWithJob(ctx context.Context, req VideoRequest, onJob func(string)) (*VideoResult, error) {
	taskType, taskID, err := p.submitVideo(ctx, req)
	if err != nil {
		return nil, err
	}
	if onJob != nil {
		onJob(taskType + ":" + taskID)
	}
	return p.pollVideo(ctx, taskType, taskID, req.Duration)
}

// PollVideoTask 按「任务类型:task_id」恢复查询，兼容只存了 task_id 的历史记录。
func (p *klingVideo) PollVideoTask(ctx context.Context, jobID string, duration int) (*VideoResult, error) {
	taskType, taskID := "text2video", strings.TrimSpace(jobID)
	if i := strings.Index(taskID, ":"); i > 0 {
		taskType, taskID = taskID[:i], strings.TrimSpace(taskID[i+1:])
	}
	if taskType != "image2video" {
		taskType = "text2video"
	}
	return p.pollVideo(ctx, taskType, taskID, duration)
}

// submitVideo 提交文生视频/图生视频任务，返回任务类型与上游 task_id。
func (p *klingVideo) submitVideo(ctx context.Context, req VideoRequest) (string, string, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = klingDefaultVideoMode
	}
	if len(req.RefVideos) > 0 || len(req.RefAudios) > 0 {
		return "", "", fmt.Errorf("可灵视频暂不支持参考视频/参考音频，请改用 Seedance 或万相模型")
	}
	taskType := "text2video"
	body := map[string]any{
		"model_name":      model,
		"prompt":          req.Prompt,
		"negative_prompt": "",
		"duration":        klingDuration(req.Duration),
		"aspect_ratio":    klingAspectRatio(req.Size),
	}
	for k, v := range p.params {
		if _, exists := body[k]; !exists {
			body[k] = v
		}
	}
	if len(req.RefImages) > 0 {
		first, err := minimaxMediaURL(ctx, "image", req.RefImages[0], req.Upload)
		if err != nil {
			return "", "", err
		}
		if first == "" {
			return "", "", fmt.Errorf("可灵图生视频缺少参考图")
		}
		taskType = "image2video"
		body["image"] = first
		// 第二张参考图作为尾帧，对应可灵的首尾帧生成。
		if len(req.RefImages) > 1 {
			tail, err := minimaxMediaURL(ctx, "image", req.RefImages[1], req.Upload)
			if err != nil {
				return "", "", err
			}
			if tail != "" {
				body["image_tail"] = tail
			}
		}
	}
	taskID, err := p.submit(ctx, "/v1/videos/"+taskType, body)
	if err != nil {
		return "", "", err
	}
	return taskType, taskID, nil
}

// pollVideo 轮询任务并下载视频字节。
func (p *klingVideo) pollVideo(ctx context.Context, taskType, taskID string, reqDuration int) (*VideoResult, error) {
	data, err := p.waitTask(ctx, "/v1/videos/"+taskType+"/"+taskID)
	if err != nil {
		return nil, err
	}
	var result struct {
		TaskResult struct {
			Videos []struct {
				URL      string `json:"url"`
				Duration string `json:"duration"`
			} `json:"videos"`
		} `json:"task_result"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("可灵视频结果解析失败：%w", err)
	}
	for _, item := range result.TaskResult.Videos {
		if strings.TrimSpace(item.URL) == "" {
			continue
		}
		video, mime, err := downloadMedia(ctx, item.URL, 200<<20)
		if err != nil {
			return nil, err
		}
		duration := reqDuration
		if item.Duration != "" {
			if v, err := parseFloat(item.Duration); err == nil && v > 0 {
				duration = int(v)
			}
		}
		return &VideoResult{Data: video, Mime: mime, Duration: duration}, nil
	}
	return nil, fmt.Errorf("可灵未返回视频")
}

// klingDuration 可灵只支持 5 秒与 10 秒两档。
func klingDuration(seconds int) string {
	if seconds <= 5 {
		return "5"
	}
	return "10"
}

// parseFloat 解析上游返回的字符串数值。
func parseFloat(raw string) (float64, error) {
	var v float64
	if _, err := fmt.Sscanf(strings.TrimSpace(raw), "%f", &v); err != nil {
		return 0, err
	}
	return v, nil
}
