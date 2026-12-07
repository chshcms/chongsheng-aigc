package iam

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

const (
	verifySceneRegister   = "register"
	verifySceneReset      = "reset"
	verifyCodeTTL         = 5 * time.Minute
	verifyCodeCooldown    = 60 * time.Second
	verifyCodeMaxAttempts = 5
)

// VerifyCodeDispatch 验证码发送结果。
type VerifyCodeDispatch struct {
	Channel  string `json:"channel"`
	ExpireIn int64  `json:"expireIn"`
}

// SendRegisterVerifyCode 发送注册验证码：是否必需由站点策略（短信/邮箱通道）决定。
func (s *Service) SendRegisterVerifyCode(ctx context.Context, account string) (*VerifyCodeDispatch, error) {
	channel, required, err := s.verifyChannel(ctx)
	if err != nil {
		return nil, err
	}
	if !required {
		return nil, core.BadRequest("本站点暂未开启验证码注册")
	}
	return s.dispatchVerifyCode(ctx, account, channel, verifySceneRegister)
}

// SendResetVerifyCode 发送找回密码验证码：账号需已存在，通道按账号类型自动选择。
func (s *Service) SendResetVerifyCode(ctx context.Context, account string) (*VerifyCodeDispatch, error) {
	account = strings.TrimSpace(account)
	if account == "" {
		return nil, core.BadRequest("请先填写手机号或邮箱")
	}
	if s.sitePolicy == nil {
		return nil, core.Internal(errors.New("站点策略未配置"))
	}
	if _, err := s.endUserTenant(ctx); err != nil {
		return nil, err
	}
	var user EndUser
	err := s.scoped(ctx).Where("phone = ? OR email = ?", account, strings.ToLower(account)).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, core.NotFound("账号不存在，请确认手机号或邮箱")
	}
	if err != nil {
		return nil, core.Internal(err)
	}
	if user.Status != "active" {
		return nil, core.Forbidden("账号不可用，请联系管理员")
	}
	channel, err := s.sitePolicy.ResetCodeChannel(ctx, account)
	if err != nil {
		return nil, core.BadRequest(err.Error())
	}
	return s.dispatchVerifyCode(ctx, account, channel, verifySceneReset)
}

// dispatchVerifyCode 生成并发送验证码，同一场景与账号 60 秒内不可重复发送。
func (s *Service) dispatchVerifyCode(ctx context.Context, account, channel, scene string) (*VerifyCodeDispatch, error) {
	tc, err := s.endUserTenant(ctx)
	if err != nil {
		return nil, err
	}
	if s.sitePolicy == nil {
		return nil, core.Internal(errors.New("站点策略未配置"))
	}
	account = normalizeVerifyAccount(channel, account)
	if account == "" {
		return nil, core.BadRequest("请先填写手机号或邮箱")
	}

	db := s.scoped(ctx)
	now := time.Now().UTC()
	var latest ClientVerifyCode
	err = db.Where("tenant_id = ? AND scene = ? AND account = ?", tc.ID, scene, account).
		Order("created_at desc").First(&latest).Error
	if err == nil && now.Sub(latest.CreatedAt) < verifyCodeCooldown {
		return nil, core.TooManyRequests("验证码已发送，请稍后再试")
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, core.Internal(err)
	}

	code := generateVerifyCode()
	row := ClientVerifyCode{
		ID: core.NewID(), TenantID: tc.ID, Scene: scene, Account: account, Code: code,
		ExpireAt: now.Add(verifyCodeTTL), CreatedAt: now,
	}
	if err := db.Create(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	if err := s.sitePolicy.SendVerifyCode(ctx, channel, account, code, scene); err != nil {
		// 发送失败不保留验证码，避免占用发送冷却。
		_ = db.Delete(&ClientVerifyCode{}, "id = ?", row.ID).Error
		return nil, core.BadRequest(err.Error())
	}
	return &VerifyCodeDispatch{Channel: channel, ExpireIn: int64(verifyCodeTTL.Seconds())}, nil
}

func (s *Service) verifyChannel(ctx context.Context) (string, bool, error) {
	if s.sitePolicy == nil {
		return "", false, nil
	}
	return s.sitePolicy.VerifyCodeChannel(ctx)
}

// verifyRegisterCode 校验注册验证码；站点未开启验证码时直接通过。
func (s *Service) verifyRegisterCode(ctx context.Context, account, code string) error {
	channel, required, err := s.verifyChannel(ctx)
	if err != nil {
		return err
	}
	if !required {
		return nil
	}
	return s.checkVerifyCode(ctx, account, code, verifySceneRegister, channel)
}

// verifyResetCode 校验找回密码验证码。
func (s *Service) verifyResetCode(ctx context.Context, account, code string) error {
	if s.sitePolicy == nil {
		return core.Internal(errors.New("站点策略未配置"))
	}
	channel, err := s.sitePolicy.ResetCodeChannel(ctx, account)
	if err != nil {
		return core.BadRequest(err.Error())
	}
	return s.checkVerifyCode(ctx, account, code, verifySceneReset, channel)
}

// checkVerifyCode 校验并消费指定场景的验证码。
func (s *Service) checkVerifyCode(ctx context.Context, account, code, scene, channel string) error {
	code = strings.TrimSpace(code)
	if code == "" {
		return core.BadRequest("请输入验证码")
	}
	tc, err := s.endUserTenant(ctx)
	if err != nil {
		return err
	}
	account = normalizeVerifyAccount(channel, account)
	db := s.scoped(ctx)
	var row ClientVerifyCode
	err = db.Where("tenant_id = ? AND scene = ? AND account = ? AND used = ?", tc.ID, scene, account, false).
		Order("created_at desc").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return core.BadRequest("验证码已失效，请重新获取")
	}
	if err != nil {
		return core.Internal(err)
	}
	if time.Now().UTC().After(row.ExpireAt) {
		return core.BadRequest("验证码已过期，请重新获取")
	}
	if row.Attempts >= verifyCodeMaxAttempts {
		return core.TooManyRequests("验证码错误次数过多，请重新获取")
	}
	if row.Code != code {
		_ = db.Model(&ClientVerifyCode{}).Where("id = ?", row.ID).Update("attempts", row.Attempts+1).Error
		return core.BadRequest("验证码不正确")
	}
	return db.Model(&ClientVerifyCode{}).Where("id = ?", row.ID).Update("used", true).Error
}

func normalizeVerifyAccount(channel, account string) string {
	account = strings.TrimSpace(account)
	if channel == "email" {
		return strings.ToLower(account)
	}
	return strings.NewReplacer(" ", "", "-", "").Replace(account)
}

func generateVerifyCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return fmt.Sprintf("%06d", time.Now().UnixNano()%1000000)
	}
	return fmt.Sprintf("%06d", n.Int64())
}
