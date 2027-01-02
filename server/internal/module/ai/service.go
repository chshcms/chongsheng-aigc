package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/infra/queue"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 队列任务类型。
const (
	TaskTypeImage        = "ai:image:generate"
	TaskTypeVideo        = "ai:video:generate"
	TaskTypeDigitalHuman = "ai:digital_human:generate"
)

// TenantLoader 按 ID 解析站点数据库上下文（由 bootstrap 注入 tenant 服务）。
// ForEachTenantDB 遍历所有站点数据源，供巡检覆盖独立 schema / 独立库租户。
type TenantLoader interface {
	PlatformContext(ctx context.Context, id string) (*core.TenantContext, error)
	ForEachTenantDB(ctx context.Context, fn func(tc *core.TenantContext, db *gorm.DB) error) error
}

// Service AI 网关领域服务。
type Service struct {
	db        *gorm.DB
	cipher    *core.Cipher
	q         *queue.Manager
	st        storage.Storage
	cache     cache.Cache
	meter     Meter
	retriever Retriever
	// defaultKB 返回租户默认知识库 ID，C 端对话未显式指定时自动使用。
	defaultKB func(ctx context.Context) []string
	tenants   TenantLoader
	// imageSlots 限制同一厂商模型的并发生图请求，避免批量任务瞬间打满上游触发 429。
	imageSlots *imageSlots
	// avatarSessions 实时数字人会话（内存态，SSE 分段推送生成结果）。
	avatarSessions *avatarSessionManager
}

// SetTenantLoader 注入平台侧站点上下文加载器。
func (s *Service) SetTenantLoader(l TenantLoader) { s.tenants = l }

func NewService(db *gorm.DB, cipher *core.Cipher, q *queue.Manager, st storage.Storage, c cache.Cache) *Service {
	return &Service{db: db, cipher: cipher, q: q, st: st, cache: c, imageSlots: newImageSlots(), avatarSessions: newAvatarSessionManager()}
}

func (s *Service) conn(ctx context.Context) *gorm.DB {
	return database.Scoped(ctx, s.db)
}

func nowUTC() time.Time { return time.Now().UTC() }

// estimateChatTokens 预估对话用量：输入按字符数保守估算，输出按 maxTokens 上限估算。
func estimateChatTokens(messages []ChatMessage, maxTokens int) (int, int) {
	chars := 0
	for _, m := range messages {
		chars += utf8.RuneCountInString(m.Content)
	}
	if chars < 1 {
		chars = 1
	}
	if maxTokens <= 0 {
		maxTokens = 2048
	}
	return chars, maxTokens
}

// releaseHold 释放请求的预扣占用；已结算的预扣不受影响。
func (s *Service) releaseHold(ctx context.Context, requestID string) {
	if s.meter != nil && strings.TrimSpace(requestID) != "" {
		_ = s.meter.ReleaseHold(ctx, requestID)
	}
}

// CatalogView 目录条目视图。
type CatalogView struct {
	ProviderKey    string      `json:"providerKey"`
	Name           string      `json:"name"`
	Adapter        string      `json:"adapter"`
	DefaultBaseURL string      `json:"defaultBaseUrl"`
	Logo           string      `json:"logo"`
	Capabilities   []string    `json:"capabilities"`
	BYOKSupported  bool        `json:"byokSupported"`
	Notes          string      `json:"notes"`
	Models         []ModelSpec `json:"models"`
	Enabled        bool        `json:"enabled"`
	CatalogVersion string      `json:"catalogVersion"`
	Overridden     bool        `json:"overridden"`
}

// ListCatalog 返回内置厂商目录，可按能力过滤。
func (s *Service) ListCatalog(ctx context.Context, capability string) ([]CatalogView, error) {
	return s.listCatalog(ctx, capability, true)
}

// ListAllCatalog 返回全部厂商目录（含已停用），供平台后台维护。
func (s *Service) ListAllCatalog(ctx context.Context, capability string) ([]CatalogView, error) {
	return s.listCatalog(ctx, capability, false)
}

func (s *Service) listCatalog(ctx context.Context, capability string, onlyEnabled bool) ([]CatalogView, error) {
	q := s.db.WithContext(ctx)
	if onlyEnabled {
		q = q.Where("enabled = ?", true)
	}
	var rows []ProviderCatalog
	if err := q.Order("provider_key asc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make([]CatalogView, 0, len(rows))
	for _, row := range rows {
		caps := decodeStrings(row.CapabilitiesJSON)
		if capability != "" && !contains(caps, capability) {
			continue
		}
		meta := decodeMeta(row.SpecsJSON)
		out = append(out, CatalogView{
			ProviderKey:    row.ProviderKey,
			Name:           row.Name,
			Adapter:        row.Adapter,
			DefaultBaseURL: row.DefaultBaseURL,
			Logo:           row.Logo,
			Capabilities:   caps,
			BYOKSupported:  row.BYOKSupported,
			Notes:          meta.Notes,
			Models:         filterModels(meta.Models, capability),
			Enabled:        row.Enabled,
			CatalogVersion: row.CatalogVersion,
			Overridden:     row.Overridden,
		})
	}
	return out, nil
}

func filterModels(models []ModelSpec, capability string) []ModelSpec {
	if capability == "" {
		return models
	}
	out := make([]ModelSpec, 0, len(models))
	for _, m := range models {
		if m.Capability == capability {
			out = append(out, m)
		}
	}
	return out
}

// ListAvailableCatalog 返回当前租户已配置且可用的厂商模型，供客户端模型选择。
// 只包含已启用、已配置密钥且具备该能力模型的厂商实例。
func (s *Service) ListAvailableCatalog(ctx context.Context, capability string) ([]CatalogView, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return nil, core.TenantRequired()
	}
	var instances []ProviderInstance
	var q *gorm.DB
	if tc.AIMode == "byok" {
		q = s.conn(ctx).Where("enabled = ?", true)
	} else {
		q = s.db.WithContext(core.WithPlatform(ctx)).Where("tenant_id = ? AND enabled = ?", PlatformTenantID, true)
	}
	if err := q.Order("updated_at desc").Find(&instances).Error; err != nil {
		return nil, core.Internal(err)
	}
	// 厂商目录用于补齐名称、地址与默认模型。
	var catalogs []ProviderCatalog
	if err := s.db.WithContext(ctx).Where("enabled = ?", true).Find(&catalogs).Error; err != nil {
		return nil, core.Internal(err)
	}
	catalogMap := make(map[string]ProviderCatalog, len(catalogs))
	for _, row := range catalogs {
		catalogMap[row.ProviderKey] = row
	}

	out := make([]CatalogView, 0, len(instances))
	seen := make(map[string]bool, len(instances))
	for _, row := range instances {
		// 同一厂商多个实例只列一次，且必须已配置密钥才能调用上游。
		if seen[row.ProviderKey] || row.APIKeyEnc == "" {
			continue
		}
		caps := decodeStrings(row.CapabilitiesJSON)
		if capability != "" && !contains(caps, capability) {
			continue
		}
		cat, hasCat := catalogMap[row.ProviderKey]
		var catModels []ModelSpec
		if hasCat {
			catModels = decodeMeta(cat.SpecsJSON).Models
		}
		models := decodeModels(row.ModelsJSON)
		if row.TenantID == PlatformTenantID && len(catModels) > 0 {
			// 与 toResolved 保持一致：平台实例模型以厂商目录为准。
			models = catModels
		} else if len(models) == 0 {
			models = catModels
		}
		models = filterModels(models, capability)
		if len(models) == 0 {
			continue
		}
		item := CatalogView{
			ProviderKey:    row.ProviderKey,
			Name:           row.ProviderKey,
			Adapter:        row.Adapter,
			DefaultBaseURL: row.BaseURL,
			Capabilities:   caps,
			Models:         models,
			Enabled:        true,
		}
		if hasCat {
			item.Name = cat.Name
			item.Adapter = cat.Adapter
			item.Logo = cat.Logo
			if cat.DefaultBaseURL != "" {
				item.DefaultBaseURL = cat.DefaultBaseURL
			}
			item.BYOKSupported = cat.BYOKSupported
			item.Notes = decodeMeta(cat.SpecsJSON).Notes
			item.CatalogVersion = cat.CatalogVersion
			item.Overridden = cat.Overridden
		}
		seen[row.ProviderKey] = true
		out = append(out, item)
	}
	s.applyClientPrice(ctx, out)
	return out, nil
}

// applyClientPrice 将租户零售价覆盖到 C 端目录价目，并隐去成本价与进件价。
// 零售价未配置时保留平台建议零售价，前端按零售价 → 建议零售价回退展示。
func (s *Service) applyClientPrice(ctx context.Context, items []CatalogView) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return
	}
	type overrideRow struct {
		Provider        string
		Capability      string
		Model           string
		Variant         string
		RetailPrice     float64
		InputRetailJSON string
	}
	type overrideEntry struct {
		retail float64
		inputs map[string]float64
	}
	var rows []overrideRow
	overrides := make(map[string]overrideEntry)
	if err := s.db.WithContext(core.WithPlatform(ctx)).Table("billing_tenant_model_price").
		Select("provider, capability, model, variant, retail_price, input_retail_json").
		Where("tenant_id = ?", tc.ID).Scan(&rows).Error; err == nil {
		for _, row := range rows {
			inputs := map[string]float64{}
			if strings.TrimSpace(row.InputRetailJSON) != "" {
				_ = json.Unmarshal([]byte(row.InputRetailJSON), &inputs)
			}
			overrides[row.Provider+"|"+row.Capability+"|"+row.Model+"|"+row.Variant] = overrideEntry{retail: row.RetailPrice, inputs: inputs}
		}
	}
	for i := range items {
		for j := range items[i].Models {
			model := &items[i].Models[j]
			for k := range model.Prices {
				price := &model.Prices[k]
				key := items[i].ProviderKey + "|" + model.Capability + "|" + model.Key + "|" + PriceMatchKey(price.Match)
				if ov, ok := overrides[key]; ok {
					if ov.retail > 0 {
						price.RetailPrice = ov.retail
					}
					tiers := map[string]*PriceTier{
						"text": price.InputText, "image": price.InputImage,
						"video": price.InputVideo, "audio": price.InputAudio,
					}
					for typ, value := range ov.inputs {
						if tier := tiers[typ]; tier != nil {
							tier.RetailPrice = value
						}
					}
				}
				price.CostPrice = 0
				price.InboundPrice = 0
				for _, tier := range []*PriceTier{price.InputText, price.InputImage, price.InputVideo, price.InputAudio} {
					if tier != nil {
						tier.CostPrice = 0
						tier.InboundPrice = 0
					}
				}
			}
		}
	}
}

// CatalogVersionCustom 自定义厂商目录标记；内置目录随版本更新，不会被误改。
const CatalogVersionCustom = "custom"

var providerKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// CatalogInput 自定义厂商目录入参（适配器固定为 openai-compat）。
type CatalogInput struct {
	ProviderKey    string
	Name           string
	DefaultBaseURL string
	Logo           string
	Capabilities   []string
	Notes          string
	Models         []ModelSpec
	// Enabled 为 nil 时保持原状态；厂商状态在新增/编辑弹窗中维护。
	Enabled *bool
}

// CreateCatalog 新增自定义（OpenAI 兼容）厂商目录。
func (s *Service) CreateCatalog(ctx context.Context, in CatalogInput) (*CatalogView, error) {
	key := strings.TrimSpace(in.ProviderKey)
	if !providerKeyPattern.MatchString(key) {
		return nil, core.BadRequest("厂商标识需以字母开头，仅含小写字母、数字、下划线或短横线，长度 2-32 位")
	}
	if err := normalizeCatalogInput(&in); err != nil {
		return nil, err
	}
	var exists int64
	if err := s.db.WithContext(ctx).Model(&ProviderCatalog{}).Where("provider_key = ?", key).Count(&exists).Error; err != nil {
		return nil, core.Internal(err)
	}
	if exists > 0 {
		return nil, core.Conflict("厂商标识已存在")
	}
	capsJSON, _ := json.Marshal(in.Capabilities)
	specsJSON, _ := json.Marshal(CatalogMeta{Notes: in.Notes, Models: in.Models})
	now := nowUTC()
	row := ProviderCatalog{
		ID:               core.NewID(),
		ProviderKey:      key,
		Name:             in.Name,
		Adapter:          "openai-compat",
		DefaultBaseURL:   in.DefaultBaseURL,
		Logo:             in.Logo,
		CapabilitiesJSON: string(capsJSON),
		SpecsJSON:        string(specsJSON),
		BYOKSupported:    true,
		CatalogVersion:   CatalogVersionCustom,
		Enabled:          in.Enabled == nil || *in.Enabled,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := catalogView(row)
	return &view, nil
}

// UpdateCatalog 修改厂商目录（内置厂商同样可改名称、Base URL、能力与模型）；
// 内置厂商修改后标记 overridden，后续版本更新不再覆盖。
func (s *Service) UpdateCatalog(ctx context.Context, key string, in CatalogInput) (*CatalogView, error) {
	var row ProviderCatalog
	if err := s.db.WithContext(ctx).Where("provider_key = ?", strings.TrimSpace(key)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("厂商不存在")
		}
		return nil, core.Internal(err)
	}
	if err := normalizeCatalogInput(&in); err != nil {
		return nil, err
	}
	capsJSON, _ := json.Marshal(in.Capabilities)
	specsJSON, _ := json.Marshal(CatalogMeta{Notes: in.Notes, Models: in.Models})
	modelsJSON, _ := json.Marshal(in.Models)
	now := nowUTC()
	updates := map[string]any{
		"name":              in.Name,
		"default_base_url":  in.DefaultBaseURL,
		"capabilities_json": string(capsJSON),
		"specs_json":        string(specsJSON),
		"updated_at":        now,
	}
	if in.Logo != "" {
		updates["logo"] = in.Logo
	}
	if in.Enabled != nil {
		updates["enabled"] = *in.Enabled
	}
	overridden := row.Overridden
	if row.CatalogVersion != CatalogVersionCustom {
		updates["overridden"] = true
		overridden = true
	}
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&ProviderCatalog{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
			return err
		}
		// 状态同步到平台实例，租户可继续使用编排后的平台密钥。
		if in.Enabled != nil {
			if err := tx.Model(&ProviderInstance{}).Where("provider_key = ? AND tenant_id = ?", row.ProviderKey, PlatformTenantID).
				Updates(map[string]any{"enabled": *in.Enabled, "updated_at": now}).Error; err != nil {
				return err
			}
		}
		// 能力同步到所有实例；模型仅同步平台实例，租户实例的模型由租户自行管理。
		if err := tx.Model(&ProviderInstance{}).Where("provider_key = ?", row.ProviderKey).
			Updates(map[string]any{"capabilities_json": string(capsJSON), "updated_at": now}).Error; err != nil {
			return err
		}
		return tx.Model(&ProviderInstance{}).Where("provider_key = ? AND tenant_id = ?", row.ProviderKey, PlatformTenantID).Updates(map[string]any{
			"models_json": string(modelsJSON),
			"updated_at":  now,
		}).Error
	}); err != nil {
		return nil, core.Internal(err)
	}
	row.Name = in.Name
	row.DefaultBaseURL = in.DefaultBaseURL
	if in.Logo != "" {
		row.Logo = in.Logo
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	row.CapabilitiesJSON = string(capsJSON)
	row.SpecsJSON = string(specsJSON)
	row.Overridden = overridden
	row.UpdatedAt = now
	view := catalogView(row)
	return &view, nil
}

// DeleteCatalog 删除自定义厂商目录及其已保存的密钥实例；内置目录不可删除。
func (s *Service) DeleteCatalog(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	var row ProviderCatalog
	if err := s.db.WithContext(ctx).Where("provider_key = ?", key).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("厂商不存在")
		}
		return core.Internal(err)
	}
	if row.CatalogVersion != CatalogVersionCustom {
		return core.BadRequest("内置厂商目录不可删除")
	}
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("provider_key = ?", key).Delete(&ProviderInstance{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", row.ID).Delete(&ProviderCatalog{}).Error
	}); err != nil {
		return core.Internal(err)
	}
	return nil
}

func catalogView(row ProviderCatalog) CatalogView {
	meta := decodeMeta(row.SpecsJSON)
	return CatalogView{
		ProviderKey:    row.ProviderKey,
		Name:           row.Name,
		Adapter:        row.Adapter,
		DefaultBaseURL: row.DefaultBaseURL,
		Logo:           row.Logo,
		Capabilities:   decodeStrings(row.CapabilitiesJSON),
		BYOKSupported:  row.BYOKSupported,
		Notes:          meta.Notes,
		Models:         meta.Models,
		Enabled:        row.Enabled,
		CatalogVersion: row.CatalogVersion,
		Overridden:     row.Overridden,
	}
}

// normalizeCatalogInput 校验并规范化自定义厂商字段。
func normalizeCatalogInput(in *CatalogInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return core.BadRequest("请填写厂商名称")
	}
	if utf8.RuneCountInString(in.Name) > 64 {
		return core.BadRequest("厂商名称不能超过 64 个字符")
	}
	in.DefaultBaseURL = strings.TrimSpace(in.DefaultBaseURL)
	if !strings.HasPrefix(in.DefaultBaseURL, "http://") && !strings.HasPrefix(in.DefaultBaseURL, "https://") {
		return core.BadRequest("Base URL 需以 http:// 或 https:// 开头")
	}
	caps, err := normalizeCapabilities(in.Capabilities)
	if err != nil {
		return err
	}
	in.Capabilities = caps
	in.Logo = strings.TrimSpace(in.Logo)
	if utf8.RuneCountInString(in.Logo) > 2048 {
		return core.BadRequest("LOGO 地址过长")
	}
	in.Notes = strings.TrimSpace(in.Notes)
	in.Models = normalizeModels(in.Models)
	return nil
}

func normalizeCapabilities(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, raw := range in {
		cap := strings.TrimSpace(raw)
		if cap == "" {
			continue
		}
		if !isKnownCapability(cap) {
			return nil, core.BadRequest("不支持的能力类型: " + cap)
		}
		if _, ok := seen[cap]; ok {
			continue
		}
		seen[cap] = struct{}{}
		out = append(out, cap)
	}
	if len(out) == 0 {
		return nil, core.BadRequest("请至少选择一种能力")
	}
	return out, nil
}

func normalizeModels(in []ModelSpec) []ModelSpec {
	out := make([]ModelSpec, 0, len(in))
	for _, m := range in {
		key := strings.TrimSpace(m.Key)
		name := strings.TrimSpace(m.Name)
		if key == "" || name == "" {
			continue
		}
		capability := strings.TrimSpace(m.Capability)
		if !isKnownCapability(capability) {
			capability = CapChat
		}
		unit := strings.TrimSpace(m.Unit)
		if unit == "" {
			unit = "1K tokens"
		}
		badge := strings.TrimSpace(m.Badge)
		if utf8.RuneCountInString(badge) > 16 {
			badge = string([]rune(badge)[:16])
		}
		out = append(out, ModelSpec{
			Key: key, Name: name, Capability: capability, Unit: unit,
			Spec: strings.TrimSpace(m.Spec), Default: m.Default, Badge: badge,
			Endpoint: strings.TrimSpace(m.Endpoint), Params: m.Params,
			Weight: m.Weight, InputTypes: m.InputTypes, OutputTypes: m.OutputTypes,
			InputLimits: m.InputLimits,
			ParamDefs:   m.ParamDefs, Prices: m.Prices,
		})
	}
	// 默认模型允许全部关闭：未标记默认时由 defaultModelOf 按权重回退选择。
	return out
}

func isKnownCapability(capability string) bool {
	switch capability {
	case CapChat, CapImage, CapVideo, CapDigitalHuman, CapRealtimeDigitalHuman, CapVoiceClone, CapTTS, CapASR, CapMusic, CapAudio, CapEmbedding, CapRerank, CapModerate:
		return true
	}
	return false
}

// ProviderKeyEntry 厂商实例下的 API Key 条目：可按能力启用、设置权重与启停。
type ProviderKeyEntry struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	KeyEnc       string   `json:"keyEnc,omitempty"`
	Capabilities []string `json:"capabilities"`
	Weight       int      `json:"weight"`
	Enabled      bool     `json:"enabled"`
}

// ProviderKeyInput 密钥条目入参；APIKey 为空时保留已保存的密钥。
type ProviderKeyInput struct {
	ID           string
	Name         string
	APIKey       string
	Capabilities []string
	Weight       int
	Enabled      *bool
}

// ProviderKeyView 密钥条目视图（脱敏）。
type ProviderKeyView struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	APIKeyMasked string   `json:"apiKeyMasked"`
	HasAPIKey    bool     `json:"hasApiKey"`
	Capabilities []string `json:"capabilities"`
	Weight       int      `json:"weight"`
	Enabled      bool     `json:"enabled"`
}

// ProviderView 厂商实例视图（密钥脱敏）。
type ProviderView struct {
	ID           string            `json:"id"`
	ProviderKey  string            `json:"providerKey"`
	Name         string            `json:"name"`
	Adapter      string            `json:"adapter"`
	Logo         string            `json:"logo"`
	BaseURL      string            `json:"baseUrl"`
	APIKeyMasked string            `json:"apiKeyMasked"`
	HasAPIKey    bool              `json:"hasApiKey"`
	Keys         []ProviderKeyView `json:"keys"`
	Capabilities []string          `json:"capabilities"`
	Models       []ModelSpec       `json:"models"`
	Enabled      bool              `json:"enabled"`
	Scope        string            `json:"scope"`
	CreatedAt    time.Time         `json:"createdAt"`
	UpdatedAt    time.Time         `json:"updatedAt"`
}

// SaveProviderInput 厂商实例保存入参。
type SaveProviderInput struct {
	ProviderKey string
	BaseURL     string
	APIKey      string
	Keys        []ProviderKeyInput
	Enabled     *bool
	Models      []ModelSpec
}

