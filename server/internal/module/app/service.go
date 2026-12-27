package app

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PaymentRequest 应用购买支付请求。
type PaymentRequest struct {
	OrderID       string
	OrderNo       string
	Amount        float64
	Channel       string
	NotifyBaseURL string
}

// PaymentResult 在线支付结果；未接入支付渠道时 Enabled=false。
type PaymentResult struct {
	Provider  string `json:"provider"`
	PayURL    string `json:"payUrl"`
	QRCode    string `json:"qrCode,omitempty"`
	QRContent string `json:"qrContent,omitempty"`
	Channel   string `json:"channel"`
	Remark    string `json:"remark"`
	Enabled   bool   `json:"enabled"`
}

type notifyBaseKey struct{}

// WithPaymentNotifyBase 由 HTTP 层注入回调基地址，供在线支付回调拼接 notify_url。
func WithPaymentNotifyBase(ctx context.Context, base string) context.Context {
	return context.WithValue(ctx, notifyBaseKey{}, base)
}

func paymentNotifyBase(ctx context.Context) string {
	if v, ok := ctx.Value(notifyBaseKey{}).(string); ok {
		return v
	}
	return ""
}

// PaymentGateway 应用购买支付网关（由计费模块装配，避免包依赖环）。
type PaymentGateway interface {
	PayWithWallet(ctx context.Context, tenantID string, amount float64, refType, refID, remark string) error
	RefundWallet(ctx context.Context, tenantID string, amount float64, refType, refID, remark string) error
	CreatePaymentIntent(ctx context.Context, req PaymentRequest) (*PaymentResult, error)
}

// Service 应用市场领域服务：官方目录、租户安装与配置。
type Service struct {
	db      *gorm.DB
	gateway PaymentGateway
	cipher  *core.Cipher

	// permSyncer 由装配层注入，用于把插件清单声明的权限写入 IAM 权限目录。
	permSyncer func(context.Context) error
	// h5BaseUrl 由装配层注入，用于把相对 entryPath / terminalHandlers.url 拼成完整 H5 URL。
	h5BaseUrl func(context.Context) (string, error)
	// storageRoot 由装配层注入（本地存储根目录），插件 zip 包解压到 <root>/apps/<code>。
	storageRoot string
	// pluginStopper 由装配层注入，彻底卸载前停止插件子进程。
	pluginStopper func(code string)
	// tenantDataPurger 由装配层注入，彻底卸载时清理各租户库中的安装与授权记录。
	tenantDataPurger func(ctx context.Context, appID, appCode string) error

	regMu     sync.Mutex
	regStatus RegistryStatus

	// keyMu 保护市场授权公钥缓存，启动时拉取一次后常驻内存。
	keyMu  sync.Mutex
	pubKey ed25519.PublicKey
	// deviceMu 保护设备标识首次生成与落盘，避免并发安装产生多个设备 ID。
	deviceMu sync.Mutex
	// marketVerMu 保护市场应用版本检查结果的落库，避免并发检查重复请求市场。
	marketVerMu sync.Mutex
}

func NewService(db *gorm.DB) *Service { return &Service{db: db} }

// SetPermissionSyncer 注入权限目录同步钩子；钩子需合并静态模块权限，避免误删。
func (s *Service) SetPermissionSyncer(fn func(context.Context) error) { s.permSyncer = fn }

// SetH5BaseUrlProvider 注入站点 H5 基础地址提供者，用于 webview 打开新安装应用。
func (s *Service) SetH5BaseUrlProvider(fn func(context.Context) (string, error)) { s.h5BaseUrl = fn }

// SetStorageRoot 注入本地存储根目录，插件包导入时解压到 <root>/apps/<code>。
func (s *Service) SetStorageRoot(root string) { s.storageRoot = strings.TrimSpace(root) }

// SetPluginStopper 注入插件停止钩子，彻底卸载前先结束子进程，避免文件占用。
func (s *Service) SetPluginStopper(fn func(code string)) { s.pluginStopper = fn }

// SetTenantDataPurger 注入租户数据清理钩子，彻底卸载时删除各站点库中的安装与授权记录。
func (s *Service) SetTenantDataPurger(fn func(ctx context.Context, appID, appCode string) error) {
	s.tenantDataPurger = fn
}

func (s *Service) storageDir() string {
	if s.storageRoot != "" {
		return s.storageRoot
	}
	return filepath.Join("data", "storage")
}

// 平台级键值键名：设备标识与设备密钥同时落库，data/storage 被误删后可原样恢复，
// 避免设备身份漂移导致市场授权返回「设备与授权不匹配」。
const (
	settingInstanceID      = "app_instance_id"
	settingMarketDeviceKey = "app_market_device_key"
)

// platformSetting 复用平台级键值表 platform_setting，仅保存授权相关的内部配置。
type platformSetting struct {
	Key       string    `gorm:"column:key;size:64;primaryKey"`
	Value     string    `gorm:"column:value;type:text;not null"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null"`
}

func (platformSetting) TableName() string { return "platform_setting" }

// loadPlatformSetting 读取平台级键值；不存在或查询失败时返回空字符串。
func (s *Service) loadPlatformSetting(key string) string {
	var row platformSetting
	err := s.db.WithContext(core.WithPlatform(context.Background())).
		Where(map[string]interface{}{"key": key}).First(&row).Error
	if err != nil {
		return ""
	}
	return strings.TrimSpace(row.Value)
}

// savePlatformSetting 写入平台级键值；best-effort，失败只记日志，不影响主流程。
func (s *Service) savePlatformSetting(key, value string) {
	row := platformSetting{Key: key, Value: value, UpdatedAt: nowUTC()}
	if err := s.db.WithContext(core.WithPlatform(context.Background())).Save(&row).Error; err != nil {
		slog.Warn("persist platform setting failed", "key", key, "error", err)
	}
}

// syncPermissions best-effort 触发权限同步，失败只记日志，不影响主流程。
func (s *Service) syncPermissions(ctx context.Context) {
	if s.permSyncer == nil {
		return
	}
	if err := s.permSyncer(ctx); err != nil {
		slog.Warn("sync app manifest permissions failed", "error", err)
	}
}

