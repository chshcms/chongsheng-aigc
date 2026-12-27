package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func collectOpenAIChat(t *testing.T, sse string) (string, bool, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(sse))
	}))
	defer srv.Close()
	p := &openAICompat{baseURL: srv.URL}
	ch, err := p.Chat(context.Background(), ChatRequest{
		Model: "test-model", Messages: []ChatMessage{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	var text strings.Builder
	done := false
	var streamErr error
	for chunk := range ch {
		text.WriteString(chunk.Delta)
		if chunk.Done {
			done = true
		}
		if chunk.Err != nil {
			streamErr = chunk.Err
		}
	}
	return text.String(), done, streamErr
}

// TestOpenAICompatChatStreamTermination 覆盖正常结束、finish_reason 后直接关闭、
// 上游错误帧和异常断流四类流式结束场景。
func TestOpenAICompatChatStreamTermination(t *testing.T) {
	cases := []struct {
		name     string
		sse      string
		wantText string
		wantDone bool
		wantErr  bool
	}{
		{
			name:     "normal done frame",
			sse:      "data: {\"choices\":[{\"delta\":{\"content\":\"你\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"好\"}}]}\n\ndata: [DONE]\n\n",
			wantText: "你好", wantDone: true,
		},
		{
			name:     "finish_reason then close",
			sse:      "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n",
			wantText: "ok", wantDone: true,
		},
		{
			name:     "error frame",
			sse:      "data: {\"choices\":[{\"delta\":{\"content\":\"半\"}}]}\n\ndata: {\"error\":{\"message\":\"boom\"}}\n\n",
			wantText: "半", wantErr: true,
		},
		{
			name:     "abnormal eof",
			sse:      "data: {\"choices\":[{\"delta\":{\"content\":\"半\"}}]}\n\n",
			wantText: "半", wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text, done, streamErr := collectOpenAIChat(t, tc.sse)
			if text != tc.wantText {
				t.Fatalf("text = %q, want %q", text, tc.wantText)
			}
			if done != tc.wantDone {
				t.Fatalf("done = %v, want %v (err=%v)", done, tc.wantDone, streamErr)
			}
			if (streamErr != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", streamErr, tc.wantErr)
			}
		})
	}
}