// ListPlatformProviders 平台厂商实例（tenant_id=0）。
func (s *Service) ListPlatformProviders(ctx context.Context) ([]ProviderView, error) {
	var rows []ProviderInstance
	q := s.db.WithContext(core.WithPlatform(ctx)).Where("tenant_id = ?", PlatformTenantID)
	if err := q.Order("provider_key asc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	return s.toProviderViews(ctx, rows, "platform"), nil
}

// ListTenantProviders 当前租户 BYOK 厂商实例。
func (s *Service) ListTenantProviders(ctx context.Context) ([]ProviderView, error) {
	var rows []ProviderInstance
	if err := s.conn(ctx).Order("provider_key asc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	return s.toProviderViews(ctx, rows, "tenant"), nil
}

func (s *Service) toProviderViews(ctx context.Context, rows []ProviderInstance, scope string) []ProviderView {
	catalogs := s.catalogMap(ctx)
	out := make([]ProviderView, 0, len(rows))
	for _, row := range rows {
		caps := decodeStrings(row.CapabilitiesJSON)
		models := decodeModels(row.ModelsJSON)
		name := row.ProviderKey
		logo := ""
		if cat, ok := catalogs[row.ProviderKey]; ok {
			name = cat.Name
			logo = cat.Logo
			if len(caps) == 0 {
				caps = decodeStrings(cat.CapabilitiesJSON)
			}
			if len(models) == 0 {
				models = decodeMeta(cat.SpecsJSON).Models
			}
		}
		masked, hasKey := s.maskKey(row.APIKeyEnc)
		out = append(out, ProviderView{
			ID: row.ID, ProviderKey: row.ProviderKey, Name: name, Adapter: row.Adapter,
			Logo: logo, BaseURL: row.BaseURL, APIKeyMasked: masked, HasAPIKey: hasKey,
			Keys:         s.keyViews(row),
			Capabilities: caps, Models: models, Enabled: row.Enabled, Scope: scope,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return out
}

func (s *Service) catalogMap(ctx context.Context) map[string]ProviderCatalog {
	var rows []ProviderCatalog
	_ = s.db.WithContext(ctx).Find(&rows).Error
	out := make(map[string]ProviderCatalog, len(rows))
	for _, row := range rows {
		out[row.ProviderKey] = row
	}
	return out
}

func (s *Service) maskKey(enc string) (string, bool) {
	if strings.TrimSpace(enc) == "" {
		return "", false
	}
	plain, err := s.cipher.Decrypt(enc)
	if err != nil || plain == "" {
		return "****", true
	}
	if len(plain) <= 8 {
		return "****", true
	}
	return plain[:4] + "****" + plain[len(plain)-4:], true
}

// keyViews 输出脱敏后的密钥条目；兼容仅保存单密钥的历史实例。
func (s *Service) keyViews(row ProviderInstance) []ProviderKeyView {
	entries := decodeKeyEntries(row.APIKeysJSON)
	if len(entries) == 0 && strings.TrimSpace(row.APIKeyEnc) != "" {
		entries = []ProviderKeyEntry{{
			ID: "default", Name: "默认密钥", KeyEnc: row.APIKeyEnc,
			Capabilities: decodeStrings(row.CapabilitiesJSON), Weight: 100, Enabled: true,
		}}
	}
	out := make([]ProviderKeyView, 0, len(entries))
	for _, entry := range entries {
		masked, hasKey := s.maskKey(entry.KeyEnc)
		out = append(out, ProviderKeyView{
			ID: entry.ID, Name: entry.Name, APIKeyMasked: masked, HasAPIKey: hasKey,
			Capabilities: entry.Capabilities, Weight: entry.Weight, Enabled: entry.Enabled,
		})
	}
	return out
}

func decodeKeyEntries(raw string) []ProviderKeyEntry {
	var out []ProviderKeyEntry
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func encodeKeyEntries(entries []ProviderKeyEntry) string {
	if entries == nil {
		entries = []ProviderKeyEntry{}
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// primaryKeyEnc 取启用条目中权重最高者的密文，用于兼容单密钥链路与可用性判断。
func primaryKeyEnc(entries []ProviderKeyEntry) string {
	best := ""
	bestWeight := -1
	fallback := ""
	for _, entry := range entries {
		if entry.KeyEnc == "" {
			continue
		}
		if fallback == "" {
			fallback = entry.KeyEnc
		}
		if !entry.Enabled {
			continue
		}
		if entry.Weight > bestWeight {
			best, bestWeight = entry.KeyEnc, entry.Weight
		}
	}
	if best != "" {
		return best
	}
	return fallback
}

// intersectCapabilities 取入参能力与厂商能力的交集，空表示沿用厂商全部能力。
func intersectCapabilities(in, allowed []string) []string {
	if len(in) == 0 {
		return nil
	}
	allowSet := make(map[string]struct{}, len(allowed))
	for _, cap := range allowed {
		allowSet[cap] = struct{}{}
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, raw := range in {
		cap := strings.TrimSpace(raw)
		if _, ok := allowSet[cap]; !ok {
			continue
		}
		if _, ok := seen[cap]; ok {
			continue
		}
		seen[cap] = struct{}{}
		out = append(out, cap)
	}
	return out
}

// SavePlatformProvider 保存平台厂商实例。
func (s *Service) SavePlatformProvider(ctx context.Context, in SaveProviderInput) (*ProviderView, error) {
	if err := s.validateProviderKey(ctx, in.ProviderKey); err != nil {
		return nil, err
	}
	var row ProviderInstance
	pdb := s.db.WithContext(core.WithPlatform(ctx))
	err := pdb.Where("tenant_id = ? AND provider_key = ?", PlatformTenantID, in.ProviderKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = ProviderInstance{
			TenantBase:  database.TenantBase{TenantID: PlatformTenantID},
			ID:          core.NewID(),
			ProviderKey: in.ProviderKey,
			Enabled:     true,
			CreatedAt:   nowUTC(),
		}
	} else if err != nil {
		return nil, core.Internal(err)
	}
	if err := s.applyProviderInput(ctx, &row, in, false); err != nil {
		return nil, err
	}
	row.UpdatedAt = nowUTC()
	if err := pdb.Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	views := s.toProviderViews(ctx, []ProviderInstance{row}, "platform")
	return &views[0], nil
}

// SaveTenantProvider 保存租户 BYOK 厂商实例。
func (s *Service) SaveTenantProvider(ctx context.Context, in SaveProviderInput) (*ProviderView, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return nil, core.TenantRequired()
	}
	if tc.AIMode != "byok" {
		return nil, core.AIModeLimited("当前租户为平台托管模式，BYOK 密钥配置只读")
	}
	if err := s.validateProviderKey(ctx, in.ProviderKey); err != nil {
		return nil, err
	}
	var row ProviderInstance
	err := s.conn(ctx).Where("provider_key = ?", in.ProviderKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = ProviderInstance{
			ID:          core.NewID(),
			ProviderKey: in.ProviderKey,
			Enabled:     true,
			CreatedAt:   nowUTC(),
		}
	} else if err != nil {
		return nil, core.Internal(err)
	}
	if err := s.applyProviderInput(ctx, &row, in, true); err != nil {
		return nil, err
	}
	row.UpdatedAt = nowUTC()
	if err := s.conn(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	views := s.toProviderViews(ctx, []ProviderInstance{row}, "tenant")
	return &views[0], nil
}

func (s *Service) validateProviderKey(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return core.BadRequest("缺少厂商标识")
	}
	var cat ProviderCatalog
	if err := s.db.WithContext(ctx).Where("provider_key = ? AND enabled = ?", key, true).First(&cat).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.BadRequest("厂商不在内置目录中")
		}
		return core.Internal(err)
	}
	return nil
}

func (s *Service) applyProviderInput(ctx context.Context, row *ProviderInstance, in SaveProviderInput, tenantScope bool) error {
	var cat ProviderCatalog
	if err := s.db.WithContext(ctx).Where("provider_key = ?", in.ProviderKey).First(&cat).Error; err != nil {
		return core.BadRequest("厂商不在内置目录中")
	}
	row.ProviderKey = in.ProviderKey
	row.Adapter = cat.Adapter
	row.CapabilitiesJSON = cat.CapabilitiesJSON
	baseURL := strings.TrimSpace(in.BaseURL)
	if baseURL == "" {
		baseURL = cat.DefaultBaseURL
	}
	row.BaseURL = baseURL
	// API Key 条目：按 ID 合并，支持多 Key、能力范围、权重与启停。
	catCaps := decodeStrings(cat.CapabilitiesJSON)
	inputs := in.Keys
	replaceKeys := in.Keys != nil
	if !replaceKeys && strings.TrimSpace(in.APIKey) != "" {
		// 兼容单密钥入参（租户 BYOK 与旧客户端）。
		inputs = []ProviderKeyInput{{Name: "默认密钥", APIKey: in.APIKey, Capabilities: catCaps, Weight: 100}}
		replaceKeys = true
	}
	if replaceKeys {
		existing := make(map[string]ProviderKeyEntry)
		for _, entry := range decodeKeyEntries(row.APIKeysJSON) {
			existing[entry.ID] = entry
		}
		entries := make([]ProviderKeyEntry, 0, len(inputs))
		for _, k := range inputs {
			entry := ProviderKeyEntry{Name: strings.TrimSpace(k.Name), Weight: k.Weight, Enabled: true}
			if k.Enabled != nil {
				entry.Enabled = *k.Enabled
			}
			if old, ok := existing[strings.TrimSpace(k.ID)]; ok {
				entry.ID = old.ID
				entry.KeyEnc = old.KeyEnc
				if entry.Name == "" {
					entry.Name = old.Name
				}
			} else if k.ID == "default" && row.APIKeyEnc != "" {
				// 历史单密钥实例：前端回显为默认条目，留空时沿用原密钥。
				entry.ID = "default"
				entry.KeyEnc = row.APIKeyEnc
			}
			if raw := strings.TrimSpace(k.APIKey); raw != "" {
				enc, err := s.cipher.Encrypt(raw)
				if err != nil {
					return core.Internal(err)
				}
				entry.KeyEnc = enc
			}
			if entry.KeyEnc == "" {
				// 没有新增密钥内容且未匹配到已有条目，跳过。
				continue
			}
			if entry.ID == "" {
				entry.ID = core.NewID()
			}
			if entry.Name == "" {
				entry.Name = fmt.Sprintf("密钥 %d", len(entries)+1)
			}
			caps := intersectCapabilities(k.Capabilities, catCaps)
			if len(caps) == 0 {
				caps = catCaps
			}
			entry.Capabilities = caps
			entries = append(entries, entry)
		}
		row.APIKeysJSON = encodeKeyEntries(entries)
		row.APIKeyEnc = primaryKeyEnc(entries)
	} else if strings.TrimSpace(row.APIKeysJSON) == "" {
		row.APIKeysJSON = "[]"
	}
	if tenantScope && row.APIKeyEnc == "" {
		return core.AIProviderMissing("BYOK 模式必须配置至少一条厂商 API Key")
	}
	if len(in.Models) > 0 {
		raw, err := json.Marshal(in.Models)
		if err != nil {
			return err
		}
		row.ModelsJSON = string(raw)
	} else if !tenantScope {
		// 平台实例的模型始终跟随厂商目录，避免目录改模型后实例仍用旧副本。
		meta := decodeMeta(cat.SpecsJSON)
		raw, err := json.Marshal(meta.Models)
		if err != nil {
			return err
		}
		row.ModelsJSON = string(raw)
	} else if row.ModelsJSON == "" {
		meta := decodeMeta(cat.SpecsJSON)
		raw, err := json.Marshal(meta.Models)
		if err != nil {
			return err
		}
		row.ModelsJSON = string(raw)
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	return nil
}

// AccessView 租户 AI 接入概览。
type AccessView struct {
	AIMode            string         `json:"aiMode"`
	BYOKEditable      bool           `json:"byokEditable"`
	ProviderCount     int            `json:"providerCount"`
	Capabilities      []string       `json:"capabilities"`
	PlatformProviders []ProviderView `json:"platformProviders"`
	TenantProviders   []ProviderView `json:"tenantProviders"`
}

// Access 返回当前租户接入模式与可用厂商。
func (s *Service) Access(ctx context.Context) (*AccessView, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return nil, core.TenantRequired()
	}
	platforms, err := s.ListPlatformProviders(ctx)
	if err != nil {
		return nil, err
	}
	tenants, err := s.ListTenantProviders(ctx)
	if err != nil {
		return nil, err
	}
	capSet := make(map[string]struct{})
	collect := func(list []ProviderView) {
		for _, p := range list {
			if !p.Enabled {
				continue
			}
			for _, c := range p.Capabilities {
				capSet[c] = struct{}{}
			}
		}
	}
	if tc.AIMode == "byok" {
		collect(tenants)
	} else {
		collect(platforms)
	}
	caps := make([]string, 0, len(capSet))
	for c := range capSet {
		caps = append(caps, c)
	}
	return &AccessView{
		AIMode:            tc.AIMode,
		BYOKEditable:      tc.AIMode == "byok",
		ProviderCount:     len(platforms) + len(tenants),
		Capabilities:      caps,
		PlatformProviders: platforms,
		TenantProviders:   tenants,
	}, nil
}

// resolve 解析能力对应的厂商实例；平台模式无实例时回退 Mock，保证链路可演示。
func (s *Service) resolve(ctx context.Context, capability, providerKey, model string) (resolvedProvider, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return resolvedProvider{}, core.TenantRequired()
	}
	if tc.AIMode == "byok" {
		row, ok, err := s.pickInstance(ctx, s.conn(ctx), capability, providerKey, model)
		if err != nil {
			return resolvedProvider{}, err
		}
		if !ok {
			return resolvedProvider{}, core.AIProviderMissing("BYOK 模式请先在 AI 接入中配置支持该能力的厂商密钥")
		}
		return s.toResolved(ctx, row, capability, model)
	}
	row, ok, err := s.pickInstance(ctx, s.db.WithContext(core.WithPlatform(ctx)).Where("tenant_id = ?", PlatformTenantID), capability, providerKey, model)
	if err != nil {
		return resolvedProvider{}, err
	}
	if !ok {
		key := providerKey
		if key == "" {
			key = "mock"
		}
		return resolvedProvider{ProviderKey: key, Adapter: "mock", Model: defaultModelOf(nil, capability, model), Mock: true}, nil
	}
	return s.toResolved(ctx, row, capability, model)
}

func (s *Service) pickInstance(ctx context.Context, db *gorm.DB, capability, providerKey, model string) (ProviderInstance, bool, error) {
	var rows []ProviderInstance
	q := db.Where("enabled = ?", true)
	if providerKey != "" {
		q = q.Where("provider_key = ?", providerKey)
	}
	if err := q.Order("updated_at desc").Find(&rows).Error; err != nil {
		return ProviderInstance{}, false, core.Internal(err)
	}
	// 指定了模型时优先选择已配置该模型的厂商实例（如应用封面首选的 gpt-image-2.6-flare）；
	// 没有实例配置该模型时继续走默认选择，由 toResolved 回退到默认模型。
	if providerKey == "" {
		if key := strings.TrimSpace(model); key != "" {
			for _, row := range rows {
				if !contains(decodeStrings(row.CapabilitiesJSON), capability) {
					continue
				}
				models, _ := s.effectiveModels(ctx, row)
				if _, ok := findModelSpec(models, key); !ok {
					continue
				}
				// 跳过没有可用密钥的实例，避免选中后调用失败。
				if _, err := s.resolveAPIKey(row, capability); err != nil {
					continue
				}
				return row, true, nil
			}
		}
	}
	// 未指定厂商时优先选择把该能力模型标记为默认的厂商，保证默认模型优先。
	if providerKey == "" {
		for _, row := range rows {
			if !contains(decodeStrings(row.CapabilitiesJSON), capability) {
				continue
			}
			models, _ := s.effectiveModels(ctx, row)
			for _, m := range models {
				if m.Capability == capability && m.Default {
					return row, true, nil
				}
			}
		}
	}
	for _, row := range rows {
		if contains(decodeStrings(row.CapabilitiesJSON), capability) {
			return row, true, nil
		}
	}
	if providerKey != "" && len(rows) > 0 {
		// 指定了厂商但不支持该能力，明确报错而非静默降级。
		return ProviderInstance{}, false, core.AIUnavailable(fmt.Sprintf("厂商 %s 不支持 %s 能力", providerKey, capability))
	}
	return ProviderInstance{}, false, nil
}

// resolveAPIKey 按能力、权重与启停选择实际使用的密钥；旧单密钥实例自动回退。
func (s *Service) resolveAPIKey(row ProviderInstance, capability string) (string, error) {
	entries := decodeKeyEntries(row.APIKeysJSON)
	if len(entries) == 0 {
		return s.decryptKey(row.APIKeyEnc)
	}
	bestEnc := ""
	bestWeight := -1
	for _, entry := range entries {
		if !entry.Enabled || entry.KeyEnc == "" {
			continue
		}
		if len(entry.Capabilities) > 0 && !contains(entry.Capabilities, capability) {
			// 实时数字人复用同一厂商密钥：仅授权普通数字人的密钥条目也允许用于实时数字人。
			if !(capability == CapRealtimeDigitalHuman && contains(entry.Capabilities, CapDigitalHuman)) {
				continue
			}
		}
		if entry.Weight > bestWeight {
			bestEnc, bestWeight = entry.KeyEnc, entry.Weight
		}
	}
	if bestEnc != "" {
		return s.decryptKey(bestEnc)
	}
	return "", core.AIProviderMissing("该厂商下没有支持当前能力且已启用的 API Key")
}

func (s *Service) decryptKey(enc string) (string, error) {
	if strings.TrimSpace(enc) == "" {
		return "", nil
	}
	plain, err := s.cipher.Decrypt(enc)
	if err != nil {
		return "", core.Internal(fmt.Errorf("decrypt provider key: %w", err))
	}
	return plain, nil
}

func (s *Service) toResolved(ctx context.Context, row ProviderInstance, capability, model string) (resolvedProvider, error) {
	key, err := s.resolveAPIKey(row, capability)
	if err != nil {
		return resolvedProvider{}, err
	}
	models, catModels := s.effectiveModels(ctx, row)
	// 生图请求指定的模型未在该实例配置中时回退到默认模型：调用方可以固定偏好某个模型
	// （如应用封面优先 gpt-image-2.6-flare 生成动图），未配置该模型时自动改用其他可用模型。
	if capability == CapImage {
		if requested := strings.TrimSpace(model); requested != "" && len(models) > 0 {
			if _, ok := findModelSpec(models, requested); !ok {
				model = ""
			}
		}
	}
	modelKey := defaultModelOf(models, capability, model)
	// 实时数字人使用独立模型标识：兼容旧调用传入的普通数字人模型名，自动改用实时默认模型。
	if capability == CapRealtimeDigitalHuman {
		spec, ok := findModelSpec(models, modelKey)
		if !ok || (spec.Capability != "" && spec.Capability != capability) {
			modelKey = defaultModelOf(models, capability, "")
		}
	}
	// 请求地址与参数跟随模型：实例模型 > 厂商目录 > 内置目录默认。
	spec, _ := findModelSpec(models, modelKey)
	if spec.Endpoint == "" && len(spec.Params) == 0 {
		if cs, ok := findModelSpec(catModels, modelKey); ok {
			spec.Endpoint = cs.Endpoint
			spec.Params = cs.Params
		}
	}
	if spec.Endpoint == "" {
		if bs, ok := builtinModelSpec(row.ProviderKey, modelKey); ok {
			spec.Endpoint = bs.Endpoint
			if len(spec.Params) == 0 {
				spec.Params = bs.Params
			}
		}
	}
	return resolvedProvider{
		ProviderKey: row.ProviderKey,
		Adapter:     row.Adapter,
		Model:       modelKey,
		BaseURL:     row.BaseURL,
		APIKey:      key,
		Endpoint:    spec.Endpoint,
		Params:      spec.Params,
	}, nil
}

// effectiveModels 返回实例实际生效的模型与厂商目录模型：
// 平台实例始终以厂商目录为准，租户实例优先自身配置，缺失时回退厂商目录。
func (s *Service) effectiveModels(ctx context.Context, row ProviderInstance) ([]ModelSpec, []ModelSpec) {
	var cat ProviderCatalog
	var catModels []ModelSpec
	if err := s.db.WithContext(ctx).Where("provider_key = ?", row.ProviderKey).First(&cat).Error; err == nil {
		catModels = decodeMeta(cat.SpecsJSON).Models
	}
	models := decodeModels(row.ModelsJSON)
	if row.TenantID == PlatformTenantID && len(catModels) > 0 {
		return catModels, catModels
	}
	if len(models) == 0 {
		return catModels, catModels
	}
	return models, catModels
}

// findModelSpec 在模型列表中按标识查找规格。
func findModelSpec(models []ModelSpec, key string) (ModelSpec, bool) {
	for _, m := range models {
		if m.Key == key {
			return m, true
		}
	}
	return ModelSpec{}, false
}

func defaultModelOf(models []ModelSpec, capability, requested string) string {
	if strings.TrimSpace(requested) != "" {
		return strings.TrimSpace(requested)
	}
	for _, m := range models {
		if m.Capability == capability && m.Default {
			return m.Key
		}
	}
	// 未显式标记默认时，取同能力中权重最高的模型。
	bestKey := ""
	bestWeight := 0
	for _, m := range models {
		if m.Capability == capability && (bestKey == "" || m.Weight > bestWeight) {
			bestKey, bestWeight = m.Key, m.Weight
		}
	}
	if bestKey != "" {
		return bestKey
	}
	if capability == CapImage {
		return "mock-image"
	}
	if capability == CapVideo {
		return "mock-video"
	}
	if capability == CapTTS {
		return "tts-1"
	}
	if capability == CapASR {
		return "whisper-1"
	}
	if capability == CapMusic {
		return "mock-music"
	}
	if capability == CapRealtimeDigitalHuman {
		return "mock-digital-human"
	}
	return "mock-chat"
}

// ChatSession 一次流式对话的上下文。
type ChatSession struct {
	ConversationID string
	AssistantID    string
	ProviderKey    string
	Model          string
	Scene          string
	RequestID      string
	// RequestJSON 记录本次对话的请求参数，用于后台 AI 日志排查。
	RequestJSON string
	UserType    string
	UserID      string
	StartedAt   time.Time
	UserMessage Message
	Citations   []Citation
	Chunks      <-chan ChatChunk
	EstimateIn  int
	EstimateOut int
	capture     *upstreamCapture
}

// ChatInput 对话入参。
type ChatInput struct {
	ConversationID   string
	ProviderKey      string
	Model            string
	Scene            string
	RequestID        string
	Messages         []ChatMessage
	Temperature      float64
	MaxTokens        int
	UserType         string
	UserID           string
	KnowledgeBaseIDs []string
	PromptKey        string
}

// Embed 文本向量化。未配置向量模型时返回错误，由调用方回退关键词检索。
func (s *Service) Embed(ctx context.Context, model string, texts []string) ([][]float64, string, error) {
	if len(texts) == 0 {
		return nil, "", nil
	}
	rp, err := s.resolve(ctx, CapEmbedding, "", model)
	if err != nil {
		return nil, "", err
	}
	provider, err := embeddingProviderFor(rp)
	if err != nil {
		return nil, "", err
	}
	out, err := provider.Embed(ctx, EmbeddingRequest{Model: rp.Model, Input: texts})
	if err != nil {
		return nil, "", err
	}
	if len(out.Vectors) != len(texts) {
		return nil, "", fmt.Errorf("向量数量不匹配：期望 %d，实际 %d", len(texts), len(out.Vectors))
	}
	return out.Vectors, rp.Model, nil
}

// PrepareChat 落库会话与用户消息并建立上游流。
func (s *Service) PrepareChat(ctx context.Context, in ChatInput) (*ChatSession, error) {
	ctx, capture := withUpstreamCapture(ctx)
	if len(in.Messages) == 0 {
		return nil, core.BadRequest("消息不能为空")
	}
	for _, m := range in.Messages {
		if strings.TrimSpace(m.Role) == "" {
			return nil, core.BadRequest("消息角色不能为空")
		}
		if len(m.Images) > 4 {
			return nil, core.BadRequest("单条消息最多支持 4 张图片")
		}
	}
	scene := in.Scene
	if scene == "" {
		scene = "chat.default"
	}
	if strings.TrimSpace(in.UserID) == "" {
		in.UserID = "unknown"
	}
	if in.UserType == "" {
		in.UserType = "member"
	}
	now := nowUTC()

	var conv Conversation
	if in.ConversationID != "" {
		if err := s.conn(ctx).Where("id = ?", in.ConversationID).First(&conv).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("会话不存在")
			}
			return nil, core.Internal(err)
		}
		if in.UserType == "end_user" && conv.UserID != in.UserID {
			return nil, core.NotFound("会话不存在")
		}
	} else {
		conv = Conversation{
			ID:           core.NewID(),
			UserType:     in.UserType,
			UserID:       in.UserID,
			Title:        conversationTitle(in.Messages),
			SettingsJSON: "{}",
			CreatedAt:    now,
			UpdatedAt:    now,
		}
	}

	lastUser := ""
	for i := len(in.Messages) - 1; i >= 0; i-- {
		if in.Messages[i].Role == "user" {
			lastUser = in.Messages[i].Content
			break
		}
	}
	if lastUser == "" {
		return nil, core.BadRequest("缺少用户消息")
	}
	if err := s.moderate(ctx, "chat", lastUser); err != nil {
		return nil, err
	}

	// 提示词模板覆盖：租户可通过 PromptKey 指定系统提示。
	if key := strings.TrimSpace(in.PromptKey); key != "" {
		if content, ok := s.ResolvePrompt(ctx, key); ok {
			in.Messages = append([]ChatMessage{{Role: "system", Content: content}}, in.Messages...)
		}
	}

	// 未显式指定知识库时，自动使用租户设置的默认知识库，C 端对话无需额外传参。
	if len(in.KnowledgeBaseIDs) == 0 && s.defaultKB != nil && core.TenantFrom(ctx) != nil {
		in.KnowledgeBaseIDs = s.defaultKB(ctx)
	}

	// 知识库增强：把命中的片段作为系统提示注入，并要求带引用标注。
	messages := in.Messages
	var citations []Citation
	if len(in.KnowledgeBaseIDs) > 0 && s.retriever != nil {
		passages, rerr := s.retriever.Retrieve(ctx, in.KnowledgeBaseIDs, lastUser, 4)
		if rerr == nil && len(passages) > 0 {
			var b strings.Builder
			b.WriteString("以下是从知识库检索到的资料片段。请优先依据这些资料回答，并在引用处标注【资料N】：")
			for i, p := range passages {
				b.WriteString(fmt.Sprintf("\n\n【资料%d】%s\n%s", i+1, p.DocTitle, p.Content))
				citations = append(citations, Citation{
					Index: i + 1, ChunkID: p.ChunkID, DocID: p.DocID,
					DocTitle: p.DocTitle, Content: p.Content, Score: p.Score,
				})
			}
			messages = append([]ChatMessage{{Role: "system", Content: b.String()}}, in.Messages...)
		}
	}

	rp, err := s.resolve(ctx, CapChat, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	provider, err := chatProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}
	estIn, estOut := 0, 0
	if s.meter != nil {
		estIn, estOut = estimateChatTokens(messages, in.MaxTokens)
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: in.RequestID, Capability: CapChat, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model,
			UserType: in.UserType, UserID: in.UserID,
			Quantity: float64(estIn+estOut) / 1000, Unit: "1K tokens",
			TokensIn: estIn, TokensOut: estOut,
		}); err != nil {
			return nil, err
		}
	}

	// 预扣转交给会话结束逻辑（CompleteChat 结算 / FailChat 释放），准备阶段失败立即释放。
	failRelease := func() {
		if s.meter != nil {
			s.releaseHold(ctx, in.RequestID)
		}
	}
	conv.Model = rp.Model
	if conv.Title == "" {
		conv.Title = truncateRunes(lastUser, 30)
	}
	conv.UpdatedAt = now
	conv.MessageCount += 2
	if conv.CreatedAt.IsZero() {
		conv.CreatedAt = now
	}
	if err := s.conn(ctx).Save(&conv).Error; err != nil {
		failRelease()
		return nil, core.Internal(err)
	}

	userMsg := Message{
		ID:             core.NewID(),
		ConversationID: conv.ID,
		Role:           "user",
		Content:        lastUser,
		Status:         "success",
		CreatedAt:      now,
	}
	if err := s.conn(ctx).Create(&userMsg).Error; err != nil {
		failRelease()
		return nil, core.Internal(err)
	}

	chunks, err := provider.Chat(ctx, ChatRequest{
		Model:       rp.Model,
		Messages:    messages,
		Temperature: in.Temperature,
		MaxTokens:   in.MaxTokens,
	})
	if err != nil {
		failRelease()
		return nil, core.AIUnavailable(err.Error())
	}

	return &ChatSession{
		ConversationID: conv.ID,
		AssistantID:    core.NewID(),
		ProviderKey:    rp.ProviderKey,
		Model:          rp.Model,
		Scene:          scene,
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
			"messages": messages, "temperature": in.Temperature, "maxTokens": in.MaxTokens,
			"knowledgeBaseIds": in.KnowledgeBaseIDs,
		}),
		RequestID:   in.RequestID,
		UserType:    in.UserType,
		UserID:      in.UserID,
		StartedAt:   time.Now(),
		UserMessage: userMsg,
		Citations:   citations,
		Chunks:      chunks,
		EstimateIn:  estIn,
		EstimateOut: estOut,
		capture:     capture,
	}, nil
}