// snapshotVersion 记录应用版本快照；dedupe 为真时，若最新快照与当前版本、清单、入口与配置声明完全一致则跳过。
// 快照写入为 best-effort：失败只记录日志，不影响主流程。
func (s *Service) snapshotVersion(ctx context.Context, row *App, dedupe bool) {
	if row == nil || row.ID == "" {
		return
	}
	db := s.platform(ctx)
	if dedupe {
		var latest AppVersion
		err := db.Where("app_id = ?", row.ID).Order("created_at desc").First(&latest).Error
		if err == nil {
			if latest.Version == row.Version && latest.ManifestJSON == row.ManifestJSON &&
				latest.EntryPath == row.EntryPath && latest.SettingsSchemaJSON == row.SettingsSchemaJSON {
				return
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			slog.Warn("query app version snapshot failed", "app", row.ID, "error", err)
			return
		}
	}
	snap := AppVersion{
		ID: core.NewID(), AppID: row.ID, AppCode: row.Code, Version: row.Version,
		Name: row.Name, Icon: row.Icon, Cover: row.Cover, Category: row.Category, Summary: row.Summary,
		Description: row.Description, Author: row.Author, EntryPath: row.EntryPath,
		ManifestJSON: row.ManifestJSON, SettingsSchemaJSON: row.SettingsSchemaJSON,
		CreatedAt: nowUTC(),
	}
	if err := db.Create(&snap).Error; err != nil {
		slog.Warn("write app version snapshot failed", "app", row.ID, "error", err)
	}
}

// ManifestPermissions 汇总所有未删除应用清单中声明的权限码，去重并按 Code 排序。
func (s *Service) ManifestPermissions(ctx context.Context) ([]core.Permission, error) {
	var rows []App
	// 权限是应用声明的能力，不区分上下架状态；软删除记录由 GORM 默认过滤。
	if err := s.db.WithContext(ctx).Select("manifest_json").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	seen := make(map[string]struct{})
	out := make([]core.Permission, 0)
	for _, row := range rows {
		if strings.TrimSpace(row.ManifestJSON) == "" {
			continue
		}
		var payload struct {
			Permissions []string `json:"permissions"`
		}
		if err := json.Unmarshal([]byte(row.ManifestJSON), &payload); err != nil {
			continue
		}
		for _, code := range payload.Permissions {
			code = strings.TrimSpace(code)
			if code == "" {
				continue
			}
			if _, ok := seen[code]; ok {
				continue
			}
			seen[code] = struct{}{}
			out = append(out, core.Permission{Code: code, Name: code, Module: "app", Type: "api"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}

// SetCipher 注入字段加密组件，用于加密保存官方市场密钥。
func (s *Service) SetCipher(c *core.Cipher) { s.cipher = c }

// SetPaymentGateway 注入在线支付网关。
func (s *Service) SetPaymentGateway(g PaymentGateway) { s.gateway = g }

func (s *Service) platform(ctx context.Context) *gorm.DB {
	return s.db.WithContext(core.WithPlatform(ctx))
}

func tenantIDOf(ctx context.Context) (string, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return "", core.TenantRequired()
	}
	return tc.ID, nil
}

// DB 暴露基础连接，供插件宿主等跨模块只读查询使用。
func (s *Service) DB() *gorm.DB { return s.db }

func (s *Service) conn(ctx context.Context) *gorm.DB { return database.Scoped(ctx, s.db) }

func nowUTC() time.Time { return time.Now().UTC() }

// Input 应用目录保存入参。
type Input struct {
	Code           string
	Name           string
	Icon           string
	Cover          string
	Category       string
	Source         string
	Summary        string
	Description    string
	Author         string
	Version        string
	Status         string
	WholesalePrice float64
	Price          float64
	EntryPath      string
	Manifest       map[string]any
	Entitled       *bool
	EntitleNote    string
	Settings       []SettingField
}

// View 应用视图，附带配置声明、插件清单、站点授权与安装状态。
type View struct {
	App
	Settings []SettingField `json:"settingsSchema"`
	Manifest map[string]any `json:"manifest,omitempty"`
	// H5Url 站点 H5 入口完整 URL；前端小程序/APP 打开 webview 时使用。
	H5Url         string       `json:"h5Url,omitempty"`
	Installed     bool         `json:"installed"`
	Install       *InstallView `json:"install,omitempty"`
	EntitleSource string       `json:"entitleSource,omitempty"`
	// Licensed 表示框架平台是否已从官方市场获得该应用授权；未授权时租户不可见。
	Licensed bool         `json:"licensed"`
	License  *LicenseView `json:"license,omitempty"`
	// Builtin 表示应用来自框架内置目录，随版本同步，不可删除。
	Builtin bool `json:"builtin"`
	// Editable 表示平台可完整编辑；官方应用只能修改售价与配置项。
	Editable bool `json:"editable"`
	// LatestVersion 官方目录中的最新版本号；仅官方来源应用参与升级判断。
	LatestVersion string `json:"latestVersion,omitempty"`
	// Upgradable 表示当前版本低于官方最新版本。
	Upgradable bool `json:"upgradable"`
}

// LicenseView 平台授权视图。
type LicenseView struct {
	Status      string     `json:"status"`
	Source      string     `json:"source"`
	LicenseKey  string     `json:"licenseKey,omitempty"`
	Trial       bool       `json:"trial"`
	AcquiredAt  *time.Time `json:"acquiredAt,omitempty"`
	ExpireAt    *time.Time `json:"expireAt,omitempty"`
	MarketAppID string     `json:"marketAppId,omitempty"`
}

func toLicenseView(row PlatformLicense) LicenseView {
	return LicenseView{
		Status: row.Status, Source: row.Source, LicenseKey: row.LicenseKey, Trial: row.Trial,
		AcquiredAt: row.AcquiredAt, ExpireAt: row.ExpireAt, MarketAppID: row.MarketAppID,
	}
}

// isEditableApp 判断应用是否允许完整编辑：自建应用可改标识、入口路径与插件清单，
// 内置与应用市场安装的应用只允许编辑名称、图标、封面、分类、简介等基础信息。
func (s *Service) isEditableApp(ctx context.Context, row *App) bool {
	if isBuiltinRow(*row) {
		return false
	}
	licenses, err := s.licenseMap(ctx)
	if err != nil {
		return false
	}
	return editableOf(*row, licenses[row.ID])
}

// editableOf 自建（本地授权）应用允许完整编辑；内置目录与市场授权应用只开放基础信息。
func editableOf(row App, lic PlatformLicense) bool {
	return !isBuiltinRow(row) && lic.Source != LicenseSourceHub && lic.Source != LicenseSourceLegacy
}

// applyLicense 将平台授权状态写入视图。
func (s *Service) applyLicense(view *View, row PlatformLicense) {
	if row.ID == "" {
		view.Licensed = false
		return
	}
	item := toLicenseView(row)
	view.License = &item
	view.Licensed = s.licenseUsable(row)
}

// licenseMap 查询全部平台授权。
func (s *Service) licenseMap(ctx context.Context) (map[string]PlatformLicense, error) {
	var rows []PlatformLicense
	if err := s.platform(ctx).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make(map[string]PlatformLicense, len(rows))
	for _, row := range rows {
		out[row.AppID] = row
	}
	return out, nil
}

// isLicensed 判断框架平台是否已获得指定应用的授权。
func (s *Service) isLicensed(ctx context.Context, appID string) (bool, error) {
	var row PlatformLicense
	err := s.platform(ctx).Where("app_id = ?", appID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, core.Internal(err)
	}
	return s.licenseUsable(row), nil
}

// ensureLicense 幂等写入平台授权（自建应用、离线导入等本地来源）。
func (s *Service) ensureLicense(ctx context.Context, appRow *App, source string) error {
	now := nowUTC()
	row := PlatformLicense{
		ID: core.NewID(), AppID: appRow.ID, AppCode: appRow.Code,
		Status: LicenseStatusActive, Source: source, AcquiredAt: &now,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.platform(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// InstallView 安装视图。
type InstallView struct {
	AppInstall
	Settings map[string]any `json:"settings"`
}

func toView(row App) View {
	fields := []SettingField{}
	if strings.TrimSpace(row.SettingsSchemaJSON) != "" {
		_ = json.Unmarshal([]byte(row.SettingsSchemaJSON), &fields)
	}
	manifest := map[string]any{}
	if strings.TrimSpace(row.ManifestJSON) != "" {
		_ = json.Unmarshal([]byte(row.ManifestJSON), &manifest)
	}
	// 仅官方/内置来源应用与官方目录比对版本，本地私有应用不参与升级提示。
	latest, upgradable := "", false
	if row.Source == SourceOfficial || row.Source == SourceBuiltin {
		if item, ok := catalogApp(row.Code); ok {
			latest = item.Version
			upgradable = versionLess(row.Version, item.Version)
		}
	}
	return View{App: row, Settings: fields, Manifest: manifest, Builtin: isBuiltinRow(row), LatestVersion: latest, Upgradable: upgradable}
}

// versionLess 判断版本 a 是否低于版本 b（按点分数字段比较）。
func versionLess(a, b string) bool {
	pa := strings.Split(strings.TrimPrefix(strings.TrimSpace(a), "v"), ".")
	pb := strings.Split(strings.TrimPrefix(strings.TrimSpace(b), "v"), ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

// isBuiltinRow 判断是否仍按内置应用处理：内置目录内的应用一旦转为本地私有来源，则按本地应用对待。
func isBuiltinRow(row App) bool {
	return isBuiltinAppCode(row.Code) && row.Source != SourcePrivate
}

// isBuiltinAppCode 判断是否为框架内置应用（随版本同步，不可删除）。
func isBuiltinAppCode(code string) bool {
	for _, item := range officialCatalog() {
		if item.Code == code {
			return true
		}
	}
	return false
}

// catalogApp 按标识取内置目录定义。
func catalogApp(code string) (Input, bool) {
	for _, item := range officialCatalog() {
		if item.Code == code {
			return item, true
		}
	}
	return Input{}, false
}

func toInstallView(row AppInstall) InstallView {
	settings := map[string]any{}
	if strings.TrimSpace(row.SettingsJSON) != "" {
		_ = json.Unmarshal([]byte(row.SettingsJSON), &settings)
	}
	return InstallView{AppInstall: row, Settings: settings}
}

func officialCatalog() []Input {
	return []Input{
		{
			Code: "ai-drawing", Name: "AI 绘画", Icon: "PictureFilled", Category: "创作",
			Source: SourceBuiltin, Author: "崇胜 AIGC 官方", Version: "1.1.0",
			Summary:     "文生图工作台，支持尺寸与风格预设。",
			Description: "安装后站点开放 AI 绘画入口，租户可配置默认尺寸与默认风格，用量按计费规则结算。",
			EntryPath:   "/image", Status: StatusPublished,
			Settings: []SettingField{
				{Key: "defaultSize", Label: "默认尺寸", Type: "text", Placeholder: "1024x1024", Default: "1024x1024"},
				{Key: "style", Label: "默认风格", Type: "text", Placeholder: "例如：水彩、赛博朋克", Default: "写实"},
			},
		},
		{
			Code: "short-video", Name: "短视频生成", Icon: "VideoCamera", Category: "创作",
			Source: SourceBuiltin, Author: "崇胜 AIGC 官方", Version: "1.0.0",
			Summary:     "脚本到成片的短视频生成能力。",
			Description: "安装后开放短视频生成能力，可配置画幅与时长；视频能力依赖平台已接入的视频厂商。",
			EntryPath:   "/video", Status: StatusPublished,
			Settings: []SettingField{
				{Key: "ratio", Label: "默认画幅", Type: "select", Default: "9:16"},
				{Key: "duration", Label: "默认时长（秒）", Type: "number", Default: "15"},
			},
		},
		{
			Code: "voice-studio", Name: "语音工坊", Icon: "Microphone", Category: "创作",
			Source: SourceBuiltin, Author: "崇胜 AIGC 官方", Version: "1.0.0",
			Summary:     "文本转语音与多角色配音。",
			Description: "安装后开放语音合成能力，可配置语言与默认音色；语音能力依赖平台已接入的音频厂商。",
			EntryPath:   "/speech", Status: StatusPublished,
			Settings: []SettingField{
				{Key: "language", Label: "语言", Type: "select", Default: "zh"},
				{Key: "voice", Label: "默认音色", Type: "text", Default: "female-calm"},
			},
		},
		{
			Code: "music-studio", Name: "音乐工坊", Icon: "Headset", Category: "创作",
			Source: SourceBuiltin, Author: "崇胜 AIGC 官方", Version: "1.0.0",
			Summary:     "按描述生成配乐与短音乐。",
			Description: "安装后开放音乐生成能力，可设置默认风格与时长；音乐能力依赖平台已接入的音频厂商。",
			EntryPath:   "/music", Status: StatusPublished,
			Settings: []SettingField{
				{Key: "style", Label: "默认风格", Type: "text", Placeholder: "例如：轻音乐、电子", Default: "轻音乐"},
				{Key: "duration", Label: "默认时长（秒）", Type: "number", Default: "10"},
			},
		},
		{
			Code: "ai-chat", Name: "AI 对话", Icon: "ChatDotRound", Category: "创作",
			Source: SourceBuiltin, Author: "崇胜 AIGC 官方", Version: "1.0.0",
			Summary:     "多轮对话、文案写作与方案策划。",
			Description: "安装后开放 AI 对话入口，支持多轮上下文、图片附件与历史会话；对话能力依赖平台已接入的文本厂商。",
			EntryPath:   "/chat", Status: StatusPublished,
			Settings: []SettingField{
				{Key: "welcome", Label: "欢迎语", Type: "text", Placeholder: "例如：有什么可以帮你？", Default: "有什么可以帮你？"},
			},
		},
		{
			Code: "digital-human", Name: "数字人", Icon: "Avatar", Category: "创作",
			Source: SourceBuiltin, Author: "崇胜 AIGC 官方", Version: "1.0.0",
			Summary:     "上传形象图片，文本或音频驱动口型生成视频。",
			Description: "安装后开放数字人视频生成能力，可设置默认清晰度；能力依赖平台已接入的数字人厂商。",
			EntryPath:   "/digital", Status: StatusPublished,
			Settings: []SettingField{
				{Key: "resolution", Label: "默认清晰度", Type: "select", Default: "720p"},
			},
		},
	}
}

// SyncOfficial 同步官方目录（离线内置源），按 code 幂等更新。
func (s *Service) SyncOfficial(ctx context.Context) (int, error) {
	count := 0
	for _, item := range officialCatalog() {
		var row App
		// 含软删除记录：历史删除的内置应用需恢复，否则重建会触发 code 唯一约束冲突。
		err := s.db.WithContext(ctx).Unscoped().Where("code = ?", item.Code).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if _, err := s.Save(ctx, "", item); err != nil {
				return count, err
			}
			count++
			continue
		}
		if err != nil {
			return count, core.Internal(err)
		}
		// 内置条目一旦转为本地私有应用，官方目录不再干预（包括恢复已删除记录）。
		if row.Source == SourcePrivate {
			continue
		}
		if row.DeletedAt.Valid {
			if err := s.db.WithContext(ctx).Unscoped().Model(&App{}).Where("id = ?", row.ID).
				Update("deleted_at", nil).Error; err != nil {
				return count, core.Internal(err)
			}
			row.DeletedAt = gorm.DeletedAt{}
		}
		// 已存在时不覆盖租户可能修改过的状态与名称，仅补齐配置声明与入口。
		if strings.TrimSpace(row.SettingsSchemaJSON) == "" || row.SettingsSchemaJSON == "[]" {
			if _, err := s.Save(ctx, row.ID, item); err != nil {
				return count, err
			}
			count++
			continue
		}
		if row.Source == SourceOfficial && row.EntryPath != item.EntryPath {
			if err := s.db.WithContext(ctx).Model(&App{}).Where("id = ?", row.ID).
				Update("entry_path", item.EntryPath).Error; err != nil {
				return count, core.Internal(err)
			}
			count++
		}
	}
	return count, nil
}

// ListQuery 应用列表的筛选与分页条件；PageSize 为 0 表示不分页、返回全部。
type ListQuery struct {
	Keyword  string
	Category string
	Status   string
	Page     int
	PageSize int
}

// PageResult 应用列表分页结果。
type PageResult struct {
	List     []View `json:"list"`
	Total    int    `json:"total"`
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
	// Categories 当前筛选结果里出现过的分类，供前端筛选下拉直接使用。
	Categories []string `json:"categories"`
}

// List 平台应用列表：仅本地应用与已获平台授权的官方应用；未购买的官方应用只在应用商城展示。
func (s *Service) List(ctx context.Context) ([]View, error) {
	res, err := s.ListPage(ctx, ListQuery{})
	if err != nil {
		return nil, err
	}
	return res.List, nil
}

// ListPage 按筛选条件返回应用列表，PageSize>0 时按页截取并返回总数。
// 官方应用需要有效平台授权才展示，该过滤依赖授权表，因此在内存里过滤后再分页。
func (s *Service) ListPage(ctx context.Context, q ListQuery) (*PageResult, error) {
	db := s.db.WithContext(ctx).Model(&App{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		db = db.Where("name LIKE ? OR code LIKE ? OR summary LIKE ?", like, like, like)
	}
	if category := strings.TrimSpace(q.Category); category != "" {
		db = db.Where("category = ?", category)
	}
	if status := strings.TrimSpace(q.Status); status != "" {
		db = db.Where("status = ?", status)
	}
	var rows []App
	if err := db.Order("updated_at desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	licenses, err := s.licenseMap(ctx)
	if err != nil {
		return nil, err
	}
	marketCache := s.loadMarketVersionCache()
	all := make([]View, 0, len(rows))
	for _, row := range rows {
		lic := licenses[row.ID]
		if row.Source == SourceOfficial && !s.licenseUsable(lic) {
			continue
		}
		view := toView(row)
		s.applyLicense(&view, licenses[row.ID])
		applyMarketVersion(&view, lic, marketCache)
		view.Editable = editableOf(row, lic)
		all = append(all, view)
	}
	total := len(all)
	seen := map[string]bool{}
	categories := make([]string, 0, 8)
	for _, view := range all {
		category := strings.TrimSpace(view.Category)
		if category == "" || seen[category] {
			continue
		}
		seen[category] = true
		categories = append(categories, category)
	}
	sort.Strings(categories)
	if q.PageSize <= 0 || q.PageSize > 100 {
		// 不分页时直接返回全部，保持旧接口行为。
		return &PageResult{List: all, Total: total, Page: 1, PageSize: total, Categories: categories}, nil
	}
	page := q.Page
	if page < 1 {
		page = 1
	}
	start := (page - 1) * q.PageSize
	if start > total {
		start = total
	}
	end := start + q.PageSize
	if end > total {
		end = total
	}
	return &PageResult{List: all[start:end], Total: total, Page: page, PageSize: q.PageSize, Categories: categories}, nil
}

// Get 应用详情。
func (s *Service) Get(ctx context.Context, id string) (*View, error) {
	row, err := s.find(ctx, id)
	if err != nil {
		return nil, err
	}
	view := toView(*row)
	licenses, err := s.licenseMap(ctx)
	if err != nil {
		return nil, err
	}
	s.applyLicense(&view, licenses[row.ID])
	applyMarketVersion(&view, licenses[row.ID], s.loadMarketVersionCache())
	view.Editable = editableOf(*row, licenses[row.ID])
	return &view, nil
}

// applyMarketVersion 用版本检查缓存填充市场应用的「最新版本 / 可升级」状态，查询列表时不访问市场。
func applyMarketVersion(view *View, lic PlatformLicense, cache marketVersionCache) {
	if view.Source != SourceMarket || lic.MarketAppID == "" {
		return
	}
	latest := cache.Versions[lic.MarketAppID]
	if latest == "" {
		return
	}
	view.LatestVersion = latest
	view.Upgradable = versionLess(view.Version, latest)
}

func (s *Service) find(ctx context.Context, id string) (*App, error) {
	var row App
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("应用不存在")
		}
		return nil, core.Internal(err)
	}
	return &row, nil
}

// FindByCode 按应用标识查找目录条目。
func (s *Service) FindByCode(ctx context.Context, code string) (*View, error) {
	var row App
	if err := s.db.WithContext(ctx).Where("code = ?", strings.TrimSpace(code)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("应用不存在")
		}
		return nil, core.Internal(err)
	}
	view := toView(row)
	return &view, nil
}

// EnabledInstallByCode 查询租户已启用（且应用已上架、已授权）的安装记录。
func (s *Service) EnabledInstallByCode(ctx context.Context, code string) (*View, error) {
	var row App
	if err := s.db.WithContext(ctx).Where("code = ?", strings.TrimSpace(code)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("应用不存在")
		}
		return nil, core.Internal(err)
	}
	var inst AppInstall
	if err := s.conn(ctx).Where("app_id = ? AND status = ?", row.ID, InstallEnabled).First(&inst).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("应用未启用")
		}
		return nil, core.Internal(err)
	}
	if row.Status != StatusPublished {
		return nil, core.BadRequest("应用已下架")
	}
	if ok, err := s.isEntitled(ctx, &row); err != nil {
		return nil, err
	} else if !ok {
		return nil, core.BadRequest("应用未开通")
	}
	view := toView(row)
	item := toInstallView(inst)
	view.Installed = true
	view.Install = &item
	return &view, nil
}

// Save 创建或更新应用目录。
func (s *Service) Save(ctx context.Context, id string, in Input) (*View, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, core.BadRequest("应用名称不能为空")
	}
	in.Code = strings.TrimSpace(in.Code)
	if in.Code == "" && id == "" {
		return nil, core.BadRequest("应用标识不能为空")
	}
	if in.Source != SourcePrivate && in.Source != SourceBuiltin {
		in.Source = SourceOfficial
	}
	if in.Status != StatusOffline {
		in.Status = StatusPublished
	}
	if in.Version == "" {
		in.Version = "1.0.0"
	}
	if in.Price < 0 {
		return nil, core.BadRequest("应用售价不能为负数")
	}
	if in.WholesalePrice < 0 {
		return nil, core.BadRequest("应用批发价不能为负数")
	}
	rawSettings, err := json.Marshal(in.Settings)
	if err != nil {
		return nil, core.BadRequest("配置声明格式错误")
	}
	var rawManifest []byte
	if in.Manifest != nil {
		rawManifest, err = json.Marshal(in.Manifest)
		if err != nil {
			return nil, core.BadRequest("插件清单格式错误")
		}
	}
	now := nowUTC()
	var row App
	creating := id == ""
	if id != "" {
		existing, err := s.find(ctx, id)
		if err != nil {
			return nil, err
		}
		row = *existing
		// 内置、官方与应用市场应用只允许修改基础信息：
		// 标识、入口路径、插件清单、配置项与商业字段均以现有记录为准。
		if !s.isEditableApp(ctx, existing) {
			in.Code = row.Code
			in.EntryPath = row.EntryPath
			in.Source = row.Source
			in.WholesalePrice = row.WholesalePrice
			in.Price = row.Price
			in.Manifest = nil
			// 配置项由应用包内置定义，不允许通过保存接口增删或修改。
			rawSettings = []byte(row.SettingsSchemaJSON)
		}
		// 应用市场应用与内置应用的作者、版本由应用包与发布方维护，不允许本地修改。
		if existing.Source == SourceMarket || existing.Source == SourceBuiltin || isBuiltinRow(*existing) {
			in.Author = row.Author
			in.Version = row.Version
		}
		// 平台未获得授权的应用不可上架，避免向租户暴露。
		if in.Status == StatusPublished {
			licensed, err := s.isLicensed(ctx, row.ID)
			if err != nil {
				return nil, err
			}
			if !licensed {
				return nil, core.BadRequest("平台尚未获得该应用授权，请先在应用商城购买后再上架")
			}
		}
	} else {
		row = App{ID: core.NewID(), CreatedAt: now, Entitled: true, ManifestJSON: "{}"}
	}
	if in.Code != "" {
		var dup int64
		if err := s.db.WithContext(ctx).Model(&App{}).Where("code = ? AND id <> ?", in.Code, row.ID).Count(&dup).Error; err != nil {
			return nil, core.Internal(err)
		}
		if dup > 0 {
			return nil, core.BadRequest("应用标识已存在")
		}
		row.Code = in.Code
	}
	row.Name = in.Name
	row.Icon = in.Icon
	row.Cover = in.Cover
	row.Category = in.Category
	row.Source = in.Source
	row.Summary = in.Summary
	row.Description = in.Description
	row.Author = in.Author
	row.Version = in.Version
	row.Status = in.Status
	row.WholesalePrice = in.WholesalePrice
	row.Price = in.Price
	row.EntryPath = in.EntryPath
	row.SettingsSchemaJSON = string(rawSettings)
	if rawManifest != nil {
		row.ManifestJSON = string(rawManifest)
	}
	if in.Entitled != nil {
		row.Entitled = *in.Entitled
	}
	row.EntitleReason = in.EntitleNote
	row.UpdatedAt = now
	if err := s.db.WithContext(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	// GORM 对带 default 标签的布尔零值会交给数据库默认值，这里显式回写授权状态。
	if in.Entitled != nil && !*in.Entitled {
		row.Entitled = false
		if err := s.db.WithContext(ctx).Model(&App{}).Where("id = ?", row.ID).
			Updates(map[string]any{"entitled": false, "entitle_reason": in.EntitleNote}).Error; err != nil {
			return nil, core.Internal(err)
		}
	}
	// 平台自建应用默认视为已获得授权。
	if creating {
		if err := s.ensureLicense(ctx, &row, LicenseSourceLocal); err != nil {
			return nil, err
		}
	}
	// 保存成功后记录当前状态快照，内容重复时跳过。
	s.snapshotVersion(ctx, &row, true)
	view := toView(row)
	if licenses, err := s.licenseMap(ctx); err == nil {
		s.applyLicense(&view, licenses[row.ID])
		view.Editable = editableOf(row, licenses[row.ID])
	}
	s.syncPermissions(ctx)
	return &view, nil
}

// Delete 删除应用目录；官方目录条目不允许删除，避免影响应用商城。
func (s *Service) Delete(ctx context.Context, id string) error {
	row, err := s.find(ctx, id)
	if err != nil {
		// 删除保持幂等：不存在的应用直接视为已删除。
		if core.AsAppError(err).Code == core.CodeNotFound {
			return nil
		}
		return err
	}
	// 内置应用与官方目录应用不允许删除；应用市场安装、平台自建应用支持卸载。
	if isBuiltinRow(*row) || row.Source == SourceOfficial {
		return core.BadRequest("内置/官方应用不支持删除；如需对站点隐藏，请将其下架")
	}
	// 仅允许删除已下架的应用，避免在售应用被误删。
	if row.Status != StatusOffline {
		return core.BadRequest("请先下架应用再删除")
	}
	if err := s.db.WithContext(ctx).Delete(&App{}, "id = ?", id).Error; err != nil {
		return core.Internal(err)
	}
	// 删除后应用不再可用，同时停止仍在运行的插件进程，避免列表残留与文件占用。
	if s.pluginStopper != nil {
		if code := strings.TrimSpace(row.Code); code != "" {
			s.pluginStopper(code)
		}
	}
	s.syncPermissions(ctx)
	return nil
}

// Purge 彻底卸载应用：停止插件进程、删除安装文件与平台授权，并清理所有站点的安装/授权记录。
// 内置与官方目录应用不允许彻底卸载；应用下架后才可执行，避免误删在售应用。
func (s *Service) Purge(ctx context.Context, id string) error {
	row, err := s.find(ctx, id)
	if err != nil {
		// 保持幂等：已不存在直接视为卸载完成。
		if core.AsAppError(err).Code == core.CodeNotFound {
			return nil
		}
		return err
	}
	if isBuiltinRow(*row) || row.Source == SourceOfficial {
		return core.BadRequest("内置/官方应用不支持彻底卸载")
	}
	if row.Status != StatusOffline {
		return core.BadRequest("请先下架应用再彻底卸载")
	}
	code := strings.TrimSpace(row.Code)
	if code == "" || filepath.Base(code) != code {
		return core.BadRequest("应用标识不合法")
	}

	// 1. 停止插件子进程，释放可执行文件与目录占用。
	if s.pluginStopper != nil {
		s.pluginStopper(code)
	}

	// 2. 清理各站点库里的安装与授权记录；购买订单保留用于财务审计。
	if s.tenantDataPurger != nil {
		if err := s.tenantDataPurger(ctx, row.ID, code); err != nil {
			return err
		}
	}

	// 3. 删除安装文件：市场/zip 安装目录与旧版本地插件目录。
	if err := removeAppDir(filepath.Join(s.storageDir(), "apps", code), manifestCommand(row.ManifestJSON)); err != nil {
		slog.Warn("remove app install dir failed", "app", code, "error", err)
		return core.Internal(err)
	}
	_ = os.RemoveAll(filepath.Join("plugins", code))

	// 4. 硬删除平台侧数据：授权、版本快照、应用目录。
	if err := s.platform(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Unscoped().Where("app_id = ?", row.ID).Delete(&PlatformLicense{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("app_id = ?", row.ID).Delete(&AppVersion{}).Error; err != nil {
			return err
		}
		return tx.Unscoped().Delete(&App{}, "id = ?", row.ID).Error
	}); err != nil {
		return core.Internal(err)
	}
	s.syncPermissions(ctx)
	return nil
}

// GrantApps 为站点显式开通应用并写入授权范围标记；appIDs 为空表示不开放任何应用。
func (s *Service) GrantApps(ctx context.Context, tenantID string, appIDs []string) error {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return core.BadRequest("站点不存在")
	}
	now := nowUTC()
	db := s.platform(ctx)
	scope := AppTenantScope{TenantID: tenantID, CreatedAt: now, UpdatedAt: now}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&scope).Error; err != nil {
		return core.Internal(err)
	}
	ids := make([]string, 0, len(appIDs))
	seen := make(map[string]struct{}, len(appIDs))
	for _, id := range appIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	var apps []App
	if err := db.Where("id IN ?", ids).Find(&apps).Error; err != nil {
		return core.Internal(err)
	}
	if len(apps) != len(ids) {
		return core.BadRequest("部分应用不存在")
	}
	rows := make([]AppEntitlement, 0, len(apps))
	for _, item := range apps {
		rows = append(rows, AppEntitlement{
			TenantBase: database.TenantBase{TenantID: tenantID},
			ID:         core.NewID(), AppID: item.ID, AppCode: item.Code, Source: EntitleSourceGrant,
			CreatedAt: now, UpdatedAt: now,
		})
	}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// TenantAppView 平台视角的站点应用授权状态。
type TenantAppView struct {
	App
	Licensed      bool   `json:"licensed"`
	Granted       bool   `json:"granted"`
	Installed     bool   `json:"installed"`
	EntitleSource string `json:"entitleSource,omitempty"`
}

// TenantApps 列出应用目录及指定站点的授权、安装状态，供平台为站点开通应用。
func (s *Service) TenantApps(ctx context.Context, tenantID string) ([]TenantAppView, error) {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return nil, core.BadRequest("站点不存在")
	}
	db := s.platform(ctx)
	var apps []App
	if err := db.Order("updated_at desc").Find(&apps).Error; err != nil {
		return nil, core.Internal(err)
	}
	licenses, err := s.licenseMap(ctx)
	if err != nil {
		return nil, err
	}
	var entitlements []AppEntitlement
	if err := db.Where("tenant_id = ?", tenantID).Find(&entitlements).Error; err != nil {
		return nil, core.Internal(err)
	}
	var installs []AppInstall
	if err := db.Where("tenant_id = ?", tenantID).Find(&installs).Error; err != nil {
		return nil, core.Internal(err)
	}
	entMap := make(map[string]AppEntitlement, len(entitlements))
	for _, row := range entitlements {
		entMap[row.AppID] = row
	}
	installSet := make(map[string]struct{}, len(installs))
	for _, row := range installs {
		installSet[row.AppID] = struct{}{}
	}
	out := make([]TenantAppView, 0, len(apps))
	for _, row := range apps {
		view := TenantAppView{App: row}
		if license, ok := licenses[row.ID]; ok {
			view.Licensed = s.licenseUsable(license)
		}
		if ent, ok := entMap[row.ID]; ok {
			view.Granted = true
			view.EntitleSource = ent.Source
		}
		if _, ok := installSet[row.ID]; ok {
			view.Installed = true
		}
		out = append(out, view)
	}
	return out, nil
}

// SetTenantApps 设置站点由平台赠送的应用授权：新增勾选应用，收回取消勾选的应用。
// 站点自行购买获得的授权不受影响；授权被全部收回时同步卸载该应用。
func (s *Service) SetTenantApps(ctx context.Context, tenantID string, appIDs []string) error {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return core.BadRequest("站点不存在")
	}
	db := s.platform(ctx)
	ids := make([]string, 0, len(appIDs))
	seen := make(map[string]struct{}, len(appIDs))
	for _, id := range appIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	var apps []App
	if len(ids) > 0 {
		if err := db.Where("id IN ?", ids).Find(&apps).Error; err != nil {
			return core.Internal(err)
		}
		if len(apps) != len(ids) {
			return core.BadRequest("部分应用不存在")
		}
		// 平台未获得有效许可（不存在/已撤销/已过期）的应用不可赠送给站点。
		licenses, err := s.licenseMap(ctx)
		if err != nil {
			return err
		}
		for _, item := range apps {
			if item.Source == SourcePrivate {
				continue
			}
			license, ok := licenses[item.ID]
			if !ok || !s.licenseUsable(license) {
				return core.BadRequest("应用未获得平台有效授权，无法赠送给站点：" + item.Name)
			}
		}
	}
	now := nowUTC()
	// revokedCodes 记录因授权被收回而卸载的应用，事务提交后停止对应插件进程。
	revokedCodes := make([]string, 0)
	if err := db.Transaction(func(tx *gorm.DB) error {
		scope := AppTenantScope{TenantID: tenantID, CreatedAt: now, UpdatedAt: now}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&scope).Error; err != nil {
			return core.Internal(err)
		}
		var granted []AppEntitlement
		if err := tx.Where("tenant_id = ? AND source = ?", tenantID, EntitleSourceGrant).Find(&granted).Error; err != nil {
			return core.Internal(err)
		}
		keep := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			keep[id] = struct{}{}
		}
		for _, row := range granted {
			if _, ok := keep[row.AppID]; ok {
				continue
			}
			if err := tx.Delete(&AppEntitlement{}, "id = ?", row.ID).Error; err != nil {
				return core.Internal(err)
			}
			var remain int64
			if err := tx.Model(&AppEntitlement{}).Where("tenant_id = ? AND app_id = ?", tenantID, row.AppID).
				Count(&remain).Error; err != nil {
				return core.Internal(err)
			}
			if remain == 0 {
				if err := tx.Where("tenant_id = ? AND app_id = ?", tenantID, row.AppID).
					Delete(&AppInstall{}).Error; err != nil {
					return core.Internal(err)
				}
				if code := strings.TrimSpace(row.AppCode); code != "" {
					revokedCodes = append(revokedCodes, code)
				}
			}
		}
		existing := make(map[string]struct{}, len(granted))
		for _, row := range granted {
			existing[row.AppID] = struct{}{}
		}
		rows := make([]AppEntitlement, 0, len(apps))
		for _, item := range apps {
			if _, ok := existing[item.ID]; ok {
				continue
			}
			rows = append(rows, AppEntitlement{
				TenantBase: database.TenantBase{TenantID: tenantID},
				ID:         core.NewID(), AppID: item.ID, AppCode: item.Code, Source: EntitleSourceGrant,
				CreatedAt: now, UpdatedAt: now,
			})
		}
		if len(rows) > 0 {
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error; err != nil {
				return core.Internal(err)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	// 授权被全部收回后对应应用已卸载，停止仍在运行的插件子进程；再次访问时会按需拉起。
	if s.pluginStopper != nil {
		for _, code := range revokedCodes {
			s.pluginStopper(code)
		}
	}
	return nil
}

// entitlementState 返回当前站点已授权应用，以及站点是否已显式配置应用范围。
func (s *Service) entitlementState(ctx context.Context) (map[string]AppEntitlement, bool, error) {
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return nil, false, err
	}
	var scope AppTenantScope
	err = s.platform(ctx).Where("tenant_id = ?", tenantID).First(&scope).Error
	scoped := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, core.Internal(err)
	}
	var rows []AppEntitlement
	if err := s.conn(ctx).Find(&rows).Error; err != nil {
		return nil, false, core.Internal(err)
	}
	out := make(map[string]AppEntitlement, len(rows))
	for _, row := range rows {
		out[row.AppID] = row
	}
	return out, scoped, nil
}

// isEntitled 判断当前站点是否可使用指定应用：全局授权 + 站点授权范围。
func (s *Service) isEntitled(ctx context.Context, appRow *App) (bool, error) {
	if !appRow.Entitled {
		return false, nil
	}
	// 官方/内置/市场应用需要平台侧有效许可；自建私有应用不受许可限制。
	if appRow.Source != SourcePrivate {
		licenses, err := s.licenseMap(ctx)
		if err != nil {
			return false, err
		}
		license, ok := licenses[appRow.ID]
		if !ok || !s.licenseUsable(license) {
			return false, nil
		}
	}
	ents, scoped, err := s.entitlementState(ctx)
	if err != nil {
		return false, err
	}
	if !scoped {
		// 升级前的存量站点没有范围标记，沿用全局授权。
		return true, nil
	}
	_, ok := ents[appRow.ID]
	return ok, nil
}

func (s *Service) grantToTenant(ctx context.Context, tenantID string, appRow *App, source string) error {
	return s.grantToTenantTx(s.platform(ctx), tenantID, appRow, source)
}

func (s *Service) grantToTenantTx(tx *gorm.DB, tenantID string, appRow *App, source string) error {
	now := nowUTC()
	row := AppEntitlement{
		TenantBase: database.TenantBase{TenantID: tenantID},
		ID:         core.NewID(), AppID: appRow.ID, AppCode: appRow.Code, Source: source,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// Market 租户可见市场：平台已授权 + 已上架应用，附带站点授权与安装状态。
func (s *Service) Market(ctx context.Context) ([]View, error) {
	var rows []App
	if err := s.db.WithContext(ctx).Where("status = ?", StatusPublished).Order("category asc, name asc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	licenses, err := s.licenseMap(ctx)
	if err != nil {
		return nil, err
	}
	installs, err := s.installedMap(ctx)
	if err != nil {
		return nil, err
	}
	ents, scoped, err := s.entitlementState(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(rows))
	for _, row := range rows {
		view := toView(row)
		// 授权状态只用于展示；运行时拦截由市场注入到插件内的授权守卫负责。
		view.Licensed = s.licenseUsable(licenses[row.ID])
		if row.Source != SourcePrivate && !view.Licensed {
			// 平台许可不可用时，租户侧与实际可用状态保持一致：不可授权、不可安装。
			view.Entitled = false
			view.EntitleSource = ""
		}
		if scoped {
			if ent, ok := ents[row.ID]; ok {
				if row.Source == SourcePrivate || view.Licensed {
					view.EntitleSource = ent.Source
				} else {
					view.Entitled = false
				}
			} else {
				view.Entitled = false
			}
		}
		if inst, ok := installs[row.ID]; ok {
			item := toInstallView(inst)
			view.Installed = true
			view.Install = &item
			// 租户自定义封面优先于平台目录封面。
			if strings.TrimSpace(inst.Cover) != "" {
				view.Cover = inst.Cover
			}
		}
		out = append(out, view)
	}
	// 租户后台按安装时间展示：已安装的排前面，最新安装的最靠前，未安装的保持分类与名称顺序。
	sort.SliceStable(out, func(i, j int) bool {
		left, right := out[i], out[j]
		if left.Installed != right.Installed {
			return left.Installed
		}
		if !left.Installed {
			return false
		}
		var leftAt, rightAt time.Time
		if left.Install != nil {
			leftAt = left.Install.InstalledAt
		}
		if right.Install != nil {
			rightAt = right.Install.InstalledAt
		}
		return leftAt.After(rightAt)
	})
	return out, nil
}

func (s *Service) installedMap(ctx context.Context) (map[string]AppInstall, error) {
	var rows []AppInstall
	if err := s.conn(ctx).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make(map[string]AppInstall, len(rows))
	for _, row := range rows {
		out[row.AppID] = row
	}
	return out, nil
}

// Installed 租户已安装应用。
func (s *Service) Installed(ctx context.Context) ([]View, error) {
	var installs []AppInstall
	if err := s.conn(ctx).Order("installed_at desc").Find(&installs).Error; err != nil {
		return nil, core.Internal(err)
	}
	if len(installs) == 0 {
		return []View{}, nil
	}
	ids := make([]string, 0, len(installs))
	for _, row := range installs {
		ids = append(ids, row.AppID)
	}
	var apps []App
	if err := s.db.WithContext(ctx).Where("id IN ?", ids).Find(&apps).Error; err != nil {
		return nil, core.Internal(err)
	}
	appMap := make(map[string]App, len(apps))
	for _, row := range apps {
		appMap[row.ID] = row
	}
	out := make([]View, 0, len(installs))
	for _, inst := range installs {
		app, ok := appMap[inst.AppID]
		if !ok {
			continue
		}
		view := toView(app)
		item := toInstallView(inst)
		view.Installed = true
		view.Install = &item
		// 租户自定义封面优先于平台目录封面。
		if strings.TrimSpace(inst.Cover) != "" {
			view.Cover = inst.Cover
		}
		out = append(out, view)
	}
	return out, nil
}

// Install 安装或重新安装应用。
func (s *Service) Install(ctx context.Context, appID string, settings map[string]any) (*View, error) {
	appRow, err := s.find(ctx, appID)
	if err != nil {
		return nil, err
	}
	if appRow.Status != StatusPublished {
		return nil, core.BadRequest("应用已下架，暂不可安装")
	}
	if ok, err := s.isEntitled(ctx, appRow); err != nil {
		return nil, err
	} else if !ok {
		if !appRow.Entitled {
			reason := strings.TrimSpace(appRow.EntitleReason)
			if reason == "" {
				reason = "站点未获得该应用授权"
			}
			return nil, core.BadRequest("应用未授权：" + reason)
		}
		return nil, core.BadRequest("应用未开通，请先购买或联系平台开通")
	}
	fields := []SettingField{}
	_ = json.Unmarshal([]byte(appRow.SettingsSchemaJSON), &fields)
	if settings == nil {
		settings = map[string]any{}
	}
	for _, f := range fields {
		if f.Default != "" {
			if _, ok := settings[f.Key]; !ok {
				settings[f.Key] = f.Default
			}
		}
		if f.Required {
			if v, ok := settings[f.Key]; !ok || strings.TrimSpace(toString(v)) == "" {
				return nil, core.BadRequest("请填写配置项：" + f.Label)
			}
		}
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return nil, core.BadRequest("配置内容不合法")
	}
	now := nowUTC()
	var row AppInstall
	err = s.conn(ctx).Where("app_id = ?", appID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = AppInstall{
			ID: core.NewID(), AppID: appRow.ID, AppCode: appRow.Code, Version: appRow.Version,
			Status: InstallEnabled, InstalledAt: now, UpdatedAt: now,
		}
		row.UpdatedAt = now
		row.SettingsJSON = string(raw)
		if err := s.conn(ctx).Create(&row).Error; err != nil {
			return nil, core.Internal(err)
		}
	} else if err != nil {
		return nil, core.Internal(err)
	} else {
		row.Status = InstallEnabled
		row.Version = appRow.Version
		row.SettingsJSON = string(raw)
		row.UpdatedAt = now
		if err := s.conn(ctx).Save(&row).Error; err != nil {
			return nil, core.Internal(err)
		}
	}
	view := toView(*appRow)
	item := toInstallView(row)
	view.Installed = true
	view.Install = &item
	return &view, nil
}

// UpdateSettings 更新安装配置。
func (s *Service) UpdateSettings(ctx context.Context, installID string, settings map[string]any) (*InstallView, error) {
	row, err := s.findInstall(ctx, installID)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return nil, core.BadRequest("配置内容不合法")
	}
	row.SettingsJSON = string(raw)
	row.UpdatedAt = nowUTC()
	if err := s.conn(ctx).Save(row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toInstallView(*row)
	return &view, nil
}

// UpdateCover 更新租户自定义应用封面；传空值表示回退平台目录封面。
func (s *Service) UpdateCover(ctx context.Context, installID, cover string) (*InstallView, error) {
	row, err := s.findInstall(ctx, installID)
	if err != nil {
		return nil, err
	}
	cover = strings.TrimSpace(cover)
	if len(cover) > 512 {
		return nil, core.BadRequest("封面地址过长")
	}
	row.Cover = cover
	row.UpdatedAt = nowUTC()
	if err := s.conn(ctx).Save(row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toInstallView(*row)
	return &view, nil
}

// SetStatus 启用 / 停用已安装应用。
func (s *Service) SetStatus(ctx context.Context, installID, status string) (*InstallView, error) {
	if status != InstallEnabled && status != InstallDisabled {
		return nil, core.BadRequest("状态不合法")
	}
	row, err := s.findInstall(ctx, installID)
	if err != nil {
		return nil, err
	}
	if status == InstallEnabled {
		appRow, err := s.find(ctx, row.AppID)
		if err != nil {
			return nil, err
		}
		if ok, err := s.isEntitled(ctx, appRow); err != nil {
			return nil, err
		} else if !ok {
			return nil, core.BadRequest("应用未开通，无法启用")
		}
	}
	row.Status = status
	row.UpdatedAt = nowUTC()
	if err := s.conn(ctx).Save(row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toInstallView(*row)
	return &view, nil
}

// Uninstall 卸载应用（软删除，可再次安装）。
func (s *Service) Uninstall(ctx context.Context, installID string) error {
	row, err := s.findInstall(ctx, installID)
	if err != nil {
		return err
	}
	if err := s.conn(ctx).Delete(&AppInstall{}, "id = ?", row.ID).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

func (s *Service) findInstall(ctx context.Context, id string) (*AppInstall, error) {
	var row AppInstall
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("安装记录不存在")
		}
		return nil, core.Internal(err)
	}
	return &row, nil
}

// EnabledApps 前台可见的已启用应用（站点渲染用）。
func (s *Service) EnabledApps(ctx context.Context) ([]View, error) {
	var installs []AppInstall
	if err := s.conn(ctx).Where("status = ?", InstallEnabled).Order("installed_at desc").Find(&installs).Error; err != nil {
		return nil, core.Internal(err)
	}
	if len(installs) == 0 {
		return []View{}, nil
	}
	ids := make([]string, 0, len(installs))
	for _, row := range installs {
		ids = append(ids, row.AppID)
	}
	var apps []App
	if err := s.db.WithContext(ctx).Where("id IN ? AND status = ?", ids, StatusPublished).Find(&apps).Error; err != nil {
		return nil, core.Internal(err)
	}
	appMap := make(map[string]App, len(apps))
	for _, row := range apps {
		appMap[row.ID] = row
	}
	ents, scoped, err := s.entitlementState(ctx)
	if err != nil {
		return nil, err
	}
	licenses, err := s.licenseMap(ctx)
	if err != nil {
		return nil, err
	}
	// best-effort 拿 H5 baseUrl，用于拼 webview 完整 URL；失败则留空让前端自己处理。
	base := ""
	if s.h5BaseUrl != nil {
		if got, err := s.h5BaseUrl(ctx); err == nil {
			base = strings.TrimRight(strings.TrimSpace(got), "/")
		}
	}
	out := make([]View, 0, len(installs))
	for _, inst := range installs {
		appRow, ok := appMap[inst.AppID]
		if !ok || !appRow.Entitled {
			continue
		}
		if _, ok := ents[appRow.ID]; scoped && !ok {
			continue
		}
		view := toView(appRow)
		// 授权状态只用于展示；运行时拦截由插件内置校验负责。
		view.Licensed = s.licenseUsable(licenses[appRow.ID])
		item := toInstallView(inst)
		view.Installed = true
		view.Install = &item
		// 租户自定义封面优先于平台目录封面。
		if strings.TrimSpace(inst.Cover) != "" {
			view.Cover = inst.Cover
		}
		if base != "" {
			path := strings.TrimSpace(view.EntryPath)
			if path == "" {
				if th, ok := view.Manifest["terminalHandlers"].(map[string]any); ok {
					for _, v := range th {
						if h, ok := v.(map[string]any); ok {
							if u, ok := h["url"].(string); ok && u != "" {
								path = u
								break
							}
						}
					}
				}
			}
			if path != "" {
				if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
					if !strings.HasPrefix(path, "/") {
						path = "/" + path
					}
					view.H5Url = base + path
				} else {
					view.H5Url = path
				}
			}
		}
		out = append(out, view)
	}
	return out, nil
}

// InstallStats 平台应用安装概览。
type InstallStats struct {
	AppID      string `json:"appId"`
	AppName    string `json:"appName"`
	Installs   int64  `json:"installs"`
	EnabledNum int64  `json:"enabled"`
}

// Stats 统计各应用安装数。
func (s *Service) Stats(ctx context.Context) ([]InstallStats, error) {
	var apps []App
	if err := s.db.WithContext(ctx).Order("name asc").Find(&apps).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make([]InstallStats, 0, len(apps))
	for _, app := range apps {
		var total, enabled int64
		if err := s.db.WithContext(ctx).Model(&AppInstall{}).Where("app_id = ?", app.ID).Count(&total).Error; err != nil {
			return nil, core.Internal(err)
		}
		if err := s.db.WithContext(ctx).Model(&AppInstall{}).Where("app_id = ? AND status = ?", app.ID, InstallEnabled).Count(&enabled).Error; err != nil {
			return nil, core.Internal(err)
		}
		out = append(out, InstallStats{AppID: app.ID, AppName: app.Name, Installs: total, EnabledNum: enabled})
	}
	return out, nil
}

// ---------- 站点应用购买 ----------

// PurchaseResult 购买结果：免费或余额支付时直接开通，在线支付返回收银台信息。
type PurchaseResult struct {
	Order   AppOrder       `json:"order"`
	Granted bool           `json:"granted"`
	Payment *PaymentResult `json:"payment,omitempty"`
}

func appOrderNo() string {
	return "A" + time.Now().UTC().Format("20060102150405") + strings.ToUpper(core.NewID()[20:])
}

// Purchase 租户购买应用：免费应用直接开通；付费应用按渠道支付或生成待确认订单。
func (s *Service) Purchase(ctx context.Context, appID, channel string) (*PurchaseResult, error) {
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return nil, err
	}
	appRow, err := s.find(ctx, appID)
	if err != nil {
		return nil, err
	}
	if appRow.Status != StatusPublished {
		return nil, core.BadRequest("应用已下架，暂不可购买")
	}
	if !appRow.Entitled {
		reason := strings.TrimSpace(appRow.EntitleReason)
		if reason == "" {
			reason = "应用暂未开放"
		}
		return nil, core.BadRequest("应用暂不可开通：" + reason)
	}
	if ok, err := s.isEntitled(ctx, appRow); err != nil {
		return nil, err
	} else if ok {
		return nil, core.Conflict("应用已开通，可直接安装")
	}
	channel = strings.ToLower(strings.TrimSpace(channel))
	now := nowUTC()
	order := AppOrder{
		TenantBase: database.TenantBase{TenantID: tenantID},
		ID:         core.NewID(), OrderNo: appOrderNo(),
		AppID: appRow.ID, AppCode: appRow.Code, AppName: appRow.Name,
		Amount: appRow.Price, Channel: channel, Status: OrderStatusPending,
		CreatedAt: now, UpdatedAt: now,
	}

	if appRow.Price <= 0 {
		// 免费应用直接开通即可，不生成 0 元订单，避免租户订单列表出现无意义的记录。
		if err := s.grantToTenant(ctx, tenantID, appRow, EntitleSourcePurchase); err != nil {
			return nil, err
		}
		return &PurchaseResult{Granted: true}, nil
	}

	switch channel {
	case PayChannelWallet:
		if s.gateway == nil {
			return nil, core.BadRequest("余额支付未开通，请选择其他支付方式")
		}
		if err := s.conn(ctx).Create(&order).Error; err != nil {
			return nil, core.Internal(err)
		}
		if err := s.gateway.PayWithWallet(ctx, tenantID, order.Amount, "app_order", order.ID, "购买应用："+appRow.Name); err != nil {
			// 扣款失败时清理占位订单，避免产生无法支付的待确认记录。
			_ = s.conn(ctx).Delete(&AppOrder{}, "id = ?", order.ID).Error
			return nil, err
		}
		paidAt := nowUTC()
		if err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&AppOrder{}).Where("id = ? AND status = ?", order.ID, OrderStatusPending).Updates(map[string]any{
				"status": OrderStatusPaid, "paid_at": paidAt, "updated_at": paidAt, "remark": "余额支付",
			})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return core.Conflict("订单状态不允许支付")
			}
			return s.grantToTenantTx(tx, tenantID, appRow, EntitleSourcePurchase)
		}); err != nil {
			// 扣款成功但订单/授权写入失败：退回已扣余额并清理占位订单，保持资金与权益一致。
			if rerr := s.gateway.RefundWallet(ctx, tenantID, order.Amount, "app_order", order.ID, "应用购买失败退款："+appRow.Name); rerr != nil {
				return nil, core.Internal(fmt.Errorf("应用开通失败且退款失败: %w", rerr))
			}
			_ = s.conn(ctx).Delete(&AppOrder{}, "id = ?", order.ID).Error
			return nil, err
		}
		order.Status = OrderStatusPaid
		order.PaidAt = &paidAt
		order.UpdatedAt = paidAt
		order.Remark = "余额支付"
		return &PurchaseResult{Order: order, Granted: true}, nil
	case PayChannelAlipay, PayChannelWechat:
		order.Remark = "在线支付：" + channel
		if err := s.conn(ctx).Create(&order).Error; err != nil {
			return nil, core.Internal(err)
		}
		payment := &PaymentResult{Channel: channel, Remark: "在线支付渠道未开通，订单已提交，请联系平台确认到账", Enabled: false}
		if s.gateway != nil {
			intent, err := s.gateway.CreatePaymentIntent(ctx, PaymentRequest{
				OrderID: order.ID, OrderNo: order.OrderNo, Amount: order.Amount, Channel: channel,
				NotifyBaseURL: paymentNotifyBase(ctx),
			})
			if err != nil {
				_ = s.conn(ctx).Delete(&AppOrder{}, "id = ?", order.ID).Error
				return nil, err
			}
			if intent != nil {
				payment = intent
			}
		}
		return &PurchaseResult{Order: order, Payment: payment}, nil
	default:
		return nil, core.BadRequest("请选择支付方式：余额、支付宝或微信")
	}
}

