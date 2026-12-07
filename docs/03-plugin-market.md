# 03 · 应用市场与插件规范

## 1. 概念模型

```mermaid
flowchart LR
    DEV["应用开发者<br/>v1.1 开放"] -->|打包 .zip + 签名| REG["官方市场 Registry<br/>目录 / 版本 / 签名包 / 授权"]
    REG -->|总后台同步+下载| POOL["平台应用池<br/>app / app_version"]
    POOL -->|审核发布| POOL
    POOL -->|平台安装(可选内置)| HOST["宿主 server"]
    POOL -->|租户可见| MARKET["租户应用市场"]
    MARKET -->|启用 + 授权| TA["tenant_app<br/>租户应用实例"]
    TA -->|按需拉起| RUN["插件子进程<br/>go-plugin gRPC"]
    TA -->|加载| FE["前端契约模块<br/>ESM + manifest"]
    RUN -->|Host API| HOST
```

| 概念 | 说明 |
| --- | --- |
| 应用 `app` | 能力单元，全局唯一 ID（反向域名，如 `com.example.weather`） |
| 版本 `app_version` | 不可变版本，含后端二进制、前端产物、迁移脚本、manifest 快照 |
| 应用池 | 平台侧统一管理的应用与版本仓库 |
| 官方市场 | 官方 Registry，统一目录、签名包与授权，所有总后台均可接入 |
| 安装 `app_install` | 平台在某环境安装某版本（写文件、执行迁移、注册路由） |
| 租户启用 `tenant_app` | 租户开通某应用，产生租户级配置与授权 |
| 内置应用 | 随主程序编译，走同一套 manifest 契约，无子进程 |
| 扩展应用 | 运行期安装的插件包，子进程运行 |

### 1.1 运行时选型说明

| 方案 | 结论 | 原因 |
| --- | --- | --- |
| Go 原生 `plugin`（.so） | ❌ 不采用 | 仅 Linux、Go 版本/依赖必须完全一致、无法热卸载、崩溃影响主进程 |
| 编译期注册 | ✅ 内置应用 | 官方核心应用最稳定，性能最优 |
| hashicorp/go-plugin（gRPC 子进程） | ✅ 扩展应用 | 跨平台（Windows/Linux/macOS）、进程隔离、可热插拔、生态成熟 |
| WASM | ⏳ 预留 | 轻量工具函数可考虑，暂不作为应用形态 |
| 独立微服务 | ⏳ 预留 | 大型应用可自行暴露 HTTP 并在 manifest 中声明 `runtime.mode: remote`（反向代理接入） |

### 1.2 官方应用市场（Registry）

**定位**：官方统一的应用目录与分发服务。所有部署了崇胜AIGC 总后台的站点（SaaS 或私有化）都能接入，同步官方应用目录、下载签名包并安装使用；后续开放开发者发布，形成「官方市场 + 私有应用池」双层结构。

| 项 | 说明 |
| --- | --- |
| 形态 | 独立 Go 服务 `apps/registry`（官方托管或自建），对象存储 + CDN 分发 |
| 接入配置 | 总后台配置 `market.official_url`、`market.site_id`、`market.site_license`（站点授权码）、`market.sync_interval` |
| 站点激活 | 首次接入调用 `POST /v1/sites/activate`，绑定实例 ID 与域名，返回站点令牌与可用应用范围 |
| 同步 | 定时/手动拉取目录增量（`GET /v1/catalog?since=`），写本地 `app` / `app_version`（`source=official`） |
| 下载 | 按版本获取一次性签名 URL，下载后校验 SHA-256 + Ed25519 签名，再进入安装流水线 |
| 授权 | 支持免费、试用、订阅、按站点授权；未授权应用在租户市场置灰并提示原因 |
| 离线 | 支持导出/导入 `.csapp` 离线包（同样签名校验），满足内网私有化 |
| 上报（可选） | 安装/启用统计回传，可关闭；不回传租户与用户数据 |

