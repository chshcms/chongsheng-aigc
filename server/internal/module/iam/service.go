package iam

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// TenantContextLoader 由 tenant 模块注入，避免 iam 反向依赖其内部实现。
type TenantContextLoader interface {
	ResolveByID(ctx context.Context, id string) (*core.TenantContext, error)
}

// Service IAM 领域服务。
type Service struct {
	db           *gorm.DB
	jwt          *JWTManager
	cache        cache.Cache
	sessions     *SessionStore
	tenantLoader TenantContextLoader
	sitePolicy   SitePolicy
	// wxPhoneResolver 小程序手机号授权换号实现，由 tenant 模块注入。
	wxPhoneResolver WxPhoneResolver
	// inviteRewarder 邀请奖励发放实现，由计费模块注入。
	inviteRewarder InviteRewarder
	// 系统更新源固定为官方 Gitee 仓库，无需外部配置。
}

func NewService(db *gorm.DB, jwt *JWTManager, c cache.Cache) *Service {
	return &Service{
		db:       db,
		jwt:      jwt,
		cache:    c,
		sessions: NewSessionStore(c, db, jwt.AccessTTL(), jwt.RefreshTTL()),
	}
}

func (s *Service) SetTenantLoader(l TenantContextLoader) { s.tenantLoader = l }

// AccessTTL 返回访问令牌有效期。
func (s *Service) AccessTTL() time.Duration { return s.jwt.AccessTTL() }

// Sessions 返回会话存储。
func (s *Service) Sessions() *SessionStore { return s.sessions }

type LoginInput struct {
	Identifier string
	Password   string
	IP         string
	UA         string
}

type UserInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Avatar      string   `json:"avatar"`
	Roles       []string `json:"roles"`
	Permissions []string `json:"permissions"`
}

type TenantInfo struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	AIMode string `json:"aiMode"`
}

type LoginResult struct {
	AccessToken  string      `json:"accessToken"`
	RefreshToken string      `json:"refreshToken,omitempty"`
	ExpiresIn    int64       `json:"expiresIn"`
	User         UserInfo    `json:"user"`
	Tenant       *TenantInfo `json:"tenant,omitempty"`
}

// ImpersonateResult 代管登录结果。
type ImpersonateResult struct {
	AccessToken  string      `json:"accessToken"`
	RefreshToken string      `json:"refreshToken"`
	ExpiresIn    int64       `json:"expiresIn"`
	User         UserInfo    `json:"user"`
	Tenant       *TenantInfo `json:"tenant"`
}

// scoped 返回当前租户上下文对应的数据库连接。
func (s *Service) scoped(ctx context.Context) *gorm.DB {
	return database.Scoped(ctx, s.db)
}

func (s *Service) lockKey(scope, identifier string) string {
	return "iam:loginfail:" + scope + ":" + strings.ToLower(strings.TrimSpace(identifier))
}

func (s *Service) checkLock(ctx context.Context, key string) error {
	if s.cache == nil {
		return nil
	}
	if raw, ok, _ := s.cache.Get(ctx, key); ok {
		if n, _ := strconv.ParseInt(raw, 10, 64); n >= 5 {
			return core.TooManyRequests("登录失败次数过多，请 15 分钟后重试")
		}
	}
	return nil
}

func (s *Service) markFail(ctx context.Context, key string) {
	if s.cache != nil {
		_, _ = s.cache.Increment(ctx, key, 15*time.Minute)
	}
}

func (s *Service) clearFail(ctx context.Context, key string) {
	if s.cache != nil {
		_ = s.cache.Delete(ctx, key)
	}
}

