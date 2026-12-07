package tenant

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// 小程序虚拟支付环境。
const (
	MiniAppEnvProd    = "prod"
	MiniAppEnvSandbox = "sandbox"
)

// 小程序上传结果状态。
const (
	MiniAppUploadSuccess = "success"
	MiniAppUploadFailed  = "failed"
)

var miniAppVersionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,31}$`)

// MiniAppSetting 站点小程序配置（配置加密存储，上传版本信息明文存储）。
type MiniAppSetting struct {
	TenantID         string     `gorm:"column:tenant_id;size:26;primaryKey" json:"-"`
	ConfigEnc        string     `gorm:"column:config_enc;type:text" json:"-"`
	CurrentVersion   string     `gorm:"column:current_version;size:64" json:"currentVersion"`
	LastUploadAt     *time.Time `gorm:"column:last_upload_at" json:"lastUploadAt"`
	LastUploadDesc   string     `gorm:"column:last_upload_desc;size:255" json:"lastUploadDesc"`
	LastUploadStatus string     `gorm:"column:last_upload_status;size:32" json:"lastUploadStatus"`
	LastUploadError  string     `gorm:"column:last_upload_error;type:text" json:"lastUploadError"`
	UpdatedAt        time.Time  `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (MiniAppSetting) TableName() string { return "tenant_miniapp_setting" }

