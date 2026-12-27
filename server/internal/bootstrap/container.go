package bootstrap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/infra/queue"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
	"github.com/chongsheng-aigc/server/internal/infra/vectorstore"
	"github.com/chongsheng-aigc/server/internal/middleware"
	"github.com/chongsheng-aigc/server/internal/module/agent"
	"github.com/chongsheng-aigc/server/internal/module/ai"
	"github.com/chongsheng-aigc/server/internal/module/app"
	"github.com/chongsheng-aigc/server/internal/module/billing"
	"github.com/chongsheng-aigc/server/internal/module/commercial"
	"github.com/chongsheng-aigc/server/internal/module/decoration"
	"github.com/chongsheng-aigc/server/internal/module/iam"
	"github.com/chongsheng-aigc/server/internal/module/knowledge"
	"github.com/chongsheng-aigc/server/internal/module/notice"
	"github.com/chongsheng-aigc/server/internal/module/plugin"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"github.com/chongsheng-aigc/server/internal/module/user"
	"gorm.io/gorm"
)

// Container 依赖注入容器。
type Container struct {
	Config  *config.Config
	DB      *gorm.DB
	Cache   cache.Cache
	Queue   *queue.Manager
	Storage storage.Storage
	// StorageManager 动态存储管理器：附件中转按路径解析站点/平台存储配置。
	StorageManager *storage.Manager
	JWT            *iam.JWTManager
	Menus          *iam.MenuCatalog
	Registry       *Registry
	Tenant         *tenant.Module
	IAM            *iam.Module
	Router         *database.Router
	Cipher         *core.Cipher
	// SyncPermissions 合并静态模块权限与插件清单权限后同步到 IAM，供启动期与运行期复用。
	SyncPermissions func(ctx context.Context) error
}

