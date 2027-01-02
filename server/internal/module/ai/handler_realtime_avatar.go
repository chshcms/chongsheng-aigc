package ai

import (
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// CreateRealtimeAvatarSession 创建实时数字人会话。
func (h *Handler) CreateRealtimeAvatarSession(c *gin.Context) {
	var req struct {
		Image       string `json:"image" binding:"required"`
		Mode        string `json:"mode"`
		Voice       string `json:"voice"`
		ProviderKey string `json:"providerKey"`
		Model       string `json:"model"`
		Scene       string `json:"scene"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	auth := core.AuthFrom(c.Request.Context())
	tenantID := ""
	if auth != nil {
		tenantID = auth.TenantID
	}
	view, err := h.svc.CreateRealtimeAvatarSession(c.Request.Context(), RealtimeAvatarSessionInput{
		Image:       req.Image,
		Mode:        req.Mode,
		Voice:       req.Voice,
		ProviderKey: req.ProviderKey,
		Model:       req.Model,
		Scene:       req.Scene,
		UserType:    userTypeOf(auth),
		UserID:      userIDOf(auth),
		TenantID:    tenantID,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SubmitRealtimeAvatarUtterance 向实时数字人会话提交一段讲解，后台生成完成后经 SSE 推送。
func (h *Handler) SubmitRealtimeAvatarUtterance(c *gin.Context) {
	var req struct {
		Text       string `json:"text"`
		Audio      string `json:"audio"`
		PCM        string `json:"pcm"`
		ActionText string `json:"actionText"`
		Mode       string `json:"mode"`
		Voice      string `json:"voice"`
		RequestID  string `json:"requestId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	view, err := h.svc.SubmitRealtimeAvatarUtterance(c.Request.Context(), c.Param("id"), RealtimeAvatarUtteranceInput{
		Text:       req.Text,
		Audio:      req.Audio,
		PCM:        req.PCM,
		ActionText: req.ActionText,
		Mode:       req.Mode,
		Voice:      req.Voice,
		RequestID:  req.RequestID,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// StreamRealtimeAvatarEvents 实时数字人事件流（SSE）：先回放历史事件，再推送实时分段事件。
// 事件：session.ready / segment.queued / segment.ready / segment.failed / session.closed。
func (h *Handler) StreamRealtimeAvatarEvents(c *gin.Context) {
	sess, history, ch, unsub, err := h.svc.SubscribeRealtimeAvatarSessionEvents(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	defer unsub()
	flush := sseHeaders(c)
	sseWrite(c, "session.ready", RealtimeAvatarSessionMeta{
		SessionID: sess.ID, Provider: sess.ProviderKey, Model: sess.Model,
		Mode: sess.Mode, CreatedAt: sess.CreatedAt.UTC().Format(time.RFC3339),
		Streaming: sess.Streaming, RTC: sessionRTC(sess),
	})
	for _, ev := range history {
		sseWrite(c, ev.Type, ev)
	}
	flush()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return
			}
			sseWrite(c, ev.Type, ev)
			flush()
		case <-ticker.C:
			_, _ = c.Writer.WriteString(": ping\n\n")
			flush()
		case <-c.Request.Context().Done():
			return
		}
	}
}

// InterruptRealtimeAvatarSession 打断实时数字人当前播报。
func (h *Handler) InterruptRealtimeAvatarSession(c *gin.Context) {
	if err := h.svc.InterruptRealtimeAvatarSession(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"interrupted": true})
}

// CloseRealtimeAvatarSession 关闭实时数字人会话。
func (h *Handler) CloseRealtimeAvatarSession(c *gin.Context) {
	if err := h.svc.CloseRealtimeAvatarSession(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"closed": true})
}