// MiniAppRelease 小程序上传记录。
type MiniAppRelease struct {
	ID          string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	TenantID    string    `gorm:"column:tenant_id;size:26;index" json:"-"`
	Version     string    `gorm:"column:version;size:64" json:"version"`
	Description string    `gorm:"column:description;size:255" json:"description"`
	Status      string    `gorm:"column:status;size:32" json:"status"`
	Error       string    `gorm:"column:error;type:text" json:"error"`
	CreatedAt   time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (MiniAppRelease) TableName() string { return "tenant_miniapp_release" }

// MiniAppTemplate 订阅消息模板。
type MiniAppTemplate struct {
	Name       string `json:"name"`
	TemplateID string `json:"templateId"`
	Enabled    bool   `json:"enabled"`
}

// MiniAppVirtualPay 虚拟支付参数。
type MiniAppVirtualPay struct {
	Enabled bool   `json:"enabled"`
	OfferID string `json:"offerId"`
	Env     string `json:"env"`
	AppKey  string `json:"appKey"`
}

// MiniAppQuota 套餐内某能力的每月额度。
type MiniAppQuota struct {
	Key     string `json:"key"`
	Enabled bool   `json:"enabled"`
	Amount  int    `json:"amount"`
}

// MiniAppQuotaPrice 能力价目，取自财务管理-价目配置（元/额度单位）。
type MiniAppQuotaPrice struct {
	Key     string  `json:"key"`
	Inbound float64 `json:"inbound"`
	Retail  float64 `json:"retail"`
}

// 支持配置额度的能力，顺序即前台展示顺序。
var miniAppQuotaOrder = []string{
	"chat", "image", "video", "tts", "asr",
	"audio", "embedding", "rerank", "music",
}

// 支持配置额度的能力。
var miniAppQuotaKeys = map[string]bool{
	"chat": true, "image": true, "video": true, "tts": true, "asr": true,
	"audio": true, "embedding": true, "rerank": true, "music": true,
}

// MiniAppPackage 虚拟支付套餐：填写会员天数即为会员套餐（可同时赠送余额/额度），未填天数则为余额充值。
type MiniAppPackage struct {
	Name        string         `json:"name"`
	ProductID   string         `json:"productId"`
	Price       int            `json:"price"`
	Quotas      []MiniAppQuota `json:"quotas"`
	Balance     int            `json:"balance"`
	Days        int            `json:"days"`
	Description string         `json:"description"`
	Enabled     bool           `json:"enabled"`
}

// MiniAppConfig 小程序配置（含密钥，落库前整体加密）。
type MiniAppConfig struct {
	AppID            string            `json:"appId"`
	AppSecret        string            `json:"appSecret"`
	UploadKeyName    string            `json:"uploadKeyName"`
	UploadKeyContent string            `json:"uploadKeyContent"`
	CertName         string            `json:"certName"`
	CertContent      string            `json:"certContent"`
	Templates        []MiniAppTemplate `json:"templates"`
	VirtualPay       MiniAppVirtualPay `json:"virtualPay"`
	Packages         []MiniAppPackage  `json:"packages"`
	ClearUploadKey   bool              `json:"clearUploadKey"`
	ClearCert        bool              `json:"clearCert"`
}

// MiniAppVirtualPayView 虚拟支付参数脱敏视图。
type MiniAppVirtualPayView struct {
	Enabled   bool   `json:"enabled"`
	OfferID   string `json:"offerId"`
	Env       string `json:"env"`
	HasAppKey bool   `json:"hasAppKey"`
}

// MiniAppConfigView 小程序配置脱敏视图。
type MiniAppConfigView struct {
	AppID         string                `json:"appId"`
	HasAppSecret  bool                  `json:"hasAppSecret"`
	HasUploadKey  bool                  `json:"hasUploadKey"`
	UploadKeyName string                `json:"uploadKeyName"`
	CertName      string                `json:"certName"`
	HasCert       bool                  `json:"hasCert"`
	Templates     []MiniAppTemplate     `json:"templates"`
	VirtualPay    MiniAppVirtualPayView `json:"virtualPay"`
	Packages      []MiniAppPackage      `json:"packages"`
	QuotaPrices   []MiniAppQuotaPrice   `json:"quotaPrices"`
}

// MiniAppVersionView 小程序版本与上传状态。
type MiniAppVersionView struct {
	CurrentVersion   string           `json:"currentVersion"`
	LatestVersion    string           `json:"latestVersion"`
	SourceVersion    string           `json:"sourceVersion"`
	HasUpdate        bool             `json:"hasUpdate"`
	ProjectReady     bool             `json:"projectReady"`
	LatestBuildAt    *time.Time       `json:"latestBuildAt"`
	LastUploadAt     *time.Time       `json:"lastUploadAt"`
	LastUploadDesc   string           `json:"lastUploadDesc"`
	LastUploadStatus string           `json:"lastUploadStatus"`
	LastUploadError  string           `json:"lastUploadError"`
	Releases         []MiniAppRelease `json:"releases"`
}

// MiniAppPublishInput 一键发布上传入参。
type MiniAppPublishInput struct {
	Version     string `json:"version"`
	Description string `json:"description"`
}

// 平台级小程序配置项。
const SettingMiniAppLatestVersion = "miniapp_latest_version"

// MiniAppGlobalSettings 平台级小程序配置：最新版本与构建产物状态。
type MiniAppGlobalSettings struct {
	LatestVersion string     `json:"latestVersion"`
	ProjectReady  bool       `json:"projectReady"`
	LatestBuildAt *time.Time `json:"latestBuildAt"`
}

// miniAppProjectPath 小程序构建产物目录，仅由服务器环境变量决定，不向租户暴露。
func defaultMiniAppProjectPath() string {
	if v := strings.TrimSpace(os.Getenv("CS_MINIPROGRAM_PROJECT_PATH")); v != "" {
		return v
	}
	return filepath.Join("..", "web", "apps", "uni", "dist", "build", "mp-weixin")
}

// miniAppSourcePath 小程序源码目录，仅开发环境用于读取 manifest 版本号。
func defaultMiniAppSourcePath() string {
	if v := strings.TrimSpace(os.Getenv("CS_MINIPROGRAM_SOURCE_PATH")); v != "" {
		return v
	}
	return filepath.Join("..", "web", "apps", "uni")
}

// MiniAppGlobalSettings 读取平台级小程序配置，构建产物目录固定由服务器决定。
func (s *Service) MiniAppGlobalSettings(ctx context.Context) (MiniAppGlobalSettings, error) {
	out := MiniAppGlobalSettings{}
	var row Setting
	err := s.db.WithContext(core.WithPlatform(ctx)).Where(map[string]interface{}{"key": SettingMiniAppLatestVersion}).First(&row).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return out, core.Internal(err)
	}
	out.LatestVersion = strings.TrimSpace(row.Value)
	out.ProjectReady, out.LatestBuildAt = miniAppBuildInfo(normalizeMiniAppPath(defaultMiniAppProjectPath()))
	return out, nil
}

