package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"math"
	"os/exec"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

// RealtimeAvatarRTC 实时数字人 ARTC 播放凭证：前端加入频道拉取数字人实时音视频流。
type RealtimeAvatarRTC struct {
	Provider      string `json:"provider"`
	AppID         string `json:"appId"`
	ChannelID     string `json:"channelId"`
	UserID        string `json:"userId"`
	Token         string `json:"token"`
	TokenExpireAt string `json:"tokenExpireAt,omitempty"`
}

// isViduRealtimeStreaming 判断实时数字人是否走 Vidu 组件版实时流式链路。
func isViduRealtimeStreaming(rp resolvedProvider) bool {
	return !rp.Mock && rp.Adapter == "vidu"
}

// sessionRTC 返回流式会话的 ARTC 播放凭证，供 SSE 元信息回传前端。
func sessionRTC(sess *RealtimeAvatarSession) *RealtimeAvatarRTC {
	sess.mu.Lock()
	stream := sess.stream
	sess.mu.Unlock()
	if !sess.Streaming || stream == nil || stream.RTC == nil {
		return nil
	}
	rtc := stream.RTC
	return &RealtimeAvatarRTC{
		Provider:      rtc.Provider,
		AppID:         rtc.AppID,
		ChannelID:     rtc.ChannelID,
		UserID:        rtc.UserID,
		Token:         rtc.Token,
		TokenExpireAt: rtc.TokenExpireAt,
	}
}

// openViduRealtimeSession 创建 Vidu 组件版实时会话并完成 WS 握手。
func (s *Service) openViduRealtimeSession(ctx context.Context, sess *RealtimeAvatarSession, rp resolvedProvider) (*viduRealtimeStream, *RealtimeAvatarRTC, error) {
	imageURI := strings.TrimSpace(sess.Image)
	if !isHTTPMediaURL(imageURI) && !strings.HasPrefix(imageURI, "data:") {
		return nil, nil, core.BadRequest("实时数字人形象需为公网地址或 data URI")
	}
	client := viduClientFor(rp)
	live, err := client.createComponentLive(ctx, imageURI, sess.Mode)
	if err != nil {
		return nil, nil, core.AIUnavailable(err.Error())
	}
	stream, err := client.openRealtimeStream(ctx, live, func(reason string) {
		sessionEventPublish(sess, RealtimeAvatarEvent{Type: "stream.failed", Status: "failed", Message: reason})
	})
	if err != nil {
		return nil, nil, core.AIUnavailable(err.Error())
	}
	rtc := &RealtimeAvatarRTC{
		Provider:      live.RTC.Provider,
		AppID:         live.RTC.AppID,
		ChannelID:     live.RTC.ChannelID,
		UserID:        live.RTC.UserID,
		Token:         live.RTC.Token,
		TokenExpireAt: live.RTC.TokenExpireAt,
	}
	return stream, rtc, nil
}

// InterruptRealtimeAvatarSession 打断实时数字人当前播报（停止剩余音频并发送打断指令）。
func (s *Service) InterruptRealtimeAvatarSession(ctx context.Context, id string) error {
	auth := core.AuthFrom(ctx)
	sess, err := s.getRealtimeAvatarSession(id, auth)
	if err != nil {
		return err
	}
	sess.mu.Lock()
	sess.lastActive = time.Now()
	stream := sess.stream
	sess.mu.Unlock()
	if stream == nil {
		return nil
	}
	if err := stream.Interrupt(); err != nil {
		return core.AIUnavailable("实时数字人打断失败: " + err.Error())
	}
	sessionEventPublish(sess, RealtimeAvatarEvent{Type: "segment.interrupted", Status: "interrupted"})
	return nil
}

// decodeRealtimePCM 解码前端生成的 24kHz 单声道 s16le PCM（base64）。
func decodeRealtimePCM(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if idx := strings.Index(raw, ","); strings.HasPrefix(raw, "data:") && idx >= 0 {
		raw = raw[idx+1:]
	}
	raw = strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', ' ', '\t':
			return -1
		}
		return r
	}, raw)
	if raw == "" {
		return nil, errors.New("empty pcm")
	}
	pcm, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		pcm, err = base64.RawStdEncoding.DecodeString(raw)
	}
	if err != nil || len(pcm) == 0 {
		return nil, errors.New("invalid pcm base64")
	}
	return pcm, nil
}

