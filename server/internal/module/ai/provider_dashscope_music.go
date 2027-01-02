package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// dashscopeMusic 阿里百炼 HappyShrimp 音乐生成适配器。
// 文档：https://help.aliyun.com/zh/model-studio/happyshrimp-music-generation-api-reference
// 仅支持华北 2（北京）业务空间专属域名，异步创建任务后轮询 /api/v1/tasks/{id}。
type dashscopeMusic struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
	// pollInterval / timeout 仅测试注入，未设置时使用默认值。
	pollInterval time.Duration
	timeout      time.Duration
}

const (
	dashscopeMusicDefaultModel    = "happyshrimp-2.0"
	dashscopeMusicDefaultPath     = "/api/v1/services/aigc/music-generation/music-synthesis"
	dashscopeMusicDefaultPoll     = 5 * time.Second
	dashscopeMusicDefaultTimeout  = 15 * time.Minute
	dashscopeMusicMaxAudioBytes   = 100 << 20
)

func (d *dashscopeMusic) Name() string { return "dashscope-music" }

type dashscopeMusicTask struct {
	RequestID string `json:"request_id"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Output    struct {
		TaskID      string `json:"task_id"`
		TaskStatus  string `json:"task_status"`
		Code        string `json:"code"`
		Message     string `json:"message"`
		AudioURL    string `json:"audio_url"`
		RawAudioURL string `json:"raw_audio_url"`
		Title       string `json:"title"`
		Lyrics      string `json:"lyrics"`
		Usage       struct {
			SongCount           int     `json:"song_count"`
			OutputAudioDuration float64 `json:"output_audio_duration"`
			RefAudioCount       int     `json:"ref_audio_count"`
		} `json:"usage"`
	} `json:"output"`
	Usage struct {
		SongCount           int     `json:"song_count"`
		OutputAudioDuration float64 `json:"output_audio_duration"`
		RefAudioCount       int     `json:"ref_audio_count"`
	} `json:"usage"`
}

func (d *dashscopeMusic) GenerateMusic(ctx context.Context, req MusicRequest) (*MusicResult, error) {
	return d.GenerateMusicWithJob(ctx, req, nil)
}

// GenerateMusicWithJob 创建异步任务并上报上游任务 ID，随后轮询直到完成并下载 MP3。
func (d *dashscopeMusic) GenerateMusicWithJob(ctx context.Context, req MusicRequest, onJob func(string)) (*MusicResult, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("HappyShrimp 生成失败：提示词不能为空")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = dashscopeMusicDefaultModel
	}
	submitURL, apiBase, err := d.resolveEndpoint()
	if err != nil {
		return nil, err
	}

	input := map[string]any{"prompt": buildDashscopeMusicPrompt(req)}
	if !req.Instrumental {
		if lyrics := strings.TrimSpace(req.Lyrics); lyrics != "" {
			input["lyrics"] = lyrics
		}
	}
	if title := strings.TrimSpace(req.Title); title != "" {
		input["title"] = title
	}
	body := map[string]any{
		"model": model,
		"input": input,
	}
	task, err := d.submit(ctx, submitURL, body)
	if err != nil {
		return nil, err
	}
	taskID := strings.TrimSpace(task.Output.TaskID)
	if taskID == "" {
		return nil, fmt.Errorf("HappyShrimp 生成失败：未返回任务 ID")
	}
	if onJob != nil {
		onJob(taskID)
	}

	interval := d.pollInterval
	if interval <= 0 {
		interval = dashscopeMusicDefaultPoll
	}
	timeout := d.timeout
	if timeout <= 0 {
		timeout = dashscopeMusicDefaultTimeout
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	deadline := time.Now().Add(timeout)
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
			current, err := d.queryTask(ctx, apiBase, taskID)
			if err != nil {
				return nil, err
			}
			status := strings.ToUpper(strings.TrimSpace(current.Output.TaskStatus))
			switch status {
			case "SUCCEEDED":
				audioURL := strings.TrimSpace(current.Output.AudioURL)
				if audioURL == "" {
					audioURL = strings.TrimSpace(current.Output.RawAudioURL)
				}
				if audioURL == "" {
					return nil, fmt.Errorf("HappyShrimp 生成失败：任务完成但没有音频地址")
				}
				data, mime, err := d.fetchAudio(ctx, audioURL)
				if err != nil {
					return nil, err
				}
				duration := current.Usage.OutputAudioDuration
				if duration <= 0 {
					duration = current.Output.Usage.OutputAudioDuration
				}
				return &MusicResult{
					Data:     data,
					Mime:     mime,
					Duration: int(math.Round(duration)),
				}, nil
			case "FAILED", "CANCELED":
				msg := strings.TrimSpace(current.Output.Message)
				if msg == "" {
					msg = strings.TrimSpace(current.Message)
				}
				if msg != "" {
					return nil, fmt.Errorf("HappyShrimp 生成失败：%s", msg)
				}
				return nil, fmt.Errorf("HappyShrimp 生成失败：任务状态 %s", status)
			case "UNKNOWN":
				return nil, fmt.Errorf("HappyShrimp 生成失败：任务不存在或已无法查询")
			}
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("HappyShrimp 生成超时，请稍后重试")
			}
		}
	}
}

// buildDashscopeMusicPrompt 将平台统一的音乐参数合并为提示词。
func buildDashscopeMusicPrompt(req MusicRequest) string {
	parts := []string{strings.TrimSpace(req.Prompt)}
	if style := strings.TrimSpace(req.Style); style != "" {
		parts = append(parts, "音乐风格："+style)
	}
	if req.Instrumental {
		parts = append(parts, "纯音乐，纯器乐演奏，无歌词无人声演唱")
	}
	if req.Duration > 0 {
		parts = append(parts, fmt.Sprintf("目标时长约 %d 秒", req.Duration))
	}
	return strings.Join(parts, "；")
}

// resolveEndpoint 解析提交地址与任务查询根地址。
// HappyShrimp 仅支持华北 2 业务空间专属域名：
// https://{WorkspaceId}.cn-beijing.maas.aliyuncs.com
func (d *dashscopeMusic) resolveEndpoint() (string, string, error) {
	base := strings.TrimRight(strings.TrimSpace(d.baseURL), "/")
	if base == "" {
		base = "https://dashscope.aliyuncs.com"
	}
	if i := strings.Index(base, "/compatible-mode"); i >= 0 {
		base = base[:i]
	}
	workspace := paramStringAny(d.params, "workspaceId", "workspace_id", "workspace")
	if workspace == "" {
		workspace = strings.TrimSpace(os.Getenv("DASHSCOPE_WORKSPACE_ID"))
	}
	region := paramStringAny(d.params, "region", "regionId", "region_id")
	if region == "" {
		region = "cn-beijing"
	}
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		host := strings.ToLower(u.Hostname())
		if workspace == "" && strings.HasSuffix(host, ".maas.aliyuncs.com") {
			if i := strings.Index(host, "."); i > 0 {
				workspace = host[:i]
			}
		}
	}
	replaceWorkspace := func(raw string) string {
		replacer := strings.NewReplacer(
			"{workspaceId}", workspace,
			"{workspace_id}", workspace,
			"{workspace}", workspace,
			"{region}", region,
		)
		return replacer.Replace(raw)
	}

	endpoint := strings.TrimSpace(d.endpoint)
	if strings.HasPrefix(endpoint, "http://") || strings.HasPrefix(endpoint, "https://") {
		submitURL := replaceWorkspace(endpoint)
		u, err := url.Parse(submitURL)
		if err != nil || u.Host == "" {
			return "", "", fmt.Errorf("HappyShrimp 接口地址配置错误")
		}
		host := strings.ToLower(u.Hostname())
		if (host == "dashscope.aliyuncs.com" || host == "dashscope-intl.aliyuncs.com") && workspace == "" {
			return "", "", dashscopeWorkspaceMissingError()
		}
		return submitURL, u.Scheme + "://" + u.Host, nil
	}

	nativeBase := base
	if u, err := url.Parse(nativeBase); err == nil && u.Host != "" {
		host := strings.ToLower(u.Hostname())
		if host == "dashscope.aliyuncs.com" || host == "dashscope-intl.aliyuncs.com" {
			if workspace == "" {
				return "", "", dashscopeWorkspaceMissingError()
			}
			nativeBase = fmt.Sprintf("https://%s.%s.maas.aliyuncs.com", workspace, region)
		}
	}
	if endpoint == "" {
		endpoint = dashscopeMusicDefaultPath
	}
	if !strings.HasPrefix(endpoint, "/") {
		endpoint = "/" + endpoint
	}
	return nativeBase + endpoint, nativeBase, nil
}

func dashscopeWorkspaceMissingError() error {
	return fmt.Errorf("HappyShrimp 需使用阿里云百炼华北2业务空间专属域名，请在百炼厂商 BaseURL 配置为 https://{WorkspaceId}.cn-beijing.maas.aliyuncs.com/compatible-mode/v1，或配置 workspaceId / 环境变量 DASHSCOPE_WORKSPACE_ID")
}

func (d *dashscopeMusic) submit(ctx context.Context, submitURL string, body map[string]any) (*dashscopeMusicTask, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, submitURL, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-DashScope-Async", "enable")
	if d.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+d.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HappyShrimp 提交任务失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("HappyShrimp 响应读取失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HappyShrimp 提交任务失败（%d）：%s", resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	var task dashscopeMusicTask
	if err := json.Unmarshal(payload, &task); err != nil {
		return nil, fmt.Errorf("HappyShrimp 响应解析失败：%w", err)
	}
	if task.Code != "" {
		return nil, fmt.Errorf("HappyShrimp 提交任务失败：%s %s", task.Code, strings.TrimSpace(task.Message))
	}
	return &task, nil
}

func (d *dashscopeMusic) queryTask(ctx context.Context, apiBase, taskID string) (*dashscopeMusicTask, error) {
	endpoint := strings.TrimRight(apiBase, "/") + "/api/v1/tasks/" + url.PathEscape(taskID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if d.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+d.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HappyShrimp 查询任务失败：%w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("HappyShrimp 查询任务失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HappyShrimp 查询任务失败（%d）：%s", resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	var task dashscopeMusicTask
	if err := json.Unmarshal(payload, &task); err != nil {
		return nil, fmt.Errorf("HappyShrimp 响应解析失败：%w", err)
	}
	if task.Code != "" && !strings.EqualFold(task.Code, "SUCCEEDED") {
		return nil, fmt.Errorf("HappyShrimp 查询任务失败：%s %s", task.Code, strings.TrimSpace(task.Message))
	}
	return &task, nil
}

// fetchAudio 下载生成的 MP3，返回音频字节与实际 MIME。
func (d *dashscopeMusic) fetchAudio(ctx context.Context, audioURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, audioURL, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("HappyShrimp 音频下载失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HappyShrimp 音频下载失败（%d）", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, dashscopeMusicMaxAudioBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("HappyShrimp 音频读取失败：%w", err)
	}
	if len(data) > dashscopeMusicMaxAudioBytes {
		return nil, "", fmt.Errorf("HappyShrimp 音频文件过大")
	}
	mime := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mime == "" || mime == "application/octet-stream" {
		mime = "audio/mpeg"
	}
	return data, mime, nil
}
