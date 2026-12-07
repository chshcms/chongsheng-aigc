# 01 · 总体架构与技术选型

## 1. 架构总览

### 1.1 逻辑架构

```mermaid
flowchart TB
    subgraph Client["接入层"]
        A1["总后台 Web<br/>Vue3 + Element Plus"]
        A2["租户后台 Web<br/>Vue3 + 装修器"]
        A3["用户端<br/>uni-app x: H5 / 小程序"]
        A4["开放 API / Webhook<br/>API Key + 签名"]
    end

    subgraph Gateway["网关层 (Go · 单进程内)"]
        G1["路由 / TLS 终结(Nginx)"]
        G2["租户解析中间件"]
        G3["认证鉴权 · RBAC"]
        G4["限流 · 幂等 · 审计"]
    end

    subgraph Core["业务模块层 (模块化单体)"]
        M1["iam 账号权限"]
        M2["tenant 租户与隔离路由"]
        M3["ai 网关 / 对话 / 生图 / 生视频 / 音频 / RAG / Agent"]
        M4["market 应用市场"]
        M5["page 装修与发布"]
        M6["billing 三层价格 / 套餐 / 用量"]
        M7["system 配置/文件/通知/任务"]
        M8["platform 平台运营"]
    end

    subgraph Runtime["扩展运行时"]
        R1["插件宿主 pluginhost<br/>go-plugin gRPC 子进程"]
        R2["内置应用<br/>编译期注册"]
    end

    subgraph Infra["基础设施 (适配器化)"]
        I1[("PostgreSQL<br/>pgvector")]
        I2[("MySQL 8<br/>兼容模式")]
        I3[("Redis 7<br/>缓存/队列/限流")]
        I4[("对象存储<br/>本地/MinIO/S3")]
        I5[("向量库<br/>Qdrant / Milvus 可选")]
        I6["模型 Provider<br/>对话/图像/视频/语音/音乐"]
        I7["可观测<br/>OTel/Prometheus/Loki"]
        I8["官方市场 Registry<br/>目录/签名/分发"]
    end

    A1 --> G1
    A2 --> G1
    A3 --> G1
    A4 --> G1
    G1 --> G2 --> G3 --> G4 --> Core
    Core --> Runtime
    Core --> Infra
    R1 --> I3
    R1 --> I4
    R1 --> I6
```

### 1.2 分层职责

| 层 | 职责 | 明确不做 |
| --- | --- | --- |
| 接入层 | 静态资源、反向代理、TLS、gzip/brotli、SSE 直通 | 不含业务逻辑 |
| 网关层（进程内中间件） | 租户解析、认证、权限、限流、幂等、审计、Trace 注入 | 不做服务发现 |
| 业务模块层 | 领域逻辑与用例编排，模块间只经由接口/事件通信 | 模块间禁止直接读对方的表 |
| 扩展运行时 | 插件生命周期与能力注入，隔离不可信代码 | 不向插件暴露原始 DB 连接 |
| 基础设施层 | DB/Redis/存储/向量库/模型/消息，全部适配器接口 | 业务不得依赖具体实现 |

---

## 2. 技术选型与理由

### 2.1 后端

