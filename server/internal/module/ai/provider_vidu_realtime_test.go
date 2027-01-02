package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestViduRealtimeComponentStreaming(t *testing.T) {
	oldDelay := viduPCMChunkDelay
	viduPCMChunkDelay = 0
	defer func() { viduPCMChunkDelay = oldDelay }()

	var createCalls atomic.Int32
	serverErr := make(chan error, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/live/s_avatar/component":
			createCalls.Add(1)
			if got := r.Header.Get("Authorization"); got != "Token vda_test" {
				serverErr <- fmt.Errorf("unexpected auth header: %q", got)
				return
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				serverErr <- err
				return
			}
			if body["model"] != "vidu-s3" || body["resolution"] != "720p" {
				serverErr <- fmt.Errorf("unexpected create body: %v", body)
				return
			}
			if body["image_uri"] != "data:image/png;base64,AAAA" {
				serverErr <- fmt.Errorf("unexpected image_uri: %v", body["image_uri"])
				return
			}
			rtc, _ := body["managed_rtc"].(map[string]any)
			if rtc == nil || rtc["provider"] != "artc" || rtc["enable_recording"] != false {
				serverErr <- fmt.Errorf("unexpected managed_rtc: %v", body["managed_rtc"])
				return
			}
			persona, _ := body["persona"].(string)
			if !strings.Contains(persona, "手势") || !strings.Contains(persona, "动作") {
				serverErr <- fmt.Errorf("persona missing motion guidance: %v", body["persona"])
				return
			}
			_, _ = w.Write([]byte(`{
				"live":{"id":"live_123","status":"waiting","model":"vidu-s3"},
				"client_secret":"secret_abc",
				"managed_rtc":{"provider":"artc","app_id":1001,"channel_id":"ch_1","user_id":"u_bot","token":"rtc-token","token_expire_at":"2027-01-01T00:00:00Z"}
			}`))
			serverErr <- nil
		case r.Method == http.MethodGet && r.URL.Path == "/live/v1/external-lives/live_123/stream":
			serverErr <- runViduMockStream(r, w, upgrader)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	rp := resolvedProvider{
		ProviderKey: "vidu", Adapter: "vidu", Model: "vidu-s3-realtime",
		BaseURL: server.URL, APIKey: "vda_test",
		Params: map[string]any{"model": "vidu-s3"},
	}
	client := viduClientFor(rp)
	live, err := client.createComponentLive(context.Background(), "data:image/png;base64,AAAA", "fast")
	if err != nil {
		t.Fatalf("createComponentLive: %v", err)
	}
	if createCalls.Load() != 1 {
		t.Fatalf("expected 1 create call, got %d", createCalls.Load())
	}
	if live.LiveID != "live_123" || live.ClientSecret != "secret_abc" {
		t.Fatalf("unexpected live: %+v", live)
	}
	if live.RTC == nil || live.RTC.AppID != "1001" || live.RTC.ChannelID != "ch_1" || live.RTC.UserID != "u_bot" || live.RTC.Token != "rtc-token" {
		t.Fatalf("unexpected rtc: %+v", live.RTC)
	}
	if createErr := <-serverErr; createErr != nil {
		t.Fatalf("create handler error: %v", createErr)
	}

	closedCh := make(chan string, 1)
	stream, err := client.openRealtimeStream(context.Background(), live, func(reason string) {
		closedCh <- reason
	})
	if err != nil {
		t.Fatalf("openRealtimeStream: %v", err)
	}

	// 第一段：2400 字节 = 50ms，应拆成 960 + 960 + 480 三帧。
	pcm1 := bytes.Repeat([]byte{0x01, 0x02}, 1200)
	sent, err := stream.SendSpeech(context.Background(), "reply-1", "你好", "微笑挥手打招呼并自然做手势", pcm1)
	if err != nil || sent != len(pcm1) {
		t.Fatalf("SendSpeech #1 sent=%d err=%v", sent, err)
	}
	if err := stream.Interrupt(); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	pcm2 := bytes.Repeat([]byte{0x03, 0x04}, 480)
	sent, err = stream.SendSpeech(context.Background(), "reply-2", "继续", "自然点头并抬手讲解", pcm2)
	if err != nil || sent != len(pcm2) {
		t.Fatalf("SendSpeech #2 sent=%d err=%v", sent, err)
	}
	stream.Hangup()

	select {
	case streamErr := <-serverErr:
		if streamErr != nil {
			t.Fatalf("stream handler error: %v", streamErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stream handler did not finish")
	}
	select {
	case reason := <-closedCh:
		t.Fatalf("unexpected onClosed after client hangup: %s", reason)
	default:
	}
	if createCalls.Load() != 1 {
		t.Fatalf("expected 1 create call total, got %d", createCalls.Load())
	}
}

func runViduMockStream(r *http.Request, w http.ResponseWriter, upgrader websocket.Upgrader) error {
	if r.URL.Query().Get("conn_id") == "" || r.URL.Query().Get("client_secret") != "secret_abc" {
		return fmt.Errorf("unexpected stream query: %s", r.URL.RawQuery)
	}
	if got := r.Header.Get("Authorization"); got != "Token vda_test" {
		return fmt.Errorf("unexpected stream auth header: %q", got)
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	// 1. 首次 conn_init 返回 NOT_READY，验证客户端会重发。
	init1, err := readViduMockEnvelope(conn)
	if err != nil {
		return err
	}
	if err := expectViduType(init1, 1, "conn_init"); err != nil {
		return err
	}
	if err := conn.WriteJSON(map[string]any{
		"type": 2, "live_id": "live_123", "conn_id": init1["conn_id"], "seq_id": 1,
		"payload": map[string]any{"conn_init_ack": map[string]any{"success": false, "error_code": "NOT_READY"}},
	}); err != nil {
		return err
	}
	// 2. 第二次 conn_init 握手成功，seq_id 必须递增。
	init2, err := readViduMockEnvelope(conn)
	if err != nil {
		return err
	}
	if err := expectViduType(init2, 1, "conn_init"); err != nil {
		return err
	}
	if seqOf(init2) <= seqOf(init1) {
		return fmt.Errorf("conn_init seq_id not increasing: %v -> %v", init1["seq_id"], init2["seq_id"])
	}
	if err := conn.WriteJSON(map[string]any{
		"type": 2, "live_id": "live_123", "conn_id": init2["conn_id"], "seq_id": 2,
		"payload": map[string]any{"conn_init_ack": map[string]any{"success": true}},
	}); err != nil {
		return err
	}

	// 3. 第一段语音：type=9 动作文本 + type=10 回复文本 + 二进制 PCM 帧。
	action1, err := readViduMockEnvelope(conn)
	if err != nil {
		return err
	}
	if err := expectViduAction(action1, "action-reply-1", "微笑挥手打招呼并自然做手势"); err != nil {
		return err
	}
	msg1, err := readViduMockEnvelope(conn)
	if err != nil {
		return err
	}
	if err := expectViduSpeech(msg1, "reply-1", "你好"); err != nil {
		return err
	}
	if seqOf(msg1) <= seqOf(action1) {
		return fmt.Errorf("reply seq_id not increasing after action")
	}
	got1, err := readViduMockPCM(conn, 2400)
	if err != nil {
		return err
	}
	if !bytes.Equal(got1, bytes.Repeat([]byte{0x01, 0x02}, 1200)) {
		return fmt.Errorf("unexpected pcm payload #1")
	}
	// 4. 打断指令 type=7。
	interrupt, err := readViduMockEnvelope(conn)
	if err != nil {
		return err
	}
	if err := expectViduType(interrupt, 7, ""); err != nil {
		return err
	}
	if seqOf(interrupt) <= seqOf(msg1) {
		return fmt.Errorf("interrupt seq_id not increasing")
	}
	// 5. 第二段语音。
	action2, err := readViduMockEnvelope(conn)
	if err != nil {
		return err
	}
	if err := expectViduAction(action2, "action-reply-2", "自然点头并抬手讲解"); err != nil {
		return err
	}
	msg2, err := readViduMockEnvelope(conn)
	if err != nil {
		return err
	}
	if err := expectViduSpeech(msg2, "reply-2", "继续"); err != nil {
		return err
	}
	got2, err := readViduMockPCM(conn, 960)
	if err != nil {
		return err
	}
	if !bytes.Equal(got2, bytes.Repeat([]byte{0x03, 0x04}, 480)) {
		return fmt.Errorf("unexpected pcm payload #2")
	}
	// 6. 挂断 type=5。
	hangup, err := readViduMockEnvelope(conn)
	if err != nil {
		return err
	}
	if err := expectViduType(hangup, 5, "hangup"); err != nil {
		return err
	}
	payload, _ := hangup["payload"].(map[string]any)
	inner, _ := payload["hangup"].(map[string]any)
	if inner == nil || inner["hangup_reason"] != "client_hangup" {
		return fmt.Errorf("unexpected hangup payload: %v", hangup["payload"])
	}
	return nil
}

func readViduMockEnvelope(conn *websocket.Conn) (map[string]any, error) {
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	mt, data, err := conn.ReadMessage()
	if err != nil {
		return nil, err
	}
	if mt != websocket.TextMessage {
		return nil, fmt.Errorf("expected text frame, got type %d", mt)
	}
	var env map[string]any
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, err
	}
	return env, nil
}

func readViduMockPCM(conn *websocket.Conn, total int) ([]byte, error) {
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	out := make([]byte, 0, total)
	for len(out) < total {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			return nil, err
		}
		if mt != websocket.BinaryMessage {
			return nil, fmt.Errorf("expected binary pcm frame, got type %d: %s", mt, strings.TrimSpace(string(data)))
		}
		if len(data) > viduPCMChunkBytes {
			return nil, fmt.Errorf("pcm frame too large: %d", len(data))
		}
		out = append(out, data...)
	}
	if len(out) != total {
		return nil, fmt.Errorf("unexpected pcm total: %d", len(out))
	}
	return out, nil
}

func expectViduType(env map[string]any, typ int, payloadKey string) error {
	if got, _ := env["type"].(float64); int(got) != typ {
		return fmt.Errorf("expected frame type %d, got %v", typ, env["type"])
	}
	if env["live_id"] != "live_123" {
		return fmt.Errorf("unexpected live_id: %v", env["live_id"])
	}
	if payloadKey != "" {
		payload, _ := env["payload"].(map[string]any)
		if payload == nil || payload[payloadKey] == nil {
			return fmt.Errorf("missing payload.%s: %v", payloadKey, env["payload"])
		}
	}
	return nil
}

func expectViduAction(env map[string]any, msgID, content string) error {
	if err := expectViduType(env, 9, "text_msg"); err != nil {
		return err
	}
	payload, _ := env["payload"].(map[string]any)
	msg, _ := payload["text_msg"].(map[string]any)
	if msg["msg_id"] != msgID || msg["content"] != content {
		return fmt.Errorf("unexpected action text_msg: %v", msg)
	}
	if ts, ok := msg["timestamp"].(float64); !ok || ts <= 0 {
		return fmt.Errorf("unexpected action timestamp: %v", msg["timestamp"])
	}
	return nil
}

func expectViduSpeech(env map[string]any, msgID, content string) error {
	if err := expectViduType(env, 10, "text_msg"); err != nil {
		return err
	}
	payload, _ := env["payload"].(map[string]any)
	msg, _ := payload["text_msg"].(map[string]any)
	if msg["msg_id"] != msgID || msg["content"] != content {
		return fmt.Errorf("unexpected speech text_msg: %v", msg)
	}
	if ts, ok := msg["timestamp"].(float64); !ok || ts <= 0 {
		return fmt.Errorf("unexpected speech timestamp: %v", msg["timestamp"])
	}
	return nil
}

func seqOf(env map[string]any) float64 {
	v, _ := env["seq_id"].(float64)
	return v
}

func TestDecodeRealtimePCM(t *testing.T) {
	if _, err := decodeRealtimePCM(""); err == nil {
		t.Fatal("expected empty pcm error")
	}
	raw := []byte{0x01, 0x00, 0x02, 0x00}
	dataURL := "data:audio/pcm;base64," + base64Std(raw)
	got, err := decodeRealtimePCM(dataURL)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("decode data url failed: %v %v", got, err)
	}
	got, err = decodeRealtimePCM(base64Std(raw))
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("decode raw base64 failed: %v %v", got, err)
	}
}

func base64Std(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}
