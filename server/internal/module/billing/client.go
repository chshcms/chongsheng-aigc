package billing

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/ai"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"gorm.io/gorm"
)

// ---------- 租户 C 端计费配置 ----------

// ClientConfigView C 端计费配置。
type ClientConfigView struct {
	Mode           string `json:"mode"`
	AllowRecharge  bool   `json:"allowRecharge"`
	FallbackShared bool   `json:"fallbackShared"`
	AIMode         string `json:"aiMode"`
}

// ClientConfigInput C 端计费配置入参。
type ClientConfigInput struct {
	Mode           string `json:"mode"`
	AllowRecharge  bool   `json:"allowRecharge"`
	FallbackShared bool   `json:"fallbackShared"`
}

// ClientConfig 读取当前租户的 C 端计费配置。
func (s *Service) ClientConfig(ctx context.Context) (*ClientConfigView, error) {
	cfg, err := s.tenantCfg(ctx)
	if err != nil {
		return nil, err
	}
	mode := cfg.ClientBillingMode
	if mode == "" {
		mode = ClientModeShared
	}
	return &ClientConfigView{Mode: mode, AllowRecharge: cfg.ClientAllowRecharge, FallbackShared: cfg.ClientFallbackShared, AIMode: cfg.AIMode}, nil
}

// SaveClientConfig 保存 C 端计费配置；仅影响 C 端用户消费，不改变租户自身的平台计费。
func (s *Service) SaveClientConfig(ctx context.Context, in ClientConfigInput) (*ClientConfigView, error) {
	cfg, err := s.tenantCfg(ctx)
	if err != nil {
		return nil, err
	}
	switch in.Mode {
	case ClientModeShared, ClientModeIndependent, ClientModeFree:
	default:
		return nil, core.BadRequest("C 端计费模式不合法")
	}
	if cfg.AIMode == tenant.AIModeBYOK {
		// BYOK 没有平台进件套餐，C 端仅支持独立计费或免费使用。
		if in.Mode == ClientModeShared {
			return nil, core.BadRequest("BYOK 租户仅支持独立会员与钱包或免费使用")
		}
		in.FallbackShared = false
	}
	if err := s.platform(ctx).Model(&tenant.Tenant{}).Where("id = ?", cfg.ID).Updates(map[string]any{
		"client_billing_mode":    in.Mode,
		"client_allow_recharge":  in.AllowRecharge,
		"client_fallback_shared": in.FallbackShared,
		"updated_at":             nowUTC(),
	}).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &ClientConfigView{Mode: in.Mode, AllowRecharge: in.AllowRecharge, FallbackShared: in.FallbackShared, AIMode: cfg.AIMode}, nil
}

// ---------- C 端会员套餐 ----------

// ClientPlanView C 端套餐视图。
type ClientPlanView struct {
	ClientPlan
	Quota    map[string]float64 `json:"quota"`
	Features []string           `json:"features"`
}