| 关注点 | 选型 | 版本 | 理由与备注 |
| --- | --- | --- | --- |
| 语言 | Go | 1.24 | 单二进制部署、SSE 高并发、插件生态可用 |
| HTTP 框架 | Gin | 1.10 | 中间件模型简单，动态路由组便于插件挂载 |
| ORM | GORM | 2.31 | 支持 Callback / 多租户 Plugin / 多数据库方言 |
| RBAC | Casbin | v2 | 策略可存库，支持租户维度 adapter |
| 校验 | go-playground/validator | v10 | 请求 DTO 校验 |
| 配置 | Viper + env | - | 文件 + 环境变量 + 热加载 |
| 日志 | slog + zap handler | - | 结构化、TraceId 贯穿 |
| 认证 | golang-jwt v5 | - | access/refresh 双 Token |
| 缓存/队列 | go-redis v9 + Asynq | - | 限流、锁、异步任务、重试 |
| 插件宿主 | hashicorp/go-plugin | 1.6 | 子进程 + gRPC，跨平台可热插拔 |
| 官方市场 | 自建 Registry（Go 服务 + 对象存储 + CDN） | - | 应用目录、版本包、签名与授权，支持离线镜像 |
| 文档解析 | unipdf / excelize / goquery / docx | - | PDF/Word/Excel/HTML/Markdown |
| 媒体处理 | FFmpeg + bimg/disintegration | - | 转码、抽帧、封面、水印、尺寸与格式转换（可选依赖，缺失时降级） |
| OpenAPI | swaggo/swag | - | 生成 OpenAPI 3.1，前端 SDK 复用 |
| 观测 | OTel SDK + prometheus/client_golang | - | Trace/Metric/Log 三件套 |
| 测试 | testify + testcontainers-go + httptest | - | 集成测试跑真实 PG/Redis |

### 2.2 前端

| 关注点 | 选型 | 版本 | 理由 |
| --- | --- | --- | --- |
| 框架 | Vue | 3.5 | 组合式 API，生态成熟 |
| 语言 | TypeScript | 5.7 | 与 Schema 类型共享 |
| 构建 | Vite | 6.x | 后台构建、插件 ESM 产物 |
| 后台 UI | Element Plus | 2.9 | 中后台组件齐全，主题可控 |
| 状态 | Pinia | 3 | 轻量、TS 友好 |
| 路由 | Vue Router | 4.5 | 动态路由 + 权限守卫 |
| 样式 | UnoCSS | 0.65 | 原子化，减少 CSS 体积 |
| 图表 | ECharts | 5.6 | 用量、监控看板 |
| 拖拽 | 自研 DnD（HTML5 Pointer） | - | 避免重型依赖，树形嵌套可控 |
| 用户端 | uni-app x（uvue） | HBuilderX 4.x | 一套代码 H5 + 小程序 + App |
| 用户端 UI | `@cs/uni-ui` 自研物料库 | - | uvue 兼容子集，装修物料同源 |
| Monorepo | pnpm + Turborepo | pnpm 10 | 依赖提升可控、构建缓存 |

### 2.3 基础设施

| 组件 | 默认 | 可选 | 说明 |
| --- | --- | --- | --- |
| 关系库 | PostgreSQL 16 | MySQL 8 / SQLite | PG 默认启用 `pgvector`、`pg_trgm`、`zhparser`（中文分词可选） |
| 向量库 | pgvector | Qdrant 1.12 / Milvus 2.4 | 万级文档用 pgvector 足够，百万级切 Qdrant |
| 缓存 | Redis 7 | - | 单机/哨兵/集群 |
| 对象存储 | 本地磁盘 | MinIO / S3 / OSS | 统一 `storage.Storage` 接口 |
| 反向代理 | Nginx | Caddy / Traefik | SSE 需关闭缓冲 |
| 部署 | Docker Compose | Helm / K8s | Compose 面向体验与私有化 |

---

## 3. 部署拓扑

### 3.1 最小可用（docker compose）

```mermaid
flowchart LR
    U["浏览器 / 小程序"] --> N["nginx :443<br/>静态资源 + /api 反代"]
    N --> S["server :8080<br/>Go 单进程"]
    S --> PG[("postgres :5432")]
    S --> RD[("redis :6379")]
    S --> MO[("minio :9000")]
    N --> ST["admin 静态资源<br/>client H5 静态资源"]
```

| 服务 | 端口 | 说明 |
| --- | --- | --- |
| nginx | 80/443 | 静态托管 + `/api`、`/api/v1/ai` SSE 反代 |
| server | 8080 | API + 插件宿主 + 定时任务（`--role=all`） |
| postgres | 5432 | 主库，挂载 `initdb` 创建 pgvector 扩展 |
| redis | 6379 | 缓存、队列 |
| minio | 9000 | 对象存储，控制台 9001 |

