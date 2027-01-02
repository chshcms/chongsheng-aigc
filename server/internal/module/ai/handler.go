package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// Handler AI 模块 HTTP 入口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// ---------- 目录与厂商 ----------

func (h *Handler) PlatformCatalog(c *gin.Context) {
	list, err := h.svc.ListAllCatalog(c.Request.Context(), c.Query("capability"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) Catalog(c *gin.Context) {
	h.catalog(c)
}

// ClientCatalog 客户端模型选择：仅返回当前租户已配置可用的厂商模型。
func (h *Handler) ClientCatalog(c *gin.Context) {
	list, err := h.svc.ListAvailableCatalog(c.Request.Context(), c.Query("capability"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) catalog(c *gin.Context) {
	var list []CatalogView
	var err error
	if core.TenantFrom(c.Request.Context()) != nil {
		// 后台/成员端只展示当前租户已配置且可用的模型。
		list, err = h.svc.ListAvailableCatalog(c.Request.Context(), c.Query("capability"))
	} else {
		list, err = h.svc.ListCatalog(c.Request.Context(), c.Query("capability"))
	}
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) PlatformProviders(c *gin.Context) {
	list, err := h.svc.ListPlatformProviders(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) SavePlatformProvider(c *gin.Context) {
	var req saveProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SavePlatformProvider(c.Request.Context(), req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) CreatePlatformCatalog(c *gin.Context) {
	var req catalogRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.CreateCatalog(c.Request.Context(), req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) UpdatePlatformCatalog(c *gin.Context) {
	var req catalogRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.UpdateCatalog(c.Request.Context(), c.Param("providerKey"), req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) DeletePlatformCatalog(c *gin.Context) {
	if err := h.svc.DeleteCatalog(c.Request.Context(), c.Param("providerKey")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) TenantAccess(c *gin.Context) {
	view, err := h.svc.Access(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) TenantProviders(c *gin.Context) {
	list, err := h.svc.ListTenantProviders(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) SaveTenantProvider(c *gin.Context) {
	var req saveProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveTenantProvider(c.Request.Context(), req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

type saveProviderRequest struct {
	ProviderKey string               `json:"providerKey" binding:"required"`
	BaseURL     string               `json:"baseUrl"`
	APIKey      string               `json:"apiKey"`
	Keys        []providerKeyRequest `json:"keys"`
	Enabled     *bool                `json:"enabled"`
	Models      []ModelSpec          `json:"models"`
}

type providerKeyRequest struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	APIKey       string   `json:"apiKey"`
	Capabilities []string `json:"capabilities"`
	Weight       int      `json:"weight"`
	Enabled      *bool    `json:"enabled"`
}

func (r saveProviderRequest) toInput() SaveProviderInput {
	var keys []ProviderKeyInput
	// nil 表示未提交密钥列表（保留原配置），空数组表示清空。
	if r.Keys != nil {
		keys = make([]ProviderKeyInput, 0, len(r.Keys))
		for _, k := range r.Keys {
			keys = append(keys, ProviderKeyInput{
				ID:           strings.TrimSpace(k.ID),
				Name:         strings.TrimSpace(k.Name),
				APIKey:       strings.TrimSpace(k.APIKey),
				Capabilities: k.Capabilities,
				Weight:       k.Weight,
				Enabled:      k.Enabled,
			})
		}
	}
	return SaveProviderInput{
		ProviderKey: strings.TrimSpace(r.ProviderKey),
		BaseURL:     strings.TrimSpace(r.BaseURL),
		APIKey:      strings.TrimSpace(r.APIKey),
		Keys:        keys,
		Enabled:     r.Enabled,
		Models:      r.Models,
	}
}

type catalogRequest struct {
	ProviderKey    string      `json:"providerKey"`
	Name           string      `json:"name"`
	DefaultBaseURL string      `json:"defaultBaseUrl"`
	Logo           string      `json:"logo"`
	Capabilities   []string    `json:"capabilities"`
	Notes          string      `json:"notes"`
	Models         []ModelSpec `json:"models"`
	Enabled        *bool       `json:"enabled"`
}

func (r catalogRequest) toInput() CatalogInput {
	return CatalogInput{
		ProviderKey:    strings.TrimSpace(r.ProviderKey),
		Name:           strings.TrimSpace(r.Name),
		DefaultBaseURL: strings.TrimSpace(r.DefaultBaseURL),
		Logo:           strings.TrimSpace(r.Logo),
		Capabilities:   r.Capabilities,
		Notes:          strings.TrimSpace(r.Notes),
		Models:         r.Models,
		Enabled:        r.Enabled,
	}
}

// ---------- 对话 ----------

type chatRequest struct {
	ConversationID   string        `json:"conversationId"`
	ProviderKey      string        `json:"providerKey"`
	Model            string        `json:"model"`
	Scene            string        `json:"scene"`
	Temperature      float64       `json:"temperature"`
	MaxTokens        int           `json:"maxTokens"`
	Messages         []ChatMessage `json:"messages"`
	KnowledgeBaseIDs []string      `json:"knowledgeBaseIds"`
	PromptKey        string        `json:"promptKey"`
	Stream           *bool         `json:"stream"`
}

// ChatCompletions 流式对话（SSE），事件规范见 docs/02-backend.md 5.4。
func (h *Handler) ChatCompletions(c *gin.Context) {
	var req chatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	streaming := req.Stream != nil && *req.Stream
	auth := core.AuthFrom(c.Request.Context())
	sess, err := h.svc.PrepareChat(c.Request.Context(), ChatInput{
		ConversationID:   req.ConversationID,
		ProviderKey:      req.ProviderKey,
		Model:            req.Model,
		Scene:            req.Scene,
		RequestID:        requestID(c),
		Messages:         req.Messages,
		Temperature:      req.Temperature,
		MaxTokens:        req.MaxTokens,
		UserType:         userTypeOf(auth),
		UserID:           userIDOf(auth),
		KnowledgeBaseIDs: req.KnowledgeBaseIDs,
		PromptKey:        req.PromptKey,
	})
	if err != nil {
		// 流式客户端（小程序分块请求）读不到非 200 的错误体，改为 200 + SSE error 事件。
		if streaming {
			sseFail(c, err)
			return
		}
		core.Fail(c, err)
		return
	}

	flush := sseHeaders(c)
	h.streamChatSession(c, sess, auth, flush)
}

// sseFail 以 SSE error 事件返回前置校验错误，保证流式客户端能拿到可读提示。
func sseFail(c *gin.Context, err error) {
	message := err.Error()
	var appErr *core.AppError
	if errors.As(err, &appErr) && appErr.Message != "" {
		message = appErr.Message
	}
	flush := sseHeaders(c)
	sseWrite(c, "error", map[string]any{"message": message})
	flush()
}

// sseHeaders 写入 SSE 响应头并返回 flush 函数。
func sseHeaders(c *gin.Context) func() {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	return func() {
		if f, ok := c.Writer.(http.Flusher); ok {
			f.Flush()
		}
	}
}

// streamChatSession 推送对话开始事件与增量内容，结束后落库并计费。
func (h *Handler) streamChatSession(c *gin.Context, sess *ChatSession, auth *core.AuthContext, flush func()) {
	sseWrite(c, "message.start", map[string]any{
		"conversationId": sess.ConversationID,
		"messageId":      sess.AssistantID,
		"provider":       sess.ProviderKey,
		"model":          sess.Model,
	})
	flush()

	var content, reasoning strings.Builder
	var usage *Usage
	finishReason := "stop"
	sawFinish := false
	sawDone := false
	var streamErr error
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

loop:
	for {
		select {
		case chunk, ok := <-sess.Chunks:
			if !ok {
				break loop
			}
			if chunk.Err != nil {
				streamErr = chunk.Err
				break loop
			}
			if chunk.Reasoning != "" {
				reasoning.WriteString(chunk.Reasoning)
				sseWrite(c, "reasoning.delta", gin.H{"delta": chunk.Reasoning})
			}
			if chunk.Delta != "" {
				content.WriteString(chunk.Delta)
				sseWrite(c, "message.delta", gin.H{"delta": chunk.Delta})
			}
			if chunk.Usage != nil {
				usage = chunk.Usage
			}
			if chunk.FinishReason != "" {
				finishReason = chunk.FinishReason
				sawFinish = true
			}
			if chunk.Done {
				sawDone = true
			}
			flush()
		case <-ticker.C:
			_, _ = c.Writer.WriteString(": ping\n\n")
			flush()
		case <-c.Request.Context().Done():
			// 客户端断开：上游已随 ctx 取消，保存已生成内容后退出。
			ctx := contextWithoutCancel(c)
			_ = h.svc.CompleteChatInterrupted(ctx, sess, auth, content.String(), reasoning.String(), usage, "客户端断开连接")
			return
		}
	}

	ctx := contextWithoutCancel(c)
	if streamErr == nil && !sawDone && !sawFinish {
		streamErr = errors.New("上游流未正常结束")
	}
	if streamErr != nil {
		message := streamErr.Error()
		partial := content.Len() > 0 || reasoning.Len() > 0
		sseWrite(c, "error", gin.H{"message": message, "partial": partial})
		flush()
		if partial {
			// 保留已生成文本并明确标记中断，同时按已确认/估算用量计费。
			_ = h.svc.CompleteChatInterrupted(ctx, sess, auth, content.String(), reasoning.String(), usage, message)
		} else {
			h.svc.FailChat(ctx, sess, auth, message)
		}
		return
	}

	if usage != nil {
		sseWrite(c, "usage", map[string]any{
			"promptTokens":     usage.PromptTokens,
			"completionTokens": usage.CompletionTokens,
			"cachedTokens":     usage.CachedTokens,
		})
	}
	sseWrite(c, "done", gin.H{"finishReason": finishReason, "messageId": sess.AssistantID})
	flush()

	if err := h.svc.CompleteChat(ctx, sess, auth, content.String(), reasoning.String(), usage); err != nil {
		return
	}
}

// AutoStream 流式自动创作：先推送能力判断，对话类继续推送增量文本，生成类推送最终任务/资产。
func (h *Handler) AutoStream(c *gin.Context) {
	var req struct {
		Prompt         string   `json:"prompt" binding:"required"`
		Images         []string `json:"images"`
		Videos         []string `json:"videos"`
		Audios         []string `json:"audios"`
		Scene          string   `json:"scene"`
		RequestID      string   `json:"requestId"`
		ConversationID string   `json:"conversationId"`
		ProviderKey    string   `json:"providerKey"`
		Model          string   `json:"model"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	prompt := strings.TrimSpace(req.Prompt)

	flush := sseHeaders(c)
	writeError := func(err error) {
		sseWrite(c, "error", gin.H{"code": 30001, "message": err.Error()})
		flush()
	}
	if prompt == "" {
		writeError(core.BadRequest("请输入创作内容"))
		return
	}

	kind := DetectCapability(prompt, len(req.Images) > 0)
	// 上传了参考视频或参考音频时固定走视频能力。
	if len(req.Videos) > 0 || len(req.Audios) > 0 {
		kind = CapVideo
	}
	sseWrite(c, "agent.decision", gin.H{"kind": kind})
	flush()

	if kind == CapChat {
		message := ChatMessage{Role: "user", Content: prompt}
		if len(req.Images) > 0 {
			message.Images = req.Images
		}
		sess, err := h.svc.PrepareChat(c.Request.Context(), ChatInput{
			ConversationID: req.ConversationID,
			ProviderKey:    req.ProviderKey,
			Model:          req.Model,
			Scene:          req.Scene,
			RequestID:      req.RequestID,
			Messages:       []ChatMessage{message},
			UserType:       userTypeOf(auth),
			UserID:         userIDOf(auth),
		})
		if err != nil {
			writeError(err)
			return
		}
		h.streamChatSession(c, sess, auth, flush)
		return
	}

	result, err := h.svc.AutoCreate(c.Request.Context(), AutoCreateInput{
		Prompt:    prompt,
		Images:    req.Images,
		Videos:    req.Videos,
		Audios:    req.Audios,
		Scene:     req.Scene,
		RequestID: req.RequestID,
		UserType:  userTypeOf(auth),
		UserID:    userIDOf(auth),
	})
	if err != nil {
		writeError(err)
		return
	}
	sseWrite(c, "agent.result", result)
	sseWrite(c, "done", gin.H{"finishReason": "stop"})
	flush()
}

func sseWrite(c *gin.Context, event string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	_, _ = c.Writer.WriteString("event: " + event + "\n")
	_, _ = c.Writer.WriteString("data: " + string(raw) + "\n\n")
}

// ---------- 生成任务 ----------

func (h *Handler) GenerateImage(c *gin.Context) {
	var req struct {
		Prompt      string `json:"prompt" binding:"required"`
		ProviderKey string `json:"providerKey"`
		Model       string `json:"model"`
		Size        string `json:"size"`
		Scene       string `json:"scene"`
		RequestID   string `json:"requestId"`
		N           int    `json:"n"`
		WebhookURL  string `json:"webhookUrl"`
		// OutputFormat 期望输出格式：gif 表示生成动图，仅支持动图的模型生效。
		OutputFormat string `json:"outputFormat"`
		// RefImage 参考图：支持 data URL 或公网图片地址，用于参考生图/改图。
		RefImage string `json:"refImage"`
		// RefImages 参考图列表，支持多图参考生图。
		RefImages []string `json:"refImages"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	view, _, err := h.svc.CreateImageTask(c.Request.Context(), CreateImageInput{
		Prompt:       req.Prompt,
		ProviderKey:  req.ProviderKey,
		Model:        req.Model,
		Size:         req.Size,
		Scene:        req.Scene,
		RequestID:    req.RequestID,
		N:            req.N,
		UserType:     userTypeOf(auth),
		UserID:       userIDOf(auth),
		WebhookURL:   req.WebhookURL,
		OutputFormat: req.OutputFormat,
		RefImage:     req.RefImage,
		RefImages:    req.RefImages,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) CreateVideoTask(c *gin.Context) {
	var req struct {
		Prompt    string   `json:"prompt" binding:"required"`
		Size      string   `json:"size"`
		Duration  int      `json:"duration"`
		RefImages []string `json:"refImages"`
		RefVideos []string `json:"refVideos"`
		RefAudios []string `json:"refAudios"`
		// 参考视频/音频时长（秒），用于按秒计价的输入费用。
		RefVideoDurations []float64 `json:"refVideoDurations"`
		RefAudioDurations []float64 `json:"refAudioDurations"`
		ProviderKey       string    `json:"providerKey"`
		Model             string    `json:"model"`
		Scene             string    `json:"scene"`
		RequestID         string    `json:"requestId"`
		WebhookURL        string    `json:"webhookUrl"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	view, _, err := h.svc.CreateVideoTask(c.Request.Context(), CreateVideoInput{
		Prompt:            req.Prompt,
		Size:              req.Size,
		Duration:          req.Duration,
		RefImages:         req.RefImages,
		RefVideos:         req.RefVideos,
		RefAudios:         req.RefAudios,
		RefVideoDurations: req.RefVideoDurations,
		RefAudioDurations: req.RefAudioDurations,
		ProviderKey:       req.ProviderKey,
		Model:             req.Model,
		Scene:             req.Scene,
		RequestID:         req.RequestID,
		UserType:          userTypeOf(auth),
		UserID:            userIDOf(auth),
		WebhookURL:        req.WebhookURL,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) CreateDigitalHumanTask(c *gin.Context) {
	var req struct {
		Prompt string `json:"prompt"`
		// Image 人物形象图片：data URL 或公网地址，必填。
		Image string `json:"image" binding:"required"`
		// Audio 驱动音频：data URL 或公网地址；为空时按文本驱动。
		Audio string `json:"audio"`
		// Voice 文本驱动时的合成音色；为空使用厂商默认音色。
		Voice       string  `json:"voice"`
		Mode        string  `json:"mode"`
		Duration    float64 `json:"duration"`
		ProviderKey string  `json:"providerKey"`
		Model       string  `json:"model"`
		Scene       string  `json:"scene"`
		RequestID   string  `json:"requestId"`
		WebhookURL  string  `json:"webhookUrl"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	view, _, err := h.svc.CreateDigitalHumanTask(c.Request.Context(), CreateDigitalHumanInput{
		Prompt:      req.Prompt,
		Image:       req.Image,
		Audio:       req.Audio,
		Voice:       req.Voice,
		Mode:        req.Mode,
		Duration:    req.Duration,
		ProviderKey: req.ProviderKey,
		Model:       req.Model,
		Scene:       req.Scene,
		RequestID:   req.RequestID,
		UserType:    userTypeOf(auth),
		UserID:      userIDOf(auth),
		WebhookURL:  req.WebhookURL,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) GenerateSpeech(c *gin.Context) {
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
	view, err := h.svc.GenerateSpeech(c.Request.Context(), SpeechInput{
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
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// PreviewSpeech 音色试听：按租户全局缓存音频文件，不写入用户资产。
func (h *Handler) PreviewSpeech(c *gin.Context) {
	var req struct {
		Text         string   `json:"text"`
		Voice        string   `json:"voice"`
		ProviderKey  string   `json:"providerKey"`
		Model        string   `json:"model"`
		Speed        float64  `json:"speed"`
		Pitch        int      `json:"pitch"`
		Instructions []string `json:"instructions"`
		Instruction  string   `json:"instruction"`
		Dialect      string   `json:"dialect"`
		Emotion      string   `json:"emotion"`
		Role         string   `json:"role"`
		Tone         string   `json:"tone"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	url, err := h.svc.PreviewSpeech(c.Request.Context(), SpeechInput{
		Text:         req.Text,
		Voice:        req.Voice,
		ProviderKey:  req.ProviderKey,
		Model:        req.Model,
		Speed:        req.Speed,
		Pitch:        req.Pitch,
		Instructions: req.Instructions,
		Instruction:  req.Instruction,
		Dialect:      req.Dialect,
		Emotion:      req.Emotion,
		Role:         req.Role,
		Tone:         req.Tone,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"url": url})
}

func (h *Handler) Transcribe(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		core.Fail(c, core.BadRequest("请上传音频文件"))
		return
	}
	if fileHeader.Size > 25<<20 {
		core.Fail(c, core.BadRequest("音频文件不能超过 25MB"))
		return
	}
	file, err := fileHeader.Open()
	if err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 25<<20))
	if err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	auth := core.AuthFrom(c.Request.Context())
	reqID := c.PostForm("requestId")
	if reqID == "" {
		reqID = requestID(c)
	}
	view, err := h.svc.Transcribe(c.Request.Context(), TranscribeInput{
		Filename:    fileHeader.Filename,
		Mime:        fileHeader.Header.Get("Content-Type"),
		Data:        data,
		Language:    c.PostForm("language"),
		ProviderKey: c.PostForm("providerKey"),
		Model:       c.PostForm("model"),
		Scene:       c.PostForm("scene"),
		RequestID:   reqID,
		UserType:    userTypeOf(auth),
		UserID:      userIDOf(auth),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) GenerateMusic(c *gin.Context) {
	var req struct {
		Prompt       string `json:"prompt" binding:"required"`
		Style        string `json:"style"`
		Lyrics       string `json:"lyrics"`
		Title        string `json:"title"`
		Duration     int    `json:"duration"`
		Instrumental bool   `json:"instrumental"`
		ProviderKey  string `json:"providerKey"`
		Model        string `json:"model"`
		Scene        string `json:"scene"`
		RequestID    string `json:"requestId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	view, err := h.svc.GenerateMusic(c.Request.Context(), MusicInput{
		Prompt:       req.Prompt,
		Style:        req.Style,
		Lyrics:       req.Lyrics,
		Title:        req.Title,
		Duration:     req.Duration,
		Instrumental: req.Instrumental,
		ProviderKey:  req.ProviderKey,
		Model:        req.Model,
		Scene:        req.Scene,
		RequestID:    req.RequestID,
		UserType:     userTypeOf(auth),
		UserID:       userIDOf(auth),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// AutoCreate 自动创作：后台根据输入内容选择对话、图片、视频、音乐或语音能力。
func (h *Handler) AutoCreate(c *gin.Context) {
	var req struct {
		Prompt    string   `json:"prompt" binding:"required"`
		Images    []string `json:"images"`
		Videos    []string `json:"videos"`
		Audios    []string `json:"audios"`
		Scene     string   `json:"scene"`
		RequestID string   `json:"requestId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	view, err := h.svc.AutoCreate(c.Request.Context(), AutoCreateInput{
		Prompt:    req.Prompt,
		Images:    req.Images,
		Videos:    req.Videos,
		Audios:    req.Audios,
		Scene:     req.Scene,
		RequestID: req.RequestID,
		UserType:  userTypeOf(auth),
		UserID:    userIDOf(auth),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) GetTask(c *gin.Context) {
	view, err := h.svc.GetTask(c.Request.Context(), c.Param("id"), core.AuthFrom(c.Request.Context()))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) CancelTask(c *gin.Context) {
	view, err := h.svc.CancelTask(c.Request.Context(), c.Param("id"), core.AuthFrom(c.Request.Context()))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) ListTasks(c *gin.Context) {
	var req struct {
		Page       int    `form:"page"`
		PageSize   int    `form:"pageSize"`
		Status     string `form:"status"`
		Capability string `form:"capability"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := TaskQuery{
		PageQuery:  core.PageQuery{Page: req.Page, PageSize: req.PageSize},
		Status:     req.Status,
		Capability: req.Capability,
	}
	q.Normalize()
	list, total, err := h.svc.ListTasks(c.Request.Context(), q, core.AuthFrom(c.Request.Context()))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

func (h *Handler) PlatformTasks(c *gin.Context) {
	var req struct {
		Page       int    `form:"page"`
		PageSize   int    `form:"pageSize"`
		Status     string `form:"status"`
		Capability string `form:"capability"`
		TenantID   string `form:"tenantId"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := TaskQuery{
		PageQuery:  core.PageQuery{Page: req.Page, PageSize: req.PageSize},
		Status:     req.Status,
		Capability: req.Capability,
	}
	q.Normalize()
	list, total, err := h.svc.ListPlatformTasks(c.Request.Context(), q, req.TenantID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

func (h *Handler) PlatformTaskDetail(c *gin.Context) {
	detail, err := h.svc.GetPlatformTaskDetail(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, detail)
}

func (h *Handler) ListAssets(c *gin.Context) {
	var req struct {
		Page     int    `form:"page"`
		PageSize int    `form:"pageSize"`
		Kind     string `form:"kind"`
		UserType string `form:"userType"`
		UserID   string `form:"userId"`
		Keyword  string `form:"keyword"`
		Public   string `form:"public"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := AssetQuery{
		PageQuery: core.PageQuery{Page: req.Page, PageSize: req.PageSize},
		Kind:      req.Kind,
		UserType:  req.UserType,
		UserID:    req.UserID,
		Keyword:   req.Keyword,
		Public:    req.Public,
	}
	q.Normalize()
	list, total, err := h.svc.ListAssets(c.Request.Context(), q, core.AuthFrom(c.Request.Context()))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

// PublicWorks 站点公开作品列表，无需登录。
func (h *Handler) PublicWorks(c *gin.Context) {
	limit := 24
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil {
			limit = value
		}
	}
	// page 从 1 开始：站点作品列表上拉加载时按页追加，未传 page 时沿用 limit 取首页。
	page := 0
	if raw := strings.TrimSpace(c.Query("page")); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value > 0 {
			page = value
		}
	}
	offset := 0
	if page > 1 {
		offset = (page - 1) * limit
	}
	list, err := h.svc.PublicWorks(c.Request.Context(), strings.TrimSpace(c.Query("kind")), limit, offset)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// TranslateSiteTexts 站点装修文案翻译，无需登录。
// 译文按「租户 + 语言 + 原文」缓存在服务端，同一文案只会调用一次模型。
func (h *Handler) TranslateSiteTexts(c *gin.Context) {
	var req struct {
		Texts  []string `json:"texts"`
		Locale string   `json:"locale"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	list, err := h.svc.TranslateSiteTexts(c.Request.Context(), req.Texts, req.Locale)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"translations": list})
}

// DeleteAsset 软删除资产记录（文件保留）。
func (h *Handler) DeleteAsset(c *gin.Context) {
	if err := h.svc.DeleteAsset(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// ClientAsset 资产详情：本人资产或公开作品，未登录只能查看公开作品。
func (h *Handler) ClientAsset(c *gin.Context) {
	view, err := h.svc.ClientAsset(c.Request.Context(), core.AuthFrom(c.Request.Context()), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// DeleteClientAsset C 端用户删除自己的资产（软删除，文件保留）。
func (h *Handler) DeleteClientAsset(c *gin.Context) {
	auth := core.AuthFrom(c.Request.Context())
	if auth == nil {
		core.Fail(c, core.Unauthorized("未登录"))
		return
	}
	if err := h.svc.DeleteClientAsset(c.Request.Context(), userTypeOf(auth), auth.SubjectID, c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// SetAssetPublic 切换资产公开状态，隐藏后站点作品列表不再展示。
func (h *Handler) SetAssetPublic(c *gin.Context) {
	var req struct {
		Public *bool `json:"public"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Public == nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	if err := h.svc.SetAssetPublic(c.Request.Context(), c.Param("id"), *req.Public); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// ListUsageLogs 租户 AI 调用日志。
func (h *Handler) ListUsageLogs(c *gin.Context) {
	var req struct {
		Page       int    `form:"page"`
		PageSize   int    `form:"pageSize"`
		Capability string `form:"capability"`
		Provider   string `form:"provider"`
		UserType   string `form:"userType"`
		UserID     string `form:"userId"`
		Keyword    string `form:"keyword"`
		Status     string `form:"status"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := UsageLogQuery{
		PageQuery:  core.PageQuery{Page: req.Page, PageSize: req.PageSize},
		Capability: req.Capability,
		Provider:   req.Provider,
		UserType:   req.UserType,
		UserID:     req.UserID,
		Keyword:    req.Keyword,
		Status:     req.Status,
	}
	q.Normalize()
	list, total, err := h.svc.ListUsageLogs(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

// UsageLogStats 租户 AI 调用日志汇总（按用户/能力过滤）。
func (h *Handler) UsageLogStats(c *gin.Context) {
	var req struct {
		Capability string `form:"capability"`
		Provider   string `form:"provider"`
		UserType   string `form:"userType"`
		UserID     string `form:"userId"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	stats, err := h.svc.UsageLogStats(c.Request.Context(), UsageLogQuery{
		Capability: req.Capability, Provider: req.Provider, UserType: req.UserType, UserID: req.UserID,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, stats)
}

// PlatformUsageLogs 平台侧查看指定站点的 AI 请求日志。
// PlatformLogs 平台统一 AI 日志列表（跨站点），支持按站点、能力、结果、厂商与关键词过滤。
func (h *Handler) PlatformLogs(c *gin.Context) {
	var req struct {
		TenantID   string `form:"tenantId"`
		Page       int    `form:"page"`
		PageSize   int    `form:"pageSize"`
		Capability string `form:"capability"`
		Provider   string `form:"provider"`
		Keyword    string `form:"keyword"`
		Status     string `form:"status"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := UsageLogQuery{
		PageQuery:  core.PageQuery{Page: req.Page, PageSize: req.PageSize},
		TenantID:   req.TenantID,
		Capability: req.Capability,
		Provider:   req.Provider,
		Keyword:    req.Keyword,
		Status:     req.Status,
	}
	q.Normalize()
	list, total, err := h.svc.ListPlatformAILogs(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

func (h *Handler) PlatformUsageLogs(c *gin.Context) {
	var req struct {
		TenantID   string `form:"tenantId"`
		Page       int    `form:"page"`
		PageSize   int    `form:"pageSize"`
		Capability string `form:"capability"`
		Provider   string `form:"provider"`
		UserID     string `form:"userId"`
		Keyword    string `form:"keyword"`
		Status     string `form:"status"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	if req.TenantID == "" {
		core.Fail(c, core.BadRequest("缺少租户 ID"))
		return
	}
	if h.svc.tenants == nil {
		core.Fail(c, core.Internal(nil))
		return
	}
	tc, err := h.svc.tenants.PlatformContext(c.Request.Context(), req.TenantID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	q := UsageLogQuery{
		PageQuery:  core.PageQuery{Page: req.Page, PageSize: req.PageSize},
		Capability: req.Capability,
		Provider:   req.Provider,
		UserID:     req.UserID,
		Keyword:    req.Keyword,
		Status:     req.Status,
	}
	q.Normalize()
	list, total, err := h.svc.ListUsageLogsForTenant(c.Request.Context(), tc, q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

// ---------- 会话 ----------

func (h *Handler) ListConversations(c *gin.Context) {
	var req struct {
		Page     int `form:"page"`
		PageSize int `form:"pageSize"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := core.PageQuery{Page: req.Page, PageSize: req.PageSize}
	q.Normalize()
	list, total, err := h.svc.ListConversations(c.Request.Context(), core.AuthFrom(c.Request.Context()), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q))
}

func (h *Handler) ListMessages(c *gin.Context) {
	var req struct {
		Page     int `form:"page"`
		PageSize int `form:"pageSize"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := core.PageQuery{Page: req.Page, PageSize: req.PageSize}
	q.Normalize()
	list, total, err := h.svc.ListMessages(c.Request.Context(), c.Param("id"), q, core.AuthFrom(c.Request.Context()))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q))
}

func (h *Handler) DeleteConversation(c *gin.Context) {
	if err := h.svc.DeleteConversation(c.Request.Context(), c.Param("id"), core.AuthFrom(c.Request.Context())); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func requestID(c *gin.Context) string {
	if id := strings.TrimSpace(c.GetHeader("X-Request-Id")); id != "" {
		return id
	}
	return core.NewID()
}

// stringListOf 兼容字符串与字符串数组两种入参写法。
func stringListOf(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return []string{one}
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		return many
	}
	return nil
}

// Embeddings 文本向量化。
func (h *Handler) Embeddings(c *gin.Context) {
	var req struct {
		Input       json.RawMessage `json:"input" binding:"required"`
		ProviderKey string          `json:"providerKey"`
		Model       string          `json:"model"`
		Scene       string          `json:"scene"`
		RequestID   string          `json:"requestId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	view, err := h.svc.EmbedTexts(c.Request.Context(), EmbeddingInput{
		Input:       stringListOf(req.Input),
		ProviderKey: req.ProviderKey,
		Model:       req.Model,
		Scene:       req.Scene,
		RequestID:   req.RequestID,
		UserType:    userTypeOf(auth),
		UserID:      userIDOf(auth),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// Rerank 文本重排。
func (h *Handler) Rerank(c *gin.Context) {
	var req struct {
		Query       string   `json:"query" binding:"required"`
		Documents   []string `json:"documents" binding:"required"`
		TopN        int      `json:"topN"`
		ProviderKey string   `json:"providerKey"`
		Model       string   `json:"model"`
		Scene       string   `json:"scene"`
		RequestID   string   `json:"requestId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	view, err := h.svc.Rerank(c.Request.Context(), RerankInput{
		Query:       req.Query,
		Documents:   req.Documents,
		TopN:        req.TopN,
		ProviderKey: req.ProviderKey,
		Model:       req.Model,
		Scene:       req.Scene,
		RequestID:   req.RequestID,
		UserType:    userTypeOf(auth),
		UserID:      userIDOf(auth),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// Moderations 内容审核。
func (h *Handler) Moderations(c *gin.Context) {
	var req struct {
		Input       json.RawMessage `json:"input" binding:"required"`
		ProviderKey string          `json:"providerKey"`
		Model       string          `json:"model"`
		Scene       string          `json:"scene"`
		RequestID   string          `json:"requestId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	view, err := h.svc.Moderate(c.Request.Context(), ModerationInput{
		Input:       stringListOf(req.Input),
		ProviderKey: req.ProviderKey,
		Model:       req.Model,
		Scene:       req.Scene,
		RequestID:   req.RequestID,
		UserType:    userTypeOf(auth),
		UserID:      userIDOf(auth),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// GenerateAudio 音频生成。
func (h *Handler) GenerateAudio(c *gin.Context) {
	var req struct {
		Text        string `json:"text" binding:"required"`
		Voice       string `json:"voice"`
		Format      string `json:"format"`
		Instruct    string `json:"instruct"`
		ProviderKey string `json:"providerKey"`
		Model       string `json:"model"`
		Scene       string `json:"scene"`
		RequestID   string `json:"requestId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	if req.RequestID == "" {
		req.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	view, err := h.svc.GenerateAudio(c.Request.Context(), AudioGenInput{
		Text:        req.Text,
		Voice:       req.Voice,
		Format:      req.Format,
		Instruct:    req.Instruct,
		ProviderKey: req.ProviderKey,
		Model:       req.Model,
		Scene:       req.Scene,
		RequestID:   req.RequestID,
		UserType:    userTypeOf(auth),
		UserID:      userIDOf(auth),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// CloneVoice 音色复刻：multipart 上传样音。
func (h *Handler) CloneVoice(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		core.Fail(c, core.BadRequest("请上传音色样音"))
		return
	}
	if fileHeader.Size > 10<<20 {
		core.Fail(c, core.BadRequest("样音文件不能超过 10MB"))
		return
	}
	file, err := fileHeader.Open()
	if err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 10<<20))
	if err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	reqID := c.PostForm("requestId")
	if reqID == "" {
		reqID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	view, err := h.svc.CloneVoice(c.Request.Context(), VoiceCloneInput{
		Name:        c.PostForm("name"),
		Text:        c.PostForm("text"),
		Filename:    fileHeader.Filename,
		Mime:        fileHeader.Header.Get("Content-Type"),
		Audio:       data,
		ProviderKey: c.PostForm("providerKey"),
		Model:       c.PostForm("model"),
		Scene:       c.PostForm("scene"),
		RequestID:   reqID,
		UserType:    userTypeOf(auth),
		UserID:      userIDOf(auth),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// DesignVoice 音色设计：根据文字描述生成定制音色。
func (h *Handler) DesignVoice(c *gin.Context) {
	var in struct {
		Name        string `json:"name"`
		Prompt      string `json:"prompt"`
		PreviewText string `json:"previewText"`
		Language    string `json:"language"`
		ProviderKey string `json:"providerKey"`
		Model       string `json:"model"`
		Scene       string `json:"scene"`
		RequestID   string `json:"requestId"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		core.Fail(c, core.BadRequest("请求参数格式不正确"))
		return
	}
	if strings.TrimSpace(in.RequestID) == "" {
		in.RequestID = requestID(c)
	}
	auth := core.AuthFrom(c.Request.Context())
	view, err := h.svc.DesignVoice(c.Request.Context(), VoiceDesignInput{
		Name: in.Name, Prompt: in.Prompt, PreviewText: in.PreviewText, Language: in.Language,
		ProviderKey: in.ProviderKey, Model: in.Model, Scene: in.Scene,
		RequestID: in.RequestID, UserType: userTypeOf(auth), UserID: userIDOf(auth),
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func contextWithoutCancel(c *gin.Context) context.Context {
	return context.WithoutCancel(c.Request.Context())
}