// SaveMiniAppGlobalSettings 保存平台级小程序配置。
func (s *Service) SaveMiniAppGlobalSettings(ctx context.Context, in MiniAppGlobalSettings) (MiniAppGlobalSettings, error) {
	latest := strings.TrimSpace(in.LatestVersion)
	if latest != "" && !miniAppVersionPattern.MatchString(latest) {
		return MiniAppGlobalSettings{}, core.BadRequest("最新版本号需为 1-32 位字母、数字或 ._-")
	}
	row := Setting{Key: SettingMiniAppLatestVersion, Value: latest, UpdatedAt: nowUTC()}
	if err := s.db.WithContext(core.WithPlatform(ctx)).Save(&row).Error; err != nil {
		return MiniAppGlobalSettings{}, core.Internal(err)
	}
	return s.MiniAppGlobalSettings(ctx)
}

// miniAppQuotaPriceRow 财务管理-价目配置的读取结构。
type miniAppQuotaPriceRow struct {
	Capability   string  `gorm:"column:capability"`
	Model        string  `gorm:"column:model"`
	InboundPrice float64 `gorm:"column:inbound_price"`
	RetailPrice  float64 `gorm:"column:retail_price"`
}

// miniAppQuotaPrices 从财务管理-价目配置读取各能力进件价与建议零售价，优先默认模型价目。
func (s *Service) miniAppQuotaPrices(ctx context.Context) ([]MiniAppQuotaPrice, error) {
	var rows []miniAppQuotaPriceRow
	err := s.db.WithContext(core.WithPlatform(ctx)).
		Table("billing_price_item").
		Select("capability, model, inbound_price, suggest_price AS retail_price").
		Where("tenant_id = ? AND status = ? AND variant = ?", "", "active", "").
		Where("capability IN ?", miniAppQuotaOrder).
		Order("capability asc, model asc").
		Find(&rows).Error
	if err != nil {
		// 价目表缺失或不可用时按未配置处理，不影响小程序配置读写。
		rows = nil
	}
	picked := make(map[string]miniAppQuotaPriceRow, len(rows))
	for _, row := range rows {
		current, ok := picked[row.Capability]
		if !ok || (current.Model != "" && row.Model == "") {
			picked[row.Capability] = row
		}
	}
	out := make([]MiniAppQuotaPrice, 0, len(miniAppQuotaOrder))
	for _, key := range miniAppQuotaOrder {
		row := picked[key]
		out = append(out, MiniAppQuotaPrice{
			Key:     key,
			Inbound: math.Round(row.InboundPrice*10000) / 10000,
			Retail:  math.Round(row.RetailPrice*10000) / 10000,
		})
	}
	return out, nil
}

// 小程序构建产物压缩包大小上限。
const miniAppPackageMaxSize = 300 << 20

