package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// minimaxClient MiniMax 原生接口公共部分。
// 配置的 baseURL 形如 https://api.minimax.cn/v1，各能力路径直接拼接。
type minimaxClient struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (c minimaxClient) url(path string) string {
	base := strings.TrimRight(strings.TrimSpace(c.baseURL), "/")
	if base == "" {
		base = "https://api.minimax.chat/v1"
	}
	if ep := strings.TrimSpace(c.endpoint); ep != "" {
		if strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
			return ep
		}
		return base + "/" + strings.TrimPrefix(ep, "/")
	}
	return base + path
}

// post 发起 JSON 请求并返回原始响应体。
func (c minimaxClient) post(ctx context.Context, path string, body map[string]any) ([]byte, error) {
	for k, v := range c.params {
		if _, exists := body[k]; !exists {
			body[k] = v
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url(path), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("MiniMax 请求失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("MiniMax 响应读取失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("MiniMax 返回 %d：%s", resp.StatusCode, minimaxErrorText(payload))
	}
	return payload, nil
}

// minimaxErrorText 提取 base_resp 中的错误信息。
func minimaxErrorText(payload []byte) string {
	var env struct {
		BaseResp minimaxBaseResp `json:"base_resp"`
	}
	_ = json.Unmarshal(payload, &env)
	if env.BaseResp.StatusMsg != "" {
		return fmt.Sprintf("%s（%d）", env.BaseResp.StatusMsg, env.BaseResp.StatusCode)
	}
	snippet := strings.TrimSpace(string(payload))
	if len(snippet) > 300 {
		snippet = snippet[:300]
	}
	return snippet
}

// checkBaseResp 校验业务错误码，0 表示成功。
func checkBaseResp(payload []byte) error {
	var env struct {
		BaseResp minimaxBaseResp `json:"base_resp"`
	}
	if err := json.Unmarshal(payload, &env); err != nil {
		return nil
	}
	if env.BaseResp.StatusCode != 0 {
		return fmt.Errorf("MiniMax 业务错误：%s（%d）", env.BaseResp.StatusMsg, env.BaseResp.StatusCode)
	}
	return nil
}

// minimaxImage MiniMax 海螺生图。
type minimaxImage struct {
	minimaxClient
}

func (p *minimaxImage) Name() string { return "minimax" }

// minimaxAspectRatio 把平台尺寸归一化为 MiniMax 画幅比例。
func minimaxAspectRatio(size string) string {
	s := strings.ToLower(strings.TrimSpace(size))
	if s == "" {
		return "1:1"
	}
	if strings.Contains(s, ":") {
		return s
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == 'x' || r == '*' || r == '×' })
	if len(parts) != 2 {
		return "1:1"
	}
	w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || w <= 0 || h <= 0 {
		return "1:1"
	}
	switch ratio := float64(w) / float64(h); {
	case ratio >= 1.7:
		return "16:9"
	case ratio >= 1.4:
		return "3:2"
	case ratio >= 1.15:
		return "4:3"
	case ratio <= 0.6:
		return "9:16"
	case ratio <= 0.72:
		return "2:3"
	case ratio <= 0.87:
		return "3:4"
	}
	return "1:1"
}

func (p *minimaxImage) Generate(ctx context.Context, req ImageRequest) (*ImageResult, error) {
	n := req.N
	if n <= 0 {
		n = 1
	}
	if n > 9 {
		n = 9
	}
	refs := imageRefsOf(req)
	// H3 系列使用新一代图像接口，其余（image-01 等）走 /image_generation。
	if strings.Contains(strings.ToLower(req.Model), "h3") {
		body := map[string]any{
			"model":           req.Model,
			"prompt":          req.Prompt,
			"n":               n,
			"response_format": "url",
		}
		if subject := minimaxSubjectRef(refs); subject != nil {
			body["subject_reference"] = subject
		}
		payload, err := p.post(ctx, "/images/generations", body)
		if err != nil {
			return nil, err
		}
		if err := checkBaseResp(payload); err != nil {
			return nil, err
		}
		return parseMinimaxImages(payload)
	}
	body := map[string]any{
		"model":            req.Model,
		"prompt":           req.Prompt,
		"response_format":  "url",
		"aspect_ratio":     minimaxAspectRatio(req.Size),
		"n":                n,
		"prompt_optimizer": true,
	}
	// image-01 通过 subject_reference 支持角色参考图。
	if subject := minimaxSubjectRef(refs); subject != nil {
		body["subject_reference"] = subject
	}
	payload, err := p.post(ctx, "/image_generation", body)
	if err != nil {
		return nil, err
	}
	if err := checkBaseResp(payload); err != nil {
		return nil, err
	}
	return parseMinimaxImages(payload)
}

// minimaxSubjectRef 把参考图转成 MiniMax 角色参考结构，无参考图返回 nil。
func minimaxSubjectRef(refs []string) []map[string]any {
	if len(refs) == 0 {
		return nil
	}
	return []map[string]any{{"type": "character", "image_file": refs[0]}}
}

// parseMinimaxImages 解析 MiniMax 图像响应，兼容对象与数组两种 data 结构。
func parseMinimaxImages(payload []byte) (*ImageResult, error) {
	var out struct {
		Data struct {
			ImageURLs   []string `json:"image_urls"`
			ImageBase64 []string `json:"image_base64"`
		} `json:"data"`
	}
	result := &ImageResult{}
	if err := json.Unmarshal(payload, &out); err == nil {
		for _, url := range out.Data.ImageURLs {
			if strings.TrimSpace(url) != "" {
				result.Outputs = append(result.Outputs, ImageOutput{URL: url, Mime: "image/jpeg"})
			}
		}
		for _, b64 := range out.Data.ImageBase64 {
			if data, err := base64.StdEncoding.DecodeString(b64); err == nil && len(data) > 0 {
				result.Outputs = append(result.Outputs, ImageOutput{Data: data, Mime: "image/jpeg"})
			}
		}
	}
	if len(result.Outputs) > 0 {
		return result, nil
	}
	// 新一代接口返回 data 数组：data[].url / data[].b64_json。
	var list struct {
		Data []struct {
			URL     string `json:"url"`
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &list); err != nil {
		return nil, fmt.Errorf("MiniMax 生图响应解析失败：%w", err)
	}
	for _, item := range list.Data {
		if strings.TrimSpace(item.URL) != "" {
			result.Outputs = append(result.Outputs, ImageOutput{URL: item.URL, Mime: "image/jpeg"})
			continue
		}
		if data := decodeBase64Audio(item.B64JSON); len(data) > 0 {
			result.Outputs = append(result.Outputs, ImageOutput{Data: data, Mime: "image/jpeg"})
		}
	}
	if len(result.Outputs) == 0 {
		return nil, fmt.Errorf("MiniMax 未返回图像")
	}
	return result, nil
}

// minimaxTTS MiniMax 语音合成（T2A v2），返回 hex 编码音频。
type minimaxTTS struct {
	minimaxClient
}

func (p *minimaxTTS) Name() string { return "minimax" }

func (p *minimaxTTS) Speech(ctx context.Context, req SpeechRequest) (*SpeechResult, error) {
	voice := strings.TrimSpace(req.Voice)
	if voice == "" || voice == "alloy" {
		voice = "male-qn-qingse"
	}
	format := strings.TrimSpace(req.Format)
	if format == "" {
		format = "mp3"
	}
	body := map[string]any{
		"model":  req.Model,
		"text":   req.Input,
		"stream": false,
		"voice_setting": map[string]any{
			"voice_id": voice,
			"speed":    1,
			"vol":      1,
			"pitch":    0,
		},
		"audio_setting": map[string]any{
			"sample_rate": 32000,
			"bitrate":     128000,
			"format":      format,
			"channel":     1,
		},
		"output_format": "hex",
	}
	payload, err := p.post(ctx, "/t2a_v2", body)
	if err != nil {
		return nil, err
	}
	if err := checkBaseResp(payload); err != nil {
		return nil, err
	}
	var out struct {
		Data struct {
			Audio  string `json:"audio"`
			Status int    `json:"status"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("MiniMax 语音响应解析失败：%w", err)
	}
	data, err := hex.DecodeString(strings.TrimSpace(out.Data.Audio))
	if err != nil || len(data) == 0 {
		return nil, fmt.Errorf("MiniMax 语音合成失败：未返回有效音频")
	}
	return &SpeechResult{Data: data, Mime: audioMimeOf(format)}, nil
}

// audioMimeOf 按扩展名给出音频 MIME。
func audioMimeOf(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "wav":
		return "audio/wav"
	case "ogg":
		return "audio/ogg"
	case "flac":
		return "audio/flac"
	case "aac":
		return "audio/aac"
	default:
		return "audio/mpeg"
	}
}

// minimaxMusic MiniMax 音乐生成。
type minimaxMusic struct {
	minimaxClient
}

func (p *minimaxMusic) Name() string { return "minimax" }

func (p *minimaxMusic) GenerateMusic(ctx context.Context, req MusicRequest) (*MusicResult, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("MiniMax 音乐生成失败：提示词不能为空")
	}
	if style := strings.TrimSpace(req.Style); style != "" {
		prompt = prompt + "，风格：" + style
	}
	body := map[string]any{
		"model":         req.Model,
		"prompt":        prompt,
		"stream":        false,
		"output_format": "hex",
		"audio_setting": map[string]any{
			"sample_rate": 44100,
			"bitrate":     256000,
			"format":      "mp3",
		},
	}
	if req.Instrumental {
		body["is_instrumental"] = true
	}
	payload, err := p.post(ctx, "/music_generation", body)
	if err != nil {
		return nil, err
	}
	if err := checkBaseResp(payload); err != nil {
		return nil, err
	}
	var out struct {
		Data struct {
			Audio    string `json:"audio"`
			AudioURL string `json:"audio_url"`
			Status   int    `json:"status"`
		} `json:"data"`
		ExtraInfo struct {
			MusicDuration int `json:"music_duration"`
		} `json:"extra_info"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("MiniMax 音乐响应解析失败：%w", err)
	}
	duration := out.ExtraInfo.MusicDuration / 1000
	if duration <= 0 {
		duration = req.Duration
	}
	if data, err := hex.DecodeString(strings.TrimSpace(out.Data.Audio)); err == nil && len(data) > 0 {
		return &MusicResult{Data: data, Mime: "audio/mpeg", Duration: duration}, nil
	}
	if strings.TrimSpace(out.Data.AudioURL) != "" {
		client := httpClient
		resp, err := client.Get(out.Data.AudioURL)
		if err != nil {
			return nil, fmt.Errorf("MiniMax 音乐下载失败：%w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("MiniMax 音乐下载失败（%d）", resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 60<<20))
		if err != nil {
			return nil, fmt.Errorf("MiniMax 音乐读取失败：%w", err)
		}
		return &MusicResult{Data: data, Mime: "audio/mpeg", Duration: duration}, nil
	}
	return nil, fmt.Errorf("MiniMax 音乐生成失败：未返回音频")
}

// minimaxVoiceClone MiniMax 音色复刻：先上传样音拿 file_id，再注册音色。
type minimaxVoiceClone struct {
	minimaxClient
}

func (p *minimaxVoiceClone) Name() string { return "minimax" }

func (p *minimaxVoiceClone) CloneVoice(ctx context.Context, req VoiceCloneRequest) (*VoiceCloneResult, error) {
	fileID, err := p.upload(ctx, req)
	if err != nil {
		return nil, err
	}
	voiceID := "csvoice" + strconv.FormatInt(time.Now().UnixNano(), 36)
	body := map[string]any{"file_id": fileID, "voice_id": voiceID}
	// 复刻接口的 model 需为语音合成模型；目录里的「音色复刻」是能力模型，不能透传。
	targetModel := strings.TrimSpace(req.TargetModel)
	if !strings.HasPrefix(strings.ToLower(targetModel), "speech") {
		targetModel = strings.TrimSpace(req.Model)
	}
	if strings.HasPrefix(strings.ToLower(targetModel), "speech") {
		body["model"] = targetModel
	}
	if text := strings.TrimSpace(req.Text); text != "" {
		body["text"] = text
	}
	payload, err := p.post(ctx, "/voice_clone", body)
	if err != nil {
		return nil, err
	}
	if err := checkBaseResp(payload); err != nil {
		return nil, err
	}
	var out struct {
		VoiceID string `json:"voice_id"`
	}
	_ = json.Unmarshal(payload, &out)
	if strings.TrimSpace(out.VoiceID) != "" {
		voiceID = out.VoiceID
	}
	return &VoiceCloneResult{VoiceID: voiceID, Provider: "minimax", TargetModel: strings.TrimSpace(req.TargetModel)}, nil
}

// DesignVoice MiniMax 音色设计：根据文字描述生成音色并返回试听音频。
func (p *minimaxVoiceClone) DesignVoice(ctx context.Context, req VoiceDesignRequest) (*VoiceDesignResult, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("请输入音色描述")
	}
	body := map[string]any{"prompt": prompt}
	if preview := strings.TrimSpace(req.PreviewText); preview != "" {
		body["preview_text"] = preview
	}
	payload, err := p.post(ctx, "/voice_design", body)
	if err != nil {
		return nil, err
	}
	if err := checkBaseResp(payload); err != nil {
		return nil, err
	}
	var out struct {
		VoiceID    string `json:"voice_id"`
		TrialAudio string `json:"trial_audio"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("音色设计响应解析失败：%w", err)
	}
	if strings.TrimSpace(out.VoiceID) == "" {
		return nil, fmt.Errorf("音色设计失败：未返回 voice_id")
	}
	var audio []byte
	if raw, err := hex.DecodeString(strings.TrimSpace(out.TrialAudio)); err == nil && len(raw) > 0 {
		audio = raw
	}
	mime := "audio/mpeg"
	if len(audio) >= 12 && string(audio[:4]) == "RIFF" && string(audio[8:12]) == "WAVE" {
		mime = "audio/wav"
	}
	return &VoiceDesignResult{
		VoiceID: out.VoiceID, Provider: "minimax", TargetModel: strings.TrimSpace(req.TargetModel),
		PreviewAudio: audio, PreviewMime: mime,
	}, nil
}

// upload 上传样音，返回 MiniMax file_id。
func (p *minimaxVoiceClone) upload(ctx context.Context, req VoiceCloneRequest) (string, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("purpose", "voice_clone")
	part, err := writer.CreateFormFile("file", req.Filename)
	if err != nil {
		return "", fmt.Errorf("MiniMax 样音打包失败：%w", err)
	}
	if _, err := part.Write(req.Audio); err != nil {
		return "", fmt.Errorf("MiniMax 样音打包失败：%w", err)
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url("/files/upload"), &buf)
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("MiniMax 样音上传失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("MiniMax 样音上传响应读取失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("MiniMax 样音上传失败（%d）：%s", resp.StatusCode, minimaxErrorText(payload))
	}
	if err := checkBaseResp(payload); err != nil {
		return "", err
	}
	var out struct {
		File struct {
			FileID json.Number `json:"file_id"`
		} `json:"file"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return "", fmt.Errorf("MiniMax 样音上传响应解析失败：%w", err)
	}
	if strings.TrimSpace(out.File.FileID.String()) == "" {
		return "", fmt.Errorf("MiniMax 样音上传失败：未返回 file_id")
	}
	return out.File.FileID.String(), nil
}

// minimaxASR MiniMax 语音识别：multipart 上传音频到 /speech_to_text。
type minimaxASR struct {
	minimaxClient
}

func (p *minimaxASR) Name() string { return "minimax" }

func (p *minimaxASR) Transcribe(ctx context.Context, req TranscriptionRequest) (*TranscriptionResult, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "asr-1.0"
	}
	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "audio.mp3"
	}
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("model", model)
	_ = writer.WriteField("response_format", "json")
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return nil, fmt.Errorf("MiniMax 音频打包失败：%w", err)
	}
	if _, err := part.Write(req.Data); err != nil {
		return nil, fmt.Errorf("MiniMax 音频打包失败：%w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url("/speech_to_text"), &buf)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	if language := strings.TrimSpace(req.Language); language != "" {
		httpReq.Header.Set("language", language)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("MiniMax 语音识别失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("MiniMax 语音识别响应读取失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("MiniMax 语音识别失败（%d）：%s", resp.StatusCode, minimaxErrorText(payload))
	}
	var out struct {
		Text     string  `json:"text"`
		Duration float64 `json:"duration"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("MiniMax 语音识别响应解析失败：%w", err)
	}
	if strings.TrimSpace(out.Text) == "" {
		return nil, fmt.Errorf("MiniMax 语音识别失败：未返回文本")
	}
	return &TranscriptionResult{Text: strings.TrimSpace(out.Text), Duration: out.Duration}, nil
}
