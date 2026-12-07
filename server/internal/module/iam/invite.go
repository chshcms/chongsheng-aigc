package iam

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

// InviteRewarder 由计费模块注入：邀请注册成功后给邀请人与被邀请人发放奖励。
type InviteRewarder interface {
	GrantInviteReward(ctx context.Context, inviterID, inviteeID string, inviterAmount, inviteeAmount float64, remark string) error
}

// SetInviteRewarder 注入邀请奖励发放实现。
func (s *Service) SetInviteRewarder(r InviteRewarder) { s.inviteRewarder = r }

// InviteSummaryView 邀请有礼概览。
type InviteSummaryView struct {
	Enabled       bool    `json:"enabled"`
	Code          string  `json:"code"`
	InviterReward float64 `json:"inviterReward"`
	InviteeReward float64 `json:"inviteeReward"`
	Rule          string  `json:"rule"`
	InvitedCount  int64   `json:"invitedCount"`
	TotalReward   float64 `json:"totalReward"`
}

// InviteSummary 当前登录用户的邀请码与邀请统计。
func (s *Service) InviteSummary(ctx context.Context) (*InviteSummaryView, error) {
	auth := core.AuthFrom(ctx)
	if auth == nil || auth.SubjectType != core.SubjectEndUser {
		return nil, core.Unauthorized("未登录")
	}
	var user EndUser
	if err := s.scoped(ctx).Where("id = ? AND status = ?", auth.SubjectID, "active").First(&user).Error; err != nil {
		return nil, core.Unauthorized("账号不可用")
	}
	code := strings.TrimSpace(user.InviteCode)
	if code == "" {
		var err error
		code, err = s.ensureInviteCode(ctx, &user)
		if err != nil {
			return nil, err
		}
	}

	view := &InviteSummaryView{Code: code}
	if s.sitePolicy != nil {
		enabled, inviterReward, inviteeReward, rule, err := s.sitePolicy.InviteRewards(ctx)
		if err == nil {
			view.Enabled = enabled
			view.InviterReward = inviterReward
			view.InviteeReward = inviteeReward
			view.Rule = rule
		}
	}
	db := s.scoped(ctx)
	if err := db.Model(&EndUserInvite{}).Where("inviter_id = ?", user.ID).Count(&view.InvitedCount).Error; err != nil {
		return nil, core.Internal(err)
	}
	if err := db.Model(&EndUserInvite{}).Where("inviter_id = ?", user.ID).
		Select("COALESCE(SUM(inviter_reward), 0)").Scan(&view.TotalReward).Error; err != nil {
		return nil, core.Internal(err)
	}
	return view, nil
}

// ensureInviteCode 为用户生成唯一邀请码并落库。
func (s *Service) ensureInviteCode(ctx context.Context, user *EndUser) (string, error) {
	db := s.scoped(ctx)
	for attempt := 0; attempt < 5; attempt++ {
		code, err := randomInviteCode()
		if err != nil {
			return "", core.Internal(err)
		}
		var exists int64
		if err := db.Model(&EndUser{}).Where("invite_code = ?", code).Count(&exists).Error; err != nil {
			return "", core.Internal(err)
		}
		if exists > 0 {
			continue
		}
		if err := db.Model(&EndUser{}).Where("id = ?", user.ID).
			Updates(map[string]any{"invite_code": code, "updated_at": time.Now().UTC()}).Error; err != nil {
			return "", core.Internal(err)
		}
		user.InviteCode = code
		return code, nil
	}
	return "", core.Internal(errors.New("邀请码生成失败，请重试"))
}

// randomInviteCode 生成 8 位大写邀请码。
func randomInviteCode() (string, error) {
	buf := make([]byte, 5)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

// applyInviteRegistration 邀请注册成功后记录邀请关系并发放奖励。
// 邀请码无效或奖励发放失败不影响注册流程。
func (s *Service) applyInviteRegistration(ctx context.Context, invitee EndUser, code string) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" || s.sitePolicy == nil {
		return
	}
	enabled, inviterReward, inviteeReward, rule, err := s.sitePolicy.InviteRewards(ctx)
	if err != nil || !enabled {
		return
	}
	var inviter EndUser
	if err := s.scoped(ctx).Where("invite_code = ? AND id <> ? AND status = ?", code, invitee.ID, "active").
		First(&inviter).Error; err != nil {
		return
	}
	now := time.Now().UTC()
	row := EndUserInvite{
		ID: core.NewID(), InviterID: inviter.ID, InviteeID: invitee.ID, Code: code,
		InviterReward: inviterReward, InviteeReward: inviteeReward, CreatedAt: now,
	}
	if err := s.scoped(ctx).Create(&row).Error; err != nil {
		return
	}
	if s.inviteRewarder != nil && (inviterReward > 0 || inviteeReward > 0) {
		if err := s.inviteRewarder.GrantInviteReward(ctx, inviter.ID, invitee.ID, inviterReward, inviteeReward, rule); err != nil {
			log.Printf("invite reward grant failed: %v", err)
		}
	}
}