// MyOrders 当前站点应用订单。
func (s *Service) MyOrders(ctx context.Context) ([]AppOrder, error) {
	var rows []AppOrder
	// 免费应用不再生成订单，历史遗留的 0 元订单也不在租户订单里展示。
	if err := s.conn(ctx).Where("amount > 0").Order("created_at desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	if rows == nil {
		rows = []AppOrder{}
	}
	return rows, nil
}

// AppOrderPage 租户订单分页结果。
type AppOrderPage struct {
	List     []AppOrder `json:"list"`
	Total    int64      `json:"total"`
	Page     int        `json:"page"`
	PageSize int        `json:"pageSize"`
}

// MyOrdersPage 租户订单分页，按创建时间倒序。
func (s *Service) MyOrdersPage(ctx context.Context, page, pageSize int) (*AppOrderPage, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 12
	}
	var total int64
	if err := s.conn(ctx).Model(&AppOrder{}).Where("amount > 0").Count(&total).Error; err != nil {
		return nil, core.Internal(err)
	}
	var rows []AppOrder
	if err := s.conn(ctx).Where("amount > 0").Order("created_at desc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	if rows == nil {
		rows = []AppOrder{}
	}
	return &AppOrderPage{List: rows, Total: total, Page: page, PageSize: pageSize}, nil
}

