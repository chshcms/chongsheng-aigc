package ai

import (
	"context"
	"encoding/base64"
	"errors"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// StreamSpeech 流式语音合成（SSE）：逐段输出音频分片，供实时数字人/云开播边生成边播放。
// 事件：start → audio（base64）* → done / error。
func (h *Handler) StreamSpeech(c *gin.Context) {
	var req struct {
		Text         string   `json:"text" binding:"required"`
		Voice        string   `json:"voice"`
		Format       string   `json:"format"`
		ProviderKey  string   `json:"providerKey"`
		Model        string   `json:"model"`
		Scene        string   `json:"scene"`
		RequestID    string   `json:"requestId"`
		Speed        float64  `json:"speed"`
		Pitch        int      `json:"pitch"`
		Instructions []string `json:"instructions"`
		Instruction  string   `json:"instruction"`
		Dialect      string   `json:"dialect"`
		Emotion      string   `json:"emotion"`
		Role         string   `json:"role"`
		Tone         string   `json:"tone"`
		SessionID    string   `json:"sessionId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	in := SpeechInput{
		Text:         req.Text,
		Voice:        req.Voice,
		Format:       req.Format,
		ProviderKey:  req.ProviderKey,
		Model:        req.Model,
		Scene:        req.Scene,
		RequestID:    req.RequestID,
		UserType:     userTypeOf(auth),
		UserID:       userIDOf(auth),
		Speed:        req.Speed,
		Pitch:        req.Pitch,
		Instructions: req.Instructions,
		Instruction:  req.Instruction,
		Dialect:      req.Dialect,
		Emotion:      req.Emotion,
		Role:         req.Role,
		Tone:         req.Tone,
		SessionID:    req.SessionID,
	}

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	flush := sseHeaders(c)
	metaCh := make(chan SpeechStreamMeta, 1)
	chunkCh := make(chan []byte, 64)
	errCh := make(chan error, 1)

	go func() {
		err := h.svc.StreamSpeech(ctx, in,
			func(meta SpeechStreamMeta) error {
				metaCh <- meta
				return nil
			},
			func(chunk []byte) error {
				select {
				case chunkCh <- chunk:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			},
		)
		close(chunkCh)
		errCh <- err
	}()

	var meta SpeechStreamMeta
	select {
	case meta = <-metaCh:
	case err := <-errCh:
		sseWrite(c, "error", gin.H{"message": sseErrorText(err)})
		flush()
		return
	}
	sseWrite(c, "start", meta)
	flush()

	seq := 0
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case chunk, ok := <-chunkCh:
			if !ok {
				goto finished
			}
			seq++
			sseWrite(c, "audio", gin.H{
				"seq":   seq,
				"data":  base64.StdEncoding.EncodeToString(chunk),
				"bytes": len(chunk),
			})
			flush()
		case <-ticker.C:
			_, _ = c.Writer.WriteString(": ping\n\n")
			flush()
		case <-c.Request.Context().Done():
			cancel()
			return
		}
	}

finished:
	if err := <-errCh; err != nil {
		sseWrite(c, "error", gin.H{"message": sseErrorText(err)})
		flush()
		return
	}
	sseWrite(c, "done", gin.H{
		"requestId":  meta.RequestID,
		"provider":   meta.Provider,
		"model":      meta.Model,
		"voice":      meta.Voice,
		"format":     meta.Format,
		"characters": meta.Characters,
		"chunks":     seq,
	})
	flush()
}

// sseErrorText 提取流式响应中的可读错误信息。
func sseErrorText(err error) string {
	if err == nil {
		return ""
	}
	var appErr *core.AppError
	if errors.As(err, &appErr) && appErr.Message != "" {
		return appErr.Message
	}
	return err.Error()
}
