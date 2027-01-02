package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	livePortraitVideoPath     = "/api/v1/services/aigc/image2video/video-synthesis"
	livePortraitDetectPath    = "/api/v1/services/aigc/image2video/face-detect"
	livePortraitTaskQueryFmt  = "/api/v1/tasks/%s"
	livePortraitMaxAudioBytes = 15 << 20
	livePortraitDetectTTL     = 6 * time.Hour
)

var livePortraitParamKeys = map[string]bool{
	"template_id":         true,
	"eye_move_freq":       true,
	"video_fps":           true,
	"mouth_move_strength": true,
	"paste_back":          true,
	"head_move_strength":  true,
}

// dashscopeLivePortrait 阿里云百炼灵动人像 LivePortrait 数字人适配器。
// 异步提交单图 + 音频（文本驱动时由平台先合成音频）生成口播视频，再轮询任务结果下载视频。
type dashscopeLivePortrait struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (p *dashscopeLivePortrait) Name() string { return "dashscope-liveportrait" }

func isAliyunMaasURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.Contains(lower, "dashscope.aliyuncs.com") || strings.Contains(lower, "maas.aliyuncs.com")
}

// nativeBase 兼容模式地址去掉 /compatible-mode/v1 后缀，得到原生 OpenAPI 根地址。
func (p *dashscopeLivePortrait) nativeBase() string {
	base := strings.TrimRight(strings.TrimSpace(p.baseURL), "/")
	if base == "" {
		return "https://dashscope.aliyuncs.com"
	}
	if i := strings.Index(base, "/compatible-mode"); i >= 0 {
		base = base[:i]
	}
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(base, "/api/v1") {
		base = strings.TrimRight(strings.TrimSuffix(base, "/api/v1"), "/")
	}
	return base
}

func (p *dashscopeLivePortrait) resolveURL(ep, defPath string) string {
	ep = strings.TrimSpace(ep)
	if ep == "" {
		return p.nativeBase() + defPath
	}
	if isHTTPMediaURL(ep) {
		return ep
	}
	if !strings.HasPrefix(ep, "/") {
		ep = "/" + ep
	}
	return p.nativeBase() + ep
}

func (p *dashscopeLivePortrait) videoURL() string {
	return p.resolveURL(p.endpoint, livePortraitVideoPath)
}

func (p *dashscopeLivePortrait) detectURL() string {
	ep := ""
	if v, ok := p.params["detect_endpoint"].(string); ok {
		ep = strings.TrimSpace(v)
	}
	return p.resolveURL(ep, livePortraitDetectPath)
}

func (p *dashscopeLivePortrait) queryURL(taskID string) string {
	return p.nativeBase() + fmt.Sprintf(livePortraitTaskQueryFmt, url.PathEscape(strings.TrimSpace(taskID)))
}

func (p *dashscopeLivePortrait) bearerKey() string {
	key := strings.TrimSpace(p.apiKey)
	key = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(key, "Bearer "), "bearer "))
	return key
}

func (p *dashscopeLivePortrait) upstreamModel() string {
	if v, ok := p.params["model"].(string); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return "liveportrait"
}

func (p *dashscopeLivePortrait) detectEnabled() bool {
	if v, ok := p.params["detect"].(bool); ok {
		return v
	}
	return true
}

// GenerateDigitalHuman 提交任务并轮询，完成后下载视频字节。
func (p *dashscopeLivePortrait) GenerateDigitalHuman(ctx context.Context, req DigitalHumanRequest) (*DigitalHumanResult, error) {
	taskID, err := p.SubmitDigitalHuman(ctx, req)
	if err != nil {
		return nil, err
	}
	return p.poll(ctx, taskID, req.Duration)
}

