package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
)

// settleMeter 结算并把价格快照回填到用量日志。
func (s *Service) settleMeter(ctx context.Context, row *UsageLog, in MeterInput) {
	if s.meter == nil {
		return
	}
	res, err := s.meter.Settle(ctx, in)
	if err != nil || res == nil {
		return
	}
	row.PriceItemID = res.PriceItemID
	row.PriceBookVer = res.PriceVersion
	row.UnitPriceCost = res.UnitCost
	row.UnitPriceIn = res.UnitInbound
	row.UnitPriceRetail = res.UnitRetail
	row.CostAmount = res.CostAmount
	row.InboundAmount = res.InboundAmount
	row.RetailAmount = res.RetailAmount
}

// commonScene 归一化场景与调用方身份。
func commonScene(scene, def, userType string) (string, string) {
	if strings.TrimSpace(scene) == "" {
		scene = def
	}
	if userType == "" {
		userType = "member"
	}
	return scene, userType
}

// EmbeddingInput 文本向量化入参。
type EmbeddingInput struct {
	Input       []string
	ProviderKey string
	Model       string
	Scene       string
	RequestID   string
	UserType    string
	UserID      string
}

// EmbeddingView 文本向量化结果视图。
type EmbeddingView struct {
	Vectors  [][]float64 `json:"vectors"`
	Provider string      `json:"provider"`
	Model    string      `json:"model"`
	Tokens   int         `json:"tokens"`
}

// EmbedTexts 对外文本向量化：批量文本 → 向量，按 token 计费。
func (s *Service) EmbedTexts(ctx context.Context, in EmbeddingInput) (*EmbeddingView, error) {
	ctx, _ = withUpstreamCapture(ctx)
	texts := make([]string, 0, len(in.Input))
	for _, t := range in.Input {
		if strings.TrimSpace(t) == "" {
			continue
		}
		if len([]rune(t)) > 8000 {
			return nil, core.BadRequest("单条文本不能超过 8000 字")
		}
		texts = append(texts, t)
	}
	if len(texts) == 0 {
		return nil, core.BadRequest("请输入要向量化的文本")
	}
	if len(texts) > 64 {
		return nil, core.BadRequest("单次最多向量化 64 条文本")
	}
	rp, err := s.resolve(ctx, CapEmbedding, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	provider, err := embeddingProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}
	scene, userType := commonScene(in.Scene, "site.embedding", in.UserType)
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	estimated := estimateTokens(strings.Join(texts, "\n"))
	quantity := float64(estimated) / 1000
	if quantity < 0.001 {
		quantity = 0.001
	}
	started := time.Now()
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapEmbedding, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID,
			Quantity: quantity, Unit: "1K tokens", TokensIn: estimated,
		}); err != nil {
			return nil, err
		}
		defer s.releaseHold(ctx, requestID)
	}
	result, err := provider.Embed(ctx, EmbeddingRequest{Model: rp.Model, Input: texts})
	if err != nil {
		s.recordFailure(ctx, UsageLog{
			Capability: CapEmbedding, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, RequestID: requestID,
			LatencyMs: int(time.Since(started).Milliseconds()),
			RequestJSON: logPayload(map[string]any{
				"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene, "texts": len(texts),
			}),
		}, err.Error())
		return nil, core.AIUnavailable(err.Error())
	}
	if len(result.Vectors) != len(texts) {
		return nil, core.AIUnavailable(fmt.Sprintf("向量数量不匹配：期望 %d，实际 %d", len(texts), len(result.Vectors)))
	}
	tokens := result.Tokens
	if tokens <= 0 {
		tokens = estimated
	}
	quantity = float64(tokens) / 1000
	if quantity < 0.001 {
		quantity = 0.001
	}
	row := UsageLog{
		Capability: CapEmbedding, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
		UserType: userType, UserID: in.UserID, RequestID: requestID,
		Quantity: quantity, Unit: "1K tokens", TokensIn: tokens,
		LatencyMs: int(time.Since(started).Milliseconds()),
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene, "texts": len(texts),
		}),
		ResponseJSON: logPayload(map[string]any{"vectors": len(result.Vectors), "tokens": tokens}),
	}
	s.settleMeter(ctx, &row, MeterInput{
		RequestID: requestID, Capability: CapEmbedding, Scene: scene,
		Provider: rp.ProviderKey, Model: rp.Model,
		UserType: userType, UserID: in.UserID,
		Quantity: quantity, Unit: "1K tokens", TokensIn: tokens,
	})
	_ = s.recordUsage(ctx, row)
	return &EmbeddingView{Vectors: result.Vectors, Provider: rp.ProviderKey, Model: rp.Model, Tokens: tokens}, nil
}

