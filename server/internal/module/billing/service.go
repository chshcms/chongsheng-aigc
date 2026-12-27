package billing

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/ai"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Service 计费领域服务：套餐、订阅、钱包、双账本、订单与用量。
type Service struct {
	db              *gorm.DB
	payment         PaymentProvider
	externalPayment PaymentProvider
	cipher          *core.Cipher
	appConfirm      func(ctx context.Context, tenantID, orderID, orderNo, tradeNo string) error
}

// SetAppPaymentConfirmer 注入应用购买订单的到账确认回调，供在线支付回调统一路由。
func (s *Service) SetAppPaymentConfirmer(fn func(ctx context.Context, tenantID, orderID, orderNo, tradeNo string) error) {
	s.appConfirm = fn
}

func NewService(db *gorm.DB) *Service { return &Service{db: db} }

// SetPayment 注入租户侧在线支付适配器；未注入时保持默认关闭。
func (s *Service) SetPayment(p PaymentProvider) { s.payment = p }

// SetExternalPayment 注入外部业务（C 端应用购买）支付适配器，默认关闭。
func (s *Service) SetExternalPayment(p PaymentProvider) { s.externalPayment = p }

// SetCipher 注入字段加密组件，用于加密保存收款接口密钥。
func (s *Service) SetCipher(c *core.Cipher) { s.cipher = c }

func nowUTC() time.Time { return time.Now().UTC() }

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

// conn 返回当前租户上下文对应的连接；平台上下文使用基础连接。
func (s *Service) conn(ctx context.Context) *gorm.DB { return database.Scoped(ctx, s.db) }

func (s *Service) platform(ctx context.Context) *gorm.DB {
	return s.db.WithContext(core.WithPlatform(ctx))
}

// tenantCfg 读取租户配置行：AI 接入模式与 C 端计费策略均以数据库为准。
func (s *Service) tenantCfg(ctx context.Context) (*tenant.Tenant, error) {
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return nil, err
	}
	var row tenant.Tenant
	if err := s.platform(ctx).Where("id = ?", tenantID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.TenantRequired()
		}
		return nil, core.Internal(err)
	}
	return &row, nil
}

func tenantIDOf(ctx context.Context) (string, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return "", core.TenantRequired()
	}
	return tc.ID, nil
}

// ---------- 套餐 ----------

// PlanView 套餐视图，附带解析后的额度与特性。
type PlanView struct {
	Plan
	Quota    map[string]float64 `json:"quota"`
	Features []string           `json:"features"`
}

func toPlanView(p Plan) PlanView {
	return PlanView{Plan: p, Quota: decodeQuota(p.QuotaJSON), Features: decodeStrings(p.FeaturesJSON)}
}

