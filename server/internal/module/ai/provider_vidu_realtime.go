package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gorilla/websocket"
)

const (
	// Vidu S3-Avatar 组件版：创建实时数字人 live，WS 上传文本与 24kHz PCM，阿里云 ARTC 输出音视频。
	viduComponentLivePath = "/live/s_avatar/component"
	viduLiveStreamFmt     = "/live/v1/external-lives/%s/stream"
	// 24kHz 单声道 s16le：每毫秒 48 字节，20ms 一帧 960 字节。
	viduPCM24kBytesPerSecond = 48000
	viduPCMChunkBytes        = 960
	// 默认人设与动作要求：Vidu S3 需要动作文本(type=9)才会驱动肢体动作，仅靠回复文本(type=10)只有口型变化。
	viduDefaultAvatarPersona = "你是一位专业、自信、亲切的直播主播，面向镜头与观众交流，讲解时表达自然、有感染力。"
	viduDefaultMotionHint    = "播报时面向镜头，配合说话内容和节奏自然加入手势、点头、微笑和适度身体动作，肢体语言自然流畅、不过度夸张。"
)

// viduPCMChunkDelay 控制 PCM 发送节拍（每 20ms 发送一帧），测试可置零加速。
var viduPCMChunkDelay = 20 * time.Millisecond

// viduString 兼容上游以字符串或数字返回的 ID 字段。
type viduString string

func (v *viduString) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*v = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var out string
		if err := json.Unmarshal(data, &out); err != nil {
			return err
		}
		*v = viduString(out)
		return nil
	}
	*v = viduString(s)
	return nil
}

// viduManagedRTC 组件版创建的 ARTC 播放凭证（前端用于加入频道拉流）。
type viduManagedRTC struct {
	Provider      string
	AppID         string
	ChannelID     string
	UserID        string
	Token         string
	TokenExpireAt string
}

type viduComponentLive struct {
	LiveID       string
	Status       string
	Model        string
	ClientSecret string
	RTC          *viduManagedRTC
}

type viduComponentLiveResp struct {
	Live struct {
		ID     viduString `json:"id"`
		Status string     `json:"status"`
		Model  string     `json:"model"`
	} `json:"live"`
	ClientSecret viduString `json:"client_secret"`
	ManagedRTC   *struct {
		Provider      string     `json:"provider"`
		AppID         viduString `json:"app_id"`
		ChannelID     viduString `json:"channel_id"`
		UserID        viduString `json:"user_id"`
		Token         viduString `json:"token"`
		TokenExpireAt any        `json:"token_expire_at"`
	} `json:"managed_rtc"`
	ErrCode string `json:"err_code"`
	ErrMsg  string `json:"err_msg"`
	Code    any    `json:"code"`
	Message string `json:"message"`
}

type viduWSEnvelope struct {
	Type    int             `json:"type"`
	LiveID  string          `json:"live_id"`
	ConnID  string          `json:"conn_id"`
	SeqID   int64           `json:"seq_id"`
	Payload json.RawMessage `json:"payload"`
}

func viduClientFor(rp resolvedProvider) *vidu {
	return &vidu{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}
}

// wsBase 把 REST 域名转换为 WebSocket 域名（https -> wss，http -> ws）。
func (p *vidu) wsBase() string {
	base := p.base()
	switch {
	case strings.HasPrefix(base, "https://"):
		return "wss://" + strings.TrimPrefix(base, "https://")
	case strings.HasPrefix(base, "http://"):
		return "ws://" + strings.TrimPrefix(base, "http://")
	case strings.HasPrefix(base, "wss://"), strings.HasPrefix(base, "ws://"):
		return base
	}
	return "wss://" + base
}

