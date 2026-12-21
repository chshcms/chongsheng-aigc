# 后端 SDK 速查

引用包：`github.com/chongsheng-aigc/server/internal/plugin/sdk`
源码：`server/internal/plugin/sdk/runtime.go`

## 启动

```go
func main() {
    err := sdk.Run("todo-board", func(r *gin.RouterGroup, db *gorm.DB) {
        g := r.Group("/")
        g.GET("/ping", func(c *gin.Context) { c.JSON(200, gin.H{"pong": true}) })
        g.GET("/items", listItems(db))
        g.POST("/items", createItem(db))
    }, func(db *gorm.DB) error {
        return db.AutoMigrate(&Item{})
    })
    if err != nil {
        os.Exit(1)
    }
}
```

`Run` 自动处理：DB 连接（`CS_DB_DRIVER` / `CS_DB_DSN`）、`PORT`、`/healthz`、优雅退出、recovery。

## 鉴权与租户隔离

```go
p, err := sdk.RequirePrincipal(c) // 必须租户 + 已登录，C 端业务接口
p, err := sdk.RequireTenant(c)    // 只要求租户，公共读接口

sdk.Scope(db, p)      // WHERE tenant_id = p.TenantID
sdk.OwnerScope(db, p) // tenant_id + owner_id = p.UserID
```

`Principal` 字段：`TenantID`、`TenantCode`、`UserID`、`UserType`、`UserName`、`AppCode`。

## 租户管理员判定

应用的「租户后台管理页」对应的写接口（新增 / 修改 / 删除、查看全部成员数据）必须叠加管理员校验，不能只判断已登录：

```go
// 租户后台成员与平台用户视为管理员。
func isAdmin(p sdk.Principal) bool {
    switch strings.ToLower(strings.TrimSpace(p.UserType)) {
    case "member", "platform_user":
        return true
    default:
        return false
    }
}

func requireTemplateAdmin(c *gin.Context) (sdk.Principal, bool) {
    p, err := sdk.RequirePrincipal(c)
    if err != nil {
        sdk.Fail(c, err)
        return p, false
    }
    if !isAdmin(p) {
        sdk.Fail(c, errors.New("仅租户管理员可管理"))
        return p, false
    }
    return p, true
}
```

约定：

- 列表接口允许普通成员读，但只返回启用数据；管理员可通过 `?all=1` 查看全部。
- 写接口统一走 `requireXxxAdmin`，失败返回 403 语义错误。
- 查询/更新/删除必须同时带 `tenant_id`（`sdk.Scope` 或手动 `WHERE tenant_id = ?`），防止跨租户操作。
- 默认种子数据要做「一次性初始化」标记（单独表记录 `tenant_id`），删除后不再自动恢复，避免管理员删不掉。

## 响应与工具

```go
sdk.OK(c, data)     // {"data": ...}
sdk.Fail(c, err)    // {"error": "..."}
sdk.GenID()         // 轻量唯一 ID
sdk.ParseJSONField(raw) // 解析 DB 中的 JSON text 字段
```

## 外部命令行工具（ffmpeg / ffprobe）与配置读取

禁止写死 `exec.Command("ffmpeg", ...)`，统一用 SDK 解析路径：

```go
ffmpeg := sdk.ResolveFFmpeg()   // CS_MEDIA_FFMPEG_PATH / media.ffmpeg_path > 系统 PATH
ffprobe := sdk.ResolveFFprobe() // CS_MEDIA_FFPROBE_PATH / media.ffprobe_path > 系统 PATH

// 其他外部工具：配置项 key + 系统 PATH 中的命令名
tool := sdk.ResolveExecutable("media.some_tool_path", "some-tool")

// 读取其他配置项：CS_ 环境变量（media.xxx_path → CS_MEDIA_XXX_PATH）优先于配置文件
value := sdk.ConfigString("media.some_value")
```

- 主框架会把已加载配置中的公共路径注入插件子进程，插件侧无需硬编码配置文件位置。
- 配置优先级固定为：环境变量（`CS_` 前缀，点号转下划线）> 配置文件（`default.yaml` / `{env}.yaml`，可用 `CS_CONFIG_FILE` 指定）> 系统 PATH。
- 找不到可用路径时会回退返回命令名，交由 `exec` 给出可读错误。

## 常用 handler 模板

```go
func listItems(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        p, err := sdk.RequirePrincipal(c)
        if err != nil {
            sdk.Fail(c, err)
            return
        }
        var rows []Item
        if err := sdk.OwnerScope(db, p).Order("created_at desc").Find(&rows).Error; err != nil {
            sdk.Fail(c, err)
            return
        }
        sdk.OK(c, gin.H{"items": rows})
    }
}

func createItem(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        p, err := sdk.RequirePrincipal(c)
        if err != nil {
            sdk.Fail(c, err)
            return
        }
        var input struct {
            Title string `json:"title"`
        }
        if err := c.ShouldBindJSON(&input); err != nil {
            sdk.Fail(c, err)
            return
        }
        row := Item{
            ID: sdk.GenID(), TenantID: p.TenantID, OwnerID: p.UserID,
            Title: input.Title, Status: "pending",
        }
        if err := db.Create(&row).Error; err != nil {
            sdk.Fail(c, err)
            return
        }
        sdk.OK(c, row)
    }
}
```

## 数据模型

```go
type Item struct {
    ID        string    `gorm:"primaryKey;size:64"`
    TenantID  string    `gorm:"size:64;index"`
    OwnerID   string    `gorm:"size:64;index"`
    Title     string    `gorm:"size:255"`
    Status    string    `gorm:"size:32"`
    CreatedAt time.Time
    UpdatedAt time.Time
}

func (Item) TableName() string { return "ext_todo_board_item" }
```

表名规则：`ext_` + `code` 中非字母数字转下划线 + `_` + 业务名。
`todo-board` → `ext_todo_board_item`。

## 禁止

- 不要自己解析 JWT、不要自己连主框架业务库
- 不要 import `internal/module/ai`、`billing`、`tenant`、`iam` 等业务 module
- 不要在插件里保存任何 AI Key
- 不要硬编码 `ffmpeg` / `ffprobe` 命令名或自行重复实现配置加载，使用 `sdk.ResolveFFmpeg()` / `sdk.ResolveFFprobe()` / `sdk.ResolveExecutable()` 与 `sdk.ConfigString()`
