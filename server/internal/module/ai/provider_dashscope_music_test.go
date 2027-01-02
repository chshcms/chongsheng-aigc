package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDashscopeHappyShrimpMusicGeneration(t *testing.T) {
	var queryCount int32
	var gotAuth, gotAsync string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == dashscopeMusicDefaultPath:
			gotAuth = r.Header.Get("Authorization")
			gotAsync = r.Header.Get("X-DashScope-Async")
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &gotBody)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"request_id": "req-create",
				"output":     map[string]any{"task_id": "task-123", "task_status": "PENDING"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/task-123":
			if atomic.AddInt32(&queryCount, 1) == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"request_id": "req-query-1",
					"output":     map[string]any{"task_id": "task-123", "task_status": "RUNNING"},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"request_id": "req-query-2",
				"output": map[string]any{
					"task_id":     "task-123",
					"task_status": "SUCCEEDED",
					"audio_url":   "http://" + r.Host + "/result.mp3",
					"title":       "测试歌曲",
				},
				"usage": map[string]any{"song_count": 1, "output_audio_duration": 42.6},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/result.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte("ID3fake-mp3-data"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := &dashscopeMusic{
		baseURL:      server.URL,
		apiKey:       "sk-test",
		pollInterval: 10 * time.Millisecond,
		timeout:      2 * time.Second,
	}
	var jobID string
	result, err := provider.GenerateMusicWithJob(context.Background(), MusicRequest{
		Model:    "happyshrimp-2.0",
		Prompt:   "夏天海边的轻松歌曲",
		Style:    "流行",
		Lyrics:   "[Verse]\n海风轻轻吹",
		Title:    "海边",
		Duration: 45,
	}, func(id string) { jobID = id })
	if err != nil {
		t.Fatalf("GenerateMusicWithJob error: %v", err)
	}
	if jobID != "task-123" {
		t.Fatalf("unexpected job id: %q", jobID)
	}
	if string(result.Data) != "ID3fake-mp3-data" || result.Mime != "audio/mpeg" || result.Duration != 43 {
		t.Fatalf("unexpected result: data=%q mime=%q duration=%d", result.Data, result.Mime, result.Duration)
	}
	if gotAuth != "Bearer sk-test" || gotAsync != "enable" {
		t.Fatalf("unexpected headers: auth=%q async=%q", gotAuth, gotAsync)
	}
	if gotBody["model"] != "happyshrimp-2.0" {
		t.Fatalf("unexpected model: %v", gotBody["model"])
	}
	input, _ := gotBody["input"].(map[string]any)
	if input["lyrics"] != "[Verse]\n海风轻轻吹" || input["title"] != "海边" {
		t.Fatalf("unexpected input: %#v", input)
	}
	prompt, _ := input["prompt"].(string)
	for _, want := range []string{"夏天海边的轻松歌曲", "音乐风格：流行", "目标时长约 45 秒"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt %q missing %q", prompt, want)
		}
	}
}

func TestDashscopeMusicPromptInstrumental(t *testing.T) {
	got := buildDashscopeMusicPrompt(MusicRequest{Prompt: "安静钢琴", Style: "轻音乐", Duration: 60, Instrumental: true})
	for _, want := range []string{"安静钢琴", "轻音乐", "纯音乐", "无歌词", "60 秒"} {
		if !strings.Contains(got, want) {
			t.Fatalf("prompt %q missing %q", got, want)
		}
	}
}

func TestDashscopeMusicEndpointResolution(t *testing.T) {
	standard := &dashscopeMusic{baseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1"}
	if _, _, err := standard.resolveEndpoint(); err == nil || !strings.Contains(err.Error(), "业务空间") {
		t.Fatalf("expected workspace error, got %v", err)
	}

	withWorkspace := &dashscopeMusic{
		baseURL:  "https://dashscope.aliyuncs.com/compatible-mode/v1",
		endpoint: dashscopeMusicDefaultPath,
		params:   map[string]any{"workspaceId": "ws-test"},
	}
	submitURL, apiBase, err := withWorkspace.resolveEndpoint()
	if err != nil {
		t.Fatalf("resolveEndpoint error: %v", err)
	}
	if submitURL != "https://ws-test.cn-beijing.maas.aliyuncs.com"+dashscopeMusicDefaultPath {
		t.Fatalf("unexpected submit url: %s", submitURL)
	}
	if apiBase != "https://ws-test.cn-beijing.maas.aliyuncs.com" {
		t.Fatalf("unexpected api base: %s", apiBase)
	}

	maas := &dashscopeMusic{
		baseURL:  "https://ws-2.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
		endpoint: dashscopeMusicDefaultPath,
	}
	submitURL, apiBase, err = maas.resolveEndpoint()
	if err != nil {
		t.Fatalf("maas resolveEndpoint error: %v", err)
	}
	if submitURL != "https://ws-2.cn-beijing.maas.aliyuncs.com"+dashscopeMusicDefaultPath || apiBase != "https://ws-2.cn-beijing.maas.aliyuncs.com" {
		t.Fatalf("unexpected maas endpoints: %s %s", submitURL, apiBase)
	}
}
