package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/chongsheng-aigc/server/internal/bootstrap"
	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/decoration"
	"github.com/chongsheng-aigc/server/internal/module/iam"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
)

var version = "0.2.0-p1"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]

	switch cmd {
	case "version":
		fmt.Println(version)
	case "migrate":
		runMigrate(os.Args[2:])
	case "seed":
		runSeed(os.Args[2:])
	case "tenant":
		runTenant(os.Args[2:])
	case "plugin":
		runPlugin(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `csctl - 崇胜AIGC 运维工具

用法:
  csctl migrate --all
  csctl seed --demo
  csctl tenant create --code=demo2 --name=演示二租户 --ai-mode=platform
  csctl plugin new my-app           生成子进程应用骨架（main.go + manifest.json）
  csctl plugin seed my-app --magic  往 app/service.go officialCatalog 插种子
  csctl version`)
}

func openContainer() (*bootstrap.Container, *config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	cfg.Storage.Driver = "local"
	container, err := bootstrap.NewContainer(context.Background(), cfg)
	if err != nil {
		return nil, nil, err
	}
	return container, cfg, nil
}

func runMigrate(args []string) {
	fs := flag.NewFlagSet("migrate", flag.ExitOnError)
	all := fs.Bool("all", false, "执行全部模块迁移")
	_ = fs.Parse(args)
	if !*all {
		fmt.Fprintln(os.Stderr, "请指定 --all")
		os.Exit(2)
	}
	container, _, err := openContainer()
	if err != nil {
		fail(err)
	}
	defer container.Close()
	ctx := context.Background()
	count, err := database.Migrate(ctx, container.DB, container.Registry.Modules(), true)
	if err != nil {
		fail(err)
	}
	fmt.Printf("migrations applied: %d\n", count)
	tenantResults, err := bootstrap.MigrateTenantDatabases(ctx, container, true)
	if err != nil {
		fail(err)
	}
	totalTenant := 0
	for _, r := range tenantResults {
		fmt.Printf("tenant %s (%s) migrations applied: %d\n", r.TenantCode, r.Mode, r.Applied)
		totalTenant += r.Applied
	}
	fmt.Printf("tenant migrations applied: %d\n", totalTenant)
}

func runSeed(args []string) {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	demo := fs.Bool("demo", false, "写入演示数据")
	tenantCode := fs.String("tenant", "", "租户编码，默认取 config.tenant.default_code")
	_ = fs.Parse(args)
	if !*demo {
		fmt.Fprintln(os.Stderr, "请指定 --demo")
		os.Exit(2)
	}
	container, cfg, err := openContainer()
	if err != nil {
		fail(err)
	}
	defer container.Close()
	code := *tenantCode
	if code == "" {
		code = cfg.Tenant.DefaultCode
	}
	result, err := iam.SeedDemo(context.Background(), container.DB, code)
	if err != nil {
		fail(err)
	}
	// 演示站点与正式开户保持一致：首次写入时套用平台内置默认模板。
	var demoTenant tenant.Tenant
	if err := container.DB.WithContext(core.WithPlatform(context.Background())).
		Where("code = ?", result.TenantCode).First(&demoTenant).Error; err != nil {
		fail(err)
	}
	if demoTenant.IsolationMode == tenant.ModeShared {
		tc := &core.TenantContext{ID: demoTenant.ID, Code: demoTenant.Code, Mode: demoTenant.IsolationMode}
		pageCtx := core.WithTenant(context.Background(), tc)
		var pageCount int64
		if err := container.DB.WithContext(pageCtx).Model(&decoration.Page{}).
			Where("tenant_id = ?", demoTenant.ID).Count(&pageCount).Error; err != nil {
			fail(err)
		}
		if pageCount == 0 {
			if err := decoration.SeedTenantDefaults(context.Background(), container.DB, tc); err != nil {
				fail(err)
			}
		}
	}
	printJSON(map[string]any{
		"platformUsername": result.PlatformUsername,
		"platformPassword": iam.DemoPassword,
		"tenantCode":       result.TenantCode,
		"tenantAdmin":      result.TenantAdmin,
		"tenantPassword":   iam.DemoPassword,
	})
}