// UploadMiniAppPackage 上传构建产物 zip，解压覆盖固定构建目录。
func (s *Service) UploadMiniAppPackage(ctx context.Context, file *multipart.FileHeader) (MiniAppGlobalSettings, error) {
	if file == nil {
		return MiniAppGlobalSettings{}, core.BadRequest("请选择构建产物压缩包")
	}
	if file.Size <= 0 || file.Size > miniAppPackageMaxSize {
		return MiniAppGlobalSettings{}, core.BadRequest("压缩包大小需在 300MB 以内")
	}
	if strings.ToLower(filepath.Ext(file.Filename)) != ".zip" {
		return MiniAppGlobalSettings{}, core.BadRequest("仅支持 zip 格式的构建产物")
	}
	src, err := file.Open()
	if err != nil {
		return MiniAppGlobalSettings{}, core.BadRequest("读取压缩包失败")
	}
	defer src.Close()

	target := normalizeMiniAppPath(defaultMiniAppProjectPath())
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return MiniAppGlobalSettings{}, core.Internal(err)
	}
	tmp, err := os.MkdirTemp(parent, ".miniapp-upload-*")
	if err != nil {
		return MiniAppGlobalSettings{}, core.Internal(err)
	}
	defer os.RemoveAll(tmp)

	zipPath := filepath.Join(tmp, "package.zip")
	dst, err := os.Create(zipPath)
	if err != nil {
		return MiniAppGlobalSettings{}, core.Internal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return MiniAppGlobalSettings{}, core.BadRequest("保存压缩包失败")
	}
	dst.Close()

	root := filepath.Join(tmp, "build")
	if err := extractMiniAppZip(zipPath, root); err != nil {
		return MiniAppGlobalSettings{}, core.BadRequest(err.Error())
	}
	// 兼容压缩包里带一层目录的情况。
	if _, statErr := os.Stat(filepath.Join(root, "app.json")); statErr != nil {
		if entries, e := os.ReadDir(root); e == nil && len(entries) == 1 && entries[0].IsDir() {
			root = filepath.Join(root, entries[0].Name())
		}
	}
	if _, statErr := os.Stat(filepath.Join(root, "app.json")); statErr != nil {
		return MiniAppGlobalSettings{}, core.BadRequest("压缩包内未找到 app.json，请上传微信小程序构建产物")
	}
	if err := os.RemoveAll(target); err != nil {
		return MiniAppGlobalSettings{}, core.Internal(err)
	}
	if err := os.Rename(root, target); err != nil {
		return MiniAppGlobalSettings{}, core.Internal(fmt.Errorf("替换构建产物失败: %w", err))
	}
	return s.MiniAppGlobalSettings(ctx)
}

// extractMiniAppZip 解压构建产物，拒绝路径穿越与系统垃圾文件。
func extractMiniAppZip(zipPath, dest string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return errors.New("压缩包解析失败")
	}
	defer r.Close()
	base := filepath.Clean(dest)
	for _, f := range r.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		name = strings.TrimPrefix(name, "./")
		if strings.HasPrefix(name, "__MACOSX/") || name == ".DS_Store" {
			continue
		}
		clean := filepath.Clean(name)
		if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
			continue
		}
		target := filepath.Join(base, clean)
		if target != base && !strings.HasPrefix(target, base+string(os.PathSeparator)) {
			return errors.New("压缩包包含非法路径")
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func normalizeMiniAppPath(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	if abs, err := filepath.Abs(value); err == nil {
		return abs
	}
	return value
}

func (s *Service) loadMiniAppSetting(ctx context.Context, tenantID string) (*MiniAppSetting, error) {
	var row MiniAppSetting
	err := s.db.WithContext(core.WithPlatform(ctx)).Where("tenant_id = ?", tenantID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &MiniAppSetting{TenantID: tenantID}, nil
	}
	if err != nil {
		return nil, core.Internal(err)
	}
	return &row, nil
}

func (s *Service) loadMiniAppConfig(ctx context.Context, tenantID string) (MiniAppConfig, error) {
	row, err := s.loadMiniAppSetting(ctx, tenantID)
	if err != nil {
		return MiniAppConfig{}, err
	}
	cfg := MiniAppConfig{Templates: []MiniAppTemplate{}, Packages: []MiniAppPackage{}}
	if row.ConfigEnc == "" || s.cipher == nil {
		return cfg, nil
	}
	raw, derr := s.cipher.Decrypt(row.ConfigEnc)
	if derr != nil {
		return MiniAppConfig{}, core.Internal(derr)
	}
	if uerr := json.Unmarshal([]byte(raw), &cfg); uerr != nil {
		return MiniAppConfig{}, core.Internal(uerr)
	}
	return cfg, nil
}

func toMiniAppConfigView(cfg MiniAppConfig) MiniAppConfigView {
	templates := cfg.Templates
	if templates == nil {
		templates = []MiniAppTemplate{}
	}
	packages := cfg.Packages
	if packages == nil {
		packages = []MiniAppPackage{}
	}
	return MiniAppConfigView{
		AppID:         cfg.AppID,
		HasAppSecret:  cfg.AppSecret != "",
		HasUploadKey:  cfg.UploadKeyContent != "",
		UploadKeyName: cfg.UploadKeyName,
		CertName:      cfg.CertName,
		HasCert:       cfg.CertContent != "",
		Templates:     templates,
		VirtualPay: MiniAppVirtualPayView{
			Enabled:   cfg.VirtualPay.Enabled,
			OfferID:   cfg.VirtualPay.OfferID,
			Env:       firstNonEmpty(cfg.VirtualPay.Env, MiniAppEnvProd),
			HasAppKey: cfg.VirtualPay.AppKey != "",
		},
		Packages: packages,
	}
}

// MiniAppConfigView 当前站点小程序配置。
func (s *Service) MiniAppConfigView(ctx context.Context) (MiniAppConfigView, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return MiniAppConfigView{}, core.TenantRequired()
	}
	cfg, err := s.loadMiniAppConfig(ctx, tc.ID)
	if err != nil {
		return MiniAppConfigView{}, err
	}
	view := toMiniAppConfigView(cfg)
	prices, err := s.miniAppQuotaPrices(ctx)
	if err != nil {
		return MiniAppConfigView{}, err
	}
	view.QuotaPrices = prices
	return view, nil
}

