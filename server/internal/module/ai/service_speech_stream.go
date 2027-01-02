package ai

import (
	"context"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

// SpeechStreamMeta 流式语音合成开始事件元信息。
type SpeechStreamMeta struct {
	RequestID  string `json:"requestId"`
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	Voice      string `json:"voice"`
	Format     string `json:"format"`
	Characters int    `json:"characters"`
}

// StreamSpeech 流式合成语音：逐段回调音频字节，不落地音频资产。
// 计费按字符数预授权，流结束后结算；客户端断开时按已产生音频结算。
func (s *Service) StreamSpeech(ctx context.Context, in SpeechInput, onStart func(SpeechStreamMeta) error, emit func([]byte) error) error {
	ctx, _ = withUpstreamCapture(ctx)
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return core.BadRequest("请输入要合成的文本")
	}
	runes := len([]rune(text))
	if runes > 2000 {
		return core.BadRequest("单次语音合成最多 2000 字")
	}
	rp, err := s.resolve(ctx, CapTTS, in.ProviderKey, in.Model)
	if err != nil {
		return err
	}
	provider, err := speechProviderFor(rp)
	if err != nil {
		return core.AIUnavailable(err.Error())
	}
	voice := strings.TrimSpace(in.Voice)
	if voice == "" {
		voice = "alloy"
	}
	format := strings.TrimSpace(in.Format)
	if format == "" {
		format = "mp3"
	}
	scene := strings.TrimSpace(in.Scene)
	if scene == "" {
		scene = "tts.speech.stream"
	}
	userType := in.UserType
	if userType == "" {
		userType = "member"
	}
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	quantity := float64(runes) / 1000
	if quantity < 0.001 {
		quantity = 0.001
	}
	started := time.Now()
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapTTS, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model, Variant: voice,
			UserType: userType, UserID: in.UserID,
			Quantity: quantity, Unit: "千字符",
		}); err != nil {
			return err
		}
		releaseCtx := context.WithoutCancel(ctx)
		defer s.releaseHold(releaseCtx, requestID)
	}
	if onStart != nil {
		if err := onStart(SpeechStreamMeta{
			RequestID: requestID, Provider: rp.ProviderKey, Model: rp.Model,
			Voice: voice, Format: format, Characters: runes,
		}); err != nil {
			return err
		}
	}

	req := SpeechRequest{
		Model: rp.Model, Input: text, Voice: voice, Format: format,
		Speed: in.Speed, Pitch: in.Pitch, Instructions: in.Instructions, Instruction: in.Instruction,
		Dialect: in.Dialect, Emotion: in.Emotion, Role: in.Role, Tone: in.Tone,
		SessionID: in.SessionID,
	}
	audioBytes := 0
	firstChunkMs := 0
	emitChunk := func(chunk []byte) error {
		if len(chunk) == 0 {
			return nil
		}
		if firstChunkMs == 0 {
			firstChunkMs = int(time.Since(started).Milliseconds())
		}
		audioBytes += len(chunk)
		return emit(chunk)
	}

	var mime string
	var streamErr error
	if sp, ok := provider.(StreamingSpeechProvider); ok {
		mime, streamErr = sp.StreamSpeech(ctx, req, emitChunk)
	} else {
		result, err := provider.Speech(ctx, req)
		if err != nil {
			streamErr = err
		} else if result == nil || len(result.Data) == 0 {
			streamErr = core.AIUnavailable("语音合成未返回音频数据")
		} else {
			mime = result.Mime
			// 非流式厂商按 16KB 分片下发，保证客户端渐进可播。
			const chunkSize = 16 << 10
			for off := 0; off < len(result.Data); off += chunkSize {
				end := off + chunkSize
				if end > len(result.Data) {
					end = len(result.Data)
				}
				if err := emitChunk(result.Data[off:end]); err != nil {
					streamErr = err
					break
				}
			}
		}
	}

	settleCtx := context.WithoutCancel(ctx)
	row := UsageLog{
		Capability: CapTTS,
		Scene:      scene,
		Provider:   rp.ProviderKey,
		Model:      rp.Model,
		UserType:   userType,
		UserID:     in.UserID,
		Quantity:   quantity,
		Unit:       "千字符",
		LatencyMs:  int(time.Since(started).Milliseconds()),
		RequestID:  requestID,
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
			"text": text, "voice": voice, "format": format, "mode": "stream",
		}),
		ResponseJSON: logPayload(map[string]any{
			"mime": mime, "characters": runes, "audioBytes": audioBytes,
			"firstChunkMs": firstChunkMs,
		}),
	}
	if streamErr != nil {
		if audioBytes == 0 {
			s.recordFailure(settleCtx, row, streamErr.Error())
			return streamErr
		}
		// 已经产生音频或客户端主动断开：按实际发起的合成结算，避免上游成本泄漏。
		s.settleSpeechStream(settleCtx, &row, requestID, scene, rp, voice, userType, in.UserID, quantity)
		return streamErr
	}
	s.settleSpeechStream(settleCtx, &row, requestID, scene, rp, voice, userType, in.UserID, quantity)
	return nil
}

// settleSpeechStream 结算流式语音并写入用量日志。
func (s *Service) settleSpeechStream(ctx context.Context, row *UsageLog, requestID, scene string, rp resolvedProvider, voice, userType, userID string, quantity float64) {
	if s.meter != nil {
		if res, err := s.meter.Settle(ctx, MeterInput{
			RequestID: requestID, Capability: CapTTS, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model, Variant: voice,
			UserType: userType, UserID: userID,
			Quantity: quantity, Unit: "千字符",
		}); err == nil && res != nil {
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
	_ = s.recordUsage(ctx, *row)
}