func runTenant(args []string) {
	if len(args) == 0 || args[0] != "create" {
		usage()
		os.Exit(2)
	}
	fs := flag.NewFlagSet("tenant create", flag.ExitOnError)
	code := fs.String("code", "", "租户编码")
	name := fs.String("name", "", "租户名称")
	aiMode := fs.String("ai-mode", "platform", "AI 接入模式: platform|byok")
	isolation := fs.String("isolation-mode", "shared", "隔离模式: shared|schema|database")
	contactName := fs.String("contact-name", "", "联系人")
	contactPhone := fs.String("contact-phone", "", "联系电话")
	adminPhone := fs.String("admin-phone", "", "管理员手机号")
	adminEmail := fs.String("admin-email", "", "管理员邮箱")
	adminPassword := fs.String("admin-password", "", "管理员初始密码")
	_ = fs.Parse(args[1:])

	container, _, err := openContainer()
	if err != nil {
		fail(err)
	}
	defer container.Close()
	t, err := container.Tenant.Service().Create(context.Background(), tenant.CreateInput{
		Code:          *code,
		Name:          *name,
		IsolationMode: *isolation,
		AIMode:        *aiMode,
		ContactName:   *contactName,
		ContactPhone:  *contactPhone,
		AdminPhone:    *adminPhone,
		AdminEmail:    *adminEmail,
		AdminPassword: *adminPassword,
	})
	if err != nil {
		fail(err)
	}
	printJSON(t)
}

// ---------- plugin ----------

func runPlugin(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "plugin 子命令: new | seed")
		os.Exit(2)
	}
	switch args[0] {
	case "new":
		runPluginNew(args[1:])
	case "seed":
		runPluginSeed(args[1:])
	default:
		fmt.Fprintln(os.Stderr, "未知 plugin 子命令:", args[0])
		os.Exit(2)
	}
}

// runPluginNew 生成子进程应用骨架。
func runPluginNew(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "用法: csctl plugin new <app-code>")
		os.Exit(2)
	}
	code := strings.TrimSpace(args[0])
	if !isValidAppCode(code) {
		fmt.Fprintf(os.Stderr, "app-code 非法: %s（允许小写字母、数字、连字符，如 my-app）\n", code)
		os.Exit(2)
	}

	// 约定路径相对于 server/ 目录。
	// 插件运行时目录固定为 server/data/storage/apps/<code>/，
	// 与宿主按 <storageRoot>/apps/<code> 推导的启动目录一致。
	serverDir, _ := os.Getwd()
	mainGoPath := filepath.Join(serverDir, "cmd", code, "main.go")
	manifestPath := filepath.Join(serverDir, "data", "storage", "apps", code, "manifest.json")

	// 1. main.go
	if err := writeFileWithDir(mainGoPath, renderMainGo(code)); err != nil {
		fail(fmt.Errorf("写 %s: %w", mainGoPath, err))
	}
	fmt.Printf("✓  %s\n", mainGoPath)

	// 2. manifest.json
	if err := writeFileWithDir(manifestPath, renderManifest(code)); err != nil {
		fail(fmt.Errorf("写 %s: %w", manifestPath, err))
	}
	fmt.Printf("✓  %s\n", manifestPath)

	// 3. 提示 manifest 需要的二进制位置
	binName := code
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	fmt.Println()
	fmt.Printf("插件骨架已生成。下一步：\n")
	fmt.Printf("  1. 编译子进程:  cd server && go build -o ./data/storage/apps/%s/%s ./cmd/%s\n", code, binName, code)
	fmt.Printf("  2. 构建前端（可选，如不需要前端 UI 可跳过）\n")
	fmt.Printf("  3. 在 app/service.go officialCatalog() 加种子，或用 csctl plugin seed %s\n", code)
}

// runPluginSeed 往 officialCatalog 插一条种子（需手动编辑，csctl 生成片段）。
func runPluginSeed(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "用法: csctl plugin seed <app-code> [--name=显示名] [--icon=MagicStick]")
		os.Exit(2)
	}
	code := strings.TrimSpace(args[0])
	fs := flag.NewFlagSet("plugin seed", flag.ExitOnError)
	name := fs.String("name", humanize(code), "显示名")
	icon := fs.String("icon", "MagicStick", "图标（前端物料名）")
	category := fs.String("category", "创作", "分类")
	_ = fs.Parse(args[1:])

	fragment := renderSeedFragment(code, *name, *icon, *category)
	fmt.Println("// 往 app/service.go 的 officialCatalog() 切片末尾追加：")
	fmt.Println("// 在最后一个条目后面加逗号，然后粘贴：")
	fmt.Println()
	fmt.Println(fragment)
}