func decodeQuota(raw string) map[string]float64 {
	out := map[string]float64{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func decodeStrings(raw string) []string {
	out := []string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

// ListPlans 套餐列表；租户端只返回启用中的套餐。
func (s *Service) ListPlans(ctx context.Context, onlyActive bool) ([]PlanView, error) {
	tx := s.platform(ctx).Model(&Plan{})
	if onlyActive {
		tx = tx.Where("status = ?", PlanActive)
	}
	var rows []Plan
	if err := tx.Order("sort asc, created_at asc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make([]PlanView, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPlanView(row))
	}
	return out, nil
}

// PlanInput 套餐保存入参。
type PlanInput struct {
	Code        string
	Name        string
	Description string
	Price       float64
	PeriodDays  int
	Quota       map[string]float64
	Features    []string
	Status      string
	Sort        int
}

func normalisePlan(in *PlanInput) error {
	in.Code = strings.ToLower(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	if in.Code == "" || !isCode(in.Code) {
		return core.BadRequest("套餐编码需以小写字母开头，仅含小写字母、数字与中划线")
	}
	if in.Name == "" {
		return core.BadRequest("套餐名称不能为空")
	}
	if in.Price < 0 {
		return core.BadRequest("套餐价格不能为负")
	}
	if in.PeriodDays <= 0 {
		in.PeriodDays = 30
	}
	if in.Status != PlanActive && in.Status != PlanDisabled {
		in.Status = PlanActive
	}
	if in.Quota == nil {
		in.Quota = map[string]float64{}
	}
	return nil
}

func isCode(code string) bool {
	if len(code) < 2 || len(code) > 32 {
		return false
	}
	for i, r := range code {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
			if i == 0 {
				return false
			}
		case r == '-':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// SavePlan 创建或更新套餐。
func (s *Service) SavePlan(ctx context.Context, id string, in PlanInput) (*PlanView, error) {
	if err := normalisePlan(&in); err != nil {
		return nil, err
	}
	quotaJSON, _ := json.Marshal(in.Quota)
	featuresJSON, _ := json.Marshal(in.Features)
	now := nowUTC()
	var row Plan
	if id != "" {
		if err := s.platform(ctx).Where("id = ?", id).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("套餐不存在")
			}
			return nil, core.Internal(err)
		}
	}
	if row.ID == "" {
		var count int64
		if err := s.platform(ctx).Model(&Plan{}).Where("code = ?", in.Code).Count(&count).Error; err != nil {
			return nil, core.Internal(err)
		}
		if count > 0 {
			return nil, core.Conflict("套餐编码已存在")
		}
		row = Plan{ID: core.NewID(), CreatedAt: now}
	}
	row.Code = in.Code
	row.Name = in.Name
	row.Description = in.Description
	row.Price = in.Price
	row.PeriodDays = in.PeriodDays
	row.QuotaJSON = string(quotaJSON)
	row.FeaturesJSON = string(featuresJSON)
	row.Status = in.Status
	row.Sort = in.Sort
	row.UpdatedAt = now
	if err := s.platform(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toPlanView(row)
	return &view, nil
}

// DeletePlan 删除未被订阅的套餐。
func (s *Service) DeletePlan(ctx context.Context, id string) error {
	var row Plan
	if err := s.platform(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("套餐不存在")
		}
		return core.Internal(err)
	}
	var count int64
	if err := s.platform(ctx).Model(&Subscription{}).Where("plan_code = ? AND status = ?", row.Code, SubActive).Count(&count).Error; err != nil {
		return core.Internal(err)
	}
	if count > 0 {
		return core.Conflict("该套餐仍有租户在用，无法删除")
	}
	if err := s.platform(ctx).Delete(&Plan{}, "id = ?", id).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// ---------- 价目 ----------

// ListPrices 平台价目列表（租户价目不参与平台计价）。
func (s *Service) ListPrices(ctx context.Context, capability string) ([]PriceItem, error) {
	tx := s.platform(ctx).Model(&PriceItem{}).Where("tenant_id = ?", "")
	if capability != "" {
		tx = tx.Where("capability = ?", capability)
	}
	var rows []PriceItem
	if err := tx.Order("capability asc, model asc, variant asc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	return rows, nil
}

// PriceInput 价目保存入参。
type PriceInput struct {
	Capability   string
	Model        string
	Variant      string
	Unit         string
	CostPrice    float64
	InboundPrice float64
	RetailPrice  float64
	SuggestPrice float64
	Status       string
}

// normalisePriceInput 统一价目入参默认值，并校验价格关系：
// 平台价目校验 建议零售价 ≥ 进件价 ≥ 成本价；BYOK 自有价目无需进件价，校验 零售价 ≥ 成本价。
func normalisePriceInput(in *PriceInput, platform bool) error {
	in.Capability = strings.TrimSpace(in.Capability)
	in.Unit = strings.TrimSpace(in.Unit)
	in.Model = strings.TrimSpace(in.Model)
	in.Variant = strings.TrimSpace(in.Variant)
	if in.Capability == "" {
		return core.BadRequest("能力不能为空")
	}
	if in.Unit == "" {
		in.Unit = defaultUnit(in.Capability)
	}
	if in.CostPrice < 0 || in.InboundPrice < 0 || in.RetailPrice < 0 || in.SuggestPrice < 0 {
		return core.BadRequest("价格不能为负")
	}
	if platform {
		if in.SuggestPrice < in.InboundPrice || in.InboundPrice < in.CostPrice {
			return core.BadRequest("需满足 建议零售价 ≥ 进件价 ≥ 成本价")
		}
	} else {
		// BYOK 模式由租户直接对接模型厂商，不涉及平台进件结算。
		in.InboundPrice = 0
		if in.RetailPrice < in.CostPrice {
			return core.BadRequest("需满足 零售价 ≥ 成本价")
		}
	}
	if in.Status != PlanActive && in.Status != PlanDisabled {
		in.Status = PlanActive
	}
	return nil
}

// SavePrice 保存平台价目，版本号自增，历史用量保留快照。
func (s *Service) SavePrice(ctx context.Context, id string, in PriceInput) (*PriceItem, error) {
	if err := normalisePriceInput(&in, true); err != nil {
		return nil, err
	}
	now := nowUTC()
	var row PriceItem
	if id != "" {
		if err := s.platform(ctx).Where("id = ? AND tenant_id = ?", id, "").First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("价目不存在")
			}
			return nil, core.Internal(err)
		}
	}
	if row.ID == "" {
		var count int64
		if err := s.platform(ctx).Model(&PriceItem{}).Where("tenant_id = ? AND capability = ? AND model = ? AND variant = ? AND unit = ?", "", in.Capability, in.Model, in.Variant, in.Unit).Count(&count).Error; err != nil {
			return nil, core.Internal(err)
		}
		if count > 0 {
			return nil, core.Conflict("该能力、模型、规格与计费单位的价目已存在")
		}
		row = PriceItem{ID: core.NewID(), Version: "v1", CreatedAt: now}
	} else if priceFieldsChanged(&row, in, false) {
		// 仅价格或计量口径变化才自增版本，单纯启停不改变历史用量快照。
		row.Version = nextVersion(row.Version)
	}
	row.Capability = in.Capability
	row.Model = in.Model
	row.Variant = in.Variant
	row.Unit = in.Unit
	row.CostPrice = in.CostPrice
	row.InboundPrice = in.InboundPrice
	row.SuggestPrice = in.SuggestPrice
	row.RetailPrice = 0
	row.Status = in.Status
	row.UpdatedAt = now
	if err := s.platform(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &row, nil
}

// TenantListPrices 租户价目列表：
//   - 平台托管：以平台价目为基准，租户仅覆盖建议零售价；
//   - BYOK：首访时从平台复制默认行，租户可完整维护三层价格。
func (s *Service) TenantListPrices(ctx context.Context, capability string) ([]PriceItem, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return nil, core.TenantRequired()
	}
	if tc.AIMode != tenant.AIModeBYOK {
		return s.platformTenantPrices(ctx, tc.ID, capability)
	}
	var count int64
	if err := s.platform(ctx).Model(&PriceItem{}).Where("tenant_id = ?", tc.ID).Count(&count).Error; err != nil {
		return nil, core.Internal(err)
	}
	if count == 0 {
		var defaults []PriceItem
		if err := s.platform(ctx).Where("tenant_id = ?", "").Order("capability asc, model asc, variant asc").Find(&defaults).Error; err != nil {
			return nil, core.Internal(err)
		}
		if len(defaults) > 0 {
			now := nowUTC()
			rows := make([]PriceItem, 0, len(defaults))
			for _, item := range defaults {
				item.ID = core.NewID()
				item.TenantID = tc.ID
				// 平台行的零售价不再维护；BYOK 不涉及进件结算，初始零售价取平台建议零售价。
				item.RetailPrice = item.SuggestPrice
				item.InboundPrice = 0
				item.CreatedAt = now
				item.UpdatedAt = now
				rows = append(rows, item)
			}
			if err := s.platform(ctx).Create(&rows).Error; err != nil {
				return nil, core.Internal(err)
			}
		}
	}
	tx := s.platform(ctx).Where("tenant_id = ?", tc.ID)
	if capability != "" {
		tx = tx.Where("capability = ?", capability)
	}
	var rows []PriceItem
	if err := tx.Order("capability asc, model asc, variant asc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	return rows, nil
}

// platformTenantPrices 平台托管租户：同步平台成本价与进件价，保留租户自定义的零售价。
func (s *Service) platformTenantPrices(ctx context.Context, tenantID, capability string) ([]PriceItem, error) {
	pTx := s.platform(ctx).Where("tenant_id = ?", "")
	if capability != "" {
		pTx = pTx.Where("capability = ?", capability)
	}
	var platforms []PriceItem
	if err := pTx.Order("capability asc, model asc, variant asc").Find(&platforms).Error; err != nil {
		return nil, core.Internal(err)
	}
	var tenantRows []PriceItem
	if err := s.platform(ctx).Where("tenant_id = ?", tenantID).Find(&tenantRows).Error; err != nil {
		return nil, core.Internal(err)
	}
	existing := make(map[string]*PriceItem, len(tenantRows))
	for i := range tenantRows {
		existing[priceKey(&tenantRows[i])] = &tenantRows[i]
	}
	now := nowUTC()
	out := make([]PriceItem, 0, len(platforms))
	for i := range platforms {
		p := &platforms[i]
		row, ok := existing[priceKey(p)]
		if !ok {
			copied := *p
			copied.ID = core.NewID()
			copied.TenantID = tenantID
			copied.RetailPrice = p.SuggestPrice
			copied.CreatedAt = now
			copied.UpdatedAt = now
			if err := s.platform(ctx).Create(&copied).Error; err != nil {
				return nil, core.Internal(err)
			}
			out = append(out, copied)
			continue
		}
		// 平台调价后同步成本价、进件价、建议零售价、单位、版本与状态，零售价保留租户设置。
		if row.CostPrice != p.CostPrice || row.InboundPrice != p.InboundPrice || row.SuggestPrice != p.SuggestPrice ||
			row.Unit != p.Unit || row.Version != p.Version || row.Status != p.Status {
			row.CostPrice = p.CostPrice
			row.InboundPrice = p.InboundPrice
			row.SuggestPrice = p.SuggestPrice
			row.Unit = p.Unit
			row.Version = p.Version
			row.Status = p.Status
			row.UpdatedAt = now
			if err := s.platform(ctx).Save(row).Error; err != nil {
				return nil, core.Internal(err)
			}
		}
		if row.RetailPrice < row.InboundPrice {
			row.RetailPrice = p.SuggestPrice
			row.UpdatedAt = now
			if err := s.platform(ctx).Save(row).Error; err != nil {
				return nil, core.Internal(err)
			}
		}
		out = append(out, *row)
	}
	return out, nil
}

func priceKey(row *PriceItem) string {
	return row.Capability + "|" + row.Model + "|" + row.Variant + "|" + row.Unit
}

// priceFieldsChanged 判断价格或计量口径是否变化；retail 表示 BYOK 价目（无进件价，比较零售价），
// 否则为平台价目（比较进件价与建议零售价）。
func priceFieldsChanged(row *PriceItem, in PriceInput, retail bool) bool {
	if row.Capability != in.Capability || row.Model != in.Model || row.Variant != in.Variant ||
		row.Unit != in.Unit || row.CostPrice != in.CostPrice {
		return true
	}
	if retail {
		return row.RetailPrice != in.RetailPrice
	}
	return row.InboundPrice != in.InboundPrice || row.SuggestPrice != in.SuggestPrice
}

// TenantSavePrice 保存当前租户价目：
//   - BYOK 可维护成本价与零售价；
//   - 平台托管仅允许调整零售价，成本价、进件价与建议零售价由平台维护。
func (s *Service) TenantSavePrice(ctx context.Context, id string, in PriceInput) (*PriceItem, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return nil, core.TenantRequired()
	}
	now := nowUTC()
	if tc.AIMode != tenant.AIModeBYOK {
		if id == "" {
			return nil, core.Forbidden("平台托管租户仅可调整零售价")
		}
		var row PriceItem
		if err := s.platform(ctx).Where("id = ? AND tenant_id = ?", id, tc.ID).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("价目不存在")
			}
			return nil, core.Internal(err)
		}
		if in.RetailPrice < 0 {
			return nil, core.BadRequest("价格不能为负")
		}
		if in.RetailPrice < row.InboundPrice {
			return nil, core.BadRequest("零售价不能低于进件价")
		}
		row.RetailPrice = in.RetailPrice
		row.UpdatedAt = now
		if err := s.platform(ctx).Save(&row).Error; err != nil {
			return nil, core.Internal(err)
		}
		return &row, nil
	}
	if err := normalisePriceInput(&in, false); err != nil {
		return nil, err
	}
	var row PriceItem
	if id != "" {
		if err := s.platform(ctx).Where("id = ? AND tenant_id = ?", id, tc.ID).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("价目不存在")
			}
			return nil, core.Internal(err)
		}
	}
	if row.ID == "" {
		var count int64
		if err := s.platform(ctx).Model(&PriceItem{}).Where("tenant_id = ? AND capability = ? AND model = ? AND variant = ? AND unit = ?", tc.ID, in.Capability, in.Model, in.Variant, in.Unit).Count(&count).Error; err != nil {
			return nil, core.Internal(err)
		}
		if count > 0 {
			return nil, core.Conflict("该能力、模型、规格与计费单位的价目已存在")
		}
		row = PriceItem{ID: core.NewID(), TenantID: tc.ID, Version: "v1", CreatedAt: now}
	} else if priceFieldsChanged(&row, in, true) {
		// 仅价格或计量口径变化才自增版本，单纯启停不改变历史用量快照。
		row.Version = nextVersion(row.Version)
	}
	row.TenantID = tc.ID
	row.Capability = in.Capability
	row.Model = in.Model
	row.Variant = in.Variant
	row.Unit = in.Unit
	row.CostPrice = in.CostPrice
	row.InboundPrice = in.InboundPrice
	row.RetailPrice = in.RetailPrice
	row.Status = in.Status
	row.UpdatedAt = now
	if err := s.platform(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &row, nil
}

func nextVersion(v string) string {
	var n int
	if _, err := fmt.Sscanf(strings.TrimPrefix(v, "v"), "%d", &n); err != nil {
		return "v2"
	}
	return fmt.Sprintf("v%d", n+1)
}

func defaultUnit(capability string) string {
	switch capability {
	case "chat", "embedding", "rerank":
		return "1K tokens"
	case "image":
		return "张"
	case "video", "digital_human", "realtime_digital_human":
		return "秒"
	case "audio":
		return "秒"
	case "tts":
		return "千字符"
	case "asr":
		return "分钟"
	case "music":
		return "首"
	default:
		return "次"
	}
}

// findPrice 优先使用模型管理中配置的组合价，其次回落到平台价目表。
func (s *Service) findPrice(ctx context.Context, tenantID string, in ai.MeterInput) (*PriceItem, error) {
	if item, ok := s.findModelPrice(ctx, tenantID, in); ok {
		return item, nil
	}
	return s.findTablePrice(ctx, in.Capability, in.Model, in.Variant, in.Unit)
}

// findModelPrice 读取厂商实例/目录中的模型价目，按参数组合匹配。
// 查找顺序：租户自有模型 > 平台实例模型 > 厂商目录模型。
func (s *Service) findModelPrice(ctx context.Context, tenantID string, in ai.MeterInput) (*PriceItem, bool) {
	provider := strings.TrimSpace(in.Provider)
	model := strings.TrimSpace(in.Model)
	if provider == "" || model == "" {
		return nil, false
	}
	params := make(map[string]string, len(in.Params)+3)
	for k, v := range in.Params {
		params[k] = v
	}
	if in.Variant != "" {
		params["variant"] = in.Variant
		// 常见参数别名，方便后台按业务含义配置组合。
		switch in.Capability {
		case "video":
			params["resolution"] = in.Variant
		case "digital_human", "realtime_digital_human":
			params["mode"] = in.Variant
		case "image":
			params["size"] = in.Variant
		case "tts":
			params["voice"] = in.Variant
		case "music":
			params["style"] = in.Variant
		}
	}
	if (in.Capability == "video" || in.Capability == "digital_human" || in.Capability == "realtime_digital_human") && in.Quantity > 0 {
		params["duration"] = strconv.FormatFloat(in.Quantity, 'f', -1, 64)
	}
	if in.Quantity > 0 {
		params["quantity"] = strconv.FormatFloat(in.Quantity, 'f', -1, 64)
	}
	var candidates [][]ai.ModelSpec
	if tenantID != "" {
		if models := s.providerModels(ctx, tenantID, provider); len(models) > 0 {
			candidates = append(candidates, models)
		}
	}
	if models := s.providerModels(ctx, ai.PlatformTenantID, provider); len(models) > 0 {
		candidates = append(candidates, models)
	}
	if models := s.catalogModels(ctx, provider); len(models) > 0 {
		candidates = append(candidates, models)
	}
	for _, models := range candidates {
		price, ok := ai.MatchModelPrice(models, in.Capability, model, params)
		if !ok {
			continue
		}
		unit := strings.TrimSpace(price.Unit)
		if unit == "" {
			unit = in.Unit
		}
		retail := price.RetailPrice
		inputPrices := copyInputPrices(price)
		if override, ok := s.tenantModelRetail(ctx, tenantID, provider, in.Capability, model, modelPriceVariant(price.Match)); ok {
			retail = override.RetailPrice
			applyInputRetail(inputPrices, decodeInputRetail(override.InputRetailJSON))
		}
		now := nowUTC()
		return &PriceItem{
			ID:         "model:" + provider + ":" + model,
			Capability: in.Capability, Model: model, Variant: in.Variant, Unit: unit,
			CostPrice: price.CostPrice, InboundPrice: price.InboundPrice,
			RetailPrice: retail, SuggestPrice: price.SuggestPrice,
			InputPrices: inputPrices,
			Version:     "model-v1", Status: PlanActive, CreatedAt: now, UpdatedAt: now,
		}, true
	}
	return nil, false
}

// copyInputPrices 提取价目中已配置的输入类型价格。
func copyInputPrices(price ai.ModelPrice) map[string]ai.PriceTier {
	out := make(map[string]ai.PriceTier, 4)
	if price.InputText != nil {
		out["text"] = *price.InputText
	}
	if price.InputImage != nil {
		out["image"] = *price.InputImage
	}
	if price.InputVideo != nil {
		out["video"] = *price.InputVideo
	}
	if price.InputAudio != nil {
		out["audio"] = *price.InputAudio
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// priceAmounts 计算全额成本/进件/零售/建议零售金额：
// 基础价按输出/生成量计（文本类按输出 token），输入价仅在配置了对应输入类型时按数量计入。
func priceAmounts(price *PriceItem, in ai.MeterInput, qty float64) (cost, inbound, retail, suggest float64) {
	outputQty := qty
	inputQty := make(map[string]float64, 4)
	if _, ok := price.InputPrices["text"]; ok && isTokenCapability(in.Capability) && in.TokensIn+in.TokensOut > 0 {
		outputQty = float64(in.TokensOut) / 1000
		inputQty["text"] = float64(in.TokensIn) / 1000
	}
	if _, ok := price.InputPrices["image"]; ok {
		inputQty["image"] = float64(in.InputImages)
	}
	if _, ok := price.InputPrices["video"]; ok {
		inputQty["video"] = in.InputVideoSeconds
	}
	if _, ok := price.InputPrices["audio"]; ok {
		inputQty["audio"] = in.InputAudioSeconds
	}
	cost = price.CostPrice * outputQty
	inbound = price.InboundPrice * outputQty
	// 零售价未配置时回落建议零售价，避免金额展示为 0。
	baseRetail := price.RetailPrice
	if baseRetail <= 0 {
		baseRetail = price.SuggestPrice
	}
	retail = baseRetail * outputQty
	suggest = price.SuggestPrice * outputQty
	for typ, tier := range price.InputPrices {
		q := inputQty[typ]
		if q <= 0 {
			continue
		}
		tierRetail := tier.RetailPrice
		if tierRetail <= 0 {
			tierRetail = tier.SuggestPrice
		}
		cost += tier.CostPrice * q
		inbound += tier.InboundPrice * q
		retail += tierRetail * q
		suggest += tier.SuggestPrice * q
	}
	return cost, inbound, retail, suggest
}

func isTokenCapability(capability string) bool {
	switch capability {
	case ai.CapChat, ai.CapEmbedding, ai.CapRerank:
		return true
	}
	return false
}

// providerModels 读取厂商实例的模型 JSON；tenantID 为空表示平台实例。
func (s *Service) providerModels(ctx context.Context, tenantID, providerKey string) []ai.ModelSpec {
	var row struct {
		ModelsJSON string `gorm:"column:models_json"`
	}
	err := s.platform(ctx).Table("ai_provider").
		Select("COALESCE(models_json, '') AS models_json").
		Where("tenant_id = ? AND provider_key = ?", tenantID, providerKey).
		Limit(1).Scan(&row).Error
	if err != nil || strings.TrimSpace(row.ModelsJSON) == "" {
		return nil
	}
	var models []ai.ModelSpec
	if json.Unmarshal([]byte(row.ModelsJSON), &models) != nil {
		return nil
	}
	return models
}

// catalogModels 读取厂商目录中的模型 JSON。
func (s *Service) catalogModels(ctx context.Context, providerKey string) []ai.ModelSpec {
	var row struct {
		SpecsJSON string `gorm:"column:specs_json"`
	}
	err := s.platform(ctx).Table("ai_provider_catalog").
		Select("COALESCE(specs_json, '') AS specs_json").
		Where("provider_key = ?", providerKey).
		Limit(1).Scan(&row).Error
	if err != nil || strings.TrimSpace(row.SpecsJSON) == "" {
		return nil
	}
	var meta struct {
		Models []ai.ModelSpec `json:"models"`
	}
	if json.Unmarshal([]byte(row.SpecsJSON), &meta) != nil {
		return nil
	}
	return meta.Models
}

// findTablePrice 查询平台价目表，匹配优先级：
// 模型精确+规格精确 > 模型精确+默认规格 > 模型通配+规格精确 > 模型通配+默认规格。
func (s *Service) findTablePrice(ctx context.Context, capability, model, variant, unit string) (*PriceItem, error) {
	model = strings.TrimSpace(model)
	variant = strings.TrimSpace(variant)
	tx := s.platform(ctx).Where("tenant_id = ? AND capability = ? AND status = ?", "", capability, PlanActive)
	if unit != "" {
		tx = tx.Where("unit = ?", unit)
	}
	var rows []PriceItem
	if err := tx.Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	bestScore := 0
	var best *PriceItem
	var defaultVariant *PriceItem
	for i := range rows {
		row := &rows[i]
		modelScore := 0
		switch {
		case model != "" && row.Model == model:
			modelScore = 2
		case row.Model == "":
			modelScore = 1
		default:
			continue
		}
		variantScore := 0
		switch {
		case variant != "" && row.Variant == variant:
			variantScore = 2
		case row.Variant == "":
			variantScore = 1
		default:
			continue
		}
		if score := modelScore*10 + variantScore; score > bestScore {
			bestScore = score
			best = row
		}
		if defaultVariant == nil && row.Variant == "" {
			defaultVariant = row
		}
	}
	if best != nil {
		return best, nil
	}
	if defaultVariant != nil {
		return defaultVariant, nil
	}
	if len(rows) > 0 {
		return &rows[0], nil
	}
	return nil, nil
}

// ---------- 租户钱包与订阅 ----------

// ensureTenant 确保租户钱包与订阅存在；无订阅时自动挂默认免费套餐。
func (s *Service) ensureTenant(ctx context.Context) (*Wallet, *Subscription, error) {
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return nil, nil, err
	}
	db := s.conn(ctx)
	now := nowUTC()

	var wallet Wallet
	err = db.Where("tenant_id = ?", tenantID).First(&wallet).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		wallet = Wallet{TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), Currency: "CNY", CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&wallet).Error; err != nil {
			return nil, nil, core.Internal(err)
		}
	} else if err != nil {
		return nil, nil, core.Internal(err)
	}

	var sub Subscription
	err = db.Order("created_at desc").First(&sub).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		var free Plan
		if e := s.platform(ctx).Where("code = ?", "free").First(&free).Error; e == nil {
			expire := now.AddDate(0, 0, 365)
			sub = Subscription{
				TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), PlanCode: free.Code, PlanName: free.Name,
				Status: SubActive, StartedAt: now, ExpireAt: &expire, QuotaJSON: free.QuotaJSON,
				CreatedAt: now, UpdatedAt: now,
			}
			if err := db.Create(&sub).Error; err != nil {
				return nil, nil, core.Internal(err)
			}
		} else if !errors.Is(e, gorm.ErrRecordNotFound) {
			return nil, nil, core.Internal(e)
		}
	} else if err != nil {
		return nil, nil, core.Internal(err)
	}
	return &wallet, &sub, nil
}