### 3.2 生产（K8s，可选）

| 工作负载 | 副本 | 说明 |
| --- | --- | --- |
| server-api | N | 无状态，SSE 需保证长连接超时与优雅退出 |
| server-worker | M | 只跑 Asynq 消费者（`--role=worker`），文档解析、生成任务、媒体处理、账单汇总 |
| server-scheduler | 1 | 定时任务与租户库迁移，需 Leader 选举（Redis 锁） |
| plugin-runner | 按需 | 插件子进程，独立资源限制与网络策略 |
| postgres-ha | 主备 | Patroni 或云托管 |
| redis | 哨兵/集群 | - |
| 对象存储 | 云 OSS | - |

> **拆分策略**：模块化单体到 P8 完成前不拆服务。若单模块需要独立扩容（如 AI 网关），按模块暴露的 `Service` 接口拆分，不改变领域边界。

---

## 4. 关键请求链路

### 4.1 后台 API 请求

```
Browser
 → Nginx（静态/反代、request_id 注入）
 → Gin 中间件链：Recovery → TraceID → AccessLog → CORS → RateLimit
 → TenantResolver（JWT.tid / 域名 / X-Tenant-Code）
 → AuthN（JWT 校验、黑名单、会话状态）
 → AuthZ（Casbin：subject=role, object=api, action=method；菜单/按钮权限码）
 → DataScope（数据权限织入）
 → Module Handler → Service → Repository（GORM 多租户作用域）
 → Response envelope（统一 code/message/traceId）
```

### 4.2 AI 对话流式（SSE）

```
Client POST /api/v1/ai/chat/completions (Accept: text/event-stream)
 → 鉴权 + 配额预检（租户余额 / 套餐剩余 / 用户频控）
 → 场景路由（scene → 主模型 → 降级模型列表）
 → 上下文装配（系统提示词 / 历史 / RAG 召回 / 工具定义 / 用户记忆）
 → Provider 适配器发起上游流式请求
 → 逐 chunk 下发：reasoning.delta / message.delta / tool.call / citation
 → 结束后：usage 事件 → 用量落库 → 账本扣减 → 异步审计
 → done 事件并关闭
```

**容错**：上游首 token 超时 15s / 单次总超时 120s（可配）；连接失败自动切换下一个模型；客户端断连通过 `ctx.Done()` 及时中断上游，避免继续计费。

### 4.3 AIGC 生成任务（生图 / 生视频 / 音频）

```
Client POST /api/v1/ai/images/generations | /videos/generations | /audio/speech
 → 鉴权 + 额度预检（按张数 / 秒数 / 字符数）
 → 能力路由（capability=image|video|tts|asr|music → 租户路由 → 主/备 Provider）
 → 创建 ai_generation_task(status=queued) → 入 Asynq 队列（按能力分队列与并发上限）
 → 投递结果：{ taskId, statusUrl, estimatedCost }
 → Worker：调用 Provider（同步或提交后轮询）→ 进度回写（Redis + DB）
   → 成功：下载结果 → 媒体处理（转码/水印/封面/审核）→ 存对象存储 + ai_asset
   → 失败：按策略重试 → 仍失败标记 failed 并退款（额度回补）
 → 通知：轮询 GET /api/v1/ai/tasks/{id} / SSE 订阅 / Webhook 回调
 → 结算：按实际用量扣减，写 usage_log 与账本
```

**关键约束**

- 图像、视频、音频一律**异步任务**，接口不阻塞；对话类保持同步流式（SSE）。
- 任务可取消：已提交上游的尽力撤销，已产生费用按上游规则结算。
- 幂等：`X-Request-Id` 相同返回同一任务，避免重复扣费。
- 内容安全：提示词入队前文本审核；生成结果出库前图像/视频/音频审核，命中则 `blocked` 且不返回资产。
- 大文件：结果先落临时桶，处理完成后再转正式路径并生成 CDN 签名 URL。

