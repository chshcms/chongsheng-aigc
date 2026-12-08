package tenant

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

var domainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// SiteView 站点（租户）对外的站点资料。
type SiteView struct {
	ID            string `json:"id"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	Title         string `json:"title"`
	Logo          string `json:"logo"`
	Description   string `json:"description"`
	ThemeColor    string `json:"themeColor"`
	ICPFiling     string `json:"icpFiling"`
	PoliceFiling  string `json:"policeFiling"`
	Announcement  string `json:"announcement"`
	AIMode        string `json:"aiMode"`
	Status        string `json:"status"`
	AllowRegister bool   `json:"allowRegister"`
	RegisterType  string `json:"registerType"`
	// ShowUnreadBadge 顶部导航消息是否展示未读数，默认 true。
	ShowUnreadBadge bool `json:"showUnreadBadge"`
	// Agreements 站点协议列表，C 端登录注册页展示并勾选同意。
	Agreements []Agreement `json:"agreements"`
	// FAQs 站点常见问题，C 端常见问题页展示。
	FAQs []SiteFAQ `json:"faqs"`
	// Support 客服信息，C 端「联系我们」页展示。
	Support SiteSupport `json:"support"`
	// Invite 邀请有礼配置，C 端邀请页展示奖励规则。
	Invite InviteConfig `json:"invite"`
	// VerifyCodeRequired 当前注册方式是否已开启验证码（短信/邮箱通道启用）。
	VerifyCodeRequired bool `json:"verifyCodeRequired"`
	// VerifyCodeChannel 验证码通道：sms / email，未开启时为空。
	VerifyCodeChannel string       `json:"verifyCodeChannel"`
	Domains           []DomainInfo `json:"domains"`
}

// DomainInfo 站点域名视图。
type DomainInfo struct {
	Domain   string `json:"domain"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

// SiteInput 站点资料更新入参。
type SiteInput struct {
	Name          *string
	Title         *string
	Logo          *string
	Description   *string
	ThemeColor    *string
	ICPFiling     *string
	PoliceFiling  *string
	Announcement  *string
	AllowRegister *bool
	AllowGuest    *bool
	// ShowUnreadBadge 顶部导航消息是否展示未读数，nil 表示不修改。
	ShowUnreadBadge *bool
	Agreements      *[]Agreement
	FAQs            *[]SiteFAQ
	Support         *SiteSupport
}

// SiteSupport 站点客服信息，C 端「联系我们」与帮助中心展示。
type SiteSupport struct {
	Phone    string `json:"phone"`
	Email    string `json:"email"`
	Wechat   string `json:"wechat"`
	WeChatQr string `json:"wechatQr"`
	QQ       string `json:"qq"`
	WorkTime string `json:"workTime"`
}

// normalizeSupport 清洗客服信息：去首尾空格并限制长度。
func normalizeSupport(in SiteSupport) (SiteSupport, error) {
	out := SiteSupport{
		Phone:    strings.TrimSpace(in.Phone),
		Email:    strings.TrimSpace(in.Email),
		Wechat:   strings.TrimSpace(in.Wechat),
		WeChatQr: strings.TrimSpace(in.WeChatQr),
		QQ:       strings.TrimSpace(in.QQ),
		WorkTime: strings.TrimSpace(in.WorkTime),
	}
	if len(out.Phone) > 50 || len(out.Email) > 120 || len(out.Wechat) > 80 || len(out.WeChatQr) > 512 || len(out.QQ) > 40 || len(out.WorkTime) > 100 {
		return SiteSupport{}, core.BadRequest("客服信息过长")
	}
	return out, nil
}

// SiteFAQ 站点常见问题条目。
type SiteFAQ struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

const maxSiteFAQs = 100

// normalizeFAQs 清洗常见问题：去空项、校验长度与数量。
func normalizeFAQs(in []SiteFAQ) ([]SiteFAQ, error) {
	out := make([]SiteFAQ, 0, len(in))
	for _, item := range in {
		question := strings.TrimSpace(item.Question)
		answer := strings.TrimSpace(item.Answer)
		if question == "" && answer == "" {
			continue
		}
		if question == "" {
			return nil, core.BadRequest("问题不能为空")
		}
		if len(answer) > 5000 {
			return nil, core.BadRequest("答案过长，单条不超过 5000 字")
		}
		out = append(out, SiteFAQ{Question: question, Answer: answer})
		if len(out) > maxSiteFAQs {
			return nil, core.BadRequest("常见问题不能超过 100 条")
		}
	}
	return out, nil
}

// siteFAQs 返回站点常见问题，未配置时返回空列表。
func siteFAQs(cfg SiteConfig) []SiteFAQ {
	if len(cfg.FAQs) == 0 {
		return []SiteFAQ{}
	}
	return cfg.FAQs
}

func decodeSiteConfig(raw string) SiteConfig {
	cfg := SiteConfig{AllowRegister: true}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	return cfg
}

func (s *Service) loadSite(ctx context.Context, tenantID string) (*Tenant, []Domain, error) {
	if strings.TrimSpace(tenantID) == "" {
		return nil, nil, core.TenantRequired()
	}
	var t Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("id = ?", tenantID).First(&t).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, core.NotFound("站点不存在")
		}
		return nil, nil, core.Internal(err)
	}
	var domains []Domain
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("tenant_id = ?", t.ID).
		Order("is_primary DESC, created_at ASC").Find(&domains).Error; err != nil {
		return nil, nil, core.Internal(err)
	}
	return &t, domains, nil
}