// ClientPlanInput C 端套餐保存入参。
type ClientPlanInput struct {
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

func toClientPlanView(p ClientPlan) ClientPlanView {
	return ClientPlanView{ClientPlan: p, Quota: decodeQuota(p.QuotaJSON), Features: decodeStrings(p.FeaturesJSON)}
}

// ListClientPlans 当前租户的 C 端套餐列表。
func (s *Service) ListClientPlans(ctx context.Context, onlyActive bool) ([]ClientPlanView, error) {
	tx := s.conn(ctx).Model(&ClientPlan{})
	if onlyActive {
		tx = tx.Where("status = ?", PlanActive)
	}
	var rows []ClientPlan
	if err := tx.Order("sort asc, created_at asc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make([]ClientPlanView, 0, len(rows))
	for _, row := range rows {
		out = append(out, toClientPlanView(row))
	}
	return out, nil
}

// SaveClientPlan 创建或更新 C 端套餐。
func (s *Service) SaveClientPlan(ctx context.Context, id string, in ClientPlanInput) (*ClientPlanView, error) {
	in.Code = strings.ToLower(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	if in.Code == "" || !isCode(in.Code) {
		return nil, core.BadRequest("套餐编码需以小写字母开头，仅含小写字母、数字与中划线")
	}
	if in.Name == "" {
		return nil, core.BadRequest("套餐名称不能为空")
	}
	if in.Price < 0 {
		return nil, core.BadRequest("套餐价格不能为负")
	}
	if in.PeriodDays <= 0 {
		in.PeriodDays = 30
	}
	if in.Status != PlanActive && in.Status != PlanDisabled {
		in.Status = PlanActive
	}
	quotaJSON, _ := json.Marshal(in.Quota)
	featuresJSON, _ := json.Marshal(in.Features)
	now := nowUTC()
	var row ClientPlan
	if id != "" {
		if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("套餐不存在")
			}
			return nil, core.Internal(err)
		}
	}
	if row.ID == "" {
		var count int64
		if err := s.conn(ctx).Model(&ClientPlan{}).Where("code = ?", in.Code).Count(&count).Error; err != nil {
			return nil, core.Internal(err)
		}
		if count > 0 {
			return nil, core.Conflict("套餐编码已存在")
		}
		row = ClientPlan{ID: core.NewID(), CreatedAt: now}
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
	if err := s.conn(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toClientPlanView(row)
	return &view, nil
}

// DeleteClientPlan 删除未被 C 端用户订阅的套餐。
func (s *Service) DeleteClientPlan(ctx context.Context, id string) error {
	var row ClientPlan
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("套餐不存在")
		}
		return core.Internal(err)
	}
	var count int64
	if err := s.conn(ctx).Model(&ClientSubscription{}).
		Where("plan_code = ? AND status = ?", row.Code, SubActive).Count(&count).Error; err != nil {
		return core.Internal(err)
	}
	if count > 0 {
		return core.Conflict("该套餐仍有会员在用，无法删除")
	}
	if err := s.conn(ctx).Delete(&ClientPlan{}, "id = ?", id).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// ---------- C 端订阅与额度 ----------

func (sub *ClientSubscription) active() bool {
	if sub == nil || sub.Status != SubActive {
		return false
	}
	return sub.ExpireAt == nil || sub.ExpireAt.After(nowUTC())
}

// clientActiveSubscription 查询 C 端用户当前生效的会员。
func (s *Service) clientActiveSubscription(ctx context.Context, userID string) *ClientSubscription {
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	var sub ClientSubscription
	err := s.conn(ctx).Where("user_type = ? AND user_id = ? AND status = ?", "end_user", userID, SubActive).
		Order("created_at desc").First(&sub).Error
	if err != nil || !sub.active() {
		return nil
	}
	return &sub
}

// clientQuotaUsed 统计 C 端用户本自然月已消耗的会员额度（含未结算的预扣占用）。
func (s *Service) clientQuotaUsed(ctx context.Context, userID, capability string) float64 {
	start := time.Date(nowUTC().Year(), nowUTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	var used float64
	if err := s.conn(ctx).Model(&Usage{}).
		Where("user_type = ? AND user_id = ? AND capability = ? AND status IN ? AND created_at >= ?", "end_user", userID, capability, []string{UsageCharged, UsageHeld}, start).
		Select("COALESCE(SUM(client_quota_used), 0)").Scan(&used).Error; err != nil {
		return 0
	}
	return used
}

func (s *Service) clientRemainingQuota(ctx context.Context, sub *ClientSubscription, userID, capability string) float64 {
	if sub == nil || !sub.active() {
		return 0
	}
	limit := decodeQuota(sub.QuotaJSON)[capability]
	if limit <= 0 {
		return 0
	}
	remaining := limit - s.clientQuotaUsed(ctx, userID, capability)
	if remaining < 0 {
		return 0
	}
	return remaining
}

// clientAuthorize C 端独立计费预检：会员额度或钱包余额任一可用即放行。
func (s *Service) clientAuthorize(ctx context.Context, userID, capability string, qty float64) bool {
	sub := s.clientActiveSubscription(ctx, userID)
	if qty > 0 {
		if s.clientRemainingQuota(ctx, sub, userID, capability) >= qty {
			return true
		}
	} else if s.clientRemainingQuota(ctx, sub, userID, capability) > 0 {
		return true
	}
	wallet, err := s.ensureClientWallet(ctx, "end_user", userID)
	return err == nil && wallet.Balance > 0
}

// SubscriptionSummary C 端会员视图（含额度进度）。
type SubscriptionSummary struct {
	ID        string      `json:"id"`
	PlanCode  string      `json:"planCode"`
	PlanName  string      `json:"planName"`
	Status    string      `json:"status"`
	Active    bool        `json:"active"`
	StartedAt time.Time   `json:"startedAt"`
	ExpireAt  *time.Time  `json:"expireAt"`
	PlanPrice float64     `json:"planPrice"`
	Quota     []QuotaItem `json:"quota"`
}

func (s *Service) clientSubscriptionSummary(ctx context.Context, sub *ClientSubscription, userID string) *SubscriptionSummary {
	if sub == nil {
		return nil
	}
	out := &SubscriptionSummary{
		ID: sub.ID, PlanCode: sub.PlanCode, PlanName: sub.PlanName, Status: sub.Status,
		Active: sub.active(), StartedAt: sub.StartedAt, ExpireAt: sub.ExpireAt, Quota: []QuotaItem{},
	}
	for cap, limit := range decodeQuota(sub.QuotaJSON) {
		used := s.clientQuotaUsed(ctx, userID, cap)
		remaining := limit - used
		if remaining < 0 {
			remaining = 0
		}
		out.Quota = append(out.Quota, QuotaItem{Capability: cap, Unit: defaultUnit(cap), Limit: limit, Used: used, Remaining: remaining})
	}
	sort.Slice(out.Quota, func(i, j int) bool { return out.Quota[i].Capability < out.Quota[j].Capability })
	var plan ClientPlan
	if err := s.conn(ctx).Where("code = ?", sub.PlanCode).First(&plan).Error; err == nil {
		out.PlanPrice = plan.Price
	}
	return out
}

// ---------- C 端钱包 ----------

func (s *Service) ensureClientWallet(ctx context.Context, userType, userID string) (*ClientWallet, error) {
	if strings.TrimSpace(userID) == "" {
		return &ClientWallet{Currency: "CNY"}, nil
	}
	now := nowUTC()
	var wallet ClientWallet
	err := s.conn(ctx).Where("user_type = ? AND user_id = ?", userType, userID).First(&wallet).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		wallet = ClientWallet{ID: core.NewID(), UserType: userType, UserID: userID, Currency: "CNY", CreatedAt: now, UpdatedAt: now}
		if err := s.conn(ctx).Create(&wallet).Error; err != nil {
			return nil, core.Internal(err)
		}
		return &wallet, nil
	}
	if err != nil {
		return nil, core.Internal(err)
	}
	return &wallet, nil
}

// ClientWalletOf 查询 C 端用户钱包（不存在时自动创建零余额钱包）。
func (s *Service) ClientWalletOf(ctx context.Context, userType, userID string) (*ClientWallet, error) {
	return s.ensureClientWallet(ctx, userType, userID)
}

// clientCreditTx 在事务内为 C 端钱包入账并写流水。
func (s *Service) clientCreditTx(tx *gorm.DB, userType, userID string, amount float64, ledgerType, refType, refID, remark string) (*ClientWallet, error) {
	now := nowUTC()
	var wallet ClientWallet
	err := tx.Where("user_type = ? AND user_id = ?", userType, userID).First(&wallet).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		wallet = ClientWallet{ID: core.NewID(), UserType: userType, UserID: userID, Currency: "CNY", CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&wallet).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if err := tx.Model(&ClientWallet{}).Where("id = ?", wallet.ID).Updates(map[string]any{
		"balance":        gorm.Expr("balance + ?", amount),
		"total_recharge": gorm.Expr("total_recharge + ?", amount),
		"updated_at":     now,
	}).Error; err != nil {
		return nil, err
	}
	var fresh ClientWallet
	if err := tx.Where("id = ?", wallet.ID).First(&fresh).Error; err != nil {
		return nil, err
	}
	if err := tx.Create(&ClientLedger{
		ID: core.NewID(), UserType: userType, UserID: userID, Type: ledgerType,
		Amount: amount, BalanceAfter: fresh.Balance, RefType: refType, RefID: refID, Remark: remark, CreatedAt: now,
	}).Error; err != nil {
		return nil, err
	}
	return &fresh, nil
}

// GrantClientWallet 租户后台给 C 端用户赠送余额。
func (s *Service) GrantClientWallet(ctx context.Context, userType, userID string, amount float64, remark string) (*ClientWallet, error) {
	userType = strings.TrimSpace(userType)
	if userType == "" {
		userType = "end_user"
	}
	if strings.TrimSpace(userID) == "" {
		return nil, core.BadRequest("请选择用户")
	}
	if amount <= 0 {
		return nil, core.BadRequest("赠送金额必须大于 0")
	}
	var fresh *ClientWallet
	err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		fresh, err = s.clientCreditTx(tx, userType, userID, round4(amount), ClientLedgerGrant, "manual", "", remark)
		return err
	})
	if err != nil {
		return nil, core.Internal(err)
	}
	return fresh, nil
}