func (sub *Subscription) active() bool {
	if sub == nil || sub.Status != SubActive {
		return false
	}
	return sub.ExpireAt == nil || sub.ExpireAt.After(nowUTC())
}

// quotaUsed 统计本自然月各能力已使用的套餐额度（含未结算的预扣占用）。
func (s *Service) quotaUsed(ctx context.Context, capability string) float64 {
	start := time.Date(nowUTC().Year(), nowUTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	var used float64
	if err := s.conn(ctx).Model(&Usage{}).
		Where("capability = ? AND status IN ? AND created_at >= ?", capability, []string{UsageCharged, UsageHeld}, start).
		Select("COALESCE(SUM(quota_used), 0)").Scan(&used).Error; err != nil {
		return 0
	}
	return used
}

func (s *Service) remainingQuota(ctx context.Context, sub *Subscription, capability string) float64 {
	if !sub.active() {
		return 0
	}
	limit := decodeQuota(sub.QuotaJSON)[capability]
	if limit <= 0 {
		return 0
	}
	remaining := limit - s.quotaUsed(ctx, capability)
	if remaining < 0 {
		return 0
	}
	return remaining
}

// heldUsage 查询请求对应的有效预扣记录。预扣只在任务成功或失败后释放，不设超时。
func (s *Service) heldUsage(ctx context.Context, requestID string) *Usage {
	if strings.TrimSpace(requestID) == "" {
		return nil
	}
	var row Usage
	err := s.conn(ctx).Where("request_id = ? AND status = ?", requestID, UsageHeld).
		Order("created_at desc").First(&row).Error
	if err != nil {
		return nil
	}
	return &row
}

// ReleaseHold 释放请求的预扣占用（幂等）；已结算的预扣不受影响。
func (s *Service) ReleaseHold(ctx context.Context, requestID string) error {
	if hold := s.heldUsage(ctx, requestID); hold != nil {
		return s.conn(ctx).Model(&Usage{}).Where("id = ? AND status = ?", hold.ID, UsageHeld).
			Update("status", UsageExpired).Error
	}
	return nil
}

// heldSnapshot 未结算预扣的占用快照，用于计算可用额度与可用余额。
type heldSnapshot struct {
	quota   map[string]float64
	inbound float64
}

// heldSums 汇总当前有效预扣占用；excludeID 用于结算时排除自身。
func (s *Service) heldSums(ctx context.Context, excludeID string) heldSnapshot {
	snap := heldSnapshot{quota: map[string]float64{}}
	q := s.conn(ctx).Where("status = ?", UsageHeld)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	var rows []Usage
	if err := q.Find(&rows).Error; err != nil {
		return snap
	}
	for _, row := range rows {
		snap.quota[row.Capability] += row.QuotaUsed
		snap.inbound += row.InboundAmount
	}
	return snap
}

// heldClientCharge 汇总指定 C 端用户当前有效预扣占用的钱包金额。
func (s *Service) heldClientCharge(ctx context.Context, userID, excludeID string) float64 {
	q := s.conn(ctx).Model(&Usage{}).
		Where("status = ? AND user_type = ? AND user_id = ?", UsageHeld, "end_user", userID)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	var total float64
	_ = q.Select("COALESCE(SUM(client_charge), 0)").Scan(&total).Error
	return total
}

// holdUsage 按预估用量创建预扣记录，占用额度与钱包余额，防止并发超额提交。
// 预估金额只用于占用，不产生实际扣费；成功后由 Settle 转正，失败/超时释放。
func (s *Service) holdUsage(ctx context.Context, cfg *tenant.Tenant, in ai.MeterInput, byok bool) error {
	qty := in.Quantity
	if qty <= 0 {
		return nil
	}
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return err
	}
	// 同一请求重复预检时保持幂等。
	if s.heldUsage(ctx, in.RequestID) != nil {
		return nil
	}
	price, err := s.findPrice(ctx, tenantID, in)
	if err != nil {
		return err
	}
	if price == nil {
		return nil
	}
	now := nowUTC()
	row := Usage{
		TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), RequestID: in.RequestID,
		Capability: in.Capability, Scene: in.Scene, Provider: in.Provider, Model: in.Model,
		UserType: in.UserType, UserID: in.UserID, Quantity: qty, Unit: in.Unit,
		TokensIn: in.TokensIn, TokensOut: in.TokensOut, Source: SourcePlatform,
		PriceItemID: price.ID, PriceVersion: price.Version,
		UnitCost: price.CostPrice, UnitInbound: price.InboundPrice,
		Status: UsageHeld, CreatedAt: now,
	}
	unitRetail := price.RetailPrice
	if unitRetail <= 0 {
		unitRetail = price.SuggestPrice
	}
	row.UnitRetail = unitRetail
	fullCost, fullInbound, fullRetail, _ := priceAmounts(price, in, qty)
	row.CostAmount = round4(fullCost)
	if !byok {
		row.Source = SourcePlatform
		_, sub, err := s.ensureTenant(ctx)
		if err != nil {
			return err
		}
		cover := math.Min(qty, s.remainingQuota(ctx, sub, in.Capability))
		charged := qty - cover
		factor := 0.0
		if qty > 0 {
			factor = charged / qty
		}
		row.QuotaUsed = cover
		row.InboundAmount = round4(fullInbound * factor)
		// 零售金额按零售价全额记录，套餐额度覆盖的部分同样是本次调用的零售价值。
		row.RetailAmount = round4(fullRetail)
		wallet, _, err := s.ensureTenant(ctx)
		if err != nil {
			return err
		}
		held := s.heldSums(ctx, "")
		if row.InboundAmount > 0 && wallet.Balance-held.inbound < row.InboundAmount {
			if err := s.quotaError(ctx, cfg, "服务额度暂不足，请稍后重试"); err != nil {
				return err
			}
		}
	} else {
		row.Source = SourceBYOK
	}
	// C 端独立计费：按会员额度优先、钱包补差占用。
	if price != nil && cfg.ClientBillingMode == ClientModeIndependent &&
		in.UserType == "end_user" && strings.TrimSpace(in.UserID) != "" {
		_, _, fullClient, fullSuggest := priceAmounts(price, in, qty)
		clientBase := fullSuggest
		if fullClient > 0 {
			clientBase = fullClient
		}
		sub := s.clientActiveSubscription(ctx, in.UserID)
		quota := math.Min(qty, s.clientRemainingQuota(ctx, sub, in.UserID, in.Capability))
		remain := qty - quota
		amount := 0.0
		if remain > 0 && qty > 0 {
			amount = round4(clientBase * remain / qty)
		}
		if amount > 0 {
			wallet, err := s.ensureClientWallet(ctx, "end_user", in.UserID)
			if err != nil {
				return err
			}
			if wallet.Balance-s.heldClientCharge(ctx, in.UserID, "") < amount {
				if !cfg.ClientFallbackShared {
					return core.AIQuota("余额不足，请充值后重试")
				}
				amount = 0
			}
		}
		row.ClientQuotaUsed = quota
		row.ClientCharge = amount
	}
	res := s.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	if res.Error != nil {
		return res.Error
	}
	// 并发重复预检命中唯一约束时视为幂等成功，由先写入的预扣占用额度。
	return nil
}

// Authorize 请求前额度预检：校验通过后创建预扣占用，真正扣费仍在成功后结算。
func (s *Service) Authorize(ctx context.Context, in ai.MeterInput) error {
	cfg, err := s.tenantCfg(ctx)
	if err != nil {
		return err
	}
	if err := s.authorizeClient(ctx, cfg, in); err != nil {
		return err
	}
	// BYOK：租户自备厂商密钥，平台不计费，C 端额度校验通过后直接放行。
	if cfg.AIMode == tenant.AIModeBYOK {
		return s.holdUsage(ctx, cfg, in, true)
	}
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return err
	}
	wallet, sub, err := s.ensureTenant(ctx)
	if err != nil {
		return err
	}
	if in.Quantity > 0 {
		remaining := s.remainingQuota(ctx, sub, in.Capability)
		if remaining >= in.Quantity {
			return s.holdUsage(ctx, cfg, in, false)
		}
		held := s.heldSums(ctx, "")
		available := wallet.Balance - held.inbound
		// 平台托管：套餐额度不足的部分按进件价从钱包扣，提交前先算出所需金额，
		// 余额不足直接拦截并提示，避免生成完成后结算失败、白跑一次任务。
		need := in.Quantity - remaining
		if need < 0 {
			need = 0
		}
		inbound := 0.0
		if price, perr := s.findPrice(ctx, tenantID, in); perr == nil && price != nil {
			_, inbound, _, _ = priceAmounts(price, in, need)
			inbound = round4(inbound)
		}
		if inbound > 0 {
			if available < inbound {
				if err := s.quotaError(ctx, cfg, "服务额度暂不足，请稍后重试"); err != nil {
					return err
				}
			}
			return s.holdUsage(ctx, cfg, in, false)
		}
		if available > 0 {
			return s.holdUsage(ctx, cfg, in, false)
		}
		return s.quotaError(ctx, cfg, "额度不足，请充值或升级套餐后重试")
	}
	if s.remainingQuota(ctx, sub, in.Capability) > 0 || wallet.Balance > 0 {
		return nil
	}
	return s.quotaError(ctx, cfg, "额度不足，请充值或升级套餐后重试")
}

// authorizeClient C 端额度预检：会员额度或钱包余额不足且不允许回落时拦截。
func (s *Service) authorizeClient(ctx context.Context, cfg *tenant.Tenant, in ai.MeterInput) error {
	if in.UserType != "end_user" || strings.TrimSpace(in.UserID) == "" {
		return nil
	}
	if cfg.ClientBillingMode != ClientModeIndependent {
		return nil
	}
	if s.clientAuthorize(ctx, in.UserID, in.Capability, in.Quantity) {
		return nil
	}
	if !cfg.ClientFallbackShared {
		return core.AIQuota("会员额度或余额不足，请购买会员或充值后重试")
	}
	return nil
}

// settleClientUsage 计算 C 端用户本次应扣的会员额度与钱包金额并校验余额，不落库。
// hold 为本次请求的预扣记录：预扣已计入额度消耗，需补回自身后再计算可用额度。
func (s *Service) settleClientUsage(ctx context.Context, cfg *tenant.Tenant, in ai.MeterInput, qty float64, price *PriceItem, hold *Usage) (float64, float64, error) {
	if price == nil || cfg.ClientBillingMode != ClientModeIndependent ||
		in.UserType != "end_user" || strings.TrimSpace(in.UserID) == "" {
		return 0, 0, nil
	}
	_, _, fullRetail, fullSuggest := priceAmounts(price, in, qty)
	clientBase := fullSuggest
	if fullRetail > 0 {
		clientBase = fullRetail
	}
	sub := s.clientActiveSubscription(ctx, in.UserID)
	remaining := s.clientRemainingQuota(ctx, sub, in.UserID, in.Capability)
	if hold != nil {
		remaining += hold.ClientQuotaUsed
	}
	quota := math.Min(qty, math.Max(0, remaining))
	remain := qty - quota
	if remain <= 0 {
		return quota, 0, nil
	}
	amount := 0.0
	if qty > 0 {
		amount = round4(clientBase * remain / qty)
	}
	wallet, err := s.ensureClientWallet(ctx, "end_user", in.UserID)
	if err != nil {
		return 0, 0, err
	}
	excludeID := ""
	if hold != nil {
		excludeID = hold.ID
	}
	if wallet.Balance-s.heldClientCharge(ctx, in.UserID, excludeID) >= amount {
		return quota, amount, nil
	}
	if !cfg.ClientFallbackShared {
		return 0, 0, core.AIQuota("服务额度暂不足，请稍后重试")
	}
	// 余额不足且允许回落时，剩余部分不向 C 端收费，由租户自行承担。
	return quota, 0, nil
}