// createComponentLive 调用组件版创建接口，返回 live、client_secret 与 ARTC 播放凭证。
func (p *vidu) createComponentLive(ctx context.Context, imageURI, mode string) (*viduComponentLive, error) {
	if p.authToken() == "" {
		return nil, fmt.Errorf("Vidu 未配置 API Key，请在 AI 厂商配置中填写 Vidu 开放平台 API Key")
	}
	imageURI = strings.TrimSpace(imageURI)
	if imageURI == "" {
		return nil, fmt.Errorf("请先上传人物形象图片")
	}
	body := map[string]any{
		"model":      p.upstreamModel("vidu-s3-realtime"),
		"resolution": p.resolution(mode),
		"image_uri":  imageURI,
		"managed_rtc": map[string]any{
			"provider":         "artc",
			"enable_recording": false,
		},
	}
	persona := ""
	if raw, ok := p.params["persona"].(string); ok {
		persona = strings.TrimSpace(raw)
	}
	if persona == "" {
		persona = viduDefaultAvatarPersona
	}
	if !strings.Contains(persona, "手势") && !strings.Contains(strings.ToLower(persona), "gesture") {
		persona += "\n" + viduDefaultMotionHint
	}
	body["persona"] = persona
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, p.base()+viduComponentLivePath, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Token "+p.authToken())
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("请求 Vidu 实时数字人服务失败: %v", err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, viduHTTPError("创建实时数字人", resp.StatusCode, payload)
	}
	var out viduComponentLiveResp
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("Vidu 实时数字人返回无法解析: %s", truncateRunes(string(payload), 200))
	}
	live := &viduComponentLive{
		LiveID:       strings.TrimSpace(string(out.Live.ID)),
		Status:       strings.TrimSpace(out.Live.Status),
		Model:        strings.TrimSpace(out.Live.Model),
		ClientSecret: strings.TrimSpace(string(out.ClientSecret)),
	}
	if out.ManagedRTC != nil {
		live.RTC = &viduManagedRTC{
			Provider:      strings.TrimSpace(out.ManagedRTC.Provider),
			AppID:         strings.TrimSpace(string(out.ManagedRTC.AppID)),
			ChannelID:     strings.TrimSpace(string(out.ManagedRTC.ChannelID)),
			UserID:        strings.TrimSpace(string(out.ManagedRTC.UserID)),
			Token:         strings.TrimSpace(string(out.ManagedRTC.Token)),
			TokenExpireAt: viduAnyText(out.ManagedRTC.TokenExpireAt),
		}
	}
	if live.LiveID == "" || live.ClientSecret == "" {
		msg := viduErrText(out.ErrCode, strings.TrimSpace(out.ErrMsg))
		if msg == "" {
			msg = strings.TrimSpace(out.Message)
		}
		if msg == "" && out.Code != nil {
			msg = strings.TrimSpace(fmt.Sprint(out.Code))
		}
		if msg == "" {
			msg = "未返回 live.id 或 client_secret"
		}
		return nil, fmt.Errorf("Vidu 实时数字人创建失败：%s", msg)
	}
	if live.RTC == nil || live.RTC.AppID == "" || live.RTC.ChannelID == "" || live.RTC.UserID == "" || live.RTC.Token == "" {
		return nil, fmt.Errorf("Vidu 实时数字人创建失败：未返回 RTC 播放凭证")
	}
	return live, nil
}

func viduAnyText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%v", t)
	default:
		return strings.TrimSpace(fmt.Sprint(t))
	}
}

// openRealtimeStream 建立组件版控制通道并完成 conn_init 握手。
func (p *vidu) openRealtimeStream(ctx context.Context, live *viduComponentLive, onClosed func(reason string)) (*viduRealtimeStream, error) {
	connID := "conn_" + core.NewID()
	endpoint := p.wsBase() + fmt.Sprintf(viduLiveStreamFmt, url.PathEscape(live.LiveID)) +
		"?conn_id=" + url.QueryEscape(connID) + "&client_secret=" + url.QueryEscape(live.ClientSecret)
	header := http.Header{}
	if tok := p.authToken(); tok != "" {
		header.Set("Authorization", "Token "+tok)
	}
	dialer := websocket.Dialer{HandshakeTimeout: 15 * time.Second, Proxy: http.ProxyFromEnvironment}
	conn, resp, err := dialer.DialContext(ctx, endpoint, header)
	if err != nil {
		detail := ""
		if resp != nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			if bodyText := truncateRunes(strings.TrimSpace(string(body)), 200); bodyText != "" {
				detail = "：" + bodyText
			}
		}
		return nil, fmt.Errorf("连接 Vidu 实时数字人失败: %v%s", err, detail)
	}
	s := &viduRealtimeStream{
		liveID:       live.LiveID,
		connID:       connID,
		clientSecret: live.ClientSecret,
		RTC:          live.RTC,
		conn:         conn,
		onClosed:     onClosed,
		done:         make(chan struct{}),
	}
	if err := s.handshake(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	go s.readLoop()
	return s, nil
}

