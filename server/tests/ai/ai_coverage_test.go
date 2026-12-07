package ai_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/ai"
	"github.com/gin-gonic/gin"
)

// callAI 以给定上下文调用 AI handler。
func callAI(t *testing.T, h gin.HandlerFunc, ctx context.Context, method, target, body string, params gin.Params) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	c.Request = req.WithContext(ctx)
	c.Params = params
	h(c)
	return w
}

func aiData(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var resp struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v body=%s", err, w.Body.String())
	}
	if resp.Code != 0 {
		t.Fatalf("unexpected code %d body=%s", resp.Code, w.Body.String())
	}
	out := map[string]any{}
	if len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, &out); err != nil {
			t.Fatalf("decode data: %v", err)
		}
	}
	return out
}

func aiMemberCtx(ctx context.Context) context.Context {
	return core.WithAuth(ctx, &core.AuthContext{SubjectType: core.SubjectMember, SubjectID: "m1", Name: "Member"})
}

func aiEndUserCtx(ctx context.Context) context.Context {
	return core.WithAuth(ctx, &core.AuthContext{SubjectType: core.SubjectEndUser, SubjectID: "u1", Name: "User"})
}

// coverageMeter 记录计费调用，并可按需制造授权/结算失败。
type coverageMeter struct {
	authorizeErr error
	settleErr    error
	authorized   []ai.MeterInput
	settled      []ai.MeterInput
	refunded     []string
}

func (m *coverageMeter) Authorize(_ context.Context, in ai.MeterInput) error {
	m.authorized = append(m.authorized, in)
	return m.authorizeErr
}

func (m *coverageMeter) Settle(_ context.Context, in ai.MeterInput) (*ai.MeterResult, error) {
	m.settled = append(m.settled, in)
	if m.settleErr != nil {
		return nil, m.settleErr
	}
	return &ai.MeterResult{
		PriceItemID: "price-1", PriceVersion: "v1", UnitCost: 1, UnitInbound: 2, UnitRetail: 3,
		CostAmount: 2, InboundAmount: 4, RetailAmount: 6, QuotaUsed: 1,
	}, nil
}

func (m *coverageMeter) Refund(_ context.Context, requestID string) error {
	m.refunded = append(m.refunded, requestID)
	return nil
}

func (m *coverageMeter) ReleaseHold(_ context.Context, requestID string) error {
	return nil
}

// coverageRetriever 返回固定知识库片段。
type coverageRetriever struct {
	passages []ai.Passage
	err      error
}

func (r coverageRetriever) Retrieve(_ context.Context, _ []string, _ string, _ int) ([]ai.Passage, error) {
	return r.passages, r.err
}