func toSiteView(t *Tenant, domains []Domain) *SiteView {
	cfg := decodeSiteConfig(t.SiteConfigRaw)
	title := t.SiteTitle
	if title == "" {
		title = t.Name
	}
	regType := firstNonEmpty(cfg.RegisterType, RegisterTypePhone)
	channel, _ := verifyChannelOf(cfg, regType)
	showUnread := true
	if cfg.ShowUnreadBadge != nil {
		showUnread = *cfg.ShowUnreadBadge
	}
	out := &SiteView{
		ID: t.ID, Code: t.Code, Name: t.Name, Title: title, Logo: firstNonEmpty(t.SiteLogo, t.Logo),
		Description: t.SiteDesc, ThemeColor: firstNonEmpty(t.ThemeColor, "#2f6bff"),
		ICPFiling: t.ICPFiling, PoliceFiling: t.PoliceFiling, Announcement: t.Announcement, AIMode: t.AIMode, Status: t.Status,
		AllowRegister: cfg.AllowRegister, RegisterType: regType, ShowUnreadBadge: showUnread,
		Agreements: siteAgreements(cfg), FAQs: siteFAQs(cfg), Support: cfg.Support, VerifyCodeRequired: channel != "", VerifyCodeChannel: channel,
		Invite:  cfg.Invite,
		Domains: make([]DomainInfo, 0, len(domains)),
	}
	for _, d := range domains {
		out.Domains = append(out.Domains, DomainInfo{Domain: d.Domain, Primary: d.Primary, Verified: d.Verified})
	}
	return out
}

// Site 返回当前请求上下文对应的站点资料。
func (s *Service) Site(ctx context.Context) (*SiteView, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return nil, core.TenantRequired()
	}
	t, domains, err := s.loadSite(ctx, tc.ID)
	if err != nil {
		return nil, err
	}
	return toSiteView(t, domains), nil
}