// AppOrderView 平台订单视图，附带站点名称。
type AppOrderView struct {
	AppOrder
	TenantName string `json:"tenantName"`
}

// OrderQuery 平台订单筛选。
type OrderQuery struct {
	Status   string
	TenantID string
	Keyword  string
}

// ListOrders 平台应用订单列表。
func (s *Service) ListOrders(ctx context.Context, q OrderQuery) ([]AppOrderView, error) {
	db := s.platform(ctx).Model(&AppOrder{}).Where("amount > 0")
	if q.Status != "" {
		db = db.Where("status = ?", q.Status)
	}
	if q.TenantID != "" {
		db = db.Where("tenant_id = ?", q.TenantID)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		db = db.Where("app_name LIKE ? OR order_no LIKE ?", like, like)
	}
	var rows []AppOrder
	if err := db.Order("created_at desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	type tenantBrief struct {
		ID   string
		Name string
	}
	var tenants []tenantBrief
	if err := s.platform(ctx).Table("tenant").Select("id", "name").Find(&tenants).Error; err != nil {
		return nil, core.Internal(err)
	}
	names := make(map[string]string, len(tenants))
	for _, t := range tenants {
		names[t.ID] = t.Name
	}
	out := make([]AppOrderView, 0, len(rows))
	for _, row := range rows {
		out = append(out, AppOrderView{AppOrder: row, TenantName: names[row.TenantID]})
	}
	return out, nil
}