// RerankInput 文本重排入参。
type RerankInput struct {
	Query       string
	Documents   []string
	TopN        int
	ProviderKey string
	Model       string
	Scene       string
	RequestID   string
	UserType    string
	UserID      string
}

// RerankItemView 单条重排结果。
type RerankItemView struct {
	Index    int     `json:"index"`
	Score    float64 `json:"score"`
	Document string  `json:"document"`
}

// RerankView 文本重排结果视图。
type RerankView struct {
	Results  []RerankItemView `json:"results"`
	Provider string           `json:"provider"`
	Model    string           `json:"model"`
}

// Rerank 文本重排：查询语句 → 文档相关度排序，按次计费。
func (s *Service) Rerank(ctx context.Context, in RerankInput) (*RerankView, error) {
	ctx, _ = withUpstreamCapture(ctx)
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return nil, core.BadRequest("请输入查询语句")
	}
	docs := make([]string, 0, len(in.Documents))
	for _, d := range in.Documents {
		if strings.TrimSpace(d) != "" {
			docs = append(docs, d)
		}
	}
	if len(docs) == 0 {
		return nil, core.BadRequest("请提供待重排的文档")
	}
	if len(docs) > 200 {
		return nil, core.BadRequest("单次最多重排 200 条文档")
	}
	rp, err := s.resolve(ctx, CapRerank, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	provider, err := rerankProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}
	scene, userType := commonScene(in.Scene, "site.rerank", in.UserType)
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	started := time.Now()
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapRerank, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, Quantity: 1, Unit: "次",
		}); err != nil {
			return nil, err
		}
		defer s.releaseHold(ctx, requestID)
	}
	topN := in.TopN
	if topN <= 0 || topN > len(docs) {
		topN = len(docs)
	}
	result, err := provider.Rerank(ctx, RerankRequest{
		Model: rp.Model, Query: query, Documents: docs, TopN: topN, ReturnDocuments: true,
	})
	if err != nil {
		s.recordFailure(ctx, UsageLog{
			Capability: CapRerank, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, RequestID: requestID,
			LatencyMs: int(time.Since(started).Milliseconds()),
			RequestJSON: logPayload(map[string]any{
				"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene, "documents": len(docs),
			}),
		}, err.Error())
		return nil, core.AIUnavailable(err.Error())
	}
	items := make([]RerankItemView, 0, len(result.Items))
	for _, item := range result.Items {
		if item.Index < 0 || item.Index >= len(docs) {
			continue
		}
		doc := item.Document
		if strings.TrimSpace(doc) == "" {
			doc = docs[item.Index]
		}
		items = append(items, RerankItemView{Index: item.Index, Score: item.Score, Document: doc})
		if len(items) >= topN {
			break
		}
	}
	row := UsageLog{
		Capability: CapRerank, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
		UserType: userType, UserID: in.UserID, RequestID: requestID,
		Quantity: 1, Unit: "次", LatencyMs: int(time.Since(started).Milliseconds()),
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
			"query": query, "documents": len(docs), "topN": topN,
		}),
		ResponseJSON: logPayload(map[string]any{"results": len(items)}),
	}
	s.settleMeter(ctx, &row, MeterInput{
		RequestID: requestID, Capability: CapRerank, Scene: scene,
		Provider: rp.ProviderKey, Model: rp.Model,
		UserType: userType, UserID: in.UserID, Quantity: 1, Unit: "次",
	})
	_ = s.recordUsage(ctx, row)
	return &RerankView{Results: items, Provider: rp.ProviderKey, Model: rp.Model}, nil
}

// ModerationInput 内容审核入参。
type ModerationInput struct {
	Input       []string
	ProviderKey string
	Model       string
	Scene       string
	RequestID   string
	UserType    string
	UserID      string
}