// LoginPlatform 平台管理员登录。
func (s *Service) LoginPlatform(ctx context.Context, in LoginInput) (*LoginResult, error) {
	ctx = core.WithPlatform(ctx)
	if err := s.checkLock(ctx, s.lockKey("platform", in.Identifier)); err != nil {
		return nil, err
	}
	var user PlatformUser
	err := s.db.WithContext(ctx).Where("username = ?", strings.TrimSpace(in.Identifier)).First(&user).Error
	if err != nil || user.Status != "active" || !VerifyPassword(user.PasswordHash, in.Password) {
		s.markFail(ctx, s.lockKey("platform", in.Identifier))
		s.writeLoginLog(ctx, "", string(core.SubjectPlatform), "", in, "fail")
		return nil, core.Unauthorized("用户名或密码错误")
	}
	s.clearFail(ctx, s.lockKey("platform", in.Identifier))

	auth := &core.AuthContext{
		SubjectType: core.SubjectPlatform,
		SubjectID:   user.ID,
		AccountID:   user.ID,
		Name:        user.Nickname,
		Avatar:      user.Avatar,
		Roles:       []string{"platform_admin"},
		Permissions: map[string]struct{}{"*": {}},
	}
	access, refresh, expiresIn, err := s.issueTokens(ctx, auth, user.Nickname, user.Avatar, 0)
	if err != nil {
		return nil, core.Internal(err)
	}

	now := time.Now().UTC()
	s.db.WithContext(ctx).Model(&PlatformUser{}).Where("id = ?", user.ID).Update("last_login_at", now)
	s.writeLoginLog(ctx, "", string(core.SubjectPlatform), user.ID, in, "success")
	s.writeAudit(ctx, "", string(core.SubjectPlatform), user.ID, "auth", "login", "platform_user:"+user.ID)

	return &LoginResult{
		AccessToken:  access,
		RefreshToken: refresh,
		ExpiresIn:    expiresIn,
		User:         UserInfo{ID: user.ID, Name: user.Nickname, Avatar: user.Avatar, Roles: auth.Roles, Permissions: []string{"*"}},
	}, nil
}

// LoginAdmin 租户后台登录。
func (s *Service) LoginAdmin(ctx context.Context, in LoginInput) (*LoginResult, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return nil, core.TenantRequired()
	}
	lockKey := s.lockKey("tenant:"+tc.Code, in.Identifier)
	if err := s.checkLock(ctx, lockKey); err != nil {
		return nil, err
	}

	identifier := strings.TrimSpace(in.Identifier)
	db := s.scoped(ctx)
	var account Account
	err := db.Where("phone = ? OR email = ?", identifier, identifier).First(&account).Error
	if err != nil || account.Status != "active" || !VerifyPassword(account.PasswordHash, in.Password) {
		s.markFail(ctx, lockKey)
		s.writeLoginLog(ctx, tc.ID, string(core.SubjectMember), "", in, "fail")
		return nil, core.Unauthorized("账号或密码错误")
	}

	var member Member
	if err := db.Where("account_id = ? AND status = ?", account.ID, "active").First(&member).Error; err != nil {
		s.markFail(ctx, lockKey)
		s.writeLoginLog(ctx, tc.ID, string(core.SubjectMember), account.ID, in, "fail")
		return nil, core.Unauthorized("当前账号不是该租户成员")
	}
	s.clearFail(ctx, lockKey)

	_, permissions, roleCodes := s.loadMemberRoles(ctx, member.ID)
	auth := &core.AuthContext{
		SubjectType: core.SubjectMember,
		SubjectID:   member.ID,
		AccountID:   account.ID,
		Name:        member.Nickname,
		Avatar:      member.Avatar,
		TenantID:    tc.ID,
		TenantCode:  tc.Code,
		Roles:       roleCodes,
		Permissions: permissions,
	}
	access, refresh, expiresIn, err := s.issueTokens(ctx, auth, member.Nickname, member.Avatar, 0)
	if err != nil {
		return nil, core.Internal(err)
	}

	now := time.Now().UTC()
	db.Model(&Account{}).Where("id = ?", account.ID).Update("last_login_at", now)
	s.writeLoginLog(ctx, tc.ID, string(core.SubjectMember), member.ID, in, "success")
	s.writeAudit(ctx, tc.ID, string(core.SubjectMember), member.ID, "auth", "login", "member:"+member.ID)

	return &LoginResult{
		AccessToken:  access,
		RefreshToken: refresh,
		ExpiresIn:    expiresIn,
		User:         UserInfo{ID: member.ID, Name: member.Nickname, Avatar: member.Avatar, Roles: roleCodes, Permissions: sortedKeys(permissions)},
		Tenant:       &TenantInfo{ID: tc.ID, Code: tc.Code, Name: tc.Name, AIMode: tc.AIMode},
	}, nil
}