// CompleteChat 保存助手消息与用量（调用方应使用脱离断连的上下文）。
func (s *Service) CompleteChat(ctx context.Context, sess *ChatSession, auth *core.AuthContext, content, reasoning string, usage *Usage) error {
	return s.completeChat(ctx, sess, auth, content, reasoning, usage, "success", "")
}

// CompleteChatInterrupted 保存被上游错误中断的部分输出，并按已确认/估算用量结算费用。
func (s *Service) CompleteChatInterrupted(ctx context.Context, sess *ChatSession, auth *core.AuthContext, content, reasoning string, usage *Usage, reason string) error {
	return s.completeChat(ctx, sess, auth, content, reasoning, usage, "interrupted", reason)
}

func (s *Service) completeChat(ctx context.Context, sess *ChatSession, auth *core.AuthContext, content, reasoning string, usage *Usage, status, reason string) error {
	ctx = withUpstreamCaptureValue(ctx, sess.capture)
	latency := int(time.Since(sess.StartedAt).Milliseconds())
	in, out := 0, 0
	if usage != nil {
		in = usage.PromptTokens
		out = usage.CompletionTokens
	}
	if in == 0 && out == 0 {
		// 上游错误中断时可能拿不到 usage，按已估算/已输出的内容作为确认用量计费。
		in = sess.EstimateIn
		if usage != nil && usage.PromptTokens > 0 {
			in = usage.PromptTokens
		}
		if usage != nil && usage.CompletionTokens > 0 {
			out = usage.CompletionTokens
		} else if n := utf8.RuneCountInString(content) + utf8.RuneCountInString(reasoning); n > 0 {
			out = n
		}
	}
	msg := Message{
		ID:             sess.AssistantID,
		ConversationID: sess.ConversationID,
		Role:           "assistant",
		Content:        content,
		Reasoning:      reasoning,
		TokensIn:       in,
		TokensOut:      out,
		LatencyMs:      latency,
		Status:         status,
		CreatedAt:      nowUTC(),
	}
	if len(sess.Citations) > 0 {
		if raw, err := json.Marshal(sess.Citations); err == nil {
			msg.CitationsJSON = string(raw)
		}
	}
	if err := s.conn(ctx).Create(&msg).Error; err != nil {
		return core.Internal(err)
	}
	row := UsageLog{
		Capability:  CapChat,
		Scene:       sess.Scene,
		Provider:    sess.ProviderKey,
		Model:       sess.Model,
		UserType:    userTypeOf(auth),
		UserID:      userIDOf(auth),
		Quantity:    float64(in+out) / 1000,
		Unit:        "1K tokens",
		TokensIn:    in,
		TokensOut:   out,
		LatencyMs:   latency,
		RequestID:   sess.RequestID,
		Status:      status,
		ErrorMsg:    truncateRunes(reason, 500),
		RequestJSON: sess.RequestJSON,
		ResponseJSON: logPayload(map[string]any{
			"content": content, "reasoning": reasoning, "interrupted": status != "success", "error": reason,
		}),
	}
	if s.meter != nil {
		if res, err := s.meter.Settle(ctx, MeterInput{
			RequestID: sess.RequestID, Capability: CapChat, Scene: sess.Scene,
			Provider: sess.ProviderKey, Model: sess.Model,
			UserType: row.UserType, UserID: row.UserID,
			Quantity: row.Quantity, Unit: row.Unit, TokensIn: in, TokensOut: out,
		}); err != nil {
			// 结算失败时释放预扣，避免额度长期被占用；用量日志仍保留待人工核对。
			s.releaseHold(ctx, sess.RequestID)
		} else if res != nil {
			row.PriceItemID = res.PriceItemID
			row.PriceBookVer = res.PriceVersion
			row.UnitPriceCost = res.UnitCost
			row.UnitPriceIn = res.UnitInbound
			row.UnitPriceRetail = res.UnitRetail
			row.CostAmount = res.CostAmount
			row.InboundAmount = res.InboundAmount
			row.RetailAmount = res.RetailAmount
		}
	}
	return s.recordUsage(ctx, row)
}

// FailChat 记录失败消息。
func (s *Service) FailChat(ctx context.Context, sess *ChatSession, auth *core.AuthContext, reason string) {
	ctx = withUpstreamCaptureValue(ctx, sess.capture)
	msg := Message{
		ID:             sess.AssistantID,
		ConversationID: sess.ConversationID,
		Role:           "assistant",
		Content:        "",
		LatencyMs:      int(time.Since(sess.StartedAt).Milliseconds()),
		Status:         "failed",
		CreatedAt:      nowUTC(),
	}
	_ = s.conn(ctx).Create(&msg).Error
	_ = s.recordUsage(ctx, UsageLog{
		Capability:   CapChat,
		Scene:        sess.Scene,
		Provider:     sess.ProviderKey,
		Model:        sess.Model,
		UserType:     userTypeOf(auth),
		UserID:       userIDOf(auth),
		Unit:         "1K tokens",
		RequestID:    sess.RequestID,
		RequestJSON:  sess.RequestJSON,
		Status:       "failed",
		ErrorMsg:     truncateRunes(reason, 500),
		ResponseJSON: logPayload(map[string]any{"error": reason}),
	})
	s.releaseHold(ctx, sess.RequestID)
}

func userTypeOf(auth *core.AuthContext) string {
	if auth == nil {
		return ""
	}
	switch auth.SubjectType {
	case core.SubjectEndUser:
		return "end_user"
	case core.SubjectMember:
		return "member"
	default:
		return string(auth.SubjectType)
	}
}

func userIDOf(auth *core.AuthContext) string {
	if auth == nil {
		return ""
	}
	return auth.SubjectID
}

func conversationTitle(messages []ChatMessage) string {
	for _, m := range messages {
		if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
			return truncateRunes(m.Content, 30)
		}
	}
	return "新会话"
}

func (s *Service) recordUsage(ctx context.Context, row UsageLog) error {
	// 合并本次调用实际发往厂商的原始请求/响应，便于后台日志排查。
	attachUpstreamCapture(ctx, &row)
	if row.RequestID == "" {
		row.RequestID = core.NewID()
	}
	row.ID = core.NewID()
	row.Currency = "CNY"
	row.CreatedAt = nowUTC()
	row.TraceID = core.TraceIDFrom(ctx)
	if row.Status == "" {
		row.Status = "success"
	}
	if err := s.conn(ctx).Create(&row).Error; err != nil {
		return err
	}
	s.mirrorPlatformLog(ctx, row)
	return nil
}

// mirrorPlatformLog 把站点日志镜像到平台统一表，失败不影响主流程。
func (s *Service) mirrorPlatformLog(ctx context.Context, row UsageLog) {
	p := PlatformAILog{
		ID:            row.ID,
		TenantID:      row.TenantID,
		Capability:    row.Capability,
		Scene:         row.Scene,
		Provider:      row.Provider,
		Model:         row.Model,
		UserType:      row.UserType,
		UserID:        row.UserID,
		Quantity:      row.Quantity,
		Unit:          row.Unit,
		TokensIn:      row.TokensIn,
		TokensOut:     row.TokensOut,
		CostAmount:    row.CostAmount,
		RetailAmount:  row.RetailAmount,
		Currency:      row.Currency,
		LatencyMs:     row.LatencyMs,
		RequestID:     row.RequestID,
		TraceID:       row.TraceID,
		UpstreamJobID: row.UpstreamJobID,
		RequestJSON:   row.RequestJSON,
		ResponseJSON:  row.ResponseJSON,
		Status:        row.Status,
		ErrorMsg:      row.ErrorMsg,
		CreatedAt:     row.CreatedAt,
	}
	if tc := core.TenantFrom(ctx); tc != nil {
		if p.TenantID == "" {
			p.TenantID = tc.ID
		}
		p.TenantCode = tc.Code
		p.TenantName = tc.Name
	}
	if a := core.AuthFrom(ctx); a != nil {
		p.Nickname = a.Name
	}
	_ = s.db.WithContext(core.WithPlatform(ctx)).Create(&p).Error
}

// recordFailure 记录一次失败的 AI 调用：请求参数、错误信息一并落库，便于后台排查。
func (s *Service) recordFailure(ctx context.Context, row UsageLog, errMsg string) {
	row.Status = "failed"
	row.ErrorMsg = truncateRunes(errMsg, 500)
	if row.Unit == "" {
		row.Unit = "次"
	}
	if row.ResponseJSON == "" {
		row.ResponseJSON = logPayload(map[string]any{"error": errMsg})
	}
	_ = s.recordUsage(ctx, row)
}

// logPayloadLimit 单条请求/响应日志的最大字符数，超出截断。
const logPayloadLimit = 4000

// logPayload 将请求参数或返回结果序列化为日志文本，避免超长内容撑大日志表。
func logPayload(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return truncateRunes(string(raw), logPayloadLimit)
}

// CreateImageInput 生图任务入参。
type CreateImageInput struct {
	Prompt      string
	ProviderKey string
	Model       string
	Size        string
	Scene       string
	RequestID   string
	N           int
	UserType    string
	UserID      string
	WebhookURL  string
	// OutputFormat 期望输出格式：gif 表示生成动图，未配置支持动图的模型时按静态图生成。
	OutputFormat string
	// RefImage 参考图（data URL 或公网地址），用于参考生图/改图。
	RefImage string
	// RefImages 参考图列表，优先于 RefImage。
	RefImages []string
}

// TaskView 任务视图，附带解析后的参数与结果。
type TaskView struct {
	GenerationTask
	// 任务发起人的展示信息，与 AI 日志保持一致。
	Nickname string         `json:"nickname,omitempty"`
	Phone    string         `json:"phone,omitempty"`
	Email    string         `json:"email,omitempty"`
	Params   map[string]any `json:"params"`
	Result   map[string]any `json:"result"`
	Assets   []AssetView    `json:"assets"`
}

// AssetView 资产视图。
type AssetView struct {
	Asset
	Meta     map[string]any `json:"meta"`
	UserName string         `json:"userName"`
	// Mine 是否当前登录用户本人的资产：详情页据此展示下载 / 删除等操作。
	Mine bool `json:"mine"`
}

// CreateVideoInput 创建视频生成任务入参。
type CreateVideoInput struct {
	Prompt    string
	Size      string
	Duration  int
	RefImages []string
	RefVideos []string
	RefAudios []string
	// 参考视频/音频时长（秒），用于按秒计算输入费用。
	RefVideoDurations []float64
	RefAudioDurations []float64
	ProviderKey       string
	Model             string
	Scene             string
	RequestID         string
	UserType          string
	UserID            string
	WebhookURL        string
}

// CreateVideoTask 创建异步视频生成任务。
func (s *Service) CreateVideoTask(ctx context.Context, in CreateVideoInput) (*TaskView, bool, error) {
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return nil, false, core.BadRequest("请输入视频提示词")
	}
	if in.Duration <= 0 {
		in.Duration = 5
	}
	// 目录中最长时长的模型为 HappyWan（45 秒），按此上限保留，具体模型上限由适配器再收敛。
	if in.Duration > 45 {
		in.Duration = 45
	}
	if err := s.moderate(ctx, "video", prompt); err != nil {
		return nil, false, err
	}
	scene := in.Scene
	if scene == "" {
		scene = "video.text2video"
	}
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	var existing GenerationTask
	err := s.conn(ctx).Where("request_id = ? AND capability = ?", requestID, CapVideo).First(&existing).Error
	if err == nil {
		view, err := s.taskView(ctx, existing)
		return view, false, err
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, core.Internal(err)
	}
	rp, err := s.resolve(ctx, CapVideo, in.ProviderKey, in.Model)
	if err != nil {
		return nil, false, err
	}
	taskID := core.NewID()
	// 参考素材先落盘，避免大体积 data URL 进入任务参数与轮询响应。
	refImages, refVideos, refAudios, err := stageVideoRefs(taskID, in.RefImages, in.RefVideos, in.RefAudios)
	if err != nil {
		cleanupTaskStagedRefs(taskID)
		return nil, false, core.BadRequest("参考素材处理失败: " + err.Error())
	}
	params, _ := json.Marshal(map[string]any{
		"prompt": prompt, "size": in.Size, "duration": in.Duration,
		"refImages": refImages, "refVideos": refVideos, "refAudios": refAudios,
		"refVideoDurations": in.RefVideoDurations, "refAudioDurations": in.RefAudioDurations,
	})
	userType := in.UserType
	if userType == "" {
		userType = "member"
	}
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapVideo, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model, Variant: VideoVariant(in.Size),
			UserType: userType, UserID: in.UserID,
			Quantity: float64(in.Duration), Unit: "秒",
		}); err != nil {
			cleanupTaskStagedRefs(taskID)
			return nil, false, err
		}
	}
	task := GenerationTask{
		ID:          taskID,
		Capability:  CapVideo,
		Scene:       scene,
		Provider:    rp.ProviderKey,
		Model:       rp.Model,
		UserType:    userType,
		UserID:      in.UserID,
		ParamsJSON:  string(params),
		Status:      TaskQueued,
		RequestID:   requestID,
		MaxAttempts: 3,
		WebhookURL:  strings.TrimSpace(in.WebhookURL),
		CreatedAt:   nowUTC(),
		UpdatedAt:   nowUTC(),
	}
	if err := s.conn(ctx).Create(&task).Error; err != nil {
		cleanupTaskStagedRefs(taskID)
		if view, ok := s.existingTaskForRequest(ctx, requestID, CapVideo); ok {
			return view, false, nil
		}
		s.releaseHold(ctx, requestID)
		return nil, false, core.Internal(err)
	}
	workerCtx := context.WithoutCancel(ctx)
	if s.q != nil && s.q.Enabled() {
		if err := s.q.Enqueue(workerCtx, queue.QueueVideo, TaskTypeVideo, map[string]string{"taskId": task.ID}); err == nil {
			view, err := s.taskView(ctx, task)
			return view, true, err
		}
	}
	go s.executeVideo(context.WithoutCancel(ctx), task.ID)
	view, err := s.taskView(ctx, task)
	return view, true, err
}

// refStageDir 参考素材临时目录，任务执行完成后清理。
const refStageDir = "data/ai-refs"

// stageVideoRefs 把 data URL 参考素材落盘，任务参数中只保存文件路径，
// 避免大体积 base64 进入任务参数、轮询响应和日志。
func stageVideoRefs(taskID string, images, videos, audios []string) ([]string, []string, []string, error) {
	dir := filepath.Join(refStageDir, taskID)
	stage := func(items []string, kind string) ([]string, error) {
		out := make([]string, 0, len(items))
		for i, raw := range items {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			if !strings.HasPrefix(raw, "data:") {
				out = append(out, raw)
				continue
			}
			data, mime, err := decodeRefDataURL(raw)
			if err != nil {
				return nil, err
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, err
			}
			path := filepath.Join(dir, fmt.Sprintf("%s-%d%s", kind, i, refFileExt(kind, mime)))
			if err := os.WriteFile(path, data, 0o644); err != nil {
				return nil, err
			}
			out = append(out, path)
		}
		return out, nil
	}
	imgs, err := stage(images, "image")
	if err != nil {
		return nil, nil, nil, err
	}
	vids, err := stage(videos, "video")
	if err != nil {
		return nil, nil, nil, err
	}
	auds, err := stage(audios, "audio")
	if err != nil {
		return nil, nil, nil, err
	}
	return imgs, vids, auds, nil
}

// loadStagedRefs 把落盘的参考素材还原为 data URL；/api/media 中转地址按对象路径从存储读取，
// 公网/oss 地址保持不变。
func (s *Service) loadStagedRefs(ctx context.Context, paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "data:") || strings.HasPrefix(p, "http://") ||
			strings.HasPrefix(p, "https://") || strings.HasPrefix(p, "oss://") {
			out = append(out, p)
			continue
		}
		if objectPath, ok := mediaObjectPath(p); ok {
			data, err := s.readMediaObject(ctx, objectPath)
			if err != nil {
				return nil, fmt.Errorf("读取参考素材失败: %w", err)
			}
			out = append(out, "data:"+refMimeByPath(objectPath)+";base64,"+base64.StdEncoding.EncodeToString(data))
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("参考素材缺失: %s", p)
		}
		out = append(out, "data:"+refMimeByPath(p)+";base64,"+base64.StdEncoding.EncodeToString(data))
	}
	return out, nil
}

// mediaObjectPath 解析 /api/media/ 中转地址为对象存储路径。
func mediaObjectPath(raw string) (string, bool) {
	const marker = "/api/media/"
	idx := strings.Index(raw, marker)
	if idx < 0 {
		return "", false
	}
	path := raw[idx+len(marker):]
	if cut := strings.IndexAny(path, "?#"); cut >= 0 {
		path = path[:cut]
	}
	if unescaped, err := url.PathUnescape(path); err == nil {
		path = unescaped
	}
	path = strings.Trim(path, "/")
	if path == "" || strings.Contains(path, "..") {
		return "", false
	}
	return path, true
}

// readMediaObject 按当前站点存储读取对象内容。
func (s *Service) readMediaObject(ctx context.Context, objectPath string) ([]byte, error) {
	if s.st == nil {
		return nil, fmt.Errorf("存储未配置")
	}
	// 队列消费等场景可能缺少租户上下文，按对象路径的租户命名空间补回，保证取到对应站点存储。
	if tenantID := storage.ObjectTenantID(objectPath); tenantID != "" {
		ctx = s.taskCtx(ctx, tenantID)
	}
	rc, err := s.st.Get(ctx, objectPath)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, 50<<20))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("参考素材内容为空")
	}
	return data, nil
}

// refMimeByPath 按文件扩展名推断参考素材 MIME。
func refMimeByPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".mp4":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".wav":
		return "audio/wav"
	case ".mp3":
		return "audio/mpeg"
	}
	if strings.Contains(path, "video-") {
		return "video/mp4"
	}
	if strings.Contains(path, "audio-") {
		return "audio/mpeg"
	}
	return "image/png"
}

// cleanupTaskStagedRefs 删除任务落盘的参考素材目录。
// 仅在任务终态（成功 / 最终失败 / 取消）或创建任务失败时调用，重试中的任务保留素材供后续执行读取。
func cleanupTaskStagedRefs(taskID string) {
	if strings.TrimSpace(taskID) == "" {
		return
	}
	_ = os.RemoveAll(filepath.Join(refStageDir, taskID))
}

// existingTaskForRequest 按租户内请求号返回已存在的同能力任务，用于并发提交的唯一冲突处理。
func (s *Service) existingTaskForRequest(ctx context.Context, requestID, capability string) (*TaskView, bool) {
	var existing GenerationTask
	if err := s.conn(ctx).Where("request_id = ? AND capability = ?", requestID, capability).First(&existing).Error; err != nil {
		return nil, false
	}
	view, err := s.taskView(ctx, existing)
	if err != nil {
		return nil, false
	}
	return view, true
}

// discardAssets 取消胜出或状态写入失败时回收已生成素材：删除资产记录并尽力清理对象存储文件。
func (s *Service) discardAssets(ctx context.Context, assets []Asset) {
	if len(assets) == 0 {
		return
	}
	db := s.conn(ctx)
	for _, asset := range assets {
		_ = db.Unscoped().Where("id = ?", asset.ID).Delete(&Asset{}).Error
		if s.st == nil {
			continue
		}
		if objectPath, ok := mediaObjectPath(asset.URL); ok {
			_ = s.st.Delete(ctx, objectPath)
		}
	}
}

// taskBilling 任务待结算快照：与生成结果分开落库，结算失败由巡检重试或释放预扣。
type taskBilling struct {
	Meter MeterInput `json:"meter"`
	Row   UsageLog   `json:"row"`
}