// normalizeMiniAppConfig 合并入参并校验，敏感字段留空表示保留旧值。
func normalizeMiniAppConfig(old MiniAppConfig, in MiniAppConfig) (MiniAppConfig, error) {
	if s := strings.TrimSpace(in.AppID); s != "" {
		old.AppID = s
	}
	if s := strings.TrimSpace(in.AppSecret); s != "" {
		old.AppSecret = s
	}
	if in.ClearUploadKey {
		old.UploadKeyContent = ""
		old.UploadKeyName = ""
	} else if strings.TrimSpace(in.UploadKeyContent) != "" {
		if len(in.UploadKeyContent) > 64<<10 {
			return MiniAppConfig{}, core.BadRequest("代码上传密钥文件过大")
		}
		old.UploadKeyContent = in.UploadKeyContent
		old.UploadKeyName = firstNonEmpty(strings.TrimSpace(in.UploadKeyName), "private.key")
	}
	if in.ClearCert {
		old.CertContent = ""
		old.CertName = ""
	} else if strings.TrimSpace(in.CertContent) != "" {
		if len(in.CertContent) > 64<<10 {
			return MiniAppConfig{}, core.BadRequest("公钥证书文件过大")
		}
		old.CertContent = in.CertContent
		old.CertName = firstNonEmpty(strings.TrimSpace(in.CertName), "cert.pem")
	}

	if len(in.Templates) > 50 {
		return MiniAppConfig{}, core.BadRequest("订阅消息模板最多 50 个")
	}
	templates := make([]MiniAppTemplate, 0, len(in.Templates))
	for _, item := range in.Templates {
		name := strings.TrimSpace(item.Name)
		tid := strings.TrimSpace(item.TemplateID)
		if tid == "" && name == "" {
			continue
		}
		if len(name) > 64 || len(tid) > 128 {
			return MiniAppConfig{}, core.BadRequest("订阅消息模板名称或模板 ID 过长")
		}
		templates = append(templates, MiniAppTemplate{Name: name, TemplateID: tid, Enabled: item.Enabled})
	}
	old.Templates = templates

	old.VirtualPay.Enabled = in.VirtualPay.Enabled
	if offerID := strings.TrimSpace(in.VirtualPay.OfferID); offerID != "" {
		old.VirtualPay.OfferID = offerID
	}
	if env := strings.TrimSpace(in.VirtualPay.Env); env != "" {
		if env != MiniAppEnvProd && env != MiniAppEnvSandbox {
			return MiniAppConfig{}, core.BadRequest("虚拟支付环境不合法")
		}
		old.VirtualPay.Env = env
	}
	if appKey := strings.TrimSpace(in.VirtualPay.AppKey); appKey != "" {
		old.VirtualPay.AppKey = appKey
	}
	if old.VirtualPay.Env == "" {
		old.VirtualPay.Env = MiniAppEnvProd
	}
	if old.VirtualPay.Enabled && strings.TrimSpace(old.VirtualPay.OfferID) == "" {
		return MiniAppConfig{}, core.BadRequest("开启虚拟支付需填写支付应用 OfferID")
	}

	if len(in.Packages) > 50 {
		return MiniAppConfig{}, core.BadRequest("支付套餐最多 50 个")
	}
	packages := make([]MiniAppPackage, 0, len(in.Packages))
	for _, item := range in.Packages {
		name := strings.TrimSpace(item.Name)
		productID := strings.TrimSpace(item.ProductID)
		if name == "" && productID == "" {
			continue
		}
		if len(name) > 64 || len(productID) > 64 {
			return MiniAppConfig{}, core.BadRequest("支付套餐名称或产品 ID 过长")
		}
		if item.Price < 0 || item.Days < 0 || item.Balance < 0 {
			return MiniAppConfig{}, core.BadRequest("支付套餐金额、余额与时长不能为负数")
		}
		quotas := make([]MiniAppQuota, 0, len(item.Quotas))
		hasQuota := false
		for _, quota := range item.Quotas {
			key := strings.TrimSpace(quota.Key)
			if !miniAppQuotaKeys[key] {
				continue
			}
			if quota.Amount < 0 {
				return MiniAppConfig{}, core.BadRequest("额度数量不能为负数")
			}
			if quota.Enabled && quota.Amount > 0 {
				hasQuota = true
			}
			quotas = append(quotas, MiniAppQuota{
				Key: key, Enabled: quota.Enabled, Amount: quota.Amount,
			})
		}
		if item.Days == 0 && item.Balance == 0 && !hasQuota {
			return MiniAppConfig{}, core.BadRequest("支付套餐需填写会员天数、余额或额度")
		}
		packages = append(packages, MiniAppPackage{
			Name: name, ProductID: productID, Price: item.Price,
			Quotas: quotas, Balance: item.Balance, Days: item.Days,
			Description: strings.TrimSpace(item.Description), Enabled: item.Enabled,
		})
	}
	old.Packages = packages
	return old, nil
}