// GetSite 按租户 ID 读取站点资料（平台侧）。
func (s *Service) GetSite(ctx context.Context, tenantID string) (*SiteView, error) {
	t, domains, err := s.loadSite(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	return toSiteView(t, domains), nil
}

// UpdateSite 更新站点资料。
func (s *Service) UpdateSite(ctx context.Context, tenantID string, in SiteInput) (*SiteView, error) {
	t, _, err := s.loadSite(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	updates := map[string]any{"updated_at": nowUTC()}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return nil, core.BadRequest("站点名称不能为空")
		}
		updates["name"] = name
	}
	if in.Title != nil {
		updates["site_title"] = strings.TrimSpace(*in.Title)
	}
	if in.Logo != nil {
		updates["site_logo"] = strings.TrimSpace(*in.Logo)
	}
	if in.Description != nil {
		updates["site_desc"] = strings.TrimSpace(*in.Description)
	}
	if in.ThemeColor != nil {
		updates["theme_color"] = strings.TrimSpace(*in.ThemeColor)
	}
	if in.ICPFiling != nil {
		updates["icp_filing"] = strings.TrimSpace(*in.ICPFiling)
	}
	if in.PoliceFiling != nil {
		updates["police_filing"] = strings.TrimSpace(*in.PoliceFiling)
	}
	if in.Announcement != nil {
		updates["announcement"] = strings.TrimSpace(*in.Announcement)
	}
	if in.AllowRegister != nil || in.AllowGuest != nil || in.Agreements != nil || in.FAQs != nil || in.Support != nil || in.ShowUnreadBadge != nil {
		cfg := decodeSiteConfig(t.SiteConfigRaw)
		if in.Support != nil {
			support, err := normalizeSupport(*in.Support)
			if err != nil {
				return nil, err
			}
			cfg.Support = support
		}
		if in.AllowRegister != nil {
			cfg.AllowRegister = *in.AllowRegister
		}
		if in.AllowGuest != nil {
			cfg.AllowGuest = *in.AllowGuest
		}
		if in.ShowUnreadBadge != nil {
			cfg.ShowUnreadBadge = in.ShowUnreadBadge
		}
		if in.FAQs != nil {
			faqs, err := normalizeFAQs(*in.FAQs)
			if err != nil {
				return nil, err
			}
			cfg.FAQs = faqs
		}
		if in.Agreements != nil {
			agreements, err := normalizeAgreements(*in.Agreements)
			if err != nil {
				return nil, err
			}
			cfg.Agreements = agreements
			// 统一迁移到协议列表后清空早期单协议字段。
			cfg.TermsContent = ""
			cfg.PrivacyContent = ""
		}
		raw, err := json.Marshal(cfg)
		if err != nil {
			return nil, core.Internal(err)
		}
		updates["site_config_json"] = string(raw)
	}
	if err := s.db.WithContext(core.WithPlatform(ctx)).Model(&Tenant{}).Where("id = ?", tenantID).Updates(updates).Error; err != nil {
		return nil, core.Internal(err)
	}
	return s.GetSite(ctx, tenantID)
}

// WatermarkView 水印配置视图，未配置时返回默认值。
type WatermarkView struct {
	ExplicitEnabled bool   `json:"explicitEnabled"`
	ExplicitText    string `json:"explicitText"`
	ImplicitEnabled bool   `json:"implicitEnabled"`
	MemberShow      bool   `json:"memberShow"`
	CloseScope      string `json:"closeScope"`
}

// WatermarkCloseScopes C 端可关闭显示水印的范围。
const (
	WatermarkCloseAll    = "all"
	WatermarkCloseMember = "member"
)

const defaultWatermarkText = "AI生成"

func toWatermarkView(cfg WatermarkConfig) WatermarkView {
	// 未配置过水印时按合规默认值返回：显示水印与隐式水印均开启。
	explicit := true
	if cfg.ExplicitEnabled != nil {
		explicit = *cfg.ExplicitEnabled
	}
	implicit := true
	if cfg.ImplicitEnabled != nil {
		implicit = *cfg.ImplicitEnabled
	}
	show := true
	if cfg.MemberShow != nil {
		show = *cfg.MemberShow
	}
	scope := cfg.CloseScope
	if scope != WatermarkCloseAll {
		scope = WatermarkCloseMember
	}
	text := strings.TrimSpace(cfg.ExplicitText)
	if text == "" {
		text = defaultWatermarkText
	}
	return WatermarkView{
		ExplicitEnabled: explicit,
		ExplicitText:    text,
		ImplicitEnabled: implicit,
		MemberShow:      show,
		CloseScope:      scope,
	}
}

