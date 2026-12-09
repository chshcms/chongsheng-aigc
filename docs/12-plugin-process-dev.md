# 12 · 子进程应用开发教程

> 崇胜AIGC 的应用开发分为三类：**纯前端插件**、**子进程后端应用**、**混合应用**。
> 本教程聚焦后两类需要自定义后端的应用——通过 `sdk.Run()` + `csctl plugin new`，
> 开发者**零框架改动**即可完成一个应用的后端。

---

## 1. 三种应用类型

| 类型 | 场景 | 后端 | 框架改动 |
| --- | --- | --- | --- |
| **纯前端** `runtime: "none"` | AI 绘图、短视频、语音——调主框架 AI 网关，无需自有表 | ❌ 无 | ❌ 零 |
| **子进程** `runtime: "process"` | AI 画布、Agent 工作流——有自有领域模型 / 表 | ✅ 独立子进程 | ❌ 零 |
| **混合** | 前端 UI + 子进程后端（最常见） | ✅ 独立子进程 | ❌ 零 |

纯前端应用不在本教程范围，可参考主框架内置应用（如 AI 绘画、短视频、语音）的接入方式。

---

## 2. 目录结构

一个完整插件应用由**三处源码/产物目录**组成，以 `canvas-plugin` 为参考实例：

```
chongsheng-aigc/
├── server/
│   ├── cmd/
│   │   ├── server/                  # 主框架二进制
│   │   ├── csctl/                   # 脚手架 & 运维 CLI
│   │   └── canvas-plugin/           # ★ 应用后端源码
│   │       └── main.go              #   sdk.Run(...) + 业务 handler
│   ├── internal/
│   │   ├── plugin/
│   │   │   ├── sdk/runtime.go       # ★ 子进程公共启动包（应用共用，不属于应用）
│   │   │   ├── host.go              #   子进程宿主（Ensure/StartProcess/Proxy）
│   │   │   └── manifest.go          #   manifest 解析 + ext_ 表前缀
│   │   └── ...                      # 其他框架 module（稳定，不再增加业务 module）
│   └── data/
│       └── storage/
│           └── apps/
│               └── canvas-plugin/       # ★ 运行时部署目录（Host 从这里拉起子进程）
│                   ├── manifest.json    #   应用清单
│                   ├── canvas-plugin.exe #   go build 产物
│                   ├── module.mjs       #   前端产物
│                   └── module.css       #   前端产物
│
└── web/
    └── apps/
        └── canvas-plugin/           # ★ 应用前端源码（独立 Vite 项目）
            ├── package.json         #   @cs/canvas-plugin
            ├── vite.config.ts       #   lib 模式，产出 module.mjs / module.css
            ├── manifest.json        #   应用清单（与后端种子同源）
            ├── src/
            │   ├── index.ts         #   mount / unmount 入口
            │   ├── App.vue
            │   ├── api.ts           #   代理路径推导 + AI 网关调用
            │   └── nodes/*.vue
            └── dist/                #   vite build 产物（git 忽略）
                ├── module.mjs
                └── module.css
```

> 子进程启动目录由宿主按 `<storageRoot>/apps/<code>` 自动推导，manifest 不再写 `workDir`。
> 默认即 `server/data/storage/apps/<code>/`，数据目录整体迁移时无需改任何配置。

### 2.1 三处目录的职责

| 目录 | 内容 | 谁产出 | 进 git |
| --- | --- | --- | --- |
| `server/cmd/<code>/` | Go 源码，只写业务 handler | 开发者 / `csctl plugin new` | ✅ |
| `web/apps/<code>/src/` | Vue 源码 | 开发者 | ✅ |
| `web/apps/<code>/dist/` | 前端构建产物 | `vite build` | ❌（`web/**/dist/` 已忽略） |
| `server/data/storage/apps/<code>/` | 二进制 + manifest + 前端产物 | `go build` + `vite build` | ❌（`data/` 已忽略，运行时目录） |

