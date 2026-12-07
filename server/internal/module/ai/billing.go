package ai

import (
	"context"
	"strconv"
	"strings"
)

// MeterInput 计费结算入参：一次 AI 请求的用量与归属。
// Variant 为规格档位（分辨率 / 尺寸 / 音色等），用于匹配价目表中的规格行。
type MeterInput struct {
	RequestID  string
	Capability string
	Scene      string
	Provider   string
	Model      string
	Variant    string
	// Params 计费参数组合（清晰度、时长等），用于匹配模型价目中的组合价格。
	Params    map[string]string
	UserType  string
	UserID    string
	Quantity  float64
	Unit      string
	TokensIn  int
	TokensOut int
	// 输入媒体用量：图片按张，视频/音频按秒；未配置的类型不计费。
	InputImages       int
	InputVideoSeconds float64
	InputAudioSeconds float64
}

// MeterResult 计费结果：三层价格快照与金额，用于回填用量日志。
type MeterResult struct {
	PriceItemID   string
	PriceVersion  string
	UnitCost      float64
	UnitInbound   float64
	UnitRetail    float64
	CostAmount    float64
	InboundAmount float64
	RetailAmount  float64
	QuotaUsed     float64
}

// Meter 计费接口，由 billing 模块实现并在装配期注入，避免 ai 反向依赖。
type Meter interface {
	// Authorize 请求前额度预检（Quantity 为 0 时仅检查可用性）。
	Authorize(ctx context.Context, in MeterInput) error
	// Settle 请求成功后按实际用量结算，返回价格快照。
	Settle(ctx context.Context, in MeterInput) (*MeterResult, error)
	// Refund 按 request_id 退回已结算金额（幂等）。
	Refund(ctx context.Context, requestID string) error
	// ReleaseHold 释放请求的预扣占用（幂等），用于请求失败但未结算的场景。
	ReleaseHold(ctx context.Context, requestID string) error
}

// SetMeter 注入计费实现。
func (s *Service) SetMeter(m Meter) { s.meter = m }

// VideoVariant 将视频尺寸归一化为价目规格：480p / 720p / 1080p / 4K。
// 无法识别时返回空字符串，结算回落到默认规格价目。
func VideoVariant(size string) string {
	s := strings.ToUpper(strings.TrimSpace(size))
	switch {
	case s == "":
		return ""
	case strings.Contains(s, "4K") || strings.Contains(s, "2160"):
		return "4K"
	case strings.Contains(s, "1080"):
		return "1080p"
	case strings.Contains(s, "720"):
		return "720p"
	case strings.Contains(s, "480"):
		return "480p"
	}
	return ""
}

// ImageVariant 将图片尺寸归一化为价目规格：1K / 2K / 4K。
// 无法识别时返回空字符串，结算回落到默认规格价目。
func ImageVariant(size string) string {
	s := strings.ToUpper(strings.TrimSpace(size))
	switch {
	case s == "":
		return ""
	case strings.Contains(s, "4K") || strings.Contains(s, "4096") || strings.Contains(s, "3840"):
		return "4K"
	case strings.Contains(s, "2K") || strings.Contains(s, "2048"):
		return "2K"
	case strings.Contains(s, "1K") || strings.Contains(s, "1024"):
		return "1K"
	}
	maxDim := 0
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == 'X' || r == '*' || r == '×' }) {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n > maxDim {
			maxDim = n
		}
	}
	switch {
	case maxDim >= 2800:
		return "4K"
	case maxDim >= 1500:
		return "2K"
	case maxDim > 0:
		return "1K"
	}
	return ""
}
