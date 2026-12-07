package tenant

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

func nowUTC() time.Time { return time.Now().UTC() }

// DefaultAdminPassword 开户时未指定密码的初始密码。
const DefaultAdminPassword = "Admin@123456"

// 平台租户设置：到期宽限、租户区分方式、泛域名后缀与平台客服信息。
const (
	SettingExpireGraceDays = "tenant_expire_grace_days"
	SettingResolveMode     = "tenant_resolve_mode"
	SettingWildcardDomain  = "tenant_wildcard_domain"
	SettingSupportWechatQR = "platform_support_wechat_qr"
	SettingSupportPhone    = "platform_support_phone"
	DefaultGraceDays       = 7
	DefaultTenantDays      = 30
	expiringWindow         = 7 * 24 * time.Hour
)

// 租户区分方式：编码区分使用站点编码，域名区分使用泛域名子域名/独立域名。
const (
	ResolveModeCode   = "code"
	ResolveModeDomain = "domain"
)

// TenantSettings 平台租户设置。
type TenantSettings struct {
	GraceDays       int    `json:"graceDays"`
	ResolveMode     string `json:"resolveMode"`
	WildcardDomain  string `json:"wildcardDomain"`
	SupportWechatQR string `json:"supportWechatQr"`
	SupportPhone    string `json:"supportPhone"`
}

// SettingsInput 平台租户设置入参。
type SettingsInput struct {
	GraceDays       int
	ResolveMode     string
	WildcardDomain  string
	SupportWechatQR string
	SupportPhone    string
}

// 到期状态。
const (
	ExpireNormal   = "normal"
	ExpireExpiring = "expiring"
	ExpireGrace    = "grace"
	ExpireExpired  = "expired"
)

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

// Provisioner 开户执行器：建库/建 Schema、执行迁移、初始化管理员。
type Provisioner interface {
	Provision(ctx context.Context, t *Tenant, adminPhone, adminPassword string) (schemaName, dsnEnc string, err error)
	// Deprovision 释放租户独占的 Schema/数据库资源；shared 模式为空实现。
	Deprovision(ctx context.Context, t *Tenant) error
}

// AppProvisioner 站点应用开通执行器（由 app 模块装配，避免包依赖环）。
type AppProvisioner interface {
	GrantApps(ctx context.Context, tenantID string, appIDs []string) error
}

// BillingSnapshot 站点当前的套餐与钱包余额。
type BillingSnapshot struct {
	PlanName string
	Balance  *float64
}

// BillingTarget 需要读取计费数据的站点及其数据库路由信息。
type BillingTarget struct {
	ID         string
	Mode       string
	SchemaName string
	DSN        string
}

// BillingProvider 站点计费快照提供方（由 billing 模块装配，避免包依赖环）。
type BillingProvider interface {
	TenantBillingSnapshot(ctx context.Context, targets []BillingTarget) (map[string]BillingSnapshot, error)
}

// Service 租户领域服务。
type Service struct {
	db             *gorm.DB
	cipher         *core.Cipher
	provisioner    Provisioner
	appProvisioner AppProvisioner
	billing        BillingProvider

	mu            sync.RWMutex
	graceDays     int
	graceCachedAt time.Time
}

func NewService(db *gorm.DB, cipher *core.Cipher) *Service {
	return &Service{db: db, cipher: cipher}
}

func (s *Service) SetProvisioner(p Provisioner) { s.provisioner = p }

// SetAppProvisioner 注入站点应用开通执行器。
func (s *Service) SetAppProvisioner(p AppProvisioner) { s.appProvisioner = p }

// SetBillingProvider 注入站点计费快照提供方。
func (s *Service) SetBillingProvider(p BillingProvider) { s.billing = p }

// GraceDays 读取平台配置的到期宽限天数，缺失或非法时回退为默认值。
func (s *Service) GraceDays(ctx context.Context) int {
	s.mu.RLock()
	if !s.graceCachedAt.IsZero() && time.Since(s.graceCachedAt) < time.Minute {
		days := s.graceDays
		s.mu.RUnlock()
		return days
	}
	s.mu.RUnlock()

	days := DefaultGraceDays
	var row Setting
	err := s.db.WithContext(core.WithPlatform(ctx)).Where(map[string]interface{}{"key": SettingExpireGraceDays}).First(&row).Error
	if err == nil {
		if v, e := strconv.Atoi(strings.TrimSpace(row.Value)); e == nil && v >= 0 && v <= 365 {
			days = v
		}
	}
	s.mu.Lock()
	s.graceDays = days
	s.graceCachedAt = time.Now()
	s.mu.Unlock()
	return days
}

