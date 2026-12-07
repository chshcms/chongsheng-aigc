package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// 官方 Registry：拉取带签名的官方应用目录，失败时回退到本地缓存。
const (
	registryFormat     = "cs-market-catalog/v1"
	registryCacheName  = "registry-catalog.json"
	defaultRegistryDir = "data/market"
	maxRegistryBody    = 8 << 20
	registrySettingID  = "default"
)

// RegistrySetting 平台后台配置的官方市场接入信息（敏感字段 AES-GCM 加密）。
type RegistrySetting struct {
	ID         string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	URL        string    `gorm:"column:url;size:255" json:"url"`
	SiteID     string    `gorm:"column:site_id;size:64" json:"siteId"`
	LicenseEnc string    `gorm:"column:license_enc;type:text" json:"-"`
	SecretEnc  string    `gorm:"column:secret_enc;type:text" json:"-"`
	UpdatedAt  time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (RegistrySetting) TableName() string { return "app_registry_setting" }

// RegistryConfigInput 官方市场接入配置提交；Secret 留空表示保留已保存的密钥。
type RegistryConfigInput struct {
	URL     string `json:"url"`
	SiteID  string `json:"siteId"`
	License string `json:"license"`
	Secret  string `json:"secret"`
}

// RegistryConfigView 平台后台可见的接入配置（License 脱敏，Secret 不回显）。
type RegistryConfigView struct {
	URL          string `json:"url"`
	SiteID       string `json:"siteId"`
	License      string `json:"license"`
	HasSecret    bool   `json:"hasSecret"`
	Configured   bool   `json:"configured"`
	ConfigSource string `json:"configSource"`
}

// RegistryConfig 官方应用市场 Registry 配置，来自 CS_MARKET_* 环境变量。
type RegistryConfig struct {
	URL      string
	SiteID   string
	License  string
	Secret   string
	CacheDir string
	Timeout  time.Duration
}

func loadRegistryConfig() RegistryConfig {
	cfg := RegistryConfig{
		URL:      strings.TrimSpace(os.Getenv("CS_MARKET_REGISTRY_URL")),
		SiteID:   strings.TrimSpace(os.Getenv("CS_MARKET_SITE_ID")),
		License:  strings.TrimSpace(os.Getenv("CS_MARKET_SITE_LICENSE")),
		Secret:   strings.TrimSpace(os.Getenv("CS_MARKET_REGISTRY_SECRET")),
		CacheDir: strings.TrimSpace(os.Getenv("CS_MARKET_CACHE_DIR")),
		Timeout:  10 * time.Second,
	}
	if cfg.CacheDir == "" {
		cfg.CacheDir = defaultRegistryDir
	}
	if raw := strings.TrimSpace(os.Getenv("CS_MARKET_REGISTRY_TIMEOUT")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			cfg.Timeout = d
		}
	}
	return cfg
}

func (c RegistryConfig) configured() bool {
	return c.URL != "" && c.Secret != ""
}

func (c RegistryConfig) cacheFile() string {
	return filepath.Join(c.CacheDir, registryCacheName)
}

// RegistryApp 目录条目（Registry 协议）。
type RegistryApp struct {
	Code          string         `json:"code"`
	Name          string         `json:"name"`
	Icon          string         `json:"icon"`
	Category      string         `json:"category"`
	Summary       string         `json:"summary"`
	Description   string         `json:"description"`
	Author        string         `json:"author"`
	Version       string         `json:"version"`
	EntryPath     string         `json:"entryPath"`
	Entitled      *bool          `json:"entitled,omitempty"`
	EntitleReason string         `json:"entitleReason,omitempty"`
	Settings      []SettingField `json:"settings"`
}

// RegistryCatalog 官方应用目录（带 HMAC 签名）。
// 增量同步：Cursor 为下一次请求游标，Deleted 为本轮下架的 code 列表。
type RegistryCatalog struct {
	Format     string        `json:"format"`
	Version    string        `json:"version"`
	IssuedAt   string        `json:"issuedAt"`
	SiteStatus string        `json:"siteStatus,omitempty"`
	Cursor     string        `json:"cursor,omitempty"`
	Deleted    []string      `json:"deleted,omitempty"`
	Apps       []RegistryApp `json:"apps"`
	Signature  string        `json:"signature"`
}