> 对外交付源码包时按 §9 Step 1.1 的结构组织：`manifest.json` + 前端产物（`module.mjs` / `module.css`）+ `backend/` 后端源码；前端 Vue 源码不随源码包交付。

### 2.2 产物命名约定（强制）

| 文件 | 固定名 | 说明 |
| --- | --- | --- |
| 前端 ESM 入口 | `module.mjs` | Vite `lib.fileName` 固定、`package.json` 的 `main`/`module` 同此名 |
| 前端样式 | `module.css` | Vite `assetFileNames: 'module.[ext]'`；入口运行时按同名 `fetch` 注入 |
| 应用清单 | `manifest.json` | 前端源码目录（`web/apps/<code>/`）与部署目录各一份，内容保持一致 |
| 后端二进制 | `<code>[.exe]` | Windows 加 `.exe`；与 manifest 的 `command` 对应 |

`manifest.json` 的 `entry` 指向发布后的位置：`/storage/apps/<code>/module.mjs`。

### 2.3 .gitignore 约定

插件运行时的部署目录 `server/data/storage/` 已被根 `.gitignore` 的 `data/` 规则整体忽略，
二进制与前端产物不会误提交。需要版本化的清单元数据放在 `web/apps/<code>/manifest.json`。

`web/**/dist/` 同样已在仓库根 `.gitignore` 中忽略，前端产物不会误提交。

---

## 3. 5 分钟上手：csctl plugin new

### Step 1 · 生成骨架

```bash
cd server
go build -o csctl.exe ./cmd/csctl/

./csctl.exe plugin new my-feature
```

输出：

```
✓  server/cmd/my-feature/main.go
✓  server/data/storage/apps/my-feature/manifest.json

插件骨架已生成。下一步：
  1. 编译子进程:  cd server && go build -o ./data/storage/apps/my-feature/my-feature ./cmd/my-feature
  2. 构建前端（可选）
  3. 种子片段:    csctl plugin seed my-feature
```

### Step 2 · 编译 & 种子

```bash
# 编译子进程二进制到存储目录（宿主默认启动目录）
cd server
go build -o ./data/storage/apps/my-feature/my-feature.exe ./cmd/my-feature

# 拿应用种子片段
./csctl.exe plugin seed my-feature
```

### Step 3 · 粘贴种子

打开 `server/internal/module/app/service.go`，找到 `officialCatalog()` 切片，
把 `csctl plugin seed` 输出的片段粘贴到最后一个条目后面。完成。

### Step 4 · 前端（可选，有 UI 才做）

`csctl` 只生成后端骨架。需要前端时，复制 `web/apps/canvas-plugin/` 为模板：

```bash
cd web/apps
cp -r canvas-plugin my-feature
# 改两处：package.json 的 name、vite.config.ts 的 fileName 保持 module.mjs
cd my-feature && pnpm install && pnpm build
# 产出 dist/module.mjs + dist/module.css
```

把 `dist/module.mjs`、`dist/module.css` 拷到 `server/data/storage/apps/my-feature/`，
与后端二进制、manifest 放在同一目录。

> **vite.config.ts 两条硬性配置**（模板已配好，改名时别丢）：
>
> ```ts
> // 1. 宿主用浏览器原生 import(entryUrl) 加载，没有 import map，
> //    不能把 vue 等依赖设为 external，必须打进包里
> rollupOptions: { /* 不要写 external: ['vue'] */ }
> // 2. lib 模式不会替换 process.env.NODE_ENV，浏览器无 process 会直接报错
> define: { 'process.env.NODE_ENV': JSON.stringify('production') }
> ```


### 完整命令链（复制即用）

```bash
# ---- 后端 ----
cd server
go build -o csctl.exe ./cmd/csctl/
./csctl.exe plugin new my-feature
go build -o ./data/storage/apps/my-feature/my-feature.exe ./cmd/my-feature
./csctl.exe plugin seed my-feature    # 输出 → 粘贴到 service.go

# ---- 前端（可选）----
cd ../web/apps/my-feature && pnpm install && pnpm build
cp dist/module.mjs dist/module.css ../../../server/data/storage/apps/my-feature/

# ---- 启动 ----
cd ../../../server
go run ./cmd/server/     # 自动拉起 my-feature 子进程
```

