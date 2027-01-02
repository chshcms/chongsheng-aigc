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

func TestViduGenerateDigitalHuman(t *testing.T) {
	var submitBody map[string]any
	var submitAuth string
	mux := http.NewServeMux()
	mux.HandleFunc("/ent/s_avatar/offline", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("submit method = %s", r.Method)
		}
		submitAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &submitBody)
		_, _ = w.Write([]byte(`{"task_id":"123456789","state":"created","model":"vidu-s3","resolution":"720p"}`))
	})
	mux.HandleFunc("/ent/v2/tasks/123456789/creations", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token vda_test" {
			t.Errorf("query auth = %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"id":"123456789","state":"success","creations":[{"id":"c1","url":"http://` + r.Host + `/video.mp4","duration":1.5}]}`))
	})
	mux.HandleFunc("/video.mp4", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("fake-mp4-bytes"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := &vidu{baseURL: srv.URL, apiKey: "vda_test", params: map[string]any{"model": "vidu-s3"}}
	res, err := p.GenerateDigitalHuman(context.Background(), DigitalHumanRequest{
		Model:     "vidu-s3-realtime",
		Mode:      "fast",
		ImageData: []byte("img"),
		ImageMime: "image/png",
		AudioData: []byte("aud"),
		AudioMime: "audio/mpeg",
		Duration:  2,
	})
	if err != nil {
		t.Fatalf("GenerateDigitalHuman error: %v", err)
	}
	if submitAuth != "Token vda_test" {
		t.Fatalf("submit auth = %q", submitAuth)
	}
	if submitBody["model"] != "vidu-s3" {
		t.Fatalf("model = %v", submitBody["model"])
	}
	if submitBody["resolution"] != "720p" {
		t.Fatalf("resolution = %v", submitBody["resolution"])
	}
	if submitBody["watermark"] != false {
		t.Fatalf("watermark = %v", submitBody["watermark"])
	}
	if !strings.HasPrefix(submitBody["image"].(string), "data:image/png;base64,") {
		t.Fatalf("image payload = %v", submitBody["image"])
	}
	if !strings.HasPrefix(submitBody["audio"].(string), "data:audio/mpeg;base64,") {
		t.Fatalf("audio payload = %v", submitBody["audio"])
	}
	if string(res.Data) != "fake-mp4-bytes" || res.Mime != "video/mp4" {
		t.Fatalf("result = %q %q", string(res.Data), res.Mime)
	}
	if res.Duration != 1.5 {
		t.Fatalf("duration = %v", res.Duration)
	}
}

func TestViduResolution(t *testing.T) {
	p := &vidu{}
	cases := map[string]string{"fast": "720p", "standard": "1080p", "2k": "2k", "4k": "2k", "": "1080p"}
	for mode, want := range cases {
		if got := p.resolution(mode); got != want {
			t.Errorf("resolution(%q) = %q, want %q", mode, got, want)
		}
	}
}