func hmacHex(secret, payload string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyCatalog(c *RegistryCatalog, secret string) error {
	if c == nil {
		return core.BadRequest("官方目录为空")
	}
	if c.Format != registryFormat {
		return core.BadRequest("不支持的官方目录格式：" + c.Format)
	}
	unsigned := *c
	unsigned.Signature = ""
	raw, _ := json.Marshal(unsigned)
	expected := hmacHex(secret, string(raw))
	if !hmac.Equal([]byte(strings.ToLower(c.Signature)), []byte(expected)) {
		return core.BadRequest("官方目录签名校验失败")
	}
	return nil
}

// RegistryStatus 平台可见的 Registry 同步状态。
type RegistryStatus struct {
	Configured     bool   `json:"configured"`
	Activation     string `json:"activation"`
	ConfigSource   string `json:"configSource,omitempty"`
	URL            string `json:"url"`
	SiteID         string `json:"siteId"`
	License        string `json:"license,omitempty"`
	CacheFile      string `json:"cacheFile"`
	LastAttemptAt  string `json:"lastAttemptAt,omitempty"`
	LastSyncAt     string `json:"lastSyncAt,omitempty"`
	Source         string `json:"source,omitempty"`
	Version        string `json:"version,omitempty"`
	Cursor         string `json:"cursor,omitempty"`
	Apps           int    `json:"apps"`
	Deleted        int    `json:"deleted"`
	CachedAt       string `json:"cachedAt,omitempty"`
	LastError      string `json:"lastError,omitempty"`
	LastWarning    string `json:"lastWarning,omitempty"`
	LastDurationMS int64  `json:"lastDurationMs"`
}

// RegistrySyncResult 同步结果。
type RegistrySyncResult struct {
	Synced      int    `json:"synced"`
	Deleted     int    `json:"deleted"`
	Total       int    `json:"total"`
	Source      string `json:"source"`
	Version     string `json:"version,omitempty"`
	Cursor      string `json:"cursor,omitempty"`
	Activation  string `json:"activation,omitempty"`
	Incremental bool   `json:"incremental"`
	Warning     string `json:"warning,omitempty"`
}

func maskLicense(v string) string {
	if len(v) <= 6 {
		if v == "" {
			return ""
		}
		return "***"
	}
	return v[:3] + "***" + v[len(v)-3:]
}

func newRegistryHTTPClient(cfg RegistryConfig) *http.Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &http.Client{Timeout: timeout}
}

// fetchRegistryCatalog 拉取并校验远程目录，返回原始响应体。
func fetchRegistryCatalog(ctx context.Context, cfg RegistryConfig) ([]byte, *RegistryCatalog, error) {
	endpoint, err := url.Parse(cfg.URL)
	if err != nil {
		return nil, nil, core.BadRequest("官方 Registry 地址不合法: " + err.Error())
	}
	q := endpoint.Query()
	if cfg.SiteID != "" {
		q.Set("siteId", cfg.SiteID)
	}
	if cfg.License != "" {
		q.Set("license", cfg.License)
	}
	cursor := ""
	if cached, _, err := readRegistryCache(cfg); err == nil {
		cursor = cached.Cursor
	}
	if cursor != "" {
		q.Set("since", cursor)
	}
	endpoint.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, nil, core.Internal(err)
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-CS-Site-Id", cfg.SiteID)
	req.Header.Set("X-CS-Site-License", cfg.License)
	req.Header.Set("X-CS-Timestamp", ts)
	if cursor != "" {
		req.Header.Set("X-CS-Cursor", cursor)
	}
	req.Header.Set("X-CS-Signature", hmacHex(cfg.Secret, cfg.SiteID+"\n"+cfg.License+"\n"+ts))

	resp, err := newRegistryHTTPClient(cfg).Do(req)
	if err != nil {
		return nil, nil, core.BadRequest("拉取官方 Registry 失败: " + err.Error())
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRegistryBody))
	if err != nil {
		return nil, nil, core.BadRequest("读取官方 Registry 响应失败: " + err.Error())
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, core.BadRequest("官方 Registry 返回 " + resp.Status + "：" + strings.TrimSpace(string(raw)))
	}
	var catalog RegistryCatalog
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return nil, nil, core.BadRequest("官方目录格式错误: " + err.Error())
	}
	if err := verifyCatalog(&catalog, cfg.Secret); err != nil {
		return nil, nil, err
	}
	return raw, &catalog, nil
}