最终 `server/data/storage/apps/my-feature/` 应包含：

```
manifest.json  my-feature.exe  module.mjs  module.css
```

---

## 4. SDK 包详解

所有样板都在 `server/internal/plugin/sdk/runtime.go`。

### 4.1 sdk.Run() —— 一键启动

```go
package main

import (
    "github.com/chongsheng-aigc/server/internal/plugin/sdk"
    "github.com/gin-gonic/gin"
    "gorm.io/gorm"
)

func main() {
    err := sdk.Run("my-feature", func(r *gin.RouterGroup, db *gorm.DB) {
        db.AutoMigrate(&MyModel{})       // 自动建表（ext_my_feature_model）
        g := r.Group("/")
        g.GET("/ping", func(c *gin.Context) { c.JSON(200, gin.H{"pong": true}) })
        g.GET("/items", listItems(db))
        g.POST("/items", createItem(db))
    })
    if err != nil {
        // 启动失败（DB 连不上 / 端口被占）
        os.Exit(1)
    }
}
```

`Run()` 内部自动做了这些事：

| 能力 | 说明 |
| --- | --- |
| DB 连接 | 读 Host 注入的 `CS_DB_DRIVER / CS_DB_DSN` env；env 缺失时回退读 `config.yaml` |
| `/healthz` | Host 的 WaitHealthy 会探测 |
| PORT | 从 `PORT` env 读，Host 自动分配空闲端口并注入 |
| 优雅退出 | 信号 handler + logger 初始化 |
| gin.Recovery | panic recovery 中间件 |

### 4.2 鉴权：直接读代理头

子进程**不自己解析 JWT**——主框架的 `/plugins/:code/proxy/*` 代理层已经验过用户，
通过以下头透传主体信息：

```go
p, err := sdk.RequirePrincipal(c)   // 必须租户 + 已登录（C 端操作）
p, err := sdk.RequireTenant(c)      // 只要租户（公共读接口）

// p.TenantID    — 租户 ID，业务表 tenant_id 字段
// p.UserID      — 登录用户 ID
// p.UserType    — enduser / member / platform
// p.TenantCode  — 租户编码（可读）
// p.UserName    — 用户昵称
```

### 4.3 租户隔离：Scope / OwnerScope

```go
// 租户级隔离（所有租户可见的资源，按租户过滤）
db.Where("tenant_id = ?", p.TenantID).Find(&rows)
// 或用 sdk.Scope：
sdk.Scope(db, p).Where("status = ?", "active").Find(&rows)

// 用户私有（C 端用户只看到自己的）
sdk.OwnerScope(db, p).Where("id = ?", id).First(&row)
```

### 4.4 表前缀：ext_{appCode}_

```go
// MyModel 的表名：ext_my_feature_model
type MyModel struct { ... }
func (MyModel) TableName() string { return "ext_my_feature_model" }
```

**必须**加 `ext_{appCode}_` 前缀——多插件共享同库时，前缀保证无冲突。

### 4.5 响应辅助

```go
sdk.OK(c, data)              // → { "data": ... }
sdk.Fail(c, err)             // → { "error": err.Error() }
sdk.GenID()                  // 轻量 ID（base36 时间戳 + 随机）
sdk.ParseJSONField(rawText)  // 解析 DB 里存的 nodes_json / edges_json 等 text 字段
sdk.TopologicalSort(...)     // 画布编排等图算法
```

---

## 5. 后端完整示例：画布 Run 接口

以 AI 画布的 Run 为例，演示完整业务 handler：