// GetWatermark 读取当前租户的 AI 合规水印配置。
func (s *Service) GetWatermark(ctx context.Context) (*WatermarkView, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return nil, core.TenantRequired()
	}
	var t Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("id = ?", tc.ID).First(&t).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toWatermarkView(decodeSiteConfig(t.SiteConfigRaw).Watermark)
	return &view, nil
}

// WatermarkInput 水印配置保存入参。
type WatermarkInput struct {
	ExplicitEnabled bool   `json:"explicitEnabled"`
	ExplicitText    string `json:"explicitText"`
	ImplicitEnabled bool   `json:"implicitEnabled"`
	MemberShow      bool   `json:"memberShow"`
	CloseScope      string `json:"closeScope"`
}

// UpdateWatermark 保存当前租户的 AI 合规水印配置。
func (s *Service) UpdateWatermark(ctx context.Context, in WatermarkInput) (*WatermarkView, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return nil, core.TenantRequired()
	}
	var t Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("id = ?", tc.ID).First(&t).Error; err != nil {
		return nil, core.Internal(err)
	}
	text := strings.TrimSpace(in.ExplicitText)
	if len([]rune(text)) > 100 {
		return nil, core.BadRequest("水印内容不能超过 100 个字符")
	}
	if text == "" {
		text = defaultWatermarkText
	}
	scope := in.CloseScope
	if scope != WatermarkCloseAll {
		scope = WatermarkCloseMember
	}
	cfg := decodeSiteConfig(t.SiteConfigRaw)
	show, explicit, implicit := in.MemberShow, in.ExplicitEnabled, in.ImplicitEnabled
	cfg.Watermark = WatermarkConfig{
		ExplicitEnabled: &explicit,
		ExplicitText:    text,
		ImplicitEnabled: &implicit,
		MemberShow:      &show,
		CloseScope:      scope,
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, core.Internal(err)
	}
	if err := s.db.WithContext(core.WithPlatform(ctx)).Model(&Tenant{}).Where("id = ?", tc.ID).
		Updates(map[string]any{"site_config_json": string(raw), "updated_at": nowUTC()}).Error; err != nil {
		return nil, core.Internal(err)
	}
	return s.GetWatermark(ctx)
}

// AllowEndUserRegister 当前站点的 C 端注册开关。
func (s *Service) AllowEndUserRegister(ctx context.Context) (bool, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return false, core.TenantRequired()
	}
	var t Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("id = ?", tc.ID).First(&t).Error; err != nil {
		return false, core.Internal(err)
	}
	return decodeSiteConfig(t.SiteConfigRaw).AllowRegister, nil
}

// ListDomains 站点域名列表。
func (s *Service) ListDomains(ctx context.Context, tenantID string) ([]Domain, error) {
	if tenantID == "" {
		tc := core.TenantFrom(ctx)
		if tc == nil {
			return nil, core.TenantRequired()
		}
		tenantID = tc.ID
	}
	var rows []Domain
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("tenant_id = ?", tenantID).
		Order("is_primary DESC, created_at ASC").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	return rows, nil
}

// DomainInput 域名创建/更新入参。
type DomainInput struct {
	Domain  string
	Type    string
	Primary bool
	Remark  string
	Verify  *bool
}

func normalizeDomain(raw string) string {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	if idx := strings.IndexAny(d, "/:"); idx >= 0 {
		d = d[:idx]
	}
	return strings.TrimSuffix(d, ".")
}

// 自动生成的站点子域名标记，用于泛域名后缀变更时识别并更新。
const (
	autoDomainType   = "sub"
	autoDomainRemark = "系统自动生成"
)

