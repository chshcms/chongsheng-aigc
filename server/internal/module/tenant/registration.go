package tenant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// C 端注册方式。
const (
	RegisterTypePhone = "phone"
	RegisterTypeEmail = "email"
)

// 短信服务商。
const (
	SMSProviderAliyun  = "aliyun"
	SMSProviderTencent = "tencent"
	SMSProviderSmsbao  = "smsbao"
)

// SMTP 加密方式。
const (
	MailEncryptionSSL  = "ssl"
	MailEncryptionTLS  = "tls"
	MailEncryptionNone = "none"
)

// SMSConfigView 短信配置对外视图：密钥只回显是否已配置。
type SMSConfigView struct {
	Enabled            bool   `json:"enabled"`
	Provider           string `json:"provider"`
	AccessKeyID        string `json:"accessKeyId"`
	Region             string `json:"region"`
	SignName           string `json:"signName"`
	TemplateCode       string `json:"templateCode"`
	HasAccessKeySecret bool   `json:"hasAccessKeySecret"`
}

// MailConfigView 邮箱配置对外视图：密码只回显是否已配置。
type MailConfigView struct {
	Enabled     bool   `json:"enabled"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Encryption  string `json:"encryption"`
	Username    string `json:"username"`
	FromName    string `json:"fromName"`
	FromAddress string `json:"fromAddress"`
	HasPassword bool   `json:"hasPassword"`
}

// RegistrationConfigView 注册方式与消息发送配置。
type RegistrationConfigView struct {
	RegisterType  string         `json:"registerType"`
	AllowRegister bool           `json:"allowRegister"`
	SMS           SMSConfigView  `json:"sms"`
	Mail          MailConfigView `json:"mail"`
}

// SMSSaveInput 短信配置保存入参。
type SMSSaveInput struct {
	Enabled         bool
	Provider        string
	AccessKeyID     string
	AccessKeySecret string
	Region          string
	SignName        string
	TemplateCode    string
}

// MailSaveInput 邮箱配置保存入参。
type MailSaveInput struct {
	Enabled     bool
	Host        string
	Port        int
	Encryption  string
	Username    string
	Password    string
	FromName    string
	FromAddress string
}

// RegistrationConfigInput 注册与消息配置保存入参。
type RegistrationConfigInput struct {
	RegisterType  string
	AllowRegister *bool
	SMS           SMSSaveInput
	Mail          MailSaveInput
}

// currentSiteConfig 读取当前站点配置，并补默认注册方式。
func (s *Service) currentSiteConfig(ctx context.Context) (SiteConfig, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return SiteConfig{}, core.TenantRequired()
	}
	var t Tenant
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("id = ?", tc.ID).First(&t).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SiteConfig{}, core.NotFound("站点不存在")
		}
		return SiteConfig{}, core.Internal(err)
	}
	cfg := decodeSiteConfig(t.SiteConfigRaw)
	if cfg.RegisterType == "" {
		cfg.RegisterType = RegisterTypePhone
	}
	return cfg, nil
}

func toRegistrationView(cfg SiteConfig) *RegistrationConfigView {
	regType := cfg.RegisterType
	if regType == "" {
		regType = RegisterTypePhone
	}
	return &RegistrationConfigView{
		RegisterType:  regType,
		AllowRegister: cfg.AllowRegister,
		SMS: SMSConfigView{
			Enabled:            cfg.SMS.Enabled,
			Provider:           cfg.SMS.Provider,
			AccessKeyID:        cfg.SMS.AccessKeyID,
			Region:             cfg.SMS.Region,
			SignName:           cfg.SMS.SignName,
			TemplateCode:       cfg.SMS.TemplateCode,
			HasAccessKeySecret: cfg.SMS.SecretEnc != "",
		},
		Mail: MailConfigView{
			Enabled:     cfg.Mail.Enabled,
			Host:        cfg.Mail.Host,
			Port:        cfg.Mail.Port,
			Encryption:  cfg.Mail.Encryption,
			Username:    cfg.Mail.Username,
			FromName:    cfg.Mail.FromName,
			FromAddress: cfg.Mail.FromAddress,
			HasPassword: cfg.Mail.PasswordEnc != "",
		},
	}
}

// RegistrationConfig 返回当前站点的注册方式与消息发送配置。
func (s *Service) RegistrationConfig(ctx context.Context) (*RegistrationConfigView, error) {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return nil, err
	}
	return toRegistrationView(cfg), nil
}

// SaveRegistrationConfig 保存当前站点的注册方式与消息发送配置。
// 密钥字段留空表示保留已保存的值。
func (s *Service) SaveRegistrationConfig(ctx context.Context, in RegistrationConfigInput) (*RegistrationConfigView, error) {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return nil, err
	}
	regType := strings.TrimSpace(in.RegisterType)
	if regType == "" {
		regType = cfg.RegisterType
	}
	if regType != RegisterTypePhone && regType != RegisterTypeEmail {
		return nil, core.BadRequest("用户注册方式不合法")
	}
	cfg.RegisterType = regType
	if in.AllowRegister != nil {
		cfg.AllowRegister = *in.AllowRegister
	}

	cfg.SMS.Enabled = in.SMS.Enabled
	cfg.SMS.Provider = strings.TrimSpace(in.SMS.Provider)
	cfg.SMS.AccessKeyID = strings.TrimSpace(in.SMS.AccessKeyID)
	cfg.SMS.Region = strings.TrimSpace(in.SMS.Region)
	cfg.SMS.SignName = strings.TrimSpace(in.SMS.SignName)
	cfg.SMS.TemplateCode = strings.TrimSpace(in.SMS.TemplateCode)
	if secret := strings.TrimSpace(in.SMS.AccessKeySecret); secret != "" {
		enc, err := s.encryptSecret(secret)
		if err != nil {
			return nil, err
		}
		cfg.SMS.SecretEnc = enc
	}

	cfg.Mail.Enabled = in.Mail.Enabled
	cfg.Mail.Host = strings.TrimSpace(in.Mail.Host)
	cfg.Mail.Port = in.Mail.Port
	cfg.Mail.Encryption = strings.TrimSpace(in.Mail.Encryption)
	cfg.Mail.Username = strings.TrimSpace(in.Mail.Username)
	cfg.Mail.FromName = strings.TrimSpace(in.Mail.FromName)
	cfg.Mail.FromAddress = strings.TrimSpace(in.Mail.FromAddress)
	if password := strings.TrimSpace(in.Mail.Password); password != "" {
		enc, err := s.encryptSecret(password)
		if err != nil {
			return nil, err
		}
		cfg.Mail.PasswordEnc = enc
	}
	if cfg.Mail.Encryption == "" {
		cfg.Mail.Encryption = MailEncryptionSSL
	}
	if cfg.Mail.Port == 0 {
		cfg.Mail.Port = 465
	}

	if cfg.SMS.Enabled {
		if cfg.SMS.Provider == "" || cfg.SMS.AccessKeyID == "" || cfg.SMS.SecretEnc == "" ||
			cfg.SMS.SignName == "" || cfg.SMS.TemplateCode == "" {
			return nil, core.BadRequest("启用短信发送需填写服务商、AccessKeyId、AccessKeySecret、短信签名与模板编号")
		}
	}
	if cfg.Mail.Enabled {
		if cfg.Mail.Host == "" || cfg.Mail.Port <= 0 || cfg.Mail.Username == "" ||
			cfg.Mail.PasswordEnc == "" || cfg.Mail.FromAddress == "" {
			return nil, core.BadRequest("启用邮箱发送需填写 SMTP 服务器、端口、账号、密码与发件邮箱")
		}
	}

	tc := core.TenantFrom(ctx)
	raw, merr := json.Marshal(cfg)
	if merr != nil {
		return nil, core.Internal(merr)
	}
	if err := s.db.WithContext(core.WithPlatform(ctx)).Model(&Tenant{}).Where("id = ?", tc.ID).
		Updates(map[string]any{"site_config_json": string(raw), "updated_at": nowUTC()}).Error; err != nil {
		return nil, core.Internal(err)
	}
	return toRegistrationView(cfg), nil
}

// encryptSecret 加密敏感配置字段。
func (s *Service) encryptSecret(plain string) (string, error) {
	if s.cipher == nil {
		return "", core.Internal(errors.New("未配置加密组件，无法保存密钥"))
	}
	enc, err := s.cipher.Encrypt(plain)
	if err != nil {
		return "", core.Internal(err)
	}
	return enc, nil
}

// RegisterType 当前站点的 C 端注册方式，供注册流程校验。
func (s *Service) RegisterType(ctx context.Context) (string, error) {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return RegisterTypePhone, err
	}
	return cfg.RegisterType, nil
}