```go
type CanvasRun struct {
    ID        string     `gorm:"primaryKey;size:26"`
    CanvasID  string     `gorm:"size:26;index"`
    OwnerID   string     `gorm:"size:26;index"`
    Status    string     `gorm:"size:32"`
    StartNode string     `gorm:"column:start_node;size:128"`
    TaskIDs   string     `gorm:"column:task_ids;type:text"`
    CreatedAt time.Time
    StartedAt *time.Time
}
func (CanvasRun) TableName() string { return "ext_ai_canvas_run" }

func runCanvas(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        // 1. 鉴权 + 隔离
        p, err := sdk.RequirePrincipal(c)
        if err != nil { sdk.Fail(c, err); return }

        // 2. 读画布
        var row Canvas
        if err := sdk.OwnerScope(db, p).
            Where("id = ?", c.Param("id")).
            First(&row).Error; err != nil {
            sdk.Fail(c, err); return
        }

        // 3. 解析 JSON 字段 + 拓扑排序
        nodes := sdk.ParseJSONField(row.NodesJSON).([]map[string]any)
        edges := sdk.ParseJSONField(row.EdgesJSON).([]map[string]any)
        sorted := sdk.TopologicalSort(nodes, edges)

        // 4. 写运行记录
        now := time.Now()
        run := CanvasRun{
            ID: sdk.GenID(), CanvasID: row.ID, OwnerID: p.UserID,
            Status: "running", TaskIDs: strings.Join(sorted, ","),
            StartedAt: &now,
        }
        if err := db.Create(&run).Error; err != nil {
            sdk.Fail(c, err); return
        }

        sdk.OK(c, gin.H{"run": run, "sortedNodes": sorted})
    }
}
```

---

## 6. 前端怎么调子进程 API

### 6.1 代理路径规则

主框架路由：`/plugins/:code/proxy/*path` → 反代到子进程真实端口。

宿主会把 `*path` 原样转发，manifest 不声明路由前缀。子进程自己决定分组，例如：

```go
g := r.Group("/canvas")
g.GET("", listCanvases(db))      // → /canvas
g.GET("/:id", getCanvas(db))     // → /canvas/:id
g.POST("/:id/run", runCanvas(db))// → /canvas/:id/run
```

前端请求时：

```ts
// 宿主 site 同源部署时，直接请求代理路径
fetch('/plugins/ai-canvas/proxy/canvas')
fetch('/plugins/ai-canvas/proxy/canvas/' + id + '/run', { method: 'POST', body: ... })
```

### 6.2 从 PluginContext 推导 code（推荐）

插件 mount 时宿主注入 `ctx.app.code`，前端 api.ts 不必硬编码：

```ts
// api.ts
let appCode: string = ''
export function setContext(ctx: PluginContext) { appCode = ctx.app.code }
const proxyBase = () => `/plugins/${appCode}/proxy`

export const canvasApi = {
  list()      { return fetch(proxyBase() + '/canvas').then(r => r.json()) },
  get(id)     { return fetch(proxyBase() + '/canvas/' + id).then(r => r.json()) },
  run(id, m)  { return fetch(proxyBase() + '/canvas/' + id + '/run', { method: 'POST', body: ... }).then(r => r.json()) },
}
```

```ts
// index.ts 入口
export default {
  mount(el, context) {
    setContext(context)   // 注入
    const app = createApp(App, { context })
    app.mount(el)
    return () => app.unmount()
  },
}
```

### 6.3 混合应用：AI 网关走主框架，CRUD 走子进程

```ts
// canvas-plugin api.ts
const proxyBase = () => `/plugins/${appCode}/proxy`
const aiBase    = `/api/v1/client`    // 主框架 AI 网关，宿主直接 auth

export const canvasApi = {
  list()    { return fetch(proxyBase() + '/canvas') },
  create()  { return fetch(proxyBase() + '/canvas', { method: 'POST', ... }) },
  run(...)  { return fetch(proxyBase() + '/canvas/:id/run', ...) },
}

export const aiApi = {
  generateImage(prompt) { return fetch(aiBase + '/ai/images/generations', { method: 'POST', body: ... }) },
  generateVideo(prompt) { return fetch(aiBase + '/ai/videos/generations', { method: 'POST', body: ... }) },
}
```