// ConfirmOrderByPayment 在线支付回调确认应用订单到账并开通应用，重复通知幂等返回。
func (s *Service) ConfirmOrderByPayment(ctx context.Context, tenantID, orderID, orderNo, tradeNo string) error {
	var order AppOrder
	if err := s.conn(ctx).Where("id = ? AND order_no = ?", orderID, orderNo).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("订单不存在")
		}
		return core.Internal(err)
	}
	if order.Status == OrderStatusPaid {
		return nil
	}
	if order.Status != OrderStatusPending {
		return core.Conflict("订单状态不允许确认")
	}
	appRow, err := s.find(ctx, order.AppID)
	if err != nil {
		return err
	}
	now := nowUTC()
	remark := strings.TrimSpace(order.Remark)
	if tradeNo != "" {
		remark = strings.TrimSpace(remark + " 交易号:" + tradeNo)
	}
	return s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&AppOrder{}).Where("id = ? AND status = ?", order.ID, OrderStatusPending).Updates(map[string]any{
			"status": OrderStatusPaid, "paid_at": now, "updated_at": now, "remark": remark,
		})
		if res.Error != nil {
			return core.Internal(res.Error)
		}
		if res.RowsAffected == 0 {
			var cur AppOrder
			if err := tx.Where("id = ?", order.ID).First(&cur).Error; err == nil && cur.Status == OrderStatusPaid {
				return nil
			}
			return core.Conflict("订单状态不允许确认")
		}
		return s.grantToTenantTx(tx, tenantID, appRow, EntitleSourcePurchase)
	})
}