const (
	// taskBillingRetryAfter 巡检发现待结算任务的等待时间，避免与执行进程即时结算撞车。
	taskBillingRetryAfter = time.Minute
	// taskBillingMaxAttempts 结算重试上限，达到后标记失败并释放预扣，留待人工对账。
	taskBillingMaxAttempts = 5
)

// settleTaskBilling 对任务执行已成功的待结算记录执行结算。
// 结算成功写价格快照并转已结算；失败保留待结算由巡检重试；超过上限标记失败并释放预扣。
func (s *Service) settleTaskBilling(ctx context.Context, taskID string) {
	var task GenerationTask
	if err := s.conn(ctx).Where("id = ? AND status = ? AND billing_status = ?", taskID, TaskSucceeded, BillingPending).First(&task).Error; err != nil {
		return
	}
	var pending taskBilling
	if err := json.Unmarshal([]byte(task.BillingJSON), &pending); err != nil {
		s.markBillingFailed(ctx, task, pending, "结算数据损坏: "+err.Error())
		return
	}
	row := pending.Row
	if s.meter != nil {
		res, err := s.meter.Settle(ctx, pending.Meter)
		if err != nil {
			s.markBillingRetry(ctx, task, pending, err)
			return
		}
		if res != nil {
			row.PriceItemID = res.PriceItemID
			row.PriceBookVer = res.PriceVersion
			row.UnitPriceCost = res.UnitCost
			row.UnitPriceIn = res.UnitInbound
			row.UnitPriceRetail = res.UnitRetail
			row.CostAmount = res.CostAmount
			row.InboundAmount = res.InboundAmount
			row.RetailAmount = res.RetailAmount
		}
	}
	upd := s.conn(ctx).Model(&GenerationTask{}).
		Where("id = ? AND billing_status = ?", taskID, BillingPending).
		Updates(map[string]any{"billing_status": BillingSettled, "billing_error": "", "updated_at": nowUTC()})
	if upd.Error != nil || upd.RowsAffected == 0 {
		return
	}
	s.recordTaskUsageOnce(ctx, row)
}

func (s *Service) markBillingRetry(ctx context.Context, task GenerationTask, pending taskBilling, cause error) {
	attempts := task.BillingAttempts + 1
	if attempts >= taskBillingMaxAttempts {
		s.markBillingFailed(ctx, task, pending, truncateRunes("结算失败: "+cause.Error(), 500))
		return
	}
	_ = s.conn(ctx).Model(&GenerationTask{}).
		Where("id = ? AND billing_status = ?", task.ID, BillingPending).
		Updates(map[string]any{
			"billing_attempts": attempts,
			"billing_error":    truncateRunes("结算失败: "+cause.Error(), 500),
			"updated_at":       nowUTC(),
		}).Error
}

func (s *Service) markBillingFailed(ctx context.Context, task GenerationTask, pending taskBilling, errMsg string) {
	attempts := task.BillingAttempts + 1
	upd := s.conn(ctx).Model(&GenerationTask{}).
		Where("id = ? AND billing_status = ?", task.ID, BillingPending).
		Updates(map[string]any{
			"billing_status":   BillingFailed,
			"billing_attempts": attempts,
			"billing_error":    errMsg,
			"updated_at":       nowUTC(),
		})
	if upd.Error != nil || upd.RowsAffected == 0 {
		return
	}
	// 重试耗尽：释放预扣避免额度长期被占用，并记录失败用量日志待人工对账。
	s.releaseHold(ctx, task.RequestID)
	row := pending.Row
	row.Status = "failed"
	row.ErrorMsg = errMsg
	s.recordTaskUsageOnce(ctx, row)
}

// recordTaskUsageOnce 按请求号与能力写入一条用量日志，避免重试重复记账。
func (s *Service) recordTaskUsageOnce(ctx context.Context, row UsageLog) {
	if row.RequestID != "" {
		var count int64
		if err := s.conn(ctx).Model(&UsageLog{}).
			Where("request_id = ? AND capability = ?", row.RequestID, row.Capability).
			Count(&count).Error; err == nil && count > 0 {
			return
		}
	}
	_ = s.recordUsage(ctx, row)
}

// sumSeconds 汇总参考素材时长（秒），忽略无效值。
func sumSeconds(list []float64) float64 {
	var total float64
	for _, v := range list {
		if v > 0 {
			total += v
		}
	}
	return total
}

// isTransientPollError 判断恢复轮询时的超时/取消错误：上游可能仍在处理，任务保持进行中交由巡检继续查询。
// pollVideoJob 持续按上游任务 ID 查询视频结果：单次轮询超时/临时错误时刷新心跳并短暂等待后重试，
// 避免慢任务（超过单次轮询窗口）停留在 running 却无人继续跟进。
func (s *Service) pollVideoJob(ctx context.Context, taskID string, jp videoJobProvider, jobID string, duration int) (*VideoResult, error) {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, err := jp.PollVideoTask(ctx, jobID, duration)
		if err == nil {
			return result, nil
		}
		if !isTransientPollError(err) {
			return nil, err
		}
		_ = s.conn(ctx).Model(&GenerationTask{}).Where("id = ?", taskID).
			Updates(map[string]any{"updated_at": nowUTC()}).Error
		wait := 5 * time.Second
		if attempt > 0 {
			wait = 10 * time.Second
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

func isTransientPollError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "超时") || strings.Contains(msg, "timeout")
}

// imageJobProvider 支持提交/查询分离的异步生图厂商，用于落库上游任务 ID 与中断后恢复查询。
type imageJobProvider interface {
	GenerateWithJob(ctx context.Context, req ImageRequest, onJob func(jobID string)) (*ImageResult, error)
	PollImageTask(ctx context.Context, jobID string) (*ImageResult, error)
}

// musicJobProvider 可上报上游任务 ID 的音乐生成厂商，用于日志追溯源头。
type musicJobProvider interface {
	GenerateMusicWithJob(ctx context.Context, req MusicRequest, onJob func(jobID string)) (*MusicResult, error)
}

// videoJobProvider 支持提交/查询分离的视频厂商，用于服务中断后按上游任务 ID 恢复。
type videoJobProvider interface {
	GenerateVideoWithJob(ctx context.Context, req VideoRequest, onJob func(jobID string)) (*VideoResult, error)
	PollVideoTask(ctx context.Context, jobID string, duration int) (*VideoResult, error)
}

// digitalHumanJobProvider 支持提交/查询分离的数字人厂商，用于服务中断后恢复查询。
type digitalHumanJobProvider interface {
	SubmitDigitalHuman(ctx context.Context, req DigitalHumanRequest) (string, error)
	PollDigitalHuman(ctx context.Context, taskID string) (*DigitalHumanResult, error)
}

func (s *Service) executeVideo(ctx context.Context, taskID string) {
	ctx, _ = withUpstreamCapture(ctx)
	defer func() {
		if r := recover(); r != nil {
			s.failTask(ctx, taskID, core.CodeAIUnavailable, fmt.Sprintf("任务执行异常: %v", r))
		}
	}()
	var task GenerationTask
	if err := s.conn(ctx).Where("id = ?", taskID).First(&task).Error; err != nil {
		return
	}
	resume := task.Status == TaskRunning
	if task.Status != TaskQueued && !resume {
		return
	}
	if resume && strings.TrimSpace(task.UpstreamJobID) == "" {
		s.failTask(ctx, taskID, core.CodeAIUnavailable, "任务执行中断且无法恢复查询，请重新发起")
		return
	}
	if resume {
		// 恢复执行：沿用上游任务 ID 继续查询，不重复提交；仅当任务仍处于运行中才继续处理。
		res := s.conn(ctx).Model(&GenerationTask{}).
			Where("id = ? AND status = ?", taskID, TaskRunning).
			Updates(map[string]any{"progress": 30, "updated_at": nowUTC()})
		if res.Error != nil || res.RowsAffected == 0 {
			return
		}
	} else {
		// 条件认领：仅排队任务可被本次执行接管，避免与取消或重复投递竞争。
		res := s.conn(ctx).Model(&GenerationTask{}).
			Where("id = ? AND status = ?", taskID, TaskQueued).
			Updates(map[string]any{"status": TaskRunning, "progress": 20, "updated_at": nowUTC()})
		if res.Error != nil || res.RowsAffected == 0 {
			return
		}
	}
	var params struct {
		Prompt            string    `json:"prompt"`
		Size              string    `json:"size"`
		Duration          int       `json:"duration"`
		RefImages         []string  `json:"refImages"`
		RefVideos         []string  `json:"refVideos"`
		RefAudios         []string  `json:"refAudios"`
		RefVideoDurations []float64 `json:"refVideoDurations"`
		RefAudioDurations []float64 `json:"refAudioDurations"`
	}
	_ = json.Unmarshal([]byte(task.ParamsJSON), &params)
	if params.Duration <= 0 {
		params.Duration = 5
	}
	// 参考素材：从落盘文件或 /api/media 对象存储还原为 data URL，任务结束后清理。
	refImages, err := s.loadStagedRefs(ctx, params.RefImages)
	if err != nil {
		s.failTask(ctx, taskID, core.CodeBadRequest, err.Error())
		return
	}
	refVideos, err := s.loadStagedRefs(ctx, params.RefVideos)
	if err != nil {
		s.failTask(ctx, taskID, core.CodeBadRequest, err.Error())
		return
	}
	refAudios, err := s.loadStagedRefs(ctx, params.RefAudios)
	if err != nil {
		s.failTask(ctx, taskID, core.CodeBadRequest, err.Error())
		return
	}

	started := time.Now()
	rp, err := s.resolve(ctx, CapVideo, task.Provider, task.Model)
	if err != nil {
		s.failTask(ctx, taskID, appCode(err), err.Error())
		return
	}
	provider, err := videoProviderFor(rp)
	if err != nil {
		s.failTask(ctx, taskID, core.CodeAIUnavailable, err.Error())
		return
	}
	var result *VideoResult
	jobID := strings.TrimSpace(task.UpstreamJobID)
	videoReq := VideoRequest{
		Model: rp.Model, Prompt: params.Prompt, Size: params.Size, Duration: params.Duration,
		RefImages: refImages, RefVideos: refVideos, RefAudios: refAudios,
		Upload: s.mediaUploader("ai/video/refs"),
	}
	if resume {
		jp, ok := provider.(videoJobProvider)
		if !ok {
			s.failTask(ctx, taskID, core.CodeAIUnavailable, "该厂商不支持按任务 ID 恢复查询，请重新发起")
			return
		}
		result, err = s.pollVideoJob(ctx, taskID, jp, task.UpstreamJobID, params.Duration)
	} else if jp, ok := provider.(videoJobProvider); ok {
		// 提交成功即落库上游任务 ID；进程重启后据此恢复轮询，避免重复提交与重复计费。
		result, err = jp.GenerateVideoWithJob(ctx, videoReq, func(id string) {
			jobID = id
			_ = s.conn(ctx).Model(&GenerationTask{}).Where("id = ?", taskID).
				Updates(map[string]any{"upstream_job_id": id, "updated_at": nowUTC()}).Error
		})
		if err != nil && jobID != "" && isTransientPollError(err) {
			result, err = s.pollVideoJob(ctx, taskID, jp, jobID, params.Duration)
		}
	} else {
		result, err = provider.GenerateVideo(ctx, videoReq)
	}
	if err != nil {
		// 已拿到上游任务 ID 时，轮询超时/网络中断只代表「还没出结果」，
		// 保持 running 交给巡检继续按任务 ID 查询，不能按时间判失败。
		if jobID != "" && isTransientPollError(err) {
			_ = s.conn(ctx).Model(&GenerationTask{}).Where("id = ?", taskID).
				Updates(map[string]any{"updated_at": nowUTC()}).Error
			return
		}
		s.failTask(ctx, taskID, core.CodeAIUnavailable, err.Error())
		return
	}
	if len(result.Data) == 0 {
		s.failTask(ctx, taskID, core.CodeAIUnavailable, "厂商未返回有效视频")
		return
	}

	fileID := core.NewID()
	mime := result.Mime
	if mime == "" {
		mime = "video/mp4"
	}
	ext := "mp4"
	if strings.Contains(mime, "webm") {
		ext = "webm"
	}
	// 合规水印：视频叠加显式文字提示，并按国标写入隐式标识元数据。
	decision := s.watermarkFor(ctx, task)
	if decision.showExplicit || decision.implicit {
		result.Data, mime, ext = s.applyComplianceWatermark(ctx, decision, fileID, "video", result.Data, mime, ext)
	}
	path := storage.TenantObjectPath(ctx, "ai/video", fileID, ext)
	if err := s.st.Put(ctx, path, bytes.NewReader(result.Data), int64(len(result.Data)), mime); err != nil {
		s.failTask(ctx, taskID, core.CodeInternal, "保存视频失败: "+err.Error())
		return
	}
	// 数据库只保存对象路径的中转地址，避免云存储预签名链接过期。
	url := storage.MediaURL(path)
	duration := result.Duration
	if duration <= 0 {
		duration = params.Duration
	}
	meta := complianceMeta(map[string]any{
		"provider": rp.ProviderKey, "model": rp.Model, "prompt": params.Prompt, "duration": duration,
	}, decision, fileID)
	asset := Asset{
		ID:               core.NewID(),
		Kind:             CapVideo,
		TaskID:           task.ID,
		UserType:         task.UserType,
		UserID:           task.UserID,
		FileID:           fileID,
		URL:              url,
		SizeBytes:        int64(len(result.Data)),
		Mime:             mime,
		DurationMs:       duration * 1000,
		Source:           "generated",
		ModerationStatus: "approved",
		MetaJSON:         string(meta),
		CreatedAt:        nowUTC(),
	}
	if err := s.conn(ctx).Create(&asset).Error; err != nil {
		s.failTask(ctx, taskID, core.CodeInternal, err.Error())
		return
	}

	resultJSON, _ := json.Marshal(map[string]any{
		"assets":   []map[string]any{{"id": asset.ID, "url": asset.URL, "mime": asset.Mime}},
		"duration": duration,
		"provider": rp.ProviderKey,
		"model":    rp.Model,
	})
	row := UsageLog{
		Capability:    CapVideo,
		Scene:         task.Scene,
		Provider:      rp.ProviderKey,
		Model:         rp.Model,
		UserType:      task.UserType,
		UserID:        task.UserID,
		Quantity:      float64(duration),
		Unit:          "秒",
		LatencyMs:     int(time.Since(started).Milliseconds()),
		RequestID:     task.RequestID,
		UpstreamJobID: jobID,
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": task.Scene, "params": params,
		}),
		ResponseJSON: truncateRunes(string(resultJSON), logPayloadLimit),
	}
	pending := taskBilling{
		Meter: MeterInput{
			RequestID: task.RequestID, Capability: CapVideo, Scene: task.Scene,
			Provider: rp.ProviderKey, Model: rp.Model, Variant: VideoVariant(params.Size),
			UserType: task.UserType, UserID: task.UserID,
			Quantity: row.Quantity, Unit: row.Unit,
			InputImages: len(refImages), InputVideoSeconds: sumSeconds(params.RefVideoDurations), InputAudioSeconds: sumSeconds(params.RefAudioDurations),
		},
		Row: row,
	}
	billingRaw, _ := json.Marshal(pending)
	res := s.conn(ctx).Model(&GenerationTask{}).
		Where("id = ? AND status IN ?", taskID, []string{TaskRunning, TaskProcessing}).
		Updates(map[string]any{
			"status": TaskSucceeded, "progress": 100, "result_json": string(resultJSON),
			"provider": rp.ProviderKey, "model": rp.Model,
			"billing_status": BillingPending, "billing_json": string(billingRaw), "updated_at": nowUTC(),
		})
	if res.Error != nil || res.RowsAffected == 0 {
		// 取消已胜出或状态写入失败：停止交付、通知与结算，回收已生成素材。
		s.discardAssets(ctx, []Asset{asset})
		if res.Error == nil {
			cleanupTaskStagedRefs(taskID)
		}
		return
	}
	cleanupTaskStagedRefs(taskID)
	s.settleTaskBilling(ctx, taskID)
	s.sendWebhook(ctx, &task, TaskSucceeded, "")
}

// CreateDigitalHumanInput 创建数字人任务入参。
type CreateDigitalHumanInput struct {
	Prompt string
	// Image 人物形象图片：data URL 或公网地址，必填。
	Image string
	// Audio 驱动音频：data URL 或公网地址；为空时按 Prompt 文本驱动。
	Audio string
	// Voice 文本驱动时语音合成的音色；为空使用厂商默认音色。
	Voice string
	// Mode 清晰度档位：fast / standard / 2k / 4k。
	Mode string
	// Duration 驱动音频时长（秒），用于按秒预检与计费。
	Duration    float64
	ProviderKey string
	Model       string
	Scene       string
	RequestID   string
	UserType    string
	UserID      string
	WebhookURL  string
}

// CreateDigitalHumanTask 创建数字人异步任务：上传形象图片，文本或音频驱动，价格按秒。
func (s *Service) CreateDigitalHumanTask(ctx context.Context, in CreateDigitalHumanInput) (*TaskView, bool, error) {
	return s.createDigitalHumanTask(ctx, in, CapDigitalHuman)
}

// createDigitalHumanTask 按指定数字人能力创建任务：普通数字人与实时数字人共用任务链路，
// 但能力、模型目录与价目相互独立。
func (s *Service) createDigitalHumanTask(ctx context.Context, in CreateDigitalHumanInput, capability string) (*TaskView, bool, error) {
	if capability != CapRealtimeDigitalHuman {
		capability = CapDigitalHuman
	}
	prompt := strings.TrimSpace(in.Prompt)
	image := strings.TrimSpace(in.Image)
	audio := strings.TrimSpace(in.Audio)
	if image == "" {
		return nil, false, core.BadRequest("请上传一张人物形象图片")
	}
	if audio == "" && prompt == "" {
		return nil, false, core.BadRequest("请输入驱动文本或上传驱动音频")
	}
	if prompt != "" {
		if err := s.moderate(ctx, "digital_human", prompt); err != nil {
			return nil, false, err
		}
	}
	scene := strings.TrimSpace(in.Scene)
	if scene == "" {
		scene = "digital_human.avatar"
	}
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	var existing GenerationTask
	err := s.conn(ctx).Where("request_id = ? AND capability = ?", requestID, capability).First(&existing).Error
	if err == nil {
		view, err := s.taskView(ctx, existing)
		return view, false, err
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, core.Internal(err)
	}
	rp, err := s.resolve(ctx, capability, in.ProviderKey, in.Model)
	if err != nil {
		return nil, false, err
	}
	taskID := core.NewID()
	// 大体积 data URL 先落盘，任务参数只保存文件路径。
	images, _, audios, err := stageVideoRefs(taskID, []string{image}, nil, []string{audio})
	if err != nil {
		cleanupTaskStagedRefs(taskID)
		return nil, false, core.BadRequest("形象图片或音频处理失败: " + err.Error())
	}
	imagePath, audioPath := "", ""
	if len(images) > 0 {
		imagePath = images[0]
	}
	if len(audios) > 0 {
		audioPath = audios[0]
	}
	duration := in.Duration
	if duration < 0 {
		duration = 0
	}
	if duration == 0 && audioPath == "" && prompt != "" {
		// 文本驱动无已知时长：按语速估算（约 4 字/秒）用于预扣占用，实际以合成音频时长结算。
		duration = math.Round(float64(utf8.RuneCountInString(prompt))/4*100)/100 + 1
	}
	mode := normalizeDigitalHumanMode(in.Mode)
	params, _ := json.Marshal(map[string]any{
		"prompt": prompt, "image": imagePath, "audio": audioPath,
		"mode": mode, "duration": duration, "voice": strings.TrimSpace(in.Voice),
	})
	userType := in.UserType
	if userType == "" {
		userType = "member"
	}
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: capability, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model, Variant: DigitalHumanVariant(mode),
			Params:   map[string]string{"mode": DigitalHumanVariant(mode)},
			UserType: userType, UserID: in.UserID,
			Quantity: duration, Unit: "秒",
		}); err != nil {
			cleanupTaskStagedRefs(taskID)
			return nil, false, err
		}
	}
	task := GenerationTask{
		ID:          taskID,
		Capability:  capability,
		Scene:       scene,
		Provider:    rp.ProviderKey,
		Model:       rp.Model,
		UserType:    userType,
		UserID:      in.UserID,
		ParamsJSON:  string(params),
		Status:      TaskQueued,
		RequestID:   requestID,
		MaxAttempts: 3,
		WebhookURL:  strings.TrimSpace(in.WebhookURL),
		CreatedAt:   nowUTC(),
		UpdatedAt:   nowUTC(),
	}
	if err := s.conn(ctx).Create(&task).Error; err != nil {
		cleanupTaskStagedRefs(taskID)
		if view, ok := s.existingTaskForRequest(ctx, requestID, capability); ok {
			return view, false, nil
		}
		s.releaseHold(ctx, requestID)
		return nil, false, core.Internal(err)
	}
	workerCtx := context.WithoutCancel(ctx)
	if s.q != nil && s.q.Enabled() {
		if err := s.q.Enqueue(workerCtx, queue.QueueVideo, TaskTypeDigitalHuman, map[string]string{"taskId": task.ID}); err == nil {
			view, err := s.taskView(ctx, task)
			return view, true, err
		}
	}
	go s.executeDigitalHuman(context.WithoutCancel(ctx), task.ID)
	view, err := s.taskView(ctx, task)
	return view, true, err
}