// GrantInviteReward 邀请有礼：好友注册成功后给邀请人与被邀请人发放钱包余额。
func (s *Service) GrantInviteReward(ctx context.Context, inviterID, inviteeID string, inviterAmount, inviteeAmount float64, remark string) error {
	remark = strings.TrimSpace(remark)
	if remark == "" {
		remark = "邀请有礼"
	}
	if inviterAmount > 0 {
		if _, err := s.GrantClientWallet(ctx, "end_user", inviterID, inviterAmount, remark+"（邀请好友）"); err != nil {
			return err
		}
	}
	if inviteeAmount > 0 {
		if _, err := s.GrantClientWallet(ctx, "end_user", inviteeID, inviteeAmount, remark+"（受邀注册）"); err != nil {
			return err
		}
	}
	return nil
}

// ListClientLedger C 端用户钱包流水；keyword 支持按昵称、手机号、邮箱或用户 ID 模糊筛选。
func (s *Service) ListClientLedger(ctx context.Context, userType, userID, keyword string, q core.PageQuery) ([]ClientLedger, int64, error) {
	tx := s.conn(ctx).Model(&ClientLedger{})
	if userType != "" {
		tx = tx.Where("user_type = ?", userType)
	}
	if userID != "" {
		tx = tx.Where("user_id = ?", userID)
	}
	if keyword != "" {
		ids, err := s.endUserIDsByKeyword(ctx, keyword)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) == 0 {
			return []ClientLedger{}, 0, nil
		}
		tx = tx.Where("user_id IN ?", ids)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []ClientLedger
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.UserID != "" {
			ids = append(ids, row.UserID)
		}
	}
	users, err := s.endUserBriefs(ctx, ids)
	if err != nil {
		return nil, 0, core.Internal(err)
	}
	for i := range rows {
		if u, ok := users[rows[i].UserID]; ok {
			rows[i].Nickname = u.Nickname
			rows[i].Phone = u.Phone
			rows[i].Email = u.Email
		}
	}
	return rows, total, nil
}

// ---------- 插件应用计费 ----------