// ConfirmOrder 平台确认应用订单到账并开通应用。
func (s *Service) ConfirmOrder(ctx context.Context, id string) (*AppOrder, error) {
	var order AppOrder
	if err := s.platform(ctx).Where("id = ?", id).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("订单不存在")
		}
		return nil, core.Internal(err)
	}
	if order.Status != OrderStatusPending {
		return nil, core.Conflict("订单状态不允许确认")
	}
	appRow, err := s.find(ctx, order.AppID)
	if err != nil {
		return nil, err
	}
	now := nowUTC()
	if err := s.platform(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&AppOrder{}).Where("id = ? AND status = ?", order.ID, OrderStatusPending).Updates(map[string]any{
			"status": OrderStatusPaid, "paid_at": now, "updated_at": now,
		})
		if res.Error != nil {
			return core.Internal(res.Error)
		}
		if res.RowsAffected == 0 {
			return core.Conflict("订单状态不允许确认")
		}
		return s.grantToTenantTx(tx, order.TenantID, appRow, EntitleSourcePurchase)
	}); err != nil {
		return nil, err
	}
	order.Status = OrderStatusPaid
	order.PaidAt = &now
	order.UpdatedAt = now
	return &order, nil
}

// CancelOrder 取消待确认的应用订单。
func (s *Service) CancelOrder(ctx context.Context, id string) error {
	res := s.platform(ctx).Model(&AppOrder{}).Where("id = ? AND status = ?", id, OrderStatusPending).
		Updates(map[string]any{"status": OrderStatusCanceled, "updated_at": nowUTC()})
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.Conflict("订单不存在或状态不允许取消")
	}
	return nil
}