// SetGraceDays 保存到期宽限天数并刷新本地缓存。
func (s *Service) SetGraceDays(ctx context.Context, days int) error {
	if days < 0 || days > 365 {
		return core.BadRequest("宽限天数需在 0-365 之间")
	}
	row := Setting{Key: SettingExpireGraceDays, Value: strconv.Itoa(days), UpdatedAt: nowUTC()}
	if err := s.db.WithContext(core.WithPlatform(ctx)).Save(&row).Error; err != nil {
		return core.Internal(err)
	}
	s.mu.Lock()
	s.graceDays = days
	s.graceCachedAt = time.Now()
	s.mu.Unlock()
	return nil
}

// Settings 读取平台租户设置，缺失时返回默认值。
func (s *Service) Settings(ctx context.Context) (TenantSettings, error) {
	out := TenantSettings{GraceDays: DefaultGraceDays, ResolveMode: ResolveModeCode}
	var rows []Setting
	keys := []string{SettingExpireGraceDays, SettingResolveMode, SettingWildcardDomain, SettingSupportWechatQR, SettingSupportPhone}
	// 用 map 条件让 GORM 按方言给 key 加引号，MySQL 中 key 是保留字。
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where(map[string]interface{}{"key": keys}).Find(&rows).Error; err != nil {
		return out, core.Internal(err)
	}
	for _, row := range rows {
		value := strings.TrimSpace(row.Value)
		switch row.Key {
		case SettingExpireGraceDays:
			if v, e := strconv.Atoi(value); e == nil && v >= 0 && v <= 365 {
				out.GraceDays = v
			}
		case SettingResolveMode:
			if value == ResolveModeCode || value == ResolveModeDomain {
				out.ResolveMode = value
			}
		case SettingWildcardDomain:
			out.WildcardDomain = value
		case SettingSupportWechatQR:
			out.SupportWechatQR = value
		case SettingSupportPhone:
			out.SupportPhone = value
		}
	}
	return out, nil
}

// SaveSettings 保存平台租户设置；域名模式下同步所有站点的自动子域名。
func (s *Service) SaveSettings(ctx context.Context, in SettingsInput) (TenantSettings, error) {
	mode := strings.TrimSpace(in.ResolveMode)
	if mode == "" {
		mode = ResolveModeCode
	}
	if mode != ResolveModeCode && mode != ResolveModeDomain {
		return TenantSettings{}, core.BadRequest("租户区分方式非法")
	}
	suffix := normalizeWildcard(in.WildcardDomain)
	if mode == ResolveModeDomain {
		if suffix == "" {
			return TenantSettings{}, core.BadRequest("请填写泛域名后缀")
		}
		if !domainPattern.MatchString(suffix) {
			return TenantSettings{}, core.BadRequest("泛域名后缀格式不正确，请填写如 example.com")
		}
	}
	if err := s.SetGraceDays(ctx, in.GraceDays); err != nil {
		return TenantSettings{}, err
	}
	supportQR := strings.TrimSpace(in.SupportWechatQR)
	supportPhone := strings.TrimSpace(in.SupportPhone)
	if len(supportQR) > 512 {
		return TenantSettings{}, core.BadRequest("客服二维码地址过长")
	}
	if len(supportPhone) > 32 {
		return TenantSettings{}, core.BadRequest("客服电话过长")
	}
	db := s.db.WithContext(core.WithPlatform(ctx))
	for key, value := range map[string]string{
		SettingResolveMode: mode, SettingWildcardDomain: suffix,
		SettingSupportWechatQR: supportQR, SettingSupportPhone: supportPhone,
	} {
		row := Setting{Key: key, Value: value, UpdatedAt: nowUTC()}
		if err := db.Save(&row).Error; err != nil {
			return TenantSettings{}, core.Internal(err)
		}
	}
	if mode == ResolveModeDomain {
		if err := s.syncAutoDomains(ctx, suffix); err != nil {
			return TenantSettings{}, err
		}
	} else if err := s.removeAutoDomains(ctx); err != nil {
		return TenantSettings{}, err
	}
	return s.Settings(ctx)
}