// SubmitDigitalHuman 提交流式任务并返回上游 task_id，供中断后恢复查询。
func (p *dashscopeLivePortrait) SubmitDigitalHuman(ctx context.Context, req DigitalHumanRequest) (string, error) {
	if p.bearerKey() == "" {
		return "", fmt.Errorf("阿里云百炼未配置 API Key，请在 AI 厂商配置中填写百炼 API Key")
	}
	if req.Duration > 180 {
		return "", fmt.Errorf("阿里云 LivePortrait 单次音频最长 3 分钟，请缩短音频或分段后重试")
	}
	imageURL, imageCacheKey, err := p.prepareImage(ctx, req)
	if err != nil {
		return "", err
	}
	audioURL, err := p.prepareAudio(ctx, req)
	if err != nil {
		return "", err
	}
	if p.detectEnabled() {
		if err := p.checkFace(ctx, imageURL, imageCacheKey); err != nil {
			return "", err
		}
	}
	body := map[string]any{
		"model": p.upstreamModel(),
		"input": map[string]any{
			"image_url": imageURL,
			"audio_url": audioURL,
		},
	}
	parameters := map[string]any{}
	for k, v := range p.params {
		if livePortraitParamKeys[k] {
			parameters[k] = v
		}
	}
	if len(parameters) > 0 {
		body["parameters"] = parameters
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	status, payload, err := p.doJSON(ctx, http.MethodPost, p.videoURL(), raw, true)
	if err != nil {
		return "", fmt.Errorf("请求阿里云 LivePortrait 失败：%w", err)
	}
	if status < 200 || status >= 300 {
		return "", livePortraitHTTPError("提交数字人任务", status, payload)
	}
	var out livePortraitTaskResp
	if err := json.Unmarshal(payload, &out); err != nil {
		return "", fmt.Errorf("阿里云 LivePortrait 返回无法解析：%s", truncateRunes(string(payload), 200))
	}
	taskID := strings.TrimSpace(out.Output.TaskID)
	if taskID == "" {
		if msg := livePortraitOutputMessage(out); msg != "" {
			return "", fmt.Errorf("阿里云 LivePortrait 任务提交失败：%s", msg)
		}
		return "", fmt.Errorf("阿里云 LivePortrait 任务提交失败：未返回 task_id")
	}
	return taskID, nil
}

// PollDigitalHuman 按上游任务 ID 查询结果，用于任务恢复。
func (p *dashscopeLivePortrait) PollDigitalHuman(ctx context.Context, taskID string) (*DigitalHumanResult, error) {
	return p.poll(ctx, taskID, 0)
}

func (p *dashscopeLivePortrait) poll(ctx context.Context, taskID string, fallbackDuration int) (*DigitalHumanResult, error) {
	deadline := time.Now().Add(20 * time.Minute)
	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("阿里云 LivePortrait 生成超时，请稍后在任务列表查看")
		}
		status, payload, err := p.doJSON(ctx, http.MethodGet, p.queryURL(taskID), nil, false)
		if err != nil {
			if ctx.Err() != nil || time.Now().After(deadline) {
				return nil, fmt.Errorf("阿里云 LivePortrait 生成超时，请稍后在任务列表查看")
			}
			// 网络抖动按超时处理，交给巡检按任务 ID 继续查询。
			return nil, fmt.Errorf("查询阿里云 LivePortrait 任务超时：%w", err)
		}
		if status < 200 || status >= 300 {
			if status >= 500 || status == http.StatusTooManyRequests {
				return nil, fmt.Errorf("查询阿里云 LivePortrait 任务超时：HTTP %d", status)
			}
			return nil, livePortraitHTTPError("查询数字人任务", status, payload)
		}
		var out livePortraitTaskResp
		if err := json.Unmarshal(payload, &out); err != nil {
			return nil, fmt.Errorf("阿里云 LivePortrait 查询结果无法解析：%s", truncateRunes(string(payload), 200))
		}
		switch strings.ToUpper(strings.TrimSpace(out.Output.TaskStatus)) {
		case "SUCCEEDED":
			videoURL := strings.TrimSpace(out.Output.Results.VideoURL)
			if videoURL == "" {
				videoURL = strings.TrimSpace(out.Output.VideoURL)
			}
			if videoURL == "" {
				return nil, fmt.Errorf("阿里云 LivePortrait 任务已完成但未返回视频地址")
			}
			seconds := out.Usage.VideoDuration
			if seconds <= 0 {
				seconds = float64(fallbackDuration)
			}
			data, mime, err := downloadMediaBytes(ctx, videoURL)
			if err != nil {
				return nil, fmt.Errorf("下载阿里云 LivePortrait 数字人视频失败：%w", err)
			}
			return &DigitalHumanResult{Data: data, Mime: mime, Duration: seconds}, nil
		case "FAILED", "CANCELED", "CANCELLED", "UNKNOWN":
			msg := livePortraitOutputMessage(out)
			if msg == "" && strings.EqualFold(strings.TrimSpace(out.Output.TaskStatus), "UNKNOWN") {
				msg = "任务不存在或状态未知"
			}
			if msg == "" {
				msg = "生成失败，请检查形象图片与驱动音频后重试"
			}
			return nil, fmt.Errorf("阿里云 LivePortrait 生成失败：%s", msg)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("阿里云 LivePortrait 生成超时，请稍后在任务列表查看")
		case <-time.After(3 * time.Second):
		}
	}
}

