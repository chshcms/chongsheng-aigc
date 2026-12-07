package plugin

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Quota 插件每日调用额度（租户 + 插件维度）。
type Quota struct {
	TenantID string `gorm:"column:tenant_id;size:32;primaryKey" json:"tenantId"`
	AppCode  string `gorm:"column:app_code;size:64;primaryKey" json:"appCode"`
	Day      string `gorm:"column:day;size:10;primaryKey" json:"day"`
	Calls    int64  `gorm:"column:calls;not null;default:0" json:"calls"`
}

func (Quota) TableName() string { return "plugin_quota" }

// TenantField 实现 database.TenantScoped。
func (Quota) TenantField() string { return "tenant_id" }

func quotaDay(now time.Time) string { return now.UTC().Format("2006-01-02") }

// ConsumeQuota 原子累加调用次数；limit <= 0 表示不限量。
func ConsumeQuota(ctx context.Context, db *gorm.DB, appCode string, limit, calls int64) (int64, int64, error) {
	if calls <= 0 {
		calls = 1
	}
	if limit <= 0 {
		return 0, 0, nil
	}
	row := Quota{AppCode: appCode, Day: quotaDay(time.Now())}
	var used int64
	err := database.Scoped(ctx, db).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "app_code"}, {Name: "day"}},
			DoUpdates: clause.Assignments(map[string]any{"calls": gorm.Expr("calls + ?", calls)}),
		}).Create(&Quota{
			TenantID: tenantID(ctx),
			AppCode:  appCode, Day: row.Day, Calls: calls,
		}).Error; err != nil {
			return err
		}
		if err := tx.Where("app_code = ? AND day = ?", appCode, row.Day).First(&row).Error; err != nil {
			return err
		}
		if row.Calls > limit {
			return core.NewError(core.CodeAIQuota, "应用调用额度已用尽", http.StatusTooManyRequests)
		}
		used = row.Calls
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return used, limit, nil
}

func tenantID(ctx context.Context) string {
	if tc := core.TenantFrom(ctx); tc != nil {
		return tc.ID
	}
	return ""
}

// SignToken 为插件签发 Host API 访问令牌。
func SignToken(secret, tenantID, appCode string, expiry time.Time) string {
	payload := strings.Join([]string{tenantID, appCode, strconv.FormatInt(expiry.Unix(), 10)}, "\n")
	sig := hmacSHA256(secret, payload)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + sig
}

// VerifyToken 校验令牌：签名、租户、应用与有效期。
func VerifyToken(secret, token, tenantID, appCode string) error {
	raw, sig, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok {
		return core.Unauthorized("插件令牌缺失")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return core.Unauthorized("插件令牌不合法")
	}
	payload := string(payloadBytes)
	expected := hmacSHA256(secret, payload)
	if !hmac.Equal([]byte(strings.ToLower(sig)), []byte(expected)) {
		return core.Unauthorized("插件令牌签名错误")
	}
	parts := strings.Split(payload, "\n")
	if len(parts) != 3 {
		return core.Unauthorized("插件令牌不合法")
	}
	if parts[0] != tenantID {
		return core.Forbidden("插件令牌与租户不匹配")
	}
	if parts[1] != appCode {
		return core.Forbidden("插件令牌与应用不匹配")
	}
	exp, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return core.Unauthorized("插件令牌不合法")
	}
	if time.Now().Unix() > exp {
		return core.Unauthorized("插件令牌已过期")
	}
	return nil
}

func hmacSHA256(secret, payload string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}