func writeRegistryCache(cfg RegistryConfig, raw []byte) error {
	if err := os.MkdirAll(cfg.CacheDir, 0o755); err != nil {
		return err
	}
	tmp := cfg.cacheFile() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, cfg.cacheFile())
}

func readRegistryCache(cfg RegistryConfig) (*RegistryCatalog, time.Time, error) {
	raw, err := os.ReadFile(cfg.cacheFile())
	if err != nil {
		return nil, time.Time{}, err
	}
	var catalog RegistryCatalog
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return nil, time.Time{}, err
	}
	if err := verifyCatalog(&catalog, cfg.Secret); err != nil {
		return nil, time.Time{}, err
	}
	var cachedAt time.Time
	if info, statErr := os.Stat(cfg.cacheFile()); statErr == nil {
		cachedAt = info.ModTime().UTC()
	}
	return &catalog, cachedAt, nil
}

// registryConfig 返回生效的 Registry 配置：后台配置优先，未配置时回退环境变量。
// 第二个返回值表示配置来源（db / env / none）。
func (s *Service) registryConfig(ctx context.Context) (RegistryConfig, string) {
	cfg := loadRegistryConfig()
	var row RegistrySetting
	err := s.db.WithContext(ctx).Where("id = ?", registrySettingID).First(&row).Error
	if err == nil {
		if row.URL != "" {
			cfg.URL = row.URL
		}
		if row.SiteID != "" {
			cfg.SiteID = row.SiteID
		}
		if s.cipher != nil {
			if row.LicenseEnc != "" {
				if v, derr := s.cipher.Decrypt(row.LicenseEnc); derr == nil {
					cfg.License = v
				}
			}
			if row.SecretEnc != "" {
				if v, derr := s.cipher.Decrypt(row.SecretEnc); derr == nil {
					cfg.Secret = v
				}
			}
		}
		if row.URL != "" || row.SecretEnc != "" {
			return cfg, "db"
		}
	}
	if cfg.configured() {
		return cfg, "env"
	}
	return cfg, "none"
}

// RegistryConfigView 返回后台可编辑的接入配置（License 脱敏、Secret 不回显）。
func (s *Service) RegistryConfigView(ctx context.Context) RegistryConfigView {
	cfg, source := s.registryConfig(ctx)
	view := RegistryConfigView{
		URL:          cfg.URL,
		SiteID:       cfg.SiteID,
		License:      maskLicense(cfg.License),
		HasSecret:    cfg.Secret != "",
		Configured:   cfg.configured(),
		ConfigSource: source,
	}
	return view
}

// SaveRegistryConfig 保存后台配置的官方市场接入信息。
func (s *Service) SaveRegistryConfig(ctx context.Context, in RegistryConfigInput) (RegistryConfigView, error) {
	in.URL = strings.TrimSpace(in.URL)
	in.SiteID = strings.TrimSpace(in.SiteID)
	in.License = strings.TrimSpace(in.License)
	in.Secret = strings.TrimSpace(in.Secret)
	if in.URL != "" {
		u, err := url.Parse(in.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return RegistryConfigView{}, core.BadRequest("Registry 地址需为 http(s) 地址")
		}
	}
	if s.cipher == nil {
		return RegistryConfigView{}, core.Internal(errors.New("未配置加密组件，无法保存官方市场密钥"))
	}
	db := s.db.WithContext(ctx)
	var row RegistrySetting
	err := db.Where("id = ?", registrySettingID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = RegistrySetting{ID: registrySettingID}
	} else if err != nil {
		return RegistryConfigView{}, core.Internal(err)
	}
	row.URL = in.URL
	row.SiteID = in.SiteID
	// 留空表示保留已保存的授权码与密钥，避免脱敏回显后被误清空。
	if in.License != "" {
		enc, cerr := s.cipher.Encrypt(in.License)
		if cerr != nil {
			return RegistryConfigView{}, core.Internal(cerr)
		}
		row.LicenseEnc = enc
	}
	if in.Secret != "" {
		enc, cerr := s.cipher.Encrypt(in.Secret)
		if cerr != nil {
			return RegistryConfigView{}, core.Internal(cerr)
		}
		row.SecretEnc = enc
	}
	if row.URL != "" && row.SecretEnc == "" {
		return RegistryConfigView{}, core.BadRequest("接入官方市场需要填写签名密钥")
	}
	row.UpdatedAt = nowUTC()
	if err := db.Save(&row).Error; err != nil {
		return RegistryConfigView{}, core.Internal(err)
	}
	return s.RegistryConfigView(ctx), nil
}