// issueTokens 签发访问令牌、登记会话并生成刷新令牌。
func (s *Service) issueTokens(ctx context.Context, auth *core.AuthContext, name, avatar string, ttl time.Duration) (string, string, int64, error) {
	access, expiresIn, err := s.jwt.IssueWithTTL(auth, name, avatar, ttl)
	if err != nil {
		return "", "", 0, err
	}
	if err := s.sessions.Create(ctx, auth); err != nil {
		return "", "", 0, err
	}
	refresh := NewOpaqueToken()
	_ = s.sessions.SaveRefresh(ctx, refresh, sessionRecord{
		SubjectType: string(auth.SubjectType),
		SubjectID:   auth.SubjectID,
		AccountID:   auth.AccountID,
		TenantID:    auth.TenantID,
		TenantCode:  auth.TenantCode,
		SID:         auth.SID,
	})
	return access, refresh, expiresIn, nil
}

// Refresh 刷新令牌轮换：旧刷新令牌立即失效，会话必须仍然有效。
func (s *Service) Refresh(ctx context.Context, token string) (*LoginResult, error) {
	rec, err := s.sessions.ConsumeRefresh(ctx, token)
	if err != nil {
		return nil, err
	}
	if !s.sessions.Valid(ctx, rec.SID) {
		return nil, core.Unauthorized("会话已失效，请重新登录")
	}

	switch core.SubjectType(rec.SubjectType) {
	case core.SubjectPlatform:
		var user PlatformUser
		if err := s.db.WithContext(core.WithPlatform(ctx)).Where("id = ? AND status = ?", rec.SubjectID, "active").First(&user).Error; err != nil {
			return nil, core.Unauthorized("账号不可用")
		}
		auth := &core.AuthContext{
			SubjectType: core.SubjectPlatform,
			SubjectID:   user.ID,
			AccountID:   user.ID,
			Name:        user.Nickname,
			Avatar:      user.Avatar,
			Roles:       []string{"platform_admin"},
			Permissions: map[string]struct{}{"*": {}},
			SID:         rec.SID,
		}
		access, refresh, expiresIn, err := s.issueTokens(ctx, auth, user.Nickname, user.Avatar, 0)
		if err != nil {
			return nil, core.Internal(err)
		}
		return &LoginResult{
			AccessToken: access, RefreshToken: refresh, ExpiresIn: expiresIn,
			User: UserInfo{ID: user.ID, Name: user.Nickname, Avatar: user.Avatar, Roles: auth.Roles, Permissions: []string{"*"}},
		}, nil
	case core.SubjectEndUser:
		if s.tenantLoader == nil {
			return nil, core.Internal(errors.New("tenant loader is not configured"))
		}
		tc, err := s.tenantLoader.ResolveByID(ctx, rec.TenantID)
		if err != nil {
			return nil, err
		}
		tctx := core.WithTenant(ctx, tc)
		var user EndUser
		if err := s.scoped(tctx).Where("id = ? AND status = ?", rec.SubjectID, "active").First(&user).Error; err != nil {
			return nil, core.Unauthorized("账号已停用")
		}
		auth := &core.AuthContext{
			SubjectType: core.SubjectEndUser,
			SubjectID:   user.ID,
			AccountID:   user.ID,
			Name:        user.Nickname,
			Avatar:      user.Avatar,
			TenantID:    tc.ID,
			TenantCode:  tc.Code,
			Permissions: map[string]struct{}{},
			SID:         rec.SID,
		}
		access, refresh, expiresIn, err := s.issueTokens(tctx, auth, user.Nickname, user.Avatar, 0)
		if err != nil {
			return nil, core.Internal(err)
		}
		return &LoginResult{
			AccessToken: access, RefreshToken: refresh, ExpiresIn: expiresIn,
			User:   UserInfo{ID: user.ID, Name: user.Nickname, Avatar: user.Avatar, Permissions: []string{}},
			Tenant: &TenantInfo{ID: tc.ID, Code: tc.Code, Name: tc.Name, AIMode: tc.AIMode},
		}, nil
	case core.SubjectMember:
		if s.tenantLoader == nil {
			return nil, core.Internal(errors.New("tenant loader is not configured"))
		}
		tc, err := s.tenantLoader.ResolveByID(ctx, rec.TenantID)
		if err != nil {
			return nil, err
		}
		tctx := core.WithTenant(ctx, tc)
		db := s.scoped(tctx)
		var member Member
		if err := db.Where("id = ? AND status = ?", rec.SubjectID, "active").First(&member).Error; err != nil {
			return nil, core.Unauthorized("成员已停用")
		}
		var account Account
		if err := db.Where("id = ?", member.AccountID).First(&account).Error; err != nil {
			return nil, core.Unauthorized("账号不可用")
		}
		_, perms, roles := s.loadMemberRoles(tctx, member.ID)
		auth := &core.AuthContext{
			SubjectType: core.SubjectMember,
			SubjectID:   member.ID,
			AccountID:   account.ID,
			Name:        member.Nickname,
			Avatar:      member.Avatar,
			TenantID:    tc.ID,
			TenantCode:  tc.Code,
			Roles:       roles,
			Permissions: perms,
			SID:         rec.SID,
		}
		access, refresh, expiresIn, err := s.issueTokens(tctx, auth, member.Nickname, member.Avatar, 0)
		if err != nil {
			return nil, core.Internal(err)
		}
		return &LoginResult{
			AccessToken: access, RefreshToken: refresh, ExpiresIn: expiresIn,
			User:   UserInfo{ID: member.ID, Name: member.Nickname, Avatar: member.Avatar, Roles: roles, Permissions: sortedKeys(perms)},
			Tenant: &TenantInfo{ID: tc.ID, Code: tc.Code, Name: tc.Name, AIMode: tc.AIMode},
		}, nil
	default:
		return nil, core.Unauthorized("不支持的令牌类型")
	}
}