func (s *Service) executeDigitalHuman(ctx context.Context, taskID string) {
	ctx, _ = withUpstreamCapture(ctx)
	defer func() {
		if r := recover(); r != nil {
			s.failTask(ctx, taskID, core.CodeAIUnavailable, fmt.Sprintf("任务执行异常: %v", r))
		}
	}()
	var task GenerationTask
	if err := s.conn(ctx).Where("id = ?", taskID).First(&task).Error; err != nil {
		return
	}
	resume := task.Status == TaskRunning
	if task.Status != TaskQueued && !resume {
		return
	}
	if resume && strings.TrimSpace(task.UpstreamJobID) == "" {
		s.failTask(ctx, taskID, core.CodeAIUnavailable, "任务执行中断且无法恢复查询，请重新发起")
		return
	}
	if resume {
		// 恢复执行：沿用上游任务 ID 继续查询，不重复提交；仅当任务仍处于运行中才继续处理。
		res := s.conn(ctx).Model(&GenerationTask{}).
			Where("id = ? AND status = ?", taskID, TaskRunning).
			Updates(map[string]any{"progress": 30, "updated_at": nowUTC()})
		if res.Error != nil || res.RowsAffected == 0 {
			return
		}
	} else {
		// 条件认领：仅排队任务可被本次执行接管，避免与取消或重复投递竞争。
		res := s.conn(ctx).Model(&GenerationTask{}).
			Where("id = ? AND status = ?", taskID, TaskQueued).
			Updates(map[string]any{"status": TaskRunning, "progress": 20, "updated_at": nowUTC()})
		if res.Error != nil || res.RowsAffected == 0 {
			return
		}
	}
	var params struct {
		Prompt   string  `json:"prompt"`
		Image    string  `json:"image"`
		Audio    string  `json:"audio"`
		Mode     string  `json:"mode"`
		Duration float64 `json:"duration"`
		Voice    string  `json:"voice"`
	}
	_ = json.Unmarshal([]byte(task.ParamsJSON), &params)
	var imageData, audioData []byte
	var imageMime, imageURL, audioMime, audioURL string
	audioSeconds := params.Duration
	// 恢复执行时无需重新准备素材（尤其避免重复做文本驱动语音合成），直接查询上游结果。
	if !resume {
		images, err := s.loadStagedRefs(ctx, []string{params.Image})
		if err != nil {
			s.failTask(ctx, taskID, core.CodeBadRequest, err.Error())
			return
		}
		audios, err := s.loadStagedRefs(ctx, []string{params.Audio})
		if err != nil {
			s.failTask(ctx, taskID, core.CodeBadRequest, err.Error())
			return
		}
		var imageRaw, audioRaw string
		if len(images) > 0 {
			imageRaw = images[0]
		}
		if len(audios) > 0 {
			audioRaw = audios[0]
		}
		if strings.TrimSpace(imageRaw) == "" {
			s.failTask(ctx, taskID, core.CodeBadRequest, "缺少人物形象图片")
			return
		}
		imageData, imageMime, imageURL, err = localMediaPayload(imageRaw)
		if err != nil {
			s.failTask(ctx, taskID, core.CodeInternal, "形象图片处理失败: "+err.Error())
			return
		}
		audioData, audioMime, audioURL, err = localMediaPayload(audioRaw)
		if err != nil {
			s.failTask(ctx, taskID, core.CodeInternal, "驱动音频处理失败: "+err.Error())
			return
		}
		if len(audioData) == 0 && audioURL == "" {
			// 文本驱动：先用语音合成能力生成驱动音频。
			data, mime, terr := s.synthesizeDigitalHumanAudio(ctx, params.Prompt, params.Voice)
			if terr != nil {
				s.failTask(ctx, taskID, appCode(terr), terr.Error())
				return
			}
			audioData, audioMime = data, mime
		}
		// 上游按音频时长计费，缺省会自行探测媒体时长并失败，这里先算好再提交。
		if len(audioData) > 0 {
			if d := mediaDurationSeconds(audioData, audioMime); d > 0 {
				audioSeconds = math.Round(d*100) / 100
			}
		}
	}

	started := time.Now()
	capability := task.Capability
	if capability != CapRealtimeDigitalHuman {
		capability = CapDigitalHuman
	}
	rp, err := s.resolve(ctx, capability, task.Provider, task.Model)
	if err != nil {
		s.failTask(ctx, taskID, appCode(err), err.Error())
		return
	}
	provider, err := digitalHumanProviderFor(rp)
	if err != nil {
		s.failTask(ctx, taskID, core.CodeAIUnavailable, err.Error())
		return
	}
	var result *DigitalHumanResult
	jobID := strings.TrimSpace(task.UpstreamJobID)
	dhReq := DigitalHumanRequest{
		Model: rp.Model, Prompt: params.Prompt,
		ImageURL: imageURL, ImageData: imageData, ImageMime: imageMime,
		AudioURL: audioURL, AudioData: audioData, AudioMime: audioMime,
		Mode: params.Mode, Duration: int(math.Round(audioSeconds)),
		Upload: s.mediaUploader("ai/digital-human/refs"),
	}
	if resume {
		jp, ok := provider.(digitalHumanJobProvider)
		if !ok {
			s.failTask(ctx, taskID, core.CodeAIUnavailable, "该厂商不支持按任务 ID 恢复查询，请重新发起")
			return
		}
		result, err = jp.PollDigitalHuman(ctx, task.UpstreamJobID)
		if err != nil && isTransientPollError(err) {
			// 上游仍在生成：保持 running，等待巡检再次恢复查询，不按超时判失败。
			_ = s.conn(ctx).Model(&GenerationTask{}).Where("id = ?", taskID).
				Updates(map[string]any{"updated_at": nowUTC()}).Error
			return
		}
	} else if jp, ok := provider.(digitalHumanJobProvider); ok {
		// 提交成功即落库上游任务 ID；进程重启后据此恢复轮询，避免重复提交与重复计费。
		var serr error
		jobID, serr = jp.SubmitDigitalHuman(ctx, dhReq)
		if serr != nil {
			s.failTask(ctx, taskID, core.CodeAIUnavailable, serr.Error())
			return
		}
		_ = s.conn(ctx).Model(&GenerationTask{}).Where("id = ?", taskID).
			Updates(map[string]any{"upstream_job_id": jobID, "progress": 40, "updated_at": nowUTC()}).Error
		result, err = jp.PollDigitalHuman(ctx, jobID)
	} else {
		result, err = provider.GenerateDigitalHuman(ctx, dhReq)
	}
	if err != nil {
		// 已拿到上游任务 ID 时，轮询超时/网络中断只代表「还没出结果」，
		// 保持 running 交给巡检继续按任务 ID 查询，不能按时间判失败。
		if jobID != "" && isTransientPollError(err) {
			_ = s.conn(ctx).Model(&GenerationTask{}).Where("id = ?", taskID).
				Updates(map[string]any{"updated_at": nowUTC()}).Error
			return
		}
		s.failTask(ctx, taskID, core.CodeAIUnavailable, err.Error())
		return
	}
	if len(result.Data) == 0 {
		s.failTask(ctx, taskID, core.CodeAIUnavailable, "厂商未返回有效数字人视频")
		return
	}

	fileID := core.NewID()
	mime := result.Mime
	if mime == "" {
		mime = "video/mp4"
	}
	ext := "mp4"
	if strings.Contains(mime, "webm") {
		ext = "webm"
	}
	// 合规水印：数字人视频叠加显式文字提示，并按国标写入隐式标识元数据。
	decision := s.watermarkFor(ctx, task)
	if decision.showExplicit || decision.implicit {
		result.Data, mime, ext = s.applyComplianceWatermark(ctx, decision, fileID, "video", result.Data, mime, ext)
	}
	path := storage.TenantObjectPath(ctx, "ai/digital-human", fileID, ext)
	if err := s.st.Put(ctx, path, bytes.NewReader(result.Data), int64(len(result.Data)), mime); err != nil {
		s.failTask(ctx, taskID, core.CodeInternal, "保存数字人视频失败: "+err.Error())
		return
	}
	url := storage.MediaURL(path)
	duration := result.Duration
	if duration <= 0 {
		duration = audioSeconds
	}
	if duration <= 0 {
		duration = 1
	}
	drive := "audio"
	if strings.TrimSpace(params.Audio) == "" {
		drive = "text"
	}
	meta := complianceMeta(map[string]any{
		"provider": rp.ProviderKey, "model": rp.Model, "prompt": params.Prompt,
		"duration": duration, "mode": digitalHumanVariantSafe(params.Mode), "drive": drive,
	}, decision, fileID)
	asset := Asset{
		ID: core.NewID(),
		// 数字人作品使用独立类型，避免混入普通视频作品列表。
		Kind:             "digital",
		TaskID:           task.ID,
		UserType:         task.UserType,
		UserID:           task.UserID,
		FileID:           fileID,
		URL:              url,
		SizeBytes:        int64(len(result.Data)),
		Mime:             mime,
		DurationMs:       int(math.Round(duration * 1000)),
		Source:           "generated",
		ModerationStatus: "approved",
		MetaJSON:         string(meta),
		CreatedAt:        nowUTC(),
	}
	if err := s.conn(ctx).Create(&asset).Error; err != nil {
		s.failTask(ctx, taskID, core.CodeInternal, err.Error())
		return
	}

	resultJSON, _ := json.Marshal(map[string]any{
		"assets":   []map[string]any{{"id": asset.ID, "url": asset.URL, "mime": asset.Mime}},
		"duration": duration,
		"provider": rp.ProviderKey,
		"model":    rp.Model,
	})
	row := UsageLog{
		Capability:    capability,
		Scene:         task.Scene,
		Provider:      rp.ProviderKey,
		Model:         rp.Model,
		UserType:      task.UserType,
		UserID:        task.UserID,
		Quantity:      duration,
		Unit:          "秒",
		LatencyMs:     int(time.Since(started).Milliseconds()),
		RequestID:     task.RequestID,
		UpstreamJobID: jobID,
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": task.Scene, "params": params,
		}),
		ResponseJSON: truncateRunes(string(resultJSON), logPayloadLimit),
	}
	pending := taskBilling{
		Meter: MeterInput{
			RequestID: task.RequestID, Capability: capability, Scene: task.Scene,
			Provider: rp.ProviderKey, Model: rp.Model, Variant: DigitalHumanVariant(params.Mode),
			Params:   map[string]string{"mode": DigitalHumanVariant(params.Mode)},
			UserType: task.UserType, UserID: task.UserID,
			Quantity: duration, Unit: "秒", InputImages: 1,
		},
		Row: row,
	}
	billingRaw, _ := json.Marshal(pending)
	res := s.conn(ctx).Model(&GenerationTask{}).
		Where("id = ? AND status IN ?", taskID, []string{TaskRunning, TaskProcessing}).
		Updates(map[string]any{
			"status": TaskSucceeded, "progress": 100, "result_json": string(resultJSON),
			"provider": rp.ProviderKey, "model": rp.Model,
			"billing_status": BillingPending, "billing_json": string(billingRaw), "updated_at": nowUTC(),
		})
	if res.Error != nil || res.RowsAffected == 0 {
		// 取消已胜出或状态写入失败：停止交付、通知与结算，回收已生成素材。
		s.discardAssets(ctx, []Asset{asset})
		if res.Error == nil {
			cleanupTaskStagedRefs(taskID)
		}
		return
	}
	cleanupTaskStagedRefs(taskID)
	s.settleTaskBilling(ctx, taskID)
	s.sendWebhook(ctx, &task, TaskSucceeded, "")
}

// digitalHumanVariantSafe 返回价目规格，空值时回退 standard。
func digitalHumanVariantSafe(mode string) string {
	if strings.TrimSpace(mode) == "" {
		return "standard"
	}
	return DigitalHumanVariant(mode)
}

// publicMediaURL 把 data URL 素材落到对象存储并返回公网地址；已有公网地址时原样返回。
func (s *Service) publicMediaURL(ctx context.Context, folder, kind, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "oss://") {
		return raw, nil
	}
	if !strings.HasPrefix(raw, "data:") {
		return raw, nil
	}
	data, mime, err := decodeRefDataURL(raw)
	if err != nil {
		return "", err
	}
	return s.storeMedia(ctx, folder, kind, mime, data)
}

// localMediaPayload 拆分参考素材：data URL 解出字节，公网地址原样返回。
func localMediaPayload(raw string) ([]byte, string, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, "", "", nil
	}
	if strings.HasPrefix(raw, "data:") {
		data, mime, err := decodeRefDataURL(raw)
		if err != nil {
			return nil, "", "", err
		}
		return data, mime, "", nil
	}
	return nil, "", raw, nil
}

// storeMedia 保存素材到对象存储并返回 24 小时有效的公网地址。
func (s *Service) storeMedia(ctx context.Context, folder, kind, mime string, data []byte) (string, error) {
	ext := strings.TrimPrefix(refFileExt(kind, mime), ".")
	path := storage.TenantObjectPath(ctx, folder, core.NewID(), ext)
	if err := s.st.Put(ctx, path, bytes.NewReader(data), int64(len(data)), mime); err != nil {
		return "", fmt.Errorf("保存素材失败: %w", err)
	}
	return s.st.URL(ctx, path, 24*time.Hour)
}

// mediaUploader 返回把内联素材转存到对象存储并换取公网地址的回调，供只接受公网地址的厂商使用。
func (s *Service) mediaUploader(folder string) MediaUploadFunc {
	return func(ctx context.Context, kind string, data []byte, mime string) (string, error) {
		if len(data) == 0 {
			return "", fmt.Errorf("素材内容为空")
		}
		if strings.TrimSpace(mime) == "" {
			mime = "application/octet-stream"
		}
		return s.storeMedia(ctx, folder, kind, mime, data)
	}
}

// synthesizeDigitalHumanAudio 文本驱动：调用已配置的语音合成能力生成驱动音频。
func (s *Service) synthesizeDigitalHumanAudio(ctx context.Context, text, voice string) ([]byte, string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, "", core.BadRequest("请输入驱动文本")
	}
	rp, err := s.resolve(ctx, CapTTS, "", "")
	if err != nil {
		return nil, "", core.AIUnavailable("未配置语音合成厂商，请改用音频驱动")
	}
	provider, err := speechProviderFor(rp)
	if err != nil {
		return nil, "", core.AIUnavailable("未配置可用的语音合成能力，请改用音频驱动")
	}
	voice = strings.TrimSpace(voice)
	if voice == "" {
		voice = "alloy"
	}
	result, err := provider.Speech(ctx, SpeechRequest{Model: rp.Model, Input: text, Voice: voice, Format: "mp3"})
	if err != nil {
		return nil, "", core.AIUnavailable("文本转语音失败: " + err.Error())
	}
	return result.Data, result.Mime, nil
}

func (s *Service) CreateImageTask(ctx context.Context, in CreateImageInput) (*TaskView, bool, error) {
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return nil, false, core.BadRequest("请输入生图提示词")
	}
	if in.N <= 0 {
		in.N = 1
	}
	if in.N > 4 {
		in.N = 4
	}
	if err := s.moderate(ctx, "image", prompt); err != nil {
		return nil, false, err
	}
	scene := in.Scene
	if scene == "" {
		scene = "image.text2img"
	}
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	var existing GenerationTask
	err := s.conn(ctx).Where("request_id = ? AND capability = ?", requestID, CapImage).First(&existing).Error
	if err == nil {
		view, err := s.taskView(ctx, existing)
		return view, false, err
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, core.Internal(err)
	}
	rp, err := s.resolve(ctx, CapImage, in.ProviderKey, in.Model)
	if err != nil {
		return nil, false, err
	}
	// 动图输出只在请求的模型被真正采用时生效：未配置该模型、已回退到其他模型时按普通静态图生成。
	outputFormat := strings.ToLower(strings.TrimSpace(in.OutputFormat))
	requestedModel := strings.TrimSpace(in.Model)
	if outputFormat == "gif" && (requestedModel == "" || !strings.EqualFold(requestedModel, rp.Model)) {
		outputFormat = ""
	}
	// 参考图：优先使用多图列表，兼容旧的单图字段。
	refs := make([]string, 0, len(in.RefImages)+1)
	for _, ref := range in.RefImages {
		if v := strings.TrimSpace(ref); v != "" {
			refs = append(refs, v)
		}
	}
	if len(refs) == 0 {
		if v := strings.TrimSpace(in.RefImage); v != "" {
			refs = []string{v}
		}
	}
	if len(refs) > 10 {
		return nil, false, core.BadRequest("参考图最多 10 张")
	}
	for _, ref := range refs {
		if len(ref) > 8<<20 {
			return nil, false, core.BadRequest("参考图过大，请压缩到 8MB 以内")
		}
	}
	taskID := core.NewID()
	// 参考图先落盘，避免大体积 data URL 进入任务参数与轮询响应。
	stagedRefs, _, _, err := stageVideoRefs(taskID, refs, nil, nil)
	if err != nil {
		cleanupTaskStagedRefs(taskID)
		return nil, false, core.BadRequest("参考图处理失败: " + err.Error())
	}
	paramMap := map[string]any{"prompt": prompt, "size": in.Size, "n": in.N}
	if outputFormat == "gif" {
		paramMap["output_format"] = "gif"
	}
	if len(stagedRefs) > 0 {
		paramMap["ref_images"] = stagedRefs
	}
	params, _ := json.Marshal(paramMap)
	userType := in.UserType
	if userType == "" {
		userType = "member"
	}
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapImage, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model, Variant: ImageVariant(in.Size),
			UserType: userType, UserID: in.UserID,
			Quantity: float64(in.N), Unit: "张",
		}); err != nil {
			cleanupTaskStagedRefs(taskID)
			return nil, false, err
		}
	}
	task := GenerationTask{
		ID:          taskID,
		Capability:  CapImage,
		Scene:       scene,
		Provider:    rp.ProviderKey,
		Model:       rp.Model,
		UserType:    userType,
		UserID:      in.UserID,
		ParamsJSON:  string(params),
		Status:      TaskQueued,
		RequestID:   requestID,
		MaxAttempts: 3,
		WebhookURL:  strings.TrimSpace(in.WebhookURL),
		CreatedAt:   nowUTC(),
		UpdatedAt:   nowUTC(),
	}
	if err := s.conn(ctx).Create(&task).Error; err != nil {
		cleanupTaskStagedRefs(taskID)
		if view, ok := s.existingTaskForRequest(ctx, requestID, CapImage); ok {
			return view, false, nil
		}
		s.releaseHold(ctx, requestID)
		return nil, false, core.Internal(err)
	}

	workerCtx := context.WithoutCancel(ctx)
	if s.q != nil && s.q.Enabled() {
		if err := s.q.Enqueue(workerCtx, queue.QueueImage, TaskTypeImage, map[string]string{"taskId": task.ID}); err == nil {
			view, err := s.taskView(ctx, task)
			return view, true, err
		}
	}
	go s.executeImage(workerCtx, task.ID)
	view, err := s.taskView(ctx, task)
	return view, true, err
}

func (s *Service) executeImage(ctx context.Context, taskID string) {
	ctx, _ = withUpstreamCapture(ctx)
	defer func() {
		if r := recover(); r != nil {
			s.failTask(ctx, taskID, core.CodeAIUnavailable, fmt.Sprintf("任务执行异常: %v", r))
		}
	}()
	var task GenerationTask
	if err := s.conn(ctx).Where("id = ?", taskID).First(&task).Error; err != nil {
		return
	}
	// 已拿到上游任务 ID 的运行中任务通过轮询恢复，避免中断后被误判失败。
	jobID := strings.TrimSpace(task.UpstreamJobID)
	resume := task.Status == TaskRunning && jobID != ""
	if task.Status != TaskQueued && !resume {
		return
	}
	if !resume {
		// 条件认领：仅排队任务可被本次执行接管，避免与取消或重复投递竞争。
		res := s.conn(ctx).Model(&GenerationTask{}).
			Where("id = ? AND status = ?", taskID, TaskQueued).
			Updates(map[string]any{"status": TaskRunning, "progress": 10, "updated_at": nowUTC()})
		if res.Error != nil || res.RowsAffected == 0 {
			return
		}
	} else {
		// 恢复轮询前确认任务仍处于运行中，已取消/已完成的任务不再继续。
		res := s.conn(ctx).Model(&GenerationTask{}).
			Where("id = ? AND status = ?", taskID, TaskRunning).
			Updates(map[string]any{"updated_at": nowUTC()})
		if res.Error != nil || res.RowsAffected == 0 {
			return
		}
	}

	var params struct {
		Prompt       string   `json:"prompt"`
		Size         string   `json:"size"`
		N            int      `json:"n"`
		OutputFormat string   `json:"output_format"`
		RefImage     string   `json:"ref_image"`
		RefImages    []string `json:"ref_images"`
	}
	_ = json.Unmarshal([]byte(task.ParamsJSON), &params)
	if params.N <= 0 {
		params.N = 1
	}
	// 数量上限与前端一致，避免单任务产生过多上游调用。
	if params.N > 4 {
		params.N = 4
	}
	// 参考图：从落盘文件或 /api/media 对象存储还原为 data URL，任务结束后清理。
	refs, err := s.loadStagedRefs(ctx, params.RefImages)
	if err != nil {
		s.failTask(ctx, taskID, core.CodeBadRequest, err.Error())
		return
	}
	if len(refs) == 0 {
		if v := strings.TrimSpace(params.RefImage); v != "" {
			resolved, rerr := s.loadStagedRefs(ctx, []string{v})
			if rerr != nil {
				s.failTask(ctx, taskID, core.CodeBadRequest, rerr.Error())
				return
			}
			if len(resolved) > 0 {
				refs = resolved
			} else {
				refs = []string{v}
			}
		}
	}
	started := time.Now()
	rp, err := s.resolve(ctx, CapImage, task.Provider, task.Model)
	if err != nil {
		s.failTask(ctx, taskID, appCode(err), err.Error())
		return
	}
	provider, err := imageProviderFor(rp)
	if err != nil {
		s.failTask(ctx, taskID, core.CodeAIUnavailable, err.Error())
		return
	}
	imageReq := ImageRequest{Model: rp.Model, Prompt: params.Prompt, Size: params.Size, N: params.N, OutputFormat: params.OutputFormat, RefImages: refs}
	// 同一厂商模型限制并发生图数，避免批量任务同时提交触发上游 429；
	// 恢复轮询走查询接口，不占用提交槽位。
	slotKey := task.Provider + "|" + rp.Model
	if !resume {
		if !s.imageSlots.acquire(ctx, slotKey, imageConcurrency(task.Provider)) {
			s.failTask(ctx, taskID, core.CodeAIUnavailable, "任务已取消")
			return
		}
		defer s.imageSlots.release(slotKey)
	}
	var result *ImageResult
	if resume {
		jp, ok := provider.(imageJobProvider)
		if !ok {
			s.failTask(ctx, taskID, core.CodeAIUnavailable, "该厂商生图任务无法恢复，请重新发起")
			return
		}
		result, err = jp.PollImageTask(ctx, jobID)
	} else if jp, ok := provider.(imageJobProvider); ok {
		result, err = jp.GenerateWithJob(ctx, imageReq, func(id string) {
			jobID = id
			_ = s.conn(ctx).Model(&GenerationTask{}).Where("id = ?", taskID).
				Updates(map[string]any{"upstream_job_id": id, "updated_at": nowUTC()}).Error
		})
	} else {
		result, err = provider.Generate(ctx, imageReq)
	}
	if err != nil {
		// 已拿到上游任务 ID 时，轮询超时/网络中断只代表「还没出结果」，
		// 保持 running 交给巡检继续按任务 ID 查询，不能按时间判失败。
		if jobID != "" && isTransientPollError(err) {
			_ = s.conn(ctx).Model(&GenerationTask{}).Where("id = ?", taskID).
				Updates(map[string]any{"updated_at": nowUTC()}).Error
			return
		}
		s.failTask(ctx, taskID, core.CodeAIUnavailable, err.Error())
		return
	}
	// 动图封面：上游部分渠道会静默回退成静态图，追加动图指令重试，直到拿到 GIF 或达到次数上限。
	if !resume && strings.EqualFold(params.OutputFormat, "gif") {
		for attempt := 1; attempt < gifCoverMaxAttempts && !s.imageResultHasGIF(ctx, result); attempt++ {
			retryReq := imageReq
			retryReq.Prompt = params.Prompt + "\n\n输出要求：必须是循环播放的 GIF 动图（animated GIF, seamless loop），不要输出静态图片。"
			var more *ImageResult
			if jp, ok := provider.(imageJobProvider); ok {
				more, err = jp.GenerateWithJob(ctx, retryReq, func(id string) {
					jobID = id
					_ = s.conn(ctx).Model(&GenerationTask{}).Where("id = ?", taskID).
						Updates(map[string]any{"upstream_job_id": id, "updated_at": nowUTC()}).Error
				})
			} else {
				more, err = provider.Generate(ctx, retryReq)
			}
			if err != nil {
				break
			}
			result = more
		}
	}
	// 部分图片模型单次只返回一张（会忽略 n），按请求数量继续补齐，保证「生成数量」有效。
	for attempt := 0; params.N > 1 && len(result.Outputs) < params.N && attempt < params.N-1; attempt++ {
		more, err := provider.Generate(ctx, ImageRequest{Model: rp.Model, Prompt: params.Prompt, Size: params.Size, N: 1, RefImages: refs})
		if err != nil {
			break
		}
		if more.RevisedPrompt != "" {
			result.RevisedPrompt = more.RevisedPrompt
		}
		result.Outputs = append(result.Outputs, more.Outputs...)
	}
	// 厂商一次返回多于请求数量时按请求数量裁剪。
	if len(result.Outputs) > params.N {
		result.Outputs = result.Outputs[:params.N]
	}

	assets := make([]Asset, 0, len(result.Outputs))
	for _, out := range result.Outputs {
		asset, err := s.saveImageAsset(ctx, task, out, rp.ProviderKey, rp.Model)
		if err != nil {
			s.discardAssets(ctx, assets)
			s.failTask(ctx, taskID, core.CodeInternal, err.Error())
			return
		}
		assets = append(assets, *asset)
	}
	if len(assets) == 0 {
		s.failTask(ctx, taskID, core.CodeAIUnavailable, "厂商未返回有效图像")
		return
	}

	assetViews := make([]map[string]any, 0, len(assets))
	for _, a := range assets {
		assetViews = append(assetViews, map[string]any{"id": a.ID, "url": a.URL, "mime": a.Mime})
	}
	resultJSON, _ := json.Marshal(map[string]any{
		"assets":        assetViews,
		"revisedPrompt": result.RevisedPrompt,
		"provider":      rp.ProviderKey,
		"model":         rp.Model,
	})
	inputImages := len(refs)
	row := UsageLog{
		Capability:    CapImage,
		Scene:         task.Scene,
		Provider:      rp.ProviderKey,
		Model:         rp.Model,
		UserType:      task.UserType,
		UserID:        task.UserID,
		Quantity:      float64(len(assets)),
		Unit:          "张",
		LatencyMs:     int(time.Since(started).Milliseconds()),
		RequestID:     task.RequestID,
		UpstreamJobID: jobID,
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": task.Scene, "params": params,
		}),
		ResponseJSON: truncateRunes(string(resultJSON), logPayloadLimit),
	}
	pending := taskBilling{
		Meter: MeterInput{
			RequestID: task.RequestID, Capability: CapImage, Scene: task.Scene,
			Provider: rp.ProviderKey, Model: rp.Model, Variant: ImageVariant(params.Size),
			UserType: task.UserType, UserID: task.UserID,
			Quantity: row.Quantity, Unit: row.Unit, InputImages: inputImages,
		},
		Row: row,
	}
	billingRaw, _ := json.Marshal(pending)
	res := s.conn(ctx).Model(&GenerationTask{}).
		Where("id = ? AND status IN ?", taskID, []string{TaskRunning, TaskProcessing}).
		Updates(map[string]any{
			"status": TaskSucceeded, "progress": 100, "result_json": string(resultJSON),
			"provider": rp.ProviderKey, "model": rp.Model,
			"billing_status": BillingPending, "billing_json": string(billingRaw), "updated_at": nowUTC(),
		})
	if res.Error != nil || res.RowsAffected == 0 {
		// 取消已胜出或状态写入失败：停止交付、通知与结算，回收已生成素材。
		s.discardAssets(ctx, assets)
		if res.Error == nil {
			cleanupTaskStagedRefs(taskID)
		}
		return
	}
	cleanupTaskStagedRefs(taskID)
	s.settleTaskBilling(ctx, taskID)
	s.sendWebhook(ctx, &task, TaskSucceeded, "")
}

