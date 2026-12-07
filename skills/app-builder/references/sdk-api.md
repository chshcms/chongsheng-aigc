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

## 响应与工具

```go
sdk.OK(c, data)     // {"data": ...}
sdk.Fail(c, err)    // {"error": "..."}
sdk.GenID()         // 轻量唯一 ID
sdk.ParseJSONField(raw) // 解析 DB 中的 JSON text 字段
```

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
