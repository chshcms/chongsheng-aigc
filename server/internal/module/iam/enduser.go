package iam

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// SitePolicy 站点级策略，由 tenant 模块注入。
type SitePolicy interface {
	AllowEndUserRegister(ctx context.Context) (bool, error)
	RegisterType(ctx context.Context) (string, error)
	// VerifyCodeChannel 当前注册方式是否已开启验证码，返回通道 sms / email。
	VerifyCodeChannel(ctx context.Context) (string, bool, error)
	// ResetCodeChannel 找回密码使用的验证码通道，按账号类型选择已启用的 sms / email。
	ResetCodeChannel(ctx context.Context, account string) (string, error)
	// SendVerifyCode 通过站点短信/邮箱配置发送验证码，scene 为 register / reset。
	SendVerifyCode(ctx context.Context, channel, account, code, scene string) error
	// InviteRewards 当前站点邀请有礼开关与双方奖励金额。
	InviteRewards(ctx context.Context) (enabled bool, inviterReward, inviteeReward float64, rule string, err error)
}

// SetSitePolicy 注入站点策略。
func (s *Service) SetSitePolicy(p SitePolicy) { s.sitePolicy = p }

// WxPhoneResolver 小程序手机号解析器：用 getPhoneNumber 的 code 换真实手机号。
type WxPhoneResolver interface {
	ResolveMiniAppPhone(ctx context.Context, code string) (string, error)
}

// SetWxPhoneResolver 注入小程序手机号解析实现。
func (s *Service) SetWxPhoneResolver(r WxPhoneResolver) { s.wxPhoneResolver = r }

// LoginEndUserByWxPhone 小程序手机号快捷登录：换号后按手机号自动注册或登录。
func (s *Service) LoginEndUserByWxPhone(ctx context.Context, code string, in LoginInput) (*LoginResult, error) {
	if strings.TrimSpace(code) == "" {
		return nil, core.BadRequest("缺少手机号授权凭证")
	}
	if s.wxPhoneResolver == nil {
		return nil, core.BadRequest("小程序手机号登录未配置")
	}
	tc, err := s.endUserTenant(ctx)
	if err != nil {
		return nil, err
	}
	phone, err := s.wxPhoneResolver.ResolveMiniAppPhone(ctx, code)
	if err != nil {
		return nil, err
	}
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return nil, core.BadRequest("未获取到手机号，请重试")
	}
	in.Identifier = phone
	db := s.scoped(ctx)
	var user EndUser
	err = db.Where("phone = ?", phone).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// 新手机号：站点允许注册时自动创建账号。
		if s.sitePolicy != nil {
			allowed, perr := s.sitePolicy.AllowEndUserRegister(ctx)
			if perr != nil {
				return nil, perr
			}
			if !allowed {
				return nil, core.Forbidden("本站点暂未开放注册")
			}
		}
		hash, herr := HashPassword(core.NewID() + core.NewID())
		if herr != nil {
			return nil, core.Internal(herr)
		}
		now := time.Now().UTC()
		user = EndUser{
			ID: core.NewID(), Phone: phone, PasswordHash: hash,
			Nickname: firstNickname(phone, ""), Status: "active", Level: "member",
			CreatedAt: now, UpdatedAt: now,
		}
		if cerr := db.Create(&user).Error; cerr != nil {
			return nil, core.Internal(cerr)
		}
	} else if err != nil {
		return nil, core.Internal(err)
	}
	if user.Status != "active" {
		return nil, core.Forbidden("账号不可用，请联系管理员")
	}
	return s.issueEndUserLogin(ctx, tc, user, in)
}

// EndUserRegisterInput C 端注册入参。
type EndUserRegisterInput struct {
	Phone    string
	Email    string
	Password string
	Nickname string
	// Code 短信/邮箱验证码，站点开启验证码注册时必填。
	Code string
	// InviteCode 邀请码，通过邀请链接注册时携带。
	InviteCode string
}