// ---------- 框架平台应用商城（平台向官方市场购买应用授权） ----------

// PlatformMarket 平台应用商城目录：官方来源应用 + 平台授权状态。
func (s *Service) PlatformMarket(ctx context.Context) ([]View, error) {
	var rows []App
	if err := s.db.WithContext(ctx).Where("source = ?", SourceOfficial).
		Order("category asc, name asc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	licenses, err := s.licenseMap(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(rows))
	for _, row := range rows {
		view := toView(row)
		s.applyLicense(&view, licenses[row.ID])
		out = append(out, view)
	}
	return out, nil
}

// PlatformPurchaseResult 平台购买应用授权结果。
type PlatformPurchaseResult struct {
	App      View        `json:"app"`
	License  LicenseView `json:"license"`
	Acquired bool        `json:"acquired"`
}

// PurchaseLicense 平台购买应用授权：授权只能由应用市场签发，本地不再生成授权。
func (s *Service) PurchaseLicense(ctx context.Context, appID string) (*PlatformPurchaseResult, error) {
	appRow, err := s.find(ctx, appID)
	if err != nil {
		return nil, err
	}
	var row PlatformLicense
	err = s.platform(ctx).Where("app_id = ?", appRow.ID).First(&row).Error
	if err == nil {
		if s.licenseUsable(row) {
			return s.purchaseResult(*appRow, row, false), nil
		}
		return nil, core.BadRequest("该应用授权已失效，请在应用商城重新购买并安装")
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, core.Internal(err)
	}
	return nil, core.BadRequest("请在应用商城购买应用授权，购买后将自动安装并签发授权码")
}

func (s *Service) purchaseResult(appRow App, row PlatformLicense, acquired bool) *PlatformPurchaseResult {
	view := toView(appRow)
	s.applyLicense(&view, row)
	return &PlatformPurchaseResult{App: view, License: toLicenseView(row), Acquired: acquired}
}

// Upgrade 将官方应用升级到官方目录中的最新版本；本地私有应用不参与官方升级。
func (s *Service) Upgrade(ctx context.Context, id string) (*View, error) {
	row, err := s.find(ctx, id)
	if err != nil {
		return nil, err
	}
	if row.Source != SourceOfficial && row.Source != SourceBuiltin {
		return nil, core.BadRequest("仅官方应用支持升级")
	}
	item, ok := catalogApp(row.Code)
	if !ok {
		return nil, core.BadRequest("该应用暂无官方版本")
	}
	rawSettings, err := json.Marshal(item.Settings)
	if err != nil {
		return nil, core.BadRequest("配置声明格式错误")
	}
	// 覆盖前先记录当前状态快照，便于回滚到升级前版本。
	s.snapshotVersion(ctx, row, true)
	row.Name = item.Name
	row.Icon = item.Icon
	row.Category = item.Category
	row.Summary = item.Summary
	row.Description = item.Description
	row.Author = item.Author
	row.Version = item.Version
	row.EntryPath = item.EntryPath
	row.SettingsSchemaJSON = string(rawSettings)
	row.UpdatedAt = nowUTC()
	if err := s.db.WithContext(ctx).Save(row).Error; err != nil {
		return nil, core.Internal(err)
	}
	// 升级后的新状态快照。
	s.snapshotVersion(ctx, row, true)
	view := toView(*row)
	if licenses, err := s.licenseMap(ctx); err == nil {
		s.applyLicense(&view, licenses[row.ID])
		view.Editable = editableOf(*row, licenses[row.ID])
	}
	return &view, nil
}

// VersionView 应用版本快照视图。
type VersionView struct {
	ID        string         `json:"id"`
	AppID     string         `json:"appId"`
	AppCode   string         `json:"appCode"`
	Version   string         `json:"version"`
	CreatedAt time.Time      `json:"createdAt"`
	EntryPath string         `json:"entryPath"`
	Manifest  map[string]any `json:"manifest"`
}

// ListVersions 列出指定应用的版本快照，按创建时间倒序；清单解析失败时返回空对象。
func (s *Service) ListVersions(ctx context.Context, appID string) ([]VersionView, error) {
	var rows []AppVersion
	if err := s.platform(ctx).Where("app_id = ?", appID).Order("created_at desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make([]VersionView, 0, len(rows))
	for _, row := range rows {
		manifest := map[string]any{}
		if strings.TrimSpace(row.ManifestJSON) != "" {
			if err := json.Unmarshal([]byte(row.ManifestJSON), &manifest); err != nil {
				manifest = map[string]any{}
			}
		}
		out = append(out, VersionView{
			ID: row.ID, AppID: row.AppID, AppCode: row.AppCode, Version: row.Version,
			CreatedAt: row.CreatedAt, EntryPath: row.EntryPath, Manifest: manifest,
		})
	}
	return out, nil
}

// Rollback 将应用回滚到指定版本快照；仅恢复展示与运行配置，不改变价格、状态、来源与授权。
func (s *Service) Rollback(ctx context.Context, appID, versionID string) (*View, error) {
	row, err := s.find(ctx, appID)
	if err != nil {
		return nil, err
	}
	var snap AppVersion
	if err := s.platform(ctx).Where("id = ? AND app_id = ?", versionID, row.ID).First(&snap).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("版本快照不存在")
		}
		return nil, core.Internal(err)
	}
	row.Version = snap.Version
	row.Name = snap.Name
	row.Icon = snap.Icon
	row.Cover = snap.Cover
	row.Category = snap.Category
	row.Summary = snap.Summary
	row.Description = snap.Description
	row.Author = snap.Author
	row.EntryPath = snap.EntryPath
	row.ManifestJSON = snap.ManifestJSON
	row.SettingsSchemaJSON = snap.SettingsSchemaJSON
	row.UpdatedAt = nowUTC()
	if err := s.db.WithContext(ctx).Save(row).Error; err != nil {
		return nil, core.Internal(err)
	}
	// 回滚可能改变插件清单声明的权限，触发一次权限目录同步。
	s.syncPermissions(ctx)
	view := toView(*row)
	if licenses, err := s.licenseMap(ctx); err == nil {
		s.applyLicense(&view, licenses[row.ID])
		view.Editable = editableOf(*row, licenses[row.ID])
	}
	return &view, nil
}