### 6.4 租户后台管理页（admin 菜单）

应用需要后台管理入口（模板维护、创作记录、配置管理等）时，不在插件内部自建入口导航，而是通过 manifest 声明「后台管理菜单」：

```json
{
  "menus": [
    { "key": "my-app", "title": "我的应用", "path": "/my-app", "icon": "List" },
    { "key": "records", "title": "创作记录", "path": "/my-app/records", "admin": true },
    { "key": "templates", "title": "模板管理", "path": "/my-app/templates", "admin": true }
  ]
}
```

- `admin: true` 的菜单不进入站点侧边栏与站点路由，只在租户后台生效。
- 租户后台「应用列表」中，该应用卡片会出现「管理」按钮，进入 `/apps/manage/<code>`。
- 管理菜单多于 1 个时，后台页面顶部自动生成 TAB；只有一个时不显示 TAB。
- 宿主按菜单 key 通过 `PluginContext.view` 下发给插件，插件在同一个 `module.mjs` 里分支渲染：

```ts
const props = defineProps<{ context: PluginContext }>()
const adminView = computed(() => String(props.context?.view || ''))

// <RecordsManager v-if="adminView === 'records'" />
// <TemplateManager v-else-if="adminView === 'templates'" />
// <div v-else>站点页面</div>
```

管理接口要求：

- 写接口在 `sdk.RequirePrincipal` 之后叠加管理员判定（`UserType` 为 `member` / `platform_user`），普通成员返回 403。
- 列表接口普通成员只读启用数据，管理员可 `?all=1` 查看全部。
- 增删改必须带 `tenant_id`，避免跨租户操作。
- 管理页样式自包含：租户后台可能没有注入 `--site-*` 变量，所有变量都要带兜底值，不依赖宿主 UI 组件库。

---

## 7. manifest.json 完整参考

```json
{
  "entry":      "/storage/apps/my-feature/module.mjs",
  "runtime":    "process",
  "command":    "./my-feature",
  "healthPath": "/healthz",
  "menus": [
    { "key": "my-feature", "title": "我的应用", "path": "/my-feature", "icon": "List" },
    { "key": "templates", "title": "模板管理", "path": "/my-feature/templates", "admin": true }
  ],
  "terminalHandlers": {
    "h5":        { "renderer": "native" },
    "wap":       { "renderer": "native" },
    "mp-weixin": { "renderer": "webview", "url": "/my-feature" },
    "app":       { "renderer": "webview", "url": "/my-feature" }
  },
  "permissions": ["my-feature:view", "my-feature:manage"],
  "dailyQuota": 10000,
  "timeoutSeconds": 30
}
```

| 字段 | 说明 | 必填 |
| --- | --- | --- |
| `runtime` | `"process"` — 子进程；`"none"` — 纯前端；`"http"` — 远程服务；`"internal"` — 内网 | ✅ |
| `command` | 子进程可执行文件，相对部署目录 `<storageRoot>/apps/<code>` | process 必须 |
| `healthPath` | 健康检查路径，Host 轮询直到 200；省略默认 `/healthz` | 可选 |
| `entry` | 前端模块入口；省略时自动填 `/storage/apps/<code>/module.mjs` | 可选 |
| `menus` | 菜单数组；`admin: true` 表示租户后台管理页（不进入站点菜单），`key` 会作为 `PluginContext.view` 下发 | 推荐 |
| `terminalHandlers` | 各终端渲染方式（native / webview） | 推荐 |
| `permissions` | 声明权限，总后台自动注册到 IAM | 可选 |
| `dailyQuota` | 每日 API 调用上限（Host 自动扣减） | 可选 |
| `timeoutSeconds` | 单次代理请求超时 | 可选 |