// EndUserView C 端用户视图。
type EndUserView struct {
	ID          string     `json:"id"`
	Phone       string     `json:"phone"`
	Email       string     `json:"email"`
	Nickname    string     `json:"nickname"`
	Avatar      string     `json:"avatar"`
	Level       string     `json:"level"`
	Status      string     `json:"status"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	// 钱包信息来自 C 端计费（billing_client_wallet），未开通钱包时均为 0。
	WalletBalance float64 `json:"walletBalance"`
	TotalRecharge float64 `json:"totalRecharge"`
	TotalSpend    float64 `json:"totalSpend"`
	// 会员信息来自当前生效的会员订阅（billing_client_subscription）。
	PlanCode     string     `json:"planCode"`
	PlanName     string     `json:"planName"`
	PlanExpireAt *time.Time `json:"planExpireAt"`
	// HasPassword 表示是否已设置登录密码；手机号/微信快捷登录的账号初始没有密码。
	HasPassword bool `json:"hasPassword"`
}

func toEndUserView(u EndUser) EndUserView {
	return EndUserView{
		ID: u.ID, Phone: u.Phone, Email: u.Email, Nickname: u.Nickname, Avatar: u.Avatar,
		Level: u.Level, Status: u.Status, LastLoginAt: u.LastLoginAt, CreatedAt: u.CreatedAt,
		HasPassword: strings.TrimSpace(u.PasswordHash) != "",
	}
}

func (s *Service) endUserTenant(ctx context.Context) (*core.TenantContext, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return nil, core.TenantRequired()
	}
	return tc, nil
}

// RegisterEndUser 站点 C 端注册并直接登录。
func (s *Service) RegisterEndUser(ctx context.Context, in EndUserRegisterInput) (*LoginResult, error) {
	tc, err := s.endUserTenant(ctx)
	if err != nil {
		return nil, err
	}
	if s.sitePolicy != nil {
		allowed, err := s.sitePolicy.AllowEndUserRegister(ctx)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, core.Forbidden("本站点暂未开放注册")
		}
	}
	phone := strings.TrimSpace(in.Phone)
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if phone == "" && email == "" {
		return nil, core.BadRequest("手机号与邮箱至少填写一项")
	}
	if s.sitePolicy != nil {
		regType, err := s.sitePolicy.RegisterType(ctx)
		if err != nil {
			return nil, err
		}
		switch regType {
		case "phone":
			if phone == "" {
				return nil, core.BadRequest("本站点仅支持手机号注册")
			}
		case "email":
			if email == "" {
				return nil, core.BadRequest("本站点仅支持邮箱注册")
			}
		}
	}
	if len(in.Password) < 6 {
		return nil, core.BadRequest("密码至少 6 位")
	}
	// 站点启用短信/邮箱验证码时，注册必须校验验证码。
	account := phone
	if account == "" {
		account = email
	}
	if s.sitePolicy != nil {
		if regType, err := s.sitePolicy.RegisterType(ctx); err == nil && regType == "email" && email != "" {
			account = email
		}
	}
	if err := s.verifyRegisterCode(ctx, account, in.Code); err != nil {
		return nil, err
	}
	nickname := strings.TrimSpace(in.Nickname)
	if nickname == "" {
		nickname = firstNickname(phone, email)
	}

	db := s.scoped(ctx)
	var exists int64
	q := db.Model(&EndUser{})
	if phone != "" {
		q = q.Where("phone = ?", phone)
	} else {
		q = q.Where("email = ?", email)
	}
	if err := q.Count(&exists).Error; err != nil {
		return nil, core.Internal(err)
	}
	if exists > 0 {
		return nil, core.Conflict("账号已注册，请直接登录")
	}

	hash, err := HashPassword(in.Password)
	if err != nil {
		return nil, core.Internal(err)
	}
	now := time.Now().UTC()
	user := EndUser{
		ID: core.NewID(), Phone: phone, Email: email, PasswordHash: hash,
		Nickname: nickname, Status: "active", Level: "member", CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&user).Error; err != nil {
		return nil, core.Internal(err)
	}
	// 通过邀请链接注册：记录邀请关系并发放奖励，失败不影响注册结果。
	s.applyInviteRegistration(ctx, user, in.InviteCode)
	return s.issueEndUserLogin(ctx, tc, user, LoginInput{Identifier: firstNickname(phone, email)})
}

// EndUserResetInput C 端通过验证码重置密码入参。
type EndUserResetInput struct {
	Account  string
	Code     string
	Password string
}

// ResetEndUserPasswordByCode 校验找回密码验证码后重置密码。
func (s *Service) ResetEndUserPasswordByCode(ctx context.Context, in EndUserResetInput) error {
	account := strings.TrimSpace(in.Account)
	if account == "" {
		return core.BadRequest("请先填写手机号或邮箱")
	}
	if len(in.Password) < 6 {
		return core.BadRequest("密码至少 6 位")
	}
	if _, err := s.endUserTenant(ctx); err != nil {
		return err
	}
	var user EndUser
	err := s.scoped(ctx).Where("phone = ? OR email = ?", account, strings.ToLower(account)).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return core.NotFound("账号不存在，请确认手机号或邮箱")
	}
	if err != nil {
		return core.Internal(err)
	}
	if user.Status != "active" {
		return core.Forbidden("账号不可用，请联系管理员")
	}
	if err := s.verifyResetCode(ctx, account, in.Code); err != nil {
		return err
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return core.Internal(err)
	}
	if err := s.scoped(ctx).Model(&EndUser{}).Where("id = ?", user.ID).
		Updates(map[string]any{"password_hash": hash, "updated_at": time.Now().UTC()}).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// LoginEndUser 站点 C 端登录。
func (s *Service) LoginEndUser(ctx context.Context, in LoginInput) (*LoginResult, error) {
	tc, err := s.endUserTenant(ctx)
	if err != nil {
		return nil, err
	}
	lockKey := s.lockKey("site:"+tc.Code+":enduser", in.Identifier)
	if err := s.checkLock(ctx, lockKey); err != nil {
		return nil, err
	}
	identifier := strings.TrimSpace(in.Identifier)
	var user EndUser
	err = s.scoped(ctx).Where("phone = ? OR email = ?", identifier, strings.ToLower(identifier)).First(&user).Error
	if err != nil || user.Status != "active" || !VerifyPassword(user.PasswordHash, in.Password) {
		s.markFail(ctx, lockKey)
		s.writeLoginLog(ctx, tc.ID, string(core.SubjectEndUser), "", in, "fail")
		return nil, core.Unauthorized("账号或密码错误")
	}
	s.clearFail(ctx, lockKey)
	return s.issueEndUserLogin(ctx, tc, user, in)
}

func (s *Service) issueEndUserLogin(ctx context.Context, tc *core.TenantContext, user EndUser, in LoginInput) (*LoginResult, error) {
	auth := &core.AuthContext{
		SubjectType: core.SubjectEndUser,
		SubjectID:   user.ID,
		AccountID:   user.ID,
		Name:        user.Nickname,
		Avatar:      user.Avatar,
		TenantID:    tc.ID,
		TenantCode:  tc.Code,
		Permissions: map[string]struct{}{},
	}
	access, refresh, expiresIn, err := s.issueTokens(ctx, auth, user.Nickname, user.Avatar, 0)
	if err != nil {
		return nil, core.Internal(err)
	}
	now := time.Now().UTC()
	_ = s.scoped(ctx).Model(&EndUser{}).Where("id = ?", user.ID).Update("last_login_at", now)
	user.LastLoginAt = &now
	s.writeLoginLog(ctx, tc.ID, string(core.SubjectEndUser), user.ID, in, "success")

	return &LoginResult{
		AccessToken:  access,
		RefreshToken: refresh,
		ExpiresIn:    expiresIn,
		User:         UserInfo{ID: user.ID, Name: user.Nickname, Avatar: user.Avatar, Permissions: []string{}},
		Tenant:       &TenantInfo{ID: tc.ID, Code: tc.Code, Name: tc.Name, AIMode: tc.AIMode},
	}, nil
}

// WatermarkPrefView C 端水印偏好：会员状态、是否可关闭、当前是否显示水印。
type WatermarkPrefView struct {
	IsMember bool `json:"isMember"`
	CanClose bool `json:"canClose"`
	Enabled  bool `json:"enabled"`
}

// clientWatermarkPolicy 汇总站点水印策略与当前用户偏好。
// closeScope=member 时仅会员可关闭；closeScope=all 时所有用户均可关闭。
func (s *Service) clientWatermarkPolicy(ctx context.Context) (member, canClose, enabled bool, err error) {
	auth := core.AuthFrom(ctx)
	if auth == nil || auth.SubjectType != core.SubjectEndUser {
		return false, false, false, core.Unauthorized("未登录")
	}
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return false, false, false, core.TenantRequired()
	}
	var row struct {
		SiteConfigRaw string
	}
	if err := s.db.WithContext(core.WithPlatform(ctx)).Table("tenant").
		Select("COALESCE(site_config_json, '') AS site_config_raw").
		Where("id = ?", tc.ID).Scan(&row).Error; err != nil {
		return false, false, false, core.Internal(err)
	}
	var cfg struct {
		Watermark struct {
			ExplicitEnabled *bool  `json:"explicitEnabled"`
			CloseScope      string `json:"closeScope"`
		} `json:"watermark"`
	}
	if row.SiteConfigRaw != "" {
		_ = json.Unmarshal([]byte(row.SiteConfigRaw), &cfg)
	}
	// 未配置时显示水印默认开启。
	explicitEnabled := true
	if cfg.Watermark.ExplicitEnabled != nil {
		explicitEnabled = *cfg.Watermark.ExplicitEnabled
	}
	var user EndUser
	if err := s.scoped(ctx).Where("id = ? AND status = ?", auth.SubjectID, "active").First(&user).Error; err != nil {
		return false, false, false, core.Unauthorized("账号不可用")
	}
	var count int64
	if err := s.db.WithContext(core.WithPlatform(ctx)).Table("billing_client_subscription").
		Where("tenant_id = ? AND user_type = ? AND user_id = ? AND status = ?", tc.ID, string(core.SubjectEndUser), auth.SubjectID, "active").
		Where("expire_at IS NULL OR expire_at > ?", time.Now().UTC()).
		Count(&count).Error; err != nil {
		return false, false, false, core.Internal(err)
	}
	member = count > 0
	// 所有用户可关闭，或会员可关闭（默认）。
	canClose = explicitEnabled && (cfg.Watermark.CloseScope == "all" || member)
	enabled = explicitEnabled && !user.WatermarkDisabled
	return member, canClose, enabled, nil
}

// ClientWatermark 当前用户的水印偏好与可操作性。
func (s *Service) ClientWatermark(ctx context.Context) (*WatermarkPrefView, error) {
	member, canClose, enabled, err := s.clientWatermarkPolicy(ctx)
	if err != nil {
		return nil, err
	}
	return &WatermarkPrefView{IsMember: member, CanClose: canClose, Enabled: enabled}, nil
}

// UpdateClientWatermark 会员手动开启/关闭显示水印。
func (s *Service) UpdateClientWatermark(ctx context.Context, enabled bool) (*WatermarkPrefView, error) {
	_, canClose, _, err := s.clientWatermarkPolicy(ctx)
	if err != nil {
		return nil, err
	}
	if !canClose {
		return nil, core.BadRequest("当前账号不支持关闭显示水印")
	}
	auth := core.AuthFrom(ctx)
	if err := s.scoped(ctx).Model(&EndUser{}).Where("id = ?", auth.SubjectID).
		Updates(map[string]any{"watermark_disabled": !enabled, "updated_at": time.Now().UTC()}).Error; err != nil {
		return nil, core.Internal(err)
	}
	return s.ClientWatermark(ctx)
}

// EndUserProfile 当前 C 端用户资料。
func (s *Service) EndUserProfile(ctx context.Context) (*EndUserView, error) {
	auth := core.AuthFrom(ctx)
	if auth == nil || auth.SubjectType != core.SubjectEndUser {
		return nil, core.Unauthorized("未登录")
	}
	var user EndUser
	if err := s.scoped(ctx).Where("id = ? AND status = ?", auth.SubjectID, "active").First(&user).Error; err != nil {
		return nil, core.Unauthorized("账号不可用")
	}
	view := toEndUserView(user)
	// 个人资料同时返回真实钱包余额与当前会员信息，供 C 端个人信息组件展示。
	rows := []EndUserView{view}
	if err := s.fillEndUserWallets(ctx, rows); err != nil {
		return nil, err
	}
	if err := s.fillEndUserPlans(ctx, rows); err != nil {
		return nil, err
	}
	return &rows[0], nil
}

// EndUserProfileInput 当前 C 端用户可修改的资料字段。
type EndUserProfileInput struct {
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar"`
}