// ClientChargeForApp 为插件应用扣减 C 端用户钱包余额并写消费流水。
// capability 固定为 app:{appCode}，ref_type 固定为 app；同一 ref_id 幂等，重复调用直接返回已有钱包与流水。
func (s *Service) ClientChargeForApp(ctx context.Context, userType, userID, appCode string, amount float64, subject, refID string) (*ClientWallet, string, error) {
	userType = strings.TrimSpace(userType)
	if userType == "" {
		userType = "end_user"
	}
	userID = strings.TrimSpace(userID)
	appCode = strings.TrimSpace(appCode)
	refID = strings.TrimSpace(refID)
	subject = strings.TrimSpace(subject)
	if userID == "" {
		return nil, "", core.Unauthorized("请先登录")
	}
	if appCode == "" {
		return nil, "", core.BadRequest("应用标识不能为空")
	}
	if refID == "" {
		return nil, "", core.BadRequest("业务流水号不能为空")
	}
	if amount <= 0 {
		return nil, "", core.BadRequest("扣费金额必须大于 0")
	}
	if amount > 100000 {
		return nil, "", core.BadRequest("单次扣费金额不能超过 100000")
	}
	if subject == "" {
		subject = "应用消费"
	}
	amount = round4(amount)
	capability := "app:" + appCode
	tenantID := ""
	if tc := core.TenantFrom(ctx); tc != nil {
		tenantID = tc.ID
	}
	now := nowUTC()
	var wallet *ClientWallet
	var ledgerID string
	err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		// 幂等：同一业务流水已扣费时直接返回当前钱包与该流水 ID，不重复扣款。
		var existed ClientLedger
		err := tx.Where("user_type = ? AND user_id = ? AND capability = ? AND ref_type = ? AND ref_id = ?",
			userType, userID, capability, "app", refID).First(&existed).Error
		if err == nil {
			var current ClientWallet
			if err := tx.Where("user_type = ? AND user_id = ?", userType, userID).First(&current).Error; err != nil {
				return err
			}
			wallet = &current
			ledgerID = existed.ID
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		res := tx.Model(&ClientWallet{}).Where("user_type = ? AND user_id = ? AND balance >= ?", userType, userID, amount).
			Updates(map[string]any{
				"balance":     gorm.Expr("balance - ?", amount),
				"total_spend": gorm.Expr("total_spend + ?", amount),
				"updated_at":  now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return core.AIQuota("余额不足，请充值后重试")
		}
		var fresh ClientWallet
		if err := tx.Where("user_type = ? AND user_id = ?", userType, userID).First(&fresh).Error; err != nil {
			return err
		}
		row := ClientLedger{
			TenantBase: database.TenantBase{TenantID: tenantID},
			ID:         core.NewID(), UserType: userType, UserID: userID, Type: ClientLedgerConsume,
			Amount: -amount, BalanceAfter: fresh.Balance, Capability: capability,
			RefType: "app", RefID: refID, Remark: subject, CreatedAt: now,
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		wallet = &fresh
		ledgerID = row.ID
		return nil
	})
	if err != nil {
		var appErr *core.AppError
		if errors.As(err, &appErr) {
			return nil, "", appErr
		}
		return nil, "", core.Internal(err)
	}
	return wallet, ledgerID, nil
}

// ListClientAppLedger 查询某用户在某插件应用下的钱包流水，按创建时间倒序分页。
func (s *Service) ListClientAppLedger(ctx context.Context, userType, userID, appCode string, q core.PageQuery) ([]ClientLedger, int64, error) {
	q.Normalize()
	tx := s.conn(ctx).Model(&ClientLedger{}).
		Where("user_type = ? AND user_id = ? AND capability = ?", userType, userID, "app:"+strings.TrimSpace(appCode))
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []ClientLedger
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	return rows, total, nil
}

// ---------- C 端订单与会员开通 ----------

// ClientOrderInput C 端下单入参。
type ClientOrderInput struct {
	Kind     string
	PlanCode string
	Amount   float64
	// Channel 付款方式：wechat / alipay；会员订单额外支持 wallet（余额支付）。
	Channel string
}

// normalizeClientOrderChannel 付款方式归一化，缺省按微信支付。
func normalizeClientOrderChannel(raw string) (string, error) {
	switch strings.TrimSpace(raw) {
	case "", OrderChannelWechat:
		return OrderChannelWechat, nil
	case OrderChannelAlipay:
		return OrderChannelAlipay, nil
	case OrderChannelWallet:
		return OrderChannelWallet, nil
	default:
		return "", core.BadRequest("不支持的付款方式")
	}
}

// CreateClientOrder C 端用户提交充值或购买会员订单；免费套餐直接生效。
func (s *Service) CreateClientOrder(ctx context.Context, userType, userID string, in ClientOrderInput) (*ClientOrder, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, core.Unauthorized("请先登录")
	}
	cfg, err := s.tenantCfg(ctx)
	if err != nil {
		return nil, err
	}
	now := nowUTC()
	switch in.Kind {
	case OrderKindRecharge:
		if !cfg.ClientAllowRecharge {
			return nil, core.BadRequest("当前站点未开放充值")
		}
		if in.Amount <= 0 {
			return nil, core.BadRequest("充值金额必须大于 0")
		}
		if in.Amount > 1000000 {
			return nil, core.BadRequest("单笔充值金额过大")
		}
		channel, err := normalizeClientOrderChannel(in.Channel)
		if err != nil {
			return nil, err
		}
		if channel == OrderChannelWallet {
			return nil, core.BadRequest("充值不支持余额支付")
		}
		order := ClientOrder{
			ID: core.NewID(), OrderNo: orderNo("C"), UserType: userType, UserID: userID,
			Kind: OrderKindRecharge, Amount: round4(in.Amount), Status: OrderPending, Channel: channel,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := s.conn(ctx).Create(&order).Error; err != nil {
			return nil, core.Internal(err)
		}
		return &order, nil
	case OrderKindSubscription:
		var plan ClientPlan
		if err := s.conn(ctx).Where("code = ? AND status = ?", strings.TrimSpace(in.PlanCode), PlanActive).First(&plan).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("会员套餐不存在或已下架")
			}
			return nil, core.Internal(err)
		}
		if plan.Price <= 0 {
			if err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
				return s.activateClientPlanTx(tx, userType, userID, plan, now)
			}); err != nil {
				return nil, core.Internal(err)
			}
			return &ClientOrder{
				ID: core.NewID(), OrderNo: orderNo("C"), UserType: userType, UserID: userID,
				Kind: OrderKindSubscription, PlanCode: plan.Code, Amount: 0, Status: OrderPaid,
				Channel: "free", PaidAt: &now, CreatedAt: now, UpdatedAt: now,
			}, nil
		}
		channel, err := normalizeClientOrderChannel(in.Channel)
		if err != nil {
			return nil, err
		}
		order := ClientOrder{
			ID: core.NewID(), OrderNo: orderNo("C"), UserType: userType, UserID: userID,
			Kind: OrderKindSubscription, PlanCode: plan.Code, Amount: plan.Price,
			Channel: channel, Remark: "会员购买：" + plan.Name, CreatedAt: now, UpdatedAt: now,
		}
		// 余额支付：立即扣款、记账并开通会员。
		if channel == OrderChannelWallet {
			order.Status = OrderPaid
			order.PaidAt = &now
			if err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
				res := tx.Model(&ClientWallet{}).Where("user_type = ? AND user_id = ? AND balance >= ?", userType, userID, plan.Price).
					Updates(map[string]any{
						"balance":     gorm.Expr("balance - ?", plan.Price),
						"total_spend": gorm.Expr("total_spend + ?", plan.Price),
						"updated_at":  now,
					})
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected == 0 {
					return core.BadRequest("余额不足，请先充值")
				}
				var wallet ClientWallet
				if err := tx.Where("user_type = ? AND user_id = ?", userType, userID).First(&wallet).Error; err != nil {
					return err
				}
				if err := tx.Create(&ClientLedger{
					TenantBase: database.TenantBase{TenantID: cfg.ID},
					ID:         core.NewID(), UserType: userType, UserID: userID, Type: ClientLedgerConsume,
					Amount: -plan.Price, BalanceAfter: wallet.Balance, Capability: "membership",
					RefType: "client_order", RefID: order.OrderNo, Remark: order.Remark, CreatedAt: now,
				}).Error; err != nil {
					return err
				}
				if err := tx.Create(&order).Error; err != nil {
					return err
				}
				return s.activateClientPlanTx(tx, userType, userID, plan, now)
			}); err != nil {
				var appErr *core.AppError
				if errors.As(err, &appErr) {
					return nil, appErr
				}
				return nil, core.Internal(err)
			}
			return &order, nil
		}
		order.Status = OrderPending
		if err := s.conn(ctx).Create(&order).Error; err != nil {
			return nil, core.Internal(err)
		}
		return &order, nil
	default:
		return nil, core.BadRequest("订单类型不支持")
	}
}

func (s *Service) activateClientPlanTx(tx *gorm.DB, userType, userID string, plan ClientPlan, now time.Time) error {
	expire := now.AddDate(0, 0, plan.PeriodDays)
	if err := tx.Model(&ClientSubscription{}).
		Where("user_type = ? AND user_id = ? AND status = ?", userType, userID, SubActive).
		Updates(map[string]any{"status": SubExpired, "updated_at": now}).Error; err != nil {
		return err
	}
	return tx.Create(&ClientSubscription{
		ID: core.NewID(), UserType: userType, UserID: userID, PlanCode: plan.Code, PlanName: plan.Name,
		Status: SubActive, StartedAt: now, ExpireAt: &expire, QuotaJSON: plan.QuotaJSON,
		CreatedAt: now, UpdatedAt: now,
	}).Error
}