> `workDir`、`routePrefix`、`entryPath` 已废弃：启动目录由宿主按 `<storageRoot>/apps/<code>` 推导，
> 业务路由前缀由子进程自己决定（宿主统一走 `/plugins/<code>/proxy`），前端入口以 `entry` 为准。

---

## 8. 开发调试

### 本地直跑子进程

不经过主框架，直接调试后端 handler：

```bash
# 子进程自动读 config.yaml（回退路径）
cd server
go run ./cmd/my-feature/main.go
# → "my-feature listening on :9100"
```

```bash
# 测试接口
curl http://localhost:9100/healthz
# → {"status":"ok","app":"my-feature"}

curl http://localhost:9100/canvas
# → 需要 X-CS-Tenant-Id 等代理头才能过鉴权
curl -H "X-CS-Tenant-Id: t_demo" \
     -H "X-CS-User-Id: u_demo" \
     http://localhost:9100/canvas
```

### 经过主框架代理（真实链路）

```bash
# 1. 主框架启动（拉起子进程并注入 PORT）
go run ./cmd/server/main.go

# 2. 主框架自动发现并拉起 my-feature 子进程
#    通过 /plugins/my-feature/proxy/* 访问
curl http://localhost:8080/plugins/my-feature/proxy/my-feature/ping
```

### 查看子进程日志

```
总后台 → 插件 → 实例列表 → 查看日志
或
platform 模块 /plugins/:code/logs
```

### 手动重启

```bash
# 子进程崩溃后 Host 会自动重启
# 总后台也有"重启实例"按钮
# 或 API: POST /plugins/:code/restart
```

---

## 9. 部署上线路径

```
开发者本地 → 产出 zip → 总后台导入 → 租户安装 → C 端刷新即生效
```

> 提交上架审核 / 源码交付时，还需额外产出源码包（见 Step 1.1）。总后台「导入应用包」只使用运行包，源码包不作为导入输入。

### Step 1 · 打包

`server/data/storage/apps/<code>/` 已经是可直接打包的目录（构建产物 + manifest）：

```
server/data/storage/apps/my-feature/  →  zip -r my-feature.zip 该目录下所有文件
├── manifest.json                     ← 必带
├── my-feature[.exe]                  ← Go 编译产物
├── module.mjs                        ← 前端产物（如果有）
└── module.css                        ← 前端产物（如果有）
```

注意：打包目标平台决定二进制后缀。**Linux 服务器上部署时需交叉编译**：

```bash
GOOS=linux GOARCH=amd64 go build -o ./data/storage/apps/my-feature/my-feature ./cmd/my-feature
```

### Step 1.1 · 打包源码包（提交上架审核 / 源码交付）

源码包与运行包分开：前端只交付构建产物，不交付 Vue 源码。

```text
<code>-source/
├── manifest.json            # 插件清单（必需）
├── module.mjs               # 前端 ESM 入口（有界面时必需）
├── module.css               # 前端样式（可选）
└── backend/                 # Go 后端源码
    ├── go.mod               # 必需
    ├── go.sum
    ├── cmd/
    │   └── <code>/
    │       └── main.go      # package main（必需）
    └── internal/
        └── ...              # main.go 依赖的公共包（如 plugin/sdk）
```

打包要求：

- 前端不提交 `web/apps/<code>/` 源码，直接取构建产物 `module.mjs` / `module.css`。
- `backend/go.mod` 的 module 路径与主框架一致（`github.com/chongsheng-aigc/server`），把 `server/internal/plugin/sdk` 等被 `main.go` 引用的公共包复制到 `backend/internal/` 下。
- 在 `backend/` 执行 `go mod tidy` 生成完整 `go.sum`，并用 `go build ./cmd/<code>` 验证可独立编译。
- 源码包用于提交上架审核 / 源码交付，**不是**总后台「导入应用包」的输入；总后台导入仍使用 Step 1 的运行包。

### Step 2 · 总后台导入

**路径：** 总后台 → 应用列表 → **导入应用包** → 上传 zip。