// ---------- 模板 ----------

func renderMainGo(code string) string {
	return fmt.Sprintf(`// %s-plugin: 子进程后端，由主框架 plugin.Host 拉起。
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/chongsheng-aigc/server/internal/plugin/sdk"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// MyModel 示例模型。把 TableName 改成你的实际业务名。
type MyModel struct {
	ID        string    `+"`gorm:\"primaryKey;size:26\"`"+`
	TenantID  string    `+"`gorm:\"size:26;index\"`"+`
	OwnerID   string    `+"`gorm:\"size:26;index\"`"+`
	Name      string    `+"`gorm:\"size:255\"`"+`
	Status    string    `+"`gorm:\"size:32\"`"+`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (MyModel) TableName() string { return "%smodel" }

func main() {
	err := sdk.Run("%s", func(r *gin.RouterGroup, db *gorm.DB) {
		g := r.Group("/")
		g.GET("/ping", func(c *gin.Context) { c.JSON(200, gin.H{"pong": true}) })
		// TODO: 你的业务 handler
	}, func(db *gorm.DB) error {
		return db.AutoMigrate(&MyModel{})
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s start failed: %%v\n", err)
		os.Exit(1)
	}
}
`, code, tablePrefix(code), code, code)
}

// tablePrefix 插件表前缀：ext_{code 中的非字母数字转下划线}_，如 todo-board → ext_todo_board_。
func tablePrefix(code string) string {
	var b strings.Builder
	for _, ch := range strings.ToLower(code) {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' {
			b.WriteRune(ch)
		} else {
			b.WriteRune('_')
		}
	}
	return "ext_" + b.String() + "_"
}

func renderManifest(code string) string {
	b, _ := json.MarshalIndent(map[string]any{
		"code":       code,
		"name":       code,
		"version":    "1.0.0",
		"entry":      "/storage/apps/" + code + "/module.mjs",
		"runtime":    "process",
		"command":    "./" + code,
		"healthPath": "/healthz",
		"terminalHandlers": map[string]any{
			"h5":        map[string]any{"renderer": "native"},
			"wap":       map[string]any{"renderer": "native"},
			"mp-weixin": map[string]any{"renderer": "webview", "url": "/" + code},
			"app":       map[string]any{"renderer": "webview", "url": "/" + code},
		},
	}, "", "  ")
	return string(b)
}

func renderSeedFragment(code, name, icon, category string) string {
	return fmt.Sprintf(`		{
			Code: %q, Name: %q, Icon: %q, Category: %q,
			Source: SourceOfficial, Author: "崇胜AIGC", Version: "1.0.0",
			Summary:     "%s 的子进程后端应用。",
			Description: "子进程 runtime，前端经 /api/v1/client/plugins/%s/proxy 反代。",
			EntryPath:   "/%s", Status: StatusPublished,
			Manifest: map[string]any{
				"entry":       "/storage/apps/%s/module.mjs",
				"runtime":     "process",
				"command":     "./%s",
				"healthPath":  "/healthz",
				"terminalHandlers": map[string]any{
					"h5":        map[string]any{"renderer": "native"},
					"wap":       map[string]any{"renderer": "native"},
					"mp-weixin": map[string]any{"renderer": "webview", "url": "/%s"},
					"app":       map[string]any{"renderer": "webview", "url": "/%s"},
				},
			},
		},`, code, name, icon, category, name, code, code, code, code, code, code)
}

// ---------- 工具 ----------

func isValidAppCode(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c == '-' || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func humanize(code string) string {
	// my-app → My App
	parts := strings.Split(code, "-")
	out := ""
	for i, p := range parts {
		if len(p) > 0 {
			if i > 0 {
				out += " "
			}
			out += strings.ToUpper(p[:1]) + p[1:]
		}
	}
	if out == "" {
		out = code
	}
	return out
}

func writeFileWithDir(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// 若存在且内容相同，跳过，避免频繁修改时间戳
	if data, err := os.ReadFile(path); err == nil && string(data) == content {
		return nil
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	os.Exit(1)
}

func printJSON(v any) {
	buf, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(buf))
}