// recordUsageOnly 记录用量快照；BYOK 模式不产生平台结算，但 C 端钱包扣费仍然生效。
func (s *Service) recordUsageOnly(ctx context.Context, tenantID string, in ai.MeterInput, qty float64, price *PriceItem, clientQuota, clientCharge float64, hold *Usage) (*ai.MeterResult, error) {
	now := nowUTC()
	row := Usage{
		TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), RequestID: in.RequestID,
		Capability: in.Capability, Scene: in.Scene, Provider: in.Provider, Model: in.Model,
		UserType: in.UserType, UserID: in.UserID, Quantity: qty, Unit: in.Unit,
		TokensIn: in.TokensIn, TokensOut: in.TokensOut, Source: SourceBYOK,
		ClientQuotaUsed: clientQuota, ClientCharge: clientCharge,
		Status: UsageCharged, CreatedAt: now,
	}
	result := &ai.MeterResult{}
	if price != nil {
		fullCost, _, fullRetail, _ := priceAmounts(price, in, qty)
		unitRetail := price.RetailPrice
		if unitRetail <= 0 {
			unitRetail = price.SuggestPrice
		}
		row.PriceItemID = price.ID
		row.PriceVersion = price.Version
		row.UnitCost = price.CostPrice
		row.UnitInbound = price.InboundPrice
		row.UnitRetail = unitRetail
		row.CostAmount = round4(fullCost)
		row.RetailAmount = round4(fullRetail)
		result.PriceItemID = price.ID
		result.PriceVersion = price.Version
		result.UnitCost = price.CostPrice
		result.UnitInbound = price.InboundPrice
		result.UnitRetail = unitRetail
		result.CostAmount = row.CostAmount
		result.RetailAmount = row.RetailAmount
	}
	already := false
	err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if hold != nil {
			row.ID = hold.ID
			row.CreatedAt = hold.CreatedAt
			res := tx.Model(&Usage{}).Where("id = ? AND status = ?", hold.ID, UsageHeld).
				Select("*").Omit("id", "tenant_id").Updates(&row)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				already = true
				return nil
			}
		} else {
			res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				already = true
				return nil
			}
		}
		if clientCharge > 0 {
			if err := s.clientChargeTx(tx, in.UserType, in.UserID, tenantID, in.Capability, in.RequestID, clientCharge, usageRemark(in), now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if already {
		if existing := s.usageByRequest(ctx, in.RequestID, in.Capability); existing != nil {
			return meterResultOf(existing), nil
		}
	}
	return result, nil
}

// usageByRequest 查询同一租户同一能力同一请求号的已落库用量，用于重复结算幂等返回。
func (s *Service) usageByRequest(ctx context.Context, requestID, capability string) *Usage {
	if strings.TrimSpace(requestID) == "" {
		return nil
	}
	var row Usage
	err := s.conn(ctx).Where("request_id = ? AND capability = ?", requestID, capability).
		Order("created_at desc").First(&row).Error
	if err != nil {
		return nil
	}
	return &row
}

// meterResultOf 从已落库用量还原结算结果。
func meterResultOf(row *Usage) *ai.MeterResult {
	return &ai.MeterResult{
		PriceItemID: row.PriceItemID, PriceVersion: row.PriceVersion,
		UnitCost: row.UnitCost, UnitInbound: row.UnitInbound, UnitRetail: row.UnitRetail,
		CostAmount: row.CostAmount, InboundAmount: row.InboundAmount,
		RetailAmount: row.RetailAmount, QuotaUsed: row.QuotaUsed,
	}
}

// Settle 结算：BYOK 不参与平台结算，但仍按零售价扣减 C 端会员额度与钱包；
// 其余场景维持租户套餐额度→租户钱包的原逻辑，并写双账本。
func (s *Service) Settle(ctx context.Context, in ai.MeterInput) (*ai.MeterResult, error) {
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return nil, err
	}
	cfg, err := s.tenantCfg(ctx)
	if err != nil {
		return nil, err
	}
	hold := s.heldUsage(ctx, in.RequestID)
	qty := in.Quantity
	if qty < 0 {
		qty = 0
	}
	price, err := s.findPrice(ctx, tenantID, in)
	if err != nil {
		return nil, err
	}
	if cfg.AIMode == tenant.AIModeBYOK {
		// BYOK 不向平台结算，但 C 端用户仍按租户零售价扣费。
		clientQuota, clientCharge, err := s.settleClientUsage(ctx, cfg, in, qty, price, hold)
		if err != nil {
			return nil, err
		}
		return s.recordUsageOnly(ctx, tenantID, in, qty, price, clientQuota, clientCharge, hold)
	}
	if price == nil {
		// 未配置价目时仅记录用量，不影响主链路；同时释放预扣占用。
		if hold != nil {
			_ = s.conn(ctx).Model(&Usage{}).Where("id = ? AND status = ?", hold.ID, UsageHeld).
				Update("status", UsageExpired).Error
		}
		return &ai.MeterResult{}, nil
	}
	fullCost, fullInbound, fullRetail, _ := priceAmounts(price, in, qty)
	unitRetail := price.RetailPrice
	if unitRetail <= 0 {
		unitRetail = price.SuggestPrice
	}
	// C 端独立计费只决定租户向 C 端用户的收费方式（按零售价，未设置回落建议零售价）；
	// 平台模式下租户自身仍按套餐额度与进件价向平台结算全部用量。
	clientQuota, clientCharge, err := s.settleClientUsage(ctx, cfg, in, qty, price, hold)
	if err != nil {
		return nil, err
	}
	wallet, sub, err := s.ensureTenant(ctx)
	if err != nil {
		return nil, err
	}
	// 预扣已占用额度，结算时补回自身再计算可用额度。
	remaining := s.remainingQuota(ctx, sub, in.Capability)
	excludeID := ""
	if hold != nil {
		remaining += hold.QuotaUsed
		excludeID = hold.ID
	}
	cover := math.Min(qty, math.Max(0, remaining))
	charged := qty - cover
	chargedFactor := 0.0
	if qty > 0 {
		chargedFactor = charged / qty
	}
	cost := round4(fullCost)
	inbound := round4(fullInbound * chargedFactor)
	// 零售金额按零售价全额记录，与价目报价口径保持一致。
	retail := round4(fullRetail)
	now := nowUTC()
	allowOverdraft := false
	// 可用余额需扣除其他在途预扣。
	if inbound > 0 {
		held := s.heldSums(ctx, excludeID)
		if wallet.Balance-held.inbound < inbound {
			if err := s.quotaError(ctx, cfg, "服务额度暂不足，请稍后重试"); err != nil {
				return nil, err
			}
			allowOverdraft = true
		}
	}
	result := &ai.MeterResult{
		PriceItemID: price.ID, PriceVersion: price.Version,
		UnitCost: price.CostPrice, UnitInbound: price.InboundPrice, UnitRetail: unitRetail,
		CostAmount: cost, InboundAmount: inbound, RetailAmount: retail, QuotaUsed: cover,
	}
	row := Usage{
		TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), RequestID: in.RequestID,
		Capability: in.Capability, Scene: in.Scene, Provider: in.Provider, Model: in.Model,
		UserType: in.UserType, UserID: in.UserID, Quantity: qty, Unit: in.Unit,
		QuotaUsed: cover, TokensIn: in.TokensIn, TokensOut: in.TokensOut, Source: SourcePlatform,
		ClientQuotaUsed: clientQuota, ClientCharge: clientCharge,
		PriceItemID: price.ID, PriceVersion: price.Version,
		UnitCost: price.CostPrice, UnitInbound: price.InboundPrice, UnitRetail: unitRetail,
		CostAmount: cost, InboundAmount: inbound, RetailAmount: retail,
		Status: UsageCharged, CreatedAt: now,
	}
	already := false
	err = s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		// 先取得状态变更权，再执行资金变动；并发重复结算只有一个事务能成功转正。
		if hold != nil {
			row.ID = hold.ID
			row.CreatedAt = hold.CreatedAt
			res := tx.Model(&Usage{}).Where("id = ? AND status = ?", hold.ID, UsageHeld).
				Select("*").Omit("id", "tenant_id").Updates(&row)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				already = true
				return nil
			}
		} else {
			res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				already = true
				return nil
			}
		}
		if clientCharge > 0 {
			if err := s.clientChargeTx(tx, in.UserType, in.UserID, tenantID, in.Capability, in.RequestID, clientCharge, usageRemark(in), now); err != nil {
				return err
			}
		}
		balanceAfter := wallet.Balance
		if inbound > 0 {
			q := tx.Model(&Wallet{}).Where("id = ?", wallet.ID)
			if !allowOverdraft {
				q = q.Where("balance >= ?", inbound)
			}
			res := q.Updates(map[string]any{
				"balance":     gorm.Expr("balance - ?", inbound),
				"total_spend": gorm.Expr("total_spend + ?", inbound),
				"updated_at":  now,
			})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return core.AIQuota("服务额度暂不足，请稍后重试")
			}
			var fresh Wallet
			if err := tx.Where("id = ?", wallet.ID).First(&fresh).Error; err != nil {
				return err
			}
			balanceAfter = fresh.Balance
			if err := tx.Create(&Ledger{
				TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), AccountScope: ScopeTenant, Type: LedgerConsume,
				Amount: -inbound, BalanceAfter: balanceAfter, Capability: in.Capability,
				RefType: "usage", RefID: row.RequestID, Remark: usageRemark(in), CreatedAt: now,
			}).Error; err != nil {
				return err
			}
			if err := tx.Create(&Ledger{
				TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), AccountScope: ScopePlatform, Type: LedgerConsume,
				Amount: inbound, Capability: in.Capability, RefType: "usage", RefID: row.RequestID,
				Remark: usageRemark(in), CreatedAt: now,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if already {
		if existing := s.usageByRequest(ctx, in.RequestID, in.Capability); existing != nil {
			return meterResultOf(existing), nil
		}
	}
	return result, nil
}