// gifMinFrameDelayCs 动图最小单帧时长（1/100 秒）。上游默认约 220ms，播放明显偏快，
// 入库前把过快的帧统一放慢到 500ms，让循环播放更自然。
const gifMinFrameDelayCs = 50

// slowGIFPlayback 按 GIF 结构逐块解析，把单帧间隔小于 minCs 的帧改慢；不重新编码，画质无损。
func slowGIFPlayback(data []byte, minCs int) []byte {
	if len(data) < 13 || !bytes.HasPrefix(data, []byte("GIF8")) {
		return data
	}
	out := append([]byte(nil), data...)
	pos := 13
	// 全局颜色表：存在时按位深跳过。
	if out[10]&0x80 != 0 {
		pos += 3 * (1 << ((out[10] & 0x07) + 1))
	}
	for pos < len(out) {
		switch out[pos] {
		case 0x21: // 扩展块：0x21 + 标签 + 子块序列
			if pos+1 >= len(out) {
				return out
			}
			label := out[pos+1]
			pos += 2
			// 图形控制扩展：size(1) + packed(1) + delay(2) + 透明色索引(1) + 终止符(1)。
			if label == 0xF9 && pos < len(out) && out[pos] == 4 && pos+5 < len(out) {
				delayPos := pos + 2
				delay := int(out[delayPos]) | int(out[delayPos+1])<<8
				if delay < minCs {
					out[delayPos] = byte(minCs)
					out[delayPos+1] = byte(minCs >> 8)
				}
			}
			pos = skipGIFSubBlocks(out, pos)
		case 0x2C: // 图像描述符：9 字节 + 可选局部颜色表 + LZW 数据
			if pos+10 > len(out) {
				return out
			}
			packed := out[pos+9]
			pos += 10
			if packed&0x80 != 0 {
				pos += 3 * (1 << ((packed & 0x07) + 1))
			}
			pos++ // LZW 最小码长
			pos = skipGIFSubBlocks(out, pos)
		case 0x3B: // 文件结束
			return out
		default:
			return out
		}
	}
	return out
}

// skipGIFSubBlocks 跳过 GIF 子块序列，返回终止符之后的位置。
func skipGIFSubBlocks(data []byte, pos int) int {
	for pos < len(data) {
		size := int(data[pos])
		pos++
		if size == 0 {
			return pos
		}
		pos += size
	}
	return pos
}

// gifCoverMaxAttempts 动图封面单任务最多尝试次数：上游部分渠道会静默返回静态图。
const gifCoverMaxAttempts = 3

// imageResultHasGIF 判断生图结果是否包含 GIF 动图；外链结果先下载到内存，落盘时直接复用。
func (s *Service) imageResultHasGIF(ctx context.Context, result *ImageResult) bool {
	for i := range result.Outputs {
		out := &result.Outputs[i]
		if len(out.Data) == 0 && strings.TrimSpace(out.URL) != "" {
			if data, mime, err := downloadImage(ctx, out.URL); err == nil {
				out.Data, out.Mime = data, mime
			}
		}
		if bytes.HasPrefix(out.Data, []byte("GIF8")) || strings.Contains(strings.ToLower(out.Mime), "gif") {
			return true
		}
	}
	return false
}

// imageExt 按 MIME 推断图片扩展名。
func imageExt(mime string) string {
	m := strings.ToLower(mime)
	switch {
	case strings.Contains(m, "svg"):
		return "svg"
	case strings.Contains(m, "jpeg"), strings.Contains(m, "jpg"):
		return "jpg"
	case strings.Contains(m, "webp"):
		return "webp"
	case strings.Contains(m, "gif"):
		return "gif"
	case strings.Contains(m, "bmp"):
		return "bmp"
	default:
		return "png"
	}
}

func (s *Service) saveImageAsset(ctx context.Context, task GenerationTask, out ImageOutput, providerKey, model string) (*Asset, error) {
	fileID := core.NewID()
	// 部分厂商（OpenAI 兼容接口）只返回图片外链，先下载到本地存储，
	// 避免把会过期的上游地址直接落库。
	if len(out.Data) == 0 && strings.TrimSpace(out.URL) != "" {
		data, mime, err := downloadImage(ctx, out.URL)
		if err == nil {
			out.Data, out.Mime = data, mime
		}
	}
	mime := out.Mime
	if mime == "" {
		mime = "image/png"
	}
	// 动图封面：把过快的帧间隔放慢，避免循环播放显得急促（只改时间字段，不重新编码）。
	if len(out.Data) > 0 && strings.Contains(strings.ToLower(mime), "gif") {
		out.Data = slowGIFPlayback(out.Data, gifMinFrameDelayCs)
	}
	// 合规水印：显式文字绘制到图片像素，隐式标识写入文件元数据（JPEG XMP / PNG iTXt）。
	decision := s.watermarkFor(ctx, task)
	ext := imageExt(mime)
	if len(out.Data) > 0 && (decision.showExplicit || decision.implicit) {
		out.Data, mime, ext = s.applyComplianceWatermark(ctx, decision, fileID, "image", out.Data, mime, ext)
	}
	url := out.URL
	var size int64
	if len(out.Data) > 0 {
		path := storage.TenantObjectPath(ctx, "ai/image", fileID, ext)
		if err := s.st.Put(ctx, path, bytes.NewReader(out.Data), int64(len(out.Data)), mime); err != nil {
			return nil, fmt.Errorf("保存图像失败: %w", err)
		}
		size = int64(len(out.Data))
		url = storage.MediaURL(path)
	}
	if url == "" {
		return nil, fmt.Errorf("厂商未返回图像地址")
	}
	meta := complianceMeta(map[string]any{"provider": providerKey, "model": model}, decision, fileID)
	asset := Asset{
		ID:               core.NewID(),
		Kind:             CapImage,
		UserType:         task.UserType,
		UserID:           task.UserID,
		FileID:           fileID,
		URL:              url,
		SizeBytes:        size,
		Mime:             mime,
		Source:           "generated",
		TaskID:           task.ID,
		ModerationStatus: "pending",
		MetaJSON:         string(meta),
		CreatedAt:        nowUTC(),
	}
	if err := s.conn(ctx).Create(&asset).Error; err != nil {
		return nil, err
	}
	return &asset, nil
}

// AutoCreateInput 自动创作入参：能力由后台根据提示词判断。
type AutoCreateInput struct {
	Prompt    string
	Images    []string
	Videos    []string
	Audios    []string
	Scene     string
	RequestID string
	UserType  string
	UserID    string
}

// AutoCreateResult 自动创作结果：对话返回文本，图片/视频返回待轮询任务，音乐/语音直接返回资产。
type AutoCreateResult struct {
	Kind  string     `json:"kind"`
	Text  string     `json:"text,omitempty"`
	Asset *AssetView `json:"asset,omitempty"`
	Task  *TaskView  `json:"task,omitempty"`
}

// DetectCapability 根据提示词关键词判断应调用的能力，无法判断时按对话处理。
func DetectCapability(prompt string, hasImage bool) string {
	text := strings.ToLower(prompt)
	switch {
	case containsAny(text, "视频", "短片", "动画", "数字人", "video", "clip", "animation"):
		return CapVideo
	case containsAny(text, "图片", "画像", "海报", "头像", "插画", "绘画", "配图", "logo", "image", "poster", "avatar", "illustrat"):
		return CapImage
	case containsAny(text, "音乐", "歌曲", "旋律", "配乐", "作曲", "music", "song", "melody"):
		return CapMusic
	case containsAny(text, "语音", "配音", "朗读", "播报", "tts", "voice", "speech", "read aloud"):
		return CapTTS
	}
	if hasImage {
		return CapImage
	}
	return CapChat
}

func containsAny(text string, words ...string) bool {
	for _, word := range words {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

// ratioSizes 提示词中显式比例对应的千问图像 2.0 推荐分辨率。
var ratioSizes = map[string]string{
	"1:1": "1024x1024", "3:4": "960x1280", "4:3": "1280x960",
	"9:16": "720x1280", "16:9": "1280x720",
	"2:3": "1024x1536", "3:2": "1536x1024", "21:9": "1344x576",
}

var ratioPattern = regexp.MustCompile(`(\d{1,2})\s*[:：]\s*(\d{1,2})`)

// ratioSizeFromPrompt 从提示词中的比例（如 3:4）解析推荐输出尺寸，未命中返回空串。
func ratioSizeFromPrompt(prompt string) string {
	for _, m := range ratioPattern.FindAllStringSubmatch(prompt, -1) {
		if size, ok := ratioSizes[m[1]+":"+m[2]]; ok {
			return size
		}
	}
	return ""
}

// AutoCreate 根据输入内容自动选择对话、图片、视频、音乐或语音能力。
func (s *Service) AutoCreate(ctx context.Context, in AutoCreateInput) (*AutoCreateResult, error) {
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return nil, core.BadRequest("请输入创作内容")
	}
	kind := DetectCapability(prompt, len(in.Images) > 0)
	// 上传了参考视频或参考音频时固定走视频能力。
	if len(in.Videos) > 0 || len(in.Audios) > 0 {
		kind = CapVideo
	}
	switch kind {
	case CapImage:
		size := "1024x1024"
		if len(in.Images) > 0 {
			// 参考图改图按提示词中的比例输出；未指定比例时交给模型沿用原图比例。
			size = ratioSizeFromPrompt(prompt)
		}
		task, _, err := s.CreateImageTask(ctx, CreateImageInput{
			Prompt: prompt, Size: size, N: 1, Scene: in.Scene, RequestID: in.RequestID,
			UserType: in.UserType, UserID: in.UserID, RefImages: in.Images,
		})
		if err != nil {
			return nil, err
		}
		return &AutoCreateResult{Kind: "image", Task: task}, nil
	case CapVideo:
		refImages := in.Images
		// 只传一段参考视频/音频时按参考生视频处理。
		task, _, err := s.CreateVideoTask(ctx, CreateVideoInput{
			Prompt: prompt, Size: "960x540", Duration: 5, Scene: in.Scene, RequestID: in.RequestID,
			UserType: in.UserType, UserID: in.UserID,
			RefImages: refImages, RefVideos: in.Videos, RefAudios: in.Audios,
		})
		if err != nil {
			return nil, err
		}
		return &AutoCreateResult{Kind: "video", Task: task}, nil
	case CapMusic:
		asset, err := s.GenerateMusic(ctx, MusicInput{
			Prompt: prompt, Scene: in.Scene, RequestID: in.RequestID,
			UserType: in.UserType, UserID: in.UserID,
		})
		if err != nil {
			return nil, err
		}
		return &AutoCreateResult{Kind: "music", Asset: asset}, nil
	case CapTTS:
		asset, err := s.GenerateSpeech(ctx, SpeechInput{
			Text: prompt, Voice: "alloy", Format: "mp3", Scene: in.Scene, RequestID: in.RequestID,
			UserType: in.UserType, UserID: in.UserID,
		})
		if err != nil {
			return nil, err
		}
		return &AutoCreateResult{Kind: "speech", Asset: asset}, nil
	default:
		message := ChatMessage{Role: "user", Content: prompt}
		if len(in.Images) > 0 {
			message.Images = in.Images
		}
		res, err := s.RunOnce(ctx, RunRequest{
			Scene: in.Scene, Messages: []ChatMessage{message},
			UserType: in.UserType, UserID: in.UserID, RequestID: in.RequestID,
		})
		if err != nil {
			return nil, err
		}
		return &AutoCreateResult{Kind: "chat", Text: res.Content}, nil
	}
}

// SpeechInput 语音合成入参。
type SpeechInput struct {
	Text         string
	Voice        string
	Format       string
	ProviderKey  string
	Model        string
	Scene        string
	RequestID    string
	UserType     string
	UserID       string
	Speed        float64
	Pitch        int
	Instructions []string
	Instruction  string
	Dialect      string
	Emotion      string
	Role         string
	Tone         string
	SessionID    string
}

// GenerateSpeech 同步合成语音并落地为音频资产。
func (s *Service) GenerateSpeech(ctx context.Context, in SpeechInput) (*AssetView, error) {
	ctx, _ = withUpstreamCapture(ctx)
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return nil, core.BadRequest("请输入要合成的文本")
	}
	runes := len([]rune(text))
	if runes > 2000 {
		return nil, core.BadRequest("单次语音合成最多 2000 字")
	}
	rp, err := s.resolve(ctx, CapTTS, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	provider, err := speechProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}
	voice := strings.TrimSpace(in.Voice)
	if voice == "" {
		voice = "alloy"
	}
	format := strings.TrimSpace(in.Format)
	if format == "" {
		format = "mp3"
	}
	scene := strings.TrimSpace(in.Scene)
	if scene == "" {
		scene = "tts.speech"
	}
	userType := in.UserType
	if userType == "" {
		userType = "member"
	}
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	quantity := float64(runes) / 1000
	if quantity < 0.001 {
		quantity = 0.001
	}

	started := time.Now()
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapTTS, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model, Variant: voice,
			UserType: userType, UserID: in.UserID,
			Quantity: quantity, Unit: "千字符",
		}); err != nil {
			return nil, err
		}
		defer s.releaseHold(ctx, requestID)
	}

	result, err := provider.Speech(ctx, SpeechRequest{
		Model: rp.Model, Input: text, Voice: voice, Format: format,
		Speed: in.Speed, Pitch: in.Pitch, Instructions: in.Instructions, Instruction: in.Instruction,
		Dialect: in.Dialect, Emotion: in.Emotion, Role: in.Role, Tone: in.Tone,
		SessionID: in.SessionID,
	})
	if err != nil {
		s.recordFailure(ctx, UsageLog{
			Capability: CapTTS, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, RequestID: requestID,
			LatencyMs: int(time.Since(started).Milliseconds()),
			RequestJSON: logPayload(map[string]any{
				"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
				"voice": voice, "format": format, "characters": runes,
			}),
		}, err.Error())
		return nil, core.AIUnavailable(err.Error())
	}

	fileID := core.NewID()
	ext := "mp3"
	switch {
	case strings.Contains(result.Mime, "wav"):
		ext = "wav"
	case strings.Contains(result.Mime, "ogg"):
		ext = "ogg"
	case strings.Contains(result.Mime, "aac"):
		ext = "aac"
	case strings.Contains(result.Mime, "flac"):
		ext = "flac"
	}
	// 合规水印：音频混入显式节奏提示，并按国标写入隐式标识元数据。
	decision := s.watermarkFor(ctx, GenerationTask{UserType: userType, UserID: in.UserID})
	mime := result.Mime
	if decision.showExplicit || decision.implicit {
		result.Data, mime, ext = s.applyComplianceWatermark(ctx, decision, fileID, "audio", result.Data, mime, ext)
	}
	path := storage.TenantObjectPath(ctx, "ai/audio", fileID, ext)
	if err := s.st.Put(ctx, path, bytes.NewReader(result.Data), int64(len(result.Data)), mime); err != nil {
		return nil, core.Internal(fmt.Errorf("保存音频失败: %w", err))
	}
	url := storage.MediaURL(path)
	meta := complianceMeta(map[string]any{
		"provider": rp.ProviderKey, "model": rp.Model, "voice": voice, "characters": runes,
	}, decision, fileID)
	asset := Asset{
		ID:               core.NewID(),
		Kind:             CapTTS,
		UserType:         userType,
		UserID:           in.UserID,
		FileID:           fileID,
		URL:              url,
		SizeBytes:        int64(len(result.Data)),
		Mime:             mime,
		Source:           "generated",
		ModerationStatus: "approved",
		MetaJSON:         meta,
		CreatedAt:        nowUTC(),
	}
	if err := s.conn(ctx).Create(&asset).Error; err != nil {
		return nil, core.Internal(err)
	}

	row := UsageLog{
		Capability: CapTTS,
		Scene:      scene,
		Provider:   rp.ProviderKey,
		Model:      rp.Model,
		UserType:   userType,
		UserID:     in.UserID,
		Quantity:   quantity,
		Unit:       "千字符",
		LatencyMs:  int(time.Since(started).Milliseconds()),
		RequestID:  requestID,
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
			"text": text, "voice": voice, "format": format,
		}),
		ResponseJSON: logPayload(map[string]any{
			"url": url, "mime": result.Mime, "characters": runes,
		}),
	}
	if s.meter != nil {
		if res, err := s.meter.Settle(ctx, MeterInput{
			RequestID: requestID, Capability: CapTTS, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model, Variant: voice,
			UserType: userType, UserID: in.UserID,
			Quantity: quantity, Unit: "千字符",
		}); err == nil && res != nil {
			row.PriceItemID = res.PriceItemID
			row.PriceBookVer = res.PriceVersion
			row.UnitPriceCost = res.UnitCost
			row.UnitPriceIn = res.UnitInbound
			row.UnitPriceRetail = res.UnitRetail
			row.CostAmount = res.CostAmount
			row.InboundAmount = res.InboundAmount
			row.RetailAmount = res.RetailAmount
		}
	}
	_ = s.recordUsage(ctx, row)

	view := assetView(asset)
	return &view, nil
}

// PreviewSpeech 合成音色试听音频，并按租户缓存为文件：
// 同一租户下所有 C 端用户共用一份缓存，不创建用户资产、不计费。
func (s *Service) PreviewSpeech(ctx context.Context, in SpeechInput) (string, error) {
	ctx, _ = withUpstreamCapture(ctx)
	text := strings.TrimSpace(in.Text)
	if text == "" {
		text = "你好，这是音色试听。"
	}
	if runes := []rune(text); len(runes) > 200 {
		text = string(runes[:200])
	}
	rp, err := s.resolve(ctx, CapTTS, in.ProviderKey, in.Model)
	if err != nil {
		return "", err
	}
	provider, err := speechProviderFor(rp)
	if err != nil {
		return "", core.AIUnavailable(err.Error())
	}
	voice := strings.TrimSpace(in.Voice)
	if voice == "" {
		voice = "alloy"
	}
	// 试听统一输出 mp3，保证缓存文件扩展名与内容稳定。
	const format = "mp3"
	optKey := fmt.Sprintf("|%v|%v|%v|%s|%s|%s|%s|%s|%s", in.Speed, in.Pitch, strings.Join(in.Instructions, ","), in.Instruction, in.Dialect, in.Emotion, in.Role, in.Tone, in.SessionID)
	sum := sha256.Sum256([]byte(rp.ProviderKey + "|" + rp.Model + "|" + voice + "|" + text + optKey))
	prefix := "platform"
	if tc := core.TenantFrom(ctx); tc != nil && tc.ID != "" {
		prefix = "tenants/" + tc.ID
	}
	// 缓存路径不按月分目录，保证同一音色的试听文件长期复用。
	path := prefix + "/ai/tts-preview/" + hex.EncodeToString(sum[:16]) + ".mp3"
	if rc, err := s.st.Get(ctx, path); err == nil {
		// 对象存储 Get 返回惰性读取器，必须实际读取探测一次，避免缺失的对象被误判为缓存命中。
		var probe [1]byte
		_, rerr := rc.Read(probe[:])
		_ = rc.Close()
		if rerr == nil || errors.Is(rerr, io.EOF) {
			return storage.MediaURL(path), nil
		}
	}
	result, err := provider.Speech(ctx, SpeechRequest{
		Model: rp.Model, Input: text, Voice: voice, Format: format,
		Speed: in.Speed, Pitch: in.Pitch, Instructions: in.Instructions, Instruction: in.Instruction,
		Dialect: in.Dialect, Emotion: in.Emotion, Role: in.Role, Tone: in.Tone,
		SessionID: in.SessionID,
	})
	if err != nil {
		return "", core.AIUnavailable(err.Error())
	}
	if err := s.st.Put(ctx, path, bytes.NewReader(result.Data), int64(len(result.Data)), result.Mime); err != nil {
		return "", core.Internal(fmt.Errorf("保存试听音频失败: %w", err))
	}
	return storage.MediaURL(path), nil
}

// TranscribeInput 语音识别入参。
type TranscribeInput struct {
	Filename    string
	Mime        string
	Data        []byte
	Language    string
	ProviderKey string
	Model       string
	Scene       string
	RequestID   string
	UserType    string
	UserID      string
}

// TranscriptionSegmentView 带时间戳的转写片段（秒）。
type TranscriptionSegmentView struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// TranscriptionView 语音识别结果视图。
type TranscriptionView struct {
	Text     string                     `json:"text"`
	Duration float64                    `json:"duration"`
	Provider string                     `json:"provider"`
	Model    string                     `json:"model"`
	Segments []TranscriptionSegmentView `json:"segments,omitempty"`
}

