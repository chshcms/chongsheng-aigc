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
	"strings"
	"time"
)

// yinchaoMusic 音潮开放平台音乐适配器。
// 文档：https://platform.yinchaoyongxian.com/docs/quickstart/quickstart
// 生歌为异步任务：提交后轮询 /api/v1/task/query，状态 done 时下载 audio_url。
type yinchaoMusic struct {
	baseURL string
	apiKey  string
}

func (y *yinchaoMusic) Name() string { return "yinchao" }

// yinchaoSong 任务中的单首歌曲。
type yinchaoSong struct {
	ID       string  `json:"id"`
	Status   string  `json:"status"`
	Error    string  `json:"error"`
	AudioURL string  `json:"audio_url"`
	Title    string  `json:"title"`
	Duration float64 `json:"duration"`
}

// yinchaoTask 提交与查询任务的统一响应。
type yinchaoTask struct {
	ID       string        `json:"id"`
	TaskType string        `json:"task_type"`
	Choices  []yinchaoSong `json:"choices"`
}

const (
	yinchaoDefaultBaseURL = "https://open.yinchaoyongxian.com"
	yinchaoDefaultModel   = "v4.5"
	yinchaoPollInterval   = 3 * time.Second
	yinchaoTimeout        = 3 * time.Minute
	yinchaoMaxAudioBytes  = 30 << 20
)

func (y *yinchaoMusic) GenerateMusic(ctx context.Context, req MusicRequest) (*MusicResult, error) {
	return y.GenerateMusicWithJob(ctx, req, nil)
}

// GenerateMusicWithJob 提交后立即上报上游任务 ID，便于记录源头与排查问题。
func (y *yinchaoMusic) GenerateMusicWithJob(ctx context.Context, req MusicRequest, onJob func(string)) (*MusicResult, error) {
	base := strings.TrimRight(strings.TrimSpace(y.baseURL), "/")
	if base == "" {
		base = yinchaoDefaultBaseURL
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("音潮生成失败：提示词不能为空")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = yinchaoDefaultModel
	}
	style := strings.TrimSpace(req.Style)
	// 由调用方显式选择歌曲或纯音乐；默认按提示词生成歌曲（normal）。
	path := "/api/v1/song/generate"
	body := map[string]any{"model": model, "prompt": prompt, "n": 1}
	if style != "" {
		body["prompt"] = prompt + "，风格：" + style
	}
	if req.Instrumental {
		path = "/api/v1/song/instrumental"
	} else {
		body["task_type"] = "normal"
	}
	task, err := y.submit(ctx, base, path, body)
	if err != nil {
		return nil, err
	}
	if task.ID == "" {
		return nil, fmt.Errorf("音潮生成失败：未返回任务 ID")
	}
	if onJob != nil {
		onJob(task.ID)
	}

	deadline := time.Now().Add(yinchaoTimeout)
	ticker := time.NewTicker(yinchaoPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
			current, err := y.queryTask(ctx, base, task.ID)
			if err != nil {
				return nil, err
			}
			for _, song := range current.Choices {
				switch song.Status {
				case "done":
					if song.AudioURL == "" {
						return nil, fmt.Errorf("音潮生成失败：任务完成但没有音频地址")
					}
					data, mime, err := y.fetchAudio(ctx, song.AudioURL)
					if err != nil {
						return nil, err
					}
					return &MusicResult{
						Data:     data,
						Mime:     mime,
						Duration: int(math.Round(song.Duration)),
					}, nil
				case "fail", "cancelled":
					if song.Error != "" {
						return nil, fmt.Errorf("音潮生成失败：%s", song.Error)
					}
					return nil, fmt.Errorf("音潮生成失败：任务状态 %s", song.Status)
				}
			}
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("音潮生成超时，请稍后重试")
			}
		}
	}
}

func (y *yinchaoMusic) submit(ctx context.Context, base, path string, body map[string]any) (*yinchaoTask, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if y.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+y.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("音潮提交任务失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("音潮提交任务失败（%d）：%s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	var task yinchaoTask
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		return nil, fmt.Errorf("音潮响应解析失败：%w", err)
	}
	return &task, nil
}

func (y *yinchaoMusic) queryTask(ctx context.Context, base, taskID string) (*yinchaoTask, error) {
	endpoint := base + "/api/v1/task/query?task_id=" + url.QueryEscape(taskID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if y.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+y.apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("音潮查询任务失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("音潮查询任务失败（%d）：%s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	var task yinchaoTask
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		return nil, fmt.Errorf("音潮响应解析失败：%w", err)
	}
	return &task, nil
}

// fetchAudio 下载生成结果，返回音频字节与实际 MIME。
func (y *yinchaoMusic) fetchAudio(ctx context.Context, audioURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, audioURL, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("音潮音频下载失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("音潮音频下载失败（%d）", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, yinchaoMaxAudioBytes))
	if err != nil {
		return nil, "", fmt.Errorf("音潮音频读取失败：%w", err)
	}
	mime := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mime == "" || mime == "application/octet-stream" {
		mime = "audio/mpeg"
	}
	return data, mime, nil
}