// Refund 退回已结算的用量金额（幂等）；BYOK 无扣费仅标记状态。
// 尚未结算的预扣直接释放占用，不做金额退回。
func (s *Service) Refund(ctx context.Context, requestID string) error {
	if requestID == "" {
		return nil
	}
	if hold := s.heldUsage(ctx, requestID); hold != nil {
		return s.conn(ctx).Model(&Usage{}).Where("id = ? AND status = ?", hold.ID, UsageHeld).
			Update("status", UsageExpired).Error
	}
	var row Usage
	err := s.conn(ctx).Where("request_id = ? AND status = ?", requestID, UsageCharged).Order("created_at desc").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return core.Internal(err)
	}
	now := nowUTC()
	if row.Source == SourceBYOK {
		// BYOK 无平台结算，仅需退回 C 端钱包已扣金额（若有）。
		return s.conn(ctx).Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&Usage{}).Where("id = ? AND status = ?", row.ID, UsageCharged).
				Updates(map[string]any{"status": UsageRefunded})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return nil
			}
			if row.ClientCharge > 0 {
				return s.clientRefundTx(tx, row, now)
			}
			return nil
		})
	}
	return s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		// 先取得退款状态变更权，避免并发重复退款重复加款。
		res := tx.Model(&Usage{}).Where("id = ? AND status = ?", row.ID, UsageCharged).
			Updates(map[string]any{"status": UsageRefunded})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		if row.ClientCharge > 0 {
			if err := s.clientRefundTx(tx, row, now); err != nil {
				return err
			}
		}
		balanceAfter := 0.0
		if row.InboundAmount > 0 {
			res := tx.Model(&Wallet{}).Where("tenant_id = ?", row.TenantID).Updates(map[string]any{
				"balance":     gorm.Expr("balance + ?", row.InboundAmount),
				"total_spend": gorm.Expr("total_spend - ?", row.InboundAmount),
				"updated_at":  now,
			})
			if res.Error != nil {
				return res.Error
			}
			var fresh Wallet
			if err := tx.Where("tenant_id = ?", row.TenantID).First(&fresh).Error; err == nil {
				balanceAfter = fresh.Balance
			}
			if err := tx.Create(&Ledger{
				TenantBase: database.TenantBase{TenantID: row.TenantID}, ID: core.NewID(), AccountScope: ScopeTenant, Type: LedgerRefund,
				Amount: row.InboundAmount, BalanceAfter: balanceAfter, Capability: row.Capability,
				RefType: "usage", RefID: row.RequestID, Remark: capabilityLabel(row.Capability) + "失败退回", CreatedAt: now,
			}).Error; err != nil {
				return err
			}
			if err := tx.Create(&Ledger{
				TenantBase: database.TenantBase{TenantID: row.TenantID}, ID: core.NewID(), AccountScope: ScopePlatform, Type: LedgerRefund,
				Amount: -row.InboundAmount, Capability: row.Capability, RefType: "usage",
				RefID: row.RequestID, Remark: "任务失败冲回", CreatedAt: now,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ---------- 租户端视图 ----------

// QuotaItem 单能力额度。
type QuotaItem struct {
	Capability string  `json:"capability"`
	Unit       string  `json:"unit"`
	Limit      float64 `json:"limit"`
	Used       float64 `json:"used"`
	Remaining  float64 `json:"remaining"`
}

// UsageStats 用量统计。
type UsageStats struct {
	Requests      int64            `json:"requests"`
	Quantity      float64          `json:"quantity"`
	CostAmount    float64          `json:"costAmount"`
	InboundAmount float64          `json:"inboundAmount"`
	RetailAmount  float64          `json:"retailAmount"`
	ByCapability  []CapabilityCost `json:"byCapability"`
}

// CapabilityCost 按能力的用量拆分。
type CapabilityCost struct {
	Capability    string  `json:"capability"`
	Requests      int64   `json:"requests"`
	Quantity      float64 `json:"quantity"`
	InboundAmount float64 `json:"inboundAmount"`
	RetailAmount  float64 `json:"retailAmount"`
}

// SubscriptionView 租户订阅视图。
type SubscriptionView struct {
	Subscription
	Active    bool        `json:"active"`
	Quota     []QuotaItem `json:"quota"`
	PlanPrice float64     `json:"planPrice"`
}

// BillingSummary 租户计费总览。
type BillingSummary struct {
	Wallet       Wallet            `json:"wallet"`
	Subscription *SubscriptionView `json:"subscription"`
	Month        UsageStats        `json:"month"`
}

// Summary 当前租户计费总览。
func (s *Service) Summary(ctx context.Context) (*BillingSummary, error) {
	wallet, sub, err := s.ensureTenant(ctx)
	if err != nil {
		return nil, err
	}
	view := &BillingSummary{Wallet: *wallet}
	if sub != nil && sub.ID != "" {
		sv := &SubscriptionView{Subscription: *sub, Active: sub.active()}
		limits := decodeQuota(sub.QuotaJSON)
		for cap, limit := range limits {
			used := s.quotaUsed(ctx, cap)
			remaining := limit - used
			if remaining < 0 {
				remaining = 0
			}
			sv.Quota = append(sv.Quota, QuotaItem{Capability: cap, Unit: defaultUnit(cap), Limit: limit, Used: used, Remaining: remaining})
		}
		if len(sv.Quota) == 0 {
			sv.Quota = []QuotaItem{}
		}
		var plan Plan
		if err := s.platform(ctx).Where("code = ?", sub.PlanCode).First(&plan).Error; err == nil {
			sv.PlanPrice = plan.Price
		}
		view.Subscription = sv
	}
	stats, err := s.usageValueStats(ctx, s.conn(ctx), "", "")
	if err != nil {
		return nil, err
	}
	view.Month = *stats
	return view, nil
}

// DailyUsage 每日用量趋势。
type DailyUsage struct {
	Date         string  `json:"date"`
	Requests     int64   `json:"requests"`
	Quantity     float64 `json:"quantity"`
	RetailAmount float64 `json:"retailAmount"`
	TokensIn     int64   `json:"tokensIn"`
	TokensOut    int64   `json:"tokensOut"`
}

// Trend 最近 N 天（含今天）的用量趋势，缺失日期补零。
func (s *Service) Trend(ctx context.Context, days int) ([]DailyUsage, error) {
	return s.trendFor(ctx, s.conn(ctx), days)
}

// PlatformTrend 全平台最近 N 天的 AI 调用与收入趋势。
func (s *Service) PlatformTrend(ctx context.Context, days int) ([]DailyUsage, error) {
	return s.trendFor(ctx, s.platform(ctx), days)
}

func (s *Service) trendFor(ctx context.Context, db *gorm.DB, days int) ([]DailyUsage, error) {
	if days <= 0 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	today := nowUTC().Truncate(24 * time.Hour)
	start := today.AddDate(0, 0, -(days - 1))
	var rows []Usage
	if err := db.WithContext(ctx).
		Select("created_at", "quantity", "retail_amount", "tokens_in", "tokens_out").
		Where("status = ? AND created_at >= ?", UsageCharged, start).
		Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	index := make(map[string]int, days)
	out := make([]DailyUsage, days)
	for i := 0; i < days; i++ {
		date := start.AddDate(0, 0, i).Format("2006-01-02")
		out[i] = DailyUsage{Date: date}
		index[date] = i
	}
	for _, row := range rows {
		idx, ok := index[row.CreatedAt.UTC().Format("2006-01-02")]
		if !ok {
			continue
		}
		item := &out[idx]
		item.Requests++
		item.Quantity += row.Quantity
		item.RetailAmount += row.RetailAmount
		item.TokensIn += int64(row.TokensIn)
		item.TokensOut += int64(row.TokensOut)
	}
	for i := range out {
		out[i].Quantity = round4(out[i].Quantity)
		out[i].RetailAmount = round4(out[i].RetailAmount)
	}
	return out, nil
}

// WalletView 钱包视图，租户钱包与 C 端钱包共用。
type WalletView struct {
	ID            string  `json:"id"`
	Balance       float64 `json:"balance"`
	TotalRecharge float64 `json:"totalRecharge"`
	TotalSpend    float64 `json:"totalSpend"`
	Currency      string  `json:"currency"`
}

// ClientSummary 客户端额度与用量中心数据。
type ClientSummary struct {
	Mode         string               `json:"mode"`
	Subscription *SubscriptionSummary `json:"subscription"`
	Wallet       *WalletView          `json:"wallet"`
	Month        UsageStats           `json:"month"`
	Recent       []Usage              `json:"recent"`
}

// ClientSummary 当前登录 C 端用户的会员、钱包、本月用量与最近调用记录。
func (s *Service) ClientSummary(ctx context.Context, userType, userID string) (*ClientSummary, error) {
	if userType == "" {
		userType = "end_user"
	}
	cfg, err := s.tenantCfg(ctx)
	if err != nil {
		return nil, err
	}
	out := &ClientSummary{Mode: cfg.ClientBillingMode, Recent: []Usage{}}
	if cfg.ClientBillingMode == ClientModeIndependent {
		out.Subscription = s.clientSubscriptionSummary(ctx, s.clientActiveSubscription(ctx, userID), userID)
		wallet, err := s.ensureClientWallet(ctx, userType, userID)
		if err != nil {
			return nil, err
		}
		out.Wallet = &WalletView{ID: wallet.ID, Balance: wallet.Balance, TotalRecharge: wallet.TotalRecharge, TotalSpend: wallet.TotalSpend, Currency: wallet.Currency}
	} else {
		wallet, sub, err := s.ensureTenant(ctx)
		if err != nil {
			return nil, err
		}
		out.Wallet = &WalletView{ID: wallet.ID, Balance: wallet.Balance, TotalRecharge: wallet.TotalRecharge, TotalSpend: wallet.TotalSpend, Currency: wallet.Currency}
		if sub != nil && sub.ID != "" && sub.active() {
			sv := &SubscriptionSummary{
				ID: sub.ID, PlanCode: sub.PlanCode, PlanName: sub.PlanName, Status: sub.Status,
				Active: true, StartedAt: sub.StartedAt, ExpireAt: sub.ExpireAt, Quota: []QuotaItem{},
			}
			for cap, limit := range decodeQuota(sub.QuotaJSON) {
				used := s.quotaUsed(ctx, cap)
				remaining := limit - used
				if remaining < 0 {
					remaining = 0
				}
				sv.Quota = append(sv.Quota, QuotaItem{Capability: cap, Unit: defaultUnit(cap), Limit: limit, Used: used, Remaining: remaining})
			}
			sort.Slice(sv.Quota, func(i, j int) bool { return sv.Quota[i].Capability < sv.Quota[j].Capability })
			var plan Plan
			if err := s.platform(ctx).Where("code = ?", sub.PlanCode).First(&plan).Error; err == nil {
				sv.PlanPrice = plan.Price
			}
			out.Subscription = sv
		}
	}
	stats, err := s.usageStats(ctx, s.conn(ctx), nil, userType, userID)
	if err != nil {
		return nil, err
	}
	out.Month = *stats
	if strings.TrimSpace(userID) != "" {
		var recent []Usage
		if err := s.conn(ctx).Where("user_type = ? AND user_id = ?", userType, userID).
			Order("created_at desc").Limit(8).Find(&recent).Error; err != nil {
			return nil, core.Internal(err)
		}
		if recent != nil {
			out.Recent = recent
		}
	}
	return out, nil
}

func (s *Service) usageStats(ctx context.Context, base *gorm.DB, tenantIDs []string, userType, userID string) (*UsageStats, error) {
	start := time.Date(nowUTC().Year(), nowUTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	tx := base.WithContext(ctx).Model(&Usage{}).Where("status = ? AND created_at >= ?", UsageCharged, start)
	if len(tenantIDs) > 0 {
		tx = tx.Where("tenant_id IN ?", tenantIDs)
	}
	if userID != "" {
		tx = tx.Where("user_type = ? AND user_id = ?", userType, userID)
	}
	var total UsageStats
	type agg struct {
		Capability    string
		Requests      int64
		Quantity      float64
		CostAmount    float64
		InboundAmount float64
		RetailAmount  float64
	}
	var rows []agg
	if err := tx.Select("capability, COUNT(*) as requests, COALESCE(SUM(quantity),0) as quantity, COALESCE(SUM(cost_amount),0) as cost_amount, COALESCE(SUM(inbound_amount),0) as inbound_amount, COALESCE(SUM(retail_amount),0) as retail_amount").
		Group("capability").Scan(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	for _, row := range rows {
		total.Requests += row.Requests
		total.Quantity += row.Quantity
		total.CostAmount += row.CostAmount
		total.InboundAmount += row.InboundAmount
		total.RetailAmount += row.RetailAmount
		total.ByCapability = append(total.ByCapability, CapabilityCost{
			Capability: row.Capability, Requests: row.Requests, Quantity: round4(row.Quantity),
			InboundAmount: round4(row.InboundAmount), RetailAmount: round4(row.RetailAmount),
		})
	}
	if total.ByCapability == nil {
		total.ByCapability = []CapabilityCost{}
	}
	total.Quantity = round4(total.Quantity)
	total.CostAmount = round4(total.CostAmount)
	total.InboundAmount = round4(total.InboundAmount)
	total.RetailAmount = round4(total.RetailAmount)
	return &total, nil
}

// usageValueStats 统计本月用量；金额按价目快照 × 用量折算，套餐额度抵扣的用量也计入。
// 仅用于租户用量报表展示，平台收入核算仍使用 usageStats 的实际扣费口径。
func (s *Service) usageValueStats(ctx context.Context, base *gorm.DB, userType, userID string) (*UsageStats, error) {
	start := time.Date(nowUTC().Year(), nowUTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	tx := base.WithContext(ctx).Model(&Usage{}).Where("status = ? AND created_at >= ?", UsageCharged, start)
	if userID != "" {
		tx = tx.Where("user_type = ? AND user_id = ?", userType, userID)
	}
	var total UsageStats
	type agg struct {
		Capability    string
		Requests      int64
		Quantity      float64
		CostAmount    float64
		InboundAmount float64
		RetailAmount  float64
	}
	var rows []agg
	if err := tx.Select("capability, COUNT(*) as requests, COALESCE(SUM(quantity),0) as quantity, COALESCE(SUM(cost_amount),0) as cost_amount, COALESCE(SUM(unit_inbound * quantity),0) as inbound_amount, COALESCE(SUM(unit_retail * quantity),0) as retail_amount").
		Group("capability").Scan(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	for _, row := range rows {
		total.Requests += row.Requests
		total.Quantity += row.Quantity
		total.CostAmount += row.CostAmount
		total.InboundAmount += row.InboundAmount
		total.RetailAmount += row.RetailAmount
		total.ByCapability = append(total.ByCapability, CapabilityCost{
			Capability: row.Capability, Requests: row.Requests, Quantity: round4(row.Quantity),
			InboundAmount: round4(row.InboundAmount), RetailAmount: round4(row.RetailAmount),
		})
	}
	if total.ByCapability == nil {
		total.ByCapability = []CapabilityCost{}
	}
	total.Quantity = round4(total.Quantity)
	total.CostAmount = round4(total.CostAmount)
	total.InboundAmount = round4(total.InboundAmount)
	total.RetailAmount = round4(total.RetailAmount)
	return &total, nil
}

// ---------- 流水与订单 ----------

// LedgerQuery 流水查询。
type LedgerQuery struct {
	core.PageQuery
	Type  string
	Scope string
}

// ListLedger 租户流水。
func (s *Service) ListLedger(ctx context.Context, q LedgerQuery) ([]Ledger, int64, error) {
	tx := s.conn(ctx).Model(&Ledger{})
	if q.Type != "" {
		tx = tx.Where("type = ?", q.Type)
	}
	if q.Scope != "" {
		tx = tx.Where("account_scope = ?", q.Scope)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []Ledger
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	return rows, total, nil
}

// normalizeOrderChannel 校验支付渠道；充值订单不允许余额支付。
func normalizeOrderChannel(channel string, allowWallet bool) (string, error) {
	switch strings.TrimSpace(channel) {
	case "":
		return OrderChannelManual, nil
	case OrderChannelAlipay, OrderChannelWechat, OrderChannelManual:
		return strings.TrimSpace(channel), nil
	case OrderChannelWallet:
		if allowWallet {
			return OrderChannelWallet, nil
		}
		return "", core.BadRequest("充值订单不支持余额支付")
	default:
		return "", core.BadRequest("不支持的支付方式")
	}
}

// CreateRecharge 租户发起充值订单（待平台确认到账）。
func (s *Service) CreateRecharge(ctx context.Context, amount float64, remark, channel string) (*Order, error) {
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return nil, err
	}
	if amount <= 0 {
		return nil, core.BadRequest("充值金额必须大于 0")
	}
	if amount > 1000000 {
		return nil, core.BadRequest("单笔充值金额过大")
	}
	payChannel, err := normalizeOrderChannel(channel, false)
	if err != nil {
		return nil, err
	}
	now := nowUTC()
	order := Order{
		TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), OrderNo: orderNo("R"),
		Kind: OrderKindRecharge, Amount: round4(amount), Status: OrderPending,
		Channel: payChannel, Remark: remark, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.conn(ctx).Create(&order).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &order, nil
}

// Subscribe 租户下单订阅/升级套餐；免费套餐直接生效，余额支付立即扣款生效。
func (s *Service) Subscribe(ctx context.Context, planCode, channel string) (*Order, error) {
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return nil, err
	}
	payChannel, err := normalizeOrderChannel(channel, true)
	if err != nil {
		return nil, err
	}
	var plan Plan
	if err := s.platform(ctx).Where("code = ? AND status = ?", strings.TrimSpace(planCode), PlanActive).First(&plan).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("套餐不存在或已下架")
		}
		return nil, core.Internal(err)
	}
	now := nowUTC()
	if plan.Price <= 0 {
		if err := s.activatePlan(ctx, tenantID, plan, now); err != nil {
			return nil, err
		}
		return &Order{
			TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), OrderNo: orderNo("S"), Kind: OrderKindSubscription,
			PlanCode: plan.Code, Amount: 0, Status: OrderPaid, Channel: OrderChannelFree,
			PaidAt: &now, CreatedAt: now, UpdatedAt: now,
		}, nil
	}
	order := Order{
		TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), OrderNo: orderNo("S"),
		Kind: OrderKindSubscription, PlanCode: plan.Code, Amount: plan.Price,
		Status: OrderPending, Channel: payChannel, Remark: "套餐订阅：" + plan.Name,
		CreatedAt: now, UpdatedAt: now,
	}
	if payChannel != OrderChannelWallet {
		if err := s.conn(ctx).Create(&order).Error; err != nil {
			return nil, core.Internal(err)
		}
		return &order, nil
	}
	// 余额支付：订单、扣款、流水、订阅激活在同一事务内完成，失败整体回滚。
	order.Status = OrderPaid
	order.PaidAt = &now
	err = s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&order).Error; err != nil {
			return err
		}
		if err := s.debitWalletTx(tx, tenantID, order.Amount, "order", order.ID, "套餐订阅："+plan.Name, now); err != nil {
			return err
		}
		if err := s.activatePlanTx(tx, tenantID, plan, now); err != nil {
			return err
		}
		return tx.Create(&Ledger{
			TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), AccountScope: ScopePlatform, Type: LedgerSubscription,
			Amount: order.Amount, RefType: "order", RefID: order.ID, Remark: "套餐订阅收入：" + plan.Name, CreatedAt: now,
		}).Error
	})
	if err != nil {
		return nil, txError(err)
	}
	return &order, nil
}