// pcm24kFromAudio 兜底：服务端用 ffmpeg 把驱动音频（mp3/wav/data URL）转成 24kHz 单声道 s16le PCM。
func pcm24kFromAudio(ctx context.Context, raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	var data []byte
	switch {
	case strings.HasPrefix(raw, "data:"):
		b, _, err := decodeRefDataURL(raw)
		if err != nil {
			return nil, core.BadRequest("驱动音频解析失败: " + err.Error())
		}
		data = b
	case isHTTPMediaURL(raw):
		b, _, err := downloadMediaBytes(ctx, raw)
		if err != nil {
			return nil, core.BadRequest("下载驱动音频失败: " + err.Error())
		}
		data = b
	case raw != "":
		b, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, core.BadRequest("驱动音频格式错误")
		}
		data = b
	}
	if len(data) == 0 {
		return nil, core.BadRequest("驱动音频为空")
	}
	ff := resolveFFmpeg()
	if ff == "" {
		return nil, core.AIUnavailable("服务端未配置 ffmpeg，无法转码驱动音频，请使用新版客户端")
	}
	cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-i", "pipe:0", "-vn", "-ac", "1", "-ar", "24000", "-f", "s16le", "pipe:1")
	cmd.Stdin = bytes.NewReader(data)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return nil, core.BadRequest("驱动音频转码失败: " + truncateRunes(strings.TrimSpace(errBuf.String()), 120))
	}
	if out.Len() < 2 {
		return nil, core.BadRequest("驱动音频转码结果为空")
	}
	return out.Bytes(), nil
}

func roundRealtimeSeconds(v float64) float64 {
	return math.Round(v*100) / 100
}

func realtimeMeterParams(mode string) map[string]string {
	return map[string]string{"mode": DigitalHumanVariant(mode)}
}

// submitRealtimeAvatarStreamUtterance 流式会话提交一段讲解：预检计费后立即返回，
// 后台按实时速率把文本与 PCM 推给 Vidu，数字人通过 ARTC 实时播报。
func (s *Service) submitRealtimeAvatarStreamUtterance(ctx context.Context, sess *RealtimeAvatarSession, in RealtimeAvatarUtteranceInput, mode, requestID, segmentID string) (*RealtimeAvatarUtteranceView, error) {
	sess.mu.Lock()
	stream := sess.stream
	sess.mu.Unlock()
	if stream == nil {
		return nil, core.AITaskStatus("实时数字人连接不可用，请重新开启播报")
	}
	var pcm []byte
	var err error
	switch {
	case strings.TrimSpace(in.PCM) != "":
		pcm, err = decodeRealtimePCM(in.PCM)
		if err != nil {
			return nil, core.BadRequest("驱动音频 PCM 数据无效")
		}
	case strings.TrimSpace(in.Audio) != "":
		pcm, err = pcm24kFromAudio(ctx, in.Audio)
		if err != nil {
			return nil, err
		}
	default:
		return nil, core.BadRequest("实时数字人需提供驱动音频")
	}
	if len(pcm) < 2 {
		return nil, core.BadRequest("驱动音频过短")
	}
	duration := roundRealtimeSeconds(float64(len(pcm)) / viduPCM24kBytesPerSecond)
	if duration <= 0 {
		return nil, core.BadRequest("驱动音频时长无效")
	}
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID:  requestID,
			Capability: CapRealtimeDigitalHuman,
			Scene:      sess.Scene,
			Provider:   sess.ProviderKey,
			Model:      sess.Model,
			Variant:    DigitalHumanVariant(mode),
			Params:     realtimeMeterParams(mode),
			UserType:   sess.UserType,
			UserID:     sess.UserID,
			Quantity:   duration,
			Unit:       "秒",
		}); err != nil {
			return nil, err
		}
	}
	actionText := strings.TrimSpace(in.ActionText)
	if actionText == "" {
		actionText = buildRealtimeAvatarActionText(in.Text)
	}
	sessionEventPublish(sess, RealtimeAvatarEvent{
		Type: "segment.streaming", SegmentID: segmentID, RequestID: requestID,
		Status: "streaming", DurationMs: int(duration * 1000), Message: in.Text,
	})
	workerCtx := context.WithoutCancel(ctx)
	go s.streamRealtimeAvatarSegment(workerCtx, sess, stream, segmentID, requestID, in.Text, actionText, pcm, duration, mode)
	return &RealtimeAvatarUtteranceView{
		SessionID: sess.ID,
		SegmentID: segmentID,
		RequestID: requestID,
		Status:    "streaming",
	}, nil
}