// UpdateEndUserProfile 修改当前 C 端用户的昵称与头像。
func (s *Service) UpdateEndUserProfile(ctx context.Context, in EndUserProfileInput) (*EndUserView, error) {
	auth := core.AuthFrom(ctx)
	if auth == nil || auth.SubjectType != core.SubjectEndUser {
		return nil, core.Unauthorized("未登录")
	}
	var user EndUser
	if err := s.scoped(ctx).Where("id = ? AND status = ?", auth.SubjectID, "active").First(&user).Error; err != nil {
		return nil, core.Unauthorized("账号不可用")
	}
	nickname := strings.TrimSpace(in.Nickname)
	if nickname != "" {
		if utf8.RuneCountInString(nickname) > 32 {
			return nil, core.BadRequest("昵称不能超过 32 个字符")
		}
		user.Nickname = nickname
	}
	avatar := strings.TrimSpace(in.Avatar)
	if avatar != "" {
		if len(avatar) > 255 {
			return nil, core.BadRequest("头像地址过长")
		}
		if !strings.HasPrefix(avatar, "http://") && !strings.HasPrefix(avatar, "https://") && !strings.HasPrefix(avatar, "/") {
			return nil, core.BadRequest("头像地址不合法")
		}
		user.Avatar = avatar
	}
	now := time.Now().UTC()
	if err := s.scoped(ctx).Model(&EndUser{}).Where("id = ?", user.ID).Updates(map[string]interface{}{
		"nickname": user.Nickname, "avatar": user.Avatar, "updated_at": now,
	}).Error; err != nil {
		return nil, core.Internal(err)
	}
	user.UpdatedAt = now
	view := toEndUserView(user)
	return &view, nil
}