### 4.4 文档入库（RAG 异步链路）

```
上传文件 → 存储落盘（返回 fileId）→ 创建 ai_document(status=pending)
 → 投递 Asynq 任务(tenant_id, doc_id)
 → worker: 解析 → 清洗 → 分块 → 批量 embedding（并发 + 重试）→ 写向量库
 → 回写 chunk 与状态（ready / failed + 错误原因）
 → 事件 knowledge.document.ready（可被插件订阅）
```

### 4.5 装修发布与用户端渲染

```
租户后台装修器 → 草稿（page.draft_schema，自动保存）
 → 预览（带一次性预览 token，渲染草稿）
 → 发布：校验 schema → 生成 page_version 快照 → 切换 current_version
 → 用户端 GET /api/v1/client/pages/{code}（携带 end= h5|mp、ETag）
 → 渲染器按 schema 递归渲染，物料从注册表解析（内置 + 插件物料）
```

### 4.6 应用安装与调用（官方市场来源）

```
来源：官方 Registry 同步 / 手动上传 / 离线包导入
 → 校验 manifest/签名/兼容性/路径安全
 → 安装：落盘版本目录 → 执行 up 迁移 → 注册权限/菜单/路由/前端模块
 → 租户启用（tenant_app）→ 插件进程按需拉起（go-plugin）
 → 请求 /api/v1/ext/{appId}/* → 宿主代理到插件 gRPC（带租户上下文与授权）
```

---

## 5. 模块划分与依赖关系

| 模块 | 关键职责 | 依赖 |
| --- | --- | --- |
| `core` | 容器、租户上下文、错误码、分页、事件总线、Hook、加密、ID 生成 | 无 |
| `infra` | db / redis / storage / vector / model client / mail / sms | core |
| `iam` | 平台用户、租户成员、C 端用户、角色、权限、部门、登录提供商 | core, tenant |
| `tenant` | 租户、域名、隔离模式管理、开户与迁移调度 | core, infra |
| `ai` | 内置厂商目录、Provider（对话/图像/视频/语音）、密钥实例、场景路由、生成任务引擎、媒体资产、会话、知识库、Agent、工作流、Prompt、用量 | core, infra, iam |
| `market` | 官方 Registry 同步、应用池、安装/升级/卸载、授权、租户启用 | core, infra, iam, tenant |
| `page` | 页面、物料、装修草稿、版本、模板 | core, infra |
| `billing` | 三层价格（成本/进件/零售）、报价、套餐、订阅、额度、双账本、账单、支付适配 | core, iam, tenant, ai |
| `system` | 文件、通知、字典、配置、任务、审计、监控 | core, infra |
| `platform` | 总后台聚合用例（租户运营、应用池、平台模型） | 上述所有（只读聚合为主） |
| `pluginhost` | 插件宿主、Host API、生命周期 | core, infra |

**模块通信规则**

1. 跨模块同步调用：通过对方模块导出的 `Service` 接口（依赖注入容器获取），不允许跨模块访问 Repository。
2. 跨模块异步通知：事件总线（进程内 + 可选 Redis Stream），事件命名 `domain.entity.action`。
3. 前后依赖必须由 `bootstrap` 显式声明注册顺序，循环依赖在启动期直接失败。

---

## 6. 多租户总体方案（摘要）

