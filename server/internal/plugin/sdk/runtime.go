// Package sdk 是子进程插件（runtime: "process"）的运行时启动包。
//
// 子进程插件通过 Host.StartProcess 被主框架拉起，Host 自动注入 CS_PLUGIN_* 和
// CS_DB_* 等环境变量。sdk 把这些样板封装成 Run()：
//
//	package main
//
//	import (
//	    "github.com/chongsheng-aigc/server/internal/plugin/sdk"
//	    "gorm.io/gorm"
//	)
//
//	type MyEntity struct { ... }
//	func (MyEntity) TableName() string { return "ext_my_app_entity" }
//
//	func main() {
//	    sdk.Run("my-app", func(r *gin.RouterGroup, db *gorm.DB) {
//	        db.AutoMigrate(&MyEntity{})
//	        r.GET("/items", listItems(db))
//	    })
//	}
package sdk

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ---------- 数据库 ----------

// LoadDB 从 env（CS_DB_DRIVER / CS_DB_DSN）或 config.yaml 加载 DB 连接。
// Host.StartProcess 已保证这两个 env 存在，回退逻辑用于本地直接跑子进程。
func LoadDB() (*gorm.DB, error) {
	driver := os.Getenv("CS_DB_DRIVER")
	dsn := os.Getenv("CS_DB_DSN")
	if driver == "" || dsn == "" {
		// 回退：读主框架 config.yaml
		v := viper.New()
		v.SetEnvPrefix("CS")
		v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
		v.AutomaticEnv()
		if fp := os.Getenv("CS_CONFIG_FILE"); fp != "" {
			v.SetConfigFile(fp)
			_ = v.ReadInConfig()
		} else {
			v.SetConfigType("yaml")
			for _, dir := range []string{"./config", "../config", "../../config", "/app/config", "."} {
				v.AddConfigPath(dir)
			}
			// 先读 default.yaml 打底，再用环境配置覆盖（与主框架加载顺序一致）
			v.SetConfigName("default")
			if err := v.ReadInConfig(); err == nil {
				env := os.Getenv("CS_ENV")
				if env == "" {
					env = "dev"
				}
				v.SetConfigName(env)
				_ = v.MergeInConfig()
			}
		}
		driver = v.GetString("db.driver")
		dsn = v.GetString("db.dsn")
	}
	if driver == "" {
		driver = "sqlite"
	}
	if dsn == "" {
		return nil, fmt.Errorf("数据库连接未配置：请设置 CS_DB_DSN 或 CS_CONFIG_FILE")
	}

	var dialector gorm.Dialector
	switch driver {
	case "postgres":
		dialector = postgres.Open(dsn)
	case "mysql":
		dialector = mysql.Open(dsn)
	case "sqlite":
		dialector = sqlite.Open(dsn)
	default:
		return nil, fmt.Errorf("unsupported db driver: %s", driver)
	}
	slog.Info("plugin sdk: connected DB", "driver", driver)
	return gorm.Open(dialector, &gorm.Config{Logger: logger.Default.LogMode(logger.Warn)})
}

// ---------- 代理头 → 上下文 ----------

// Principal 主框架通过 X-CS-* 代理头透传的主体信息。
// 子进程不需要自己解析 JWT，直接从 header 读。
type Principal struct {
	TenantID    string `json:"tenantId"`
	TenantCode  string `json:"tenantCode"`
	UserID      string `json:"userId"`
	UserType    string `json:"userType"`
	UserName    string `json:"userName"`
	AppCode     string `json:"appCode"`
	PluginToken string `json:"-"`
}

// ReadPrincipal 从代理头读取 Principal（不校验）。
func ReadPrincipal(c *gin.Context) Principal {
	return Principal{
		TenantID:    strings.TrimSpace(c.GetHeader("X-CS-Tenant-Id")),
		TenantCode:  strings.TrimSpace(c.GetHeader("X-CS-Tenant-Code")),
		UserID:      strings.TrimSpace(c.GetHeader("X-CS-User-Id")),
		UserType:    strings.TrimSpace(c.GetHeader("X-CS-User-Type")),
		UserName:    strings.TrimSpace(c.GetHeader("X-CS-User-Name")),
		AppCode:     strings.TrimSpace(c.GetHeader("X-CS-App-Code")),
		PluginToken: strings.TrimSpace(c.GetHeader("X-CS-Plugin-Token")),
	}
}

// RequirePrincipal 校验代理注入了租户 + 用户（C 端登录态必须）。
func RequirePrincipal(c *gin.Context) (Principal, error) {
	p := ReadPrincipal(c)
	if p.TenantID == "" {
		return p, errors.New("未携带租户上下文")
	}
	if p.UserID == "" {
		return p, errors.New("未登录")
	}
	return p, nil
}

