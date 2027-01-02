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
	"strings"
	"time"
)

// dashscopeASR 阿里云百炼语音识别。
// DashScope 的 OpenAI 兼容模式没有 /audio/transcriptions 路由，
// 这里改走原生接口：短音频同步识别（multimodal-generation），
// 长音频/文件转写（-filetrans）通过临时文件上传 + 异步任务 + 结果下载。
type dashscopeASR struct {
	baseURL string
	apiKey  string
	// endpoint 可选，覆盖原生 API 根地址（如专属域名或自定义网关）。
	endpoint string
	params   map[string]any
}

func (d *dashscopeASR) Name() string { return "dashscope-asr" }

// apiBase 从兼容模式地址还原原生 API 根地址。
func (d *dashscopeASR) apiBase() string {
	base := strings.TrimRight(strings.TrimSpace(d.endpoint), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(d.baseURL), "/")
	}
	if base == "" {
		base = "https://dashscope.aliyuncs.com"
	}
	for _, suffix := range []string{"/compatible-mode/v1", "/compatible-mode", "/api/v1"} {
		if strings.HasSuffix(base, suffix) {
			base = strings.TrimSuffix(base, suffix)
			break
		}
	}
	return strings.TrimRight(base, "/")
}

func (d *dashscopeASR) apiURL(path string) string {
	return d.apiBase() + path
}

func (d *dashscopeASR) Transcribe(ctx context.Context, req TranscriptionRequest) (*TranscriptionResult, error) {
	if len(req.Data) == 0 {
		return nil, fmt.Errorf("音频内容不能为空")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "qwen-audio-3.1-asr-flash"
	}
	if strings.Contains(strings.ToLower(model), "filetrans") {
		return d.transcribeFiletrans(ctx, model, req)
	}
	return d.transcribeSync(ctx, model, req)
}

// uploadTemp 上传音频到百炼临时存储，返回 oss:// 临时地址（需配合 X-DashScope-OssResourceResolve: enable）。
func (d *dashscopeASR) uploadTemp(ctx context.Context, model, filename string, data []byte) (string, error) {
	if strings.TrimSpace(d.apiKey) == "" {
		return "", fmt.Errorf("阿里云百炼未配置 API Key")
	}
	query := url.Values{}
	query.Set("action", "getPolicy")
	query.Set("model", model)
	policyReq, err := http.NewRequestWithContext(ctx, http.MethodGet, d.apiURL("/api/v1/uploads")+"?"+query.Encode(), nil)
	if err != nil {
		return "", err
	}
	policyReq.Header.Set("Authorization", "Bearer "+d.apiKey)
	policyReq.Header.Set("Content-Type", "application/json")
	policyResp, err := httpClient.Do(policyReq)
	if err != nil {
		return "", fmt.Errorf("百炼临时文件凭证获取失败：%w", err)
	}
	policyBody, _ := io.ReadAll(io.LimitReader(policyResp.Body, 1<<20))
	policyResp.Body.Close()
	if policyResp.StatusCode < 200 || policyResp.StatusCode >= 300 {
		return "", fmt.Errorf("百炼临时文件凭证获取失败（%d）：%s", policyResp.StatusCode, strings.TrimSpace(string(policyBody)))
	}
	var policyOut struct {
		Data struct {
			UploadDir           string `json:"upload_dir"`
			OSSAccessKeyID      string `json:"oss_access_key_id"`
			Signature           string `json:"signature"`
			Policy              string `json:"policy"`
			XOSSMetaObjectACL   string `json:"x_oss_object_acl"`
			XOSSForbidOverwrite string `json:"x_oss_forbid_overwrite"`
			UploadHost          string `json:"upload_host"`
		} `json:"data"`
	}
	if err := json.Unmarshal(policyBody, &policyOut); err != nil {
		return "", fmt.Errorf("百炼临时文件凭证解析失败：%w", err)
	}
	policy := policyOut.Data
	if strings.TrimSpace(policy.UploadHost) == "" || strings.TrimSpace(policy.UploadDir) == "" {
		return "", fmt.Errorf("百炼临时文件凭证缺少上传地址：%s", strings.TrimSpace(string(policyBody)))
	}
	name := strings.TrimSpace(filename)
	if name == "" {
		name = "audio.wav"
	}
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	key := strings.TrimRight(policy.UploadDir, "/") + "/" + name

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	fields := [][2]string{
		{"OSSAccessKeyId", policy.OSSAccessKeyID},
		{"Signature", policy.Signature},
		{"policy", policy.Policy},
		{"x-oss-object-acl", policy.XOSSMetaObjectACL},
		{"x-oss-forbid-overwrite", policy.XOSSForbidOverwrite},
		{"key", key},
		{"success_action_status", "200"},
	}
	for _, f := range fields {
		if err := writer.WriteField(f[0], f[1]); err != nil {
			return "", err
		}
	}
	part, err := writer.CreateFormFile("file", name)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	uploadReq, err := http.NewRequestWithContext(ctx, http.MethodPost, policy.UploadHost, &buf)
	if err != nil {
		return "", err
	}
	uploadReq.Header.Set("Content-Type", writer.FormDataContentType())
	uploadResp, err := httpClient.Do(uploadReq)
	if err != nil {
		return "", fmt.Errorf("百炼临时文件上传失败：%w", err)
	}
	uploadBody, _ := io.ReadAll(io.LimitReader(uploadResp.Body, 1<<20))
	uploadResp.Body.Close()
	if uploadResp.StatusCode < 200 || uploadResp.StatusCode >= 300 {
		return "", fmt.Errorf("百炼临时文件上传失败（%d）：%s", uploadResp.StatusCode, strings.TrimSpace(string(uploadBody)))
	}
	return "oss://" + key, nil
}