// NewContainer 初始化基础设施并装配模块。
func NewContainer(_ context.Context, cfg *config.Config) (*Container, error) {
	db, err := database.Open(cfg.DB)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	st, err := storage.New(cfg.Storage)
	if err != nil {
		return nil, fmt.Errorf("init storage: %w", err)
	}
	// 补齐内置模板引用的封面与图片，运行时 data 目录不随仓库分发。
	if err := decoration.SeedTemplateAssets(cfg.Storage.LocalRoot); err != nil {
		return nil, fmt.Errorf("seed template assets: %w", err)
	}

	key, err := cfg.MasterKeyBytes()
	if err != nil {
		return nil, err
	}
	cipher, err := core.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init cipher: %w", err)
	}

	router := database.NewRouter(cfg.DB)
	database.SetDefaultRouter(router)

	c := cache.New(cfg.Redis)
	jwtManager := iam.NewJWTManager(cfg.JWT)
	menus := iam.NewMenuCatalog()

	tenantMod := tenant.NewModule(db, cipher)
	// 动态存储管理器：未配置站点存储时回退到全局默认（st），配置后按站点驱动即时切换，无需重启。
	storageMgr := storage.NewManager(st, func(ctx context.Context) (storage.Config, error) {
		return tenantMod.Service().ResolveStorage(ctx)
	})
	iamMod := iam.NewModule(db, jwtManager, c, menus)
	q := queue.NewManager(cfg.Redis)
	billingMod := billing.NewModule(db)
	billingMod.Service().SetCipher(cipher)
	aiMod := ai.NewModule(db, cipher, q, storageMgr, c)
	aiMod.Service().SetMeter(billingMod.Service())
	aiMod.Service().SetMediaTools(cfg.Media.FFmpegPath, cfg.Media.FFProbePath)
	aiMod.Service().SetWatermarkFont(cfg.Media.WatermarkFontPath)
	knowledgeMod := knowledge.NewModule(db)
	vectorStore, _ := vectorstore.FromEnv(db)
	knowledgeMod.Service().SetVectorStore(vectorStore, os.Getenv("CS_VECTOR_COLLECTION"))
	aiMod.Service().SetRetriever(knowledgeMod.Service())
	aiMod.Service().SetDefaultKnowledgeBases(func(ctx context.Context) []string {
		return knowledgeMod.Service().DefaultBaseIDs(ctx)
	})
	knowledgeMod.Service().SetEmbedder(func(ctx context.Context, texts []string) ([][]float64, error) {
		vectors, _, err := aiMod.Service().Embed(ctx, "", texts)
		return vectors, err
	})
	agentMod := agent.NewModule(db)
	agentMod.SetExecutor(agent.NewExecutor(aiMod.Service(), knowledgeMod.Service()))
	appMod := app.NewModule(db)
	appMod.Service().SetCipher(cipher)
	appMod.Service().SetStorageRoot(cfg.Storage.LocalRoot)
	commercialMod := commercial.NewModule(db, appMod.Service())
	pluginMod := plugin.NewModule(db, appMod.Service(), storageMgr, billingMod.Service())
	pluginMod.Host().SetStorageRoot(cfg.Storage.LocalRoot)
	// 注入子进程公共环境：DB 连接、主密钥、配置文件路径、存储根目录。
	// 子进程插件（如 ai-canvas）按需读取，不依赖这些值是否存在于 os.Environ()。
	storageRootEnv := cfg.Storage.LocalRoot
	if abs, err := filepath.Abs(storageRootEnv); err == nil {
		storageRootEnv = abs
	}
	pluginMod.Host().SetExtraEnv(map[string]string{
		"CS_DB_DRIVER":          cfg.DB.Driver,
		"CS_DB_DSN":             absolutizeDSN(cfg.DB.Driver, cfg.DB.DSN),
		"CS_STORAGE_ROOT":       storageRootEnv,
		"CS_MEDIA_FFMPEG_PATH":  strings.TrimSpace(cfg.Media.FFmpegPath),
		"CS_MEDIA_FFPROBE_PATH": strings.TrimSpace(cfg.Media.FFProbePath),
	})
	// 不向子进程透传 CS_CONFIG_FILE：配置文件含 jwt.secret / master_key 等宿主密钥，
	// 插件 SDK 已通过上面的 CS_DB_* 获取数据库连接，无需读取整份配置。
	// 应用彻底卸载：先停止插件子进程，再清理所有站点库中的安装与授权记录。
	appMod.Service().SetPluginStopper(pluginMod.Host().Stop)
	appMod.Service().SetTenantDataPurger(func(ctx context.Context, appID, appCode string) error {
		return tenantMod.Service().ForEachTenantDB(ctx, func(_ *core.TenantContext, db *gorm.DB) error {
			if err := db.Unscoped().Where("app_id = ?", appID).Delete(&app.AppInstall{}).Error; err != nil {
				return core.Internal(err)
			}
			if err := db.Unscoped().Where("app_id = ?", appID).Delete(&app.AppEntitlement{}).Error; err != nil {
				return core.Internal(err)
			}
			return nil
		})
	})
	decorationMod := decoration.NewModule(db)
	decorationMod.SetStorage(storageMgr)
	decorationMod.SetSiteAccess(tenantMod.Service())
	noticeMod := notice.NewModule(db)
	userMod := user.NewModule(db)

	registry := NewRegistry(tenantMod, iamMod, aiMod, billingMod, knowledgeMod, agentMod, appMod, pluginMod, commercialMod, decorationMod, noticeMod, userMod)
	if err := registry.Validate(); err != nil {
		return nil, fmt.Errorf("module registry: %w", err)
	}
	menus.Add(tenantMod, iamMod, aiMod, billingMod, knowledgeMod, agentMod, appMod, pluginMod, commercialMod, decorationMod, noticeMod, userMod)

	// 权限同步：每次都必须带上静态模块权限，避免 SyncPermissionCatalog 清理掉模块权限。
	syncPermissions := func(ctx context.Context) error {
		extra, err := appMod.Service().ManifestPermissions(ctx)
		if err != nil {
			return err
		}
		return iamMod.Service().SyncPermissionCatalog(ctx, mergePermissions(registry.Permissions(), extra))
	}
	appMod.Service().SetPermissionSyncer(syncPermissions)
	// 站点 H5 baseUrl provider：app 模块用于给前端小程序/APP 下发 webview 完整 URL。
	appMod.Service().SetH5BaseUrlProvider(tenantMod.Service().PrimarySiteURL)

	provisioner := &tenantProvisioner{
		base:    db,
		cfg:     cfg,
		modules: registry.Modules(),
		router:  router,
		cipher:  cipher,
		perms:   registry.Permissions(),
	}
	tenantMod.SetProvisioner(provisioner)
	tenantMod.SetImpersonator(iamMod.Service())
	tenantMod.SetSelfRegister(cfg.Tenant.SelfRegister)
	iamMod.Service().SetTenantLoader(tenantMod.Service())
	iamMod.Service().SetSitePolicy(tenantMod.Service())
	iamMod.Service().SetWxPhoneResolver(tenantMod.Service())
	iamMod.Service().SetInviteRewarder(billingMod.Service())
	// 站点开通应用 + 应用购买支付：通过接口装配，模块间不直接依赖。
	tenantMod.SetAppProvisioner(appMod.Service())
	tenantMod.SetBillingProvider(billingMod.Service())
	appMod.Service().SetPaymentGateway(appPaymentAdapter{svc: billingMod.Service()})
	billingMod.Service().SetAppPaymentConfirmer(appMod.Service().ConfirmOrderByPayment)
	middleware.SetTenantMismatchHook(iamMod.Service().RecordTenantMismatch)
	aiMod.SetTenantLoader(tenantMod.Service())

	q.SetTenantResolver(tenantMod.Service().ResolveByID)

	return &Container{
		Config:         cfg,
		DB:             db,
		Cache:          c,
		Queue:          q,
		Storage:        storageMgr,
		StorageManager: storageMgr,
		JWT:            jwtManager,
		Menus:          menus,
		Registry:       registry,
		Tenant:         tenantMod,
		IAM:            iamMod,
		Router:         router,
		Cipher:         cipher,

		SyncPermissions: syncPermissions,
	}, nil
}