> 详细实现见 [02-backend.md](./02-backend.md#3-混合多租户实现)。

| 模式 | 适用 | 数据落点 | 隔离强度 |
| --- | --- | --- | --- |
| `shared`（默认） | 中小租户、SaaS 标准版 | 共享库共享表 + `tenant_id` | 逻辑隔离（强制拦截） |
| `schema` | 中大客户 | 同库独立 Schema | 结构隔离（连接级 search_path） |
| `database` | 大客户 / 强合规 | 独立数据库实例 | 物理隔离 |

- 租户可在开通时选择，平台侧支持**迁移升级**（shared → schema → database）。
- 所有模式统一保留 `tenant_id` 列，便于平台侧跨租户统计与未来合并。
- 平台级表统一前缀 `platform_`，不参与租户过滤，仅平台上下文可访问。

---

## 7. 非功能性目标

| 维度 | 目标 | 校验方式 |
| --- | --- | --- |
| 接口性能 | 非 AI 接口 P95 < 300ms（单节点 4C8G，1k 并发读） | k6 压测基线 |
| 流式对话 | 首 token < 2s（上游正常时），断连 1s 内释放上游连接 | 集成测试 + 监控 |
| 生成任务 | 任务 1s 内入库并返回 ID；进度可查；失败自动重试与额度回补；图片 P95 < 60s、视频完成率 > 98%（依赖上游） | 任务面板 + 监控 |
| 装修页面 | Schema ≤ 100KB，H5 首屏 TTI < 2s（4G） | Lighthouse |
| 小程序 | 首包 ≤ 2MB，分包后单包 ≤ 2MB，渲染帧率 ≥ 45fps | 微信开发者工具 |
| 可用性 | 单节点故障不丢数据，无状态服务可水平扩展 | 部署演练 |
| 安全 | 租户越权 0 容忍；密钥不落明文；插件包签名校验；OWASP Top10 自查 | 渗透测试 + 安全评审 |
| 可观测 | 每个请求/Agent 运行可查 Trace；错误率、延迟、Token 成本看板 | Grafana |
| 可维护 | 核心模块单测覆盖 ≥ 70%，关键链路集成测试 | CI 门禁 |

---

## 8. 环境与配置

| 环境 | 用途 | 数据库 | 说明 |
| --- | --- | --- | --- |
| `dev` | 本地开发 | SQLite 或 Docker PG | `make dev` 一键起依赖 |
| `test` | CI 集成测试 | testcontainers | 每次流水线独立实例 |
| `staging` | 演示/验收 | PG + Redis + MinIO | 每日清理数据 |
| `prod` | 生产/私有化 | PG 主备 | 配置与密钥走环境变量/Secret |

**配置分层**：`config/default.yaml`（默认值）→ `config/{env}.yaml`（环境覆盖）→ 环境变量（最高优先级，密钥仅走环境变量）。关键配置项：`db.dsn`、`redis.addr`、`jwt.secret`、`crypto.master_key`、`storage.driver`、`vector.driver`、`plugin.enabled`、`tenant.default_mode`、`market.official_url`、`market.site_license`、`media.ffmpeg_path`、`media.max_concurrency`、`ai.default_markup_rate`、`ai.price_cache_ttl`、`ai.catalog_cache_ttl`。

---

## 9. 关键取舍说明

| 取舍 | 选择 | 不选的理由 | 代价 |
| --- | --- | --- | --- |
| 单体 vs 微服务 | 模块化单体 | 开源项目首要目标是部署简单、二次开发门槛低 | 单模块无法独立扩容，后期需拆分 |
| Go 原生 plugin vs go-plugin | go-plugin 子进程 | 原生 `.so` 跨平台差、版本强绑定、崩溃拖垮主进程 | 多一层 gRPC 调用与进程管理 |
| 前端 Module Federation vs 原生 ESM | 原生 ESM + 宿主单例 | MF 与 Vite 兼容性一般，配置复杂 | 需自行实现共享依赖与加载器 |
| uni-app x vs uni-app(Vue2/3) | uni-app x | 明确性能与类型诉求、官方演进方向 | 生态组件少，需自研 uvue 兼容物料 |
| 全文检索 vs 纯向量 | 混合检索 + RRF | 纯向量对专有名词、编号召回差 | 实现与调参成本上升 |
| 同步返回 vs 异步任务 | 对话用 SSE，图像/视频/音频统一异步任务 | 媒体生成耗时长，同步接口易超时且无法重试/取消 | 客户端需适配任务轮询与进度展示 |