// RequireTenant 只要求租户上下文（公共读接口可用）。
func RequireTenant(c *gin.Context) (Principal, error) {
	p := ReadPrincipal(c)
	if p.TenantID == "" {
		return p, errors.New("未携带租户上下文")
	}
	return p, nil
}

// Scope 叠加 tenant_id 过滤（表级别租户隔离）。
func Scope(db *gorm.DB, p Principal) *gorm.DB {
	if p.TenantID != "" {
		db = db.Where("tenant_id = ?", p.TenantID)
	}
	return db
}

// OwnerScope 叠加 owner_id 过滤（用户私有资源）。
func OwnerScope(db *gorm.DB, p Principal) *gorm.DB {
	return Scope(db, p).Where("owner_id = ?", p.UserID)
}

// ---------- 辅助 ----------

// GenID 生成轻量 ID（base36 时间戳 + 随机后缀）。
func GenID() string {
	return strconv.FormatInt(time.Now().UnixNano(), 36) + strconv.Itoa(int(time.Now().UnixNano()%1e6))
}

// OK 返回统一成功响应。
func OK(c *gin.Context, data any) { c.JSON(http.StatusOK, gin.H{"data": data}) }

// Fail 返回统一错误响应。
func Fail(c *gin.Context, err error) {
	c.JSON(http.StatusOK, gin.H{"error": err.Error()})
	c.AbortWithStatus(http.StatusOK)
}

// JSON 把 row 的 JSON 字段（如 nodes_json）解析出来，方便前端直接消费。
func ParseJSONField(raw string) any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil
	}
	return v
}

// ---------- Run ----------

// Register 应用 handler 注册函数：routerGroup 由宿主代理统一转发（/plugins/<code>/proxy），db 是已连接的 DB。
type Register func(r *gin.RouterGroup, db *gorm.DB)

// Run 启动子进程：读 DB → 建 gin → 注册 /healthz + 用户路由 → 监听 PORT。
//
//	appCode：应用 code（如 "ai-canvas"），仅用于日志。
//	setup：业务 handler 注册函数，在 Run 内部调用一次。
//	autoMigrate：可选，把模型表名加 ext_{appCode}_ 前缀后自动迁移。
func Run(appCode string, register Register, autoMigrate ...func(db *gorm.DB) error) error {
	port := os.Getenv("PORT")
	if port == "" {
		port = "9100"
	}

	db, err := LoadDB()
	if err != nil {
		return fmt.Errorf("sdk load DB: %w", err)
	}

	// AutoMigrate
	for _, fn := range autoMigrate {
		if fn != nil {
			if err := fn(db); err != nil {
				slog.Error("sdk auto-migrate failed", "app", appCode, "error", err)
				return fmt.Errorf("auto-migrate: %w", err)
			}
		}
	}

	r := gin.New()
	r.Use(gin.Recovery())

	// Host 健康检查（Ensure 里 WaitHealthy 会探测这个路径）
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "app": appCode})
	})

	// 业务路由
	rg := r.Group("")
	register(rg, db)

	slog.Info("plugin sdk: listening", "app", appCode, "port", port)
	return r.Run(":" + port)
}

// ---------- 通用算法 & 数据结构（业务可能用到） ----------

// NodeRef 图节点引用：拓扑排序结果里的节点详情。
type NodeRef struct {
	ID    string         `json:"id"`
	Type  string         `json:"type"`
	Data  map[string]any `json:"data,omitempty"`
	Label string         `json:"label,omitempty"`
}

// TopologicalSort 按 edges 对 nodes 做拓扑排序，返回有序 node ID 列表。
// 有环时返回尽可能长的前缀。
func TopologicalSort(nodes []map[string]any, edges []map[string]any) []string {
	inDegree := map[string]int{}
	adj := map[string][]string{}
	for _, n := range nodes {
		id, _ := n["id"].(string)
		if id == "" {
			continue
		}
		inDegree[id] = 0
	}
	for _, e := range edges {
		target, _ := e["target"].(string)
		source, _ := e["source"].(string)
		if target != "" {
			inDegree[target]++
		}
		if source != "" {
			adj[source] = append(adj[source], target)
		}
	}
	var queue []string
	for id, d := range inDegree {
		if d == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)
	var result []string
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		result = append(result, cur)
		for _, next := range adj[cur] {
			inDegree[next]--
			if inDegree[next] == 0 {
				queue = append(queue, next)
				sort.Strings(queue)
			}
		}
	}
	return result
}