// buildRealtimeAvatarActionText 根据讲解内容生成数字人动作描述，驱动手势、点头、微笑等肢体语言。
func buildRealtimeAvatarActionText(text string) string {
	t := strings.TrimSpace(text)
	lower := strings.ToLower(t)
	hasAny := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(lower, w) {
				return true
			}
		}
		return false
	}
	lead := "面向镜头微笑，"
	switch {
	case hasAny("大家好", "欢迎", "哈喽", "hello", "hi ", "新来的", "第一次来"):
		lead = "先微笑向镜头挥手打招呼，"
	case hasAny("再见", "拜拜", "下播", "晚安", "bye"):
		lead = "微笑向镜头挥手告别，"
	case hasAny("关注", "点赞", "福利", "抽奖", "下单", "链接", "小黄车", "抢购", "优惠"):
		lead = "微笑并抬手向镜头示意，配合重点轻轻点头，"
	case strings.ContainsAny(t, "？?") || hasAny("为什么", "怎么", "如何", "哪个", "吗"):
		lead = "微微歪头作思考状，再摊手或抬手示意讲解，"
	}
	return lead + "边讲解边配合说话内容和节奏自然做手势、点头与适度身体动作，肢体语言自然流畅，不过度夸张。"
}

// streamRealtimeAvatarSegment 后台推送一段 PCM 并按实际发送时长结算。
func (s *Service) streamRealtimeAvatarSegment(ctx context.Context, sess *RealtimeAvatarSession, stream *viduRealtimeStream, segmentID, requestID, text, actionText string, pcm []byte, duration float64, mode string) {
	started := time.Now()
	sent, err := stream.SendSpeech(ctx, "reply-"+segmentID, text, actionText, pcm)
	sentSeconds := roundRealtimeSeconds(float64(sent) / viduPCM24kBytesPerSecond)
	elapsed := int(time.Since(started).Milliseconds())

	sess.mu.Lock()
	closed := sess.closed
	sess.mu.Unlock()

	row := UsageLog{
		Capability: CapRealtimeDigitalHuman,
		Scene:      sess.Scene,
		Provider:   sess.ProviderKey,
		Model:      sess.Model,
		UserType:   sess.UserType,
		UserID:     sess.UserID,
		Quantity:   sentSeconds,
		Unit:       "秒",
		LatencyMs:  elapsed,
		RequestID:  requestID,
		RequestJSON: logPayload(map[string]any{
			"providerKey": sess.ProviderKey, "model": sess.Model, "scene": sess.Scene,
			"mode": mode, "text": text, "actionText": actionText, "source": "vidu-component", "duration": duration,
		}),
		ResponseJSON: logPayload(map[string]any{
			"streaming": true, "sentBytes": sent, "sentSeconds": sentSeconds,
			"plannedSeconds": duration, "latencyMs": elapsed,
		}),
	}
	if sent <= 0 {
		errMsg := "未发送驱动音频"
		if err != nil {
			errMsg = err.Error()
		}
		s.releaseHold(ctx, requestID)
		s.recordFailure(ctx, row, errMsg)
		if !closed && !errors.Is(err, context.Canceled) {
			sessionEventPublish(sess, RealtimeAvatarEvent{
				Type: "segment.failed", SegmentID: segmentID, RequestID: requestID,
				Status: TaskFailed, Message: errMsg,
			})
		}
		return
	}

	if s.meter != nil {
		if res, serr := s.meter.Settle(ctx, MeterInput{
			RequestID:  requestID,
			Capability: CapRealtimeDigitalHuman,
			Scene:      sess.Scene,
			Provider:   sess.ProviderKey,
			Model:      sess.Model,
			Variant:    DigitalHumanVariant(mode),
			Params:     realtimeMeterParams(mode),
			UserType:   sess.UserType,
			UserID:     sess.UserID,
			Quantity:   sentSeconds,
			Unit:       "秒",
		}); serr == nil && res != nil {
			row.PriceItemID = res.PriceItemID
			row.PriceBookVer = res.PriceVersion
			row.UnitPriceCost = res.UnitCost
			row.UnitPriceIn = res.UnitInbound
			row.UnitPriceRetail = res.UnitRetail
			row.CostAmount = res.CostAmount
			row.InboundAmount = res.InboundAmount
			row.RetailAmount = res.RetailAmount
		}
	}
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			row.ErrorMsg = err.Error()
		}
		if !closed && !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "连接已关闭") {
			sessionEventPublish(sess, RealtimeAvatarEvent{
				Type: "segment.failed", SegmentID: segmentID, RequestID: requestID,
				Status: TaskFailed, Message: err.Error(),
			})
		}
	}
	_ = s.recordUsage(ctx, row)
	if !closed {
		sessionEventPublish(sess, RealtimeAvatarEvent{
			Type: "segment.completed", SegmentID: segmentID, RequestID: requestID,
			Status: TaskSucceeded, DurationMs: int(sentSeconds * 1000), Message: text,
		})
	}
}