后端 `POST /platform/apps/import/zip` 会：
1. 读取包内 `manifest.json`（需含 `code` / `name` / `version` 与运行时配置）
2. 解压到 `<storageRoot>/apps/<code>/`（默认 `server/data/storage/apps/<code>/`）
3. 写入/升级应用目录记录（`manifest_json`、`entry_path`）；自动剔除废弃的 `workDir` / `routePrefix` / `entryPath`
4. `runtime=process` 时，宿主按 `<storageRoot>/apps/<code>` 推导启动目录并拉起子进程
5. 授予平台自有授权（`license.source=local`）并同步权限

同 `code` 的包重复导入 = 版本升级，旧文件整目录替换。

### Step 3 · 租户启用

**路径：** 租户后台 → 应用 → 找到 My Feature → 点安装/启用。

### Step 4 · C 端验证

访问 `/app/my-feature` → 宿主加载 `module.mjs` → 动态 mount → 子进程代理自动生效。

**零框架改动、零编译重启。**

---

## 10. 设计原则（必读）

### 10.1 表命名强制 ext_{appCode}_

❌ 禁止：
```go
type Item struct {}
func (Item) TableName() string { return "items" }
```

✅ 必须：
```go
func (Item) TableName() string { return "ext_my_feature_item" }
```

### 10.2 子进程不自己解析 JWT

❌ 禁止：
```go
// 在子进程里引主框架 iam.JWTManager
jwtManager := iam.NewJWTManager(...)
token, _ := c.Cookie("token")
claims, _ := jwtManager.Parse(token)
```

✅ 必须用代理头：
```go
p, err := sdk.RequirePrincipal(c)
// 主框架 proxy handler 已经验过用户，直接用
```

### 10.3 主框架 container.go 不再新增业务 module

❌ 禁止（反模式，canvas 曾经走的错路）：
```go
// container.go
import "github.com/chongsheng-aigc/server/internal/module/my-feature"
myFeatureMod := myfeature.NewModule(db)
registry := NewRegistry(..., myFeatureMod)
menus.Add(..., myFeatureMod)
```

✅ 必须走子进程 + manifest：
```go
// container.go 干净，不改
pluginMod.Host().SetExtraEnv(map[string]string{"CS_DB_DSN": cfg.DB.DSN})
// seed 只在 app/service.go officialCatalog() 加一条
```

### 10.4 子进程不依赖主框架的业务 module

子进程的 `go.mod` **不要** import `server/internal/module/*`（ai / billing / tenant 等）。
子进程**只** import：

```go
import (
    "github.com/chongsheng-aigc/server/internal/plugin/sdk"  // ★ 允许：公共启动包
    "github.com/gin-gonic/gin"
    "gorm.io/gorm"
    // ...
)
```

需要 AI 能力 → 直接 fetch 主框架 `/api/v1/client/ai/*`。
需要计费 → 调 Host API `/plugins/:code/quota/consume`（主框架已暴露）。

---

## 11. FAQ

### Q: 子进程崩了会影响主框架吗？
**不会。** 进程隔离 + Host 自动重启。主框架 WaitHealthy 轮询 `/healthz`，恢复后自动可用。

### Q: 子进程和主框架共享 DB 吗？
**是的。** Host 注入 `CS_DB_DRIVER / CS_DB_DSN`，子进程连同库。
表用 `ext_{appCode}_` 前缀保证隔离。

### Q: 多租户怎么隔离？
两层隔离：
1. **表级**：`sdk.Scope(db, p)` 自动加 `WHERE tenant_id = p.TenantID`
2. **用户级**：`sdk.OwnerScope(db, p)` 加 `WHERE owner_id = p.UserID`

### Q: 可以用主框架的 Redis 吗？
**可以但暂未封装。** Host 当前只透传了 DB 连接。
需要 Redis 时在 `container.go` 的 `SetExtraEnv` 里加一行 `"CS_REDIS_ADDR": cfg.Redis.Addr`，
sdk 暴露 `LoadRedis()` 方法即可（改动在 Host 层，一次加所有子进程受益）。