func (s *Service) activatePlan(ctx context.Context, tenantID string, plan Plan, now time.Time) error {
	return s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		return s.activatePlanTx(tx, tenantID, plan, now)
	})
}

func (s *Service) activatePlanTx(tx *gorm.DB, tenantID string, plan Plan, now time.Time) error {
	expire := now.AddDate(0, 0, plan.PeriodDays)
	if err := tx.Model(&Subscription{}).Where("tenant_id = ? AND status = ?", tenantID, SubActive).
		Updates(map[string]any{"status": SubExpired, "updated_at": now}).Error; err != nil {
		return err
	}
	return tx.Create(&Subscription{
		TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), PlanCode: plan.Code, PlanName: plan.Name,
		Status: SubActive, StartedAt: now, ExpireAt: &expire, QuotaJSON: plan.QuotaJSON,
		CreatedAt: now, UpdatedAt: now,
	}).Error
}

// txError 保留业务错误类型，其余数据库错误统一转为内部错误。
func txError(err error) error {
	if err == nil {
		return nil
	}
	var appErr *core.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return core.Internal(err)
}

// ensureWalletTx 在事务内取得或创建租户钱包。
func ensureWalletTx(tx *gorm.DB, tenantID string, now time.Time) (*Wallet, error) {
	var wallet Wallet
	err := tx.Where("tenant_id = ?", tenantID).First(&wallet).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		wallet = Wallet{TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), Currency: "CNY", CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&wallet).Error; err != nil {
			return nil, err
		}
		return &wallet, nil
	}
	if err != nil {
		return nil, err
	}
	return &wallet, nil
}

// debitWalletTx 在事务内扣减租户钱包并写入租户侧消费流水。
func (s *Service) debitWalletTx(tx *gorm.DB, tenantID string, amount float64, refType, refID, remark string, now time.Time) error {
	if amount <= 0 {
		return nil
	}
	wallet, err := ensureWalletTx(tx, tenantID, now)
	if err != nil {
		return err
	}
	res := tx.Model(&Wallet{}).Where("id = ? AND balance >= ?", wallet.ID, amount).Updates(map[string]any{
		"balance":     gorm.Expr("balance - ?", amount),
		"total_spend": gorm.Expr("total_spend + ?", amount),
		"updated_at":  now,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return core.BadRequest("钱包余额不足，请先充值")
	}
	var fresh Wallet
	if err := tx.Where("id = ?", wallet.ID).First(&fresh).Error; err != nil {
		return err
	}
	return tx.Create(&Ledger{
		TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(),
		AccountScope: ScopeTenant, Type: LedgerConsume,
		Amount: -amount, BalanceAfter: fresh.Balance, RefType: refType, RefID: refID,
		Remark: remark, CreatedAt: now,
	}).Error
}

// PayOrder 平台确认订单到账。
func (s *Service) PayOrder(ctx context.Context, id string) (*Order, error) {
	return s.PayOrderWithRemark(ctx, id, "")
}

// PayOrderWithRemark 平台确认订单到账并留存到账依据。
func (s *Service) PayOrderWithRemark(ctx context.Context, id, remark string) (*Order, error) {
	var order Order
	if err := s.platform(ctx).Where("id = ?", id).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("订单不存在")
		}
		return nil, core.Internal(err)
	}
	if order.Status != OrderPending {
		return nil, core.Conflict("订单状态不允许确认")
	}
	tc, err := s.tenantContext(ctx, order.TenantID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(remark) == "" {
		remark = "平台人工确认到账"
	}
	if err := s.confirmOrder(core.WithTenant(ctx, tc), &order, nowUTC(), remark); err != nil {
		return nil, err
	}
	return &order, nil
}

// ConfirmOrder 租户管理员补单：确认本租户待支付订单已到账并完成入账/开通套餐，必须填写到账依据。
func (s *Service) ConfirmOrder(ctx context.Context, id, remark string) (*Order, error) {
	remark = strings.TrimSpace(remark)
	if remark == "" {
		return nil, core.BadRequest("请填写到账依据（如银行流水号或转账回单号）")
	}
	var order Order
	if err := s.conn(ctx).Where("id = ?", id).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("订单不存在")
		}
		return nil, core.Internal(err)
	}
	if order.Status != OrderPending {
		return nil, core.Conflict("仅待支付订单可以补单")
	}
	tc, err := s.tenantContext(ctx, order.TenantID)
	if err != nil {
		return nil, err
	}
	if err := s.confirmOrder(core.WithTenant(ctx, tc), &order, nowUTC(), remark); err != nil {
		return nil, err
	}
	return &order, nil
}

// OrderDetail 租户查询单笔订单，用于支付后轮询到账结果；待支付时主动查单兜底。
func (s *Service) OrderDetail(ctx context.Context, id string) (*Order, error) {
	var order Order
	if err := s.conn(ctx).Where("id = ?", id).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("订单不存在")
		}
		return nil, core.Internal(err)
	}
	if order.Status == OrderPending {
		s.syncOrderPayment(ctx, &order)
		if err := s.conn(ctx).Where("id = ?", id).First(&order).Error; err != nil {
			return nil, core.Internal(err)
		}
	}
	return &order, nil
}

// tenantContext 按租户 ID 构造数据源上下文，供支付回调定位独立库。
func (s *Service) tenantContext(ctx context.Context, tenantID string) (*core.TenantContext, error) {
	var row tenant.Tenant
	if err := s.platform(ctx).Where("id = ?", tenantID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("租户不存在")
		}
		return nil, core.Internal(err)
	}
	tc := &core.TenantContext{
		ID: row.ID, Code: row.Code, Name: row.Name, Mode: row.IsolationMode, AIMode: row.AIMode, DBKey: row.SchemaName,
	}
	if row.IsolationMode == tenant.ModeDatabase && row.DBDSNEnc != "" && s.cipher != nil {
		if dsn, err := s.cipher.Decrypt(row.DBDSNEnc); err == nil {
			tc.DSN = dsn
		}
	}
	return tc, nil
}

// confirmOrder 将待支付订单标记为已支付并完成入账/开通套餐，ctx 需带租户上下文。
// 订单状态变更、钱包、账本与权益发放共用租户库的同一事务，重复确认只入账一次。
func (s *Service) confirmOrder(ctx context.Context, order *Order, now time.Time, remark string) error {
	var plan *Plan
	if order.Kind == OrderKindSubscription {
		var row Plan
		if err := s.platform(ctx).Where("code = ?", order.PlanCode).First(&row).Error; err != nil {
			return core.NotFound("套餐不存在")
		}
		plan = &row
	}
	updates := map[string]any{
		"status": OrderPaid, "paid_at": now, "updated_at": now,
	}
	if strings.TrimSpace(remark) != "" {
		updates["remark"] = remark
	}
	err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Order{}).Where("id = ? AND status = ?", order.ID, OrderPending).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var cur Order
			if err := tx.Where("id = ?", order.ID).First(&cur).Error; err != nil {
				return err
			}
			if cur.Status == OrderPaid {
				// 并发通知/人工确认撞车：已入账，按幂等成功返回。
				order.Status, order.PaidAt, order.UpdatedAt = cur.Status, cur.PaidAt, cur.UpdatedAt
				return nil
			}
			return core.Conflict("订单状态不允许确认")
		}
		switch order.Kind {
		case OrderKindRecharge:
			wallet, err := ensureWalletTx(tx, order.TenantID, now)
			if err != nil {
				return err
			}
			if err := tx.Model(&Wallet{}).Where("id = ?", wallet.ID).Updates(map[string]any{
				"balance":        gorm.Expr("balance + ?", order.Amount),
				"total_recharge": gorm.Expr("total_recharge + ?", order.Amount),
				"updated_at":     now,
			}).Error; err != nil {
				return err
			}
			var fresh Wallet
			if err := tx.Where("id = ?", wallet.ID).First(&fresh).Error; err != nil {
				return err
			}
			if err := tx.Create(&Ledger{
				TenantBase: database.TenantBase{TenantID: order.TenantID}, ID: core.NewID(), AccountScope: ScopeTenant, Type: LedgerRecharge,
				Amount: order.Amount, BalanceAfter: fresh.Balance, RefType: "order", RefID: order.ID,
				Remark: "充值到账", CreatedAt: now,
			}).Error; err != nil {
				return err
			}
			return tx.Create(&Ledger{
				TenantBase: database.TenantBase{TenantID: order.TenantID}, ID: core.NewID(), AccountScope: ScopePlatform, Type: LedgerRecharge,
				Amount: order.Amount, RefType: "order", RefID: order.ID, Remark: "充值收入", CreatedAt: now,
			}).Error
		case OrderKindSubscription:
			if plan == nil {
				return core.NotFound("套餐不存在")
			}
			if err := s.activatePlanTx(tx, order.TenantID, *plan, now); err != nil {
				return err
			}
			if order.Amount > 0 {
				return tx.Create(&Ledger{
					TenantBase: database.TenantBase{TenantID: order.TenantID}, ID: core.NewID(), AccountScope: ScopePlatform, Type: LedgerSubscription,
					Amount: order.Amount, RefType: "order", RefID: order.ID, Remark: "套餐订阅收入：" + plan.Name, CreatedAt: now,
				}).Error
			}
			return nil
		default:
			return core.BadRequest("订单类型不支持")
		}
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("订单不存在")
		}
		return txError(err)
	}
	if order.Status != OrderPaid {
		order.Status = OrderPaid
		order.PaidAt = &now
		order.UpdatedAt = now
	}
	if strings.TrimSpace(remark) != "" {
		order.Remark = remark
	}
	return nil
}

// CancelOrder 取消待支付订单。
func (s *Service) CancelOrder(ctx context.Context, id string) error {
	res := s.platform(ctx).Model(&Order{}).Where("id = ? AND status = ?", id, OrderPending).
		Updates(map[string]any{"status": OrderCanceled, "updated_at": nowUTC()})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.Conflict("订单不存在或状态不允许取消")
	}
	return nil
}

// CancelOwnOrder 租户取消自己的待支付订单。
func (s *Service) CancelOwnOrder(ctx context.Context, id string) error {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return core.TenantRequired()
	}
	res := s.conn(ctx).Model(&Order{}).Where("id = ? AND status = ?", id, OrderPending).
		Updates(map[string]any{"status": OrderCanceled, "updated_at": nowUTC()})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.Conflict("订单不存在或状态不允许取消")
	}
	return nil
}

// OrderQuery 订单查询。
type OrderQuery struct {
	core.PageQuery
	Status   string
	Kind     string
	TenantID string
}

// OrderView 订单视图，平台侧附带租户名称。
type OrderView struct {
	Order
	TenantName string `json:"tenantName"`
}