// SaveMiniAppConfig 保存当前站点小程序配置。
func (s *Service) SaveMiniAppConfig(ctx context.Context, in MiniAppConfig) (MiniAppConfigView, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return MiniAppConfigView{}, core.TenantRequired()
	}
	if s.cipher == nil {
		return MiniAppConfigView{}, core.Internal(errors.New("未配置加密组件，无法保存小程序密钥"))
	}
	old, err := s.loadMiniAppConfig(ctx, tc.ID)
	if err != nil {
		return MiniAppConfigView{}, err
	}
	cfg, err := normalizeMiniAppConfig(old, in)
	if err != nil {
		return MiniAppConfigView{}, err
	}
	raw, merr := json.Marshal(cfg)
	if merr != nil {
		return MiniAppConfigView{}, core.Internal(merr)
	}
	enc, cerr := s.cipher.Encrypt(string(raw))
	if cerr != nil {
		return MiniAppConfigView{}, core.Internal(cerr)
	}
	row, err := s.loadMiniAppSetting(ctx, tc.ID)
	if err != nil {
		return MiniAppConfigView{}, err
	}
	row.ConfigEnc = enc
	row.UpdatedAt = nowUTC()
	if err := s.db.WithContext(core.WithPlatform(ctx)).Save(row).Error; err != nil {
		return MiniAppConfigView{}, core.Internal(err)
	}
	return toMiniAppConfigView(cfg), nil
}

func readManifestVersion(sourcePath string) string {
	raw, err := os.ReadFile(filepath.Join(sourcePath, "manifest.json"))
	if err != nil {
		return ""
	}
	var manifest struct {
		VersionName string `json:"versionName"`
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return ""
	}
	return strings.TrimSpace(manifest.VersionName)
}

// miniAppBuildInfo 判断构建产物是否就绪，并返回最近构建时间。
func miniAppBuildInfo(projectPath string) (bool, *time.Time) {
	info, err := os.Stat(projectPath)
	if err != nil || !info.IsDir() {
		return false, nil
	}
	var latest time.Time
	if st, err := os.Stat(filepath.Join(projectPath, "app.json")); err == nil {
		latest = st.ModTime().UTC()
	}
	if entries, err := os.ReadDir(projectPath); err == nil {
		for _, entry := range entries {
			if st, err := entry.Info(); err == nil && st.ModTime().After(latest) {
				latest = st.ModTime().UTC()
			}
		}
	}
	if latest.IsZero() {
		latest = info.ModTime().UTC()
	}
	return true, &latest
}