// RegistryStatus 返回最近一次 Registry 同步状态（含本地缓存信息）。
func (s *Service) RegistryStatus() RegistryStatus {
	cfg, source := s.registryConfig(context.Background())
	s.regMu.Lock()
	status := s.regStatus
	s.regMu.Unlock()
	status.Configured = cfg.configured()
	status.ConfigSource = source
	status.URL = cfg.URL
	status.SiteID = cfg.SiteID
	status.License = maskLicense(cfg.License)
	status.CacheFile = cfg.cacheFile()
	status.Activation = registryActivation(cfg, status.Source)
	if info, err := os.Stat(cfg.cacheFile()); err == nil {
		status.CachedAt = info.ModTime().UTC().Format(time.RFC3339)
	}
	return status
}

// registryActivation 计算站点授权状态：未配置 / 未授权 / 已激活 / 已过期。
func registryActivation(cfg RegistryConfig, source string) string {
	if !cfg.configured() {
		return "unconfigured"
	}
	if cfg.License == "" {
		return "unlicensed"
	}
	if source == "" {
		return "pending"
	}
	return "active"
}

func (s *Service) recordRegistryAttempt(status RegistryStatus) {
	s.regMu.Lock()
	s.regStatus = status
	s.regMu.Unlock()
}

// SyncRegistry 拉取官方 Registry 并同步应用目录；远程失败时回退本地缓存。
func (s *Service) SyncRegistry(ctx context.Context) (*RegistrySyncResult, error) {
	cfg, _ := s.registryConfig(ctx)
	start := time.Now()
	status := s.RegistryStatus()
	if !cfg.configured() {
		return nil, core.BadRequest("未配置官方 Registry：请在系统设置中填写接入地址与签名密钥")
	}
	status.LastAttemptAt = start.UTC().Format(time.RFC3339)

	result := &RegistrySyncResult{}
	var catalog *RegistryCatalog
	incremental := false
	if cached, _, err := readRegistryCache(cfg); err == nil && cached.Cursor != "" {
		incremental = true
	}
	raw, fetched, fetchErr := fetchRegistryCatalog(ctx, cfg)
	if fetchErr == nil {
		catalog = fetched
		result.Source = "remote"
		_ = writeRegistryCache(cfg, raw)
	} else {
		cached, cachedAt, cacheErr := readRegistryCache(cfg)
		if cacheErr != nil {
			status.LastError = fetchErr.Error()
			status.LastDurationMS = time.Since(start).Milliseconds()
			status.Source = ""
			s.recordRegistryAttempt(status)
			return nil, core.BadRequest("官方 Registry 拉取失败且无可用缓存: " + fetchErr.Error())
		}
		catalog = cached
		result.Source = "cache"
		result.Warning = "远程同步失败，已使用本地缓存: " + fetchErr.Error()
		status.CachedAt = cachedAt.Format(time.RFC3339)
	}
	count, deleted, err := s.applyRegistry(ctx, catalog)
	if err != nil {
		status.LastError = err.Error()
		status.LastDurationMS = time.Since(start).Milliseconds()
		s.recordRegistryAttempt(status)
		return nil, err
	}
	result.Synced = count
	result.Deleted = deleted
	result.Total = len(catalog.Apps)
	result.Version = catalog.Version
	result.Cursor = catalog.Cursor
	result.Incremental = incremental || len(catalog.Deleted) > 0
	result.Activation = registryActivation(cfg, result.Source)
	if catalog.SiteStatus != "" && catalog.SiteStatus != "active" {
		result.Activation = catalog.SiteStatus
		result.Warning = strings.TrimSpace(result.Warning + " 站点授权状态：" + catalog.SiteStatus)
	}
	status.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
	status.LastError = ""
	status.LastWarning = result.Warning
	status.Source = result.Source
	status.Version = catalog.Version
	status.Cursor = catalog.Cursor
	status.Apps = len(catalog.Apps)
	status.Deleted = deleted
	status.Activation = result.Activation
	status.LastDurationMS = time.Since(start).Milliseconds()
	s.recordRegistryAttempt(status)
	s.syncPermissions(ctx)
	return result, nil
}