// BackfillScopes 为升级前的存量站点补齐应用范围：沿用当前全部已上架应用。
func (s *Service) BackfillScopes(ctx context.Context) error {
	type tenantRow struct {
		ID string
	}
	var tenants []tenantRow
	if err := s.platform(ctx).Table("tenant").Select("id").Where("deleted_at IS NULL").Find(&tenants).Error; err != nil {
		return core.Internal(err)
	}
	if len(tenants) == 0 {
		return nil
	}
	var apps []App
	if err := s.platform(ctx).Where("status = ?", StatusPublished).Find(&apps).Error; err != nil {
		return core.Internal(err)
	}
	appIDs := make([]string, 0, len(apps))
	for _, item := range apps {
		appIDs = append(appIDs, item.ID)
	}
	for _, t := range tenants {
		var count int64
		if err := s.platform(ctx).Model(&AppTenantScope{}).Where("tenant_id = ?", t.ID).Count(&count).Error; err != nil {
			return core.Internal(err)
		}
		if count > 0 {
			continue
		}
		if err := s.GrantApps(ctx, t.ID, appIDs); err != nil {
			return err
		}
	}
	return nil
}

func toString(v any) string {
	switch value := v.(type) {
	case string:
		return value
	case nil:
		return ""
	default:
		raw, _ := json.Marshal(value)
		return string(raw)
	}
}
