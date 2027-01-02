package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestQwenAudioRealtimeTTSStreaming(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	var gotParams map[string]any
	var gotText string
	var gotTaskID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api-ws/v1/inference" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test" {
			t.Errorf("unexpected auth header: %s", got)
		}
		if got := r.Header.Get("X-DashScope-WorkSpace"); got != "ws-test" {
			t.Errorf("unexpected workspace header: %s", got)
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade failed: %v", err)
			return
		}
		defer conn.Close()
		var taskID string
		// run-task
		var run struct {
			Header struct {
				Action    string `json:"action"`
				TaskID    string `json:"task_id"`
				Streaming string `json:"streaming"`
			} `json:"header"`
			Payload struct {
				TaskGroup  string         `json:"task_group"`
				Task       string         `json:"task"`
				Function   string         `json:"function"`
				Model      string         `json:"model"`
				Parameters map[string]any `json:"parameters"`
			} `json:"payload"`
		}
		if err := conn.ReadJSON(&run); err != nil {
			t.Errorf("read run-task: %v", err)
			return
		}
		taskID = run.Header.TaskID
		gotTaskID = taskID
		gotParams = run.Payload.Parameters
		if run.Header.Action != "run-task" || run.Header.Streaming != "duplex" || taskID == "" {
			t.Errorf("bad run-task header: %+v", run.Header)
		}
		if run.Payload.TaskGroup != "audio" || run.Payload.Task != "tts" || run.Payload.Function != "SpeechSynthesizer" || run.Payload.Model != "qwen-audio-4-tts" {
			t.Errorf("bad run-task payload: %+v", run.Payload)
		}
		_ = conn.WriteJSON(map[string]any{"header": map[string]any{"event": "task-started", "task_id": taskID}, "payload": map[string]any{}})
		// continue-task
		var cont struct {
			Header struct {
				Action    string `json:"action"`
				TaskID    string `json:"task_id"`
				Streaming string `json:"streaming"`
			} `json:"header"`
			Payload struct {
				Input struct {
					Text string `json:"text"`
				} `json:"input"`
			} `json:"payload"`
		}
		if err := conn.ReadJSON(&cont); err != nil {
			t.Errorf("read continue-task: %v", err)
			return
		}
		if cont.Header.Action != "continue-task" || cont.Header.TaskID != taskID {
			t.Errorf("bad continue-task header: %+v", cont.Header)
		}
		gotText = cont.Payload.Input.Text
		// binary audio frames + result-generated and finish-task
		_ = conn.WriteJSON(map[string]any{"header": map[string]any{"event": "result-generated", "task_id": taskID}, "payload": map[string]any{}})
		if err := conn.WriteMessage(websocket.BinaryMessage, []byte("audio-1")); err != nil {
			t.Errorf("write binary: %v", err)
			return
		}
		_ = conn.WriteJSON(map[string]any{"header": map[string]any{"event": "result-generated", "task_id": taskID}, "payload": map[string]any{}})
		_ = conn.WriteMessage(websocket.BinaryMessage, []byte("audio-2"))
		var finish struct {
			Header struct {
				Action string `json:"action"`
				TaskID string `json:"task_id"`
			} `json:"header"`
		}
		if err := conn.ReadJSON(&finish); err != nil {
			t.Errorf("read finish-task: %v", err)
			return
		}
		if finish.Header.Action != "finish-task" || finish.Header.TaskID != taskID {
			t.Errorf("bad finish-task: %+v", finish.Header)
		}
		_ = conn.WriteJSON(map[string]any{"header": map[string]any{"event": "task-finished", "task_id": taskID}, "payload": map[string]any{"output": map[string]any{}}})
	}))
	defer server.Close()

	provider := &dashscopeQwenTTS{
		baseURL:  server.URL,
		apiKey:   "sk-test",
		endpoint: "/api-ws/v1/inference",
		model:    "qwen-audio-4-tts",
		params:   map[string]any{"workspaceId": "ws-test"},
	}
	var chunks []string
	mime, err := provider.StreamSpeech(context.Background(), SpeechRequest{
		Model:        "qwen-audio-4-tts",
		Input:        "你好呀",
		Voice:        "alloy",
		Format:       "mp3",
		Speed:        0.95,
		Pitch:        2,
		Dialect:      "上海话",
		Emotion:      "兴奋",
		Role:         "新闻主播",
		Tone:         "温柔",
		Instructions: []string{"像真人聊天"},
	}, func(chunk []byte) error {
		chunks = append(chunks, string(chunk))
		return nil
	})
	if err != nil {
		t.Fatalf("StreamSpeech error: %v", err)
	}
	if mime != "audio/mpeg" {
		t.Fatalf("unexpected mime: %s", mime)
	}
	if strings.Join(chunks, "") != "audio-1audio-2" {
		t.Fatalf("unexpected audio chunks: %v", chunks)
	}
	if gotTaskID == "" {
		t.Fatalf("empty task id")
	}
	if gotText != "[excited]你好呀" {
		t.Fatalf("unexpected text sent upstream: %q", gotText)
	}
	if gotParams["text_type"] != "PlainText" || gotParams["format"] != "mp3" {
		t.Fatalf("unexpected base params: %+v", gotParams)
	}
	if gotParams["voice"] != "longanhuan_v4" {
		t.Fatalf("unexpected voice: %v", gotParams["voice"])
	}
	if _, ok := gotParams["workspaceId"]; ok {
		t.Fatalf("operational params leaked upstream: %+v", gotParams)
	}
	lh, ok := gotParams["language_hints"].([]any)
	if !ok || len(lh) != 1 || lh[0] != "zh-sh" {
		t.Fatalf("unexpected language_hints: %#v", gotParams["language_hints"])
	}
	ins, _ := gotParams["instruction"].(string)
	for _, want := range []string{"新闻主播", "语气温柔", "像真人聊天"} {
		if !strings.Contains(ins, want) {
			t.Fatalf("instruction %q missing %q", ins, want)
		}
	}
	if strings.Contains(ins, "上海话") {
		t.Fatalf("instruction should not contain dialect: %q", ins)
	}
	if gotParams["rate"] != 0.95 {
		t.Fatalf("unexpected rate: %v", gotParams["rate"])
	}
	if gotParams["pitch"] != 1.12 {
		t.Fatalf("unexpected pitch: %v", gotParams["pitch"])
	}
}