### Q: 子进程可以用 MySQL / PostgreSQL 吗？
**可以。** `sdk.LoadDB()` 按 `CS_DB_DRIVER` 切分 dialector：
`postgres.Open()` / `mysql.Open()` / `sqlite.Open()`，自动适配。

### Q: 前端直接调主框架 AI 网关还是调子进程？
都可以。画布示例：
- CRUD（canvasApi.list/create/run）→ 子进程 `/plugins/ai-canvas/proxy/canvas`
- AI 生成（aiApi.generateImage/generateVideo）→ 主框架 `/api/v1/client/ai/*`

### Q: 怎么读配置文件？
主框架配置自动可用。`CS_CONFIG_FILE` env 缺失时，`sdk.LoadDB()` 按
`./config` → `../config` → `/app/config` → `.` 的顺序读 config.yaml。

### Q: 子进程需要自己启一个前端 Vite dev server 调试吗？
不需要。前端模块（module.mjs）静态由宿主加载。
调试后端逻辑时，主框架启动后子进程自动拉起即可。

### Q: 为什么 runtime 选 "process" 而不是 "internal"？
`internal` 表示**子进程主动连接主框架暴露的本地服务**（如 Unix socket），
适用于非常轻量的 sidecar。`process` 表示**子进程起一个自己的 HTTP server**，
宿主反代到它——你的业务 handler 是标准的 gin router，独立可测试，推荐用 `process`。

---

## 12. 快速检查清单

> 写完一个子进程应用后，对照这个清单自查：

- [ ] **表前缀**：所有 GORM model 的 `TableName()` 都返回 `ext_{appCode}_xxx`
- [ ] **鉴权**：所有需要 C 端登录的接口都调了 `sdk.RequirePrincipal(c)`
- [ ] **租户隔离**：所有读写都用 `sdk.Scope` 或 `sdk.OwnerScope` 过滤
- [ ] **路由前缀**：业务路由由子进程自己 `r.Group(...)` 决定，宿主统一走 `/plugins/<code>/proxy`，manifest 不声明前缀
- [ ] **产物命名**：前端固定产出 `module.mjs` + `module.css`，`manifest.entry` 指向 `/storage/apps/<code>/module.mjs`
- [ ] **产物落位**：`server/data/storage/apps/<code>/` 里齐了 manifest + 二进制 + module.mjs + module.css
- [ ] **manifest 双份一致**：`web/apps/<code>/manifest.json` 与部署目录 `server/data/storage/apps/<code>/manifest.json` 内容一致
- [ ] **不引业务 module**：go.mod 里没有 `server/internal/module/ai` / `billing` 等
- [ ] **种子只加在 officialCatalog**：没改 container.go 的 import 或注册行
- [ ] **AutoMigrate 在 Run 里调用**：启动时自动建表，不影响主框架 migration
- [ ] **能独立编译**：`go build ./cmd/my-feature/` 零错误
- [ ] **源码包结构**：`dist/<code>-<version>-src.zip` 根目录为 `<code>-source/`，含 `manifest.json`、`module.mjs`、`module.css` 与 `backend/`（`go.mod`、`go.sum`、`cmd/<code>/main.go`、`internal/...`）
- [ ] **源码包不含前端源码**：没有 `web/apps/<code>/`；`backend/` 在独立目录 `go mod tidy` 后 `go build ./cmd/<code>` 通过
- [ ] **本地能直跑**：不经过主框架也能 `go run` + `curl /healthz`
- [ ] **有前端时**：`setContext(ctx)` 在 mount 时调用，api.ts 从 ctx.app.code 推导代理路径
- [ ] **有后台管理页时**：manifest 管理菜单已标 `admin: true`；前端按 `context.view` 分支渲染；写接口叠加租户管理员校验；站点侧边栏不出现管理菜单；租户后台应用卡片「管理」入口可正常进入