// ChangeEndUserPassword 当前 C 端用户修改密码。
func (s *Service) ChangeEndUserPassword(ctx context.Context, oldPassword, newPassword string) error {
	auth := core.AuthFrom(ctx)
	if auth == nil || auth.SubjectType != core.SubjectEndUser {
		return core.Unauthorized("未登录")
	}
	var user EndUser
	if err := s.scoped(ctx).Where("id = ? AND status = ?", auth.SubjectID, "active").First(&user).Error; err != nil {
		return core.Unauthorized("账号不可用")
	}
	// 手机号快捷登录/微信一键登录注册的账号没有初始密码，允许直接设置新密码。
	if strings.TrimSpace(user.PasswordHash) != "" && !VerifyPassword(user.PasswordHash, strings.TrimSpace(oldPassword)) {
		return core.BadRequest("原密码不正确")
	}
	pwd := strings.TrimSpace(newPassword)
	if len(pwd) < 6 || len(pwd) > 64 {
		return core.BadRequest("新密码需为 6-64 位")
	}
	hash, err := HashPassword(pwd)
	if err != nil {
		return core.Internal(err)
	}
	return s.scoped(ctx).Model(&EndUser{}).Where("id = ?", user.ID).Updates(map[string]interface{}{
		"password_hash": hash, "updated_at": time.Now().UTC(),
	}).Error
}