func dashscopeJSONRequest(ctx context.Context, method, target, apiKey string, payload any, async bool) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if async {
		req.Header.Set("X-DashScope-Async", "enable")
	}
	req.Header.Set("X-DashScope-OssResourceResolve", "enable")
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, data, nil
}

// transcribeFiletrans 异步文件转写：上传临时文件 -> 提交任务 -> 轮询 -> 下载转写 JSON。
func (d *dashscopeASR) transcribeFiletrans(ctx context.Context, model string, req TranscriptionRequest) (*TranscriptionResult, error) {
	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "audio.wav"
	}
	fileURL, err := d.uploadTemp(ctx, model, filename, req.Data)
	if err != nil {
		return nil, err
	}
	parameters := map[string]any{}
	if lang := normalizeDashScopeLanguage(req.Language); lang != "" {
		parameters["language_hints"] = []string{lang}
	}
	submit := map[string]any{
		"model":      model,
		"input":      map[string]any{"file_urls": []string{fileURL}},
		"parameters": parameters,
	}
	status, body, err := dashscopeJSONRequest(ctx, http.MethodPost, d.apiURL("/api/v1/services/audio/asr/transcription"), d.apiKey, submit, true)
	if err != nil {
		return nil, fmt.Errorf("百炼文件转写任务提交失败：%w", err)
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("百炼文件转写任务提交失败（%d）：%s", status, strings.TrimSpace(string(body)))
	}
	var submitOut struct {
		Output struct {
			TaskID     string `json:"task_id"`
			TaskStatus string `json:"task_status"`
			Code       string `json:"code"`
			Message    string `json:"message"`
		} `json:"output"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &submitOut); err != nil {
		return nil, fmt.Errorf("百炼文件转写任务响应解析失败：%w", err)
	}
	taskID := strings.TrimSpace(submitOut.Output.TaskID)
	if taskID == "" {
		msg := strings.TrimSpace(submitOut.Output.Message)
		if msg == "" {
			msg = strings.TrimSpace(submitOut.Message)
		}
		if msg == "" {
			msg = strings.TrimSpace(string(body))
		}
		return nil, fmt.Errorf("百炼文件转写任务提交失败：%s", msg)
	}

	type taskResult struct {
		SubtaskStatus    string `json:"subtask_status"`
		TranscriptionURL string `json:"transcription_url"`
		FileURL          string `json:"file_url"`
		Code             string `json:"code"`
		Message          string `json:"message"`
	}
	var taskOut struct {
		Output struct {
			TaskID     string       `json:"task_id"`
			TaskStatus string       `json:"task_status"`
			Code       string       `json:"code"`
			Message    string       `json:"message"`
			Results    []taskResult `json:"results"`
		} `json:"output"`
	}
	queryURL := d.apiURL("/api/v1/tasks/" + url.PathEscape(taskID))
	var transcriptionURL string
	deadline := time.Now().Add(110 * time.Second)
	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("百炼文件转写任务超时（task_id=%s）", taskID)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(1500 * time.Millisecond):
		}
		qStatus, qBody, err := dashscopeJSONRequest(ctx, http.MethodGet, queryURL, d.apiKey, nil, false)
		if err != nil {
			return nil, fmt.Errorf("百炼文件转写任务查询失败：%w", err)
		}
		if qStatus < 200 || qStatus >= 300 {
			return nil, fmt.Errorf("百炼文件转写任务查询失败（%d）：%s", qStatus, strings.TrimSpace(string(qBody)))
		}
		taskOut.Output.TaskStatus = ""
		taskOut.Output.Results = nil
		if err := json.Unmarshal(qBody, &taskOut); err != nil {
			return nil, fmt.Errorf("百炼文件转写任务查询响应解析失败：%w", err)
		}
		state := strings.ToUpper(strings.TrimSpace(taskOut.Output.TaskStatus))
		switch state {
		case "PENDING", "RUNNING":
			continue
		case "SUCCEEDED":
			for _, item := range taskOut.Output.Results {
				if strings.EqualFold(strings.TrimSpace(item.SubtaskStatus), "SUCCEEDED") && strings.TrimSpace(item.TranscriptionURL) != "" {
					transcriptionURL = strings.TrimSpace(item.TranscriptionURL)
					break
				}
			}
			if transcriptionURL == "" {
				detail := strings.TrimSpace(taskOut.Output.Message)
				for _, item := range taskOut.Output.Results {
					if msg := strings.TrimSpace(item.Message); msg != "" {
						detail = msg
						break
					}
				}
				if detail == "" {
					detail = strings.TrimSpace(string(qBody))
				}
				return nil, fmt.Errorf("百炼文件转写子任务失败：%s", detail)
			}
		case "FAILED", "CANCELED", "UNKNOWN":
			detail := strings.TrimSpace(taskOut.Output.Message)
			if detail == "" {
				detail = strings.TrimSpace(taskOut.Output.Code)
			}
			if detail == "" {
				detail = strings.TrimSpace(string(qBody))
			}
			return nil, fmt.Errorf("百炼文件转写任务失败（%s）：%s", state, detail)
		default:
			continue
		}
		break
	}

	resultReq, err := http.NewRequestWithContext(ctx, http.MethodGet, transcriptionURL, nil)
	if err != nil {
		return nil, err
	}
	resultResp, err := httpClient.Do(resultReq)
	if err != nil {
		return nil, fmt.Errorf("下载百炼转写结果失败：%w", err)
	}
	resultBody, _ := io.ReadAll(io.LimitReader(resultResp.Body, 20<<20))
	resultResp.Body.Close()
	if resultResp.StatusCode < 200 || resultResp.StatusCode >= 300 {
		return nil, fmt.Errorf("下载百炼转写结果失败（%d）：%s", resultResp.StatusCode, strings.TrimSpace(string(resultBody)))
	}
	return parseDashScopeTranscriptJSON(resultBody)
}

func parseDashScopeTranscriptJSON(raw []byte) (*TranscriptionResult, error) {
	var out struct {
		Properties struct {
			OriginalDurationMs float64 `json:"original_duration_in_milliseconds"`
		} `json:"properties"`
		Transcripts []struct {
			Text         string  `json:"text"`
			ContentDurMs float64 `json:"content_duration_in_milliseconds"`
			Sentences    []struct {
				BeginTime float64 `json:"begin_time"`
				EndTime   float64 `json:"end_time"`
				Text      string  `json:"text"`
				Words     []struct {
					BeginTime float64 `json:"begin_time"`
					EndTime   float64 `json:"end_time"`
					Text      string  `json:"text"`
				} `json:"words"`
			} `json:"sentences"`
		} `json:"transcripts"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析百炼转写结果失败：%w", err)
	}
	if len(out.Transcripts) == 0 {
		return nil, fmt.Errorf("百炼未返回转写结果")
	}
	tr := out.Transcripts[0]
	result := &TranscriptionResult{}
	for _, s := range tr.Sentences {
		text := strings.TrimSpace(s.Text)
		if text == "" {
			continue
		}
		start, end := s.BeginTime/1000, s.EndTime/1000
		if end <= start && len(s.Words) > 0 {
			start = s.Words[0].BeginTime / 1000
			end = s.Words[len(s.Words)-1].EndTime / 1000
		}
		if end <= start {
			continue
		}
		result.Segments = append(result.Segments, TranscriptionSegment{Start: start, End: end, Text: text})
	}
	result.Text = strings.TrimSpace(tr.Text)
	if result.Text == "" && len(result.Segments) > 0 {
		parts := make([]string, 0, len(result.Segments))
		for _, seg := range result.Segments {
			parts = append(parts, seg.Text)
		}
		result.Text = strings.Join(parts, " ")
	}
	if result.Text == "" {
		return nil, fmt.Errorf("百炼未返回转写文本")
	}
	switch {
	case out.Properties.OriginalDurationMs > 0:
		result.Duration = out.Properties.OriginalDurationMs / 1000
	case tr.ContentDurMs > 0:
		result.Duration = tr.ContentDurMs / 1000
	case len(result.Segments) > 0:
		result.Duration = result.Segments[len(result.Segments)-1].End
	}
	return result, nil
}