// Logout 撤销当前会话。
func (s *Service) Logout(ctx context.Context, auth *core.AuthContext) {
	if auth != nil {
		s.sessions.Revoke(ctx, auth.SID)
	}
}

// EnrichAuth 会话校验 + 权限实时加载（30s 缓存，角色变更即时失效）。
func (s *Service) EnrichAuth(ctx context.Context) error {
	auth := core.AuthFrom(ctx)
	if auth == nil {
		return core.Unauthorized("未登录")
	}
	if auth.SID == "" || !s.sessions.Valid(ctx, auth.SID) {
		return core.Unauthorized("登录已失效，请重新登录")
	}
	if auth.SubjectType == core.SubjectPlatform {
		auth.Permissions = map[string]struct{}{"*": {}}
		return nil
	}
	if tc := core.TenantFrom(ctx); tc != nil && auth.TenantID != "" && tc.ID != auth.TenantID {
		s.writeAudit(ctx, auth.TenantID, string(auth.SubjectType), auth.SubjectID, "tenant", "tenant_mismatch", truncate(tc.Code, 64))
		return core.TenantMismatch()
	}
	if auth.SubjectType == core.SubjectEndUser {
		var user EndUser
		if err := s.scoped(ctx).Where("id = ? AND status = ?", auth.SubjectID, "active").First(&user).Error; err != nil {
			return core.Unauthorized("账号已停用")
		}
		auth.Name = user.Nickname
		auth.Avatar = user.Avatar
		auth.Roles = nil
		auth.Permissions = map[string]struct{}{}
		return nil
	}
	roles, perms, err := s.memberAccess(ctx, auth.TenantID, auth.SubjectID)
	if err != nil {
		return err
	}
	auth.Roles = roles
	auth.Permissions = perms
	return nil
}

type cachedAccess struct {
	Roles []string `json:"roles"`
	Perms []string `json:"perms"`
}

func (s *Service) memberAccess(ctx context.Context, tenantID, memberID string) ([]string, map[string]struct{}, error) {
	perms := make(map[string]struct{})
	if tenantID == "" || memberID == "" {
		return nil, perms, core.Unauthorized("成员信息缺失")
	}
	version := "0"
	if s.cache != nil {
		if raw, ok, _ := s.cache.Get(ctx, "iam:permver:"+tenantID); ok {
			version = raw
		}
	}
	cacheKey := "iam:perms:" + tenantID + ":" + memberID + ":" + version
	if s.cache != nil {
		if raw, ok, _ := s.cache.Get(ctx, cacheKey); ok {
			var cached cachedAccess
			if json.Unmarshal([]byte(raw), &cached) == nil {
				for _, code := range cached.Perms {
					perms[code] = struct{}{}
				}
				return cached.Roles, perms, nil
			}
		}
	}

	db := s.scoped(ctx)
	var member Member
	if err := db.Where("id = ?", memberID).First(&member).Error; err != nil || member.Status != "active" {
		return nil, perms, core.Unauthorized("成员已被停用")
	}
	_, rolePerms, roles := s.loadMemberRoles(ctx, memberID)
	for code := range rolePerms {
		perms[code] = struct{}{}
	}
	if s.cache != nil {
		if raw, err := json.Marshal(cachedAccess{Roles: roles, Perms: sortedKeys(perms)}); err == nil {
			_ = s.cache.Set(ctx, cacheKey, string(raw), 30*time.Second)
		}
	}
	return roles, perms, nil
}