// decorate 计算租户到期状态，供列表与详情直接展示。
func decorate(list []Tenant, graceDays int) {
	now := nowUTC()
	for i := range list {
		t := &list[i]
		if t.ExpireAt == nil {
			t.ExpireState = ExpireNormal
			continue
		}
		if now.Before(*t.ExpireAt) {
			if t.ExpireAt.Sub(now) <= expiringWindow {
				t.ExpireState = ExpireExpiring
			} else {
				t.ExpireState = ExpireNormal
			}
			continue
		}
		until := t.ExpireAt.AddDate(0, 0, graceDays)
		t.GraceUntil = &until
		if now.After(until) {
			t.ExpireState = ExpireExpired
		} else {
			t.ExpireState = ExpireGrace
		}
	}
}

func (s *Service) ResolveByID(ctx context.Context, id string) (*core.TenantContext, error) {
	if id == "" {
		return nil, core.TenantRequired()
	}
	var t Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("id = ?", id).First(&t).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, core.NewError(core.CodeTenantNotFound, "租户不存在", 403)
		}
		return nil, core.Internal(err)
	}
	return s.toContext(ctx, &t)
}

func (s *Service) ResolveByCode(ctx context.Context, code string) (*core.TenantContext, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, core.TenantRequired()
	}
	var t Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("code = ?", code).First(&t).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, core.NewError(core.CodeTenantNotFound, "租户不存在", 403)
		}
		return nil, core.Internal(err)
	}
	return s.toContext(ctx, &t)
}

func (s *Service) ResolveByDomain(ctx context.Context, domain string) (*core.TenantContext, error) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" {
		return nil, core.TenantRequired()
	}
	var d Domain
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("domain = ?", domain).First(&d).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, core.NewError(core.CodeTenantNotFound, "域名未绑定租户", 403)
		}
		return nil, core.Internal(err)
	}
	return s.ResolveByID(ctx, d.TenantID)
}

func (s *Service) toContext(ctx context.Context, t *Tenant) (*core.TenantContext, error) {
	switch t.Status {
	case StatusActive, StatusProvisioning:
	case StatusSuspended:
		return nil, core.NewError(core.CodeTenantNotFound, "租户已停用", 403)
	default:
		return nil, core.NewError(core.CodeTenantNotFound, "租户不可用", 403)
	}
	// 到期后仍有 graceDays 天宽限期，超过宽限期才不可用。
	if t.ExpireAt != nil {
		graceUntil := t.ExpireAt.AddDate(0, 0, s.GraceDays(ctx))
		if nowUTC().After(graceUntil) {
			return nil, core.NewError(core.CodeTenantNotFound, "租户已过期", 403)
		}
	}
	tc := &core.TenantContext{
		ID: t.ID, Code: t.Code, Name: t.Name,
		Mode: t.IsolationMode, AIMode: t.AIMode, DBKey: t.SchemaName,
	}
	if t.IsolationMode == ModeDatabase && t.DBDSNEnc != "" && s.cipher != nil {
		dsn, err := s.cipher.Decrypt(t.DBDSNEnc)
		if err != nil {
			return nil, core.Internal(fmt.Errorf("decrypt tenant dsn: %w", err))
		}
		tc.DSN = dsn
	}
	return tc, nil
}

// CreateInput 开户入参。
type CreateInput struct {
	Code          string
	Name          string
	IsolationMode string
	AIMode        string
	ContactName   string
	ContactPhone  string
	AdminPhone    string
	AdminEmail    string
	AdminPassword string
	ExpireAt      *time.Time
	AppIDs        []string
}