// ListClientOrders 订单列表；keyword 按昵称、手机号、邮箱筛选用户订单。
func (s *Service) ListClientOrders(ctx context.Context, q core.PageQuery, userType, keyword, status string) ([]ClientOrder, int64, error) {
	tx := s.conn(ctx).Model(&ClientOrder{})
	if userType != "" {
		tx = tx.Where("user_type = ?", userType)
	}
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		ids, err := s.endUserIDsByKeyword(ctx, keyword)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) == 0 {
			return []ClientOrder{}, 0, nil
		}
		tx = tx.Where("user_id IN ?", ids)
	}
	if status != "" {
		tx = tx.Where("status = ?", status)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []ClientOrder
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.UserID != "" {
			ids = append(ids, row.UserID)
		}
	}
	users, err := s.endUserBriefs(ctx, ids)
	if err != nil {
		return nil, 0, core.Internal(err)
	}
	for i := range rows {
		if u, ok := users[rows[i].UserID]; ok {
			rows[i].Nickname = u.Nickname
			rows[i].Phone = u.Phone
			rows[i].Email = u.Email
		}
	}
	// 补充套餐名称。
	planCodes := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.PlanCode != "" {
			planCodes = append(planCodes, row.PlanCode)
		}
	}
	if len(planCodes) > 0 {
		var plans []ClientPlan
		if err := s.conn(ctx).Where("code IN ?", planCodes).Find(&plans).Error; err != nil {
			return nil, 0, core.Internal(err)
		}
		byCode := make(map[string]string, len(plans))
		for _, p := range plans {
			byCode[p.Code] = p.Name
		}
		for i := range rows {
			rows[i].PlanName = byCode[rows[i].PlanCode]
		}
	}
	return rows, total, nil
}

// ClientUserOption 赠送余额时选择用户的下拉项。
type ClientUserOption struct {
	ID       string `json:"id"`
	Nickname string `json:"nickname"`
	Phone    string `json:"phone"`
	Email    string `json:"email"`
}

// SearchClientUsers 按昵称、手机号、邮箱搜索 C 端用户，供后台选择。
func (s *Service) SearchClientUsers(ctx context.Context, keyword string) ([]ClientUserOption, error) {
	db := s.conn(ctx)
	if !db.Migrator().HasTable("end_user") {
		return []ClientUserOption{}, nil
	}
	tx := db.Table("end_user").Select("id, nickname, phone, email")
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		like := "%" + keyword + "%"
		tx = tx.Where("nickname LIKE ? OR phone LIKE ? OR email LIKE ? OR id = ?", like, like, like, keyword)
	}
	var rows []ClientUserOption
	if err := tx.Order("created_at desc").Limit(20).Scan(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	return rows, nil
}

// endUserIDsByKeyword 按昵称、手机号、邮箱（或精确 ID）匹配 C 端用户。
func (s *Service) endUserIDsByKeyword(ctx context.Context, keyword string) ([]string, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, nil
	}
	db := s.conn(ctx)
	if !db.Migrator().HasTable("end_user") {
		return nil, nil
	}
	like := "%" + keyword + "%"
	var ids []string
	if err := db.Table("end_user").
		Where("nickname LIKE ? OR phone LIKE ? OR email LIKE ? OR id = ?", like, like, like, keyword).
		Pluck("id", &ids).Error; err != nil {
		return nil, core.Internal(err)
	}
	return ids, nil
}

// endUserBrief 列表展示用的 C 端用户信息。
type endUserBrief struct {
	Nickname string
	Phone    string
	Email    string
}

// endUserBriefs 批量查询 C 端用户昵称与联系方式。
func (s *Service) endUserBriefs(ctx context.Context, ids []string) (map[string]endUserBrief, error) {
	out := map[string]endUserBrief{}
	if len(ids) == 0 {
		return out, nil
	}
	db := s.conn(ctx)
	if !db.Migrator().HasTable("end_user") {
		return out, nil
	}
	var users []struct {
		ID       string
		Nickname string
		Phone    string
		Email    string
	}
	if err := db.Table("end_user").Select("id, nickname, phone, email").Where("id IN ?", ids).Scan(&users).Error; err != nil {
		return nil, err
	}
	for _, u := range users {
		out[u.ID] = endUserBrief{Nickname: u.Nickname, Phone: u.Phone, Email: u.Email}
	}
	return out, nil
}

// settleClientOrderTx 将待支付 C 端订单置为已支付并发放权益，需在事务内执行。
func (s *Service) settleClientOrderTx(tx *gorm.DB, order *ClientOrder, now time.Time) error {
	switch order.Kind {
	case OrderKindRecharge:
		if _, err := s.clientCreditTx(tx, order.UserType, order.UserID, order.Amount, ClientLedgerRecharge, "order", order.ID, "充值到账"); err != nil {
			return err
		}
	case OrderKindSubscription:
		var plan ClientPlan
		if err := tx.Where("code = ?", order.PlanCode).First(&plan).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return core.NotFound("会员套餐不存在")
			}
			return err
		}
		if err := s.activateClientPlanTx(tx, order.UserType, order.UserID, plan, now); err != nil {
			return err
		}
	default:
		return core.BadRequest("订单类型不支持")
	}
	order.Status = OrderPaid
	order.PaidAt = &now
	order.UpdatedAt = now
	return tx.Save(order).Error
}

// PayClientOrder 租户后台确认 C 端订单到账。
func (s *Service) PayClientOrder(ctx context.Context, id string) (*ClientOrder, error) {
	var order ClientOrder
	if err := s.conn(ctx).Where("id = ?", id).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("订单不存在")
		}
		return nil, core.Internal(err)
	}
	if order.Status != OrderPending {
		return nil, core.Conflict("订单状态不允许确认")
	}
	now := nowUTC()
	if err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		return s.settleClientOrderTx(tx, &order, now)
	}); err != nil {
		return nil, core.Internal(err)
	}
	return &order, nil
}