// BumpPermissions 使某租户的权限缓存立即失效。
func (s *Service) BumpPermissions(ctx context.Context, tenantID string) {
	if s.cache == nil || tenantID == "" {
		return
	}
	_, _ = s.cache.Increment(ctx, "iam:permver:"+tenantID, 24*time.Hour)
}

func (s *Service) loadMemberRoles(ctx context.Context, memberID string) ([]Role, map[string]struct{}, []string) {
	permissions := make(map[string]struct{})
	codes := make([]string, 0)

	db := s.scoped(ctx)
	var rels []MemberRole
	if err := db.Where("member_id = ?", memberID).Find(&rels).Error; err != nil || len(rels) == 0 {
		return nil, permissions, codes
	}
	roleIDs := make([]string, 0, len(rels))
	for _, rel := range rels {
		roleIDs = append(roleIDs, rel.RoleID)
	}

	var roles []Role
	if err := db.Where("id IN ?", roleIDs).Find(&roles).Error; err != nil {
		return nil, permissions, codes
	}
	for _, r := range roles {
		codes = append(codes, r.Code)
		if r.Code == "admin" {
			permissions["*"] = struct{}{}
		}
	}
	if _, ok := permissions["*"]; !ok {
		var rows []RolePermission
		if err := db.Where("role_id IN ?", roleIDs).Find(&rows).Error; err == nil {
			for _, row := range rows {
				permissions[row.PermissionCode] = struct{}{}
			}
		}
	}
	return roles, permissions, codes
}

// Impersonate 代管登录：平台管理员以租户管理员身份进入租户后台。
func (s *Service) Impersonate(ctx context.Context, tc *core.TenantContext, actorID string) (any, error) {
	tctx := core.WithTenant(ctx, tc)
	db := s.scoped(tctx)

	member, account, err := s.ensureAdminMember(db, tc)
	if err != nil {
		return nil, err
	}
	_, perms, codes := s.loadMemberRoles(tctx, member.ID)
	auth := &core.AuthContext{
		SubjectType: core.SubjectMember,
		SubjectID:   member.ID,
		AccountID:   account.ID,
		Name:        member.Nickname,
		Avatar:      member.Avatar,
		TenantID:    tc.ID,
		TenantCode:  tc.Code,
		Roles:       codes,
		Permissions: perms,
	}
	access, refresh, expiresIn, err := s.issueTokens(tctx, auth, member.Nickname, member.Avatar, 30*time.Minute)
	if err != nil {
		return nil, core.Internal(err)
	}
	s.writeAudit(tctx, tc.ID, string(core.SubjectPlatform), actorID, "tenant", "impersonate", "member:"+member.ID)

	return &ImpersonateResult{
		AccessToken:  access,
		RefreshToken: refresh,
		ExpiresIn:    expiresIn,
		User:         UserInfo{ID: member.ID, Name: member.Nickname, Avatar: member.Avatar, Roles: codes, Permissions: sortedKeys(perms)},
		Tenant:       &TenantInfo{ID: tc.ID, Code: tc.Code, Name: tc.Name, AIMode: tc.AIMode},
	}, nil
}