func miniAppProjectReady(projectPath string) bool {
	ready, _ := miniAppBuildInfo(projectPath)
	return ready
}

// MiniAppVersion 返回当前上传版本、源码版本与最近上传记录。
func (s *Service) MiniAppVersion(ctx context.Context) (MiniAppVersionView, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return MiniAppVersionView{}, core.TenantRequired()
	}
	row, err := s.loadMiniAppSetting(ctx, tc.ID)
	if err != nil {
		return MiniAppVersionView{}, err
	}
	global, err := s.MiniAppGlobalSettings(ctx)
	if err != nil {
		return MiniAppVersionView{}, err
	}
	projectPath := normalizeMiniAppPath(defaultMiniAppProjectPath())
	projectReady, buildAt := miniAppBuildInfo(projectPath)
	sourceVersion := readManifestVersion(defaultMiniAppSourcePath())

	latestVersion := global.LatestVersion
	hasUpdate := false
	if latestVersion != "" {
		hasUpdate = latestVersion != row.CurrentVersion
	} else if sourceVersion != "" {
		hasUpdate = sourceVersion != row.CurrentVersion
	} else if projectReady {
		if row.LastUploadAt == nil {
			hasUpdate = row.CurrentVersion == ""
		} else if buildAt != nil {
			hasUpdate = buildAt.After(*row.LastUploadAt)
		}
	}

	view := MiniAppVersionView{
		CurrentVersion:   row.CurrentVersion,
		LatestVersion:    latestVersion,
		SourceVersion:    sourceVersion,
		HasUpdate:        hasUpdate,
		ProjectReady:     projectReady,
		LatestBuildAt:    buildAt,
		LastUploadAt:     row.LastUploadAt,
		LastUploadDesc:   row.LastUploadDesc,
		LastUploadStatus: row.LastUploadStatus,
		LastUploadError:  row.LastUploadError,
		Releases:         []MiniAppRelease{},
	}
	var releases []MiniAppRelease
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("tenant_id = ?", tc.ID).
		Order("created_at DESC").Limit(20).Find(&releases).Error; err != nil {
		return MiniAppVersionView{}, core.Internal(err)
	}
	view.Releases = releases
	return view, nil
}

type miniAppUploadPayload struct {
	AppID          string `json:"appid"`
	ProjectPath    string `json:"projectPath"`
	PrivateKeyPath string `json:"privateKeyPath"`
	Version        string `json:"version"`
	Desc           string `json:"desc"`
}

type miniAppUploadResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

func miniAppUploadScript() string {
	if v := strings.TrimSpace(os.Getenv("CS_MINIPROGRAM_UPLOAD_SCRIPT")); v != "" {
		return v
	}
	return filepath.Join("..", "web", "scripts", "miniapp-upload.mjs")
}

func miniAppNodeBin() string {
	if v := strings.TrimSpace(os.Getenv("CS_NODE_BIN")); v != "" {
		return v
	}
	return "node"
}

func parseUploadResult(raw string) *miniAppUploadResult {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var out miniAppUploadResult
		if json.Unmarshal([]byte(line), &out) == nil {
			return &out
		}
	}
	return nil
}

func (s *Service) recordMiniAppRelease(ctx context.Context, tenantID, version, desc, status, errMsg string) {
	now := nowUTC()
	release := &MiniAppRelease{
		ID: core.NewID(), TenantID: tenantID, Version: version, Description: desc,
		Status: status, Error: errMsg, CreatedAt: now,
	}
	_ = s.db.WithContext(core.WithPlatform(ctx)).Create(release).Error
	updates := map[string]any{
		"last_upload_at":     now,
		"last_upload_desc":   desc,
		"last_upload_status": status,
		"last_upload_error":  errMsg,
		"updated_at":         now,
	}
	if status == MiniAppUploadSuccess {
		updates["current_version"] = version
	}
	db := s.db.WithContext(core.WithPlatform(ctx))
	var count int64
	_ = db.Model(&MiniAppSetting{}).Where("tenant_id = ?", tenantID).Count(&count).Error
	if count == 0 {
		row := &MiniAppSetting{TenantID: tenantID, UpdatedAt: now}
		if err := db.Create(row).Error; err != nil {
			return
		}
	}
	_ = db.Model(&MiniAppSetting{}).Where("tenant_id = ?", tenantID).Updates(updates).Error
}