**Registry 接口（v1）**

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/v1/sites/activate` | 站点注册/续期，返回令牌与授权范围 |
| GET | `/v1/catalog` | 应用目录（支持 `since` 增量、分类、关键词） |
| GET | `/v1/apps/{appId}` | 应用详情、版本列表、兼容范围 |
| GET | `/v1/apps/{appId}/versions/{version}` | 版本元数据与清单快照 |
| GET | `/v1/apps/{appId}/versions/{version}/download` | 获取签名下载地址（短期有效） |
| POST | `/v1/installs/report` | 安装/启用统计（可选） |

**与本地应用池的关系**

| 来源 | 行为 |
| --- | --- |
| `official` | 只读同步，本地不可改元数据，可安装/启用/升级 |
| `private` | 站长手动上传或离线包导入，自主审核 |
| `builtin` | 随主程序编译，始终可用，不走下载 |

> 后续开放开发者发布时：开发者上传至 Registry → 官方审核 → 进入目录；站长可选择「仅官方认证应用」或「包含第三方应用」。

---

## 2. 应用包结构

```text
com.example.weather-1.0.0.zip
├── plugin.yaml                  # 应用清单（必需）
├── icon.png                     # 列表图标 256x256
├── README.md                    # 应用说明（展示在详情页）
├── bin/
│   ├── plugin-windows-amd64.exe
│   ├── plugin-linux-amd64
│   └── plugin-darwin-arm64
├── frontend/
│   ├── index.js                 # ESM 产物（external 到宿主）
│   ├── index.css
│   └── manifest.json            # 前端契约：路由/菜单/物料/插槽
├── migrations/
│   ├── 001_init.up.sql
│   ├── 001_init.down.sql
│   └── 002_add_field.up.sql
└── signature.ed25519            # 对包内文件清单的签名
```

包限制：≤ 100MB；禁止软链接；禁止路径穿越（`..`、绝对路径）；文件清单 SHA-256 校验。

---

## 3. plugin.yaml 规范（`cs.ai/v1`）

```yaml
apiVersion: cs.ai/v1
kind: Application

metadata:
  id: com.example.weather          # 反向域名，全局唯一，不可变更
  name: 天气助手
  version: 1.0.0                   # SemVer
  description: 提供城市天气查询工具，可被 Agent 调用，并提供装修卡片物料
  icon: icon.png
  category: ai-tool                # ai-tool | marketing | commerce | content | industry | system
  tags: [天气, 工具]
  vendor:
    name: ChongshengAIGC
    email: dev@example.com
    homepage: https://example.com
  license: MIT
  minHostVersion: ">=1.0.0 <2.0.0"