// ModerationItemView 单条审核结果。
type ModerationItemView struct {
	Flagged    bool               `json:"flagged"`
	Categories map[string]bool    `json:"categories,omitempty"`
	Scores     map[string]float64 `json:"scores,omitempty"`
}

// ModerationView 内容审核结果视图。
type ModerationView struct {
	Results  []ModerationItemView `json:"results"`
	Flagged  bool                 `json:"flagged"`
	Provider string               `json:"provider"`
	Model    string               `json:"model"`
}

// Moderate 内容审核：批量文本违规检测，按次计费。
func (s *Service) Moderate(ctx context.Context, in ModerationInput) (*ModerationView, error) {
	ctx, _ = withUpstreamCapture(ctx)
	inputs := make([]string, 0, len(in.Input))
	for _, t := range in.Input {
		if strings.TrimSpace(t) != "" {
			inputs = append(inputs, t)
		}
	}
	if len(inputs) == 0 {
		return nil, core.BadRequest("请输入要审核的文本")
	}
	if len(inputs) > 32 {
		return nil, core.BadRequest("单次最多审核 32 条文本")
	}
	rp, err := s.resolve(ctx, CapModerate, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	provider, err := moderationProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}
	scene, userType := commonScene(in.Scene, "site.moderation", in.UserType)
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	started := time.Now()
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapModerate, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, Quantity: 1, Unit: "次",
		}); err != nil {
			return nil, err
		}
		defer s.releaseHold(ctx, requestID)
	}
	result, err := provider.Moderate(ctx, ModerationRequest{Model: rp.Model, Input: inputs})
	if err != nil {
		s.recordFailure(ctx, UsageLog{
			Capability: CapModerate, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, RequestID: requestID,
			LatencyMs: int(time.Since(started).Milliseconds()),
			RequestJSON: logPayload(map[string]any{
				"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene, "inputs": len(inputs),
			}),
		}, err.Error())
		return nil, core.AIUnavailable(err.Error())
	}
	flagged := false
	items := make([]ModerationItemView, 0, len(result.Items))
	for _, item := range result.Items {
		if item.Flagged {
			flagged = true
		}
		items = append(items, ModerationItemView{Flagged: item.Flagged, Categories: item.Categories, Scores: item.Scores})
	}
	row := UsageLog{
		Capability: CapModerate, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
		UserType: userType, UserID: in.UserID, RequestID: requestID,
		Quantity: 1, Unit: "次", LatencyMs: int(time.Since(started).Milliseconds()),
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene, "inputs": len(inputs),
		}),
		ResponseJSON: logPayload(map[string]any{"results": len(items), "flagged": flagged}),
	}
	s.settleMeter(ctx, &row, MeterInput{
		RequestID: requestID, Capability: CapModerate, Scene: scene,
		Provider: rp.ProviderKey, Model: rp.Model,
		UserType: userType, UserID: in.UserID, Quantity: 1, Unit: "次",
	})
	_ = s.recordUsage(ctx, row)
	return &ModerationView{Results: items, Flagged: flagged, Provider: rp.ProviderKey, Model: rp.Model}, nil
}

// AudioGenInput 音频生成入参。
type AudioGenInput struct {
	Text        string
	Voice       string
	Format      string
	Instruct    string
	ProviderKey string
	Model       string
	Scene       string
	RequestID   string
	UserType    string
	UserID      string
}