// ClientPaymentIntent 为待支付的 C 端订单生成在线支付意图：
// 支付宝返回收银台地址，微信返回扫码二维码；未开启在线支付时 Enabled=false。
func (s *Service) ClientPaymentIntent(ctx context.Context, userType, userID, orderID string, opts PaymentOptions) (*PaymentIntent, error) {
	var order ClientOrder
	if err := s.conn(ctx).Where("id = ? AND user_type = ? AND user_id = ?", orderID, userType, userID).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("订单不存在")
		}
		return nil, core.Internal(err)
	}
	if order.Status != OrderPending {
		return nil, core.BadRequest("仅待支付订单可发起支付")
	}
	if order.Channel != OrderChannelWechat && order.Channel != OrderChannelAlipay {
		return nil, core.BadRequest("该订单无需在线支付")
	}
	if s.payment == nil {
		return &PaymentIntent{
			OrderID: order.ID, OrderNo: order.OrderNo, Amount: order.Amount, Channel: order.Channel,
			Enabled: false, Remark: "在线支付未开启，请线下付款后联系站点客服确认到账",
		}, nil
	}
	// 复用平台 / 租户订单的在线支付适配器，交易记录仍按订单号归属当前租户。
	// C 端订单优先使用站点独立收款配置，未启用时回退平台代收。
	pseudo := &Order{
		TenantBase: order.TenantBase,
		ID:         order.ID,
		OrderNo:    order.OrderNo,
		Kind:       order.Kind,
		PlanCode:   order.PlanCode,
		Amount:     order.Amount,
		Status:     OrderPending,
		Channel:    order.Channel,
		Remark:     order.Remark,
	}
	tenantID := order.TenantID
	if tc := core.TenantFrom(ctx); tc != nil {
		tenantID = tc.ID
	}
	// 部分 C 端订单（如旧数据）可能未写入 TenantBase，回退到当前租户上下文。
	pseudo.TenantBase.TenantID = tenantID
	settingID, version, err := s.resolvePaymentSetting(ctx, tenantID, order.Channel)
	if err != nil {
		return nil, err
	}
	return s.payment.Create(ctx, PaymentRequest{
		Order: pseudo, NotifyBaseURL: opts.NotifyBaseURL, ClientIP: opts.ClientIP, ClientType: opts.ClientType,
		SettingID: settingID, ConfigVer: version, Scene: "client_order",
	})
}

// ---------- C 端卡密 ----------

// GenerateClientRedeemCodes 租户发行 C 端卡密：余额卡入钱包，会员卡开通指定套餐。
func (s *Service) GenerateClientRedeemCodes(ctx context.Context, in RedeemGenerateInput) ([]ClientRedeemCode, error) {
	if in.Count <= 0 || in.Count > 200 {
		return nil, core.BadRequest("单次生成数量需在 1-200 之间")
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = RedeemKindBalance
	}
	var plan ClientPlan
	switch kind {
	case RedeemKindBalance:
		if in.Amount <= 0 {
			return nil, core.BadRequest("卡密面额必须大于 0")
		}
		if in.Amount > 100000 {
			return nil, core.BadRequest("卡密面额过大")
		}
	case RedeemKindMember:
		if strings.TrimSpace(in.PlanCode) == "" {
			return nil, core.BadRequest("请选择会员套餐")
		}
		if err := s.conn(ctx).Where("code = ?", strings.TrimSpace(in.PlanCode)).First(&plan).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("会员套餐不存在")
			}
			return nil, core.Internal(err)
		}
		in.Amount = 0
	default:
		return nil, core.BadRequest("卡密类型不支持")
	}
	now := nowUTC()
	if in.ExpireAt != nil && in.ExpireAt.Before(now) {
		return nil, core.BadRequest("过期时间不能早于当前时间")
	}
	batchNo := "C" + now.Format("20060102150405")
	out := make([]ClientRedeemCode, 0, in.Count)
	for i := 0; i < in.Count; i++ {
		code := ""
		for attempt := 0; attempt < 5 && code == ""; attempt++ {
			candidate, err := randomRedeemCode()
			if err != nil {
				return nil, core.Internal(err)
			}
			var count int64
			if err := s.conn(ctx).Model(&ClientRedeemCode{}).Where("code = ?", candidate).Count(&count).Error; err != nil {
				return nil, core.Internal(err)
			}
			if count == 0 {
				code = candidate
			}
		}
		if code == "" {
			return nil, core.Internal(errors.New("生成卡密冲突，请重试"))
		}
		row := ClientRedeemCode{
			ID: core.NewID(), Code: code, Kind: kind, Amount: round4(in.Amount),
			PlanCode: plan.Code, PlanName: plan.Name, Status: RedeemUnused,
			BatchNo: batchNo, Remark: in.Remark, ExpireAt: in.ExpireAt, CreatedAt: now, UpdatedAt: now,
		}
		if err := s.conn(ctx).Create(&row).Error; err != nil {
			return nil, core.Internal(err)
		}
		out = append(out, row)
	}
	return out, nil
}

// ListClientRedeemCodes C 端卡密列表。
func (s *Service) ListClientRedeemCodes(ctx context.Context, q core.PageQuery, status, keyword string) ([]ClientRedeemCode, int64, error) {
	tx := s.conn(ctx).Model(&ClientRedeemCode{})
	if status != "" {
		tx = tx.Where("status = ?", status)
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		tx = tx.Where("code LIKE ?", "%"+strings.ToUpper(kw)+"%")
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []ClientRedeemCode
	if err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	// 补充兑换人昵称与联系方式。
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.UserID != "" {
			ids = append(ids, row.UserID)
		}
	}
	users, err := s.endUserBriefs(ctx, ids)
	if err != nil {
		return nil, 0, core.Internal(err)
	}
	for i := range rows {
		if u, ok := users[rows[i].UserID]; ok {
			rows[i].Nickname = u.Nickname
			rows[i].Phone = u.Phone
			rows[i].Email = u.Email
		}
	}
	return rows, total, nil
}

// DisableClientRedeemCode 停用未使用的 C 端卡密。
func (s *Service) DisableClientRedeemCode(ctx context.Context, id string) error {
	res := s.conn(ctx).Model(&ClientRedeemCode{}).Where("id = ? AND status = ?", id, RedeemUnused).
		Updates(map[string]any{"status": RedeemDisabled, "updated_at": nowUTC()})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.Conflict("卡密不存在或状态不允许停用")
	}
	return nil
}

// EnableClientRedeemCode 重新启用已停用的 C 端卡密。
func (s *Service) EnableClientRedeemCode(ctx context.Context, id string) error {
	res := s.conn(ctx).Model(&ClientRedeemCode{}).Where("id = ? AND status = ?", id, RedeemDisabled).
		Updates(map[string]any{"status": RedeemUnused, "updated_at": nowUTC()})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.Conflict("卡密不存在或状态不允许启用")
	}
	return nil
}