// normalizeWildcard 归一化泛域名后缀，支持 example.com、*.example.com、.example.com 等写法。
func normalizeWildcard(raw string) string {
	d := normalizeDomain(raw)
	d = strings.TrimPrefix(d, "*.")
	d = strings.TrimPrefix(d, ".")
	return strings.TrimSuffix(d, ".")
}

// ensureAutoDomain 为站点生成或更新「编码.泛域名后缀」的自动子域名。
func (s *Service) ensureAutoDomain(ctx context.Context, t *Tenant, suffix string) error {
	suffix = normalizeWildcard(suffix)
	if suffix == "" {
		return nil
	}
	desired := t.Code + "." + suffix
	db := s.db.WithContext(core.WithPlatform(ctx))
	var current Domain
	err := db.Where("tenant_id = ? AND type = ? AND remark = ?", t.ID, autoDomainType, autoDomainRemark).
		First(&current).Error
	if err == nil {
		if current.Domain == desired {
			return nil
		}
		taken, err := s.domainTaken(ctx, desired, current.ID)
		if err != nil || taken {
			return err
		}
		if err := db.Model(&Domain{}).Where("id = ?", current.ID).
			Updates(map[string]any{"domain": desired, "updated_at": nowUTC()}).Error; err != nil {
			return core.Internal(err)
		}
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return core.Internal(err)
	}
	taken, err := s.domainTaken(ctx, desired, "")
	if err != nil || taken {
		return err
	}
	count, err := s.countDomains(ctx, t.ID)
	if err != nil {
		return err
	}
	primary := count == 0
	row := &Domain{
		ID: core.NewID(), TenantID: t.ID, Domain: desired, Type: autoDomainType,
		Primary: primary, Verified: true, Remark: autoDomainRemark,
		CreatedAt: nowUTC(), UpdatedAt: nowUTC(),
	}
	if primary {
		if err := db.Model(&Domain{}).Where("tenant_id = ?", t.ID).Update("is_primary", false).Error; err != nil {
			return core.Internal(err)
		}
	}
	if err := db.Create(row).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// removeAutoDomains 切回编码区分时清理系统自动生成的子域名，并为剩余域名补齐主域名标记。
func (s *Service) removeAutoDomains(ctx context.Context) error {
	db := s.db.WithContext(core.WithPlatform(ctx))
	var rows []Domain
	if err := db.Where("type = ? AND remark = ?", autoDomainType, autoDomainRemark).Find(&rows).Error; err != nil {
		return core.Internal(err)
	}
	if len(rows) == 0 {
		return nil
	}
	if err := db.Where("type = ? AND remark = ?", autoDomainType, autoDomainRemark).Delete(&Domain{}).Error; err != nil {
		return core.Internal(err)
	}
	tenantIDs := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		tenantIDs[row.TenantID] = struct{}{}
	}
	for tenantID := range tenantIDs {
		var remain []Domain
		if err := db.Where("tenant_id = ?", tenantID).Order("created_at ASC").Find(&remain).Error; err != nil {
			return core.Internal(err)
		}
		hasPrimary := false
		for _, d := range remain {
			if d.Primary {
				hasPrimary = true
				break
			}
		}
		if len(remain) > 0 && !hasPrimary {
			if err := db.Model(&Domain{}).Where("id = ?", remain[0].ID).Update("is_primary", true).Error; err != nil {
				return core.Internal(err)
			}
		}
	}
	return nil
}

func (s *Service) domainTaken(ctx context.Context, domain, excludeID string) (bool, error) {
	q := s.db.WithContext(core.WithPlatform(ctx)).Model(&Domain{}).Where("domain = ?", domain)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, core.Internal(err)
	}
	return count > 0, nil
}

// syncAutoDomains 为所有站点同步自动子域名。
func (s *Service) syncAutoDomains(ctx context.Context, suffix string) error {
	suffix = normalizeWildcard(suffix)
	if suffix == "" {
		return nil
	}
	var tenants []Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Find(&tenants).Error; err != nil {
		return core.Internal(err)
	}
	for i := range tenants {
		if err := s.ensureAutoDomain(ctx, &tenants[i], suffix); err != nil {
			return err
		}
	}
	return nil
}