// GenerateAudio 音频生成：按指令合成语音/音频，按秒计费并落库为资产。
func (s *Service) GenerateAudio(ctx context.Context, in AudioGenInput) (*AssetView, error) {
	ctx, _ = withUpstreamCapture(ctx)
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return nil, core.BadRequest("请输入要生成的文本")
	}
	if len([]rune(text)) > 2000 {
		return nil, core.BadRequest("单次音频生成最多 2000 字")
	}
	format := strings.TrimSpace(in.Format)
	if format == "" {
		format = "mp3"
	}
	rp, err := s.resolve(ctx, CapAudio, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	provider, err := audioProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}
	scene, userType := commonScene(in.Scene, "site.audio", in.UserType)
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	// 预检按字数估算时长，完成后按实际时长结算。
	estimated := float64(len([]rune(text))) / 4
	if estimated < 1 {
		estimated = 1
	}
	started := time.Now()
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapAudio, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model, Variant: in.Voice,
			UserType: userType, UserID: in.UserID, Quantity: estimated, Unit: "秒",
		}); err != nil {
			return nil, err
		}
		defer s.releaseHold(ctx, requestID)
	}
	result, err := provider.GenerateAudio(ctx, AudioRequest{
		Model: rp.Model, Text: text, Voice: strings.TrimSpace(in.Voice), Format: format,
		Instruct: strings.TrimSpace(in.Instruct),
	})
	if err != nil {
		s.recordFailure(ctx, UsageLog{
			Capability: CapAudio, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, RequestID: requestID,
			LatencyMs: int(time.Since(started).Milliseconds()),
			RequestJSON: logPayload(map[string]any{
				"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
				"voice": in.Voice, "characters": len([]rune(text)),
			}),
		}, err.Error())
		return nil, core.AIUnavailable(err.Error())
	}
	if len(result.Data) == 0 {
		return nil, core.AIUnavailable("厂商未返回有效音频")
	}
	mime := result.Mime
	if mime == "" {
		mime = "audio/mpeg"
	}
	ext := "mp3"
	switch {
	case strings.Contains(mime, "wav"):
		ext = "wav"
	case strings.Contains(mime, "ogg"):
		ext = "ogg"
	case strings.Contains(mime, "aac"):
		ext = "aac"
	case strings.Contains(mime, "flac"):
		ext = "flac"
	}
	fileID := core.NewID()
	decision := s.watermarkFor(ctx, GenerationTask{UserType: userType, UserID: in.UserID})
	if decision.showExplicit || decision.implicit {
		result.Data, mime, ext = s.applyComplianceWatermark(ctx, decision, fileID, "audio", result.Data, mime, ext)
	}
	path := storage.TenantObjectPath(ctx, "ai/audio", fileID, ext)
	if err := s.st.Put(ctx, path, bytes.NewReader(result.Data), int64(len(result.Data)), mime); err != nil {
		return nil, core.Internal(fmt.Errorf("保存音频失败: %w", err))
	}
	url := storage.MediaURL(path)
	actual := result.Duration
	if actual <= 0 {
		actual = estimated
	}
	meta := complianceMeta(map[string]any{
		"provider": rp.ProviderKey, "model": rp.Model, "voice": in.Voice,
		"characters": len([]rune(text)), "instruct": in.Instruct,
	}, decision, fileID)
	asset := Asset{
		ID:               core.NewID(),
		Kind:             CapAudio,
		UserType:         userType,
		UserID:           in.UserID,
		FileID:           fileID,
		URL:              url,
		SizeBytes:        int64(len(result.Data)),
		Mime:             mime,
		DurationMs:       int(actual * 1000),
		Source:           "generated",
		ModerationStatus: "approved",
		MetaJSON:         meta,
		CreatedAt:        nowUTC(),
	}
	if err := s.conn(ctx).Create(&asset).Error; err != nil {
		return nil, core.Internal(err)
	}
	quantity := actual
	row := UsageLog{
		Capability: CapAudio, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
		UserType: userType, UserID: in.UserID, RequestID: requestID,
		Quantity: quantity, Unit: "秒", LatencyMs: int(time.Since(started).Milliseconds()),
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
			"characters": len([]rune(text)), "voice": in.Voice, "instruct": in.Instruct,
		}),
		ResponseJSON: logPayload(map[string]any{"url": url, "mime": mime, "duration": actual}),
	}
	s.settleMeter(ctx, &row, MeterInput{
		RequestID: requestID, Capability: CapAudio, Scene: scene,
		Provider: rp.ProviderKey, Model: rp.Model, Variant: in.Voice,
		UserType: userType, UserID: in.UserID, Quantity: quantity, Unit: "秒",
	})
	_ = s.recordUsage(ctx, row)
	view := assetView(asset)
	return &view, nil
}

// VoiceCloneInput 音色复刻入参。
type VoiceCloneInput struct {
	Name        string
	Text        string
	Filename    string
	Mime        string
	Audio       []byte
	ProviderKey string
	Model       string
	Scene       string
	RequestID   string
	UserType    string
	UserID      string
}