func (p *dashscopeLivePortrait) doJSON(ctx context.Context, method, target string, body []byte, async bool) (int, []byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	resp, err := doUpstream(reqCtx, func() (*http.Request, error) {
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(reqCtx, method, target, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+p.bearerKey())
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if async {
			req.Header.Set("X-DashScope-Async", "enable")
		}
		return req, nil
	})
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if readErr != nil {
		return resp.StatusCode, payload, readErr
	}
	return resp.StatusCode, payload, nil
}

// prepareImage 准备形象图片公网地址与检测缓存键。
func (p *dashscopeLivePortrait) prepareImage(ctx context.Context, req DigitalHumanRequest) (string, string, error) {
	raw := strings.TrimSpace(req.ImageURL)
	if livePortraitPublicURL(raw) && livePortraitImageExtOK(raw) {
		return raw, "url:" + raw, nil
	}
	data, mime := req.ImageData, req.ImageMime
	var err error
	if len(data) == 0 && strings.HasPrefix(raw, "data:") {
		data, mime, err = decodeRefDataURL(raw)
		if err != nil {
			return "", "", fmt.Errorf("形象图片解析失败：%w", err)
		}
	}
	if len(data) == 0 && isHTTPMediaURL(raw) {
		data, mime, err = livePortraitDownload(ctx, raw, 20<<20)
		if err != nil {
			return "", "", fmt.Errorf("读取形象图片失败：%w", err)
		}
	}
	if len(data) == 0 {
		return "", "", fmt.Errorf("请先上传人物形象图片")
	}
	mime, err = normalizeLivePortraitImageMime(mime, data)
	if err != nil {
		return "", "", err
	}
	publicURL, err := livePortraitUpload(ctx, req.Upload, "image", data, mime)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(data)
	return publicURL, "sha256:" + hex.EncodeToString(sum[:]), nil
}

// prepareAudio 准备驱动音频公网地址；非 wav/mp3 时尝试用 ffmpeg 转为 wav。
func (p *dashscopeLivePortrait) prepareAudio(ctx context.Context, req DigitalHumanRequest) (string, error) {
	raw := strings.TrimSpace(req.AudioURL)
	if len(req.AudioData) == 0 && livePortraitPublicURL(raw) && livePortraitAudioExtOK(raw) {
		return raw, nil
	}
	data, mime := req.AudioData, req.AudioMime
	var err error
	if len(data) == 0 && strings.HasPrefix(raw, "data:") {
		data, mime, err = decodeRefDataURL(raw)
		if err != nil {
			return "", fmt.Errorf("驱动音频解析失败：%w", err)
		}
	}
	if len(data) == 0 && isHTTPMediaURL(raw) {
		data, mime, err = livePortraitDownload(ctx, raw, livePortraitMaxAudioBytes+1)
		if err != nil {
			return "", fmt.Errorf("读取驱动音频失败：%w", err)
		}
	}
	if len(data) == 0 {
		return "", fmt.Errorf("阿里云 LivePortrait 需要驱动音频，请上传音频或输入驱动文本")
	}
	if len(data) > livePortraitMaxAudioBytes {
		return "", fmt.Errorf("驱动音频文件不能超过 15MB，请缩短音频后重试")
	}
	data, mime, err = normalizeLivePortraitAudio(ctx, data, mime)
	if err != nil {
		return "", err
	}
	return livePortraitUpload(ctx, req.Upload, "audio", data, mime)
}