// AddDomain 绑定域名。
func (s *Service) AddDomain(ctx context.Context, tenantID string, in DomainInput) (*Domain, error) {
	if tenantID == "" {
		tc := core.TenantFrom(ctx)
		if tc == nil {
			return nil, core.TenantRequired()
		}
		tenantID = tc.ID
	}
	if _, _, err := s.loadSite(ctx, tenantID); err != nil {
		return nil, err
	}
	domain := normalizeDomain(in.Domain)
	if !domainPattern.MatchString(domain) {
		return nil, core.BadRequest("域名格式不正确，请填写如 ai.example.com")
	}
	var exists int64
	if err := s.db.WithContext(core.WithPlatform(ctx)).Model(&Domain{}).Where("domain = ?", domain).Count(&exists).Error; err != nil {
		return nil, core.Internal(err)
	}
	if exists > 0 {
		return nil, core.Conflict("该域名已被绑定")
	}
	count, err := s.countDomains(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	primary := in.Primary || count == 0
	typ := in.Type
	if typ == "" {
		typ = "custom"
	}
	now := nowUTC()
	row := &Domain{
		ID: core.NewID(), TenantID: tenantID, Domain: domain, Type: typ,
		Primary: primary, Remark: strings.TrimSpace(in.Remark), CreatedAt: now, UpdatedAt: now,
	}
	if primary {
		_ = s.db.WithContext(core.WithPlatform(ctx)).Model(&Domain{}).Where("tenant_id = ?", tenantID).
			Update("is_primary", false).Error
	}
	if err := s.db.WithContext(core.WithPlatform(ctx)).Create(row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return row, nil
}

func (s *Service) countDomains(ctx context.Context, tenantID string) (int64, error) {
	var count int64
	if err := s.db.WithContext(core.WithPlatform(ctx)).Model(&Domain{}).Where("tenant_id = ?", tenantID).Count(&count).Error; err != nil {
		return 0, core.Internal(err)
	}
	return count, nil
}

// UpdateDomain 更新域名主域名/备注/验证状态。
func (s *Service) UpdateDomain(ctx context.Context, id string, in DomainInput) (*Domain, error) {
	var row Domain
	db := s.db.WithContext(core.WithPlatform(ctx))
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("域名不存在")
		}
		return nil, core.Internal(err)
	}
	updates := map[string]any{"updated_at": nowUTC()}
	if in.Remark != "" {
		updates["remark"] = strings.TrimSpace(in.Remark)
	}
	if in.Type != "" {
		updates["type"] = in.Type
	}
	if in.Verify != nil {
		updates["verified"] = *in.Verify
	}
	if in.Primary {
		if err := db.Model(&Domain{}).Where("tenant_id = ?", row.TenantID).Update("is_primary", false).Error; err != nil {
			return nil, core.Internal(err)
		}
		updates["is_primary"] = true
	}
	if err := db.Model(&Domain{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, core.Internal(err)
	}
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &row, nil
}

// DeleteDomain 解绑域名。
func (s *Service) DeleteDomain(ctx context.Context, id string) error {
	var row Domain
	db := s.db.WithContext(core.WithPlatform(ctx))
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("域名不存在")
		}
		return core.Internal(err)
	}
	// 系统自动分配的域名为站点访问入口，不允许解绑。
	if row.Type == autoDomainType && row.Remark == autoDomainRemark {
		return core.BadRequest("系统自动分配的域名不可解绑")
	}
	if err := db.Delete(&Domain{}, "id = ?", id).Error; err != nil {
		return core.Internal(err)
	}
	if row.Primary {
		var next Domain
		if err := db.Where("tenant_id = ?", row.TenantID).Order("created_at ASC").First(&next).Error; err == nil {
			_ = db.Model(&Domain{}).Where("id = ?", next.ID).Updates(map[string]any{"is_primary": true, "updated_at": nowUTC()}).Error
		}
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