func waitTaskStatus(t *testing.T, svc *ai.Service, ctx context.Context, id string) *ai.TaskView {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		view, err := svc.GetTask(ctx, id, nil)
		if err != nil {
			t.Fatalf("get task: %v", err)
		}
		if view.Status == ai.TaskSucceeded {
			return view
		}
		if view.Status == ai.TaskFailed {
			t.Fatalf("task failed: %s", view.ErrorMsg)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("task %s did not finish", id)
	return nil
}

// TestAIHandlerCatalogAndProviders 覆盖目录、厂商实例与接入概览入口。
func TestAIHandlerCatalogAndProviders(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx
	h := ai.NewHandler(svc)
	mctx := aiMemberCtx(ctx)

	if got := callAI(t, h.Catalog, mctx, http.MethodGet, "/ai/catalog?capability=chat", "", nil); got.Code != http.StatusOK {
		t.Fatalf("catalog: %s", got.Body.String())
	} else if len(got.Body.String()) < 10 {
		t.Fatalf("catalog body too small: %s", got.Body.String())
	}
	if got := callAI(t, h.PlatformCatalog, ctx, http.MethodGet, "/ai/catalog", "", nil); got.Code != http.StatusOK {
		t.Fatalf("platform catalog: %s", got.Body.String())
	}
	if got := callAI(t, h.PlatformProviders, ctx, http.MethodGet, "/ai/providers", "", nil); got.Code != http.StatusOK {
		t.Fatalf("platform providers: %s", got.Body.String())
	}
	if got := callAI(t, h.SavePlatformProvider, ctx, http.MethodPost, "/ai/providers", "{}", nil); got.Code != http.StatusBadRequest {
		t.Fatalf("missing providerKey should 400: %s", got.Body.String())
	}
	created := callAI(t, h.SavePlatformProvider, ctx, http.MethodPost, "/ai/providers",
		`{"providerKey":"openai","apiKey":"short"}`, nil)
	if created.Code != http.StatusOK {
		t.Fatalf("save provider: %s", created.Body.String())
	}
	if data := aiData(t, created); data["apiKeyMasked"] != "****" {
		t.Fatalf("short key should be fully masked: %v", data)
	}
	if got := callAI(t, h.SavePlatformProvider, ctx, http.MethodPost, "/ai/providers",
		`{"providerKey":"unknown-key"}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown provider should 400: %s", got.Body.String())
	}
	if got := callAI(t, h.TenantAccess, ctx, http.MethodGet, "/ai/access", "", nil); got.Code != http.StatusOK {
		t.Fatalf("access: %s", got.Body.String())
	}
	if got := callAI(t, h.TenantProviders, ctx, http.MethodGet, "/ai/providers", "", nil); got.Code != http.StatusOK {
		t.Fatalf("tenant providers: %s", got.Body.String())
	}
	if got := callAI(t, h.SaveTenantProvider, ctx, http.MethodPut, "/ai/providers", `{bad`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad body should 400: %s", got.Body.String())
	}
	if got := callAI(t, h.SaveTenantProvider, ctx, http.MethodPut, "/ai/providers",
		`{"providerKey":"openai","apiKey":"sk-x"}`, nil); got.Code != http.StatusForbidden {
		t.Fatalf("platform mode should reject BYOK: %s", got.Body.String())
	}
	if got := callAI(t, h.TenantAccess, context.Background(), http.MethodGet, "/ai/access", "", nil); got.Code != http.StatusForbidden {
		t.Fatalf("missing tenant should fail: %s", got.Body.String())
	}
}

// TestAIHandlerChatSSE 覆盖流式对话入口与错误分支。
func TestAIHandlerChatSSE(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx
	h := ai.NewHandler(svc)
	mctx := aiMemberCtx(ctx)

	if got := callAI(t, h.ChatCompletions, mctx, http.MethodPost, "/ai/chat/completions", `{bad`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad body should 400: %s", got.Body.String())
	}
	if got := callAI(t, h.ChatCompletions, mctx, http.MethodPost, "/ai/chat/completions", `{"messages":[]}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("empty messages should 400: %s", got.Body.String())
	}
	stream := callAI(t, h.ChatCompletions, mctx, http.MethodPost, "/ai/chat/completions",
		`{"messages":[{"role":"user","content":"你好，请介绍一下你自己"}],"requestId":"chat-sse-1"}`, nil)
	if stream.Code != http.StatusOK {
		t.Fatalf("chat: %s", stream.Body.String())
	}
	body := stream.Body.String()
	if !strings.Contains(body, "event: message.start") || !strings.Contains(body, "event: message.delta") ||
		!strings.Contains(body, "event: usage") || !strings.Contains(body, "event: done") {
		t.Fatalf("unexpected SSE body: %s", body)
	}
	// 会话已落库，可被列表接口读取。
	if got := callAI(t, h.ListConversations, aiEndUserCtx(ctx), http.MethodGet, "/ai/conversations", "", nil); got.Code != http.StatusOK {
		t.Fatalf("list conversations: %s", got.Body.String())
	}
}

// TestAIHandlerGenerationFlow 覆盖图像、视频、语音、转写、音乐与任务查询入口。
func TestAIHandlerGenerationFlow(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx
	h := ai.NewHandler(svc)
	uctx := aiEndUserCtx(ctx)
	meter := &coverageMeter{}
	svc.SetMeter(meter)

	img := callAI(t, h.GenerateImage, uctx, http.MethodPost, "/ai/images/generations",
		`{"prompt":"星空下的柴犬","requestId":"img-h-1","n":2}`, nil)
	if img.Code != http.StatusOK {
		t.Fatalf("generate image: %s", img.Body.String())
	}
	imgID, _ := aiData(t, img)["id"].(string)
	view := waitTaskStatus(t, svc, ctx, imgID)
	if len(view.Assets) != 2 {
		t.Fatalf("expected 2 image assets, got %+v", view.Assets)
	}
	if got := callAI(t, h.GenerateImage, uctx, http.MethodPost, "/ai/images/generations", `{}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("missing prompt should 400: %s", got.Body.String())
	}

	video := callAI(t, h.CreateVideoTask, uctx, http.MethodPost, "/ai/videos/generations",
		`{"prompt":"海边日落","duration":99,"requestId":"vid-h-1"}`, nil)
	if video.Code != http.StatusOK {
		t.Fatalf("generate video: %s", video.Body.String())
	}
	vidID, _ := aiData(t, video)["id"].(string)
	vv := waitTaskStatus(t, svc, ctx, vidID)
	if vv.Capability != ai.CapVideo || len(vv.Assets) != 1 {
		t.Fatalf("unexpected video task: %+v", vv)
	}
	if got := callAI(t, h.CreateVideoTask, uctx, http.MethodPost, "/ai/videos/generations", `{}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("missing video prompt should 400: %s", got.Body.String())
	}

	speech := callAI(t, h.GenerateSpeech, uctx, http.MethodPost, "/ai/audio/speech",
		`{"text":"你好世界","format":"wav","requestId":"tts-h-1"}`, nil)
	if speech.Code != http.StatusOK {
		t.Fatalf("speech: %s", speech.Body.String())
	}
	if data := aiData(t, speech); data["kind"] != ai.CapTTS {
		t.Fatalf("unexpected speech asset: %v", data)
	}
	if got := callAI(t, h.GenerateSpeech, uctx, http.MethodPost, "/ai/audio/speech", `{"text":""}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("empty text should 400: %s", got.Body.String())
	}
	if got := callAI(t, h.GenerateSpeech, uctx, http.MethodPost, "/ai/audio/speech",
		`{"text":"`+strings.Repeat("长", 2001)+`"}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("too long text should 400: %s", got.Body.String())
	}

	music := callAI(t, h.GenerateMusic, uctx, http.MethodPost, "/ai/music/generations",
		`{"prompt":"轻快钢琴","duration":0,"requestId":"music-h-1"}`, nil)
	if music.Code != http.StatusOK {
		t.Fatalf("music: %s", music.Body.String())
	}
	if data := aiData(t, music); data["kind"] != ai.CapMusic {
		t.Fatalf("unexpected music asset: %v", data)
	}
	if got := callAI(t, h.GenerateMusic, uctx, http.MethodPost, "/ai/music/generations", `{}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("missing music prompt should 400: %s", got.Body.String())
	}
	if got := callAI(t, h.GenerateMusic, uctx, http.MethodPost, "/ai/music/generations",
		`{"prompt":"x","duration":31}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("music too long should 400: %s", got.Body.String())
	}

	// 音频转写：multipart 上传。
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, _ := writer.CreateFormFile("file", "sample.wav")
	_, _ = part.Write(make([]byte, 2048))
	_ = writer.WriteField("language", "zh")
	_ = writer.WriteField("requestId", "asr-h-1")
	_ = writer.Close()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodPost, "/ai/audio/transcriptions", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	c.Request = req.WithContext(uctx)
	h.Transcribe(c)
	if w.Code != http.StatusOK {
		t.Fatalf("transcribe: %s", w.Body.String())
	}
	if data := aiData(t, w); data["text"] == "" {
		t.Fatalf("empty transcription: %v", data)
	}
	if got := callAI(t, h.Transcribe, uctx, http.MethodPost, "/ai/audio/transcriptions", "", nil); got.Code != http.StatusBadRequest {
		t.Fatalf("missing file should 400: %s", got.Body.String())
	}

	if got := callAI(t, h.GetTask, uctx, http.MethodGet, "/ai/tasks/"+imgID, "", gin.Params{{Key: "id", Value: imgID}}); got.Code != http.StatusOK {
		t.Fatalf("get task: %s", got.Body.String())
	}
	if got := callAI(t, h.GetTask, uctx, http.MethodGet, "/ai/tasks/missing", "", gin.Params{{Key: "id", Value: "missing"}}); got.Code != http.StatusNotFound {
		t.Fatalf("missing task should 404: %s", got.Body.String())
	}
	if got := callAI(t, h.ListTasks, uctx, http.MethodGet, "/ai/tasks?page=1&pageSize=10&capability=image", "", nil); got.Code != http.StatusOK {
		t.Fatalf("list tasks: %s", got.Body.String())
	}
	if got := callAI(t, h.ListAssets, uctx, http.MethodGet, "/ai/assets?page=1&pageSize=10&kind=image", "", nil); got.Code != http.StatusOK {
		t.Fatalf("list assets: %s", got.Body.String())
	}
	// 软删除：列表不再返回，但记录与文件保留（deleted_at 已填充）。
	var assetRows []ai.Asset
	if err := database.Scoped(ctx, env.db).Where("kind = ?", ai.CapImage).Limit(1).Find(&assetRows).Error; err != nil || len(assetRows) == 0 {
		t.Fatalf("prepare asset: %v", err)
	}
	targetID := assetRows[0].ID
	if got := callAI(t, h.DeleteAsset, uctx, http.MethodDelete, "/ai/assets/"+targetID, "", gin.Params{{Key: "id", Value: targetID}}); got.Code != http.StatusOK {
		t.Fatalf("delete asset: %s", got.Body.String())
	}
	var visible int64
	if err := database.Scoped(ctx, env.db).Model(&ai.Asset{}).Where("id = ?", targetID).Count(&visible).Error; err != nil || visible != 0 {
		t.Fatalf("asset should be hidden after delete: %v %d", err, visible)
	}
	var kept int64
	if err := database.Scoped(ctx, env.db).Unscoped().Model(&ai.Asset{}).Where("id = ? AND deleted_at IS NOT NULL", targetID).Count(&kept).Error; err != nil || kept != 1 {
		t.Fatalf("asset record should be kept: %v %d", err, kept)
	}
	if got := callAI(t, h.DeleteAsset, uctx, http.MethodDelete, "/ai/assets/"+targetID, "", gin.Params{{Key: "id", Value: targetID}}); got.Code != http.StatusNotFound {
		t.Fatalf("deleted asset should 404: %s", got.Body.String())
	}
	if len(meter.settled) == 0 {
		t.Fatalf("expected meter settle calls")
	}
}

// TestAIHandlerCancelTask 覆盖任务取消、归属校验与计费退款。
func TestAIHandlerCancelTask(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx
	h := ai.NewHandler(svc)
	meter := &coverageMeter{}
	svc.SetMeter(meter)
	uctx := aiEndUserCtx(ctx)

	task := ai.GenerationTask{
		ID: core.NewID(), Capability: ai.CapImage, Scene: "image.text2img", Provider: "mock",
		Model: "mock-image", UserType: "end_user", UserID: "u1", ParamsJSON: "{}",
		Status: ai.TaskQueued, RequestID: "cancel-req-1", MaxAttempts: 3,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := database.Scoped(ctx, env.db).Create(&task).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}
	canceled := callAI(t, h.CancelTask, uctx, http.MethodPost, "/ai/tasks/cancel", "", gin.Params{{Key: "id", Value: task.ID}})
	if canceled.Code != http.StatusOK {
		t.Fatalf("cancel task: %s", canceled.Body.String())
	}
	if data := aiData(t, canceled); data["status"] != ai.TaskCanceled {
		t.Fatalf("unexpected task status: %v", data)
	}
	if len(meter.refunded) != 1 || meter.refunded[0] != "cancel-req-1" {
		t.Fatalf("expected refund, got %v", meter.refunded)
	}
	if got := callAI(t, h.CancelTask, uctx, http.MethodPost, "/ai/tasks/cancel", "", gin.Params{{Key: "id", Value: task.ID}}); got.Code != http.StatusConflict {
		t.Fatalf("cancel succeeded task should fail: %s", got.Body.String())
	}
	if got := callAI(t, h.CancelTask, uctx, http.MethodPost, "/ai/tasks/cancel", "", gin.Params{{Key: "id", Value: "missing"}}); got.Code != http.StatusNotFound {
		t.Fatalf("cancel missing should 404: %s", got.Body.String())
	}
	// C 端用户不能取消其他用户的任务。
	foreign := ai.GenerationTask{
		ID: core.NewID(), Capability: ai.CapImage, Scene: "x", Provider: "mock", Model: "mock-image",
		UserType: "end_user", UserID: "u2", ParamsJSON: "{}", Status: ai.TaskQueued,
		RequestID: "cancel-req-2", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := database.Scoped(ctx, env.db).Create(&foreign).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}
	if got := callAI(t, h.CancelTask, uctx, http.MethodPost, "/ai/tasks/cancel", "", gin.Params{{Key: "id", Value: foreign.ID}}); got.Code != http.StatusNotFound {
		t.Fatalf("foreign task should 404: %s", got.Body.String())
	}
}

// TestAIHandlerPromptsAndModeration 覆盖提示词与审核规则的 HTTP 入口。
func TestAIHandlerPromptsAndModeration(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx
	h := ai.NewHandler(svc)

	if got := callAI(t, h.SavePrompt, ctx, http.MethodPost, "/ai/prompts", `{bad`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad body should 400: %s", got.Body.String())
	}
	if got := callAI(t, h.SavePrompt, ctx, http.MethodPost, "/ai/prompts", `{"key":""}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("empty key should 400: %s", got.Body.String())
	}
	saved := callAI(t, h.SavePrompt, ctx, http.MethodPost, "/ai/prompts",
		`{"key":"assistant","name":"助手","content":"你是{{name}}","variables":["name"],"enabled":true}`, nil)
	if saved.Code != http.StatusOK {
		t.Fatalf("save prompt: %s", saved.Body.String())
	}
	promptID, _ := aiData(t, saved)["id"].(string)
	if got := callAI(t, h.SavePrompt, ctx, http.MethodPost, "/ai/prompts",
		`{"id":"missing","key":"assistant","name":"x","content":"y"}`, nil); got.Code != http.StatusNotFound {
		t.Fatalf("update missing prompt should 404: %s", got.Body.String())
	}
	if got := callAI(t, h.ListPrompts, ctx, http.MethodGet, "/ai/prompts", "", nil); got.Code != http.StatusOK {
		t.Fatalf("list prompts: %s", got.Body.String())
	}
	if got := callAI(t, h.DeletePrompt, ctx, http.MethodDelete, "/ai/prompts/missing", "", gin.Params{{Key: "id", Value: "missing"}}); got.Code != http.StatusNotFound {
		t.Fatalf("delete missing prompt should 404: %s", got.Body.String())
	}
	if got := callAI(t, h.DeletePrompt, ctx, http.MethodDelete, "/ai/prompts/"+promptID, "", gin.Params{{Key: "id", Value: promptID}}); got.Code != http.StatusOK {
		t.Fatalf("delete prompt: %s", got.Body.String())
	}

	if got := callAI(t, h.SaveModerationRule, ctx, http.MethodPost, "/ai/moderation-rules", `{bad`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad moderation body should 400: %s", got.Body.String())
	}
	if got := callAI(t, h.SaveModerationRule, ctx, http.MethodPost, "/ai/moderation-rules", `{"keyword":""}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("empty keyword should 400: %s", got.Body.String())
	}
	rule := callAI(t, h.SaveModerationRule, ctx, http.MethodPost, "/ai/moderation-rules", `{"keyword":"敏感词","scene":"chat"}`, nil)
	if rule.Code != http.StatusOK {
		t.Fatalf("save rule: %s", rule.Body.String())
	}
	ruleID, _ := aiData(t, rule)["id"].(string)
	if got := callAI(t, h.SaveModerationRule, ctx, http.MethodPost, "/ai/moderation-rules",
		`{"id":"missing","keyword":"x"}`, nil); got.Code != http.StatusNotFound {
		t.Fatalf("update missing rule should 404: %s", got.Body.String())
	}
	if got := callAI(t, h.ListModerationRules, ctx, http.MethodGet, "/ai/moderation-rules", "", nil); got.Code != http.StatusOK {
		t.Fatalf("list rules: %s", got.Body.String())
	}
	if got := callAI(t, h.DeleteModerationRule, ctx, http.MethodDelete, "/ai/moderation-rules/missing", "", gin.Params{{Key: "id", Value: "missing"}}); got.Code != http.StatusNotFound {
		t.Fatalf("delete missing rule should 404: %s", got.Body.String())
	}
	if got := callAI(t, h.DeleteModerationRule, ctx, http.MethodDelete, "/ai/moderation-rules/"+ruleID, "", gin.Params{{Key: "id", Value: ruleID}}); got.Code != http.StatusOK {
		t.Fatalf("delete rule: %s", got.Body.String())
	}
}

// TestAIConversationService 覆盖会话创建、追加、消息读取与删除的边界。
func TestAIConversationService(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx
	uAuth := &core.AuthContext{SubjectType: core.SubjectEndUser, SubjectID: "u1", Name: "User"}

	if _, err := svc.PrepareChat(ctx, ai.ChatInput{}); err == nil {
		t.Fatal("empty messages should fail")
	}
	if _, err := svc.PrepareChat(ctx, ai.ChatInput{Messages: []ai.ChatMessage{{Role: "", Content: "hi"}}}); err == nil {
		t.Fatal("empty role should fail")
	}
	if _, err := svc.PrepareChat(ctx, ai.ChatInput{Messages: []ai.ChatMessage{{Role: "assistant", Content: "hi"}}}); err == nil {
		t.Fatal("missing user message should fail")
	}
	if _, err := svc.PrepareChat(ctx, ai.ChatInput{ConversationID: "missing", Messages: []ai.ChatMessage{{Role: "user", Content: "hi"}}}); err == nil {
		t.Fatal("unknown conversation should fail")
	}

	sess, err := svc.PrepareChat(ctx, ai.ChatInput{
		RequestID: "conv-1", UserType: "end_user", UserID: "u1",
		Messages: []ai.ChatMessage{{Role: "user", Content: "第一句话"}},
	})
	if err != nil {
		t.Fatalf("prepare chat: %v", err)
	}
	drainChat(sess)
	usage := &ai.Usage{PromptTokens: 3, CompletionTokens: 5}
	if err := svc.CompleteChat(ctx, sess, uAuth, "回答", "推理", usage); err != nil {
		t.Fatalf("complete chat: %v", err)
	}
	// 追加到已有会话。
	sess2, err := svc.PrepareChat(ctx, ai.ChatInput{
		ConversationID: sess.ConversationID, RequestID: "conv-2", UserType: "end_user", UserID: "u1",
		Messages: []ai.ChatMessage{{Role: "user", Content: "第二句话"}},
	})
	if err != nil {
		t.Fatalf("append chat: %v", err)
	}
	drainChat(sess2)
	svc.FailChat(ctx, sess2, uAuth, "上游失败")

	// 其他 C 端用户不可访问。
	if _, err := svc.PrepareChat(ctx, ai.ChatInput{
		ConversationID: sess.ConversationID, UserType: "end_user", UserID: "u2",
		Messages: []ai.ChatMessage{{Role: "user", Content: "hi"}},
	}); err == nil {
		t.Fatal("foreign conversation should be hidden")
	}
	if _, _, err := svc.ListMessages(ctx, sess.ConversationID, core.PageQuery{Page: 1, PageSize: 10},
		&core.AuthContext{SubjectType: core.SubjectEndUser, SubjectID: "u2"}); err == nil {
		t.Fatal("foreign messages should be hidden")
	}
	msgs, total, err := svc.ListMessages(ctx, sess.ConversationID, core.PageQuery{Page: 1, PageSize: 10}, uAuth)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if total != 4 || len(msgs) != 4 {
		t.Fatalf("expected 4 messages, got %d", total)
	}
	convs, total, err := svc.ListConversations(ctx, uAuth, core.PageQuery{Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(convs) != 1 {
		t.Fatalf("list conversations: %v total=%d", err, total)
	}
	if err := svc.DeleteConversation(ctx, sess.ConversationID, &core.AuthContext{SubjectType: core.SubjectEndUser, SubjectID: "u2"}); err == nil {
		t.Fatal("foreign delete should fail")
	}
	if err := svc.DeleteConversation(ctx, sess.ConversationID, uAuth); err != nil {
		t.Fatalf("delete conversation: %v", err)
	}
	if err := svc.DeleteConversation(ctx, sess.ConversationID, uAuth); err == nil {
		t.Fatal("delete twice should fail")
	}
}

func drainChat(sess *ai.ChatSession) {
	for range sess.Chunks {
	}
}

// TestAIPromptResolutionAndRetrieval 覆盖提示词继承、知识库注入与引用落库。
func TestAIPromptResolutionAndRetrieval(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx
	uAuth := &core.AuthContext{SubjectType: core.SubjectEndUser, SubjectID: "u1", Name: "User"}

	platformPrompt := ai.PromptTemplate{
		TenantBase: database.TenantBase{TenantID: ai.PlatformTenantID}, ID: core.NewID(), Key: "support", Name: "平台默认",
		Content: "平台提示", Enabled: true, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := env.db.WithContext(core.WithPlatform(ctx)).Create(&platformPrompt).Error; err != nil {
		t.Fatalf("create platform prompt: %v", err)
	}
	platformOnly := ai.PromptTemplate{
		TenantBase: database.TenantBase{TenantID: ai.PlatformTenantID}, ID: core.NewID(), Key: "other", Name: "平台独有",
		Content: "平台独有提示", Enabled: true, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := env.db.WithContext(core.WithPlatform(ctx)).Create(&platformOnly).Error; err != nil {
		t.Fatalf("create platform prompt: %v", err)
	}
	if content, ok := svc.ResolvePrompt(ctx, "support"); !ok || content != "平台提示" {
		t.Fatalf("platform prompt not resolved: %q %v", content, ok)
	}
	if _, ok := svc.ResolvePrompt(ctx, ""); ok {
		t.Fatal("empty key should not resolve")
	}
	if _, err := svc.SavePrompt(ctx, ai.SavePromptInput{Key: "support", Name: "租户覆盖", Content: "租户提示", Enabled: boolPtr(true)}); err != nil {
		t.Fatalf("save prompt: %v", err)
	}
	if content, ok := svc.ResolvePrompt(ctx, "support"); !ok || content != "租户提示" {
		t.Fatalf("tenant prompt should override: %q", content)
	}
	views, err := svc.ListPrompts(ctx)
	if err != nil || len(views) != 2 {
		t.Fatalf("list prompts: %v len=%d", err, len(views))
	}
	var inherited bool
	for _, v := range views {
		if v.Key == "other" && v.Inherited {
			inherited = true
		}
	}
	if !inherited {
		t.Fatalf("platform-only prompt should be marked inherited: %+v", views)
	}

	type retrieverCase struct {
		name      string
		retriever ai.Retriever
		citations int
	}
	for _, tc := range []retrieverCase{
		{name: "hit", retriever: coverageRetriever{passages: []ai.Passage{
			{ChunkID: "c1", DocID: "d1", DocTitle: "文档一", Content: "内容一", Score: 0.9},
			{ChunkID: "c2", DocID: "d2", DocTitle: "文档二", Content: "内容二", Score: 0.8},
		}}, citations: 2},
		{name: "error", retriever: coverageRetriever{err: context.DeadlineExceeded}, citations: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc.SetRetriever(tc.retriever)
			sess, err := svc.PrepareChat(ctx, ai.ChatInput{
				RequestID: "kb-" + tc.name, UserType: "end_user", UserID: "u1",
				Messages:         []ai.ChatMessage{{Role: "user", Content: "知识库问题"}},
				KnowledgeBaseIDs: []string{"kb-1"}, PromptKey: "support",
			})
			if err != nil {
				t.Fatalf("prepare chat: %v", err)
			}
			drainChat(sess)
			if len(sess.Citations) != tc.citations {
				t.Fatalf("citations = %d, want %d", len(sess.Citations), tc.citations)
			}
			if err := svc.CompleteChat(ctx, sess, uAuth, "答案", "", &ai.Usage{PromptTokens: 1, CompletionTokens: 1}); err != nil {
				t.Fatalf("complete chat: %v", err)
			}
			msgs, _, err := svc.ListMessages(ctx, sess.ConversationID, core.PageQuery{Page: 1, PageSize: 10}, uAuth)
			if err != nil {
				t.Fatalf("list messages: %v", err)
			}
			if len(msgs) != 2 {
				t.Fatalf("expected 2 messages, got %d", len(msgs))
			}
			if tc.citations > 0 && len(msgs[1].Citations) != tc.citations {
				t.Fatalf("citations not persisted: %+v", msgs[1].Citations)
			}
		})
	}
}

// TestAIMeterBranches 覆盖计费授权失败、结算结果回填与退款。
func TestAIMeterBranches(t *testing.T) {
	env := setupAI(t)
	svc, ctx := env.svc, env.ctx
	uctx := aiEndUserCtx(ctx)

	failing := &coverageMeter{authorizeErr: core.AIQuota("模拟额度不足")}
	svc.SetMeter(failing)
	if _, err := svc.GenerateSpeech(ctx, ai.SpeechInput{Text: "测试", UserID: "u1"}); err == nil {
		t.Fatal("authorize failure should abort speech")
	}
	if _, err := svc.PrepareChat(ctx, ai.ChatInput{Messages: []ai.ChatMessage{{Role: "user", Content: "hi"}}}); err == nil {
		t.Fatal("authorize failure should abort chat")
	}
	if _, err := svc.RunOnce(ctx, ai.RunRequest{Messages: []ai.ChatMessage{{Role: "user", Content: "hi"}}}); err == nil {
		t.Fatal("authorize failure should abort run")
	}

	okMeter := &coverageMeter{settleErr: context.DeadlineExceeded}
	svc.SetMeter(okMeter)
	if _, err := svc.GenerateSpeech(ctx, ai.SpeechInput{Text: "测试", UserID: "u1", RequestID: "tts-meter-1"}); err != nil {
		t.Fatalf("speech should tolerate settle failure: %v", err)
	}
	if _, err := svc.RunOnce(ctx, ai.RunRequest{Messages: []ai.ChatMessage{{Role: "user", Content: "hi"}}, RequestID: "run-meter-1"}); err != nil {
		t.Fatalf("run should tolerate settle failure: %v", err)
	}
	svc.SetMeter(&coverageMeter{})
	if _, err := svc.GenerateSpeech(ctx, ai.SpeechInput{Text: "测试", UserID: "u1", RequestID: "tts-meter-2"}); err != nil {
		t.Fatalf("speech: %v", err)
	}
	var row ai.UsageLog
	if err := database.Scoped(ctx, env.db).Where("request_id = ?", "tts-meter-2").First(&row).Error; err != nil {
		t.Fatalf("usage: %v", err)
	}
	if row.PriceItemID != "price-1" || row.RetailAmount != 6 {
		t.Fatalf("meter result not applied: %+v", row)
	}
	_ = uctx
}

// TestAIModuleContract 覆盖模块元数据与路由注册。
func TestAIModuleContract(t *testing.T) {
	env := setupAI(t)
	svc := env.svc
	mod := env.mod
	if mod.Name() != "ai" || mod.Service() != svc {
		t.Fatalf("unexpected module name/service")
	}
	if len(mod.Migrations()) != 27 {
		t.Fatalf("expected 27 migrations, got %d", len(mod.Migrations()))
	}
	if len(mod.Permissions()) == 0 || len(mod.Menus()) == 0 {
		t.Fatalf("expected permissions and menus")
	}
	reg := core.NewRouteRegistrar()
	mod.RegisterRoutes(reg)
	if len(reg.All()) < 20 {
		t.Fatalf("expected routes, got %d", len(reg.All()))
	}
	if err := mod.Start(context.Background()); err != nil {
		t.Fatalf("start: %v", err)
	}
}

func boolPtr(v bool) *bool { return &v }
