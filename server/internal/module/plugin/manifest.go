package plugin

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
)

// 插件运行时：http 为远程外部服务，internal 为同部署内网/本机服务，
// process 由宿主拉起子进程，none 仅前端模块。
const (
	RuntimeHTTP     = "http"
	RuntimeInternal = "internal"
	RuntimeProcess  = "process"
	RuntimeNone     = "none"
)

var tableNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// Material 插件向装修器注册的物料。
type Material struct {
	Type  string `json:"type"`
	Label string `json:"label"`
	Group string `json:"group"`
}

// Menu 插件向宿主注册的菜单/入口。
type Menu struct {
	Key        string `json:"key"`
	Title      string `json:"title"`
	Path       string `json:"path"`
	Icon       string `json:"icon"`
	Permission string `json:"permission"`
}

// Manifest 应用插件清单，存于 app.manifest_json。
type Manifest struct {
	Runtime     string     `json:"runtime"`
	BaseURL     string     `json:"baseUrl"`
	HealthPath  string     `json:"healthPath"`
	Command     string     `json:"command"`
	Args        []string   `json:"args"`
	WorkDir     string     `json:"workDir"` // 兼容历史数据；新包不再写入，宿主按存储目录推导
	Entry       string     `json:"entry"`
	Menus       []Menu     `json:"menus"`
	Slots       []string   `json:"slots"`
	Materials   []Material `json:"materials"`
	Permissions []string   `json:"permissions"`
	DailyQuota  int64      `json:"dailyQuota"`
	TimeoutSecs int        `json:"timeoutSeconds"`
}

// ParseManifest 解析并校验清单；空内容视为纯前端插件。
func ParseManifest(raw string) (*Manifest, error) {
	m := &Manifest{Runtime: RuntimeNone}
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "{}" {
		return m, nil
	}
	if err := json.Unmarshal([]byte(raw), m); err != nil {
		return nil, core.BadRequest("插件清单格式错误: " + err.Error())
	}
	if m.Runtime == "" {
		m.Runtime = RuntimeNone
	}
	switch m.Runtime {
	case RuntimeHTTP, RuntimeInternal, RuntimeProcess, RuntimeNone:
	default:
		return nil, core.BadRequest("不支持的插件运行时：" + m.Runtime)
	}
	// internal 为同部署内部服务，允许 loopback/内网地址；http 仍执行 SSRF 校验；
	// process 的地址由宿主启动后自动分配，baseUrl 可省略。
	if m.Runtime != RuntimeNone {
		m.BaseURL = strings.TrimRight(strings.TrimSpace(m.BaseURL), "/")
	}
	switch m.Runtime {
	case RuntimeHTTP, RuntimeInternal:
		if m.BaseURL == "" {
			return nil, core.BadRequest("插件运行需要配置 baseUrl")
		}
		if !strings.HasPrefix(m.BaseURL, "http://") && !strings.HasPrefix(m.BaseURL, "https://") {
			return nil, core.BadRequest("插件 baseUrl 必须以 http:// 或 https:// 开头")
		}
		if err := validateBaseURL(m.BaseURL, m.Runtime == RuntimeInternal); err != nil {
			return nil, err
		}
	case RuntimeProcess:
		// 兼容显式指定端口的子进程插件；未填写时由宿主自动分配。
		if m.BaseURL != "" {
			if !strings.HasPrefix(m.BaseURL, "http://") && !strings.HasPrefix(m.BaseURL, "https://") {
				return nil, core.BadRequest("插件 baseUrl 必须以 http:// 或 https:// 开头")
			}
			if err := validateBaseURL(m.BaseURL, true); err != nil {
				return nil, err
			}
		}
		if err := validateProcessCommand(m.Command); err != nil {
			return nil, err
		}
	}
	if m.HealthPath == "" {
		m.HealthPath = "/healthz"
	}
	if !strings.HasPrefix(m.HealthPath, "/") {
		m.HealthPath = "/" + m.HealthPath
	}
	if m.TimeoutSecs <= 0 {
		m.TimeoutSecs = 5
	}
	for _, item := range m.Materials {
		if strings.TrimSpace(item.Type) == "" || strings.TrimSpace(item.Label) == "" {
			return nil, core.BadRequest("插件物料需要同时声明 type 与 label")
		}
	}
	return m, nil
}

// validateProcessCommand 校验子进程启动命令：必须是插件目录内的相对路径，
// 禁止绝对路径、盘符、上级目录与换行等，避免清单被用来拉起宿主任意可执行文件。
func validateProcessCommand(raw string) error {
	cmd := strings.TrimSpace(raw)
	if cmd == "" {
		return core.BadRequest("子进程插件需要配置 command")
	}
	if strings.ContainsAny(cmd, "\x00\r\n") {
		return core.BadRequest("插件 command 不能包含控制字符")
	}
	normalized := strings.ReplaceAll(cmd, "\\", "/")
	if strings.HasPrefix(normalized, "/") || (len(normalized) > 1 && normalized[1] == ':') {
		return core.BadRequest("插件 command 必须是相对路径")
	}
	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return core.BadRequest("插件 command 不能包含上级目录")
		}
	}
	if !strings.HasPrefix(normalized, "./") {
		return core.BadRequest("插件 command 必须以 ./ 开头，指向插件目录内的可执行文件")
	}
	return nil
}

// validateBaseURL 校验插件地址：禁止内嵌账号密码与内网地址（SSRF 防护）。
// allowPrivate 为 true 时（runtime=internal）允许 loopback/内网地址。
func validateBaseURL(raw string, allowPrivate bool) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return core.BadRequest("插件 baseUrl 不合法")
	}
	if parsed.User != nil {
		return core.BadRequest("插件 baseUrl 不能包含账号密码")
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(parsed.Hostname())), ".")
	if host == "" {
		return core.BadRequest("插件 baseUrl 不合法")
	}
	// 仅判断字面量 IP 与 localhost，不做 DNS 解析。
	if allowPrivate {
		return nil
	}
	internal := host == "localhost"
	if ip := net.ParseIP(host); ip != nil {
		internal = ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	if !internal {
		return nil
	}
	if strings.TrimSpace(os.Getenv("CS_PLUGIN_ALLOW_PRIVATE")) == "1" {
		return nil
	}
	return core.BadRequest("插件 baseUrl 指向内网地址，出于安全考虑已拒绝；如需内网调试可设置环境变量 CS_PLUGIN_ALLOW_PRIVATE=1")
}

// TablePrefix 插件可用的数据表前缀：ext_{appCode}_。
func TablePrefix(appCode string) string {
	code := strings.ToLower(strings.TrimSpace(appCode))
	var b strings.Builder
	for _, ch := range code {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' {
			b.WriteRune(ch)
		}
	}
	code = b.String()
	if code == "" {
		code = "app"
	}
	if len(code) > 40 {
		code = code[:40]
	}
	return "ext_" + code + "_"
}

// ValidateTable 校验插件只能访问自身 ext_{appCode}_* 表。
func ValidateTable(appCode, table string) error {
	table = strings.ToLower(strings.TrimSpace(table))
	if !tableNamePattern.MatchString(table) {
		return core.BadRequest(fmt.Sprintf("非法表名：%s", table))
	}
	if !strings.HasPrefix(table, TablePrefix(appCode)) {
		return core.Forbidden("插件只能访问自身数据表：" + TablePrefix(appCode) + "*")
	}
	return nil
}

// PluginRoute 插件后端代理路径。
func PluginRoute(appCode string) string { return "/plugins/" + appCode + "/proxy" }