func normalizeLivePortraitImageMime(mime string, data []byte) (string, error) {
	mime = strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	if mime == "" || mime == "application/octet-stream" {
		mime = strings.Split(http.DetectContentType(data), ";")[0]
	}
	if mime == "image/jpg" {
		mime = "image/jpeg"
	}
	switch mime {
	case "image/jpeg", "image/png", "image/bmp", "image/webp":
		return mime, nil
	}
	return "", fmt.Errorf("阿里云 LivePortrait 形象图片仅支持 jpeg/png/bmp/webp 格式")
}

func normalizeLivePortraitAudio(ctx context.Context, data []byte, mime string) ([]byte, string, error) {
	mime = strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	if mime == "" || mime == "application/octet-stream" {
		switch {
		case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE":
			mime = "audio/wav"
		case len(data) >= 3 && string(data[:3]) == "ID3":
			mime = "audio/mpeg"
		case len(data) >= 2 && data[0] == 0xFF && data[1]&0xE0 == 0xE0:
			mime = "audio/mpeg"
		}
	}
	switch mime {
	case "audio/mpeg", "audio/mp3":
		return data, "audio/mpeg", nil
	case "audio/wav", "audio/x-wav", "audio/wave":
		return data, "audio/wav", nil
	}
	ffmpeg := resolveFFmpeg()
	if ffmpeg == "" {
		return nil, "", fmt.Errorf("阿里云 LivePortrait 仅支持 wav/mp3 音频，当前格式为 %s 且服务端未配置 ffmpeg 转码", mime)
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-i", "pipe:0", "-vn", "-ac", "1", "-ar", "16000", "-f", "wav", "pipe:1")
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = "音频转码结果为空"
		}
		return nil, "", fmt.Errorf("驱动音频转码为 wav 失败：%s", truncateRunes(msg, 160))
	}
	return out, "audio/wav", nil
}

// checkFace 调用 LivePortrait 图像检测接口，提前拦截不合规人像；相同图片检测结果短期缓存。
func (p *dashscopeLivePortrait) checkFace(ctx context.Context, imageURL, cacheKey string) error {
	if cacheKey != "" {
		if raw, ok := livePortraitDetectCache.Load(cacheKey); ok {
			if entry, ok := raw.(livePortraitDetectCacheEntry); ok && time.Since(entry.at) < livePortraitDetectTTL {
				if !entry.pass {
					return livePortraitDetectError(entry.msg)
				}
				return nil
			}
		}
	}
	body, _ := json.Marshal(map[string]any{
		"model": "liveportrait-detect",
		"input": map[string]any{"image_url": imageURL},
	})
	status, payload, err := p.doJSON(ctx, http.MethodPost, p.detectURL(), body, false)
	if err != nil || status < 200 || status >= 300 {
		// 检测接口异常时不阻断主流程，由视频生成接口完成最终校验。
		return nil
	}
	var out struct {
		Output struct {
			Pass    *bool  `json:"pass"`
			Message string `json:"message"`
		} `json:"output"`
	}
	if err := json.Unmarshal(payload, &out); err != nil || out.Output.Pass == nil {
		return nil
	}
	pass := *out.Output.Pass
	msg := strings.TrimSpace(out.Output.Message)
	if cacheKey != "" {
		livePortraitDetectCache.Store(cacheKey, livePortraitDetectCacheEntry{pass: pass, msg: msg, at: time.Now()})
	}
	if !pass {
		return livePortraitDetectError(msg)
	}
	return nil
}

type livePortraitDetectCacheEntry struct {
	pass bool
	msg  string
	at   time.Time
}

var livePortraitDetectCache sync.Map

func livePortraitDetectError(msg string) error {
	if msg == "" {
		msg = "未检测到符合要求的人像"
	}
	if strings.Contains(strings.ToLower(msg), "no human face") {
		msg = "未检测到人脸（请使用正面、清晰、无遮挡的单人肖像图片）"
	}
	return fmt.Errorf("形象图片未通过阿里云 LivePortrait 检测：%s", msg)
}