// EndUserQuery C 端用户列表查询。
type EndUserQuery struct {
	core.PageQuery
	Keyword string
	Status  string
	// PlanCode 会员套餐编码；none 表示未开通生效会员。
	PlanCode string
	// CreatedFrom / CreatedTo 注册时间范围（YYYY-MM-DD，含首尾）。
	CreatedFrom string
	CreatedTo   string
}

// ListEndUsers 站点运营端分页查询 C 端用户。
func (s *Service) ListEndUsers(ctx context.Context, q EndUserQuery) ([]EndUserView, int64, error) {
	if _, err := s.endUserTenant(ctx); err != nil {
		return nil, 0, err
	}
	q.Normalize()
	db := s.scoped(ctx).Model(&EndUser{})
	if q.Status != "" {
		db = db.Where("status = ?", q.Status)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		db = db.Where("phone LIKE ? OR email LIKE ? OR nickname LIKE ?", like, like, like)
	}
	if from, err := parseDay(q.CreatedFrom, false); err != nil {
		return nil, 0, err
	} else if !from.IsZero() {
		db = db.Where("created_at >= ?", from)
	}
	if to, err := parseDay(q.CreatedTo, true); err != nil {
		return nil, 0, err
	} else if !to.IsZero() {
		db = db.Where("created_at < ?", to)
	}
	db, empty, err := s.applyPlanFilter(ctx, db, strings.TrimSpace(q.PlanCode))
	if err != nil {
		return nil, 0, err
	}
	if empty {
		return []EndUserView{}, 0, nil
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []EndUser
	if err := db.Order("created_at DESC").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	out := make([]EndUserView, 0, len(rows))
	for _, row := range rows {
		out = append(out, toEndUserView(row))
	}
	if err := s.fillEndUserWallets(ctx, out); err != nil {
		return nil, 0, err
	}
	if err := s.fillEndUserPlans(ctx, out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func parseDay(value string, endOfDay bool) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	day, err := time.ParseInLocation("2006-01-02", value, time.Local)
	if err != nil {
		return time.Time{}, core.BadRequest("日期格式应为 YYYY-MM-DD")
	}
	if endOfDay {
		return day.Add(24 * time.Hour), nil
	}
	return day, nil
}

// applyPlanFilter 按会员套餐过滤；none 表示当前没有生效会员。
func (s *Service) applyPlanFilter(ctx context.Context, db *gorm.DB, planCode string) (*gorm.DB, bool, error) {
	if planCode == "" {
		return db, false, nil
	}
	walletDB := s.scoped(ctx)
	if !walletDB.Migrator().HasTable("billing_client_subscription") {
		// 未接入 C 端会员的站点：选择具体套餐时查不到数据，选择未开通时不过滤。
		return db, planCode != "none", nil
	}
	var ids []string
	sub := walletDB.Table("billing_client_subscription").
		Where("user_type = ? AND status = ? AND (expire_at IS NULL OR expire_at > ?)", "end_user", "active", time.Now().UTC())
	if planCode == "none" {
		if err := sub.Pluck("user_id", &ids).Error; err != nil {
			return nil, false, core.Internal(err)
		}
		if len(ids) == 0 {
			return db, false, nil
		}
		return db.Where("id NOT IN ?", ids), false, nil
	}
	sub = sub.Where("plan_code = ?", planCode)
	if err := sub.Pluck("user_id", &ids).Error; err != nil {
		return nil, false, core.Internal(err)
	}
	if len(ids) == 0 {
		return db, true, nil
	}
	return db.Where("id IN ?", ids), false, nil
}

// endUserWalletRow 批量读取 C 端钱包所需字段。
type endUserWalletRow struct {
	UserID        string  `gorm:"column:user_id"`
	Balance       float64 `gorm:"column:balance"`
	TotalRecharge float64 `gorm:"column:total_recharge"`
	TotalSpend    float64 `gorm:"column:total_spend"`
}

// fillEndUserWallets 批量补充列表用户的钱包余额与累计收支。
func (s *Service) fillEndUserWallets(ctx context.Context, rows []EndUserView) error {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	db := s.scoped(ctx)
	// 未接入 C 端计费的站点没有钱包表，直接返回空余额。
	if !db.Migrator().HasTable("billing_client_wallet") {
		return nil
	}
	var wallets []endUserWalletRow
	if err := db.Table("billing_client_wallet").
		Select("user_id, balance, total_recharge, total_spend").
		Where("user_type = ? AND user_id IN ?", "end_user", ids).
		Find(&wallets).Error; err != nil {
		return core.Internal(err)
	}
	byUser := make(map[string]endUserWalletRow, len(wallets))
	for _, wallet := range wallets {
		byUser[wallet.UserID] = wallet
	}
	for i := range rows {
		wallet, ok := byUser[rows[i].ID]
		if !ok {
			continue
		}
		rows[i].WalletBalance = wallet.Balance
		rows[i].TotalRecharge = wallet.TotalRecharge
		rows[i].TotalSpend = wallet.TotalSpend
	}
	return nil
}

// endUserPlanRow 批量读取 C 端会员订阅所需字段。
type endUserPlanRow struct {
	UserID   string     `gorm:"column:user_id"`
	PlanCode string     `gorm:"column:plan_code"`
	PlanName string     `gorm:"column:plan_name"`
	ExpireAt *time.Time `gorm:"column:expire_at"`
}

// fillEndUserPlans 批量补充用户当前生效的会员套餐。
func (s *Service) fillEndUserPlans(ctx context.Context, rows []EndUserView) error {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	db := s.scoped(ctx)
	if !db.Migrator().HasTable("billing_client_subscription") {
		return nil
	}
	var subs []endUserPlanRow
	if err := db.Table("billing_client_subscription").
		Select("user_id, plan_code, plan_name, expire_at").
		Where("user_type = ? AND status = ? AND (expire_at IS NULL OR expire_at > ?)", "end_user", "active", time.Now().UTC()).
		Where("user_id IN ?", ids).
		Order("expire_at desc").
		Find(&subs).Error; err != nil {
		return core.Internal(err)
	}
	seen := make(map[string]bool, len(rows))
	for _, sub := range subs {
		if seen[sub.UserID] {
			continue
		}
		seen[sub.UserID] = true
		for i := range rows {
			if rows[i].ID != sub.UserID {
				continue
			}
			rows[i].PlanCode = sub.PlanCode
			rows[i].PlanName = sub.PlanName
			if rows[i].PlanName == "" {
				rows[i].PlanName = sub.PlanCode
			}
			rows[i].PlanExpireAt = sub.ExpireAt
		}
	}
	return nil
}

// EndUserStats C 端用户概览。
type EndUserStats struct {
	Total    int64 `json:"total"`
	Today    int64 `json:"today"`
	Disabled int64 `json:"disabled"`
}

// EndUserSummary 站点 C 端用户统计。
func (s *Service) EndUserSummary(ctx context.Context) (*EndUserStats, error) {
	if _, err := s.endUserTenant(ctx); err != nil {
		return nil, err
	}
	db := s.scoped(ctx).Model(&EndUser{})
	var stats EndUserStats
	if err := db.Count(&stats.Total).Error; err != nil {
		return nil, core.Internal(err)
	}
	if err := db.Where("status = ?", "disabled").Count(&stats.Disabled).Error; err != nil {
		return nil, core.Internal(err)
	}
	start := time.Now().UTC().Truncate(24 * time.Hour)
	if err := db.Where("created_at >= ?", start).Count(&stats.Today).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &stats, nil
}

// UpdateEndUserInput 站点运营端更新 C 端用户。
type UpdateEndUserInput struct {
	Nickname string
	Avatar   string
	Status   string
}

// UpdateEndUser 更新 C 端用户资料/状态。
func (s *Service) UpdateEndUser(ctx context.Context, id string, in UpdateEndUserInput) (*EndUserView, error) {
	if _, err := s.endUserTenant(ctx); err != nil {
		return nil, err
	}
	if in.Status != "" && in.Status != "active" && in.Status != "disabled" {
		return nil, core.BadRequest("状态非法")
	}
	updates := map[string]any{"updated_at": time.Now().UTC()}
	if in.Nickname != "" {
		updates["nickname"] = strings.TrimSpace(in.Nickname)
	}
	if in.Avatar != "" {
		updates["avatar"] = strings.TrimSpace(in.Avatar)
	}
	if in.Status != "" {
		updates["status"] = in.Status
	}
	res := s.scoped(ctx).Model(&EndUser{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return nil, core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, core.NotFound("用户不存在")
	}
	if in.Status == "disabled" {
		s.sessions.RevokeSubject(ctx, core.SubjectEndUser, id)
	}
	var user EndUser
	if err := s.scoped(ctx).Where("id = ?", id).First(&user).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toEndUserView(user)
	return &view, nil
}

// ResetEndUserPassword 重置 C 端用户密码并踢下线。
func (s *Service) ResetEndUserPassword(ctx context.Context, id, password string) error {
	if _, err := s.endUserTenant(ctx); err != nil {
		return err
	}
	if len(password) < 6 {
		return core.BadRequest("密码至少 6 位")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return core.Internal(err)
	}
	res := s.scoped(ctx).Model(&EndUser{}).Where("id = ?", id).Updates(map[string]any{
		"password_hash": hash, "updated_at": time.Now().UTC(),
	})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("用户不存在")
	}
	s.sessions.RevokeSubject(ctx, core.SubjectEndUser, id)
	return nil
}

// DeleteEndUser 软删除 C 端用户。
func (s *Service) DeleteEndUser(ctx context.Context, id string) error {
	if _, err := s.endUserTenant(ctx); err != nil {
		return err
	}
	res := s.scoped(ctx).Where("id = ?", id).Delete(&EndUser{})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("用户不存在")
	}
	s.sessions.RevokeSubject(ctx, core.SubjectEndUser, id)
	return nil
}

func firstNickname(phone, email string) string {
	if phone != "" {
		if len(phone) >= 4 {
			return "用户" + phone[len(phone)-4:]
		}
		return "用户" + phone
	}
	if idx := strings.Index(email, "@"); idx > 0 {
		return email[:idx]
	}
	return "用户"
}