// VoiceCloneView 音色复刻结果视图。
type VoiceCloneView struct {
	VoiceID  string `json:"voiceId"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// CloneVoice 音色复刻：上传样音注册为可复用音色，按次计费。
func (s *Service) CloneVoice(ctx context.Context, in VoiceCloneInput) (*VoiceCloneView, error) {
	ctx, _ = withUpstreamCapture(ctx)
	if len(in.Audio) == 0 {
		return nil, core.BadRequest("请上传音色样音")
	}
	if len(in.Audio) > 10<<20 {
		return nil, core.BadRequest("样音文件不能超过 10MB")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, core.BadRequest("请输入音色名称")
	}
	rp, err := s.resolve(ctx, CapVoiceClone, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	provider, err := voiceCloneProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}
	scene, userType := commonScene(in.Scene, "site.voice.clone", in.UserType)
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	filename := strings.TrimSpace(in.Filename)
	if filename == "" {
		filename = "sample.wav"
	}
	started := time.Now()
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapVoiceClone, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, Quantity: 1, Unit: "次",
		}); err != nil {
			return nil, err
		}
		defer s.releaseHold(ctx, requestID)
	}
	targetModel := s.voiceDesignTargetModel(ctx, rp)
	result, err := provider.CloneVoice(ctx, VoiceCloneRequest{
		Model: rp.Model, TargetModel: targetModel, Name: name, Text: strings.TrimSpace(in.Text),
		Audio: in.Audio, Mime: in.Mime, Filename: filename,
	})
	if err != nil {
		s.recordFailure(ctx, UsageLog{
			Capability: CapVoiceClone, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, RequestID: requestID,
			LatencyMs: int(time.Since(started).Milliseconds()),
			RequestJSON: logPayload(map[string]any{
				"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
				"name": name, "bytes": len(in.Audio),
			}),
		}, err.Error())
		return nil, core.AIUnavailable(err.Error())
	}
	if strings.TrimSpace(result.VoiceID) == "" {
		return nil, core.AIUnavailable("厂商未返回音色 ID")
	}
	row := UsageLog{
		Capability: CapVoiceClone, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
		UserType: userType, UserID: in.UserID, RequestID: requestID,
		Quantity: 1, Unit: "次", LatencyMs: int(time.Since(started).Milliseconds()),
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene, "name": name,
		}),
		ResponseJSON: logPayload(map[string]any{"voiceId": result.VoiceID}),
	}
	s.settleMeter(ctx, &row, MeterInput{
		RequestID: requestID, Capability: CapVoiceClone, Scene: scene,
		Provider: rp.ProviderKey, Model: rp.Model,
		UserType: userType, UserID: in.UserID, Quantity: 1, Unit: "次",
	})
	_ = s.recordUsage(ctx, row)
	boundModel := strings.TrimSpace(result.TargetModel)
	if boundModel == "" {
		boundModel = targetModel
	}
	if boundModel == "" {
		boundModel = rp.Model
	}
	return &VoiceCloneView{VoiceID: result.VoiceID, Provider: rp.ProviderKey, Model: boundModel}, nil
}

// VoiceDesignInput 音色设计输入。
type VoiceDesignInput struct {
	Name        string
	Prompt      string
	PreviewText string
	Language    string
	ProviderKey string
	Model       string
	Scene       string
	RequestID   string
	UserType    string
	UserID      string
}

// VoiceDesignView 音色设计结果视图。
type VoiceDesignView struct {
	VoiceID      string `json:"voiceId"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	PreviewAudio string `json:"previewAudio"`
	PreviewMime  string `json:"previewMime"`
}