// applyRegistry 按 code 幂等写入官方目录条目，并处理增量下架列表。
func (s *Service) applyRegistry(ctx context.Context, catalog *RegistryCatalog) (int, int, error) {
	count := 0
	deleted := 0
	now := nowUTC()
	for _, item := range catalog.Apps {
		item.Code = strings.TrimSpace(item.Code)
		item.Name = strings.TrimSpace(item.Name)
		if item.Code == "" || item.Name == "" {
			continue
		}
		if item.Version == "" {
			item.Version = "1.0.0"
		}
		rawSettings, err := json.Marshal(item.Settings)
		if err != nil {
			return count, deleted, core.BadRequest("应用 " + item.Code + " 配置声明格式错误")
		}
		entitled := true
		if item.Entitled != nil {
			entitled = *item.Entitled
		}
		db := s.db.WithContext(ctx)
		var row App
		// 含软删除记录，命中时恢复并更新，避免 code 唯一约束冲突。
		err = db.Unscoped().Where("code = ?", item.Code).First(&row).Error
		// 本地私有应用（含已删除）不参与官方目录同步，避免被远程目录改回官方来源或恢复。
		if err == nil && row.Source == SourcePrivate {
			continue
		}
		if err == nil && row.DeletedAt.Valid {
			if uerr := db.Unscoped().Model(&App{}).Where("id = ?", row.ID).
				Update("deleted_at", nil).Error; uerr != nil {
				return count, deleted, core.Internal(uerr)
			}
			row.DeletedAt = gorm.DeletedAt{}
		}
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			row = App{
				ID: core.NewID(), Code: item.Code, Name: item.Name, Icon: item.Icon,
				Category: item.Category, Source: SourceOfficial, Summary: item.Summary,
				Description: item.Description, Author: item.Author, Version: item.Version,
				Status: StatusPublished, EntryPath: item.EntryPath, Entitled: entitled,
				EntitleReason: item.EntitleReason, ManifestJSON: "{}",
				SettingsSchemaJSON: string(rawSettings), CreatedAt: now, UpdatedAt: now,
			}
			if err := db.Create(&row).Error; err != nil {
				return count, deleted, core.Internal(err)
			}
		case err != nil:
			return count, deleted, core.Internal(err)
		default:
			row.Name = item.Name
			row.Icon = item.Icon
			row.Category = item.Category
			row.Source = SourceOfficial
			row.Summary = item.Summary
			row.Description = item.Description
			row.Author = item.Author
			row.Version = item.Version
			row.EntryPath = item.EntryPath
			row.Entitled = entitled
			row.EntitleReason = item.EntitleReason
			row.SettingsSchemaJSON = string(rawSettings)
			row.UpdatedAt = now
			if err := db.Save(&row).Error; err != nil {
				return count, deleted, core.Internal(err)
			}
		}
		// 官方 Registry 下发的条目视为平台已从官方市场获得授权（站点授权由目录的 entitled 字段表达）。
		if err := s.ensureLicense(ctx, &row, LicenseSourceHub); err != nil {
			return count, deleted, err
		}
		count++
	}
	for _, code := range catalog.Deleted {
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		res := s.db.WithContext(ctx).Where("code = ? AND source = ?", code, SourceOfficial).Delete(&App{})
		if res.Error != nil {
			return count, deleted, core.Internal(res.Error)
		}
		deleted += int(res.RowsAffected)
	}
	return count, deleted, nil
}
