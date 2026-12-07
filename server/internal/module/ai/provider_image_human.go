package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// 算力超市（likeadmin）数字人接口路径：提交任务后按 task_id 轮询结果。
const (
	defaultDigitalHumanSubmitPath = "/api/v1/apps/image_human/submit"
	defaultDigitalHumanQueryPath  = "/api/v1/apps/image_human/query"
)

// imageHuman 算力超市数字人适配器：上传形象图片，按音频（或文本合成的音频）驱动口型，
// 生成数字人视频。上游异步任务，提交后轮询 query 接口直到完成。
type imageHuman struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *imageHuman) Name() string { return "image-human" }

func (p *imageHuman) base() string {
	base := strings.TrimRight(strings.TrimSpace(p.baseURL), "/")
	if base == "" {
		return "https://api.likeadmin.cn"
	}
	// 允许配置到 /api/v1，接口路径统一由适配器补齐。
	if i := strings.Index(base, "/api/v1"); i >= 0 {
		base = base[:i]
	}
	return base
}

func (p *imageHuman) submitURL() string {
	ep := strings.TrimSpace(p.endpoint)
	if ep == "" {
		return p.base() + defaultDigitalHumanSubmitPath
	}
	if strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
		return ep
	}
	if !strings.HasPrefix(ep, "/") {
		ep = "/" + ep
	}
	return p.base() + ep
}

// queryURL 从提交地址推导查询地址；非标准配置时回落到默认路径。
func (p *imageHuman) queryURL() string {
	submit := p.submitURL()
	if strings.HasSuffix(submit, "/submit") {
		return strings.TrimSuffix(submit, "/submit") + "/query"
	}
	return p.base() + defaultDigitalHumanQueryPath
}

// GenerateDigitalHuman 提交数字人任务并轮询，完成后下载视频字节。
func (p *imageHuman) GenerateDigitalHuman(ctx context.Context, req DigitalHumanRequest) (*DigitalHumanResult, error) {
	taskID, err := p.SubmitDigitalHuman(ctx, req)
	if err != nil {
		return nil, err
	}
	return p.poll(ctx, taskID)
}

// SubmitDigitalHuman 只提交任务并返回上游任务 ID，供服务中断后恢复查询。
func (p *imageHuman) SubmitDigitalHuman(ctx context.Context, req DigitalHumanRequest) (string, error) {
	imageURL := strings.TrimSpace(req.ImageURL)
	var err error
	if imageURL == "" && len(req.ImageData) > 0 {
		imageURL, err = p.upload(ctx, req.ImageData, req.ImageMime)
		if err != nil {
			return "", fmt.Errorf("形象图片上传失败: %w", err)
		}
	}
	if imageURL == "" {
		return "", fmt.Errorf("请先上传人物形象图片")
	}
	body := map[string]any{"file_url": imageURL}
	audio := strings.TrimSpace(req.AudioURL)
	if audio == "" && len(req.AudioData) > 0 {
		audio, err = p.upload(ctx, req.AudioData, req.AudioMime)
		if err != nil {
			return "", fmt.Errorf("驱动音频上传失败: %w", err)
		}
	}
	if audio != "" {
		body["ref_file_url"] = audio
	}
	if prompt := strings.TrimSpace(req.Prompt); prompt != "" {
		body["prompt"] = prompt
	}
	if mode := normalizeDigitalHumanMode(req.Mode); mode != "" {
		body["mode"] = mode
	}
	if req.Duration > 0 {
		body["duration"] = req.Duration
	}
	for k, v := range p.params {
		if _, exists := body[k]; !exists {
			body[k] = v
		}
	}
	env, err := p.post(ctx, p.submitURL(), body)
	if err != nil {
		return "", err
	}
	taskID := extractDigitalHumanTaskID(env.Data)
	if taskID == "" {
		return "", fmt.Errorf("数字人任务提交失败：未返回任务 ID")
	}
	return taskID, nil
}

// PollDigitalHuman 按上游任务 ID 查询结果，用于任务恢复。
func (p *imageHuman) PollDigitalHuman(ctx context.Context, taskID string) (*DigitalHumanResult, error) {
	return p.poll(ctx, taskID)
}

// imageHumanEnvelope 上游统一响应包裹：code=1 成功。
type imageHumanEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func (p *imageHuman) post(ctx context.Context, url string, body any) (*imageHumanEnvelope, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var env imageHumanEnvelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return nil, fmt.Errorf("数字人接口返回异常 %d: %s", resp.StatusCode, truncateRunes(string(payload), 200))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || env.Code != 1 {
		msg := strings.TrimSpace(env.Msg)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("数字人生成失败: %s", msg)
	}
	return &env, nil
}

// upload 把本地素材上传到厂商开放接口（POST /api/v1/upload），返回可直接提交的公网地址。
// 上游无法访问本机/相对路径媒体，必须先转存到其对象存储。
func (p *imageHuman) upload(ctx context.Context, data []byte, mime string) (string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	kind := "image"
	if strings.HasPrefix(strings.ToLower(mime), "audio") {
		kind = "audio"
	}
	part, err := w.CreateFormFile("file", "media"+refFileExt(kind, mime))
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base()+"/api/v1/upload", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	var env struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &env); err != nil {
		return "", fmt.Errorf("上传接口返回异常 %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || env.Code != 1 || strings.TrimSpace(env.Data.URL) == "" {
		msg := strings.TrimSpace(env.Msg)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "", fmt.Errorf("%s", msg)
	}
	return strings.TrimSpace(env.Data.URL), nil
}