// DesignVoice 音色设计：根据文字描述生成定制音色并返回试听音频，计入音色复刻额度。
func (s *Service) DesignVoice(ctx context.Context, in VoiceDesignInput) (*VoiceDesignView, error) {
	ctx, _ = withUpstreamCapture(ctx)
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, core.BadRequest("请输入音色名称")
	}
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return nil, core.BadRequest("请输入音色描述")
	}
	if len([]rune(prompt)) > 500 {
		return nil, core.BadRequest("音色描述不能超过 500 字")
	}
	preview := strings.TrimSpace(in.PreviewText)
	if preview == "" {
		preview = "大家好，欢迎收听今天的节目，这是一段为您定制音色的试听。"
	}
	if n := len([]rune(preview)); n < 15 || n > 200 {
		return nil, core.BadRequest("试听文本需为 15~200 字")
	}
	rp, err := s.resolve(ctx, CapVoiceClone, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	provider, err := voiceCloneProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}
	designer, ok := provider.(VoiceDesignProvider)
	if !ok {
		return nil, core.AIUnavailable(fmt.Sprintf("厂商 %s 暂不支持音色设计", rp.ProviderKey))
	}
	targetModel := s.voiceDesignTargetModel(ctx, rp)
	scene, userType := commonScene(in.Scene, "site.voice.design", in.UserType)
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	started := time.Now()
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapVoiceClone, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, Quantity: 1, Unit: "次",
		}); err != nil {
			return nil, err
		}
		defer s.releaseHold(ctx, requestID)
	}
	result, err := designer.DesignVoice(ctx, VoiceDesignRequest{
		Model: rp.Model, TargetModel: targetModel, Name: name, Prompt: prompt,
		PreviewText: preview, Language: strings.TrimSpace(in.Language),
	})
	if err != nil {
		s.recordFailure(ctx, UsageLog{
			Capability: CapVoiceClone, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, RequestID: requestID,
			LatencyMs: int(time.Since(started).Milliseconds()),
			RequestJSON: logPayload(map[string]any{
				"providerKey": rp.ProviderKey, "model": rp.Model, "targetModel": targetModel,
				"scene": scene, "name": name, "prompt": prompt, "design": true,
			}),
		}, err.Error())
		return nil, core.AIUnavailable(err.Error())
	}
	if strings.TrimSpace(result.VoiceID) == "" {
		return nil, core.AIUnavailable("厂商未返回音色 ID")
	}
	boundModel := strings.TrimSpace(result.TargetModel)
	if boundModel == "" {
		boundModel = targetModel
	}
	if boundModel == "" {
		boundModel = rp.Model
	}
	view := &VoiceDesignView{
		VoiceID: result.VoiceID, Provider: rp.ProviderKey, Model: boundModel,
	}
	if len(result.PreviewAudio) > 0 {
		view.PreviewAudio = base64.StdEncoding.EncodeToString(result.PreviewAudio)
		view.PreviewMime = strings.TrimSpace(result.PreviewMime)
		if view.PreviewMime == "" {
			view.PreviewMime = "audio/wav"
		}
	}
	row := UsageLog{
		Capability: CapVoiceClone, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
		UserType: userType, UserID: in.UserID, RequestID: requestID,
		Quantity: 1, Unit: "次", LatencyMs: int(time.Since(started).Milliseconds()),
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "targetModel": boundModel,
			"scene": scene, "name": name, "design": true,
		}),
		ResponseJSON: logPayload(map[string]any{
			"voiceId": result.VoiceID, "model": boundModel, "previewBytes": len(result.PreviewAudio),
		}),
	}
	s.settleMeter(ctx, &row, MeterInput{
		RequestID: requestID, Capability: CapVoiceClone, Scene: scene,
		Provider: rp.ProviderKey, Model: rp.Model,
		UserType: userType, UserID: in.UserID, Quantity: 1, Unit: "次",
	})
	_ = s.recordUsage(ctx, row)
	return view, nil
}

// voiceDesignTargetModel 优先使用模型参数 target_model，其次使用同厂商当前生效的 TTS 模型，
// 保证设计出的音色可直接绑定该模型播报。
func (s *Service) voiceDesignTargetModel(ctx context.Context, rp resolvedProvider) string {
	if v, ok := rp.Params["target_model"].(string); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	if trp, err := s.resolve(ctx, CapTTS, rp.ProviderKey, ""); err == nil && trp.ProviderKey == rp.ProviderKey && strings.TrimSpace(trp.Model) != "" {
		return strings.TrimSpace(trp.Model)
	}
	switch rp.ProviderKey {
	case "dashscope":
		return "qwen-audio-4-tts"
	case "minimax":
		return "speech-2.8-turbo"
	}
	return ""
}