// Create 创建租户并同步执行开户任务；失败时租户保留为 failed 便于重试。
func (s *Service) Create(ctx context.Context, in CreateInput) (*Tenant, error) {
	in.Code = strings.ToLower(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	if !codePattern.MatchString(in.Code) {
		return nil, core.BadRequest("租户编码需以小写字母开头，仅含小写字母、数字与中划线，长度 2-32")
	}
	if in.Name == "" {
		return nil, core.BadRequest("租户名称不能为空")
	}
	if in.IsolationMode == "" {
		in.IsolationMode = ModeShared
	}
	if in.AIMode != AIModePlatform && in.AIMode != AIModeBYOK {
		return nil, core.BadRequest("aiMode 必须为 platform 或 byok")
	}
	switch in.IsolationMode {
	case ModeShared, ModeSchema, ModeDatabase:
	default:
		return nil, core.BadRequest("isolationMode 非法")
	}
	if s.provisioner == nil {
		return nil, core.Internal(fmt.Errorf("tenant provisioner is not configured"))
	}

	platformCtx := core.WithPlatform(ctx)
	var exists int64
	if err := s.db.WithContext(platformCtx).Model(&Tenant{}).Where("code = ?", in.Code).Count(&exists).Error; err != nil {
		return nil, core.Internal(err)
	}
	if exists > 0 {
		return nil, core.Conflict("租户编码已存在")
	}

	if in.AdminPhone == "" && in.AdminEmail == "" {
		in.AdminEmail = "admin@" + in.Code + ".local"
	}
	if in.AdminPassword == "" {
		in.AdminPassword = DefaultAdminPassword
	}

	now := nowUTC()
	expireAt := in.ExpireAt
	if expireAt == nil {
		defaultExpire := now.AddDate(0, 0, DefaultTenantDays)
		expireAt = &defaultExpire
	} else if !expireAt.After(now) {
		return nil, core.BadRequest("到期时间必须晚于当前时间")
	}
	t := &Tenant{
		ID:            core.NewID(),
		Code:          in.Code,
		Name:          in.Name,
		IsolationMode: in.IsolationMode,
		AIMode:        in.AIMode,
		ContactName:   in.ContactName,
		ContactPhone:  in.ContactPhone,
		Status:        StatusProvisioning,
		ExpireAt:      expireAt,
		QuotaJSON:     "{}",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if in.IsolationMode == ModeSchema {
		t.SchemaName = SchemaName(in.Code)
	}
	if err := s.db.WithContext(platformCtx).Create(t).Error; err != nil {
		return nil, core.Internal(err)
	}

	schemaName, dsnEnc, err := s.provisioner.Provision(ctx, t, in.AdminPhone, in.AdminPassword)
	if err != nil {
		_ = s.db.WithContext(platformCtx).Model(&Tenant{}).Where("id = ?", t.ID).
			Updates(map[string]any{"status": "failed", "updated_at": nowUTC()}).Error
		return nil, core.Internal(fmt.Errorf("开户失败: %w", err))
	}

	updates := map[string]any{
		"status":     StatusActive,
		"updated_at": nowUTC(),
	}
	if schemaName != "" {
		updates["schema_name"] = schemaName
		t.SchemaName = schemaName
	}
	if dsnEnc != "" {
		updates["db_dsn_enc"] = dsnEnc
		t.DBDSNEnc = dsnEnc
	}
	if err := s.db.WithContext(platformCtx).Model(&Tenant{}).Where("id = ?", t.ID).Updates(updates).Error; err != nil {
		return nil, core.Internal(err)
	}
	t.Status = StatusActive
	if s.appProvisioner != nil {
		if err := s.appProvisioner.GrantApps(ctx, t.ID, in.AppIDs); err != nil {
			return nil, core.Internal(fmt.Errorf("开通站点应用失败: %w", err))
		}
	}
	// 域名模式下自动生成站点子域名；失败不阻断开户，可在保存系统设置时重新同步。
	if settings, err := s.Settings(ctx); err == nil && settings.ResolveMode == ResolveModeDomain {
		_ = s.ensureAutoDomain(ctx, t, settings.WildcardDomain)
	}
	rows := []Tenant{*t}
	decorate(rows, s.GraceDays(ctx))
	s.attachPrimaryDomains(ctx, rows)
	t.ExpireState, t.GraceUntil = rows[0].ExpireState, rows[0].GraceUntil
	return t, nil
}

// Renew 为站点续期（设置新的到期时间）。
func (s *Service) Renew(ctx context.Context, id string, expireAt time.Time) error {
	if !expireAt.After(nowUTC()) {
		return core.BadRequest("新到期时间必须晚于当前时间")
	}
	res := s.db.WithContext(core.WithPlatform(ctx)).Model(&Tenant{}).Where("id = ?", id).
		Updates(map[string]any{"expire_at": expireAt.UTC(), "updated_at": nowUTC()})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("租户不存在")
	}
	return nil
}

// SchemaName 生成租户 schema 名。
func SchemaName(code string) string {
	return "t_" + strings.ReplaceAll(code, "-", "_")
}

// Resume 恢复已停用租户。
func (s *Service) Resume(ctx context.Context, id string) error {
	res := s.db.WithContext(core.WithPlatform(ctx)).Model(&Tenant{}).
		Where("id = ? AND status = ?", id, StatusSuspended).
		Updates(map[string]any{"status": StatusActive, "updated_at": nowUTC()})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("租户不存在或当前状态不可恢复")
	}
	return nil
}

