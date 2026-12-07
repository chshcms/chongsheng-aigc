package billing

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/ai"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// TenantModelPrice 租户零售价覆盖：平台在模型管理中维护成本价 / 进件价 / 建议零售价，
// 租户按厂商 + 能力 + 模型 + 规格维护自己的零售价，计费匹配到模型价目后以此覆盖零售价。
type TenantModelPrice struct {
	ID          string  `gorm:"column:id;size:26;primaryKey" json:"id"`
	TenantID    string  `gorm:"column:tenant_id;size:26;not null;uniqueIndex:uk_tenant_model_price,priority:1" json:"tenantId"`
	Provider    string  `gorm:"column:provider;size:32;not null;uniqueIndex:uk_tenant_model_price,priority:2" json:"provider"`
	Capability  string  `gorm:"column:capability;size:16;not null;uniqueIndex:uk_tenant_model_price,priority:3" json:"capability"`
	Model       string  `gorm:"column:model;size:64;not null;default:'';uniqueIndex:uk_tenant_model_price,priority:4" json:"model"`
	Variant     string  `gorm:"column:variant;size:255;not null;default:'';uniqueIndex:uk_tenant_model_price,priority:5" json:"variant"`
	Unit        string  `gorm:"column:unit;size:32;not null;default:''" json:"unit"`
	RetailPrice float64 `gorm:"column:retail_price;not null;default:0" json:"retailPrice"`
	// InputRetailJSON 租户按输入类型（text/image/video/audio）覆盖的零售价，如 {"text":0.002}。
	InputRetailJSON string    `gorm:"column:input_retail_json;type:text;not null;default:'{}'" json:"-"`
	CreatedAt       time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt       time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (TenantModelPrice) TableName() string { return "billing_tenant_model_price" }

// TenantInputPrice 租户价目中的输入价格（文本/图片/视频/音频）。
type TenantInputPrice struct {
	Type         string  `json:"type"`
	Label        string  `json:"label"`
	Unit         string  `json:"unit"`
	CostPrice    float64 `json:"costPrice"`
	InboundPrice float64 `json:"inboundPrice"`
	SuggestPrice float64 `json:"suggestPrice"`
	RetailPrice  float64 `json:"retailPrice"`
	Customized   bool    `json:"customized"`
}

// TenantModelPriceRow 租户模型价目视图：平台价 + 租户零售价。
type TenantModelPriceRow struct {
	Provider     string             `json:"provider"`
	ProviderName string             `json:"providerName"`
	Capability   string             `json:"capability"`
	Model        string             `json:"model"`
	ModelName    string             `json:"modelName"`
	Variant      string             `json:"variant"`
	Unit         string             `json:"unit"`
	CostPrice    float64            `json:"costPrice"`
	InboundPrice float64            `json:"inboundPrice"`
	SuggestPrice float64            `json:"suggestPrice"`
	RetailPrice  float64            `json:"retailPrice"`
	Inputs       []TenantInputPrice `json:"inputs"`
	Customized   bool               `json:"customized"`
}

// TenantModelPriceInput 租户零售价保存入参。
type TenantModelPriceInput struct {
	Provider          string             `json:"provider"`
	Capability        string             `json:"capability"`
	Model             string             `json:"model"`
	Variant           string             `json:"variant"`
	RetailPrice       float64            `json:"retailPrice"`
	InputRetailPrices map[string]float64 `json:"inputRetailPrices"`
}

// modelPriceVariant 把价目组合键转换为稳定字符串，作为租户零售价覆盖的匹配键。
func modelPriceVariant(match map[string]string) string {
	if len(match) == 0 {
		return ""
	}
	keys := make([]string, 0, len(match))
	for k := range match {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+match[k])
	}
	return strings.Join(parts, ";")
}

func tenantModelPriceKey(provider, capability, model, variant string) string {
	return provider + "|" + capability + "|" + model + "|" + variant
}

type modelInputDef struct {
	Type  string
	Label string
	Unit  string
	Tier  *ai.PriceTier
}

// modelInputDefs 模型价目中已配置的输入计价档位。
func modelInputDefs(price ai.ModelPrice) []modelInputDef {
	return []modelInputDef{
		{Type: "text", Label: "文本/多模态", Unit: "1K tokens", Tier: price.InputText},
		{Type: "image", Label: "图片", Unit: "张", Tier: price.InputImage},
		{Type: "video", Label: "视频", Unit: "秒", Tier: price.InputVideo},
		{Type: "audio", Label: "音频", Unit: "秒", Tier: price.InputAudio},
	}
}