// ListOrders 平台订单列表。
func (s *Service) ListOrders(ctx context.Context, q OrderQuery) ([]OrderView, int64, error) {
	tx := s.platform(ctx).Model(&Order{})
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.Kind != "" {
		tx = tx.Where("kind = ?", q.Kind)
	}
	if q.TenantID != "" {
		tx = tx.Where("tenant_id = ?", q.TenantID)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []Order
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	names := s.tenantNames(ctx)
	out := make([]OrderView, 0, len(rows))
	for _, row := range rows {
		out = append(out, OrderView{Order: row, TenantName: names[row.TenantID]})
	}
	return out, total, nil
}

// ListOwnOrders 租户订单列表。
func (s *Service) ListOwnOrders(ctx context.Context, q OrderQuery) ([]Order, int64, error) {
	tx := s.conn(ctx).Model(&Order{})
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.Kind != "" {
		tx = tx.Where("kind = ?", q.Kind)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []Order
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	return rows, total, nil
}

func (s *Service) tenantNames(ctx context.Context) map[string]string {
	var rows []tenant.Tenant
	out := map[string]string{}
	if err := s.platform(ctx).Find(&rows).Error; err != nil {
		return out
	}
	for _, row := range rows {
		out[row.ID] = row.Name
	}
	return out
}

// UsageQuery 用量查询。
type UsageQuery struct {
	core.PageQuery
	Capability string
	TenantID   string
}

// UsageView 用量视图。
type UsageView struct {
	Usage
	TenantName string `json:"tenantName"`
}

// ListUsage 平台用量明细（跨租户）。
func (s *Service) ListUsage(ctx context.Context, q UsageQuery) ([]UsageView, int64, error) {
	tx := s.platform(ctx).Model(&Usage{})
	if q.Capability != "" {
		tx = tx.Where("capability = ?", q.Capability)
	}
	if q.TenantID != "" {
		tx = tx.Where("tenant_id = ?", q.TenantID)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []Usage
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	names := s.tenantNames(ctx)
	out := make([]UsageView, 0, len(rows))
	for _, row := range rows {
		out = append(out, UsageView{Usage: row, TenantName: names[row.TenantID]})
	}
	return out, total, nil
}

// ListOwnUsage 租户用量明细。
func (s *Service) ListOwnUsage(ctx context.Context, q UsageQuery) ([]Usage, int64, error) {
	tx := s.conn(ctx).Model(&Usage{})
	if q.Capability != "" {
		tx = tx.Where("capability = ?", q.Capability)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []Usage
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	// 报表展示：额度抵扣与钱包消耗分开呈现，进件/零售金额按价目快照 × 用量折算。
	for i := range rows {
		if rows[i].Quantity <= 0 {
			continue
		}
		rows[i].WalletAmount = rows[i].InboundAmount
		walletQty := rows[i].Quantity - rows[i].QuotaUsed
		if walletQty < 0 {
			walletQty = 0
		}
		rows[i].WalletQuantity = round4(walletQty)
		if rows[i].Source == SourceBYOK {
			rows[i].WalletAmount = 0
			rows[i].WalletQuantity = 0
		}
		rows[i].InboundAmount = round4(rows[i].UnitInbound * rows[i].Quantity)
		rows[i].RetailAmount = round4(rows[i].UnitRetail * rows[i].Quantity)
	}
	return rows, total, nil
}

// ListMyUsage 当前 C 端用户的用量明细。
func (s *Service) ListMyUsage(ctx context.Context, q UsageQuery, userType, userID string) ([]Usage, int64, error) {
	tx := s.conn(ctx).Model(&Usage{}).Where("user_type = ? AND user_id = ?", userType, userID)
	if q.Capability != "" {
		tx = tx.Where("capability = ?", q.Capability)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []Usage
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	return rows, total, nil
}

// ---------- 平台看板 ----------

// TenantBillingSnapshot 批量读取平台托管站点的当前套餐与钱包余额，供站点列表展示。
// 共享库站点一次性批量查询；独立库站点按各自连接读取。
func (s *Service) TenantBillingSnapshot(ctx context.Context, targets []tenant.BillingTarget) (map[string]tenant.BillingSnapshot, error) {
	out := make(map[string]tenant.BillingSnapshot, len(targets))
	if len(targets) == 0 {
		return out, nil
	}
	sharedIDs := make([]string, 0, len(targets))
	for _, target := range targets {
		if target.Mode == "" || target.Mode == "shared" {
			sharedIDs = append(sharedIDs, target.ID)
			continue
		}
		s.tenantBillingInto(ctx, out, target)
	}
	if len(sharedIDs) == 0 {
		return out, nil
	}
	var subs []Subscription
	if err := s.platform(ctx).
		Where("tenant_id IN ? AND status = ?", sharedIDs, SubActive).
		Order("started_at desc").Find(&subs).Error; err != nil {
		return nil, core.Internal(err)
	}
	for _, sub := range subs {
		if _, ok := out[sub.TenantID]; ok {
			continue
		}
		out[sub.TenantID] = tenant.BillingSnapshot{PlanName: s.subscriptionPlanName(ctx, sub)}
	}
	var wallets []Wallet
	if err := s.platform(ctx).Where("tenant_id IN ?", sharedIDs).Find(&wallets).Error; err != nil {
		return nil, core.Internal(err)
	}
	for _, wallet := range wallets {
		snapshot := out[wallet.TenantID]
		balance := round4(wallet.Balance)
		snapshot.Balance = &balance
		out[wallet.TenantID] = snapshot
	}
	return out, nil
}

// tenantBillingInto 读取独立库站点的套餐与余额，失败时跳过该站点。
func (s *Service) tenantBillingInto(ctx context.Context, out map[string]tenant.BillingSnapshot, target tenant.BillingTarget) {
	tc := &core.TenantContext{ID: target.ID, Mode: target.Mode, DBKey: target.SchemaName, DSN: target.DSN}
	db := database.Scoped(core.WithTenant(ctx, tc), s.db)
	if db.Error != nil {
		return
	}
	var sub Subscription
	if err := db.Where("status = ?", SubActive).Order("started_at desc").First(&sub).Error; err == nil {
		out[target.ID] = tenant.BillingSnapshot{PlanName: s.subscriptionPlanName(ctx, sub)}
	}
	var wallet Wallet
	if err := db.First(&wallet).Error; err == nil {
		snapshot := out[target.ID]
		balance := round4(wallet.Balance)
		snapshot.Balance = &balance
		out[target.ID] = snapshot
	}
}

// subscriptionPlanName 读取订阅套餐名称，历史订阅缺失名称时回查套餐。
func (s *Service) subscriptionPlanName(ctx context.Context, sub Subscription) string {
	if sub.PlanName != "" || sub.PlanCode == "" {
		return sub.PlanName
	}
	var plan Plan
	if err := s.platform(ctx).Where("code = ?", sub.PlanCode).First(&plan).Error; err == nil {
		return plan.Name
	}
	return ""
}

// TenantUsageRow 平台看板租户用量行。
type TenantUsageRow struct {
	TenantID   string  `json:"tenantId"`
	TenantName string  `json:"tenantName"`
	Requests   int64   `json:"requests"`
	Inbound    float64 `json:"inbound"`
	Retail     float64 `json:"retail"`
}

// Overview 平台经营看板。
type Overview struct {
	TenantCount         int64      `json:"tenantCount"`
	ActiveSubscriptions int64      `json:"activeSubscriptions"`
	WalletBalance       float64    `json:"walletBalance"`
	Month               UsageStats `json:"month"`
	MonthRecharge       float64    `json:"monthRecharge"`
	// MonthSubscription 本月套餐订阅收入，用于计入平台毛利。
	MonthSubscription float64          `json:"monthSubscription"`
	PendingOrders     int64            `json:"pendingOrders"`
	PaidOrders        int64            `json:"paidOrders"`
	TopTenants        []TenantUsageRow `json:"topTenants"`
	// 平台毛利 = 进件额 + 订阅收入 - 成本额。
	PlatformMargin float64 `json:"platformMargin"`
}

// OverviewData 平台经营看板数据。
func (s *Service) OverviewData(ctx context.Context) (*Overview, error) {
	db := s.platform(ctx)
	now := nowUTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	out := &Overview{}
	_ = db.Model(&tenant.Tenant{}).Where("status = ?", "active").Count(&out.TenantCount).Error
	_ = db.Model(&Subscription{}).Where("status = ?", SubActive).Count(&out.ActiveSubscriptions).Error
	_ = db.Model(&Wallet{}).Select("COALESCE(SUM(balance),0)").Scan(&out.WalletBalance).Error
	out.WalletBalance = round4(out.WalletBalance)
	_ = db.Model(&Order{}).Where("status = ?", OrderPending).Count(&out.PendingOrders).Error
	_ = db.Model(&Order{}).Where("status = ?", OrderPaid).Count(&out.PaidOrders).Error
	_ = db.Model(&Ledger{}).Where("account_scope = ? AND type = ? AND created_at >= ?", ScopePlatform, LedgerRecharge, start).
		Select("COALESCE(SUM(amount),0)").Scan(&out.MonthRecharge).Error
	out.MonthRecharge = round4(out.MonthRecharge)
	// 套餐额度内用量的成本由订阅收入覆盖，因此平台毛利需计入本月订阅收入。
	_ = db.Model(&Ledger{}).Where("account_scope = ? AND type = ? AND created_at >= ?", ScopePlatform, LedgerSubscription, start).
		Select("COALESCE(SUM(amount),0)").Scan(&out.MonthSubscription).Error
	out.MonthSubscription = round4(out.MonthSubscription)

	stats, err := s.usageStats(ctx, s.platform(ctx), nil, "", "")
	if err != nil {
		return nil, err
	}
	out.Month = *stats
	out.PlatformMargin = round4(stats.InboundAmount + out.MonthSubscription - stats.CostAmount)

	type agg struct {
		TenantID string
		Requests int64
		Inbound  float64
		Retail   float64
	}
	var rows []agg
	if err := s.platform(ctx).Model(&Usage{}).
		Where("status = ? AND created_at >= ?", UsageCharged, start).
		Select("tenant_id, COUNT(*) as requests, COALESCE(SUM(inbound_amount),0) as inbound, COALESCE(SUM(retail_amount),0) as retail").
		Group("tenant_id").Order("inbound desc").Limit(8).Scan(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	names := s.tenantNames(ctx)
	out.TopTenants = make([]TenantUsageRow, 0, len(rows))
	for _, row := range rows {
		out.TopTenants = append(out.TopTenants, TenantUsageRow{
			TenantID: row.TenantID, TenantName: names[row.TenantID],
			Requests: row.Requests, Inbound: round4(row.Inbound), Retail: round4(row.Retail),
		})
	}
	return out, nil
}

// ---------- 默认数据 ----------

// seed 幂等写入默认价目、套餐，并补齐存量租户钱包与订阅。
func (s *Service) seed(ctx context.Context) error {
	now := nowUTC()
	prices := []PriceItem{
		{Capability: "chat", Unit: "1K tokens", CostPrice: 0.002, InboundPrice: 0.004, SuggestPrice: 0.01},
		{Capability: "image", Unit: "张", CostPrice: 0.05, InboundPrice: 0.1, SuggestPrice: 0.3},
		{Capability: "video", Unit: "秒", CostPrice: 0.1, InboundPrice: 0.2, SuggestPrice: 0.6},
		{Capability: "audio", Unit: "秒", CostPrice: 0.02, InboundPrice: 0.04, SuggestPrice: 0.1},
		{Capability: "tts", Unit: "千字符", CostPrice: 0.01, InboundPrice: 0.02, SuggestPrice: 0.05},
		{Capability: "asr", Unit: "分钟", CostPrice: 0.006, InboundPrice: 0.012, SuggestPrice: 0.03},
		{Capability: "embedding", Unit: "1K tokens", CostPrice: 0.0002, InboundPrice: 0.0004, SuggestPrice: 0.001},
		{Capability: "rerank", Unit: "1K tokens", CostPrice: 0.0002, InboundPrice: 0.0004, SuggestPrice: 0.001},
		{Capability: "music", Unit: "首", CostPrice: 0.2, InboundPrice: 0.4, SuggestPrice: 1},
	}
	for _, item := range prices {
		var count int64
		if err := s.platform(ctx).Model(&PriceItem{}).
			Where("tenant_id = ? AND capability = ? AND model = ? AND variant = ? AND unit = ?", "", item.Capability, "", "", item.Unit).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		item.ID = core.NewID()
		item.Model = ""
		item.Version = "v1"
		item.Status = PlanActive
		item.CreatedAt = now
		item.UpdatedAt = now
		if err := s.platform(ctx).Create(&item).Error; err != nil {
			return err
		}
	}

	type planSeed struct {
		Plan
		quota    map[string]float64
		features []string
	}
	plans := []planSeed{
		{
			Plan:  Plan{Code: "free", Name: "体验版", Description: "适合个人体验与功能试用", Price: 0, PeriodDays: 365, Sort: 1},
			quota: map[string]float64{"chat": 100, "image": 10},
			features: []string{
				"每月 10 万 tokens 对话额度", "每月 10 张图片生成", "社区支持",
			},
		},
		{
			Plan:  Plan{Code: "starter", Name: "基础版", Description: "适合小型站点与个人创作者", Price: 99, PeriodDays: 30, Sort: 2},
			quota: map[string]float64{"chat": 5000, "image": 300, "tts": 200},
			features: []string{
				"每月 500 万 tokens 对话额度", "每月 300 张图片", "20 万字符语音合成", "工单支持",
			},
		},
		{
			Plan:  Plan{Code: "pro", Name: "专业版", Description: "适合成长型团队与商业站点", Price: 499, PeriodDays: 30, Sort: 3},
			quota: map[string]float64{"chat": 50000, "image": 2000, "video": 3600, "tts": 2000},
			features: []string{
				"每月 5000 万 tokens 对话额度", "每月 2000 张图片", "1 小时视频生成", "专属客服",
			},
		},
		{
			Plan:  Plan{Code: "enterprise", Name: "企业版", Description: "适合大规模商用与私有化部署", Price: 1999, PeriodDays: 30, Sort: 4},
			quota: map[string]float64{"chat": 500000, "image": 20000, "video": 36000, "tts": 20000},
			features: []string{
				"千万级 tokens 对话额度", "企业专属模型路由", "SLA 保障与专属顾问", "私有化部署支持",
			},
		},
	}
	for _, seed := range plans {
		var count int64
		if err := s.platform(ctx).Model(&Plan{}).Where("code = ?", seed.Code).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		quotaJSON, _ := json.Marshal(seed.quota)
		featuresJSON, _ := json.Marshal(seed.features)
		row := seed.Plan
		row.ID = core.NewID()
		row.QuotaJSON = string(quotaJSON)
		row.FeaturesJSON = string(featuresJSON)
		row.Status = PlanActive
		row.CreatedAt = now
		row.UpdatedAt = now
		if err := s.platform(ctx).Create(&row).Error; err != nil {
			return err
		}
	}

	// 存量租户补齐钱包与订阅（计费表目前随共享库部署，跳过独立库租户）。
	var tenants []tenant.Tenant
	if err := s.platform(ctx).Where("status = ? AND isolation_mode = ?", "active", "shared").Find(&tenants).Error; err != nil {
		return err
	}
	for _, t := range tenants {
		if t.Code == "demo" {
			tctx := core.WithTenant(ctx, &core.TenantContext{ID: t.ID, Code: t.Code, Name: t.Name, Mode: t.IsolationMode, AIMode: t.AIMode})
			if err := s.ensureClientPlanSeeds(tctx, t.ID); err != nil {
				return err
			}
		}
		var count int64
		if err := s.platform(ctx).Model(&Wallet{}).Where("tenant_id = ?", t.ID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			wallet := Wallet{TenantBase: database.TenantBase{TenantID: t.ID}, ID: core.NewID(), Currency: "CNY", CreatedAt: now, UpdatedAt: now}
			if t.Code == "demo" {
				wallet.Balance = 200
				wallet.TotalRecharge = 200
			}
			if err := s.platform(ctx).Create(&wallet).Error; err != nil {
				return err
			}
			if wallet.Balance > 0 {
				_ = s.platform(ctx).Create(&Ledger{
					TenantBase: database.TenantBase{TenantID: t.ID}, ID: core.NewID(), AccountScope: ScopeTenant, Type: LedgerRecharge,
					Amount: wallet.Balance, BalanceAfter: wallet.Balance, Remark: "演示初始余额", CreatedAt: now,
				}).Error
			}
		}
		if err := s.platform(ctx).Model(&Subscription{}).Where("tenant_id = ?", t.ID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		planCode := "free"
		if t.Code == "demo" {
			planCode = "starter"
		}
		var plan Plan
		if err := s.platform(ctx).Where("code = ?", planCode).First(&plan).Error; err != nil {
			continue
		}
		expire := now.AddDate(0, 0, plan.PeriodDays)
		if planCode == "starter" {
			expire = now.AddDate(0, 0, 365)
		}
		if err := s.platform(ctx).Create(&Subscription{
			TenantBase: database.TenantBase{TenantID: t.ID}, ID: core.NewID(), PlanCode: plan.Code, PlanName: plan.Name,
			Status: SubActive, StartedAt: now, ExpireAt: &expire, QuotaJSON: plan.QuotaJSON,
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

// ---------- 应用购买（外部订单）支付能力 ----------

// WalletRefund 余额支付失败补偿：退回已扣余额并冲回对应收入，使用独立退款引用避免重复冲正。
func (s *Service) WalletRefund(ctx context.Context, tenantID string, amount float64, refType, refID, remark string) error {
	if amount <= 0 {
		return nil
	}
	now := nowUTC()
	return s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		wallet, err := ensureWalletTx(tx, tenantID, now)
		if err != nil {
			return err
		}
		if err := tx.Model(&Wallet{}).Where("id = ?", wallet.ID).Updates(map[string]any{
			"balance":     gorm.Expr("balance + ?", amount),
			"total_spend": gorm.Expr("total_spend - ?", amount),
			"updated_at":  now,
		}).Error; err != nil {
			return err
		}
		var fresh Wallet
		if err := tx.Where("id = ?", wallet.ID).First(&fresh).Error; err != nil {
			return err
		}
		if err := tx.Create(&Ledger{
			TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(),
			AccountScope: ScopeTenant, Type: LedgerRefund,
			Amount: amount, BalanceAfter: fresh.Balance, RefType: refType + "_refund", RefID: refID,
			Remark: remark, CreatedAt: now,
		}).Error; err != nil {
			return err
		}
		return tx.Create(&Ledger{
			TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(),
			AccountScope: ScopePlatform, Type: LedgerRefund,
			Amount: -amount, RefType: refType + "_refund", RefID: refID, Remark: remark, CreatedAt: now,
		}).Error
	})
}

// WalletPay 从租户钱包扣款，用于应用购买等预付消费，并写入双账本流水。
func (s *Service) WalletPay(ctx context.Context, tenantID string, amount float64, refType, refID, remark string) error {
	if amount <= 0 {
		return nil
	}
	if tenantID == "" {
		return core.BadRequest("站点不存在")
	}
	now := nowUTC()
	err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.debitWalletTx(tx, tenantID, amount, refType, refID, remark, now); err != nil {
			return err
		}
		return tx.Create(&Ledger{
			TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(),
			AccountScope: ScopePlatform, Type: LedgerAppSale,
			Amount: amount, RefType: refType, RefID: refID, Remark: "应用销售收入", CreatedAt: now,
		}).Error
	})
	if err != nil {
		return txError(err)
	}
	return nil
}

// PaymentIntentForExternal 为外部业务订单（如应用购买）生成支付意图。
func (s *Service) PaymentIntentForExternal(ctx context.Context, orderID, orderNo string, amount float64, channel, notifyBase string) (*PaymentIntent, error) {
	if s.externalPayment == nil {
		return &PaymentIntent{
			OrderID: orderID, OrderNo: orderNo, Amount: amount, Channel: channel, Enabled: false,
			Remark: "在线支付未开启，请线下打款后联系平台确认到账",
		}, nil
	}
	tenantID := ""
	if tc := core.TenantFrom(ctx); tc != nil {
		tenantID = tc.ID
	}
	settingID, version, err := s.resolvePaymentSetting(ctx, tenantID, channel)
	if err != nil {
		return nil, err
	}
	order := &Order{
		TenantBase: database.TenantBase{TenantID: tenantID},
		ID:         orderID, OrderNo: orderNo, Amount: amount, Channel: channel, Status: OrderPending,
	}
	return s.externalPayment.Create(ctx, PaymentRequest{
		Order: order, SettingID: settingID, ConfigVer: version, Scene: "app_order", NotifyBaseURL: notifyBase,
	})
}

func orderNo(prefix string) string {
	return prefix + time.Now().UTC().Format("20060102150405") + strings.ToUpper(core.NewID()[20:])
}

// ---------- 卡密 ----------

// RedeemGenerateInput 卡密生成入参。Kind 为空时按余额卡处理。
type RedeemGenerateInput struct {
	Count    int
	Kind     string
	Amount   float64
	PlanCode string
	Remark   string
	ExpireAt *time.Time
}

const redeemCharset = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// randomRedeemCode 生成 XXXX-XXXX-XXXX-XXXX 形式的随机卡密。
func randomRedeemCode() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	parts := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		part := make([]byte, 4)
		for j := 0; j < 4; j++ {
			part[j] = redeemCharset[int(buf[i*4+j])%len(redeemCharset)]
		}
		parts = append(parts, string(part))
	}
	return strings.Join(parts, "-"), nil
}

// GenerateRedeemCodes 批量生成充值卡密。
func (s *Service) GenerateRedeemCodes(ctx context.Context, in RedeemGenerateInput) ([]RedeemCode, error) {
	if in.Count <= 0 || in.Count > 200 {
		return nil, core.BadRequest("单次生成数量需在 1-200 之间")
	}
	if in.Amount <= 0 {
		return nil, core.BadRequest("卡密面额必须大于 0")
	}
	if in.Amount > 100000 {
		return nil, core.BadRequest("卡密面额过大")
	}
	now := nowUTC()
	if in.ExpireAt != nil && in.ExpireAt.Before(now) {
		return nil, core.BadRequest("过期时间不能早于当前时间")
	}
	batchNo := "B" + now.Format("20060102150405")
	out := make([]RedeemCode, 0, in.Count)
	for i := 0; i < in.Count; i++ {
		code := ""
		for attempt := 0; attempt < 5 && code == ""; attempt++ {
			candidate, err := randomRedeemCode()
			if err != nil {
				return nil, core.Internal(err)
			}
			var count int64
			if err := s.platform(ctx).Model(&RedeemCode{}).Where("code = ?", candidate).Count(&count).Error; err != nil {
				return nil, core.Internal(err)
			}
			if count == 0 {
				code = candidate
			}
		}
		if code == "" {
			return nil, core.Internal(errors.New("生成卡密冲突，请重试"))
		}
		row := RedeemCode{
			ID: core.NewID(), Code: code, Amount: round4(in.Amount), Status: RedeemUnused,
			BatchNo: batchNo, Remark: in.Remark, ExpireAt: in.ExpireAt, CreatedAt: now, UpdatedAt: now,
		}
		if err := s.platform(ctx).Create(&row).Error; err != nil {
			return nil, core.Internal(err)
		}
		out = append(out, row)
	}
	return out, nil
}

// ListRedeemCodes 卡密分页列表。
func (s *Service) ListRedeemCodes(ctx context.Context, q core.PageQuery, status, batchNo, keyword string) ([]RedeemCode, int64, error) {
	tx := s.platform(ctx).Model(&RedeemCode{})
	if status != "" {
		tx = tx.Where("status = ?", status)
	}
	if batchNo != "" {
		tx = tx.Where("batch_no = ?", batchNo)
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + strings.ToUpper(kw) + "%"
		tx = tx.Where("code LIKE ? OR tenant_name LIKE ?", like, "%"+kw+"%")
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []RedeemCode
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	return rows, total, nil
}

// DisableRedeemCode 停用未使用的卡密。
func (s *Service) DisableRedeemCode(ctx context.Context, id string) error {
	res := s.platform(ctx).Model(&RedeemCode{}).Where("id = ? AND status = ?", id, RedeemUnused).
		Updates(map[string]any{"status": RedeemDisabled, "updated_at": nowUTC()})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.Conflict("卡密不存在或状态不允许停用")
	}
	return nil
}

// RedeemResult 兑换结果。
type RedeemResult struct {
	Code     string     `json:"code"`
	Kind     string     `json:"kind"`
	Amount   float64    `json:"amount"`
	Balance  float64    `json:"balance"`
	PlanName string     `json:"planName,omitempty"`
	Days     int        `json:"days,omitempty"`
	ExpireAt *time.Time `json:"expireAt,omitempty"`
}

// Redeem 租户兑换卡密，核销后直接充值进钱包。
func (s *Service) Redeem(ctx context.Context, raw string) (*RedeemResult, error) {
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return nil, err
	}
	code := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), " ", ""))
	if code == "" {
		return nil, core.BadRequest("请输入兑换码")
	}
	var row RedeemCode
	if err := s.platform(ctx).Where("code = ?", code).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("兑换码不存在")
		}
		return nil, core.Internal(err)
	}
	switch row.Status {
	case RedeemUsed:
		return nil, core.Conflict("该兑换码已被使用")
	case RedeemDisabled:
		return nil, core.Conflict("该兑换码已停用")
	}
	now := nowUTC()
	if row.ExpireAt != nil && now.After(*row.ExpireAt) {
		return nil, core.BadRequest("该兑换码已过期")
	}
	tenantName := ""
	if tc := core.TenantFrom(ctx); tc != nil {
		tenantName = tc.Name
	}
	res := s.platform(ctx).Model(&RedeemCode{}).Where("id = ? AND status = ?", row.ID, RedeemUnused).
		Updates(map[string]any{
			"status": RedeemUsed, "tenant_id": tenantID, "tenant_name": tenantName,
			"used_at": now, "updated_at": now,
		})
	if res.Error != nil {
		return nil, core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, core.Conflict("该兑换码已被使用")
	}
	wallet, err := s.creditWallet(ctx, tenantID, row.Amount, "redeem", row.ID, "卡密兑换："+row.Code)
	if err != nil {
		// 入账失败时回滚卡密状态，保证可再次兑换。
		_ = s.platform(ctx).Model(&RedeemCode{}).Where("id = ?", row.ID).
			Updates(map[string]any{"status": RedeemUnused, "tenant_id": "", "tenant_name": "", "used_at": nil, "updated_at": nowUTC()})
		return nil, err
	}
	return &RedeemResult{Code: row.Code, Kind: RedeemKindBalance, Amount: row.Amount, Balance: wallet.Balance}, nil
}