// Suspend 停用租户。
func (s *Service) Suspend(ctx context.Context, id string) error {
	res := s.db.WithContext(core.WithPlatform(ctx)).Model(&Tenant{}).Where("id = ?", id).
		Updates(map[string]any{"status": StatusSuspended, "updated_at": nowUTC()})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("租户不存在")
	}
	return nil
}

// Delete 删除租户：仅停用状态可删除，删除时一并清理域名绑定。
func (s *Service) Delete(ctx context.Context, id string) error {
	db := s.db.WithContext(core.WithPlatform(ctx))
	var row Tenant
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("租户不存在")
		}
		return core.Internal(err)
	}
	if row.Status != StatusSuspended {
		return core.BadRequest("仅停用的站点可以删除")
	}
	// 独立 Schema/数据库随站点删除一并释放；共享库业务数据保留。
	if row.IsolationMode != ModeShared && s.provisioner != nil {
		if err := s.provisioner.Deprovision(ctx, &row); err != nil {
			return core.Internal(fmt.Errorf("释放站点数据库资源失败: %w", err))
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ?", id).Delete(&Domain{}).Error; err != nil {
			return core.Internal(err)
		}
		if err := tx.Delete(&Tenant{}, "id = ?", id).Error; err != nil {
			return core.Internal(err)
		}
		return nil
	})
}

// Query 租户列表筛选条件。
type Query struct {
	core.PageQuery
	Status  string
	Keyword string
}

// List 分页查询租户。
func (s *Service) List(ctx context.Context, q Query) ([]Tenant, int64, error) {
	q.Normalize()
	db := s.db.WithContext(core.WithPlatform(ctx)).Model(&Tenant{})
	if q.Status != "" {
		db = db.Where("status = ?", q.Status)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		db = db.Where("code LIKE ? OR name LIKE ?", like, like)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var list []Tenant
	if err := db.Order("created_at DESC").Offset(q.Offset()).Limit(q.PageSize).Find(&list).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	decorate(list, s.GraceDays(ctx))
	s.attachPrimaryDomains(ctx, list)
	s.attachBilling(ctx, list)
	return list, total, nil
}

// attachBilling 为平台托管站点补充当前套餐与钱包余额。
func (s *Service) attachBilling(ctx context.Context, list []Tenant) {
	if s.billing == nil || len(list) == 0 {
		return
	}
	targets := make([]BillingTarget, 0, len(list))
	for i := range list {
		row := list[i]
		if row.AIMode != AIModePlatform {
			continue
		}
		target := BillingTarget{ID: row.ID, Mode: row.IsolationMode, SchemaName: row.SchemaName}
		if row.IsolationMode == ModeDatabase && row.DBDSNEnc != "" && s.cipher != nil {
			if dsn, err := s.cipher.Decrypt(row.DBDSNEnc); err == nil {
				target.DSN = dsn
			}
		}
		targets = append(targets, target)
	}
	if len(targets) == 0 {
		return
	}
	snapshots, err := s.billing.TenantBillingSnapshot(ctx, targets)
	if err != nil {
		return
	}
	for i := range list {
		snapshot, ok := snapshots[list[i].ID]
		if !ok {
			continue
		}
		list[i].PlanName = snapshot.PlanName
		list[i].Balance = snapshot.Balance
	}
}

// attachPrimaryDomains 为租户列表批量补充主域名（站点域名区分模式下展示）。
func (s *Service) attachPrimaryDomains(ctx context.Context, list []Tenant) {
	if len(list) == 0 {
		return
	}
	ids := make([]string, 0, len(list))
	for i := range list {
		ids = append(ids, list[i].ID)
	}
	var rows []Domain
	if err := s.db.WithContext(core.WithPlatform(ctx)).
		Where("tenant_id IN ?", ids).
		Order("is_primary DESC, created_at ASC").Find(&rows).Error; err != nil {
		return
	}
	primary := make(map[string]string, len(rows))
	for _, row := range rows {
		if _, ok := primary[row.TenantID]; !ok {
			primary[row.TenantID] = row.Domain
		}
	}
	for i := range list {
		list[i].PrimaryDomain = primary[list[i].ID]
	}
}

// Get 查询租户详情。
func (s *Service) Get(ctx context.Context, id string) (*Tenant, error) {
	var t Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("id = ?", id).First(&t).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, core.NotFound("租户不存在")
		}
		return nil, core.Internal(err)
	}
	rows := []Tenant{t}
	decorate(rows, s.GraceDays(ctx))
	s.attachBilling(ctx, rows)
	return &rows[0], nil
}