// transcribeSync 同步短音频识别（qwen-audio-3.1-asr-flash 等）。
func (d *dashscopeASR) transcribeSync(ctx context.Context, model string, req TranscriptionRequest) (*TranscriptionResult, error) {
	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "audio.wav"
	}
	fileURL, err := d.uploadTemp(ctx, model, filename, req.Data)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"model": model,
		"input": map[string]any{
			"messages": []any{
				map[string]any{
					"role": "user",
					"content": []any{
						map[string]any{
							"type":        "input_audio",
							"input_audio": map[string]any{"data": fileURL},
						},
					},
				},
			},
		},
		"parameters": map[string]any{"format": "wav", "sample_rate": "16000"},
	}
	status, body, err := dashscopeJSONRequest(ctx, http.MethodPost, d.apiURL("/api/v1/services/aigc/multimodal-generation/generation"), d.apiKey, payload, false)
	if err != nil {
		return nil, fmt.Errorf("百炼语音识别请求失败：%w", err)
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("百炼语音识别失败（%d）：%s", status, strings.TrimSpace(string(body)))
	}
	type sentenceItem struct {
		BeginTime float64 `json:"begin_time"`
		EndTime   float64 `json:"end_time"`
		Text      string  `json:"text"`
	}
	var out struct {
		Output struct {
			Text      string         `json:"text"`
			Sentence  sentenceItem   `json:"sentence"`
			Sentences []sentenceItem `json:"sentences"`
		} `json:"output"`
		// qwen-audio-4-asr 在响应顶层返回 sentence / text / usage。
		Text      string         `json:"text"`
		Sentence  sentenceItem   `json:"sentence"`
		Sentences []sentenceItem `json:"sentences"`
		Usage     struct {
			Duration float64 `json:"duration"`
		} `json:"usage"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("解析百炼语音识别结果失败：%w", err)
	}
	sentences := out.Output.Sentences
	if len(sentences) == 0 {
		sentences = out.Sentences
	}
	if len(sentences) == 0 && strings.TrimSpace(out.Output.Sentence.Text) != "" {
		sentences = []sentenceItem{out.Output.Sentence}
	}
	if len(sentences) == 0 && strings.TrimSpace(out.Sentence.Text) != "" {
		sentences = []sentenceItem{out.Sentence}
	}
	text := strings.TrimSpace(out.Output.Text)
	if text == "" {
		text = strings.TrimSpace(out.Text)
	}
	result := &TranscriptionResult{Text: text}
	for _, s := range sentences {
		itemText := strings.TrimSpace(s.Text)
		start, end := s.BeginTime/1000, s.EndTime/1000
		if itemText == "" || end <= start {
			continue
		}
		result.Segments = append(result.Segments, TranscriptionSegment{Start: start, End: end, Text: itemText})
	}
	if result.Text == "" && len(result.Segments) > 0 {
		parts := make([]string, 0, len(result.Segments))
		for _, seg := range result.Segments {
			parts = append(parts, seg.Text)
		}
		result.Text = strings.Join(parts, " ")
	}
	if result.Text == "" {
		msg := strings.TrimSpace(out.Message)
		if msg == "" {
			msg = strings.TrimSpace(string(body))
		}
		return nil, fmt.Errorf("百炼未返回转写文本：%s", msg)
	}
	if out.Usage.Duration > 0 {
		result.Duration = out.Usage.Duration
	} else if len(result.Segments) > 0 {
		result.Duration = result.Segments[len(result.Segments)-1].End
	}
	return result, nil
}

func normalizeDashScopeLanguage(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	switch {
	case lang == "":
		return ""
	case strings.HasPrefix(lang, "zh") || strings.Contains(lang, "chinese"):
		return "zh"
	case strings.HasPrefix(lang, "en") || strings.Contains(lang, "english"):
		return "en"
	case strings.HasPrefix(lang, "ja") || strings.Contains(lang, "japanese"):
		return "ja"
	case strings.HasPrefix(lang, "ko") || strings.Contains(lang, "korean"):
		return "ko"
	default:
		return lang
	}
}