// PublishMiniApp 通过 miniprogram-ci 上传体验版，成功或失败都会留下记录。
func (s *Service) PublishMiniApp(ctx context.Context, in MiniAppPublishInput) (*MiniAppRelease, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return nil, core.TenantRequired()
	}
	cfg, err := s.loadMiniAppConfig(ctx, tc.ID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.AppID) == "" {
		return nil, core.BadRequest("请先配置小程序 AppID")
	}
	if strings.TrimSpace(cfg.UploadKeyContent) == "" {
		return nil, core.BadRequest("请先上传代码上传密钥（private.{appid}.key）")
	}
	global, err := s.MiniAppGlobalSettings(ctx)
	if err != nil {
		return nil, err
	}
	projectPath := normalizeMiniAppPath(defaultMiniAppProjectPath())
	if !miniAppProjectReady(projectPath) {
		return nil, core.BadRequest("服务器未找到小程序构建产物，请联系管理员")
	}
	version := strings.TrimSpace(in.Version)
	if version == "" {
		version = global.LatestVersion
	}
	if version == "" {
		version = readManifestVersion(defaultMiniAppSourcePath())
	}
	if version == "" {
		return nil, core.BadRequest("请填写版本号")
	}
	if !miniAppVersionPattern.MatchString(version) {
		return nil, core.BadRequest("版本号需为 1-32 位字母、数字或 ._-")
	}
	desc := strings.TrimSpace(in.Description)
	if len(desc) > 255 {
		return nil, core.BadRequest("版本描述不能超过 255 个字符")
	}

	scriptPath := normalizeMiniAppPath(miniAppUploadScript())
	if info, statErr := os.Stat(scriptPath); statErr != nil || info.IsDir() {
		return nil, core.BadRequest("服务器未配置小程序上传脚本")
	}
	nodeBin := miniAppNodeBin()
	if _, lookErr := exec.LookPath(nodeBin); lookErr != nil {
		return nil, core.BadRequest("服务器未安装 Node.js，无法调用 miniprogram-ci")
	}

	keyFile, keyErr := os.CreateTemp("", "miniprogram-*.key")
	if keyErr != nil {
		return nil, core.Internal(keyErr)
	}
	keyPath := keyFile.Name()
	defer os.Remove(keyPath)
	if _, werr := keyFile.WriteString(cfg.UploadKeyContent); werr != nil {
		keyFile.Close()
		return nil, core.Internal(werr)
	}
	if cerr := keyFile.Close(); cerr != nil {
		return nil, core.Internal(cerr)
	}

	payload, _ := json.Marshal(miniAppUploadPayload{
		AppID:          cfg.AppID,
		ProjectPath:    projectPath,
		PrivateKeyPath: keyPath,
		Version:        version,
		Desc:           desc,
	})

	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(runCtx, nodeBin, scriptPath)
	cmd.Dir = filepath.Dir(scriptPath)
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	result := parseUploadResult(stdout.String())
	message := ""
	if result != nil && !result.OK {
		message = result.Error
	}
	if runErr != nil || result == nil || !result.OK {
		if message == "" {
			message = strings.TrimSpace(stderr.String())
		}
		if message == "" && runErr != nil {
			message = runErr.Error()
		}
		if message == "" {
			message = "上传失败，未获取到微信返回结果"
		}
		s.recordMiniAppRelease(ctx, tc.ID, version, desc, MiniAppUploadFailed, message)
		return nil, core.BadRequest("小程序上传失败：" + message)
	}

	s.recordMiniAppRelease(ctx, tc.ID, version, desc, MiniAppUploadSuccess, "")
	now := nowUTC()
	return &MiniAppRelease{
		Version: version, Description: desc, Status: MiniAppUploadSuccess, CreatedAt: now,
	}, nil
}