// decodeInputRetail 解析租户输入类型零售价覆盖配置。
func decodeInputRetail(raw string) map[string]float64 {
	out := make(map[string]float64)
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

// inputPriceRows 组装输入价格列表：平台价 + 租户覆盖后的零售价。
func inputPriceRows(price ai.ModelPrice, override map[string]float64) []TenantInputPrice {
	out := make([]TenantInputPrice, 0, 4)
	for _, def := range modelInputDefs(price) {
		if def.Tier == nil {
			continue
		}
		retail := def.Tier.RetailPrice
		if retail <= 0 {
			retail = def.Tier.SuggestPrice
		}
		customized := false
		if value, ok := override[def.Type]; ok {
			retail = value
			customized = true
		}
		out = append(out, TenantInputPrice{
			Type: def.Type, Label: def.Label, Unit: def.Unit,
			CostPrice: def.Tier.CostPrice, InboundPrice: def.Tier.InboundPrice,
			SuggestPrice: def.Tier.SuggestPrice, RetailPrice: retail, Customized: customized,
		})
	}
	return out
}

// applyInputRetail 用租户覆盖价替换输入计价档位的零售价。
func applyInputRetail(tiers map[string]ai.PriceTier, override map[string]float64) {
	if len(tiers) == 0 || len(override) == 0 {
		return
	}
	for typ, value := range override {
		tier, ok := tiers[typ]
		if !ok {
			continue
		}
		tier.RetailPrice = value
		tiers[typ] = tier
	}
}

type modelPriceSource struct {
	Provider string
	Name     string
	Models   []ai.ModelSpec
}

// modelPriceSources 汇总租户可用的模型来源，优先级与计费一致：
// BYOK 取租户实例，其余取平台实例；实例未配置模型或缺失时回落到厂商目录。
func (s *Service) modelPriceSources(ctx context.Context, tenantID string) []modelPriceSource {
	type catalogRow struct {
		ProviderKey string `gorm:"column:provider_key"`
		Name        string `gorm:"column:name"`
		SpecsJSON   string `gorm:"column:specs_json"`
	}
	var cats []catalogRow
	if err := s.platform(ctx).Table("ai_provider_catalog").
		Select("provider_key, name, COALESCE(specs_json, '') AS specs_json").
		Where("enabled = ?", true).Order("provider_key asc").Scan(&cats).Error; err != nil {
		return nil
	}
	names := make(map[string]string, len(cats))
	catalogModels := make(map[string][]ai.ModelSpec, len(cats))
	for _, row := range cats {
		names[row.ProviderKey] = row.Name
		var meta struct {
			Models []ai.ModelSpec `json:"models"`
		}
		if json.Unmarshal([]byte(row.SpecsJSON), &meta) == nil {
			catalogModels[row.ProviderKey] = meta.Models
		}
	}

	scope := ai.PlatformTenantID
	byok := false
	if tc := core.TenantFrom(ctx); tc != nil && tc.AIMode == tenant.AIModeBYOK {
		scope = tenantID
		byok = true
	}
	type instanceRow struct {
		ProviderKey string `gorm:"column:provider_key"`
		ModelsJSON  string `gorm:"column:models_json"`
	}
	var instances []instanceRow
	if err := s.platform(ctx).Table("ai_provider").
		Select("provider_key, COALESCE(models_json, '') AS models_json").
		Where("tenant_id = ? AND enabled = ?", scope, true).
		Order("provider_key asc").Scan(&instances).Error; err != nil {
		return nil
	}

	out := make([]modelPriceSource, 0, len(instances)+len(cats))
	seen := make(map[string]bool, len(instances))
	for _, inst := range instances {
		var models []ai.ModelSpec
		_ = json.Unmarshal([]byte(inst.ModelsJSON), &models)
		// 实例与目录合并：目录保存模型定义与价目，实例配置了价目时以实例为准。
		models = mergeModelSpecs(catalogModels[inst.ProviderKey], models)
		seen[inst.ProviderKey] = true
		name := names[inst.ProviderKey]
		if name == "" {
			name = inst.ProviderKey
		}
		out = append(out, modelPriceSource{Provider: inst.ProviderKey, Name: name, Models: models})
	}
	if byok {
		// BYOK 租户只能调用、定价自身配置的厂商，未配置的目录厂商不纳入价目。
		return out
	}
	for _, row := range cats {
		if seen[row.ProviderKey] {
			continue
		}
		models := catalogModels[row.ProviderKey]
		if len(models) == 0 {
			continue
		}
		out = append(out, modelPriceSource{Provider: row.ProviderKey, Name: row.Name, Models: models})
	}
	return out
}

// mergeModelSpecs 合并目录与实例的模型定义：以目录为底，实例配置了价目时覆盖，
// 与计费时「实例优先、目录兜底」的查找顺序保持一致。
func mergeModelSpecs(catalog, instance []ai.ModelSpec) []ai.ModelSpec {
	index := make(map[string]int, len(catalog)+len(instance))
	out := make([]ai.ModelSpec, 0, len(catalog)+len(instance))
	for _, spec := range catalog {
		index[spec.Capability+"|"+spec.Key] = len(out)
		out = append(out, spec)
	}
	for _, spec := range instance {
		id := spec.Capability + "|" + spec.Key
		idx, ok := index[id]
		if !ok {
			index[id] = len(out)
			out = append(out, spec)
			continue
		}
		if len(spec.Prices) > 0 || len(out[idx].Prices) == 0 {
			out[idx] = spec
		}
	}
	return out
}

// TenantModelPrices 租户价目列表：列出可用模型的平台价格与租户零售价。
func (s *Service) TenantModelPrices(ctx context.Context, capability string) ([]TenantModelPriceRow, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return nil, core.TenantRequired()
	}
	var overrides []TenantModelPrice
	if err := s.platform(ctx).Where("tenant_id = ?", tc.ID).Find(&overrides).Error; err != nil {
		return nil, core.Internal(err)
	}
	overrideMap := make(map[string]TenantModelPrice, len(overrides))
	for _, row := range overrides {
		overrideMap[tenantModelPriceKey(row.Provider, row.Capability, row.Model, row.Variant)] = row
	}

	out := make([]TenantModelPriceRow, 0)
	for _, src := range s.modelPriceSources(ctx, tc.ID) {
		for _, spec := range src.Models {
			if capability != "" && spec.Capability != capability {
				continue
			}
			for _, price := range spec.Prices {
				variant := modelPriceVariant(price.Match)
				retail := price.RetailPrice
				if retail <= 0 {
					retail = price.SuggestPrice
				}
				customized := false
				inputRetail := map[string]float64{}
				if row, ok := overrideMap[tenantModelPriceKey(src.Provider, spec.Capability, spec.Key, variant)]; ok {
					retail = row.RetailPrice
					customized = true
					inputRetail = decodeInputRetail(row.InputRetailJSON)
				}
				unit := strings.TrimSpace(price.Unit)
				if unit == "" {
					unit = spec.Unit
				}
				out = append(out, TenantModelPriceRow{
					Provider:     src.Provider,
					ProviderName: src.Name,
					Capability:   spec.Capability,
					Model:        spec.Key,
					ModelName:    spec.Name,
					Variant:      variant,
					Unit:         unit,
					CostPrice:    price.CostPrice,
					InboundPrice: price.InboundPrice,
					SuggestPrice: price.SuggestPrice,
					RetailPrice:  retail,
					Inputs:       inputPriceRows(price, inputRetail),
					Customized:   customized,
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		if a.Capability != b.Capability {
			return a.Capability < b.Capability
		}
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		return a.Variant < b.Variant
	})
	return out, nil
}

// SaveTenantModelPrice 保存租户对某条模型价目的零售价。
func (s *Service) SaveTenantModelPrice(ctx context.Context, in TenantModelPriceInput) (*TenantModelPriceRow, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return nil, core.TenantRequired()
	}
	in.Provider = strings.TrimSpace(in.Provider)
	in.Capability = strings.TrimSpace(in.Capability)
	in.Model = strings.TrimSpace(in.Model)
	in.Variant = strings.TrimSpace(in.Variant)
	if in.Provider == "" || in.Capability == "" || in.Model == "" {
		return nil, core.BadRequest("模型信息不完整")
	}
	if in.RetailPrice < 0 {
		return nil, core.BadRequest("零售价不能为负")
	}

	var target *TenantModelPriceRow
	var matched ai.ModelPrice
	for _, src := range s.modelPriceSources(ctx, tc.ID) {
		if src.Provider != in.Provider {
			continue
		}
		for _, spec := range src.Models {
			if spec.Capability != in.Capability || spec.Key != in.Model {
				continue
			}
			for _, price := range spec.Prices {
				if modelPriceVariant(price.Match) != in.Variant {
					continue
				}
				unit := strings.TrimSpace(price.Unit)
				if unit == "" {
					unit = spec.Unit
				}
				target = &TenantModelPriceRow{
					Provider: src.Provider, ProviderName: src.Name,
					Capability: spec.Capability, Model: spec.Key, ModelName: spec.Name,
					Variant: in.Variant, Unit: unit,
					CostPrice: price.CostPrice, InboundPrice: price.InboundPrice, SuggestPrice: price.SuggestPrice,
				}
				matched = price
			}
		}
	}
	if target == nil {
		return nil, core.NotFound("未找到对应的模型价目，请先在厂商模型管理中配置价格")
	}
	if target.InboundPrice > 0 && in.RetailPrice < target.InboundPrice {
		return nil, core.BadRequest("零售价不能低于进件价")
	}
	// 输入类型零售价可单独覆盖，但只能调整平台已配置的输入计价档位，且不得低于对应进件价。
	inputDefs := make(map[string]modelInputDef, 4)
	for _, def := range modelInputDefs(matched) {
		if def.Tier != nil {
			inputDefs[def.Type] = def
		}
	}
	inputRetail := make(map[string]float64, len(in.InputRetailPrices))
	for typ, value := range in.InputRetailPrices {
		def, ok := inputDefs[typ]
		if !ok {
			continue
		}
		if value < 0 {
			return nil, core.BadRequest(def.Label + "输入零售价不能为负")
		}
		if def.Tier.InboundPrice > 0 && value < def.Tier.InboundPrice {
			return nil, core.BadRequest(def.Label + "输入零售价不能低于进件价")
		}
		inputRetail[typ] = value
	}
	inputRetailJSON, err := json.Marshal(inputRetail)
	if err != nil {
		return nil, core.Internal(err)
	}

	now := nowUTC()
	var row TenantModelPrice
	err = s.platform(ctx).
		Where("tenant_id = ? AND provider = ? AND capability = ? AND model = ? AND variant = ?",
			tc.ID, in.Provider, in.Capability, in.Model, in.Variant).
		First(&row).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		row = TenantModelPrice{
			ID: core.NewID(), TenantID: tc.ID, Provider: in.Provider,
			Capability: in.Capability, Model: in.Model, Variant: in.Variant, CreatedAt: now,
		}
	case err != nil:
		return nil, core.Internal(err)
	}
	row.Unit = target.Unit
	row.RetailPrice = in.RetailPrice
	row.InputRetailJSON = string(inputRetailJSON)
	row.UpdatedAt = now
	if err := s.platform(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	target.RetailPrice = in.RetailPrice
	target.Inputs = inputPriceRows(matched, inputRetail)
	target.Customized = true
	return target, nil
}

// tenantModelRetail 读取租户为指定模型价目设置的零售价（含输入类型覆盖价）。
func (s *Service) tenantModelRetail(ctx context.Context, tenantID, provider, capability, model, variant string) (TenantModelPrice, bool) {
	if tenantID == "" {
		return TenantModelPrice{}, false
	}
	var row TenantModelPrice
	err := s.platform(ctx).
		Where("tenant_id = ? AND provider = ? AND capability = ? AND model = ? AND variant = ?",
			tenantID, provider, capability, model, variant).
		First(&row).Error
	if err != nil {
		return TenantModelPrice{}, false
	}
	return row, true
}

// TenantModelPrices 租户模型价目列表接口。
func (h *Handler) TenantModelPrices(c *gin.Context) {
	list, err := h.svc.TenantModelPrices(c.Request.Context(), c.Query("capability"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// SaveTenantModelPrice 保存租户模型零售价接口。
func (h *Handler) SaveTenantModelPrice(c *gin.Context) {
	var req TenantModelPriceInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	item, err := h.svc.SaveTenantModelPrice(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, item)
}
