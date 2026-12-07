package tenant

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// InviteConfigView 邀请有礼配置视图。
type InviteConfigView struct {
	Enabled       bool    `json:"enabled"`
	InviterReward float64 `json:"inviterReward"`
	InviteeReward float64 `json:"inviteeReward"`
	Rule          string  `json:"rule"`
}

// InviteConfigInput 邀请有礼配置保存入参。
type InviteConfigInput struct {
	Enabled       *bool
	InviterReward float64
	InviteeReward float64
	Rule          string
}

func toInviteView(cfg InviteConfig) *InviteConfigView {
	return &InviteConfigView{
		Enabled:       cfg.Enabled,
		InviterReward: cfg.InviterReward,
		InviteeReward: cfg.InviteeReward,
		Rule:          cfg.Rule,
	}
}

// InviteConfig 当前站点的邀请有礼配置。
func (s *Service) InviteConfig(ctx context.Context) (*InviteConfigView, error) {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return nil, err
	}
	return toInviteView(cfg.Invite), nil
}

// InviteRewards 当前站点邀请有礼开关与双方奖励金额，供 C 端注册与邀请页使用。
func (s *Service) InviteRewards(ctx context.Context) (bool, float64, float64, string, error) {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return false, 0, 0, "", err
	}
	return cfg.Invite.Enabled, cfg.Invite.InviterReward, cfg.Invite.InviteeReward, cfg.Invite.Rule, nil
}

// SaveInviteConfig 保存邀请有礼配置。
func (s *Service) SaveInviteConfig(ctx context.Context, in InviteConfigInput) (*InviteConfigView, error) {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return nil, err
	}
	if in.Enabled != nil {
		cfg.Invite.Enabled = *in.Enabled
	}
	if in.InviterReward < 0 || in.InviteeReward < 0 {
		return nil, core.BadRequest("奖励金额不能为负数")
	}
	if in.InviterReward > 100000 || in.InviteeReward > 100000 {
		return nil, core.BadRequest("奖励金额过大")
	}
	cfg.Invite.InviterReward = in.InviterReward
	cfg.Invite.InviteeReward = in.InviteeReward
	cfg.Invite.Rule = strings.TrimSpace(in.Rule)

	tc := core.TenantFrom(ctx)
	raw, merr := json.Marshal(cfg)
	if merr != nil {
		return nil, core.Internal(merr)
	}
	if err := s.db.WithContext(core.WithPlatform(ctx)).Model(&Tenant{}).Where("id = ?", tc.ID).
		Updates(map[string]any{"site_config_json": string(raw), "updated_at": nowUTC()}).Error; err != nil {
		return nil, core.Internal(err)
	}
	return toInviteView(cfg.Invite), nil
}

type inviteUpdateRequest struct {
	Enabled       *bool   `json:"enabled"`
	InviterReward float64 `json:"inviterReward"`
	InviteeReward float64 `json:"inviteeReward"`
	Rule          string  `json:"rule"`
}

// GetInviteConfig 站点运营端：邀请有礼配置。
func (h *Handler) GetInviteConfig(c *gin.Context) {
	view, err := h.svc.InviteConfig(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SaveInviteConfig 站点运营端：保存邀请有礼配置。
func (h *Handler) SaveInviteConfig(c *gin.Context) {
	var req inviteUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveInviteConfig(c.Request.Context(), InviteConfigInput{
		Enabled:       req.Enabled,
		InviterReward: req.InviterReward,
		InviteeReward: req.InviteeReward,
		Rule:          req.Rule,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}
