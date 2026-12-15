package ai

import (
	"context"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
)

// RunRequest 一次性（非流式）对话，供 Agent / 工作流调用。
type RunRequest struct {
	ProviderKey string
	Model       string
	Scene       string
	Messages    []ChatMessage
	Temperature float64
	MaxTokens   int
	UserType    string
	UserID      string
	RequestID   string
}

// RunResult 一次性对话结果。
type RunResult struct {
	Content     string
	Reasoning   string
	ProviderKey string
	Model       string
	TokensIn    int
	TokensOut   int
}

// RunOnce 同步执行一次对话并结算计费，不落会话消息。
func (s *Service) RunOnce(ctx context.Context, in RunRequest) (*RunResult, error) {
	ctx, _ = withUpstreamCapture(ctx)
	if len(in.Messages) == 0 {
		return nil, core.BadRequest("消息不能为空")
	}
	if in.RequestID == "" {
		in.RequestID = core.NewID()
	}
	if in.UserType == "" {
		in.UserType = "member"
	}
	if in.UserID == "" {
		in.UserID = "agent"
	}
	if in.Scene == "" {
		in.Scene = "agent.run"
	}
	rp, err := s.resolve(ctx, CapChat, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	provider, err := chatProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}
	if s.meter != nil {
		estIn, estOut := estimateChatTokens(in.Messages, in.MaxTokens)
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: in.RequestID, Capability: CapChat, Scene: in.Scene,
			Provider: rp.ProviderKey, Model: rp.Model, UserType: in.UserType, UserID: in.UserID,
			Quantity: float64(estIn+estOut) / 1000, Unit: "1K tokens",
			TokensIn: estIn, TokensOut: estOut,
		}); err != nil {
			return nil, err
		}
		defer s.releaseHold(ctx, in.RequestID)
	}
	started := nowUTC()
	chunks, err := provider.Chat(ctx, ChatRequest{
		Model: rp.Model, Messages: in.Messages, Temperature: in.Temperature, MaxTokens: in.MaxTokens,
	})
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}
	var content, reasoning strings.Builder
	tokensIn, tokensOut := 0, 0
	for chunk := range chunks {
		content.WriteString(chunk.Delta)
		reasoning.WriteString(chunk.Reasoning)
		if chunk.Usage != nil {
			tokensIn = chunk.Usage.PromptTokens
			tokensOut = chunk.Usage.CompletionTokens
		}
	}
	result := &RunResult{
		Content: content.String(), Reasoning: reasoning.String(),
		ProviderKey: rp.ProviderKey, Model: rp.Model, TokensIn: tokensIn, TokensOut: tokensOut,
	}
	row := UsageLog{
		Capability: CapChat, Scene: in.Scene, Provider: rp.ProviderKey, Model: rp.Model,
		UserType: in.UserType, UserID: in.UserID,
		Quantity: float64(tokensIn+tokensOut) / 1000, Unit: "1K tokens",
		TokensIn: tokensIn, TokensOut: tokensOut,
		LatencyMs: int(nowUTC().Sub(started).Milliseconds()), RequestID: in.RequestID,
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": in.Scene,
			"messages": in.Messages, "temperature": in.Temperature, "maxTokens": in.MaxTokens,
		}),
		ResponseJSON: logPayload(map[string]any{
			"content": result.Content, "reasoning": result.Reasoning,
		}),
	}
	if s.meter != nil {
		if res, err := s.meter.Settle(ctx, MeterInput{
			RequestID: in.RequestID, Capability: CapChat, Scene: in.Scene,
			Provider: rp.ProviderKey, Model: rp.Model,
			UserType: in.UserType, UserID: in.UserID,
			Quantity: row.Quantity, Unit: row.Unit, TokensIn: tokensIn, TokensOut: tokensOut,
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
	_ = s.recordUsage(ctx, row)
	return result, nil
}