// mergePermissions 按 Code 合并权限声明，先到先得。
func mergePermissions(sets ...[]core.Permission) []core.Permission {
	seen := make(map[string]struct{})
	out := make([]core.Permission, 0)
	for _, set := range sets {
		for _, p := range set {
			if p.Code == "" {
				continue
			}
			if _, ok := seen[p.Code]; ok {
				continue
			}
			seen[p.Code] = struct{}{}
			out = append(out, p)
		}
	}
	return out
}

// absolutizeDSN 把相对路径的 sqlite DSN 转成绝对路径。
// 子进程（runtime: "process"）的工作目录是插件目录，相对路径会指向错误位置，
// 甚至在目录不存在时直接启动失败（unable to open database file）。
func absolutizeDSN(driver, dsn string) string {
	if driver != "sqlite" || dsn == "" {
		return dsn
	}
	path := dsn
	prefix := ""
	if strings.HasPrefix(path, "file:") {
		prefix = "file:"
		path = strings.TrimPrefix(path, "file:")
	}
	// 拆分 query 部分（如 ?_pragma=busy_timeout(5000)）
	query := ""
	if idx := strings.IndexByte(path, '?'); idx >= 0 {
		query = path[idx:]
		path = path[:idx]
	}
	if path == "" || path == ":memory:" || strings.HasPrefix(path, ":memory:") || filepath.IsAbs(path) {
		return dsn
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return dsn
	}
	return prefix + filepath.ToSlash(abs) + query
}

// appPaymentAdapter 将计费模块的钱包与支付能力适配给应用市场模块。
type appPaymentAdapter struct {
	svc *billing.Service
}

func (a appPaymentAdapter) PayWithWallet(ctx context.Context, tenantID string, amount float64, refType, refID, remark string) error {
	return a.svc.WalletPay(ctx, tenantID, amount, refType, refID, remark)
}

func (a appPaymentAdapter) RefundWallet(ctx context.Context, tenantID string, amount float64, refType, refID, remark string) error {
	return a.svc.WalletRefund(ctx, tenantID, amount, refType, refID, remark)
}

func (a appPaymentAdapter) CreatePaymentIntent(ctx context.Context, req app.PaymentRequest) (*app.PaymentResult, error) {
	intent, err := a.svc.PaymentIntentForExternal(ctx, req.OrderID, req.OrderNo, req.Amount, req.Channel, req.NotifyBaseURL)
	if err != nil {
		return nil, err
	}
	return &app.PaymentResult{
		Provider:  intent.Provider,
		PayURL:    intent.PayURL,
		QRCode:    intent.QRCode,
		QRContent: intent.QRContent,
		Channel:   intent.Channel,
		Remark:    intent.Remark,
		Enabled:   intent.Enabled,
	}, nil
}

func (c *Container) Close() error {
	if c.Queue != nil {
		_ = c.Queue.Close()
	}
	if c.Router != nil {
		_ = c.Router.Close()
	}
	if c.Cache != nil {
		_ = c.Cache.Close()
	}
	if c.DB != nil {
		if sqlDB, err := c.DB.DB(); err == nil {
			return sqlDB.Close()
		}
	}
	return nil
}