func livePortraitUpload(ctx context.Context, up MediaUploadFunc, kind string, data []byte, mime string) (string, error) {
	if up == nil {
		return "", fmt.Errorf("未配置素材存储，阿里云 LivePortrait 需要公网可访问的素材地址")
	}
	pub, err := up(ctx, kind, data, mime)
	if err != nil {
		return "", fmt.Errorf("%s上传失败：%w", livePortraitMediaLabel(kind), err)
	}
	pub = strings.TrimSpace(pub)
	if !livePortraitPublicURL(pub) {
		return "", fmt.Errorf("%s上传后返回的地址不是公网 HTTP 地址，阿里云 LivePortrait 无法访问，请检查对象存储域名配置", livePortraitMediaLabel(kind))
	}
	return pub, nil
}

func livePortraitMediaLabel(kind string) string {
	switch kind {
	case "image":
		return "形象图片"
	case "audio":
		return "驱动音频"
	}
	return "素材"
}

func livePortraitDownload(ctx context.Context, rawURL string, maxBytes int64) ([]byte, string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > maxBytes {
		return nil, "", fmt.Errorf("文件超过大小限制")
	}
	if len(data) == 0 {
		return nil, "", fmt.Errorf("文件内容为空")
	}
	return data, strings.TrimSpace(resp.Header.Get("Content-Type")), nil
}

// livePortraitPublicURL 判断地址是否为阿里云可访问的公网 HTTP(S) 地址。
func livePortraitPublicURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if !isHTTPMediaURL(raw) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified())
	}
	return true
}

func livePortraitImageExtOK(raw string) bool {
	ext := livePortraitURLExt(raw)
	switch ext {
	case "jpg", "jpeg", "png", "bmp", "webp":
		return true
	}
	return false
}

func livePortraitAudioExtOK(raw string) bool {
	ext := livePortraitURLExt(raw)
	return ext == "mp3" || ext == "wav"
}

func livePortraitURLExt(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	p := strings.ToLower(u.Path)
	i := strings.LastIndex(p, ".")
	if i < 0 || i == len(p)-1 {
		return ""
	}
	return p[i+1:]
}

func livePortraitHTTPError(action string, status int, payload []byte) error {
	detail := ""
	var obj struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
		Msg     string `json:"msg"`
		Output  struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
		} `json:"output"`
	}
	if err := json.Unmarshal(payload, &obj); err == nil {
		code := fmt.Sprint(obj.Code)
		if code == "<nil>" {
			code = ""
		}
		if c := fmt.Sprint(obj.Output.Code); obj.Output.Code != nil {
			code = c
		}
		msg := strings.TrimSpace(obj.Message)
		if msg == "" {
			msg = strings.TrimSpace(obj.Msg)
		}
		if msg == "" {
			msg = strings.TrimSpace(obj.Output.Message)
		}
		if msg != "" {
			if code != "" {
				detail = code + "：" + msg
			} else {
				detail = msg
			}
		}
	}
	if detail == "" {
		detail = truncateRunes(strings.TrimSpace(string(payload)), 200)
	}
	if detail == "" {
		detail = "上游返回空响应"
	}
	hint := ""
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		hint = "（请检查百炼 API Key、地域及 LivePortrait 模型开通状态）"
	}
	return fmt.Errorf("%s失败（HTTP %d）：%s%s", action, status, detail, hint)
}

func livePortraitOutputMessage(out livePortraitTaskResp) string {
	code := strings.TrimSpace(out.Output.Code)
	if code == "" {
		code = strings.TrimSpace(out.Code)
	}
	msg := strings.TrimSpace(out.Output.Message)
	if msg == "" {
		msg = strings.TrimSpace(out.Message)
	}
	if msg != "" && code != "" {
		return code + "：" + msg
	}
	if msg != "" {
		return msg
	}
	return code
}

type livePortraitTaskResp struct {
	RequestID string `json:"request_id"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Output    struct {
		TaskID     string `json:"task_id"`
		TaskStatus string `json:"task_status"`
		Code       string `json:"code"`
		Message    string `json:"message"`
		VideoURL   string `json:"video_url"`
		Results    struct {
			VideoURL string `json:"video_url"`
		} `json:"results"`
	} `json:"output"`
	Usage struct {
		VideoDuration float64 `json:"video_duration"`
	} `json:"usage"`
}
