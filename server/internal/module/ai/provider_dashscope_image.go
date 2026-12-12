package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// dashscopeImage 阿里百炼万相文生图。
// 百炼的 OpenAI 兼容模式只提供对话等接口，生图需调用原生异步接口：
// 提交 /api/v1/services/aigc/text2image/image-synthesis，再轮询 /api/v1/tasks/{id}。
type dashscopeImage struct {
	baseURL string
	apiKey  string
	// endpoint 模型级请求地址：完整 URL 或相对原生根地址的路径。
	endpoint string
	// params 模型级参数，合并进 parameters。
	params map[string]any
}

func (d *dashscopeImage) Name() string { return "dashscope-image" }

// nativeBase 兼容模式地址去掉 /compatible-mode/v1 后缀，得到原生 OpenAPI 根地址。
func (d *dashscopeImage) nativeBase() string {
	base := strings.TrimRight(strings.TrimSpace(d.baseURL), "/")
	if base == "" {
		return "https://dashscope.aliyuncs.com"
	}
	if i := strings.Index(base, "/compatible-mode"); i >= 0 {
		base = base[:i]
	}
	return base
}

// nativeURL 解析模型级地址，未配置时使用默认的万相提交路径。
func (d *dashscopeImage) nativeURL(defPath string) string {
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

func (d *dashscopeImage) doJSON(ctx context.Context, method, url string, body any, out any) error {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	resp, err := doUpstream(ctx, func() (*http.Request, error) {
		var reader io.Reader
		if raw != nil {
			reader = bytes.NewReader(raw)
		}
		req, err := http.NewRequestWithContext(ctx, method, url, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if d.apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+d.apiKey)
		}
		return req, nil
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("上游返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(payload, out)
}

// defaultEditModel 参考图编辑默认模型。
// 旧的 qwen-image-edit / qwen-image-edit-plus 已下线（上游返回 Model not exist），
// 千问图像 2.0 系列同时支持文生图与图像编辑，统一走同步多模态接口。
const defaultEditModel = "qwen-image-2.0-pro"

// Generate 生成或编辑图片，成功后下载图片字节。
// 带参考图走千问图像 2.0 的同步多模态接口；纯文生图走万相异步任务接口。
func (d *dashscopeImage) Generate(ctx context.Context, req ImageRequest) (*ImageResult, error) {
	return d.GenerateWithJob(ctx, req, nil)
}

// GenerateWithJob 纯文生图走异步任务接口时上报上游任务 ID，便于落库与中断后恢复查询；
// 同步多模态接口不产生任务 ID，onJob 不会被调用。
func (d *dashscopeImage) GenerateWithJob(ctx context.Context, req ImageRequest, onJob func(string)) (*ImageResult, error) {
	refs := imageRefsOf(req)
	if len(refs) > 0 {
		return d.generateMultimodal(ctx, d.editModel(req.Model), req.Prompt, refs, req.Size, req.N)
	}
	if d.multimodalModel(req.Model) {
		return d.generateMultimodal(ctx, req.Model, req.Prompt, nil, req.Size, req.N)
	}
	n := req.N
	if n <= 0 {
		n = 1
	}
	size := normalizeDashscopeSize(req.Size)
	if size == "" {
		size = "1024*1024"
	}
	params := map[string]any{"size": size, "n": n}
	for k, v := range d.params {
		if _, exists := params[k]; !exists {
			params[k] = v
		}
	}
	submitBody := map[string]any{
		"model":      req.Model,
		"input":      map[string]any{"prompt": req.Prompt},
		"parameters": params,
	}
	taskID, err := d.submitTask(ctx, d.nativeURL("/api/v1/services/aigc/text2image/image-synthesis"), submitBody)
	if err != nil {
		return nil, err
	}
	if onJob != nil {
		onJob(taskID)
	}
	return d.pollTask(ctx, taskID)
}

// PollImageTask 按上游任务 ID 继续查询结果，用于进程中断后的恢复。
func (d *dashscopeImage) PollImageTask(ctx context.Context, taskID string) (*ImageResult, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, fmt.Errorf("万相生图任务 ID 为空")
	}
	return d.pollTask(ctx, taskID)
}

// editModel 参考图编辑模型：请求显式指定编辑/千问图像 2.0 模型时沿用，
// 其次取模型级 editModel 参数，最后使用默认编辑模型。
func (d *dashscopeImage) editModel(reqModel string) string {
	lower := strings.ToLower(reqModel)
	if strings.Contains(lower, "edit") || strings.Contains(lower, "qwen-image-2") || strings.Contains(lower, "wan2.7-image") {
		return reqModel
	}
	if v, ok := d.params["editModel"].(string); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return defaultEditModel
}

// multimodalModel 判断模型是否走同步多模态接口（千问图像 2.0 与万相 2.7 系列）。
// 万相 2.7 只提供 messages 结构的同步/异步接口，旧的 text2image 异步接口会返回参数错误。
func (d *dashscopeImage) multimodalModel(model string) bool {
	lower := strings.ToLower(model)
	if strings.Contains(lower, "qwen-image") || strings.Contains(lower, "wan2.7-image") {
		return true
	}
	return strings.Contains(d.endpoint, "multimodal-generation")
}

// normalizeDashscopeSize 把 1024x1024 之类尺寸转为接口要求的 1024*1024。
func normalizeDashscopeSize(size string) string {
	s := strings.TrimSpace(size)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "x", "*")
	s = strings.ReplaceAll(s, "X", "*")
	return s
}

// generateMultimodal 调用千问图像同步多模态接口，参考图作为 content 中的 image 传入。
func (d *dashscopeImage) generateMultimodal(ctx context.Context, model, prompt string, refs []string, size string, n int) (*ImageResult, error) {
	content := make([]any, 0, len(refs)+1)
	for _, ref := range refs {
		if strings.TrimSpace(ref) != "" {
			content = append(content, map[string]any{"image": ref})
		}
	}
	content = append(content, map[string]any{"text": prompt})
	params := map[string]any{}
	if n > 0 {
		params["n"] = n
	}
	if s := normalizeDashscopeSize(size); s != "" {
		params["size"] = s
	}
	for k, v := range d.params {
		// editModel 仅用于选择编辑模型，不传给上游。
		if k == "editModel" {
			continue
		}
		if _, exists := params[k]; !exists {
			params[k] = v
		}
	}
	body := map[string]any{
		"model": model,
		"input": map[string]any{"messages": []any{map[string]any{
			"role":    "user",
			"content": content,
		}}},
	}
	if len(params) > 0 {
		body["parameters"] = params
	}
	var out struct {
		Output struct {
			Choices []struct {
				Message struct {
					Content []struct {
						Image string `json:"image"`
					} `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		} `json:"output"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := d.doJSON(ctx, http.MethodPost, d.nativeBase()+"/api/v1/services/aigc/multimodal-generation/generation", body, &out); err != nil {
		return nil, err
	}
	if out.Code != "" {
		msg := out.Message
		if msg == "" {
			msg = out.Code
		}
		return nil, fmt.Errorf("千问图像生成失败: %s", msg)
	}
	result := &ImageResult{}
	for _, choice := range out.Output.Choices {
		for _, item := range choice.Message.Content {
			if item.Image == "" {
				continue
			}
			data, mime, err := downloadImage(ctx, item.Image)
			if err != nil {
				return nil, err
			}
			result.Outputs = append(result.Outputs, ImageOutput{URL: item.Image, Data: data, Mime: mime})
		}
	}
	if len(result.Outputs) == 0 {
		return nil, fmt.Errorf("千问图像生成未返回图像")
	}
	return result, nil
}

// submitTask 提交异步生图任务，返回上游任务 ID。
func (d *dashscopeImage) submitTask(ctx context.Context, submitURL string, submitBody map[string]any) (string, error) {
	var submitted struct {
		Output struct {
			TaskID string `json:"task_id"`
		} `json:"output"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	rawSubmit, _ := json.Marshal(submitBody)
	resp, err := doUpstream(ctx, func() (*http.Request, error) {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, submitURL, bytes.NewReader(rawSubmit))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("X-DashScope-Async", "enable")
		if d.apiKey != "" {
			httpReq.Header.Set("Authorization", "Bearer "+d.apiKey)
		}
		return httpReq, nil
	})
	if err != nil {
		return "", err
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("上游返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	if err := json.Unmarshal(payload, &submitted); err != nil {
		return "", err
	}
	if submitted.Output.TaskID == "" {
		if submitted.Message != "" {
			return "", fmt.Errorf("万相生图失败: %s", submitted.Message)
		}
		return "", fmt.Errorf("万相生图未返回任务 ID")
	}
	return submitted.Output.TaskID, nil
}

// pollTask 轮询上游任务直到完成，兼容文生图与图像编辑两种返回结构。
func (d *dashscopeImage) pollTask(ctx context.Context, taskID string) (*ImageResult, error) {
	base := d.nativeBase()
	deadline := time.Now().Add(3 * time.Minute)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("万相生图超时，请稍后在资产列表查看结果")
		}
		var queried struct {
			Output struct {
				TaskStatus string `json:"task_status"`
				Message    string `json:"message"`
				Results    []struct {
					URL string `json:"url"`
				} `json:"results"`
				Choices []struct {
					Message struct {
						Content []struct {
							Image string `json:"image"`
						} `json:"content"`
					} `json:"message"`
				} `json:"choices"`
			} `json:"output"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if err := d.doJSON(ctx, http.MethodGet, base+"/api/v1/tasks/"+taskID, nil, &queried); err != nil {
			return nil, err
		}
		switch strings.ToUpper(queried.Output.TaskStatus) {
		case "SUCCEEDED":
			urls := make([]string, 0, 4)
			for _, item := range queried.Output.Results {
				if item.URL != "" {
					urls = append(urls, item.URL)
				}
			}
			for _, choice := range queried.Output.Choices {
				for _, content := range choice.Message.Content {
					if content.Image != "" {
						urls = append(urls, content.Image)
					}
				}
			}
			result := &ImageResult{}
			for _, rawURL := range urls {
				data, mime, err := downloadImage(ctx, rawURL)
				if err != nil {
					return nil, err
				}
				result.Outputs = append(result.Outputs, ImageOutput{URL: rawURL, Data: data, Mime: mime})
			}
			if len(result.Outputs) == 0 {
				return nil, fmt.Errorf("万相生图未返回图像")
			}
			return result, nil
		case "FAILED", "CANCELED", "UNKNOWN":
			msg := queried.Output.Message
			if msg == "" {
				msg = queried.Message
			}
			if msg == "" {
				msg = "任务状态 " + queried.Output.TaskStatus
			}
			return nil, fmt.Errorf("万相生图失败: %s", msg)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// downloadImage 下载厂商返回的图片地址，限制 20MB。
func downloadImage(ctx context.Context, url string) ([]byte, string, error) {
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
		return nil, "", fmt.Errorf("下载生成图片失败: 上游返回 %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return nil, "", err
	}
	mime := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if mime == "" {
		mime = "image/png"
	}
	if i := strings.Index(mime, ";"); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	return data, mime, nil
}