// Transcribe 语音识别（上传音频转文字）。
func (s *Service) Transcribe(ctx context.Context, in TranscribeInput) (*TranscriptionView, error) {
	ctx, _ = withUpstreamCapture(ctx)
	if len(in.Data) == 0 {
		return nil, core.BadRequest("请上传音频文件")
	}
	if len(in.Data) > 25<<20 {
		return nil, core.BadRequest("音频文件不能超过 25MB")
	}
	scene := in.Scene
	if scene == "" {
		scene = "site.speech.transcribe"
	}
	userType := in.UserType
	if userType == "" {
		userType = "member"
	}
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	rp, err := s.resolve(ctx, CapASR, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	provider, err := transcriptionProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}

	started := time.Now()
	if s.meter != nil {
		// 语音识别按分钟计价：先用本地音频时长预估，成功后按上游返回时长结算。
		minutes := 1.0
		if seconds := mediaDurationSeconds(in.Data, in.Mime); seconds > 0 {
			minutes = math.Ceil(seconds / 60)
		}
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapASR, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID,
			Quantity: minutes, Unit: "分钟",
		}); err != nil {
			return nil, err
		}
		defer s.releaseHold(ctx, requestID)
	}

	result, err := provider.Transcribe(ctx, TranscriptionRequest{
		Model: rp.Model, Filename: in.Filename, Mime: in.Mime, Data: in.Data, Language: in.Language,
	})
	if err != nil {
		s.recordFailure(ctx, UsageLog{
			Capability: CapASR, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, RequestID: requestID,
			LatencyMs: int(time.Since(started).Milliseconds()),
			RequestJSON: logPayload(map[string]any{
				"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
				"filename": in.Filename, "mime": in.Mime, "language": in.Language, "sizeBytes": len(in.Data),
			}),
		}, err.Error())
		return nil, core.AIUnavailable(err.Error())
	}

	// 语音识别按分钟计价：不足一分钟按一分钟向上取整。
	minutes := 1.0
	if result.Duration > 0 {
		minutes = math.Ceil(result.Duration / 60)
	}
	row := UsageLog{
		Capability: CapASR,
		Scene:      scene,
		Provider:   rp.ProviderKey,
		Model:      rp.Model,
		UserType:   userType,
		UserID:     in.UserID,
		Quantity:   minutes,
		Unit:       "分钟",
		LatencyMs:  int(time.Since(started).Milliseconds()),
		RequestID:  requestID,
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
			"filename": in.Filename, "mime": in.Mime, "language": in.Language, "sizeBytes": len(in.Data),
		}),
		ResponseJSON: logPayload(map[string]any{
			"text": result.Text, "duration": result.Duration,
		}),
	}
	if s.meter != nil {
		if res, err := s.meter.Settle(ctx, MeterInput{
			RequestID: requestID, Capability: CapASR, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID,
			Quantity: minutes, Unit: "分钟",
		}); err == nil && res != nil {
			row.PriceItemID = res.PriceItemID
			row.PriceBookVer = res.PriceVersion
			row.UnitPriceCost = res.UnitCost
			row.UnitPriceIn = res.UnitInbound
			row.UnitPriceRetail = res.UnitRetail
			row.CostAmount = res.CostAmount
			row.InboundAmount = res.InboundAmount
			row.RetailAmount = res.RetailAmount
		}
	}
	_ = s.recordUsage(ctx, row)

	view := &TranscriptionView{
		Text: result.Text, Duration: result.Duration, Provider: rp.ProviderKey, Model: rp.Model,
	}
	for _, seg := range result.Segments {
		if seg.End <= seg.Start || strings.TrimSpace(seg.Text) == "" {
			continue
		}
		view.Segments = append(view.Segments, TranscriptionSegmentView{
			Start: seg.Start, End: seg.End, Text: strings.TrimSpace(seg.Text),
		})
	}
	return view, nil
}

// MusicInput 音乐生成入参。
type MusicInput struct {
	Prompt       string
	Style        string
	Lyrics       string
	Title        string
	Duration     int
	Instrumental bool
	ProviderKey  string
	Model        string
	Scene        string
	RequestID    string
	UserType     string
	UserID       string
}

// GenerateMusic 生成音乐并保存为资产。
func (s *Service) GenerateMusic(ctx context.Context, in MusicInput) (*AssetView, error) {
	ctx, _ = withUpstreamCapture(ctx)
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return nil, core.BadRequest("请描述想要的音乐")
	}
	duration := in.Duration
	if duration <= 0 {
		duration = 10
	}
	if duration > 600 {
		return nil, core.BadRequest("音乐时长不能超过 10 分钟")
	}
	scene := in.Scene
	if scene == "" {
		scene = "site.music"
	}
	userType := in.UserType
	if userType == "" {
		userType = "member"
	}
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = core.NewID()
	}
	rp, err := s.resolve(ctx, CapMusic, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	if duration > 30 && !strings.Contains(strings.ToLower(rp.Model), "happyshrimp") {
		return nil, core.BadRequest("音乐时长不能超过 30 秒")
	}
	provider, err := musicProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}

	started := time.Now()
	if s.meter != nil {
		if err := s.meter.Authorize(ctx, MeterInput{
			RequestID: requestID, Capability: CapMusic, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID,
			Quantity: 1, Unit: "首",
		}); err != nil {
			return nil, err
		}
		defer s.releaseHold(ctx, requestID)
	}

	musicReq := MusicRequest{
		Model: rp.Model, Prompt: prompt, Style: in.Style, Lyrics: in.Lyrics, Title: in.Title, Duration: duration,
		Instrumental: in.Instrumental,
	}
	var upstreamJobID string
	var result *MusicResult
	if jp, ok := provider.(musicJobProvider); ok {
		result, err = jp.GenerateMusicWithJob(ctx, musicReq, func(id string) { upstreamJobID = id })
	} else {
		result, err = provider.GenerateMusic(ctx, musicReq)
	}
	if err != nil {
		s.recordFailure(ctx, UsageLog{
			Capability: CapMusic, Scene: scene, Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID, RequestID: requestID,
			UpstreamJobID: upstreamJobID,
			LatencyMs:     int(time.Since(started).Milliseconds()),
			RequestJSON: logPayload(map[string]any{
				"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
				"prompt": prompt, "style": in.Style, "duration": duration, "instrumental": in.Instrumental,
			}),
		}, err.Error())
		return nil, core.AIUnavailable(err.Error())
	}
	if len(result.Data) == 0 {
		return nil, core.AIUnavailable("厂商未返回有效音频")
	}
	mime := result.Mime
	if mime == "" {
		mime = "audio/wav"
	}
	ext := "mp3"
	if strings.Contains(mime, "wav") {
		ext = "wav"
	}
	fileID := core.NewID()
	// 合规水印：音频混入显式节奏提示，并按国标写入隐式标识元数据。
	decision := s.watermarkFor(ctx, GenerationTask{UserType: userType, UserID: in.UserID})
	if decision.showExplicit || decision.implicit {
		result.Data, mime, ext = s.applyComplianceWatermark(ctx, decision, fileID, "audio", result.Data, mime, ext)
	}
	path := storage.TenantObjectPath(ctx, "ai/music", fileID, ext)
	if err := s.st.Put(ctx, path, bytes.NewReader(result.Data), int64(len(result.Data)), mime); err != nil {
		return nil, core.Internal(fmt.Errorf("保存音乐失败: %w", err))
	}
	url := storage.MediaURL(path)
	actual := result.Duration
	if actual <= 0 {
		actual = duration
	}
	meta := complianceMeta(map[string]any{
		"provider": rp.ProviderKey, "model": rp.Model, "prompt": prompt, "style": in.Style, "duration": actual,
	}, decision, fileID)
	asset := Asset{
		ID:               core.NewID(),
		Kind:             CapMusic,
		UserType:         userType,
		UserID:           in.UserID,
		FileID:           fileID,
		URL:              url,
		SizeBytes:        int64(len(result.Data)),
		Mime:             mime,
		DurationMs:       actual * 1000,
		Source:           "generated",
		ModerationStatus: "approved",
		MetaJSON:         string(meta),
		CreatedAt:        nowUTC(),
	}
	if err := s.conn(ctx).Create(&asset).Error; err != nil {
		return nil, core.Internal(err)
	}

	quantity := float64(actual)
	row := UsageLog{
		Capability:    CapMusic,
		Scene:         scene,
		Provider:      rp.ProviderKey,
		Model:         rp.Model,
		UserType:      userType,
		UserID:        in.UserID,
		Quantity:      quantity,
		Unit:          "秒",
		LatencyMs:     int(time.Since(started).Milliseconds()),
		RequestID:     requestID,
		UpstreamJobID: upstreamJobID,
		RequestJSON: logPayload(map[string]any{
			"providerKey": rp.ProviderKey, "model": rp.Model, "scene": scene,
			"prompt": prompt, "style": in.Style, "duration": duration,
		}),
		ResponseJSON: logPayload(map[string]any{
			"url": url, "mime": mime, "duration": actual,
		}),
	}
	if s.meter != nil {
		if res, err := s.meter.Settle(ctx, MeterInput{
			RequestID: requestID, Capability: CapMusic, Scene: scene,
			Provider: rp.ProviderKey, Model: rp.Model,
			UserType: userType, UserID: in.UserID,
			Quantity: 1, Unit: "首",
		}); err == nil && res != nil {
			row.PriceItemID = res.PriceItemID
			row.PriceBookVer = res.PriceVersion
			row.UnitPriceCost = res.UnitCost
			row.UnitPriceIn = res.UnitInbound
			row.UnitPriceRetail = res.UnitRetail
			row.CostAmount = res.CostAmount
			row.InboundAmount = res.InboundAmount
			row.RetailAmount = res.RetailAmount
		}
	}
	_ = s.recordUsage(ctx, row)

	view := assetView(asset)
	return &view, nil
}

func (s *Service) failTask(ctx context.Context, taskID string, code int, message string) {
	db := s.conn(ctx)
	var task GenerationTask
	if err := db.Where("id = ?", taskID).First(&task).Error; err != nil {
		return
	}
	attempts := task.Attempts + 1
	maxAttempts := task.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	active := []string{TaskQueued, TaskRunning, TaskProcessing}
	retryable := code == core.CodeAIUnavailable || code == core.CodeInternal
	if retryable && attempts < maxAttempts && s.q != nil && s.q.Enabled() {
		res := db.Model(&GenerationTask{}).Where("id = ? AND status IN ?", taskID, active).Updates(map[string]any{
			"status": TaskQueued, "progress": 0, "attempts": attempts,
			"error_code": fmt.Sprintf("%d", code), "error_msg": truncateRunes(message, 500),
			"updated_at": nowUTC(),
		})
		if res.Error == nil && res.RowsAffected > 0 {
			queueName, taskType := queue.QueueImage, TaskTypeImage
			switch task.Capability {
			case CapVideo:
				queueName, taskType = queue.QueueVideo, TaskTypeVideo
			case CapDigitalHuman, CapRealtimeDigitalHuman:
				queueName, taskType = queue.QueueVideo, TaskTypeDigitalHuman
			}
			delay := time.Duration(attempts*attempts) * 5 * time.Second
			if err := s.q.EnqueueAfter(context.WithoutCancel(ctx), queueName, taskType,
				map[string]string{"taskId": taskID}, delay); err == nil {
				// 重试中保留暂存参考素材供下次执行使用。
				return
			}
			// 重新入队失败时继续走终态收敛。
		} else if res.Error == nil && res.RowsAffected == 0 {
			// 任务已被取消或已完成，不再覆盖状态。
			return
		}
	}
	res := db.Model(&GenerationTask{}).Where("id = ? AND status IN ?", taskID, active).Updates(map[string]any{
		"status": TaskFailed, "attempts": attempts,
		"error_code": fmt.Sprintf("%d", code), "error_msg": truncateRunes(message, 500),
		"updated_at": nowUTC(),
	})
	if res.Error != nil {
		return
	}
	if res.RowsAffected == 0 {
		// 取消、完成或已终态胜出：不退款、不发通知、不记录失败日志。
		return
	}
	// 兜底退回已结算金额：正常情况下失败任务尚未结算，Refund 为空操作且幂等；
	// 若已产生结算（如上游返回成功后被判定失败），这里把钱退还给调用方。
	if s.meter != nil && task.RequestID != "" {
		_ = s.meter.Refund(ctx, task.RequestID)
	}
	cleanupTaskStagedRefs(taskID)
	task.Attempts = attempts
	// 重试耗尽后的最终失败同样记录 AI 日志，保留提交参数与上游错误信息
	s.recordFailure(ctx, UsageLog{
		Capability:  task.Capability,
		Scene:       task.Scene,
		Provider:    task.Provider,
		Model:       task.Model,
		UserType:    task.UserType,
		UserID:      task.UserID,
		RequestID:   task.RequestID,
		LatencyMs:   int(time.Since(task.CreatedAt).Milliseconds()),
		RequestJSON: truncateRunes(task.ParamsJSON, logPayloadLimit),
	}, message)
	s.sendWebhook(ctx, &task, TaskFailed, message)
}

func appCode(err error) int {
	var appErr *core.AppError
	if errors.As(err, &appErr) {
		return appErr.Code
	}
	return core.CodeAIUnavailable
}

// GetTask 查询任务（含资产）。C 端用户仅可访问自己的任务。
func (s *Service) GetTask(ctx context.Context, id string, auth *core.AuthContext) (*TaskView, error) {
	var task GenerationTask
	if err := s.conn(ctx).Where("id = ?", id).First(&task).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.AITaskNotFound("任务不存在")
		}
		return nil, core.Internal(err)
	}
	if !aiOwnedBy(auth, task.UserType, task.UserID) {
		return nil, core.AITaskNotFound("任务不存在")
	}
	return s.taskView(ctx, task)
}

func aiOwnedBy(auth *core.AuthContext, userType, userID string) bool {
	if auth == nil {
		return true
	}
	if auth.SubjectType == core.SubjectEndUser {
		return userType == "end_user" && userID == auth.SubjectID
	}
	return true
}

func (s *Service) taskView(ctx context.Context, task GenerationTask) (*TaskView, error) {
	view := &TaskView{GenerationTask: task, Params: map[string]any{}, Result: map[string]any{}, Assets: []AssetView{}}
	if task.ParamsJSON != "" {
		_ = json.Unmarshal([]byte(task.ParamsJSON), &view.Params)
		// 参考图体积较大，任务查询时不下发，避免轮询响应过大。
		delete(view.Params, "ref_image")
		delete(view.Params, "ref_images")
	}
	if task.ResultJSON != "" {
		_ = json.Unmarshal([]byte(task.ResultJSON), &view.Result)
	}
	var assets []Asset
	if err := s.conn(ctx).Where("task_id = ?", task.ID).Order("created_at asc").Find(&assets).Error; err == nil {
		for _, a := range assets {
			view.Assets = append(view.Assets, assetView(a))
		}
	}
	return view, nil
}

func assetView(a Asset) AssetView {
	meta := map[string]any{}
	if a.MetaJSON != "" {
		_ = json.Unmarshal([]byte(a.MetaJSON), &meta)
	}
	return AssetView{Asset: a, Meta: meta}
}

// CancelTask 取消任务。
func (s *Service) CancelTask(ctx context.Context, id string, auth *core.AuthContext) (*TaskView, error) {
	var task GenerationTask
	if err := s.conn(ctx).Where("id = ?", id).First(&task).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.AITaskNotFound("任务不存在")
		}
		return nil, core.Internal(err)
	}
	if !aiOwnedBy(auth, task.UserType, task.UserID) {
		return nil, core.AITaskNotFound("任务不存在")
	}
	switch task.Status {
	case TaskQueued, TaskRunning, TaskProcessing, TaskCanceling:
	default:
		return nil, core.AITaskStatus("当前状态不允许取消")
	}
	res := s.conn(ctx).Model(&GenerationTask{}).Where("id = ? AND status IN ?", id, []string{TaskQueued, TaskRunning, TaskProcessing, TaskCanceling}).
		Updates(map[string]any{"status": TaskCanceled, "updated_at": nowUTC()})
	if res.Error != nil {
		return nil, core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, core.AITaskStatus("当前状态不允许取消")
	}
	if s.meter != nil && task.RequestID != "" {
		_ = s.meter.Refund(ctx, task.RequestID)
	}
	cleanupTaskStagedRefs(id)
	return s.GetTask(ctx, id, auth)
}

// TaskQuery 任务列表查询。
type TaskQuery struct {
	core.PageQuery
	Status     string
	Capability string
}

// ListTasks 任务列表。C 端用户仅可见自己的任务。
// filterTaskStatus 支持逗号分隔的多状态过滤（如 queued,running 表示进行中）。
func filterTaskStatus(tx *gorm.DB, status string) *gorm.DB {
	parts := strings.Split(status, ",")
	if len(parts) == 1 {
		return tx.Where("status = ?", strings.TrimSpace(parts[0]))
	}
	vals := make([]string, 0, len(parts))
	for _, part := range parts {
		if v := strings.TrimSpace(part); v != "" {
			vals = append(vals, v)
		}
	}
	if len(vals) == 0 {
		return tx
	}
	return tx.Where("status IN ?", vals)
}

func (s *Service) ListTasks(ctx context.Context, q TaskQuery, auth *core.AuthContext) ([]TaskView, int64, error) {
	tx := s.conn(ctx).Model(&GenerationTask{})
	if auth != nil && auth.SubjectType == core.SubjectEndUser {
		tx = tx.Where("user_type = ? AND user_id = ?", "end_user", auth.SubjectID)
	}
	if q.Status != "" {
		tx = filterTaskStatus(tx, q.Status)
	}
	if q.Capability != "" {
		tx = tx.Where("capability = ?", q.Capability)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []GenerationTask
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	out := make([]TaskView, 0, len(rows))
	for _, row := range rows {
		view, err := s.taskView(ctx, row)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *view)
	}
	if err := fillTaskUsers(s.conn(ctx), out); err != nil {
		return nil, 0, core.Internal(err)
	}
	return out, total, nil
}

// fillTaskUsers 为任务列表补充发起人昵称/手机号/邮箱，展示口径与 AI 日志一致。
func fillTaskUsers(db *gorm.DB, rows []TaskView) error {
	if len(rows) == 0 {
		return nil
	}
	endIDs := make([]string, 0, len(rows))
	memberIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.UserID == "" {
			continue
		}
		if row.UserType == "end_user" {
			endIDs = append(endIDs, row.UserID)
		} else {
			memberIDs = append(memberIDs, row.UserID)
		}
	}
	if len(endIDs) > 0 && db.Migrator().HasTable("end_user") {
		var users []struct {
			ID       string
			Nickname string
			Phone    string
			Email    string
		}
		if err := db.Table("end_user").Select("id, nickname, phone, email").Where("id IN ?", endIDs).Scan(&users).Error; err != nil {
			return err
		}
		for _, u := range users {
			for i := range rows {
				if rows[i].UserID == u.ID {
					rows[i].Nickname = u.Nickname
					rows[i].Phone = u.Phone
					rows[i].Email = u.Email
				}
			}
		}
	}
	if len(memberIDs) > 0 && db.Migrator().HasTable("tenant_member") {
		var users []struct {
			ID       string
			Nickname string
		}
		if err := db.Table("tenant_member").Select("id, nickname").Where("id IN ?", memberIDs).Scan(&users).Error; err != nil {
			return err
		}
		for _, u := range users {
			for i := range rows {
				if rows[i].UserID == u.ID {
					rows[i].Nickname = u.Nickname
				}
			}
		}
	}
	return nil
}

// PlatformTaskView 平台侧任务视图，附带站点名称。
type PlatformTaskView struct {
	GenerationTask
	TenantName string `json:"tenantName"`
}

// ListPlatformTasks 平台侧查询全站点生成任务（含排队/执行中/失败），供总后台任务记录使用。
func (s *Service) ListPlatformTasks(ctx context.Context, q TaskQuery, tenantID string) ([]PlatformTaskView, int64, error) {
	tx := s.db.WithContext(core.WithPlatform(ctx)).Model(&GenerationTask{})
	if tenantID != "" {
		tx = tx.Where("tenant_id = ?", tenantID)
	}
	if q.Status != "" {
		tx = filterTaskStatus(tx, q.Status)
	}
	if q.Capability != "" {
		tx = tx.Where("capability = ?", q.Capability)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []GenerationTask
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	names := make(map[string]string)
	out := make([]PlatformTaskView, 0, len(rows))
	for _, row := range rows {
		name, ok := names[row.TenantID]
		if !ok {
			name = row.TenantID
			if s.tenants != nil {
				if tc, err := s.tenants.PlatformContext(ctx, row.TenantID); err == nil && tc != nil && tc.Name != "" {
					name = tc.Name
				}
			}
			names[row.TenantID] = name
		}
		out = append(out, PlatformTaskView{GenerationTask: row, TenantName: name})
	}
	return out, total, nil
}

// TaskUpstreamLog 任务关联的一次 AI 调用日志，附带实际发往厂商的请求与返回。
type TaskUpstreamLog struct {
	ID            string    `json:"id"`
	Status        string    `json:"status"`
	ErrorMsg      string    `json:"errorMsg"`
	Provider      string    `json:"provider"`
	Model         string    `json:"model"`
	RequestID     string    `json:"requestId"`
	UpstreamJobID string    `json:"upstreamJobId"`
	LatencyMs     int       `json:"latencyMs"`
	RequestJSON   string    `json:"requestJson"`
	ResponseJSON  string    `json:"responseJson"`
	CreatedAt     time.Time `json:"createdAt"`
}

// PlatformTaskDetail 平台任务详情：包含任务参数、结果及关联的 AI 调用日志。
type PlatformTaskDetail struct {
	PlatformTaskView
	Params map[string]any    `json:"params"`
	Result map[string]any    `json:"result"`
	Logs   []TaskUpstreamLog `json:"logs"`
}

// GetPlatformTaskDetail 平台侧查询单个任务详情，并带出同请求 ID 的 AI 日志原文。
func (s *Service) GetPlatformTaskDetail(ctx context.Context, taskID string) (*PlatformTaskDetail, error) {
	var task GenerationTask
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("id = ?", taskID).First(&task).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.AITaskNotFound("任务不存在")
		}
		return nil, core.Internal(err)
	}
	name := task.TenantID
	if s.tenants != nil {
		if tc, err := s.tenants.PlatformContext(ctx, task.TenantID); err == nil && tc != nil && tc.Name != "" {
			name = tc.Name
		}
	}
	detail := &PlatformTaskDetail{
		PlatformTaskView: PlatformTaskView{GenerationTask: task, TenantName: name},
		Params:           map[string]any{},
		Result:           map[string]any{},
		Logs:             []TaskUpstreamLog{},
	}
	if task.ParamsJSON != "" {
		_ = json.Unmarshal([]byte(task.ParamsJSON), &detail.Params)
	}
	if task.ResultJSON != "" {
		_ = json.Unmarshal([]byte(task.ResultJSON), &detail.Result)
	}
	if strings.TrimSpace(task.RequestID) != "" {
		var logs []PlatformAILog
		if err := s.db.WithContext(core.WithPlatform(ctx)).
			Where("request_id = ? AND tenant_id = ?", task.RequestID, task.TenantID).
			Order("created_at asc").Find(&logs).Error; err == nil {
			for _, item := range logs {
				detail.Logs = append(detail.Logs, TaskUpstreamLog{
					ID:            item.ID,
					Status:        item.Status,
					ErrorMsg:      item.ErrorMsg,
					Provider:      item.Provider,
					Model:         item.Model,
					RequestID:     item.RequestID,
					UpstreamJobID: item.UpstreamJobID,
					LatencyMs:     item.LatencyMs,
					RequestJSON:   item.RequestJSON,
					ResponseJSON:  item.ResponseJSON,
					CreatedAt:     item.CreatedAt,
				})
			}
		}
	}
	return detail, nil
}

// AssetQuery 资产列表查询。
type AssetQuery struct {
	core.PageQuery
	Kind     string
	UserType string
	UserID   string
	// Keyword 按所属用户名称/手机号搜索。
	Keyword string
	// Public 按公开状态筛选：public / hidden，空表示全部。
	Public string
}