spec:
  type: extension                  # builtin | extension | remote
  runtime:
    mode: subprocess               # subprocess | remote
    entry:                         # 按平台选择，未声明则视为不支持该平台
      windows-amd64: bin/plugin-windows-amd64.exe
      linux-amd64: bin/plugin-linux-amd64
      darwin-arm64: bin/plugin-darwin-arm64
    protocol: v1                   # 插件协议版本
    healthCheck:
      interval: 10s
      timeout: 3s
    resources:
      maxMemoryMB: 256
      maxCPU: 0.5
      maxRestarts: 3

  # 声明式权限：安装/启用时由管理员授权，运行时由宿主校验
  permissions:
    - ai.model.invoke              # 调用对话模型（受限额度）
    - ai.image.generate            # 生图能力
    - ai.video.generate            # 生视频能力
    - ai.audio.synthesize          # TTS / ASR / 音乐
    - ai.knowledge.read            # 读取知识库（仅授权库）
    - storage.write                # 写对象存储（限定前缀）
    - db.migrate                   # 执行插件自身迁移
    - http.outbound                # 出网请求（需配合 allowedHosts）
    - event.publish
    - event.subscribe
    - cache.readwrite
    - settings.read
  allowedHosts:
    - api.weather.com
    - api.weather.gov.cn

  # 后端路由：挂在 /api/v1/ext/{appId} 下，由宿主代理
  routes:
    - method: POST
      path: /weather/query         # 最终：POST /api/v1/ext/com.example.weather/weather/query
      handler: QueryWeather
      auth: tenant                  # public | tenant | client
      permission: weather:query

  # 后台菜单（可选）
  menus:
    - key: weather
      title: 天气助手
      icon: cloud-sun
      path: /apps/weather
      parent: apps
      permission: weather:query

  permissionsDef:                   # 应用自定义权限码，供角色分配
    - code: weather:query
      name: 查询天气

  # 事件
  events:
    publish: [weather.queried]
    subscribe: [ai.chat.completed]

  # 租户级配置表单（JSON Schema，后台自动渲染）
  settingsSchema:
    type: object
    required: [apiKey]
    properties:
      apiKey:
        type: string
        title: API Key
        format: password
        x-secret: true
      defaultCity:
        type: string
        title: 默认城市
        default: 杭州
      unit:
        type: string
        title: 温度单位
        enum: [celsius, fahrenheit]
        default: celsius

  # Agent 可调用的工具声明（自动注册到工具市场）
  tools:
    - name: query_weather
      description: 查询指定城市实时天气
      parameters:
        type: object
        properties:
          city: { type: string, description: 城市名 }
        required: [city]
      handler: ToolQueryWeather

  # 前端契约
  frontend:
    entry: frontend/index.js
    styles: [frontend/index.css]
    manifest: frontend/manifest.json
    hostApi: "^1"

  # 迁移
  migrations:
    up: migrations/*.up.sql
    down: migrations/*.down.sql
    scope: tenant                  # tenant | platform（tenant 表示在每个租户域执行）

  # 数据处置
  data:
    onDisable: keep                # keep | purge
    onUninstall: keep              # keep | purge

  # 计费（可选）
  pricing:
    mode: subscription             # free | subscription | usage
    plans:
      - code: basic
        name: 基础版
        price: 0
        quota: { weather_query: 1000 }   # 每月调用次数
      - code: pro
        name: 专业版
        price: 99
        period: month
        quota: { weather_query: 50000 }
```

> 计费边界：应用自身订阅/调用次数由宿主统一结算（`pricing.mode`），走平台账本；应用调用 AI 能力产生的模型费用始终按宿主三层价格体系计算，不重复计入应用 `usage` 配额，避免双重扣费。

### 3.1 字段校验规则

| 校验 | 规则 |
| --- | --- |
| `metadata.id` | `^[a-z0-9]+(\.[a-z0-9-]+)+$`，长度 6~64，禁止与内置应用冲突 |
| `metadata.version` | SemVer 2.0；同 ID 版本不可覆盖 |
| `minHostVersion` | 安装时与宿主版本比对，不满足拒绝 |
| `runtime.entry` | 文件必须存在且位于包内；平台不匹配则该平台不可安装/运行 |
| `permissions` | 未知权限直接拒绝安装（前向兼容需宿主先行支持） |
| `routes.path` | 以 `/` 开头，禁止与宿主保留路径冲突（`/admin`、`/platform`、`/client`） |
| `settingsSchema` | 合法 JSON Schema；`x-secret` 字段加密存储、日志脱敏 |
| 签名 | `signature.ed25519` 必填（生产模式），公钥由平台运营配置 |

---

## 4. 生命周期

### 4.1 状态机

> 官方来源的应用在本地先以「目录可见」状态存在（`app.status=listed`），未下载安装前不占用磁盘；站长点击安装后才进入安装流水线。

```mermaid
stateDiagram-v2
    [*] --> uploaded: 上传应用包
    uploaded --> rejected: 校验失败(签名/兼容/路径)
    uploaded --> pending_review: 校验通过
    pending_review --> published: 平台审核通过
    pending_review --> rejected: 审核驳回
    published --> installing: 平台安装
    installing --> installed: 迁移成功 + 注册完成
    installing --> install_failed: 失败(可回滚重试)
    installed --> disabling: 停用
    disabling --> installed: 启用
    installed --> upgrading: 升级
    upgrading --> installed: 成功(版本指针切换)
    upgrading --> installed: 失败(自动回滚)
    installed --> uninstalling: 卸载
    uninstalling --> [*]: 保留或清理数据
```

### 4.2 安装流水线（平台）

```text
1. 来源获取：官方 Registry 下载 / 手动上传 / 离线包导入 → 临时目录
2. 安全校验：大小/文件数/路径穿越/软链接/清单哈希/Ed25519 签名
3. 规范校验：JSON Schema 校验 plugin.yaml、SemVer、宿主版本、平台二进制齐全
4. 依赖校验：hostApi 版本、依赖应用（如有）
5. 写入 app / app_version（manifest 快照 + 文件哈希）
6. 复制到 data/apps/{appId}/{version}/，current 指针暂不切换
7. 执行 platform 域迁移（若有）
8. 注册：权限码、后台菜单、插件路由（DB 驱动，无需重启）
9. 启动子进程健康检查（仅当平台安装）
10. 状态 installed，current 指向新版本；失败则清理并回滚
```

### 4.3 租户启用

```text
租户浏览应用市场 → 点击启用
 → 校验套餐可用应用数与权限
 → 创建 tenant_app（状态 enabling）→ 若应用声明 pricing，先创建订阅
 → 在租户域执行 migrations（scope=tenant）
 → 初始化租户默认配置（settingsSchema default 值合并）
 → 授权权限码给租户管理员角色
 → 状态 enabled；前端模块与菜单对该租户可见
```

> 同一应用在同一租户只能有一个启用实例；不同租户配置、数据相互隔离。

### 4.4 升级

| 步骤 | 说明 |
| --- | --- |
| 兼容检查 | 新版本 `minHostVersion`、协议版本、租户级数据迁移是否破坏性 |
| 备份 | 记录当前版本目录与迁移版本，必要时导出插件表快照 |
| 迁移 | 在平台域与所有已启用租户域执行 `up` |
| 切换 | 更新 `current` 指针 → 重启子进程 → 健康检查 |
| 回滚 | 健康检查失败：切回旧版本目录 + 执行对应 `down`（若提供）；否则标记需人工介入 |

### 4.5 卸载

```text
停用 → 停止子进程（SIGTERM，10s 后 SIGKILL）
 → 注销路由/菜单（软删除，保留审计）
 → 按 data.onUninstall 决定保留或清理表与数据
 → 删除前端模块缓存与版本目录
 → tenant_app 状态 removed
```

---

## 5. 运行时与 Host API

### 5.1 宿主职责

| 职责 | 实现 |
| --- | --- |
| 进程管理 | 按需拉起、健康检查、异常重启（上限 3 次）、优雅退出 |
| 路由代理 | Gin 通配 `ANY /api/v1/ext/:appId/*path` → gRPC 转发；按 manifest 校验 method/path |
| 租户上下文 | 每次调用注入 `tenant_id`、`user_id`、`locale`、`permissions`，插件无法伪造 |
| 能力注入 | 通过 gRPC 回调宿主实现 Host API |
| 资源限制 | 内存/CPU/超时（默认 30s，流式除外）/并发上限 |
| 审计 | 路由调用、Host API 调用、配置读取全部留痕 |

### 5.2 插件协议（proto 草案）

```protobuf
// api/proto/plugin/v1/plugin.proto
service PluginService {
  rpc Info(Empty) returns (PluginInfo);
  rpc Invoke(InvokeRequest) returns (InvokeResponse);          // 普通路由
  rpc InvokeStream(InvokeRequest) returns (stream StreamChunk); // SSE 场景
  rpc Register(RegisterRequest) returns (RegisterResponse);     // 工具/物料/事件声明
  rpc Shutdown(Empty) returns (Empty);
}

service HostService {                                           // 宿主 → 插件侧调用宿主能力
  rpc GetTenant(TenantRef) returns (TenantInfo);
  rpc GetUser(UserRef) returns (UserInfo);
  rpc GetSettings(AppRef) returns (Settings);
  rpc Query(QueryRequest) returns (QueryResult);                // 受限数据访问（自动租户域）
  rpc Execute(ExecRequest) returns (ExecResult);
  rpc CacheGet(CacheKey) returns (CacheValue);
  rpc CacheSet(CacheSetRequest) returns (Empty);
  rpc StoragePut(stream Bytes) returns (FileRef);
  rpc StorageGet(FileRef) returns (stream Bytes);
  rpc AIInvoke(AIRequest) returns (AIResponse);
  rpc AIStream(AIRequest) returns (stream AIChunk);
  rpc AIGenerate(AIGenerateRequest) returns (AIGenerateResponse);  // 创建图像/视频/音频任务
  rpc AIGetTask(TaskRef) returns (AITask);                        // 查询任务进度与结果
  rpc AIGetCapabilities(CapabilityQuery) returns (CapabilityList); // 当前租户可用能力与模型
  rpc AIQuote(QuoteRequest) returns (QuoteResult);                // 报价（仅零售价）
  rpc PublishEvent(Event) returns (Empty);
  rpc Log(LogEntry) returns (Empty);
  rpc HTTPRequest(HTTPRequest) returns (HTTPResponse);           // 出网代理：白名单 + 审计
}
```

### 5.3 Host API 权限矩阵

| Host API | 所需权限 | 约束 |
| --- | --- | --- |
| `GetTenant` / `GetUser` | 默认允许 | 仅当前租户/当前用户，字段脱敏 |
| `GetSettings` | `settings.read` | 返回解密后的租户配置（`x-secret` 亦解密，仅内存） |
| `Query` / `Execute` | `db.migrate`（表限定） | 仅能访问 `ext_{appId}_*` 前缀的表，自动注入 `tenant_id` |
| `CacheGet/Set` | `cache.readwrite` | Key 强制前缀 `app:{appId}:` |
| `StoragePut/Get` | `storage.write` | 路径强制前缀 `apps/{appId}/{tenantId}/`，大小限制 |
| `AIInvoke/AIStream` | `ai.model.invoke` | 只能使用平台/租户授权给该应用的模型；计入应用用量 |
| `AIGenerate/AIGetTask` | `ai.image.generate` / `ai.video.generate` / `ai.audio.synthesize` | 按能力授权，受应用额度与租户配额双重限制；结果写入应用可见资产；按租户接入模式（platform/byok）自动选择密钥，插件不接触密钥 |
| `AIGetCapabilities/AIQuote` | 默认允许 | 仅返回当前租户可用能力与**零售价**，不暴露成本价与进件价；报价不扣费；应用不得自行内置单价 |
| `Moderate` | `ai.moderation` | 文本/图像/视频/音频审核，避免插件自行对接多家审核 |
| `PublishEvent` | `event.publish` | 只能发布 manifest 声明的事件 |
| `HTTPRequest` | `http.outbound` | 仅 `allowedHosts`，禁内网地址（防 SSRF），记录审计 |
| `Log` | 默认允许 | 结构化，自动附加 tenant/app |

**不可用能力（有意不暴露）**：原始数据库连接、任意文件系统、执行系统命令、读取其他应用配置、跨租户查询。

### 5.4 插件骨架

```go
// plugins/weather/main.go
package main

import (
    "context"
    "github.com/hashicorp/go-plugin"
    "github.com/chongsheng-aigc/server/pkg/plugin-sdk"
)

type WeatherApp struct{ host plugin.SDKHost }

func (a *WeatherApp) Info() *sdk.PluginInfo {
    return &sdk.PluginInfo{ID: "com.example.weather", Version: "1.0.0", Protocol: "v1"}
}

func (a *WeatherApp) Invoke(ctx context.Context, req *sdk.InvokeRequest) (*sdk.InvokeResponse, error) {
    switch req.Handler {
    case "QueryWeather":
        var in struct{ City string `json:"city"` }
        if err := req.Bind(&in); err != nil { return nil, err }
        cfg, _ := a.host.GetSettings(ctx)
        forecast, err := query(ctx, cfg, in.City)
        if err != nil { return nil, err }
        return sdk.JSON(200, forecast), nil
    case "ToolQueryWeather":
        return sdk.JSON(200, toolQuery(ctx, a.host, req)), nil
    default:
        return sdk.Error(404, "handler not found"), nil
    }
}

func main() {
    plugin.Serve(&plugin.ServeConfig{
        HandshakeConfig: sdk.Handshake,
        Plugins:         map[string]plugin.Plugin{"app": &sdk.AppPlugin{Impl: &WeatherApp{}}},
    })
}
```

### 5.5 开发与本地调试

```bash
csctl plugin init weather --id com.example.weather       # 生成骨架
csctl plugin dev   ./weather --host http://localhost:8080 # 本地挂载、热重载、日志直出
csctl plugin build ./weather                              # 交叉编译三平台二进制
csctl plugin pack  ./weather -o com.example.weather-1.0.0.zip --sign ./keys/dev.key
csctl plugin verify ./com.example.weather-1.0.0.zip        # 校验清单与签名
```

### 5.6 当前实现（HTTP 宿主协议）

宿主模块位于 `server/internal/module/plugin`，采用 HTTP 反向代理而非 gRPC，插件清单存于 `app.manifest_json`：

```json
{
  "runtime": "http",
  "baseUrl": "http://127.0.0.1:9101",
  "healthPath": "/healthz",
  "entry": "https://cdn.example.com/weather/index.mjs",
  "slots": ["home.top"],
  "materials": [{ "type": "weather.card", "label": "天气卡片" }],
  "dailyQuota": 2000
}
```

| 能力 | 端点 / 行为 |
| --- | --- |
| 后端代理 | `GET/POST/PUT/PATCH/DELETE /api/v1/client/plugins/:code/proxy/*path` → 插件 `baseUrl`，自动注入 `X-CS-Tenant-Id`、`X-CS-Tenant-Code`、`X-CS-App-Code` 与短期 `X-CS-Plugin-Token` |
| 宿主上下文 | `GET /api/v1/client/plugins/:code/context`，校验令牌后返回租户、版本、settings、manifest |
| 调用额度 | `POST /api/v1/client/plugins/:code/quota/consume`，按租户 + 应用 + UTC 日期累加，超限返回 429 |
| 实例状态 | `GET /api/v1/platform/plugins/:code/instance`（`platform:plugin:view`） |
| 重启 | `POST /api/v1/platform/plugins/:code/restart`（`platform:plugin:manage`） |
| 数据隔离 | `plugin.TablePrefix(code)` 生成 `ext_{code}_`；`ValidateTable` 拒绝访问宿主表与其他应用表 |
| 运行时 | `http`（外部服务）、`process`（宿主拉起子进程，环境变量注入 `CS_PLUGIN_APP_CODE` 等）、`none`（纯前端模块） |
| 令牌 | HMAC-SHA256(tenantID + appCode + 过期时间)，密钥来自 `CS_PLUGIN_HOST_SECRET` |

签名校验、增量目录、未授权应用拦截见第 1.2 节与 `registry.go`。

---

## 6. 前端契约模块

### 6.1 前端 manifest（`frontend/manifest.json`）

```json
{
  "appId": "com.example.weather",
  "version": "1.0.0",
  "hostApi": "^1",
  "entry": "index.js",
  "routes": [
    { "path": "/apps/weather", "name": "WeatherHome", "component": "WeatherHome", "menuKey": "weather" }
  ],
  "menus": [{ "key": "weather", "title": "天气助手", "path": "/apps/weather", "icon": "cloud-sun" }],
  "slots": [
    { "target": "chat.sidebar", "component": "WeatherWidget", "order": 10 },
    { "target": "admin.dashboard", "component": "WeatherCard", "order": 20 }
  ],
  "materials": [
    { "type": "weather-card", "name": "天气卡片", "group": "content", "entry": "materials/WeatherCard" }
  ],
  "locales": { "zh-CN": "locales/zh-CN.json" }
}
```

### 6.2 加载机制

```text
宿主启动/应用启用
 → GET /api/v1/admin/market/apps/{id}/frontend/manifest
 → 校验签名与哈希 → 生成 Blob URL 或 CDN 路径
 → 通过 import maps 将裸依赖映射到宿主单例：
     vue / vue-router / pinia / element-plus / @cs/ui / @cs/api-sdk
 → dynamic import(entryUrl) → 读导出 { setup(host) }
 → setup(host) 注册路由、菜单、插槽组件、装修物料
 → 卸载时移除路由、菜单、物料，释放 Blob URL
```

宿主单例（`window.__CS_HOST__`）：

```ts
export interface CsHost {
  version: string
  vue: typeof import('vue')
  router: import('vue-router').Router
  pinia: import('pinia').Pinia
  request: <T>(cfg: RequestConfig) => Promise<T>
  auth: { hasPerm(code: string): boolean; user: UserInfo | null }
  tenant: { id: string; code: string; settings: Record<string, any> }
  ui: { notify(type: string, msg: string): void; confirm(opts: any): Promise<boolean> }
  i18n: { t(key: string, args?: Record<string, any>): string }
  theme: { primary: string; mode: 'light' | 'dark' }
  storage: { get(key: string): any; set(key: string, value: any): void }  // 命名空间隔离
}
```

### 6.3 构建约定

```ts
// web/apps/plugin-template/vite.config.ts
export default defineConfig({
  build: {
    lib: { entry: 'src/index.ts', formats: ['es'], fileName: 'index' },
    rollupOptions: {
      external: ['vue', 'vue-router', 'pinia', 'element-plus', '@cs/ui', '@cs/api-sdk', '@cs/page-schema'],
      output: { assetFileNames: 'assets/[name][extname]' }
    }
  }
})
```

**安全约束**：前端模块运行在宿主页面内，属于**受信任代码**，因此上架审核必须包含代码审计；生产环境启用 CSP（`script-src` 允许 CDN 域名、禁止 `unsafe-eval`），模块哈希与签名校验不通过不加载。

---

## 7. 权限、计费与运营

### 7.1 授权模型

| 层级 | 内容 |
| --- | --- |
| 平台安装授权 | 应用可用的平台能力（Host API 权限）在安装时确认 |
| 租户启用授权 | 租户管理员确认应用申请的权限（展示权限说明），可逐项拒绝导致应用不可用 |
| 角色分配 | 应用声明的 `permissionsDef` 进入租户角色配置，由管理员勾选 |
| 运行时校验 | 路由 `permission`、Host API 权限、租户启用状态三重校验 |

### 7.2 计费

- `pricing.mode=free`：不产生账单。
- `subscription`：租户启用即创建应用订阅，按周期出账，可设试用期。
- `usage`：每次调用写入 `app_usage_log`，按套餐单价结算（与应用额度 `quota` 联动）。
- 平台抽成（v1.1）：`app.pricing.platformShare`，账单拆分给开发者。

### 7.3 审核与上架流程

| 来源 | 流程 |
| --- | --- |
| 官方来源（v1） | 官方团队开发 → 打包签名 → 上传 Registry → 官方内部审核（功能/权限/安全/UI/隐私）→ 发布到目录 → 各站点同步可见 |
| 私有来源（v1） | 站长上传 `.zip` / 导入 `.csapp` → 自动校验（manifest/签名/兼容/体积/危险 API 扫描）→ 站长确认 → 本地应用池可见 |
| 第三方开发者（v1.1） | 开发者中心注册 → 上传 → 自动扫描 + 官方人工审核 → 分成结算 → 站点可选择是否展示第三方应用 |

---

## 8. 版本兼容策略

| 版本 | 含义 |
| --- | --- |
| 宿主 `1.x` | 协议 v1：manifest `cs.ai/v1`、Host API v1 |
| 插件 `hostApi: "^1"` | 兼容宿主 1.x |
| 破坏性变更 | 宿主 2.0 引入协议 v2，同时支持 v1 一个 LTS 周期，插件需声明 `hostApi` 范围 |
| 应用版本 | SemVer；`1.2.3 → 1.2.4` 自动升级提示；`2.0.0` 需人工确认（可能含数据迁移） |

---

## 9. 官方示例应用（v1 交付）

| 应用 ID | 名称 | 演示的能力 |
| --- | --- | --- |
| `com.cs.app.knowledge-qa` | 知识问答 | 知识库读取、自定义页面、SSE 流式 |
| `com.cs.app.ai-image` | AI 绘画 | 生图任务、参考图与风格模板、作品集物料、按张计费 |
| `com.cs.app.ai-video` | 短视频生成 | 图生视频任务、进度轮询、视频播放物料、按秒计费 |
| `com.cs.app.ai-voice` | 语音工坊 | TTS/ASR、声音选择、音频播放物料、按字符/分钟计费 |
| `com.cs.app.form-collect` | 表单收集 | 插件表迁移、后台菜单、C 端提交接口 |
| `com.cs.app.article` | 内容资讯 | 装修列表物料、数据源绑定、事件发布 |

每个示例均包含：完整源码、manifest、迁移脚本、前端模块、单元测试、README（作为开发者模板）。

---

## 10. 风险与对策

| 风险 | 影响 | 对策 |
| --- | --- | --- |
| 插件子进程逃逸/滥用资源 | 宿主被拖垮 | 容器化部署 + cgroup 限制 + 重启上限 + 出网白名单 + 仅暴露受限 Host API |
| 前端模块 XSS | 后台被控 | 上架代码审计 + CSP + 禁止 `eval`/外链脚本 + 签名校验 + 高危 API 禁用 |
| 版本碎片化 | 兼容性灾难 | 协议版本化 + 兼容矩阵 + 安装时强校验 + CI 兼容测试矩阵 |
| 迁移失败 | 数据损坏 | 迁移前强制备份 + 事务内执行 + down 脚本要求 + 失败自动回滚 |
| 官方 Registry 不可用 | 站点无法同步新应用 | 本地缓存目录与包 + 离线包导入 + 失败重试与降级提示 |
| 站点授权泄漏/滥用 | 商业损失 | 授权码绑定实例与域名 + 在线校验 + 可吊销 + 安装统计 |
| 生成类应用成本失控 | 费用与额度风险 | 应用级额度、按张/秒/字符计量、预算告警、高成本能力默认关闭 |
| 第三方上架审核成本 | 生态质量 | v1 仅官方+白名单开发者，v1.1 开放并引入自动扫描与分成 |