func TestQwenAudioRealtimeTTSTaskFailed(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var ignore map[string]any
		_ = conn.ReadJSON(&ignore)
		_ = conn.WriteJSON(map[string]any{
			"header": map[string]any{
				"event": "task-failed", "error_code": "InvalidParameter",
				"error_message": "voice not found",
			},
		})
	}))
	defer server.Close()
	provider := &dashscopeQwenTTS{baseURL: server.URL, apiKey: "sk-test", endpoint: "/api-ws/v1/inference", model: "qwen-audio-4-tts"}
	_, err := provider.Speech(context.Background(), SpeechRequest{Input: "你好", Format: "mp3"})
	if err == nil || !strings.Contains(err.Error(), "voice not found") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestQwenAudioRealtimeTTSExpressionHelpers(t *testing.T) {
	cases := map[string]string{
		"上海话": "zh-sh", "粤语": "zh-yue", "zh-sc": "zh-sc", "English accent": "",
		"台北国语": "",
	}
	for raw, want := range cases {
		code, err := normalizeQwenDialect(raw)
		if raw == "English accent" || raw == "台北国语" {
			if err == nil {
				t.Fatalf("expected error for %q, got %q", raw, code)
			}
			continue
		}
		if err != nil || code != want {
			t.Fatalf("normalizeQwenDialect(%q) = %q, %v; want %q", raw, code, err, want)
		}
	}
	tag, rest := normalizeQwenEmotion("兴奋")
	if tag != "excited" || rest != "" {
		t.Fatalf("emotion parse failed: %q %q", tag, rest)
	}
	tag, rest = normalizeQwenEmotion("温柔")
	if tag != "" || rest != "温柔" {
		t.Fatalf("emotion parse failed: %q %q", tag, rest)
	}
	if got := normalizeQwenAudioVoice("Cherry"); got != qwenRealtimeTTSDefaultVoice {
		t.Fatalf("legacy voice not normalized: %s", got)
	}
	if got := normalizeQwenAudioVoice("Ethan_v4"); got != "Ethan_v4" {
		t.Fatalf("v4 voice changed: %s", got)
	}
	long := strings.Repeat("中", 80)
	got := truncateQwenInstruction(long, qwenInstructionMaxWeight)
	if len([]rune(got)) != 50 {
		t.Fatalf("expected weighted truncation to 50 Han chars, got %d", len([]rune(got)))
	}
}

func TestQwenAudioRealtimeTTSEndpointResolution(t *testing.T) {
	legacy := &dashscopeQwenTTS{baseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", endpoint: "/api-ws/v1/inference",
		params: map[string]any{"workspaceId": "ws-1", "region": "ap-southeast-1"}}
	url, ws := legacy.wsEndpoint()
	if url != "wss://ws-1.ap-southeast-1.maas.aliyuncs.com/api-ws/v1/inference" || ws != "ws-1" {
		t.Fatalf("unexpected workspace endpoint: %s %s", url, ws)
	}
	maas := &dashscopeQwenTTS{baseURL: "https://ws-2.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", endpoint: "/api-ws/v1/inference"}
	url, ws = maas.wsEndpoint()
	if url != "wss://ws-2.cn-beijing.maas.aliyuncs.com/api-ws/v1/inference" || ws != "ws-2" {
		t.Fatalf("unexpected maas endpoint: %s %s", url, ws)
	}
	override := &dashscopeQwenTTS{baseURL: "https://dashscope.aliyuncs.com", endpoint: "wss://{workspaceId}.{region}.example.com/ws",
		params: map[string]any{"workspaceId": "ws-3", "region": "cn-beijing"}}
	url, ws = override.wsEndpoint()
	if url != "wss://ws-3.cn-beijing.example.com/ws" || ws != "ws-3" {
		t.Fatalf("unexpected override endpoint: %s %s", url, ws)
	}
}

func TestIsQwenAudioRealtimeTTSModel(t *testing.T) {
	if !isQwenAudioRealtimeTTSModel("qwen-audio-4-tts") || !isQwenAudioRealtimeTTSModel("qwen-audio-4-tts-2026-12-01") {
		t.Fatalf("expected qwen-audio-4-tts models to be detected")
	}
	if isQwenAudioRealtimeTTSModel("cosyvoice-v3-flash") || isQwenAudioRealtimeTTSModel("qwen-audio-3.1-tts-next") {
		t.Fatalf("other models should not be treated as qwen-audio-4-tts")
	}
}
