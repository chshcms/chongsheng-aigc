package billing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

const paymentSettingID = "default"

// PaymentSetting 平台收款渠道配置（单行存储，敏感字段 AES-GCM 加密）。
type PaymentSetting struct {
	ID        string    `gorm:"column:id;size:64;primaryKey" json:"id"`
	ConfigEnc string    `gorm:"column:config_enc;type:text" json:"-"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (PaymentSetting) TableName() string { return "billing_payment_setting" }

// 支付宝下单接口：自动适应（默认，电脑用电脑网站、手机用手机网站）/ 当面付 / 电脑网站 / 手机网站。
const (
	AlipayMethodAuto = "auto"
	AlipayMethodFace = "face"
	AlipayMethodPage = "page"
	AlipayMethodWap  = "wap"
)

// PaymentChannelConfig 单个收款渠道的配置项。
type PaymentChannelConfig struct {
	Enabled      bool   `json:"enabled"`
	Method       string `json:"method"`
	AppID        string `json:"appId"`
	MchID        string `json:"mchId"`
	PrivateKey   string `json:"privateKey"`
	PublicKey    string `json:"publicKey"`
	APIKey       string `json:"apiKey"`
	CertSerialNo string `json:"certSerialNo"`
}

// PaymentConfig 平台收款渠道配置。
type PaymentConfig struct {
	Alipay PaymentChannelConfig `json:"alipay"`
	Wechat PaymentChannelConfig `json:"wechat"`
}

// PaymentChannelView 脱敏后的渠道配置：密钥只回显是否已配置。
type PaymentChannelView struct {
	Enabled       bool   `json:"enabled"`
	Method        string `json:"method"`
	AppID         string `json:"appId"`
	MchID         string `json:"mchId"`
	PublicKey     string `json:"publicKey"`
	CertSerialNo  string `json:"certSerialNo"`
	HasPrivateKey bool   `json:"hasPrivateKey"`
	HasAPIKey     bool   `json:"hasApiKey"`
}

// PaymentConfigView 平台后台可见的收款配置。
type PaymentConfigView struct {
	Alipay PaymentChannelView `json:"alipay"`
	Wechat PaymentChannelView `json:"wechat"`
}

func toPaymentChannelView(cfg PaymentChannelConfig) PaymentChannelView {
	return PaymentChannelView{
		Enabled:       cfg.Enabled,
		Method:        cfg.Method,
		AppID:         cfg.AppID,
		MchID:         cfg.MchID,
		PublicKey:     cfg.PublicKey,
		CertSerialNo:  cfg.CertSerialNo,
		HasPrivateKey: cfg.PrivateKey != "",
		HasAPIKey:     cfg.APIKey != "",
	}
}

// loadPaymentConfig 按配置 ID 读取已保存的收款配置（未配置时返回空配置）。
func (s *Service) loadPaymentConfig(ctx context.Context, settingID string) (PaymentConfig, error) {
	cfg, _, err := s.loadPaymentConfigWithVersion(ctx, settingID)
	return cfg, err
}

// loadPaymentConfigWithVersion 同时返回配置版本摘要，用于把交易绑定到下单时的配置。
func (s *Service) loadPaymentConfigWithVersion(ctx context.Context, settingID string) (PaymentConfig, string, error) {
	if strings.TrimSpace(settingID) == "" {
		settingID = paymentSettingID
	}
	var row PaymentSetting
	err := s.db.WithContext(ctx).Where("id = ?", settingID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return PaymentConfig{}, "", nil
	}
	if err != nil {
		return PaymentConfig{}, "", core.Internal(err)
	}
	sum := sha256.Sum256([]byte(row.ConfigEnc))
	version := hex.EncodeToString(sum[:8])
	if row.ConfigEnc == "" || s.cipher == nil {
		return PaymentConfig{}, version, nil
	}
	raw, derr := s.cipher.Decrypt(row.ConfigEnc)
	if derr != nil {
		return PaymentConfig{}, version, core.Internal(derr)
	}
	var cfg PaymentConfig
	if uerr := json.Unmarshal([]byte(raw), &cfg); uerr != nil {
		return PaymentConfig{}, version, core.Internal(uerr)
	}
	return cfg, version, nil
}

// channelReady 判断某个在线渠道的配置是否完整可用。
func channelReady(cfg PaymentConfig, channel string) bool {
	switch channel {
	case OrderChannelAlipay:
		return cfg.Alipay.Enabled && cfg.Alipay.AppID != "" && cfg.Alipay.PrivateKey != ""
	case OrderChannelWechat:
		return cfg.Wechat.Enabled && cfg.Wechat.AppID != "" && cfg.Wechat.MchID != "" &&
			cfg.Wechat.PrivateKey != "" && cfg.Wechat.CertSerialNo != ""
	}
	return false
}

// resolvePaymentSetting 为订单选择收款主体：站点独立收款启用时优先站点配置，否则使用平台代收配置。
func (s *Service) resolvePaymentSetting(ctx context.Context, tenantID, channel string) (string, string, error) {
	if strings.TrimSpace(tenantID) != "" {
		sid := tenantPaymentSettingID(tenantID)
		cfg, version, err := s.loadPaymentConfigWithVersion(ctx, sid)
		if err != nil {
			return "", "", err
		}
		if channelReady(cfg, channel) {
			return sid, version, nil
		}
	}
	cfg, version, err := s.loadPaymentConfigWithVersion(ctx, paymentSettingID)
	if err != nil {
		return "", "", err
	}
	if channelReady(cfg, channel) {
		return paymentSettingID, version, nil
	}
	return paymentSettingID, version, nil
}

// PaymentConfigView 返回平台脱敏后的收款渠道配置。
func (s *Service) PaymentConfigView(ctx context.Context) (PaymentConfigView, error) {
	return s.paymentConfigView(ctx, paymentSettingID)
}

func (s *Service) paymentConfigView(ctx context.Context, settingID string) (PaymentConfigView, error) {
	cfg, err := s.loadPaymentConfig(ctx, settingID)
	if err != nil {
		return PaymentConfigView{}, err
	}
	alipay := cfg.Alipay
	if alipay.Method == "" {
		alipay.Method = AlipayMethodAuto
	}
	return PaymentConfigView{
		Alipay: toPaymentChannelView(alipay),
		Wechat: toPaymentChannelView(cfg.Wechat),
	}, nil
}

// tenantPaymentSettingID 租户收款配置使用独立的一行存储，避免与平台配置互相覆盖。
func tenantPaymentSettingID(tenantID string) string { return "tenant:" + tenantID }

// TenantPaymentConfigView 返回当前站点脱敏后的收款渠道配置。
func (s *Service) TenantPaymentConfigView(ctx context.Context) (PaymentConfigView, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return PaymentConfigView{}, core.TenantRequired()
	}
	return s.paymentConfigView(ctx, tenantPaymentSettingID(tc.ID))
}

// SaveTenantPaymentConfig 保存当前站点收款渠道配置。
func (s *Service) SaveTenantPaymentConfig(ctx context.Context, in PaymentConfig) (PaymentConfigView, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return PaymentConfigView{}, core.TenantRequired()
	}
	return s.savePaymentConfig(ctx, tenantPaymentSettingID(tc.ID), in)
}

// SavePaymentConfig 保存平台收款渠道配置；密钥留空表示保留已保存的值。
func (s *Service) SavePaymentConfig(ctx context.Context, in PaymentConfig) (PaymentConfigView, error) {
	return s.savePaymentConfig(ctx, paymentSettingID, in)
}

func (s *Service) savePaymentConfig(ctx context.Context, settingID string, in PaymentConfig) (PaymentConfigView, error) {
	if s.cipher == nil {
		return PaymentConfigView{}, core.Internal(errors.New("未配置加密组件，无法保存收款接口密钥"))
	}
	old, err := s.loadPaymentConfig(ctx, settingID)
	if err != nil {
		return PaymentConfigView{}, err
	}
	mergePaymentChannel(&old.Alipay, in.Alipay)
	mergePaymentChannel(&old.Wechat, in.Wechat)
	switch old.Alipay.Method {
	case "":
		old.Alipay.Method = AlipayMethodAuto
	case AlipayMethodAuto, AlipayMethodFace, AlipayMethodPage, AlipayMethodWap:
	default:
		return PaymentConfigView{}, core.BadRequest("支付宝下单接口不合法")
	}
	if old.Alipay.Enabled && (old.Alipay.AppID == "" || old.Alipay.PrivateKey == "") {
		return PaymentConfigView{}, core.BadRequest("启用支付宝收款需填写 AppID 与应用私钥")
	}
	if old.Wechat.Enabled && (old.Wechat.MchID == "" || old.Wechat.APIKey == "") {
		return PaymentConfigView{}, core.BadRequest("启用微信收款需填写商户号与 API 密钥")
	}
	raw, merr := json.Marshal(old)
	if merr != nil {
		return PaymentConfigView{}, core.Internal(merr)
	}
	enc, cerr := s.cipher.Encrypt(string(raw))
	if cerr != nil {
		return PaymentConfigView{}, core.Internal(cerr)
	}
	now := nowUTC()
	db := s.db.WithContext(ctx)
	var row PaymentSetting
	err = db.Where("id = ?", settingID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = PaymentSetting{ID: settingID}
	} else if err != nil {
		return PaymentConfigView{}, core.Internal(err)
	}
	row.ConfigEnc = enc
	row.UpdatedAt = now
	if err := db.Save(&row).Error; err != nil {
		return PaymentConfigView{}, core.Internal(err)
	}
	return s.paymentConfigView(ctx, settingID)
}

// mergePaymentChannel 合并渠道配置：敏感字段留空时沿用已保存值。
func mergePaymentChannel(old *PaymentChannelConfig, in PaymentChannelConfig) {
	in.AppID = strings.TrimSpace(in.AppID)
	in.MchID = strings.TrimSpace(in.MchID)
	in.PublicKey = strings.TrimSpace(in.PublicKey)
	in.CertSerialNo = strings.TrimSpace(in.CertSerialNo)
	if strings.TrimSpace(in.PrivateKey) == "" {
		in.PrivateKey = old.PrivateKey
	}
	if strings.TrimSpace(in.APIKey) == "" {
		in.APIKey = old.APIKey
	}
	*old = in
}