// ensureAdminMember 查找租户管理员成员；历史站点可能缺少初始化数据，此时补建占位管理员，保证代管登录可用。
func (s *Service) ensureAdminMember(db *gorm.DB, tc *core.TenantContext) (*Member, *Account, error) {
	var role Role
	err := db.Where("code = ?", "admin").First(&role).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		now := time.Now().UTC()
		role = Role{ID: core.NewID(), Code: "admin", Name: "管理员", DataScope: "ALL", Builtin: true, CreatedAt: now, UpdatedAt: now}
		if err = db.Create(&role).Error; err != nil {
			return nil, nil, core.Internal(err)
		}
	} else if err != nil {
		return nil, nil, core.Internal(err)
	}

	var rels []MemberRole
	if err = db.Where("role_id = ?", role.ID).Find(&rels).Error; err != nil {
		return nil, nil, core.Internal(err)
	}
	for i := range rels {
		var member Member
		if err = db.Where("id = ? AND status = ?", rels[i].MemberID, "active").First(&member).Error; err != nil {
			continue
		}
		var account Account
		if err = db.Where("id = ?", member.AccountID).First(&account).Error; err != nil {
			continue
		}
		return &member, &account, nil
	}

	now := time.Now().UTC()
	var account Account
	email := "admin@" + tc.Code + ".local"
	err = db.Where("email = ?", email).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		hash, herr := HashPassword(core.NewID())
		if herr != nil {
			return nil, nil, core.Internal(herr)
		}
		account = Account{
			ID: core.NewID(), Email: email, PasswordHash: hash,
			Nickname: "站点管理员", Status: "active", CreatedAt: now, UpdatedAt: now,
		}
		if err = db.Create(&account).Error; err != nil {
			return nil, nil, core.Internal(err)
		}
	} else if err != nil {
		return nil, nil, core.Internal(err)
	}

	var member Member
	err = db.Where("account_id = ?", account.ID).First(&member).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		member = Member{
			ID: core.NewID(), AccountID: account.ID, Nickname: "站点管理员",
			Status: "active", CreatedAt: now, UpdatedAt: now,
		}
		if err = db.Create(&member).Error; err != nil {
			return nil, nil, core.Internal(err)
		}
	} else if err != nil {
		return nil, nil, core.Internal(err)
	} else if member.Status != "active" {
		return nil, nil, core.NotFound("租户管理员不可用")
	}

	err = db.Where("member_id = ? AND role_id = ?", member.ID, role.ID).First(&MemberRole{}).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if err = db.Create(&MemberRole{MemberID: member.ID, RoleID: role.ID}).Error; err != nil {
			return nil, nil, core.Internal(err)
		}
	} else if err != nil {
		return nil, nil, core.Internal(err)
	}
	return &member, &account, nil
}

// SyncPermissionCatalog 同步模块声明的权限码到权限表。
func (s *Service) SyncPermissionCatalog(ctx context.Context, perms []core.Permission) error {
	db := s.db.WithContext(core.WithPlatform(ctx))
	for _, p := range perms {
		var row Permission
		err := db.Where("code = ?", p.Code).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if err := db.Create(&Permission{Code: p.Code, Name: p.Name, Module: p.Module, Type: p.Type}).Error; err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if row.Name != p.Name || row.Module != p.Module || row.Type != p.Type {
			if err := db.Model(&Permission{}).Where("code = ?", p.Code).
				Updates(map[string]any{"name": p.Name, "module": p.Module, "type": p.Type}).Error; err != nil {
				return err
			}
		}
	}
	if len(perms) == 0 {
		return nil
	}
	// 清理已下线的权限码，避免角色配置页继续展示无效权限。
	codes := make([]string, 0, len(perms))
	for _, p := range perms {
		codes = append(codes, p.Code)
	}
	return db.Where("code NOT IN ?", codes).Delete(&Permission{}).Error
}

func (s *Service) writeLoginLog(ctx context.Context, tenantID, subjectType, subjectID string, in LoginInput, result string) {
	_ = s.scoped(ctx).Create(&LoginLog{
		ID:          core.NewID(),
		TenantID:    tenantID,
		SubjectType: subjectType,
		SubjectID:   subjectID,
		IP:          in.IP,
		UA:          truncate(in.UA, 255),
		Result:      result,
		CreatedAt:   time.Now().UTC(),
	}).Error
}

func (s *Service) writeAudit(ctx context.Context, tenantID, actorType, actorID, module, action, object string) {
	_ = s.scoped(ctx).Create(&AuditLog{
		ID:        core.NewID(),
		TenantID:  tenantID,
		ActorType: actorType,
		ActorID:   actorID,
		Module:    module,
		Action:    action,
		Object:    object,
		Result:    "success",
		TraceID:   core.TraceIDFrom(ctx),
		CreatedAt: time.Now().UTC(),
	}).Error
}

// RecordTenantMismatch 记录跨租户越权尝试，供网关中间件调用。
func (s *Service) RecordTenantMismatch(ctx context.Context, jwtTenant, headerTenant string) {
	_ = s.scoped(ctx).Create(&AuditLog{
		ID:        core.NewID(),
		TenantID:  jwtTenant,
		ActorType: string(core.SubjectMember),
		Module:    "tenant",
		Action:    "tenant_mismatch",
		Object:    truncate(headerTenant, 128),
		Result:    "denied",
		TraceID:   core.TraceIDFrom(ctx),
		CreatedAt: time.Now().UTC(),
	}).Error
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
