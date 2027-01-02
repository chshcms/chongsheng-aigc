package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashscopeLivePortraitGenerate(t *testing.T) {
	var detectBody, submitBody map[string]any
	var detectAuth, submitAuth, submitAsync string
	var detectCalls int
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/services/aigc/image2video/face-detect", func(w http.ResponseWriter, r *http.Request) {
		detectCalls++
		detectAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &detectBody)
		_, _ = w.Write([]byte(`{"output":{"pass":true,"message":""},"usage":{"image_count":1}}`))
	})
	mux.HandleFunc("/api/v1/services/aigc/image2video/video-synthesis", func(w http.ResponseWriter, r *http.Request) {
		submitAuth = r.Header.Get("Authorization")
		submitAsync = r.Header.Get("X-DashScope-Async")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &submitBody)
		_, _ = w.Write([]byte(`{"output":{"task_id":"task-123","task_status":"PENDING"},"request_id":"req-1"}`))
	})
	mux.HandleFunc("/api/v1/tasks/task-123", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("query auth = %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"request_id":"req-2","output":{"task_id":"task-123","task_status":"SUCCEEDED","results":{"video_url":"http://` + r.Host + `/video.mp4"}},"usage":{"video_duration":2.5}}`))
	})
	mux.HandleFunc("/video.mp4", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("fake-liveportrait-mp4"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	livePortraitDetectCache.Delete("url:https://cdn.example.com/avatar.png")
	var uploads []string
	p := &dashscopeLivePortrait{
		baseURL: srv.URL,
		apiKey:  "sk-test",
		params:  map[string]any{"model": "liveportrait", "template_id": "calm"},
	}
	res, err := p.GenerateDigitalHuman(context.Background(), DigitalHumanRequest{
		Model:     "liveportrait-realtime",
		ImageURL:  "https://cdn.example.com/avatar.png",
		AudioData: []byte("ID3fake-mp3"),
		AudioMime: "audio/mpeg",
		Duration:  3,
		Upload: func(ctx context.Context, kind string, data []byte, mime string) (string, error) {
			uploads = append(uploads, kind+":"+mime)
			return "https://cdn.example.com/" + kind + ".mp3", nil
		},
	})
	if err != nil {
		t.Fatalf("GenerateDigitalHuman error: %v", err)
	}
	if detectAuth != "Bearer sk-test" || submitAuth != "Bearer sk-test" {
		t.Fatalf("auth detect=%q submit=%q", detectAuth, submitAuth)
	}
	if submitAsync != "enable" {
		t.Fatalf("X-DashScope-Async = %q", submitAsync)
	}
	if detectBody["model"] != "liveportrait-detect" {
		t.Fatalf("detect model = %v", detectBody["model"])
	}
	if submitBody["model"] != "liveportrait" {
		t.Fatalf("submit model = %v", submitBody["model"])
	}
	input, _ := submitBody["input"].(map[string]any)
	if input["image_url"] != "https://cdn.example.com/avatar.png" {
		t.Fatalf("input.image_url = %v", input["image_url"])
	}
	if input["audio_url"] != "https://cdn.example.com/audio.mp3" {
		t.Fatalf("input.audio_url = %v", input["audio_url"])
	}
	params, _ := submitBody["parameters"].(map[string]any)
	if params["template_id"] != "calm" {
		t.Fatalf("parameters = %v", params)
	}
	if len(uploads) != 1 || !strings.HasPrefix(uploads[0], "audio:audio/mpeg") {
		t.Fatalf("uploads = %v", uploads)
	}
	if string(res.Data) != "fake-liveportrait-mp4" || res.Mime != "video/mp4" || res.Duration != 2.5 {
		t.Fatalf("result = %q %q %v", string(res.Data), res.Mime, res.Duration)
	}
	if detectCalls != 1 {
		t.Fatalf("detect calls = %d", detectCalls)
	}
}

func TestLivePortraitPublicURL(t *testing.T) {
	cases := map[string]bool{
		"https://cdn.example.com/a.png":                          true,
		"http://127.0.0.1:8080/a.png":                            false,
		"http://localhost/a.png":                                 false,
		"http://192.168.1.2/a.png":                               false,
		"http://10.0.0.5/a.png":                                  false,
		"/api/media/a.png":                                       false,
		"https://bucket.oss-cn-beijing.aliyuncs.com/a.png?sig=1": true,
	}
	for raw, want := range cases {
		if got := livePortraitPublicURL(raw); got != want {
			t.Errorf("livePortraitPublicURL(%q) = %v, want %v", raw, got, want)
		}
	}
}
