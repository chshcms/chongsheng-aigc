package ai

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashscopeVoiceDesign(t *testing.T) {
	sample := []byte("RIFF-test-preview-wav")
	var got map[string]any
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output": map[string]any{
				"voice_id": "qwen-audio-4-tts-vd-test-1",
				"preview_audio": map[string]any{
					"data":            base64.StdEncoding.EncodeToString(sample),
					"response_format": "wav",
				},
			},
		})
	}))
	defer srv.Close()

	p := &dashscopeVoiceClone{baseURL: srv.URL, apiKey: "sk-test"}
	res, err := p.DesignVoice(context.Background(), VoiceDesignRequest{
		Prompt: "低沉磁性的中年男声，语速沉稳", PreviewText: "这是一段用于试听设计音色的测试文本内容。",
		Language: "zh", TargetModel: "qwen-audio-4-tts",
	})
	if err != nil {
		t.Fatalf("design voice failed: %v", err)
	}
	if gotPath != dashscopeVoiceEnrollPath {
		t.Fatalf("unexpected path %s", gotPath)
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("unexpected auth %s", gotAuth)
	}
	if got["model"] != "voice-enrollment" {
		t.Fatalf("unexpected model %v", got["model"])
	}
	input, _ := got["input"].(map[string]any)
	if input["action"] != "create_voice" || input["target_model"] != "qwen-audio-4-tts" {
		t.Fatalf("unexpected input %+v", input)
	}
	if input["voice_prompt"] != "低沉磁性的中年男声，语速沉稳" {
		t.Fatalf("missing voice_prompt %+v", input)
	}
	hints, _ := input["language_hints"].([]any)
	if len(hints) != 1 || hints[0] != "zh" {
		t.Fatalf("unexpected language_hints %+v", input["language_hints"])
	}
	params, _ := got["parameters"].(map[string]any)
	if params["response_format"] != "wav" || params["sample_rate"] != float64(24000) {
		t.Fatalf("unexpected parameters %+v", params)
	}
	if res.VoiceID != "qwen-audio-4-tts-vd-test-1" || res.Provider != "dashscope" || res.TargetModel != "qwen-audio-4-tts" {
		t.Fatalf("unexpected result %+v", res)
	}
	if string(res.PreviewAudio) != string(sample) || res.PreviewMime != "audio/wav" {
		t.Fatalf("unexpected preview %q %s", res.PreviewAudio, res.PreviewMime)
	}
}

func TestMinimaxVoiceDesign(t *testing.T) {
	sample := []byte("RIFFxxxxWAVEfmt-test")
	var got map[string]any
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"voice_id":    "mm-voice-design-1",
			"trial_audio": hex.EncodeToString(sample),
			"base_resp":   map[string]any{"status_code": 0, "status_msg": "success"},
		})
	}))
	defer srv.Close()

	p := &minimaxVoiceClone{minimaxClient{baseURL: srv.URL, apiKey: "mm-test"}}
	res, err := p.DesignVoice(context.Background(), VoiceDesignRequest{
		Prompt: "温柔知性的年轻女声", PreviewText: "这是一段用于试听设计音色的测试文本内容。",
		TargetModel: "speech-2.8-turbo",
	})
	if err != nil {
		t.Fatalf("design voice failed: %v", err)
	}
	if gotPath != "/voice_design" {
		t.Fatalf("unexpected path %s", gotPath)
	}
	if gotAuth != "Bearer mm-test" {
		t.Fatalf("unexpected auth %s", gotAuth)
	}
	if got["prompt"] != "温柔知性的年轻女声" || got["preview_text"] == "" {
		t.Fatalf("unexpected body %+v", got)
	}
	if res.VoiceID != "mm-voice-design-1" || res.TargetModel != "speech-2.8-turbo" {
		t.Fatalf("unexpected result %+v", res)
	}
	if string(res.PreviewAudio) != string(sample) || res.PreviewMime != "audio/wav" {
		t.Fatalf("unexpected preview %q %s", res.PreviewAudio, res.PreviewMime)
	}
}

func TestMockVoiceDesign(t *testing.T) {
	res, err := (mockProvider{}).DesignVoice(context.Background(), VoiceDesignRequest{TargetModel: "mock-tts"})
	if err != nil {
		t.Fatalf("mock design failed: %v", err)
	}
	if !strings.HasPrefix(res.VoiceID, "mock-voice-design-") || res.TargetModel != "mock-tts" {
		t.Fatalf("unexpected mock result %+v", res)
	}
}