// RedeemClientCode C 端用户兑换租户卡密，直接充值进个人钱包。
func (s *Service) RedeemClientCode(ctx context.Context, userType, userID, raw string) (*RedeemResult, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, core.Unauthorized("请先登录")
	}
	code := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), " ", ""))
	if code == "" {
		return nil, core.BadRequest("请输入兑换码")
	}
	var row ClientRedeemCode
	if err := s.conn(ctx).Where("code = ?", code).First(&row).Error; err != nil {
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
	res := s.conn(ctx).Model(&ClientRedeemCode{}).Where("id = ? AND status = ?", row.ID, RedeemUnused).
		Updates(map[string]any{"status": RedeemUsed, "user_type": userType, "user_id": userID, "used_at": now, "updated_at": now})
	if res.Error != nil {
		return nil, core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, core.Conflict("该兑换码已被使用")
	}
	kind := row.Kind
	if kind == "" {
		kind = RedeemKindBalance
	}
	revert := func() {
		_ = s.conn(ctx).Model(&ClientRedeemCode{}).Where("id = ?", row.ID).
			Updates(map[string]any{"status": RedeemUnused, "user_type": "", "user_id": "", "used_at": nil, "updated_at": nowUTC()})
	}
	if kind == RedeemKindMember {
		var plan ClientPlan
		if err := s.conn(ctx).Where("code = ?", row.PlanCode).First(&plan).Error; err != nil {
			revert()
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("会员套餐不存在")
			}
			return nil, core.Internal(err)
		}
		if err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
			return s.activateClientPlanTx(tx, userType, userID, plan, now)
		}); err != nil {
			revert()
			return nil, core.Internal(err)
		}
		expire := now.AddDate(0, 0, plan.PeriodDays)
		return &RedeemResult{
			Code: row.Code, Kind: kind, PlanName: plan.Name, Days: plan.PeriodDays, ExpireAt: &expire,
		}, nil
	}
	var wallet *ClientWallet
	err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		var e error
		wallet, e = s.clientCreditTx(tx, userType, userID, row.Amount, ClientLedgerRecharge, "redeem", row.ID, "卡密兑换："+row.Code)
		return e
	})
	if err != nil {
		revert()
		return nil, core.Internal(err)
	}
	return &RedeemResult{Code: row.Code, Kind: RedeemKindBalance, Amount: row.Amount, Balance: wallet.Balance}, nil
}

// ---------- 业务看板 ----------

// ClientOverview C 端计费看板。
type ClientOverview struct {
	Mode          string  `json:"mode"`
	PlanCount     int64   `json:"planCount"`
	WalletCount   int64   `json:"walletCount"`
	WalletBalance float64 `json:"walletBalance"`
	ActiveMembers int64   `json:"activeMembers"`
	PendingOrders int64   `json:"pendingOrders"`
	MonthRecharge float64 `json:"monthRecharge"`
	MonthConsume  float64 `json:"monthConsume"`
}

// ClientOverviewData 统计当前租户 C 端经营数据。
func (s *Service) ClientOverviewData(ctx context.Context) (*ClientOverview, error) {
	cfg, err := s.tenantCfg(ctx)
	if err != nil {
		return nil, err
	}
	now := nowUTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	db := s.conn(ctx)
	out := &ClientOverview{Mode: cfg.ClientBillingMode}
	_ = db.Model(&ClientPlan{}).Where("status = ?", PlanActive).Count(&out.PlanCount).Error
	_ = db.Model(&ClientWallet{}).Count(&out.WalletCount).Error
	_ = db.Model(&ClientWallet{}).Select("COALESCE(SUM(balance),0)").Scan(&out.WalletBalance).Error
	_ = db.Model(&ClientSubscription{}).Where("status = ?", SubActive).Count(&out.ActiveMembers).Error
	_ = db.Model(&ClientOrder{}).Where("status = ?", OrderPending).Count(&out.PendingOrders).Error
	_ = db.Model(&ClientLedger{}).Where("type = ? AND created_at >= ?", ClientLedgerRecharge, start).
		Select("COALESCE(SUM(amount),0)").Scan(&out.MonthRecharge).Error
	_ = db.Model(&ClientLedger{}).Where("type = ? AND created_at >= ?", ClientLedgerConsume, start).
		Select("COALESCE(SUM(-amount),0)").Scan(&out.MonthConsume).Error
	out.WalletBalance = round4(out.WalletBalance)
	out.MonthRecharge = round4(out.MonthRecharge)
	out.MonthConsume = round4(out.MonthConsume)
	return out, nil
}

// capabilityLabel 返回能力的中文名称，用于余额明细说明。
func capabilityLabel(capability string) string {
	switch capability {
	case ai.CapChat:
		return "AI 对话"
	case ai.CapImage:
		return "图片生成"
	case ai.CapVideo:
		return "视频生成"
	case ai.CapMusic:
		return "音乐生成"
	case ai.CapTTS:
		return "语音合成"
	case ai.CapASR:
		return "语音识别"
	case ai.CapDigitalHuman:
		return "数字人视频"
	case ai.CapRealtimeDigitalHuman:
		return "实时数字人"
	}
	if strings.HasPrefix(capability, "app:") || strings.HasPrefix(capability, "app_") {
		return "应用消费"
	}
	return "AI 用量消费"
}

// usageRemark 生成余额明细说明：能力名称 + 模型，便于用户分辨消费用途。
func usageRemark(in ai.MeterInput) string {
	label := capabilityLabel(in.Capability)
	if model := strings.TrimSpace(in.Model); model != "" {
		return label + " · " + model
	}
	return label
}