// creditWallet 为租户钱包入账并写入双腿账本。
func (s *Service) creditWallet(ctx context.Context, tenantID string, amount float64, refType, refID, remark string) (*Wallet, error) {
	db := s.conn(ctx)
	now := nowUTC()
	var wallet Wallet
	err := db.Where("tenant_id = ?", tenantID).First(&wallet).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		wallet = Wallet{TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), Currency: "CNY", CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&wallet).Error; err != nil {
			return nil, core.Internal(err)
		}
	} else if err != nil {
		return nil, core.Internal(err)
	}
	var fresh Wallet
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&Wallet{}).Where("id = ?", wallet.ID).Updates(map[string]any{
			"balance":        gorm.Expr("balance + ?", amount),
			"total_recharge": gorm.Expr("total_recharge + ?", amount),
			"updated_at":     now,
		}).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", wallet.ID).First(&fresh).Error; err != nil {
			return err
		}
		if err := tx.Create(&Ledger{
			TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), AccountScope: ScopeTenant, Type: LedgerRecharge,
			Amount: amount, BalanceAfter: fresh.Balance, RefType: refType, RefID: refID, Remark: remark, CreatedAt: now,
		}).Error; err != nil {
			return err
		}
		return tx.Create(&Ledger{
			TenantBase: database.TenantBase{TenantID: tenantID}, ID: core.NewID(), AccountScope: ScopePlatform, Type: LedgerRecharge,
			Amount: amount, RefType: refType, RefID: refID, Remark: "卡密兑换收入", CreatedAt: now,
		}).Error
	})
	if err != nil {
		return nil, core.Internal(err)
	}
	return &fresh, nil
}
