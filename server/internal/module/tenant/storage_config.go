package tenant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
)

// 站点附件存储驱动。取值与 storage 包常量保持一致，前端按此切换凭证表单。
const (
	StorageDriverLocal = "local"
	StorageDriverMinIO = "minio"
	StorageDriverOSS   = "oss"
	StorageDriverCOS   = "cos"
	StorageDriverQiniu = "qiniu"
	StorageDriverFTP   = "ftp"
)

// StorageConfigView 附件存储配置对外视图：密钥只回显是否已配置，不返回明文。
type StorageConfigView struct {
	Driver        string `json:"driver"`
	Endpoint      string `json:"endpoint"`
	Region        string `json:"region"`
	Bucket        string `json:"bucket"`
	AccessKey     string `json:"accessKey"`
	HasSecret     bool   `json:"hasSecret"`
	UseSSL        bool   `json:"useSSL"`
	PublicBaseURL string `json:"publicBaseURL"`
	FTPHost       string `json:"ftpHost"`
	FTPPort       int    `json:"ftpPort"`
	FTPUser       string `json:"ftpUser"`
	HasFtpPass    bool   `json:"hasFtpPass"`
	FTPPrefix     string `json:"ftpPrefix"`
}

// StorageConfigInput 附件存储配置保存入参。密钥留空表示保留已保存的值。
type StorageConfigInput struct {
	Driver        string
	Endpoint      string
	Region        string
	Bucket        string
	AccessKey     string
	SecretKey     string
	UseSSL        bool
	PublicBaseURL string
	FTPHost       string
	FTPPort       int
	FTPUser       string
	FTPPass       string
	FTPPrefix     string
}

func toStorageConfigView(cfg SiteConfig) *StorageConfigView {
	s := cfg.Storage
	return &StorageConfigView{
		Driver:        s.Driver,
		Endpoint:      s.Endpoint,
		Region:        s.Region,
		Bucket:        s.Bucket,
		AccessKey:     s.AccessKey,
		HasSecret:     s.SecretEnc != "",
		UseSSL:        s.UseSSL,
		PublicBaseURL: s.PublicBaseURL,
		FTPHost:       s.FTPHost,
		FTPPort:       s.FTPPort,
		FTPUser:       s.FTPUser,
		HasFtpPass:    s.FtpPassEnc != "",
		FTPPrefix:     s.FTPPrefix,
	}
}

// StorageConfig 返回当前站点的附件存储配置。
func (s *Service) StorageConfig(ctx context.Context) (*StorageConfigView, error) {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return nil, err
	}
	return toStorageConfigView(cfg), nil
}

// SaveStorageConfig 保存当前站点的附件存储配置。
// 密钥字段留空表示保留已保存的值；切换驱动时清空已保存密钥，避免跨驱动串用。
func (s *Service) SaveStorageConfig(ctx context.Context, in StorageConfigInput) (*StorageConfigView, error) {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return nil, err
	}
	driver := strings.ToLower(strings.TrimSpace(in.Driver))
	switch driver {
	case "", StorageDriverLocal, StorageDriverMinIO, StorageDriverOSS, StorageDriverCOS, StorageDriverQiniu, StorageDriverFTP:
	default:
		return nil, core.BadRequest("不支持的存储驱动")
	}

	st := StorageConfig{
		Driver:        driver,
		Endpoint:      strings.TrimSpace(in.Endpoint),
		Region:        strings.TrimSpace(in.Region),
		Bucket:        strings.TrimSpace(in.Bucket),
		AccessKey:     strings.TrimSpace(in.AccessKey),
		UseSSL:        in.UseSSL,
		PublicBaseURL: strings.TrimSpace(in.PublicBaseURL),
		FTPHost:       strings.TrimSpace(in.FTPHost),
		FTPPort:       in.FTPPort,
		FTPUser:       strings.TrimSpace(in.FTPUser),
		FTPPrefix:     strings.TrimSpace(in.FTPPrefix),
	}
	// 同一驱动下保留已保存的密钥，仅当本次提交了明文才覆盖。
	if cfg.Storage.Driver == driver {
		st.SecretEnc = cfg.Storage.SecretEnc
		st.FtpPassEnc = cfg.Storage.FtpPassEnc
	}
	if secret := strings.TrimSpace(in.SecretKey); secret != "" {
		enc, err := s.encryptSecret(secret)
		if err != nil {
			return nil, err
		}
		st.SecretEnc = enc
	}
	if pass := strings.TrimSpace(in.FTPPass); pass != "" {
		enc, err := s.encryptSecret(pass)
		if err != nil {
			return nil, err
		}
		st.FtpPassEnc = enc
	}
	if err := validateStorageConfig(st); err != nil {
		return nil, err
	}

	cfg.Storage = st
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return nil, core.TenantRequired()
	}
	raw, merr := json.Marshal(cfg)
	if merr != nil {
		return nil, core.Internal(merr)
	}
	if err := s.db.WithContext(core.WithPlatform(ctx)).Model(&Tenant{}).Where("id = ?", tc.ID).
		Updates(map[string]any{"site_config_json": string(raw), "updated_at": nowUTC()}).Error; err != nil {
		return nil, core.Internal(err)
	}
	return toStorageConfigView(cfg), nil
}

