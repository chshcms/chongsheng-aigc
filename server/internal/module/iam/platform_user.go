package iam

import (
	"context"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// PlatformUserView 平台管理员视图，不返回密码等敏感字段。
type PlatformUserView struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	Nickname    string     `json:"nickname"`
	Avatar      string     `json:"avatar"`
	Status      string     `json:"status"`
	MFAEnabled  bool       `json:"mfaEnabled"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	Self        bool       `json:"self"`
}

func platformUserView(user PlatformUser, selfID string) PlatformUserView {
	return PlatformUserView{
		ID:          user.ID,
		Username:    user.Username,
		Nickname:    user.Nickname,
		Avatar:      user.Avatar,
		Status:      user.Status,
		MFAEnabled:  user.MFAEnabled,
		LastLoginAt: user.LastLoginAt,
		CreatedAt:   user.CreatedAt,
		Self:        user.ID == selfID,
	}
}

// platformDB 平台侧数据访问：platform_user 不属于任何租户，需切换到平台作用域。
func (s *Service) platformDB(ctx context.Context) *gorm.DB {
	return s.db.WithContext(core.WithPlatform(ctx))
}

func (s *Service) currentPlatformUserID(ctx context.Context) string {
	if auth := core.AuthFrom(ctx); auth != nil {
		return auth.SubjectID
	}
	return ""
}

// ListPlatformUsers 平台管理员分页列表。
func (s *Service) ListPlatformUsers(ctx context.Context, q core.PageQuery, keyword, status string) ([]PlatformUserView, int64, error) {
	q.Normalize()
	db := s.platformDB(ctx).Model(&PlatformUser{})
	if status != "" {
		db = db.Where("status = ?", status)
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + kw + "%"
		db = db.Where("username LIKE ? OR nickname LIKE ?", like, like)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var users []PlatformUser
	if err := db.Order("created_at ASC").Offset(q.Offset()).Limit(q.PageSize).Find(&users).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	selfID := s.currentPlatformUserID(ctx)
	out := make([]PlatformUserView, 0, len(users))
	for _, user := range users {
		out = append(out, platformUserView(user, selfID))
	}
	return out, total, nil
}

// CreatePlatformUserInput 新增平台管理员入参。
type CreatePlatformUserInput struct {
	Username string
	Nickname string
	Password string
}

// CreatePlatformUser 新增平台管理员。
func (s *Service) CreatePlatformUser(ctx context.Context, in CreatePlatformUserInput) (*PlatformUserView, error) {
	username := strings.TrimSpace(in.Username)
	nickname := strings.TrimSpace(in.Nickname)
	if username == "" {
		return nil, core.BadRequest("登录账号不能为空")
	}
	if len(username) > 64 {
		return nil, core.BadRequest("登录账号不能超过 64 个字符")
	}
	if nickname == "" {
		nickname = username
	}
	if len(in.Password) < 6 || len(in.Password) > 64 {
		return nil, core.BadRequest("密码长度需为 6-64 位")
	}
	db := s.platformDB(ctx)
	var exists int64
	if err := db.Model(&PlatformUser{}).Where("username = ?", username).Count(&exists).Error; err != nil {
		return nil, core.Internal(err)
	}
	if exists > 0 {
		return nil, core.Conflict("该登录账号已存在")
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return nil, core.Internal(err)
	}
	now := time.Now().UTC()
	user := PlatformUser{
		ID: core.NewID(), Username: username, PasswordHash: hash, Nickname: nickname,
		Status: "active", CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&user).Error; err != nil {
		return nil, core.Internal(err)
	}
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, "", actorType, actorID, "iam", "platform_user.create", "platform_user:"+user.ID)
	view := platformUserView(user, actorID)
	return &view, nil
}

// UpdatePlatformUserInput 编辑平台管理员入参。
type UpdatePlatformUserInput struct {
	Nickname string
	Avatar   string
	Status   string
}

// UpdatePlatformUser 更新管理员资料与状态。
func (s *Service) UpdatePlatformUser(ctx context.Context, userID string, in UpdatePlatformUserInput) error {
	db := s.platformDB(ctx)
	var user PlatformUser
	if err := db.Where("id = ?", userID).First(&user).Error; err != nil {
		return core.NotFound("管理员不存在")
	}
	if in.Status != "" && in.Status != "active" && in.Status != "disabled" {
		return core.BadRequest("状态非法")
	}
	if in.Status == "disabled" {
		if userID == s.currentPlatformUserID(ctx) {
			return core.BadRequest("不能禁用当前登录账号")
		}
		if user.Status == "active" {
			var active int64
			if err := db.Model(&PlatformUser{}).Where("status = ?", "active").Count(&active).Error; err != nil {
				return core.Internal(err)
			}
			if active <= 1 {
				return core.BadRequest("至少保留一个启用的管理员")
			}
		}
	}
	updates := map[string]any{"updated_at": time.Now().UTC()}
	if nickname := strings.TrimSpace(in.Nickname); nickname != "" {
		updates["nickname"] = nickname
	}
	if in.Avatar != "" {
		updates["avatar"] = in.Avatar
	}
	if in.Status != "" {
		updates["status"] = in.Status
	}
	if err := db.Model(&PlatformUser{}).Where("id = ?", userID).Updates(updates).Error; err != nil {
		return core.Internal(err)
	}
	if in.Status == "disabled" {
		s.sessions.RevokeSubject(ctx, core.SubjectPlatform, userID)
	}
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, "", actorType, actorID, "iam", "platform_user.update", "platform_user:"+userID)
	return nil
}

// ResetPlatformUserPassword 重置管理员密码并吊销其现有会话。
func (s *Service) ResetPlatformUserPassword(ctx context.Context, userID, password string) error {
	if len(password) < 6 || len(password) > 64 {
		return core.BadRequest("密码长度需为 6-64 位")
	}
	db := s.platformDB(ctx)
	var user PlatformUser
	if err := db.Where("id = ?", userID).First(&user).Error; err != nil {
		return core.NotFound("管理员不存在")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return core.Internal(err)
	}
	if err := db.Model(&PlatformUser{}).Where("id = ?", userID).
		Updates(map[string]any{"password_hash": hash, "updated_at": time.Now().UTC()}).Error; err != nil {
		return core.Internal(err)
	}
	s.sessions.RevokeSubject(ctx, core.SubjectPlatform, userID)
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, "", actorType, actorID, "iam", "platform_user.reset_password", "platform_user:"+userID)
	return nil
}

// DeletePlatformUser 删除管理员。
func (s *Service) DeletePlatformUser(ctx context.Context, userID string) error {
	if userID == s.currentPlatformUserID(ctx) {
		return core.BadRequest("不能删除当前登录账号")
	}
	db := s.platformDB(ctx)
	var user PlatformUser
	if err := db.Where("id = ?", userID).First(&user).Error; err != nil {
		return core.NotFound("管理员不存在")
	}
	if user.Status == "active" {
		var active int64
		if err := db.Model(&PlatformUser{}).Where("status = ?", "active").Count(&active).Error; err != nil {
			return core.Internal(err)
		}
		if active <= 1 {
			return core.BadRequest("至少保留一个启用的管理员")
		}
	}
	if err := db.Delete(&PlatformUser{}, "id = ?", userID).Error; err != nil {
		return core.Internal(err)
	}
	s.sessions.RevokeSubject(ctx, core.SubjectPlatform, userID)
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, "", actorType, actorID, "iam", "platform_user.delete", "platform_user:"+userID)
	return nil
}