// extractDigitalHumanTaskID 兼容 data 为字符串或对象（task_id / taskId / id）。
func extractDigitalHumanTaskID(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var id string
	if err := json.Unmarshal(raw, &id); err == nil {
		return strings.TrimSpace(id)
	}
	var obj struct {
		TaskID string `json:"task_id"`
		TaskId string `json:"taskId"`
		ID     string `json:"id"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		for _, v := range []string{obj.TaskID, obj.TaskId, obj.ID} {
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

// poll 轮询任务直到完成，超时 10 分钟。
func (p *imageHuman) poll(ctx context.Context, taskID string) (*DigitalHumanResult, error) {
	deadline := time.Now().Add(10 * time.Minute)
	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("数字人生成超时，请稍后在任务列表查看")
		}
		env, err := p.post(ctx, p.queryURL(), map[string]any{"task_id": taskID})
		if err != nil {
			return nil, err
		}
		// 上游结构：data.result.status / data.result.error.message，旧接口为 data.status。
		var data struct {
			Status string `json:"status"`
			Msg    string `json:"msg"`
			Result struct {
				Status   string          `json:"status"`
				Duration float64         `json:"duration"`
				Error    json.RawMessage `json:"error"`
			} `json:"result"`
		}
		if err := json.Unmarshal(env.Data, &data); err != nil {
			return nil, fmt.Errorf("解析数字人任务失败: %w", err)
		}
		status := strings.ToLower(strings.TrimSpace(data.Result.Status))
		if status == "" {
			status = strings.ToLower(strings.TrimSpace(data.Status))
		}
		duration := data.Result.Duration
		switch status {
		case "done", "succeeded", "success", "completed", "finished":
			out := extractDigitalHumanVideoURL(env.Data)
			if out == "" {
				return nil, fmt.Errorf("数字人任务完成但未返回视频地址")
			}
			return p.download(ctx, out, duration)
		case "failed", "error", "canceled", "cancelled":
			msg := digitalHumanErrorMessage(data.Result.Error)
			if msg == "" {
				msg = strings.TrimSpace(data.Msg)
			}
			if msg == "" {
				msg = "数字人生成失败"
			}
			return nil, fmt.Errorf("%s", msg)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// digitalHumanErrorMessage 解析错误对象（{code,message}）或字符串。
func digitalHumanErrorMessage(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var obj struct {
		Message string `json:"message"`
		Msg     string `json:"msg"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		for _, v := range []string{obj.Message, obj.Msg} {
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	return ""
}

// extractDigitalHumanVideoURL 在任务结果里查找视频地址，兼容 video_url / output_url / results[] 等字段。
func extractDigitalHumanVideoURL(raw json.RawMessage) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return ""
	}
	return walkDigitalHumanURL(v)
}

func walkDigitalHumanURL(v any) string {
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if isVideoMediaURL(s) {
			return s
		}
	case []any:
		for _, item := range t {
			if u := walkDigitalHumanURL(item); u != "" {
				return u
			}
		}
	case map[string]any:
		for _, key := range []string{"video_url", "videoUrl", "output_url", "outputUrl", "media_url", "mediaUrl", "file_url", "fileUrl", "url"} {
			if item, ok := t[key]; ok {
				if s, ok := item.(string); ok && (strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")) {
					return strings.TrimSpace(s)
				}
				if u := walkDigitalHumanURL(item); u != "" {
					return u
				}
			}
		}
		for _, item := range t {
			if u := walkDigitalHumanURL(item); u != "" {
				return u
			}
		}
	}
	return ""
}

func isVideoMediaURL(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	if !strings.HasPrefix(l, "http://") && !strings.HasPrefix(l, "https://") {
		return false
	}
	return strings.Contains(l, ".mp4") || strings.Contains(l, ".webm") ||
		strings.Contains(l, ".mov") || strings.Contains(l, "video")
}

func (p *imageHuman) download(ctx context.Context, rawURL string, duration float64) (*DigitalHumanResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("下载数字人视频失败: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, err
	}
	mime := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if !strings.HasPrefix(mime, "video/") {
		mime = "video/mp4"
	}
	return &DigitalHumanResult{Data: data, Mime: mime, Duration: duration}, nil
}

// normalizeDigitalHumanMode 归一为上游清晰度档位：fast / standard / 2k / 4k。
func normalizeDigitalHumanMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "standard":
		return "standard"
	case "fast":
		return "fast"
	case "2k":
		return "2k"
	case "4k":
		return "4k"
	}
	return "standard"
}

// DigitalHumanVariant 将清晰度档位归一为价目规格：fast / standard / 2K / 4K。
func DigitalHumanVariant(mode string) string {
	switch normalizeDigitalHumanMode(mode) {
	case "fast":
		return "fast"
	case "2k":
		return "2K"
	case "4k":
		return "4K"
	}
	return "standard"
}