// validateStorageConfig 按驱动校验必填项，避免保存残缺配置导致运行时构造失败。
func validateStorageConfig(st StorageConfig) error {
	switch st.Driver {
	case "", StorageDriverLocal:
		return nil
	case StorageDriverMinIO:
		if st.Endpoint == "" || st.Bucket == "" || st.AccessKey == "" || st.SecretEnc == "" {
			return core.BadRequest("MinIO 存储需填写 Endpoint、Bucket、AccessKey 与 SecretKey")
		}
	case StorageDriverOSS:
		// 阿里云 OSS 只需访问域名、Bucket 与 AccessKey 凭证，无需单独配置 Region。
		if st.Endpoint == "" || st.Bucket == "" || st.AccessKey == "" || st.SecretEnc == "" {
			return core.BadRequest("阿里云 OSS 需填写访问域名、Bucket、AccessKeyId 与 AccessKeySecret")
		}
	case StorageDriverCOS, StorageDriverQiniu:
		if st.Region == "" || st.Bucket == "" || st.AccessKey == "" || st.SecretEnc == "" {
			return core.BadRequest("云对象存储需填写 Region、Bucket、AccessKey 与 SecretKey")
		}
	case StorageDriverFTP:
		if st.FTPHost == "" || st.FTPUser == "" || st.FtpPassEnc == "" || st.PublicBaseURL == "" {
			return core.BadRequest("FTP 存储需填写主机、账号、密码与公网访问地址")
		}
		if st.FTPPort < 0 || st.FTPPort > 65535 {
			return core.BadRequest("FTP 端口需在 0-65535 之间")
		}
	}
	return nil
}

// ResolveStorage 解析当前站点的运行时存储配置（含解密后的明文密钥，仅在内存中使用）。
// 未配置驱动时返回空配置，由存储 Manager 回退到全局默认存储；站点上下文缺失时同样回退，不阻断上传。
func (s *Service) ResolveStorage(ctx context.Context) (storage.Config, error) {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return storage.Config{}, nil
	}
	st := cfg.Storage
	if strings.TrimSpace(st.Driver) == "" {
		return storage.Config{}, nil
	}
	runtime := storage.Config{
		Driver:        st.Driver,
		Endpoint:      st.Endpoint,
		Region:        st.Region,
		Bucket:        st.Bucket,
		AccessKey:     st.AccessKey,
		UseSSL:        st.UseSSL,
		PublicBaseURL: st.PublicBaseURL,
		FTPHost:       st.FTPHost,
		FTPPort:       st.FTPPort,
		FTPUser:       st.FTPUser,
		FTPPrefix:     st.FTPPrefix,
	}
	if st.SecretEnc != "" {
		secret, derr := s.decryptOptionalSecret(st.SecretEnc)
		if derr != nil {
			return storage.Config{}, derr
		}
		runtime.SecretKey = secret
	}
	if st.FtpPassEnc != "" {
		pass, derr := s.decryptOptionalSecret(st.FtpPassEnc)
		if derr != nil {
			return storage.Config{}, derr
		}
		runtime.FTPPass = pass
	}
	return runtime, nil
}

// decryptOptionalSecret 解密可选密钥字段；空值返回空串不报错。
func (s *Service) decryptOptionalSecret(enc string) (string, error) {
	if strings.TrimSpace(enc) == "" {
		return "", nil
	}
	if s.cipher == nil {
		return "", core.Internal(fmt.Errorf("未配置加密组件，无法解密存储密钥"))
	}
	plain, err := s.cipher.Decrypt(enc)
	if err != nil {
		return "", core.Internal(err)
	}
	return plain, nil
}