// clientChargeTx 在事务内扣减 C 端钱包并写消费流水。
func (s *Service) clientChargeTx(tx *gorm.DB, userType, userID, tenantID, capability, requestID string, amount float64, remark string, now time.Time) error {
	res := tx.Model(&ClientWallet{}).Where("user_type = ? AND user_id = ? AND balance >= ?", userType, userID, amount).
		Updates(map[string]any{
			"balance":     gorm.Expr("balance - ?", amount),
			"total_spend": gorm.Expr("total_spend + ?", amount),
			"updated_at":  now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return core.AIQuota("余额不足，请充值后重试")
	}
	var fresh ClientWallet
	if err := tx.Where("user_type = ? AND user_id = ?", userType, userID).First(&fresh).Error; err != nil {
		return err
	}
	return tx.Create(&ClientLedger{
		TenantBase: database.TenantBase{TenantID: tenantID},
		ID:         core.NewID(), UserType: userType, UserID: userID, Type: ClientLedgerConsume,
		Amount: -amount, BalanceAfter: fresh.Balance, Capability: capability,
		RefType: "usage", RefID: requestID, Remark: remark, CreatedAt: now,
	}).Error
}

// clientRefundTx 在事务内退回 C 端钱包消费并写退款流水。
func (s *Service) clientRefundTx(tx *gorm.DB, row Usage, now time.Time) error {
	if err := tx.Model(&ClientWallet{}).Where("user_type = ? AND user_id = ?", row.UserType, row.UserID).
		Updates(map[string]any{
			"balance":     gorm.Expr("balance + ?", row.ClientCharge),
			"total_spend": gorm.Expr("total_spend - ?", row.ClientCharge),
			"updated_at":  now,
		}).Error; err != nil {
		return err
	}
	var fresh ClientWallet
	if err := tx.Where("user_type = ? AND user_id = ?", row.UserType, row.UserID).First(&fresh).Error; err != nil {
		return err
	}
	return tx.Create(&ClientLedger{
		TenantBase: database.TenantBase{TenantID: row.TenantID},
		ID:         core.NewID(), UserType: row.UserType, UserID: row.UserID, Type: ClientLedgerRefund,
		Amount: row.ClientCharge, BalanceAfter: fresh.Balance, Capability: row.Capability,
		RefType: "usage", RefID: row.RequestID, Remark: capabilityLabel(row.Capability) + "失败退回", CreatedAt: now,
	}).Error
}

// ensureClientPlanSeeds 为演示租户补齐默认 C 端会员套餐。
func (s *Service) ensureClientPlanSeeds(ctx context.Context, tenantID string) error {
	plans := []struct {
		plan     ClientPlan
		quota    map[string]float64
		features []string
	}{
		{
			plan:     ClientPlan{Code: "member-free", Name: "体验会员", Description: "新用户免费体验基础能力", Price: 0, PeriodDays: 30, Sort: 1},
			quota:    map[string]float64{"chat": 100, "image": 10},
			features: []string{"每月 10 万 tokens 对话额度", "每月 10 张图片"},
		},
		{
			plan:     ClientPlan{Code: "member-month", Name: "月度会员", Description: "适合日常创作的个人会员", Price: 29, PeriodDays: 30, Sort: 2},
			quota:    map[string]float64{"chat": 3000, "image": 200, "tts": 100},
			features: []string{"每月 300 万 tokens 对话额度", "每月 200 张图片", "10 万字符语音合成"},
		},
		{
			plan:     ClientPlan{Code: "member-year", Name: "年度会员", Description: "全年畅享，性价比更高", Price: 299, PeriodDays: 365, Sort: 3},
			quota:    map[string]float64{"chat": 50000, "image": 3000, "video": 1800, "tts": 2000},
			features: []string{"每月 5000 万 tokens 对话额度", "每月 3000 张图片", "30 分钟视频生成"},
		},
	}
	now := nowUTC()
	for _, seed := range plans {
		var count int64
		if err := s.conn(ctx).Model(&ClientPlan{}).Where("code = ?", seed.plan.Code).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		quotaJSON, _ := json.Marshal(seed.quota)
		featuresJSON, _ := json.Marshal(seed.features)
		row := seed.plan
		row.TenantBase = database.TenantBase{TenantID: tenantID}
		row.ID = core.NewID()
		row.QuotaJSON = string(quotaJSON)
		row.FeaturesJSON = string(featuresJSON)
		row.Status = PlanActive
		row.CreatedAt = now
		row.UpdatedAt = now
		if err := s.conn(ctx).Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

// RechargePoint 每日充值趋势点。
type RechargePoint struct {
	Date   string  `json:"date"`
	Amount float64 `json:"amount"`
	Count  int64   `json:"count"`
}

// ClientRechargeStats C 端用户充值统计与趋势。
type ClientRechargeStats struct {
	TodayAmount float64         `json:"todayAmount"`
	TodayCount  int64           `json:"todayCount"`
	MonthAmount float64         `json:"monthAmount"`
	MonthCount  int64           `json:"monthCount"`
	MonthUsers  int64           `json:"monthUsers"`
	TotalAmount float64         `json:"totalAmount"`
	TotalCount  int64           `json:"totalCount"`
	Trend       []RechargePoint `json:"trend"`
}

// ClientRechargeStats 统计 C 端用户已到账充值订单的金额、笔数与近 N 天趋势。
func (s *Service) ClientRechargeStats(ctx context.Context, days int) (*ClientRechargeStats, error) {
	if days <= 0 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	today := nowUTC().Truncate(24 * time.Hour)
	start := today.AddDate(0, 0, -(days - 1))
	monthStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)

	base := func() *gorm.DB {
		return s.conn(ctx).WithContext(ctx).Model(&ClientOrder{}).
			Where("kind = ? AND status = ?", OrderKindRecharge, OrderPaid)
	}
	type agg struct {
		Amount float64
		Count  int64
	}
	var month, total agg
	if err := base().Where("paid_at >= ?", monthStart).
		Select("COALESCE(SUM(amount),0) as amount, COUNT(*) as count").Scan(&month).Error; err != nil {
		return nil, core.Internal(err)
	}
	if err := base().
		Select("COALESCE(SUM(amount),0) as amount, COUNT(*) as count").Scan(&total).Error; err != nil {
		return nil, core.Internal(err)
	}
	var monthUsers int64
	if err := base().Where("paid_at >= ?", monthStart).
		Select("COUNT(DISTINCT user_id)").Scan(&monthUsers).Error; err != nil {
		return nil, core.Internal(err)
	}

	var rows []ClientOrder
	if err := base().Select("paid_at", "created_at", "amount").
		Where("paid_at >= ?", start).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	index := make(map[string]int, days)
	out := &ClientRechargeStats{MonthUsers: monthUsers, TotalAmount: round4(total.Amount), TotalCount: total.Count}
	out.MonthAmount = round4(month.Amount)
	out.MonthCount = month.Count
	out.Trend = make([]RechargePoint, days)
	for i := 0; i < days; i++ {
		date := start.AddDate(0, 0, i).Format("2006-01-02")
		out.Trend[i] = RechargePoint{Date: date}
		index[date] = i
	}
	for _, row := range rows {
		paidAt := row.CreatedAt
		if row.PaidAt != nil {
			paidAt = *row.PaidAt
		}
		idx, ok := index[paidAt.UTC().Format("2006-01-02")]
		if !ok {
			continue
		}
		point := &out.Trend[idx]
		point.Amount += row.Amount
		point.Count++
	}
	for i := range out.Trend {
		out.Trend[i].Amount = round4(out.Trend[i].Amount)
	}
	if len(out.Trend) > 0 {
		out.TodayAmount = out.Trend[len(out.Trend)-1].Amount
		out.TodayCount = out.Trend[len(out.Trend)-1].Count
	}
	return out, nil
}
