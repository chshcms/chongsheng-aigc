package iam

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"gorm.io/gorm"
)

// DemoPassword 演示账号初始密码。
const DemoPassword = "Admin@123456"

// SeedResult 种子数据摘要。
type SeedResult struct {
	PlatformUsername string
	TenantCode       string
	TenantAdmin      string
}

// SeedDemo 幂等写入演示数据：平台管理员 + 演示租户 + 租户管理员。
func SeedDemo(ctx context.Context, db *gorm.DB, tenantCode string) (*SeedResult, error) {
	if tenantCode == "" {
		tenantCode = "demo"
	}
	platformCtx := core.WithPlatform(ctx)
	now := time.Now().UTC()

	hash, err := HashPassword(DemoPassword)
	if err != nil {
		return nil, err
	}

	var platformUser PlatformUser
	err = db.WithContext(platformCtx).Where("username = ?", "admin").First(&platformUser).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		platformUser = PlatformUser{
			ID:           core.NewID(),
			Username:     "admin",
			PasswordHash: hash,
			Nickname:     "平台管理员",
			Status:       "active",
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := db.WithContext(platformCtx).Create(&platformUser).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	var t tenant.Tenant
	err = db.WithContext(platformCtx).Where("code = ?", tenantCode).First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		t = tenant.Tenant{
			ID:            core.NewID(),
			Code:          tenantCode,
			Name:          "演示站点",
			SiteTitle:     "演示 AI 创作站点",
			SiteDesc:      "一个开箱即用的 AI 创作站点示例",
			IsolationMode: tenant.ModeShared,
			AIMode:        tenant.AIModePlatform,
			Status:        tenant.StatusActive,
			QuotaJSON:     "{}",
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := db.WithContext(platformCtx).Create(&t).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	var account Account
	err = db.WithContext(platformCtx).Where("phone = ?", "13800000000").First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		account = Account{
			ID:           core.NewID(),
			Phone:        "13800000000",
			Email:        "demo@chongsheng.local",
			PasswordHash: hash,
			Nickname:     "站点管理员",
			Status:       "active",
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := db.WithContext(platformCtx).Create(&account).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	// 租户内数据写入只带租户上下文，不能叠加平台标记，否则会跳过 tenant_id 自动注入。
	tenantCtx := core.WithTenant(ctx, &core.TenantContext{
		ID: t.ID, Code: t.Code, Name: t.Name, Mode: t.IsolationMode, AIMode: t.AIMode,
	})

	var member Member
	err = db.WithContext(tenantCtx).Where("account_id = ?", account.ID).First(&member).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		member = Member{
			ID:        core.NewID(),
			AccountID: account.ID,
			Nickname:  "站点管理员",
			Status:    "active",
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := db.WithContext(tenantCtx).Create(&member).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	var role Role
	err = db.WithContext(tenantCtx).Where("code = ?", "admin").First(&role).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		role = Role{
			ID:        core.NewID(),
			Code:      "admin",
			Name:      "管理员",
			DataScope: "ALL",
			Builtin:   true,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := db.WithContext(tenantCtx).Create(&role).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	var rel MemberRole
	err = db.WithContext(tenantCtx).Where("member_id = ? AND role_id = ?", member.ID, role.ID).First(&rel).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		rel = MemberRole{MemberID: member.ID, RoleID: role.ID}
		if err := db.WithContext(tenantCtx).Create(&rel).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	for _, p := range []Permission{
		{Code: "platform:dashboard:view", Name: "平台工作台", Module: "platform", Type: "menu"},
		{Code: "admin:dashboard:view", Name: "站点工作台", Module: "iam", Type: "menu"},
	} {
		var count int64
		if err := db.WithContext(platformCtx).Model(&Permission{}).Where("code = ?", p.Code).Count(&count).Error; err != nil {
			return nil, err
		}
		if count == 0 {
			if err := db.WithContext(platformCtx).Create(&p).Error; err != nil {
				return nil, err
			}
		}
	}

	return &SeedResult{
		PlatformUsername: "admin",
		TenantCode:       t.Code,
		TenantAdmin:      "13800000000",
	}, nil
}

// SeedTenantInput 租户初始化入参。
type SeedTenantInput struct {
	TenantID      string
	TenantCode    string
	TenantName    string
	Mode          string
	AIMode        string
	AdminPhone    string
	AdminEmail    string
	AdminPassword string
	Permissions   []core.Permission
}

// SeedTenant 初始化租户基础数据：权限目录、内置角色、管理员成员。
func SeedTenant(ctx context.Context, db *gorm.DB, in SeedTenantInput) error {
	now := time.Now().UTC()
	platformCtx := core.WithPlatform(ctx)

	for _, p := range in.Permissions {
		var row Permission
		err := db.WithContext(platformCtx).Where("code = ?", p.Code).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			row = Permission{Code: p.Code, Name: p.Name, Module: p.Module, Type: p.Type}
			if err := db.WithContext(platformCtx).Create(&row).Error; err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if row.Name != p.Name || row.Module != p.Module || row.Type != p.Type {
			if err := db.WithContext(platformCtx).Model(&Permission{}).Where("code = ?", p.Code).
				Updates(map[string]any{"name": p.Name, "module": p.Module, "type": p.Type}).Error; err != nil {
				return err
			}
		}
	}

	tenantCtx := core.WithTenant(ctx, &core.TenantContext{
		ID: in.TenantID, Code: in.TenantCode, Name: in.TenantName, Mode: in.Mode, AIMode: in.AIMode,
	})

	roles := map[string]Role{}
	for _, spec := range []struct {
		code, name, scope string
	}{
		{"admin", "管理员", "ALL"},
		{"operator", "运营", "ALL"},
		{"viewer", "只读", "SELF"},
	} {
		role, err := ensureRole(db.WithContext(tenantCtx), spec.code, spec.name, spec.scope, now)
		if err != nil {
			return err
		}
		roles[spec.code] = role
	}

	operatorCodes := make([]string, 0, len(in.Permissions))
	viewerCodes := make([]string, 0, len(in.Permissions))
	for _, p := range in.Permissions {
		if p.Module == "platform" || strings.HasPrefix(p.Code, "tenant:") {
			continue
		}
		operatorCodes = append(operatorCodes, p.Code)
		if strings.HasSuffix(p.Code, ":list") || strings.HasSuffix(p.Code, ":read") || strings.HasSuffix(p.Code, ":view") {
			viewerCodes = append(viewerCodes, p.Code)
		}
	}
	if err := replaceRolePermissions(db.WithContext(tenantCtx), roles["operator"].ID, operatorCodes); err != nil {
		return err
	}
	if err := replaceRolePermissions(db.WithContext(tenantCtx), roles["viewer"].ID, viewerCodes); err != nil {
		return err
	}

	password := in.AdminPassword
	if password == "" {
		password = DemoPassword
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	var account Account
	q := db.WithContext(platformCtx)
	if in.AdminPhone != "" {
		q = q.Where("phone = ?", in.AdminPhone)
	} else {
		q = q.Where("email = ?", in.AdminEmail)
	}
	err = q.First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		account = Account{
			ID:           core.NewID(),
			Phone:        in.AdminPhone,
			Email:        in.AdminEmail,
			PasswordHash: hash,
			Nickname:     "站点管理员",
			Status:       "active",
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := db.WithContext(platformCtx).Create(&account).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if account.PasswordHash == "" {
		_ = db.WithContext(platformCtx).Model(&Account{}).Where("id = ?", account.ID).
			Update("password_hash", hash).Error
	}

	var member Member
	err = db.WithContext(tenantCtx).Where("account_id = ?", account.ID).First(&member).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		member = Member{
			ID:        core.NewID(),
			AccountID: account.ID,
			Nickname:  "站点管理员",
			Status:    "active",
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := db.WithContext(tenantCtx).Create(&member).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	var rel MemberRole
	err = db.WithContext(tenantCtx).Where("member_id = ? AND role_id = ?", member.ID, roles["admin"].ID).First(&rel).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if err := db.WithContext(tenantCtx).Create(&MemberRole{MemberID: member.ID, RoleID: roles["admin"].ID}).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return nil
}

func ensureRole(db *gorm.DB, code, name, scope string, now time.Time) (Role, error) {
	var role Role
	err := db.Where("code = ?", code).First(&role).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		role = Role{ID: core.NewID(), Code: code, Name: name, DataScope: scope, Builtin: true, CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&role).Error; err != nil {
			return Role{}, err
		}
		return role, nil
	}
	if err != nil {
		return Role{}, err
	}
	return role, nil
}

func replaceRolePermissions(db *gorm.DB, roleID string, codes []string) error {
	if err := db.Where("role_id = ?", roleID).Delete(&RolePermission{}).Error; err != nil {
		return err
	}
	for _, code := range codes {
		if err := db.Create(&RolePermission{RoleID: roleID, PermissionCode: code}).Error; err != nil {
			return err
		}
	}
	return nil
}
