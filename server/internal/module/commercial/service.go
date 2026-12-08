package commercial

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/app"
	"gorm.io/gorm"
)

// Service 商业授权服务：经平台代理调用官方市场的开放接口完成兑换与状态查询。
type Service struct {
	db     *gorm.DB
	market *app.Service
}

func NewService(db *gorm.DB, market *app.Service) *Service {
	return &Service{db: db, market: market}
}

// StatusView 本实例当前的商业授权状态。
type StatusView struct {
	Authorized   bool   `json:"authorized"`
	Permanent    bool   `json:"permanent"`
	ExpiresAt    string `json:"expiresAt"`
	Domain       string `json:"domain"`
	PublicKey    string `json:"publicKey"`
	Fingerprint  string `json:"fingerprint"`
	LicenseCount int    `json:"licenseCount"`
}

// Status 取最新一条有效授权作为本实例的授权状态；域名授权是否有效以市场为准。
func (s *Service) Status(ctx context.Context) (*StatusView, error) {
	var rows []License
	if err := s.db.WithContext(ctx).Order("created_at desc").Limit(100).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := &StatusView{LicenseCount: len(rows)}
	now := time.Now().UTC()
	for _, row := range rows {
		if row.Status != "active" {
			continue
		}
		if row.ExpiresAt != nil && !row.ExpiresAt.After(now) {
			continue
		}
		view.Authorized = true
		view.Permanent = row.ExpiresAt == nil
		view.Domain = row.Domain
		view.PublicKey = row.PublicKey
		view.Fingerprint = row.Fingerprint
		if row.ExpiresAt != nil {
			view.ExpiresAt = row.ExpiresAt.Local().Format("2006-01-02 15:04:05")
		}
		// 市场停用/过期域名授权后，本实例同步为未授权
		if row.Domain != "" {
			if authorized, ok := s.marketAuthorized(ctx, row.Domain); ok && !authorized {
				view.Authorized = false
			}
		}
		break
	}
	return view, nil
}

// marketAuthorized 查询市场侧的域名授权状态；ok=false 表示市场不可用（保持本地判断）。
func (s *Service) marketAuthorized(ctx context.Context, domain string) (authorized bool, ok bool) {
	res, err := s.market.ProxyMarket(ctx, http.MethodGet,
		"/api/open/commercial/summary?domain="+url.QueryEscape(domain), "", "", nil)
	if err != nil || res.StatusCode >= 300 {
		return false, false
	}
	var payload struct {
		Authorized bool `json:"authorized"`
	}
	if err := json.Unmarshal(res.Body, &payload); err != nil {
		return false, false
	}
	return payload.Authorized, true
}

// List 返回本实例已兑换的授权记录。
func (s *Service) List(ctx context.Context) ([]License, error) {
	var rows []License
	if err := s.db.WithContext(ctx).Order("created_at desc").Limit(100).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	return rows, nil
}

// Redeem 提交兑换码与授权域名，由市场完成校验、生成密钥并返回授权信息。
func (s *Service) Redeem(ctx context.Context, code, domain string) (*License, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	domain = strings.TrimSpace(domain)
	if code == "" {
		return nil, core.BadRequest("请输入兑换码")
	}
	if domain == "" {
		return nil, core.BadRequest("请输入授权域名")
	}

	body, _ := json.Marshal(map[string]string{"code": code, "domain": domain})
	res, err := s.market.ProxyMarket(ctx, http.MethodPost, "/api/open/commercial/redeem", "", "", body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		return nil, core.BadRequest(marketErrorText(res.Body))
	}

	var payload struct {
		OK      bool `json:"ok"`
		License struct {
			ID           string `json:"id"`
			PublicKey    string `json:"public_key"`
			PrivateKey   string `json:"private_key"`
			Fingerprint  string `json:"fingerprint"`
			Domain       string `json:"domain"`
			DurationDays int    `json:"duration_days"`
			StartedAt    string `json:"started_at"`
			ExpiresAt    string `json:"expires_at"`
			Permanent    bool   `json:"permanent"`
		} `json:"license"`
	}
	if err := json.Unmarshal(res.Body, &payload); err != nil || strings.TrimSpace(payload.License.PublicKey) == "" {
		return nil, core.BadRequest("应用市场返回的授权信息不完整")
	}

	now := time.Now().UTC()
	row := License{
		ID:           core.NewID(),
		LicenseNo:    payload.License.ID,
		PublicKey:    payload.License.PublicKey,
		PrivateKey:   payload.License.PrivateKey,
		Fingerprint:  payload.License.Fingerprint,
		Domain:       payload.License.Domain,
		DurationDays: payload.License.DurationDays,
		Status:       "active",
		RedeemCode:   code,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if row.Domain == "" {
		row.Domain = domain
	}
	if startedAt, ok := parseMarketTime(payload.License.StartedAt); ok {
		row.StartedAt = startedAt
	} else {
		row.StartedAt = now
	}
	if !payload.License.Permanent {
		if expiresAt, ok := parseMarketTime(payload.License.ExpiresAt); ok {
			row.ExpiresAt = &expiresAt
		}
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &row, nil
}

// Summary 透传市场的授权状态与最新产品动态；无授权时也能取到动态列表。
func (s *Service) Summary(ctx context.Context) (map[string]any, error) {
	path := "/api/open/commercial/summary"
	var latest License
	if err := s.db.WithContext(ctx).Order("created_at desc").Take(&latest).Error; err == nil && latest.Domain != "" {
		path += "?domain=" + url.QueryEscape(latest.Domain)
	}
	res, err := s.market.ProxyMarket(ctx, http.MethodGet, path, "", "", nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		return nil, core.BadRequest(marketErrorText(res.Body))
	}
	payload := map[string]any{}
	if err := json.Unmarshal(res.Body, &payload); err != nil {
		return nil, core.BadRequest("应用市场返回数据格式错误")
	}
	return payload, nil
}

// parseMarketTime 解析市场返回的时间字符串。
func parseMarketTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC(), true
		}
	}
	return time.Time{}, false
}

// marketErrorText 提取市场错误信息。
func marketErrorText(body []byte) string {
	var payload struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err == nil {
		if payload.Error != "" {
			return payload.Error
		}
		if payload.Message != "" {
			return payload.Message
		}
	}
	return "应用市场返回错误"
}