// SupportSnapshot 过期页展示所需的租户到期与平台客服信息。
type SupportSnapshot struct {
	TenantName      string     `json:"tenantName"`
	ExpireAt        *time.Time `json:"expireAt"`
	ExpireState     string     `json:"expireState"`
	GraceUntil      *time.Time `json:"graceUntil"`
	SupportWechatQr string     `json:"supportWechatQr"`
	SupportPhone    string     `json:"supportPhone"`
}

// SupportByCode 按租户编码读取到期状态与客服信息，不校验租户是否可用。
// 租户过期后后台接口会被统一拦截，过期页需要通过该公开信息展示到期时间与联系方式。
func (s *Service) SupportByCode(ctx context.Context, code string) (*SupportSnapshot, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, core.BadRequest("缺少租户编码")
	}
	var t Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("code = ?", code).First(&t).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("租户不存在")
		}
		return nil, core.Internal(err)
	}
	rows := []Tenant{t}
	decorate(rows, s.GraceDays(ctx))
	settings, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	return &SupportSnapshot{
		TenantName:      rows[0].Name,
		ExpireAt:        rows[0].ExpireAt,
		ExpireState:     rows[0].ExpireState,
		GraceUntil:      rows[0].GraceUntil,
		SupportWechatQr: settings.SupportWechatQR,
		SupportPhone:    settings.SupportPhone,
	}, nil
}

// Context 返回租户上下文（含解密后的独立库 DSN），供代管登录等平台侧操作使用。
func (s *Service) Context(ctx context.Context, id string) (*core.TenantContext, error) {
	t, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.toContext(ctx, t)
}

// PlatformContext 平台侧读取指定站点的数据库上下文，不校验站点状态与到期时间。
func (s *Service) PlatformContext(ctx context.Context, id string) (*core.TenantContext, error) {
	if id == "" {
		return nil, core.BadRequest("缺少租户 ID")
	}
	var t Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("id = ?", id).First(&t).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("租户不存在")
		}
		return nil, core.Internal(err)
	}
	tc := &core.TenantContext{
		ID: t.ID, Code: t.Code, Name: t.Name,
		Mode: t.IsolationMode, AIMode: t.AIMode, DBKey: t.SchemaName,
	}
	if t.IsolationMode == ModeDatabase && t.DBDSNEnc != "" && s.cipher != nil {
		dsn, err := s.cipher.Decrypt(t.DBDSNEnc)
		if err != nil {
			return nil, core.Internal(fmt.Errorf("decrypt tenant dsn: %w", err))
		}
		tc.DSN = dsn
	}
	return tc, nil
}

// ForEachTenantDB 遍历所有站点的数据库连接：shared 模式复用主库，schema/database 模式使用站点独立库。
// 用于跨租户的数据清理，例如应用彻底卸载时删除所有站点的安装与授权记录。
func (s *Service) ForEachTenantDB(ctx context.Context, fn func(tc *core.TenantContext, db *gorm.DB) error) error {
	var tenants []Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Find(&tenants).Error; err != nil {
		return core.Internal(err)
	}
	sharedDone := false
	for i := range tenants {
		t := tenants[i]
		if t.IsolationMode == "" || t.IsolationMode == ModeShared {
			if sharedDone {
				continue
			}
			sharedDone = true
			if err := fn(nil, s.db.WithContext(core.WithPlatform(ctx))); err != nil {
				return err
			}
			continue
		}
		tc, err := s.toContext(ctx, &t)
		if err != nil {
			return err
		}
		router := database.DefaultRouter()
		if router == nil {
			return core.Internal(fmt.Errorf("数据库路由未初始化"))
		}
		routed, err := router.For(tc)
		if err != nil {
			return core.Internal(err)
		}
		if err := fn(tc, routed.WithContext(ctx)); err != nil {
			return err
		}
	}
	return nil
}