// UsageLogQuery AI 调用日志查询。
type UsageLogQuery struct {
	core.PageQuery
	TenantID   string
	Capability string
	Provider   string
	UserType   string
	UserID     string
	Keyword    string
	// Status 按调用结果过滤：success / failed。
	Status string
}

// ListPlatformAILogs 查询平台统一 AI 日志（跨站点），供总后台使用。
func (s *Service) ListPlatformAILogs(ctx context.Context, q UsageLogQuery) ([]PlatformAILog, int64, error) {
	tx := s.db.WithContext(core.WithPlatform(ctx)).Model(&PlatformAILog{})
	if q.TenantID != "" {
		tx = tx.Where("tenant_id = ?", q.TenantID)
	}
	if q.Capability != "" {
		tx = tx.Where("capability = ?", q.Capability)
	}
	if q.Provider != "" {
		tx = tx.Where("provider = ?", q.Provider)
	}
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.Keyword != "" {
		kw := "%" + strings.TrimSpace(q.Keyword) + "%"
		tx = tx.Where("tenant_name LIKE ? OR tenant_code LIKE ?", kw, kw)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []PlatformAILog
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	return rows, total, nil
}

// UsageLogStats AI 调用日志汇总（用于用户详情统计）。
type UsageLogStats struct {
	Count        int64      `gorm:"column:total" json:"count"`
	TokensIn     int64      `gorm:"column:tokens_in" json:"tokensIn"`
	TokensOut    int64      `gorm:"column:tokens_out" json:"tokensOut"`
	RetailAmount float64    `gorm:"column:retail_amount" json:"retailAmount"`
	CostAmount   float64    `gorm:"column:cost_amount" json:"costAmount"`
	LastAt       *time.Time `gorm:"column:last_at" json:"lastAt"`
}

// UsageLogStats 汇总当前站点的 AI 调用次数、Token 与金额。
func (s *Service) UsageLogStats(ctx context.Context, q UsageLogQuery) (*UsageLogStats, error) {
	tx := s.conn(ctx).Model(&UsageLog{})
	if q.Capability != "" {
		tx = tx.Where("capability = ?", q.Capability)
	}
	if q.Provider != "" {
		tx = tx.Where("provider = ?", q.Provider)
	}
	if q.UserType != "" {
		tx = tx.Where("user_type = ?", q.UserType)
	}
	if q.UserID != "" {
		tx = tx.Where("user_id = ?", q.UserID)
	}
	var stats UsageLogStats
	if err := tx.Select(`COUNT(*) AS total,
		COALESCE(SUM(tokens_in), 0) AS tokens_in,
		COALESCE(SUM(tokens_out), 0) AS tokens_out,
		COALESCE(SUM(retail_amount), 0) AS retail_amount,
		COALESCE(SUM(cost_amount), 0) AS cost_amount,
		MAX(created_at) AS last_at`).Scan(&stats).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &stats, nil
}

// ListAssets 资产列表。C 端用户仅可见自己的资产。
func (s *Service) ListAssets(ctx context.Context, q AssetQuery, auth *core.AuthContext) ([]AssetView, int64, error) {
	tx := s.conn(ctx).Model(&Asset{})
	if auth != nil && auth.SubjectType == core.SubjectEndUser {
		tx = tx.Where("user_type = ? AND user_id = ?", "end_user", auth.SubjectID)
	}
	if q.Kind != "" && q.Kind != "all" {
		// 「音频」标签同时包含音频、语音合成与音乐资产，与站点作品列表保持一致。
		if q.Kind == "audio" {
			tx = tx.Where("kind IN ?", []string{"audio", "music", "tts"})
		} else {
			tx = tx.Where("kind = ?", q.Kind)
		}
	}
	if q.UserType != "" {
		tx = tx.Where("user_type = ?", q.UserType)
	}
	if q.UserID != "" {
		tx = tx.Where("user_id = ?", q.UserID)
	}
	switch strings.TrimSpace(q.Public) {
	case "public":
		tx = tx.Where("is_public = ?", true)
	case "hidden":
		tx = tx.Where("is_public = ?", false)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		var ownerIDs []string
		db := s.conn(ctx)
		if db.Migrator().HasTable("end_user") {
			var ids []string
			if err := db.Table("end_user").Select("id").
				Where("nickname LIKE ? OR phone LIKE ?", like, like).Pluck("id", &ids).Error; err != nil {
				return nil, 0, core.Internal(err)
			}
			ownerIDs = append(ownerIDs, ids...)
		}
		if db.Migrator().HasTable("user") {
			var ids []string
			if err := db.Table("user").Select("id").
				Where("name LIKE ?", like).Pluck("id", &ids).Error; err != nil {
				return nil, 0, core.Internal(err)
			}
			ownerIDs = append(ownerIDs, ids...)
		}
		if len(ownerIDs) == 0 {
			return []AssetView{}, 0, nil
		}
		tx = tx.Where("user_id IN ?", ownerIDs)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []Asset
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	out := make([]AssetView, 0, len(rows))
	for _, row := range rows {
		out = append(out, assetView(row))
	}
	if err := s.fillAssetOwners(ctx, out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// PublicWorks 站点公开作品：仅返回审核通过且未过期的资产，未登录也可访问。
func (s *Service) PublicWorks(ctx context.Context, kind string, limit int, offset int) ([]AssetView, error) {
	if limit <= 0 {
		limit = 24
	}
	if limit > 60 {
		limit = 60
	}
	if offset < 0 {
		offset = 0
	}
	// 站点作品列表：管理员设为公开的作品即可展示，仅排除审核拒绝的内容。
	tx := s.conn(ctx).Model(&Asset{}).
		Where("moderation_status <> ?", "rejected").
		Where("is_public = ?", true).
		Where("(expires_at IS NULL OR expires_at > ?)", time.Now().UTC())
	if kind != "" && kind != "all" {
		// 「音频」分类同时包含音频、语音合成与音乐作品。
		if kind == "audio" {
			tx = tx.Where("kind IN ?", []string{"audio", "music", "tts"})
		} else {
			tx = tx.Where("kind = ?", kind)
		}
	}
	var rows []Asset
	if err := tx.Order("created_at desc").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make([]AssetView, 0, len(rows))
	for _, row := range rows {
		out = append(out, assetView(row))
	}
	if err := s.fillAssetOwners(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// ClientAsset 站点资产详情：本人资产或公开作品，未登录只能查看公开作品。
// 详情页只带 id 跳转，其余信息统一由这里返回，避免刷新 / 跨端跳转丢参数。
func (s *Service) ClientAsset(ctx context.Context, auth *core.AuthContext, id string) (AssetView, error) {
	if strings.TrimSpace(id) == "" {
		return AssetView{}, core.NotFound("内容不存在")
	}
	var row Asset
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return AssetView{}, core.NotFound("内容不存在")
		}
		return AssetView{}, core.Internal(err)
	}
	mine := auth != nil && auth.SubjectType == core.SubjectEndUser &&
		row.UserType == "end_user" && row.UserID == auth.SubjectID
	if !mine && (!row.Public || row.ModerationStatus == "rejected") {
		return AssetView{}, core.NotFound("内容不存在")
	}
	out := []AssetView{assetView(row)}
	if err := s.fillAssetOwners(ctx, out); err != nil {
		return AssetView{}, err
	}
	out[0].Mine = mine
	return out[0], nil
}

// TranslateSiteTexts 把站点装修文案翻译成目标语言。
// 译文按「租户 + 语言 + 原文哈希」缓存在服务端：同一文案只调用一次模型，
// 之后所有访客直接命中缓存，不再重复请求翻译。
func (s *Service) TranslateSiteTexts(ctx context.Context, texts []string, locale string) ([]string, error) {
	locale = strings.ToLower(strings.TrimSpace(locale))
	out := make([]string, len(texts))
	copy(out, texts)
	// 中文站点无需翻译；其他语言才走缓存与模型。
	if locale == "" || strings.HasPrefix(locale, "zh") {
		return out, nil
	}
	if len(texts) > siteTranslateMaxTexts {
		texts = texts[:siteTranslateMaxTexts]
	}

	// 收集需要翻译的原文：仅中文且长度符合要求，按哈希去重。
	sources := make(map[string]string)
	indexes := make(map[string][]int)
	var hashes []string
	for i, text := range texts {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" || !hasHanText(trimmed) || utf8.RuneCountInString(trimmed) > siteTranslateMaxRunes {
			continue
		}
		hash := siteTextHash(trimmed)
		if _, ok := sources[hash]; !ok {
			sources[hash] = trimmed
			hashes = append(hashes, hash)
		}
		indexes[hash] = append(indexes[hash], i)
	}
	if len(hashes) == 0 {
		return out, nil
	}

	db := s.conn(ctx)
	tenantID := ""
	if tc := core.TenantFrom(ctx); tc != nil {
		tenantID = tc.ID
	}
	var cached []SiteTranslation
	if err := db.Where("locale = ? AND source_hash IN ?", locale, hashes).Find(&cached).Error; err != nil {
		return nil, core.Internal(err)
	}
	translated := make(map[string]string, len(cached))
	for _, row := range cached {
		if strings.TrimSpace(row.Target) != "" {
			translated[row.SourceHash] = row.Target
		}
	}

	// 缺失部分调用租户对话模型批量翻译，并写回缓存。
	var missing []string
	for _, hash := range hashes {
		if _, ok := translated[hash]; !ok {
			missing = append(missing, hash)
		}
	}
	if len(missing) > 0 {
		fresh, err := s.translateSiteBatch(ctx, locale, missing, sources)
		if err != nil {
			// 模型暂不可用时保留原文，不阻断页面渲染。
			return out, nil
		}
		now := nowUTC()
		rows := make([]SiteTranslation, 0, len(fresh))
		for hash, target := range fresh {
			translated[hash] = target
			rows = append(rows, SiteTranslation{
				TenantID:   tenantID,
				ID:         core.NewID(),
				Locale:     locale,
				SourceHash: hash,
				Source:     sources[hash],
				Target:     target,
				CreatedAt:  now,
				UpdatedAt:  now,
			})
		}
		if len(rows) > 0 {
			// 并发请求可能同时写入同一原文，冲突时保留最新译文。
			_ = db.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "locale"}, {Name: "source_hash"}},
				DoUpdates: clause.AssignmentColumns([]string{"target", "updated_at"}),
			}).Create(&rows).Error
		}
	}

	for hash, idxs := range indexes {
		target, ok := translated[hash]
		if !ok {
			continue
		}
		for _, i := range idxs {
			out[i] = target
		}
	}
	return out, nil
}

const (
	siteTranslateMaxTexts = 80
	siteTranslateMaxRunes = 500
	siteTranslateBatch    = 40
)

// translateSiteBatch 批量调用租户对话模型翻译，返回「原文哈希 → 译文」。
func (s *Service) translateSiteBatch(ctx context.Context, locale string, hashes []string, sources map[string]string) (map[string]string, error) {
	rp, err := s.resolve(ctx, CapChat, "", "")
	if err != nil {
		return nil, err
	}
	provider, err := chatProviderFor(rp)
	if err != nil {
		return nil, core.AIUnavailable(err.Error())
	}
	language := siteTranslateLanguage(locale)
	result := make(map[string]string, len(hashes))
	for start := 0; start < len(hashes); start += siteTranslateBatch {
		end := start + siteTranslateBatch
		if end > len(hashes) {
			end = len(hashes)
		}
		batch := hashes[start:end]
		input := make([]string, len(batch))
		for i, hash := range batch {
			input[i] = sources[hash]
		}
		raw, err := json.Marshal(input)
		if err != nil {
			continue
		}
		output, err := s.chatOnce(ctx, provider, rp.Model,
			"你是专业的网站本地化译者。把用户给出的 JSON 字符串数组逐条翻译成"+language+"，"+
				"保留品牌名、产品名与专有名词；只输出 JSON 字符串数组，顺序与数量必须与输入一致，不要输出解释。",
			string(raw),
		)
		if err != nil {
			return nil, err
		}
		begin := strings.Index(output, "[")
		last := strings.LastIndex(output, "]")
		if begin < 0 || last <= begin {
			continue
		}
		var parsed []string
		if err := json.Unmarshal([]byte(output[begin:last+1]), &parsed); err != nil {
			continue
		}
		for i, hash := range batch {
			if i >= len(parsed) {
				break
			}
			if target := strings.TrimSpace(parsed[i]); target != "" {
				result[hash] = target
			}
		}
	}
	return result, nil
}

// chatOnce 调用对话模型并聚合流式输出。
func (s *Service) chatOnce(ctx context.Context, provider ChatProvider, model, system, user string) (string, error) {
	chunks, err := provider.Chat(ctx, ChatRequest{
		Model: model,
		Messages: []ChatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Temperature: 0,
		MaxTokens:   2048,
	})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for chunk := range chunks {
		b.WriteString(chunk.Delta)
	}
	return b.String(), nil
}

// siteTranslateLanguage 把语言代码转成提示词中的目标语言名称。
func siteTranslateLanguage(locale string) string {
	switch strings.ToLower(locale) {
	case "en":
		return "英文"
	case "ja":
		return "日文"
	case "ko":
		return "韩文"
	case "zh-tw", "zh-hk":
		return "繁体中文"
	default:
		return locale
	}
}

// hasHanText 判断文案是否包含中文，纯英文/数字/符号无需翻译。
func hasHanText(value string) bool {
	for _, r := range value {
		if r >= 0x4e00 && r <= 0x9fa5 {
			return true
		}
	}
	return false
}

// siteTextHash 计算原文哈希，作为翻译缓存键。
func siteTextHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// DeleteAsset 软删除资产：仅从列表中移除，文件与原记录保留。
func (s *Service) DeleteAsset(ctx context.Context, id string) error {
	db := s.conn(ctx)
	var asset Asset
	if err := db.Where("id = ?", id).First(&asset).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("资产不存在")
		}
		return core.Internal(err)
	}
	if err := db.Delete(&asset).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// DeleteClientAsset C 端用户删除自己的资产，仅校验归属后软删除（文件保留）。
func (s *Service) DeleteClientAsset(ctx context.Context, userType, userID, id string) error {
	if userType == "" || userID == "" {
		return core.NotFound("资产不存在")
	}
	res := s.conn(ctx).Where("id = ? AND user_type = ? AND user_id = ?", id, userType, userID).Delete(&Asset{})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("资产不存在")
	}
	return nil
}

// SetAssetPublic 设置资产是否在站点作品列表公开。
func (s *Service) SetAssetPublic(ctx context.Context, id string, public bool) error {
	db := s.conn(ctx)
	var asset Asset
	if err := db.Where("id = ?", id).First(&asset).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("资产不存在")
		}
		return core.Internal(err)
	}
	if err := db.Model(&asset).Update("is_public", public).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// fillAssetOwners 为资产补充所属用户名称：终端用户取昵称/手机号，管理员取名称。
func (s *Service) fillAssetOwners(ctx context.Context, rows []AssetView) error {
	endUserIDs := make([]string, 0, len(rows))
	memberIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.UserID == "" {
			continue
		}
		if row.UserType == "end_user" {
			endUserIDs = append(endUserIDs, row.UserID)
		} else {
			memberIDs = append(memberIDs, row.UserID)
		}
	}
	db := s.conn(ctx)
	names := make(map[string]string, len(rows))
	if len(endUserIDs) > 0 && db.Migrator().HasTable("end_user") {
		var users []struct {
			ID       string
			Nickname string
			Phone    string
		}
		if err := db.Table("end_user").Select("id, nickname, phone").Where("id IN ?", endUserIDs).Scan(&users).Error; err != nil {
			return core.Internal(err)
		}
		for _, user := range users {
			name := user.Nickname
			if name == "" {
				name = user.Phone
			}
			names[user.ID] = name
		}
	}
	if len(memberIDs) > 0 && db.Migrator().HasTable("user") {
		var users []struct {
			ID   string
			Name string
		}
		if err := db.Table("user").Select("id, name").Where("id IN ?", memberIDs).Scan(&users).Error; err != nil {
			return core.Internal(err)
		}
		for _, user := range users {
			names[user.ID] = user.Name
		}
	}
	for i := range rows {
		rows[i].UserName = names[rows[i].UserID]
	}
	return nil
}

// ListUsageLogs 租户 AI 调用日志（按时间倒序，可按能力/厂商/用户过滤）。
func (s *Service) ListUsageLogs(ctx context.Context, q UsageLogQuery) ([]UsageLog, int64, error) {
	db := s.conn(ctx)
	tx := db.Model(&UsageLog{})
	if q.Capability != "" {
		tx = tx.Where("capability = ?", q.Capability)
	}
	if q.Provider != "" {
		tx = tx.Where("provider = ?", q.Provider)
	}
	if q.UserType != "" {
		tx = tx.Where("user_type = ?", q.UserType)
	}
	if q.UserID != "" {
		tx = tx.Where("user_id = ?", q.UserID)
	}
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.Keyword != "" {
		ids, err := usageUserIDsByKeyword(db, q.Keyword)
		if err != nil {
			return nil, 0, core.Internal(err)
		}
		if len(ids) == 0 {
			return []UsageLog{}, 0, nil
		}
		tx = tx.Where("user_id IN ?", ids)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []UsageLog
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	if err := fillUsageLogUsers(db, rows); err != nil {
		return nil, 0, core.Internal(err)
	}
	// 请求参数与返回结果仅总后台可见，租户后台不返回原文。
	for i := range rows {
		rows[i].RequestJSON = ""
		rows[i].ResponseJSON = ""
	}
	return rows, total, nil
}

// ListUsageLogsForTenant 平台侧查询指定站点的 AI 调用日志，按站点数据库路由读取。
func (s *Service) ListUsageLogsForTenant(ctx context.Context, tc *core.TenantContext, q UsageLogQuery) ([]UsageLog, int64, error) {
	q.Normalize()
	tctx := core.WithTenant(ctx, tc)
	db := database.Scoped(tctx, s.db)
	tx := db.Model(&UsageLog{}).Where("tenant_id = ?", tc.ID)
	if q.Capability != "" {
		tx = tx.Where("capability = ?", q.Capability)
	}
	if q.Provider != "" {
		tx = tx.Where("provider = ?", q.Provider)
	}
	if q.UserType != "" {
		tx = tx.Where("user_type = ?", q.UserType)
	}
	if q.UserID != "" {
		tx = tx.Where("user_id = ?", q.UserID)
	}
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.Keyword != "" {
		ids, err := usageUserIDsByKeyword(db, q.Keyword)
		if err != nil {
			return nil, 0, core.Internal(err)
		}
		if len(ids) == 0 {
			return []UsageLog{}, 0, nil
		}
		tx = tx.Where("user_id IN ?", ids)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []UsageLog
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	if err := fillUsageLogUsers(db, rows); err != nil {
		return nil, 0, core.Internal(err)
	}
	return rows, total, nil
}

// usageUserIDsByKeyword 按昵称、手机号、邮箱匹配 C 端用户与租户成员。
func usageUserIDsByKeyword(db *gorm.DB, keyword string) ([]string, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, nil
	}
	like := "%" + keyword + "%"
	ids := make([]string, 0, 16)
	if db.Migrator().HasTable("end_user") {
		var endIDs []string
		if err := db.Table("end_user").
			Where("nickname LIKE ? OR phone LIKE ? OR email LIKE ? OR id = ?", like, like, like, keyword).
			Pluck("id", &endIDs).Error; err != nil {
			return nil, err
		}
		ids = append(ids, endIDs...)
	}
	if db.Migrator().HasTable("tenant_member") {
		var memberIDs []string
		if err := db.Table("tenant_member").
			Where("nickname LIKE ? OR id = ?", like, keyword).
			Pluck("id", &memberIDs).Error; err != nil {
			return nil, err
		}
		if db.Migrator().HasTable("account") {
			var accountIDs []string
			if err := db.Table("account").
				Where("phone LIKE ? OR email LIKE ?", like, like).
				Pluck("id", &accountIDs).Error; err != nil {
				return nil, err
			}
			if len(accountIDs) > 0 {
				var byAccount []string
				if err := db.Table("tenant_member").
					Where("account_id IN ?", accountIDs).
					Pluck("id", &byAccount).Error; err != nil {
					return nil, err
				}
				memberIDs = append(memberIDs, byAccount...)
			}
		}
		ids = append(ids, memberIDs...)
	}
	return ids, nil
}

// fillUsageLogUsers 为日志补充用户昵称与联系方式，便于后台按人识别。
func fillUsageLogUsers(db *gorm.DB, rows []UsageLog) error {
	if len(rows) == 0 {
		return nil
	}
	endIDs := make([]string, 0, len(rows))
	memberIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.UserID == "" {
			continue
		}
		if row.UserType == "end_user" {
			endIDs = append(endIDs, row.UserID)
		} else {
			memberIDs = append(memberIDs, row.UserID)
		}
	}
	if len(endIDs) > 0 && db.Migrator().HasTable("end_user") {
		var users []struct {
			ID       string
			Nickname string
			Phone    string
			Email    string
		}
		if err := db.Table("end_user").Select("id, nickname, phone, email").Where("id IN ?", endIDs).Scan(&users).Error; err != nil {
			return err
		}
		for _, u := range users {
			for i := range rows {
				if rows[i].UserID == u.ID {
					rows[i].Nickname = u.Nickname
					rows[i].Phone = u.Phone
					rows[i].Email = u.Email
				}
			}
		}
	}
	if len(memberIDs) > 0 && db.Migrator().HasTable("tenant_member") {
		var users []struct {
			ID       string
			Nickname string
		}
		if err := db.Table("tenant_member").Select("id, nickname").Where("id IN ?", memberIDs).Scan(&users).Error; err != nil {
			return err
		}
		for _, u := range users {
			for i := range rows {
				if rows[i].UserID == u.ID {
					rows[i].Nickname = u.Nickname
				}
			}
		}
	}
	return nil
}

// ListConversations 当前用户的会话列表。
func (s *Service) ListConversations(ctx context.Context, auth *core.AuthContext, q core.PageQuery) ([]Conversation, int64, error) {
	tx := s.conn(ctx).Model(&Conversation{})
	if auth != nil && auth.SubjectID != "" {
		tx = tx.Where("user_id = ?", auth.SubjectID)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []Conversation
	if err := tx.Order("pinned desc, updated_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	return rows, total, nil
}

// ListMessages 会话消息。C 端用户仅可读取自己的会话。
func (s *Service) ListMessages(ctx context.Context, conversationID string, q core.PageQuery, auth *core.AuthContext) ([]Message, int64, error) {
	if auth != nil && auth.SubjectType == core.SubjectEndUser {
		var conv Conversation
		if err := s.conn(ctx).Where("id = ? AND user_type = ? AND user_id = ?", conversationID, "end_user", auth.SubjectID).
			First(&conv).Error; err != nil {
			return nil, 0, core.NotFound("会话不存在")
		}
	}
	tx := s.conn(ctx).Model(&Message{}).Where("conversation_id = ?", conversationID)
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []Message
	if err := tx.Order("created_at asc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	for i := range rows {
		if rows[i].CitationsJSON != "" {
			_ = json.Unmarshal([]byte(rows[i].CitationsJSON), &rows[i].Citations)
		}
	}
	return rows, total, nil
}

// DeleteConversation 软删除会话。C 端用户仅可删除自己的会话。
func (s *Service) DeleteConversation(ctx context.Context, id string, auth *core.AuthContext) error {
	tx := s.conn(ctx).Where("id = ?", id)
	if auth != nil && auth.SubjectType == core.SubjectEndUser {
		tx = tx.Where("user_type = ? AND user_id = ?", "end_user", auth.SubjectID)
	}
	res := tx.Delete(&Conversation{})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("会话不存在")
	}
	return nil
}

func decodeModels(raw string) []ModelSpec {
	var out []ModelSpec
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func contains(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