// viduRealtimeStream 组件版实时会话控制通道：文本指令 + PCM 二进制帧，视频由 ARTC 下发。
type viduRealtimeStream struct {
	liveID       string
	connID       string
	clientSecret string
	RTC          *viduManagedRTC
	conn         *websocket.Conn
	onClosed     func(reason string)

	writeMu sync.Mutex
	seq     int64

	stateMu      sync.Mutex
	closed       bool
	hungUp       bool
	activeCancel context.CancelFunc
	activeToken  *struct{}

	done      chan struct{}
	closeOnce sync.Once
}

// handshake 发送 conn_init 并等待 conn_init_ack，NOT_READY 时重试。
func (s *viduRealtimeStream) handshake(ctx context.Context) error {
	deadline := time.Now().Add(20 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	for attempt := 0; attempt < 30; attempt++ {
		if time.Now().After(deadline) {
			break
		}
		if err := s.writeEnvelope(1, map[string]any{"conn_init": map[string]any{"version": 1}}); err != nil {
			return fmt.Errorf("发送实时数字人初始化指令失败: %w", err)
		}
		readUntil := time.Now().Add(5 * time.Second)
		if readUntil.After(deadline) {
			readUntil = deadline
		}
		for {
			_ = s.conn.SetReadDeadline(readUntil)
			_, data, err := s.conn.ReadMessage()
			if err != nil {
				return fmt.Errorf("Vidu 实时数字人初始化失败: %v", err)
			}
			var env viduWSEnvelope
			if json.Unmarshal(data, &env) != nil || env.Type != 2 {
				continue
			}
			var ack struct {
				ConnInitAck struct {
					Success   bool   `json:"success"`
					ErrorCode string `json:"error_code"`
					ErrorMsg  string `json:"error_message"`
					Msg       string `json:"message"`
				} `json:"conn_init_ack"`
			}
			if json.Unmarshal(env.Payload, &ack) != nil {
				continue
			}
			if ack.ConnInitAck.Success {
				_ = s.conn.SetReadDeadline(time.Time{})
				return nil
			}
			if strings.EqualFold(strings.TrimSpace(ack.ConnInitAck.ErrorCode), "NOT_READY") && attempt < 29 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(300 * time.Millisecond):
				}
				break
			}
			msg := ack.ConnInitAck.ErrorMsg
			if msg == "" {
				msg = ack.ConnInitAck.Msg
			}
			if msg == "" {
				msg = ack.ConnInitAck.ErrorCode
			}
			if msg == "" {
				msg = "握手失败"
			}
			return fmt.Errorf("Vidu 实时数字人初始化失败：%s", msg)
		}
	}
	return fmt.Errorf("Vidu 实时数字人初始化超时")
}

// readLoop 持续读取服务端消息（自动回复 WS Ping），处理服务端强制挂断。
func (s *viduRealtimeStream) readLoop() {
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			reason := "实时数字人连接中断：" + err.Error()
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				reason = "实时数字人连接已断开"
			}
			s.handleReadEnd(reason)
			return
		}
		var env viduWSEnvelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		if env.Type == 6 {
			reason := "实时数字人会话已被服务端结束"
			var p struct {
				Hangup struct {
					HangupReason string `json:"hangup_reason"`
				} `json:"hangup"`
			}
			if json.Unmarshal(env.Payload, &p) == nil && strings.TrimSpace(p.Hangup.HangupReason) != "" {
				reason = "实时数字人会话已被服务端结束（" + strings.TrimSpace(p.Hangup.HangupReason) + "）"
			}
			s.handleReadEnd(reason)
			return
		}
	}
}

func (s *viduRealtimeStream) handleReadEnd(reason string) {
	s.stopActive()
	var notify func(string)
	s.closeOnce.Do(func() {
		close(s.done)
		s.stateMu.Lock()
		s.closed = true
		hungUp := s.hungUp
		s.stateMu.Unlock()
		if !hungUp {
			notify = s.onClosed
		}
	})
	if notify != nil {
		notify(reason)
	}
}

func (s *viduRealtimeStream) writeEnvelope(typ int, payload any) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.seq++
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return s.conn.WriteJSON(map[string]any{
		"type":    typ,
		"live_id": s.liveID,
		"conn_id": s.connID,
		"seq_id":  s.seq,
		"payload": payload,
	})
}

func (s *viduRealtimeStream) writeBinary(frame []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return s.conn.WriteMessage(websocket.BinaryMessage, frame)
}

func (s *viduRealtimeStream) stopActive() bool {
	s.stateMu.Lock()
	cancel := s.activeCancel
	s.activeCancel = nil
	s.activeToken = nil
	s.stateMu.Unlock()
	if cancel != nil {
		cancel()
		return true
	}
	return false
}

// Interrupt 打断当前播报：停止剩余 PCM 发送并发送 type=7。
func (s *viduRealtimeStream) Interrupt() error {
	s.stopActive()
	s.stateMu.Lock()
	closed := s.closed
	s.stateMu.Unlock()
	if closed {
		return nil
	}
	return s.writeEnvelope(7, map[string]any{})
}

// Hangup 主动挂断：停止音频、发送 type=5 并关闭连接。
func (s *viduRealtimeStream) Hangup() {
	s.stateMu.Lock()
	if s.hungUp {
		s.stateMu.Unlock()
		return
	}
	s.hungUp = true
	s.stateMu.Unlock()
	s.stopActive()
	_ = s.writeEnvelope(5, map[string]any{"hangup": map[string]any{"hangup_reason": "client_hangup"}})
	s.closeOnce.Do(func() { close(s.done) })
	s.stateMu.Lock()
	s.closed = true
	s.stateMu.Unlock()
	_ = s.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	_ = s.conn.Close()
}

// SendSpeech 发送一段讲解：先发 type=9 动作文本驱动肢体语言，再发 type=10 回复文本，
// 最后按实时速率发送 24kHz PCM 二进制帧。返回已发送的 PCM 字节数，用于按实际播报时长结算。
func (s *viduRealtimeStream) SendSpeech(ctx context.Context, msgID, text, actionText string, pcm []byte) (int, error) {
	if len(pcm) < 2 {
		return 0, errors.New("驱动音频为空")
	}
	if len(pcm)%2 != 0 {
		pcm = pcm[:len(pcm)-1]
	}
	// 若有上一段仍在推流，先打断再开始新的一段。
	if s.stopActive() {
		_ = s.writeEnvelope(7, map[string]any{})
	}
	speechCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	token := &struct{}{}
	s.stateMu.Lock()
	if s.closed {
		s.stateMu.Unlock()
		return 0, errors.New("实时数字人会话已关闭")
	}
	s.activeCancel = cancel
	s.activeToken = token
	s.stateMu.Unlock()
	defer func() {
		s.stateMu.Lock()
		if s.activeToken == token {
			s.activeCancel = nil
			s.activeToken = nil
		}
		s.stateMu.Unlock()
	}()

	if action := strings.TrimSpace(actionText); action != "" {
		if err := s.writeEnvelope(9, map[string]any{
			"text_msg": map[string]any{
				"msg_id":    "action-" + msgID,
				"content":   action,
				"timestamp": time.Now().UnixMilli(),
			},
		}); err != nil {
			return 0, fmt.Errorf("发送动作指令失败: %w", err)
		}
	}
	if err := s.writeEnvelope(10, map[string]any{
		"text_msg": map[string]any{
			"msg_id":    msgID,
			"content":   text,
			"timestamp": time.Now().UnixMilli(),
		},
	}); err != nil {
		return 0, fmt.Errorf("发送讲解指令失败: %w", err)
	}
	sent := 0
	for sent < len(pcm) {
		select {
		case <-speechCtx.Done():
			return sent, context.Canceled
		case <-s.done:
			return sent, errors.New("实时数字人连接已关闭")
		default:
		}
		end := sent + viduPCMChunkBytes
		if end > len(pcm) {
			end = len(pcm)
		}
		if err := s.writeBinary(pcm[sent:end]); err != nil {
			return sent, fmt.Errorf("发送驱动音频失败: %w", err)
		}
		sent = end
		if sent < len(pcm) && viduPCMChunkDelay > 0 {
			timer := time.NewTimer(viduPCMChunkDelay)
			select {
			case <-speechCtx.Done():
				timer.Stop()
				return sent, context.Canceled
			case <-s.done:
				timer.Stop()
				return sent, errors.New("实时数字人连接已关闭")
			case <-timer.C:
			}
		}
	}
	return sent, nil
}
