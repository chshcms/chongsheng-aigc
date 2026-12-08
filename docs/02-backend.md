# 02 · 后端设计（Go）

## 1. 工程结构

```text
server/                                  # Go module: github.com/chongsheng-aigc/server
├── cmd/
│   ├── server/main.go                   # API + 插件宿主 + 任务（--role=all|api|worker|scheduler）
│   └── csctl/main.go                    # 运维 CLI：迁移/初始化/租户开户/插件打包校验
├── internal/
│   ├── bootstrap/                       # 容器装配、模块注册表、启动顺序
│   ├── config/                          # 配置结构体与加载
│   ├── core/                            # 租户上下文、错误码、分页、事件总线、Hook、加密、ID
│   ├── infra/
│   │   ├── database/                    # gorm 多方言、连接池、租户路由、迁移执行器
│   │   ├── cache/                       # redis 封装（命名空间前缀）
│   │   ├── queue/                       # asynq 客户端与服务端
│   │   ├── storage/                     # local / minio / s3
│   │   ├── vector/                      # pgvector / qdrant / milvus
│   │   ├── llm/                         # provider 适配器与统一网关
│   │   ├── mail/ sms/ captcha/          # 通知与验证码
│   │   └── obs/                         # otel、metrics、logger
│   ├── middleware/                      # trace、租户、鉴权、限流、审计、幂等
│   ├── module/
│   │   ├── iam/                         # 账号、成员、C 端用户、角色、权限、部门、登录
│   │   ├── tenant/                      # 租户、域名、隔离模式、开户、迁移
│   │   ├── ai/
│   │   │   ├── provider/                # 对话/图像/视频/语音/音乐适配器
│   │   │   ├── gateway/                 # 能力路由、配额、限流、计费钩子
│   │   │   ├── task/                    # 生成任务引擎（队列/进度/回调/退款）
│   │   │   ├── asset/                   # 媒体资产、转码、水印、CDN
│   │   │   ├── moderation/              # 文本/图像/视频/音频内容安全
│   │   │   ├── chat/                    # 会话、消息、SSE
│   │   │   ├── knowledge/               # 知识库、文档、分块、检索
│   │   │   ├── agent/                   # Agent、工具、MCP
│   │   │   ├── workflow/                # DAG 引擎
│   │   │   ├── prompt/                  # 模板与版本
│   │   │   └── usage/                   # 用量与成本
│   │   ├── market/                      # 应用池、安装、授权、租户启用
│   │   ├── page/                        # 页面、物料、草稿、版本、模板
│   │   ├── billing/                     # 三层价格、报价、套餐、订阅、额度、账本、账单、支付
│   │   ├── system/                      # 文件、通知、字典、配置、任务、审计
│   │   └── platform/                    # 总后台聚合用例与运维视图
│   ├── pluginhost/                      # go-plugin 宿主、Host API 实现、路由代理
│  └── pkg/                              # 无业务语义的通用包（expr、jsonschema、zipx…）
├── api/                                 # OpenAPI 产物、gRPC proto（插件协议）
├── migrations/                          # 平台库与租户库迁移脚本（按模块分目录）
└── config/                              # default.yaml / dev.yaml / prod.yaml
```

**代码分层（每个模块内部）**

```
handler（HTTP DTO 校验）→ service（用例/事务边界）→ repository（数据访问）→ model（实体）
                      ↘ provider（外部能力接口，如 LLM、存储）
```

- Handler 不写业务；Service 不接触 `gin.Context`；Repository 不返回 DTO。
- 事务边界在 Service，跨模块调用不共享事务（必要时用 Outbox 事件保证最终一致）。

---

## 2. 模块机制与启动流程

### 2.1 模块契约

```go
// internal/core/module.go
type Module interface {
    Name() string
    // 迁移：仅由迁移执行器调用，按顺序执行，幂等
    Migrate(ctx context.Context, db *gorm.DB) error
    // 路由：按受众注册到 platform / admin / client / open 四组
    RegisterRoutes(r *RouteRegistrar)
    // 权限码、菜单、事件订阅、Hook（供市场与装修扩展）
    Permissions() []Permission
    Menus() []Menu
    Events() []EventSubscription
    Start(ctx context.Context) error
    Stop(ctx context.Context) error
}
```

### 2.2 启动顺序

```
1. 加载配置 → 2. 初始化日志/OTel → 3. 连接 DB/Redis/存储/向量库
4. 构建容器（依赖注入）→ 5. 按声明顺序注册模块（路由/权限/事件）
6. 执行/校验迁移版本（--auto-migrate）→ 7. 启动插件宿主（扫描已启用应用）
8. 启动 Asynq worker/scheduler（按 role）→ 9. 启动 HTTP server（优雅停机 30s）
```

启动期强校验：模块依赖环、重复路由、重复权限码、迁移版本缺口 → **直接失败退出**，避免带病运行。

---

## 3. 混合多租户实现

### 3.1 租户解析链

```go
// 优先级从高到低，任意一步解析出租户即停止；后续步骤若冲突则拒绝
1. JWT claim.tid（已登录用户所属租户）
2. Header X-Tenant-Code（仅限内网服务/开放 API 白名单调用）
3. Host 域名 → tenant_domain 表（支持二级域名与自定义域名，C 端主用）
4. 默认租户（单租户私有化部署配置 tenant.default_code）
```

- 冲突处理：JWT 的 `tid` 与域名租户不一致 → `403 TENANT_MISMATCH` 并写审计。
- 租户状态校验（停用/过期/欠费）在中间件统一拦截，白名单接口除外。
- 解析结果写入 `context`：`tenancy.WithContext(ctx, &TenantContext{ID, Code, Mode, DBKey})`。
- **平台上下文**：总后台请求走 `platform.WithContext`，`tenancy.Skip` 为 true，仅允许 `platform_*` 与只读跨租户聚合。

### 3.2 数据隔离三模式

| 模式 | 连接策略 | 强制隔离手段 | 备注 |
| --- | --- | --- | --- |
| `shared` | 单连接池 | GORM 全局 Callback 自动注入 `tenant_id` | 默认；未实现 `TenantScoped` 的模型访问直接 panic（防漏） |
| `schema` | 单库多 Schema | 取连接后 `SET search_path = t_{code}, public` | PG 专属；表结构与平台库一致 |
| `database` | 每租户独立 DSN | 独立连接池（懒加载 + LRU 上限） | MySQL/PG 均可；DSN 加密存储 |

### 3.3 强制拦截（shared 模式）

```go
// internal/infra/database/tenancy.go
type TenantScoped interface {
    TenantField() string
}
type TenantBase struct {
    TenantID string `gorm:"column:tenant_id;size:32;not null;index" json:"tenantId"`
}
func (TenantBase) TenantField() string { return "tenant_id" }

func injectTenant(db *gorm.DB) {
    if db.Statement.Schema == nil { return }
    if !tenancy.IsScoped(db.Statement.Model) { return }     // 平台表/系统表豁免
    if tenancy.Skip(db.Statement.Context) { return }        // 平台上下文
    tc := tenancy.FromContext(db.Statement.Context)
    if tc == nil || tc.ID == "" { db.AddError(core.ErrTenantRequired); return }
    if tc.Mode != tenancy.ModeShared { return }              // schema/database 由连接隔离
    if _, ok := db.Statement.Clauses["WHERE"]; ok { /* 合并条件 */ }
    db.Where("tenant_id = ?", tc.ID)
}
```

拦截要点：

1. **查询/更新/删除** 自动补 `tenant_id`；**创建** 自动填 `tenant_id`（模型未填时）。
2. 原始 SQL（`Raw`）必须走 `database.Scoped(ctx).Raw(...)` 包装，否则 CI 静态检查报错。
3. `tenant_id` 不可更新：在 BeforeUpdate 中拒绝字段变更。
4. 唯一索引统一按 `(tenant_id, xxx)` 设计，避免跨租户冲突。

### 3.4 租户生命周期

```mermaid
stateDiagram-v2
    [*] --> provisioning: 开户(平台/自助)
    provisioning --> active: 建库/建Schema + 迁移 + 初始化数据
    provisioning --> failed: 失败(可重试)
    active --> suspended: 欠费/违规/手动停用
    suspended --> active: 恢复
    active --> archived: 到期归档
    archived --> [*]: 保留期后清理
```

- **开户**：写 `tenant`（状态 `provisioning`）→ 投递异步任务 → 建库/Schema → 执行全量迁移 → 初始化角色/菜单/默认配置 → 建管理员 → `active`。
- **迁移管理**：`schema_migration` 记录模块版本；`csctl migrate --tenant=xxx|--all` 支持分批执行与回滚标记。
- **模式升级**：`shared → schema/database` 走「建目标 → 全量同步 → 校验行数/校验和 → 切流 → 保留源数据 N 天」流程，由运维 CLI 执行。

### 3.5 缓存 / 队列 / 文件 / 日志的租户隔离

| 资源 | 隔离方式 |
| --- | --- |
| Redis Key | 统一前缀 `t:{tenantCode}:{module}:{biz}:...`，由 `cache.Namespaced(ctx)` 自动加前缀 |
| 队列任务 | Payload 必带 `tenantId`；worker 执行前恢复租户上下文 |
| 对象存储 | 路径 `tenants/{tenantId}/{module}/{yyyyMM}/{fileId}.{ext}`；CDN 私有桶 + 签名 URL |
| 日志 | 结构化字段 `tenant_id`，便于 Loki 过滤 |
| 限流 | 维度 `tenant + api` 优先于 IP 维度 |

### 3.6 租户配额

| 配额项 | 存储 | 执行点 |
| --- | --- | --- |
| 成员数 / 角色数 | `tenant.quota_json` | 创建成员前校验 |
| 存储空间 | `storage_usage` 累加 | 上传前预检 |
| AI 额度（Token / 张 / 秒 / 字符） | `ai_quota` + 账本 | 网关预检 + 事后扣减 |
| 应用安装数 | 套餐定义 | 启用应用前校验 |
| 页面数 / 版本数 | 套餐定义 | 保存/发布前校验 |

---

## 4. IAM（身份与权限）

### 4.1 三层身份模型

| 身份 | 存储位置 | 用途 | 登录入口 |
| --- | --- | --- | --- |
| `platform_user` | 平台库 | 总后台管理员 | `/platform` |
| `account` | 平台库 | 全局账号（手机号/邮箱/密码/第三方绑定），跨租户复用 | 全端 |
| `tenant_member` | 租户数据域 | 租户成员、角色、部门、数据权限 | `/admin` |
| `end_user` | 租户数据域 | C 端用户（默认租户内独立） | H5/小程序 |

设计理由：认证凭据集中（便于跨租户与统一风控），业务资料隔离在租户域（便于独立库/交付）。

> `end_user` 可选配置「与 account 打通」（`tenant.client_account_link=true`），用于企业内多租户统一身份；默认关闭。

### 4.2 登录方式（Provider 化）

| 方式 | 说明 |
| --- | --- |
| 账号密码 | Argon2id 哈希，失败 5 次锁定 15 分钟（可配） |
| 手机号验证码 | 短信通道可插拔，验证码存 Redis + 图形/滑块验证 |
| 邮箱验证码 / 链接 | SMTP 可插拔 |
| 微信小程序 | `code2session`，unionid 绑定 |
| 微信公众号 | OAuth2 网页授权 |
| 企业 SSO | OIDC / OAuth2 / LDAP（v1 预留接口，默认不启用） |
| MFA | TOTP 二次验证（租户可强制） |

统一接口：

```go
type LoginProvider interface {
    Name() string
    Authenticate(ctx context.Context, req AuthRequest) (*Identity, error)
}
```

### 4.3 Token 设计

| 项 | 值 | 说明 |
| --- | --- | --- |
| access_token | JWT，2h | 载荷：`sub(accountId)` `uid(主体Id)` `tid` `aud(platform/admin/client)` `roles` `sid` |
| refresh_token | 随机串，14d | 存 Redis（哈希）支持轮换与撤销，每次刷新旧 token 失效 |
| 撤销 | `sid` 黑名单 + 版本号 | 改密/踢下线/停用立即失效 |
| 多端策略 | 租户可配：允许并发 / 单端在线 | 单端在线时新登录踢旧会话 |

### 4.4 RBAC 与数据权限

- 权限码规范：`{module}:{resource}:{action}`，如 `ai:knowledge:create`、`market:app:install`。
- 角色：平台内置角色（超管/运营/审核/只读）+ 租户内置角色（管理员/运营/客服/只读）+ 自定义角色。
- 菜单与按钮：由后端返回权限过滤后的菜单树；前端 `v-perm="'ai:knowledge:create'"` 控制按钮。
- 数据权限范围：`ALL | DEPT | DEPT_AND_CHILD | SELF | CUSTOM`，在 Repository 查询前织入条件（如 `created_by IN (...)`）。
- 校验顺序：路由级（Casbin）→ 资源级（归属校验：资源必须属于当前租户）→ 字段级（脱敏）。

### 4.5 审计

记录：操作人、租户、模块、动作、对象、请求摘要、IP、UA、结果、耗时、TraceId。敏感操作（登录、授权、密钥、安装、删除租户）强制审计，保留期可配（默认 180 天）。

---

## 5. 全模态 AI 网关

### 5.1 能力模型与 Provider 适配器

**能力（Capability）**：`chat` `image` `video` `tts` `asr` `music` `embedding` `rerank` `moderation`。模型、路由、额度、计费、任务队列全部按 capability 组织，新增能力类型不改动上层业务。

```go
type Provider interface {
    Name() string
    Capabilities() []Capability
}

type ChatProvider interface {
    Chat(ctx context.Context, req ChatRequest) (<-chan ChatChunk, error)
}

type ImageProvider interface {
    Generate(ctx context.Context, req ImageRequest) (*ImageJob, error) // 同步返回或返回 jobId
    Poll(ctx context.Context, jobID string) (*ImageJob, error)         // 异步厂商实现
}

type VideoProvider interface {
    Submit(ctx context.Context, req VideoRequest) (jobID string, err error)
    Poll(ctx context.Context, jobID string) (*VideoJob, error)
    Cancel(ctx context.Context, jobID string) error
}

type SpeechProvider interface {
    Synthesize(ctx context.Context, req SpeechRequest) (*AudioResult, error)    // TTS
    Transcribe(ctx context.Context, req TranscribeRequest) (*Transcript, error) // ASR
}

type MusicProvider interface {
    Compose(ctx context.Context, req MusicRequest) (*MusicJob, error)
}

type EmbeddingProvider interface {
    Embed(ctx context.Context, req EmbedRequest) (EmbedResponse, error)
}
type RerankProvider interface {
    Rerank(ctx context.Context, req RerankRequest) (RerankResponse, error)
}
type ModerationProvider interface {
    Moderate(ctx context.Context, req ModerateRequest) (*ModerationResult, error)
}

type ChatChunk struct {
    Delta        string      // 正文增量
    Reasoning    string      // 推理增量（DeepSeek-R1 等）
    ToolCalls    []ToolCall  // 函数调用增量
    Usage        *Usage      // 通常仅在最后一个 chunk
    FinishReason string
}
```

实现清单（同一 Provider 可实现多种能力）：

| 能力 | 默认实现 | 可选实现 |
| --- | --- | --- |
| `chat` | OpenAI 兼容（OpenAI / Azure / DeepSeek / 月之暗面 / 智谱 / OneAPI / vLLM / Ollama） | Anthropic、Gemini、通义、火山方舟、文心、混元、MiniMax、阶跃、商汤、天工、盘古、讯飞、Mistral、xAI、Bedrock |
| `image` | OpenAI Images（gpt-image / DALL·E） | 通义万相、火山 Seedream、智谱 CogView、文心一格、混元图像、可灵可图、MiniMax Image、阶跃 Step-1X、商汤秒画、Gemini Imagen、Azure、Bedrock Nova Canvas、Stable Diffusion / ComfyUI / Flux |
| `video` | 可灵（Kling） | 火山 Seedance、通义万相、智谱 CogVideoX、混元视频、MiniMax 海螺、阶跃 Step-Video、商汤如影、OpenAI Sora、Gemini Veo、Bedrock Nova Reel、Runway、Luma、Pika |
| `tts` | OpenAI TTS / 火山引擎语音 / 阿里云语音 | CosyVoice、腾讯云、讯飞智作、MiniMax Speech、ElevenLabs、Azure Speech、Gemini TTS |
| `asr` | Whisper（OpenAI 兼容 / faster-whisper） | 火山引擎、阿里 Paraformer、腾讯云、讯飞、Gemini |
| `music` | Suno 兼容接口 | 火山 Seed-Music、MiniMax Music、天工音乐、Gemini Lyria、本地模型（按需） |
| `embedding` | OpenAI 兼容 / BGE（本地） | 通义、火山、智谱、百度、阶跃、Gemini、Bedrock Titan、Voyage、硅基流动 |
| `rerank` | BGE-Reranker（本地 HTTP） | 通义 GTE、智谱、百度 BGE、Gemini Vertex Ranking、Cohere、Jina |
| `moderation` | 内置规则 + 厂商审核（OpenAI Moderation、阿里云内容安全） | 腾讯天御、火山内容安全、百度审核、Gemini Safety、Bedrock Guardrails、Mistral、自建审核服务 |

> 禁止在业务代码直接调用厂商 SDK，必须经 `llm.Gateway`（含路由、任务、计量、审核）。厂商能力持续迭代，标「部分」的以实际开通与适配器实现为准，详见 5.6 目录。

### 5.2 能力路由与并发控制

```text
路由键 = (capability, scene, tenant)
scene 示例：
  chat.default / chat.fast / chat.vision / title.generate / intent.classify
  image.text2img / image.img2img / image.inpaint / image.upscale
  video.text2video / video.img2video / video.extend
  tts.default / asr.default / music.default / embedding.default / rerank.default
  → 租户级路由覆盖平台默认 → 候选模型（权重 / 优先级）
  → 过滤不可用（禁用、密钥缺失、额度耗尽、熔断中、能力不符）
  → 选择 → 失败重试（同模型 N 次）→ 降级（下一模型）
```

- 熔断：基于错误率与 P99 延迟（进程内滑动窗口 + Redis 汇总），熔断 30s 后半开，按 `provider + capability` 粒度。
- 限流：`租户 QPS`、`用户 QPS`、`模型并发`、`能力并发`（如视频 2 并发/租户）四层。
- 队列隔离：`gen:image` / `gen:video` / `gen:audio` 分队列与独立并发，避免视频任务挤占图片与对话。
- 价格：模型只描述计量单位与规格档，实际金额由三层价目表决定（成本价 / 租户进件价 / 租户零售价，见 9.1），支持阶梯价与缓存命中价。

### 5.3 生成任务引擎

图像、视频、音频统一走任务引擎，接口只返回任务 ID，客户端轮询或订阅进度。

**任务状态机**

```text
queued → running → processing → succeeded
                  ↘ failed（可重试）
                  ↘ canceled
                  ↘ blocked（内容安全拦截）
```

**关键实现**

| 项 | 说明 |
| --- | --- |
| 任务表 | `ai_generation_task`：capability、provider、model、params_json、status、progress、upstream_job_id、result_json、error、cost |
| 队列 | `gen:image` / `gen:video` / `gen:audio`，按 Provider 并发配置；套餐等级可影响队列优先级 |
| 上游模式 | `sync`（一次调用返回）/ `submit+poll`（退避轮询 2s→10s）/ `webhook`（回调需验签） |
| 重试 | 仅瞬时错误（超时 / 5xx / 上游限流）重试 3 次；参数错误不重试；额度不足不入队 |
| 取消 | 客户端取消 → `canceling` → 尽力调用上游取消 → 已产生费用按上游规则结算 |
| 进度 | Redis `t:{tenant}:task:{id}:progress` + DB 双写；可选 SSE `/api/v1/ai/tasks/{id}/stream` |
| 陈旧任务 | 定时扫描超时任务（图片 10min、视频 30min、音频 10min）标记 failed 并退款 |
| 结果处理 | 下载 → 类型与大小校验 → FFmpeg 转码/抽帧/封面 → 水印 → 审核 → 上传对象存储 → 写 `ai_asset` → 签名 URL |
| 幂等 | `(tenant_id, request_id)` 唯一，重复请求返回同一任务，避免重复扣费 |
| 退款 | 失败 / 被拦截任务按预扣金额全额回补，账本留痕，可对账 |

### 5.4 SSE 流式协议

```
event: message.start
data: {"conversationId":"c_01","messageId":"m_01","model":"gpt-4o-mini"}

event: reasoning.delta
data: {"delta":"先分析..."}

event: message.delta
data: {"delta":"你好，"}

event: citation
data: [{"docId":"d_1","title":"产品手册","chunkId":"ch_9","score":0.83}]

event: tool.call
data: {"id":"call_1","name":"get_weather","arguments":"{\"city\":\"杭州\"}"}

event: usage
data: {"promptTokens":1024,"completionTokens":256,"cachedTokens":0,"cost":0.00128}

event: done
data: {"finishReason":"stop","messageId":"m_01"}

event: error
data: {"code":30001,"message":"模型暂不可用，请稍后重试"}
```

约定：`Content-Type: text/event-stream`；每 15s 发送 `: ping` 心跳；客户端断开立即取消上游；`message.delta` 与 `reasoning.delta` 严格分通道，避免思考内容混入正文。

### 5.5 会话与消息

- 会话 `ai_conversation`：归属（租户 + 应用/Agent + C 端用户/成员）、标题（首轮自动摘要）、模型、参数、置顶/归档。
- 消息 `ai_message`：角色、内容（Markdown）、推理内容、工具调用、引用、Token、成本、延迟、状态。
- 上下文窗口策略：保留最近 N 轮 + 更早内容摘要（异步生成），超限时按「系统提示词 > 最近轮次 > RAG > 历史摘要」优先级裁剪。
- 附件：图片走多模态；文档走知识库入库；单条消息附件上限可配。

### 5.6 内置厂商能力目录与租户接入模式

**目录与实例分离**：`ai_provider_catalog` 是随版本发布的只读厂商目录（内置适配器、默认端点、能力矩阵、计量单位、是否支持 BYOK）；`ai_provider` 是实际密钥实例（平台级 `tenant_id=0` 或租户级）。后台选型、应用开发、路由解析都先读目录，再按租户模式取实例。

**内置厂商目录（v1）**

> 说明：即梦（Jimeng）是火山方舟 Seedream / Seedance 的消费端产品，**不单独建适配器**，统一归入「字节火山方舟」；可灵包含可图（Kolors）图像生成。标注「部分」表示仅特定模型/区域开放或需单独开通，最终以适配器契约测试为准。

**国内厂商**

| 厂商（provider_key） | 适配器 | 能力 | 典型模型 / 说明 |
| --- | --- | --- | --- |
| 阿里通义（`dashscope`） | `dashscope` / `openai-compat` | chat、image、video、tts（含声音复刻）、asr、embedding、rerank、moderation | 百炼：Qwen、万相、CosyVoice、Paraformer、GTE |
| 字节火山方舟（`volcengine`） | `volcengine` | chat、image、video、tts（含声音复刻）、asr、music、embedding、rerank、moderation | 豆包、Seedream、Seedance（即梦同源）、Seed-Music、豆包语音 |
| 可灵 Kling（`kling`） | `kling` | image、video | 可图 Kolors 图像；可灵视频支持首尾帧、对口型与运镜 |
| 智谱 GLM（`zhipu`） | `zhipu` / `openai-compat` | chat、image、video、tts（部分）、asr（部分）、embedding、rerank、moderation | GLM、CogView、CogVideoX、GLM-Realtime |
| 百度文心（`qianfan`） | `qianfan` | chat、image、tts、asr、embedding、rerank、moderation、video（部分） | 千帆：ERNIE、文心一格、百度语音、BGE |
| 腾讯混元（`hunyuan`） | `hunyuan` / `tencent-cloud` | chat、image、video、tts、asr、moderation | 混元文本/图像/视频 + 腾讯云语音、天御审核 |
| 阶跃星辰（`stepfun`） | `stepfun` / `openai-compat` | chat、image、video、tts、asr、embedding | Step、Step-1X、Step-Video、Step-Audio |
| 商汤日日新（`sensenova`） | `sensenova` | chat、image、video、embedding、moderation | 日日新、秒画、如影数字人视频 |
| 昆仑万维天工（`tiangong`） | `openai-compat` | chat、image（部分）、video（部分）、music、tts | 天工大模型、天工音乐 |
| 华为盘古（`pangu`） | `pangu` | chat、image、embedding、rerank、moderation、video（部分） | 华为云 ModelArts Studio |
| 月之暗面 Kimi（`moonshot`） | `openai-compat` | chat（长上下文、视觉理解）、reasoning | 不含生成类与 embedding |
| DeepSeek（`deepseek`） | `openai-compat` | chat、reasoning | 不含生成类与 embedding |
| MiniMax（`minimax`） | `minimax` | chat、image、video、tts（含声音复刻）、music | 海螺视频、Image-01、Speech、Music |
| 讯飞星火（`xfyun`） | `xfyun` | chat、tts（含声音复刻）、asr、image（部分）、embedding、moderation | 星火大模型 + 讯飞智作 |

**国际厂商**

| 厂商（provider_key） | 适配器 | 能力 | 典型模型 / 说明 |
| --- | --- | --- | --- |
| OpenAI（`openai`） | `openai` | chat、image、video、tts、asr、embedding、moderation | GPT Image、Sora、Whisper；无 rerank |
| Anthropic（`anthropic`） | `anthropic` | chat（含视觉理解） | 仅对话，无生成类/向量 |
| Google Gemini / Vertex（`gemini`） | `gemini` / `vertex` | chat、image、video、tts、asr、music、embedding、rerank、moderation | Gemini、Imagen、Veo、Lyria、Vertex Ranking |
| Azure OpenAI（`azure-openai`） | `azure-openai` | 同 OpenAI | 区域合规、私有网络 |
| AWS Bedrock（`bedrock`） | `bedrock` | chat、image、video、embedding、moderation | Claude/Llama/Nova、Titan、Guardrails |
| xAI Grok（`grok`） | `openai-compat` | chat、reasoning、image（部分） | Grok、Aurora |
| Mistral（`mistral`） | `openai-compat` | chat、embedding、moderation | 无图像/视频生成 |

**聚合与自建**

| 厂商（provider_key） | 适配器 | 能力 | 典型模型 / 说明 |
| --- | --- | --- | --- |
| OpenRouter（`openrouter`） | `openai-compat` | chat、image（按上游模型） | 聚合路由；默认仅 BYOK 或平台可选启用 |
| 硅基流动（`siliconflow`） | `openai-compat` | chat、image、video、tts、asr、embedding、rerank | 聚合开源模型，适合低成本对话与向量 |
| 自建（`custom`） | `openai-compat` / `custom` | 按部署：chat、image、embedding、rerank、tts、asr | vLLM / Ollama / ComfyUI / faster-whisper，仅 BYOK |

> 目录只含「适配器 + 元数据」，不预置任何密钥。新增厂商 = 实现对应能力接口 + 写一条目录定义，不改上层业务；厂商启停与模型上下架由平台后台控制。能力矩阵随版本更新，新增模型/能力只需补目录条目与契约用例。

**能力清单接口**（后台选型与插件开发共用）

```text
GET /api/v1/ai/catalog?capability=image&tenantScoped=true
→ capability → providers[] → models[]
  每项含：providerKey、modelKey、能力、规格档（尺寸/时长/音色）、计量单位、
         参数约束（JSON Schema）、可用状态（平台启用/租户可用/额度/熔断）、
         价格摘要（进件价、零售价，BYOK 只返回零售价）
```

同一接口对总后台返回全量成本价，对租户返回其进件价，对插件与 C 端只返回可用性与零售价，避免价格泄露。

**租户接入模式**

| 模式 | 密钥归属 | 模型费用 | 平台侧结算 | 适用场景 |
| --- | --- | --- | --- | --- |
| `platform` | 平台统一采购 | 平台承担，按进件价向租户结算 | 成本价 + 进件价双记 | 开箱即用、无自有厂商账号 |
| `byok` | 租户自有（AES-256-GCM 加密） | 租户直接向厂商结算 | 仅 SaaS 订阅 / 服务费 / 存储 | 已有厂商账号、要求成本透明 |

**不可变约束**

1. 开户时 `aiMode` 必填（`platform` / `byok`），写入 `tenant.ai_mode`，创建后**不可修改**。
2. 校验三层：Service 层拒绝更新 → DB 触发器兜底 → 接口返回 `30007 AI_MODE_READONLY`；后台页面隐藏切换入口，仅展示当前模式。
3. v1 不提供在线切换；确需变更走平台运维「新建租户 + 数据迁移」，并写审计（v1.1 再评估在线迁移）。
4. 密钥解析严格按模式：`platform` 只读平台实例，`byok` 只读本租户实例；不做跨租户或跨模式回退，避免误用他人密钥与误计费。
5. `byok` 可配置的厂商限于目录中 `byok=true` 的适配器；目录外厂商通过「自定义 OpenAI 兼容端点」接入。
6. 平台停用某厂商时，`platform` 租户该能力自动降级或不可用；`byok` 租户不受影响（适配器整体下线需提前公告）。
7. 内容审核默认两种模式都走平台 `moderation`；`byok` 租户可关闭平台审核，但需在配置页确认合规责任并留审计。

**应用开发视角**：应用只声明能力与场景（如 `capability=image, scene=poster`），由宿主按租户模式选实例、计量与结算，插件不接触密钥；需要展示或预估价格时调用 Host API `AIQuote`。

### 5.7 AI 合规水印

生成结果落盘前统一经过合规水印处理，依据《人工智能生成合成内容标识办法》与 **GB 45438-2025**《网络安全技术 人工智能生成合成内容标识方法》，同时提供显式标识与隐式标识。

**显式标识（可见）**

| 媒体 | 处理方式 |
| --- | --- |
| 图片 | 右下角绘制半透明文字水印，字号不小于画面短边的 5%，纯 Go 绘制 |
| 视频 | 全程在右下角叠加文字水印（非仅前 5 秒），ffmpeg `drawtext` 渲染 |
| 音频 | 结尾混入 880Hz 短提示音作为音频节奏标识，保持原始时长；读不到时长时退化为结尾拼接 |

**隐式标识（元数据）**

字段遵循国标：`Label`、`ContentProducer`、`ProduceID`、`ReservedCode1`、`ContentPropagator`、`PropagateID`、`ReservedCode2`，其中内容制作/传播方取站点名称，ID 取资产生成 ID，同时写入 `ai_asset.meta_json.aigc`。

| 格式 | 写入位置 |
| --- | --- |
| JPEG | XMP APP1 段（`dc:description` + `xmp:Label=AIGC`） |
| PNG | IHDR 之后的 iTXt chunk（keyword=`AIGC`） |
| MP4 / WebM | 容器元数据（MP4 需 `use_metadata_tags`，否则自定义键会被丢弃） |
| MP3 / FLAC / OGG | 音频标签 |
| WAV | RIFF INFO 的 `comment` 字段 |
| AAC | 转封装为 m4a 后写入标签 |

**配置与策略**

| 配置项 | 说明 | 默认 |
| --- | --- | --- |
| `watermark.explicitEnabled` | 显示水印总开关 | 开启 |
| `watermark.explicitText` | 水印文字，支持 `{site}`、`{date}` 占位符，最多 100 字符 | `AI生成` |
| `watermark.implicitEnabled` | 隐式水印开关 | 开启 |
| `watermark.memberShow` | 会员是否默认显示水印 | 显示 |
| `watermark.closeScope` | C 端可关闭范围：`all` 所有用户、`member` 仅会员 | `member` |

- 配置保存在 `tenant.site_config_json.watermark`，通过租户后台「站点运营 → AI 合规水印」（`GET/PUT /admin/site/watermark`）维护。
- C 端偏好通过 `GET/PUT /auth/watermark` 读写 `end_user.watermark_disabled`；关闭显示水印前需勾选合规提示。
- 非会员与 `closeScope=member` 时强制显示；管理员/后台生成内容始终显示。

**依赖与降级**

- 图片水印与元数据嵌入不依赖外部工具；音视频依赖 ffmpeg / ffprobe，缺失时跳过音视频水印处理并保留数据库标识。
- 中文字体优先级：`media.watermark_font_path` → 内置 `assets/fonts/watermark.ttf`（文泉驿微米黑，Apache 2.0）→ 系统中文字体。
- 相关配置项：`media.ffmpeg_path`、`media.ffprobe_path`、`media.watermark_font_path`（对应环境变量 `CS_MEDIA_FFMPEG_PATH`、`CS_MEDIA_FFPROBE_PATH`、`CS_MEDIA_WATERMARK_FONT_PATH`）。

---

## 6. 知识库（RAG）

### 6.1 处理流水线

| 阶段 | 关键实现 | 失败处理 |
| --- | --- | --- |
| 上传 | 校验类型/大小 → 存储 → `ai_document(pending)` | 直接返回错误 |
| 解析 | PDF/Word/Excel/PPT/Markdown/HTML/TXT；OCR 可选 | 记录 `parse_error`，可重试 |
| 清洗 | 去页眉页脚/空行/乱码，表格转 Markdown | - |
| 分块 | 递归字符切分 + 段落边界优先；可配 chunk_size/overlap | - |
| 向量化 | 批量 embedding，并发 4~8，失败重试 3 次，指数退避 | 断点续传（记录已处理 chunk） |
| 索引 | 写向量库 + 全文索引（PG tsvector/trgm） | 重试 |
| 完成 | 状态 `ready`，发事件 `knowledge.document.ready` | 状态 `failed` |

### 6.2 检索策略

```text
Query（可选改写/扩展）
  ├─ 向量召回 TopK(20)
  └─ 关键词召回 TopK(20)（PG 全文 / BM25）
      → RRF 融合 → Rerank TopN(6) → 阈值过滤 → 上下文组装（带引用与页码）
```

- 知识库级配置：分块参数、召回数量、相似度阈值、Rerank 开关、是否返回引用。
- 权限：知识库绑定应用/Agent；C 端检索只能命中当前租户且已发布的知识库。
- 多租户隔离：向量库 collection 按租户命名（`t_{code}_{kbId}`）或 payload 过滤（`tenant_id`），两种策略由适配器声明。

### 6.3 向量库适配器

```go
type VectorStore interface {
    EnsureCollection(ctx context.Context, spec CollectionSpec) error
    Upsert(ctx context.Context, collection string, vectors []Vector) error
    Delete(ctx context.Context, collection string, ids []string) error
    Search(ctx context.Context, collection string, q Query) ([]Hit, error)
}
```

pgvector 默认使用 `vector(1536)` + HNSW 索引；切换 Qdrant/Milvus 仅改配置，不改业务代码。

---

## 7. Agent 与工作流

### 7.1 Agent 类型

| 类型 | 说明 | 适用 |
| --- | --- | --- |
| `chat` | 提示词 + 模型 + 知识库 + 工具，单轮/多轮 | 客服、问答、写作助手 |
| `workflow` | DAG 编排，节点可含 LLM、检索、HTTP、条件、循环 | 复杂业务流程 |

### 7.2 节点类型

| 节点 | 作用 | 关键配置 |
| --- | --- | --- |
| `start` | 入参定义 | JSON Schema |
| `end` | 输出映射 | 输出表达式 |
| `llm` | 调用模型 | 模型、提示词、温度、输出格式（text/json） |
| `knowledge` | 知识库检索 | kbId、topK、阈值、输出变量 |
| `tool` | 工具/函数调用 | 工具 ID、参数映射 |
| `http` | 外部请求 | 方法、URL、Headers、超时、重试（出网白名单） |
| `condition` | 条件分支 | 表达式（安全求值） |
| `loop` | 遍历/重试 | 集合表达式、最大次数、子流程 |
| `variable` | 变量赋值 | 变量名、表达式 |
| `template` | 文本模板 | 模板内容、变量 |
| `code` | 轻量脚本 | goja JS 沙箱，禁网络/文件系统，超时 2s |
| `human` | 人工审核 | 审核人角色、超时策略 |
| `subflow` | 子流程 | 引用 Agent/工作流版本 |

### 7.3 执行引擎

```text
校验图（无环或有界环） → 生成执行计划（拓扑分层）
 → 逐层执行，同层并行（goroutine + 信号量）
 → 节点状态持久化（run_node：running/success/failed/skipped）
 → 上下文变量池（run_context，支持表达式引用）
 → 失败策略：重试 / 跳过 / 终止（节点级配置）
 → 全链路 Trace（node 级耗时、Token、输入输出快照脱敏）
```

- 运行记录：`ai_workflow_run`（输入/输出/状态/耗时/成本）、`ai_workflow_node_run`（节点级明细）。
- 版本：工作流以版本快照发布，运行记录绑定具体版本，支持回滚与灰度。
- 异步与长任务：单次运行上限（默认 10 分钟），超时终止；`human` 节点挂起并通知，等待审批回调。
- 记忆：短期会话摘要 + 长期用户记忆（`ai_memory`，可选向量化）。

### 7.4 工具与 MCP

| 工具类型 | 接入方式 | 权限 |
| --- | --- | --- |
| 内置工具 | 代码注册（`ToolRegistry`），如时间、计算、HTTP 白名单 | 平台统一 |
| HTTP 工具 | 配置 OpenAPI/JSON Schema，宿主代发请求 | 出网域名白名单 + 签名 |
| 插件工具 | 插件通过 Host API 注册 | 应用安装时授权 |
| MCP 工具 | MCP Server（stdio / SSE）客户端接入 | 按 Server 授权到 Agent |

所有工具调用必须：参数按 JSON Schema 校验 → 审计（入参脱敏）→ 超时（默认 30s）→ 结果大小上限。

---

## 8. Prompt 与上下文

- `ai_prompt_template`：`key`（如 `chat.system.default`）、版本、内容（支持 `{{变量}}`）、变量定义、状态（draft/published）、适用场景。
- 渲染：严格变量白名单，缺失变量报错（可配默认值），禁止执行任意代码。
- 覆盖层级：平台默认 → 租户覆盖 → 应用/Agent 覆盖 → 单次请求覆盖。
- 观测：Prompt 版本与模型版本写入 usage/运行记录，便于效果归因。

---

## 9. 计费、价格体系与配额

### 9.1 三层价格体系

| 层级 | 定义方 | 含义 | 存储 |
| --- | --- | --- | --- |
| `provider_cost` | 平台 | 厂商成本价（采购价/公开价），仅平台可见，用于毛利核算 | `price_book(type=cost)` + `price_item` |
| `tenant_inbound` | 平台 | 给租户的进件价（结算价），**每个租户独立**，可按租户覆盖 | `price_book(type=inbound)` + `tenant_price_binding` |
| `tenant_retail` | 租户 | 租户面向成员/C 端用户的零售价，可自由加价或做套餐 | `price_book(type=retail, tenant_id=...)` |

**价格维度**：`capability` + `provider` + `model` + `unit` + `spec`（分辨率/时长/音色等规格档）+ `ladder`（用量阶梯）+ `currency` + `effective_from/to`。一个 `price_item` 对应一条可独立生效的单价规则。

**计量单位**：`chat` 千 Token（输入/输出/缓存命中分别计价）、`image` 张（按规格档）、`video` 秒（按分辨率/帧率）、`tts` 千字符、`asr` 分钟、`music` 首、`embedding` 千 Token、`rerank` 千次、`moderation` 千次。

**定价规则**

1. **版本化不可变**：价格表每次修改生成新 `version` 并记录 `effective_from`；历史版本只读，用量按调用时版本快照结算，保证历史可复算。
2. **默认进件价生成**：平台可对整本或单条选择 `markup`（成本 × (1 + 加价率)）或 `fixed`（直接定价）；支持按能力、模型、租户分级设置加价率。
3. **租户专属进件价**：`tenant_price_binding` 为某租户绑定专属价目表或单条覆盖价；未覆盖条目回落平台默认进件价，后台可对比展示差异。
4. **租户零售价**：可选 `fixed`（固定单价）、`markup`（进件价 × (1 + 加价率)）、`package`（套餐包，如 1000 张/月）、`member`（会员折扣）；支持免费额度、首单优惠、活动价。
5. **金额与币种**：统一 `NUMERIC(18,6)`，展示精度按币种配置；v1 单币种，价格版本预留汇率字段。
6. **BYOK 例外**：`byok` 租户不产生成本价与进件价，仅记用量；如平台开启服务费，按调用次数/任务数/存储另行计费。

### 9.2 接入模式与结算口径

| 模式 | 成本价 | 进件价 | 零售价 | 平台收入 | 租户支出 |
| --- | --- | --- | --- | --- | --- |
| `platform` | 记录 | 记录 | 租户可设 | 进件价 | 进件价（可再按零售价转嫁给用户） |
| `byok` | 不记录 | 不记录 | 租户可设 | SaaS 订阅 / 服务费 / 存储 | 厂商账单 + 平台服务费 |

- **平台毛利** = Σ(`tenant_inbound` − `provider_cost`)；**租户毛利** = Σ(`tenant_retail` − `tenant_inbound`)。
- **双账本**：`billing_ledger.account_scope = platform | tenant`。同一请求生成两条关联流水（`ref_type + ref_id` 相同），分别记平台应收/成本与租户支出/用户扣减，便于双向对账。
- **退款**：按原三层金额分别回补（平台侧退进件价与成本、租户侧退零售价），只退一侧会导致账目失衡。
- **坏账与欠费**：`platform` 租户欠费进入 `suspended`，停服前允许只读；`byok` 租户欠费仅停 SaaS 功能，不影响其自有厂商调用。

### 9.3 报价与价格快照

**报价模拟**（只读、不扣费）：租户 `POST /api/v1/admin/ai/quote`；平台 `POST /api/v1/platform/ai/quote`（可指定 `tenantId` 与 `priceLayer`）；C 端 `POST /api/v1/ai/quote`（仅零售价）。

```json
{
  "capability": "image",
  "provider": "dashscope",
  "model": "wanx-v1",
  "unit": "张",
  "quantity": 4,
  "spec": "1024x1024",
  "cost": 0.08,
  "inbound": 0.12,
  "retail": 0.24,
  "currency": "CNY",
  "priceBookVersion": "inbound@2026-11-01",
  "freeQuotaApplied": 1,
  "payable": 0.72
}
```

用途：后台定价校验、租户零售价参考、插件与用户端展示价格、下单前预检。价格未配置时返回 `30005 PRICE_NOT_CONFIGURED`，不进入预扣。

**快照字段**（`ai_usage_log`）：`capability`、`quantity`、`price_item_id`、`price_book_version`、`unit_price_cost` / `unit_price_inbound` / `unit_price_retail`、`cost_amount`、`inbound_amount`、`retail_amount`、`currency`。生成任务额外在 `ai_generation_task.price_snapshot_json` 保存规格档与阶梯命中，任务结算与退款以此为准。

### 9.4 扣减流程（防超支 + 幂等）

```
请求携带 request_id
 → 报价（按零售价）→ 估算用量 → Redis Lua 原子预扣（用户/成员额度 + 租户额度）
 → 额度不足：按策略降级模型/规格或拒绝（不进入调用）
 → 调用模型 / 执行任务 → 得到实际计量值
 → 写 ai_usage_log（唯一 tenant_id + request_id，含三层单价与金额快照）
 → 差额调账 + 双账本流水（platform / tenant 各一条，ref_id 关联）
 → 定时对账：Redis 预扣总额 vs DB 流水；平台毛利 vs 租户账单应收
```

> 流式请求在 `done` 后结算；客户端中断按已产生 usage 或估算值结算，规则可配。视频按上游实际时长结算，未开始的排队任务取消不扣费。BYOK 仅结算平台服务费与租户零售侧额度。

### 9.5 套餐、额度、账本与账单

| 概念 | 说明 |
| --- | --- |
| 套餐 `plan` | 平台定义：额度（Token / 张 / 秒 / 字符 / 存储 / 成员 / 应用数）、价格、周期、可用模型与能力、加价率模板 |
| 订阅 `subscription` | 租户当前套餐、周期、状态（试用/生效/过期/欠费） |
| 额度 `ai_quota` | 按维度（租户/成员/C 端用户/应用）与周期统计已用量与上限；零售扣减优先走 C 端/成员额度 |
| 账本 `billing_ledger` | 每次扣减/充值/退款/调账流水，含 `account_scope`、幂等键、余额快照、三层金额 |
| 账单 `billing_invoice` | 周期汇总：套餐费、超额用量（按进件价）、应用订阅费、平台服务费 |
| 用量明细 `ai_usage_log` | 每次调用/任务：能力、模型、计量值、三层单价与金额、场景、请求 ID |

### 9.6 超限策略

`block`（拒绝，提示升级）/ `degrade`（降级到低成本模型或规格）/ `throttle`（限速）/ `notify`（仅告警），可按租户、成员、能力分别配置，租户可覆盖平台默认。`platform` 模式超额按进件价转入超额账单；`byok` 模式超额只影响平台服务额度，不触碰厂商配额。

---

## 10. API 规范

### 10.1 统一响应

```json
{ "code": 0, "message": "ok", "data": {}, "traceId": "01J...", "timestamp": 1763424000000 }
```

分页请求 `page`（默认 1）、`pageSize`（默认 20，最大 100）；分页响应 `{ "list": [], "total": 0, "page": 1, "pageSize": 20 }`。

### 10.2 请求头

| Header | 说明 |
| --- | --- |
| `Authorization: Bearer <token>` | 鉴权 |
| `X-Client: platform \| admin \| client \| open` | 受众 |
| `X-Tenant-Code` | 仅服务间/开放 API，需白名单 |
| `X-Request-Id` | 幂等与追踪，缺省由服务生成 |
| `Accept-Language` | i18n |
| `X-Signature` / `X-Timestamp` / `X-Nonce` | 开放 API HMAC-SHA256 签名 |

### 10.3 错误码

| 区间 | 含义 | 示例 |
| --- | --- | --- |
| `0` | 成功 | - |
| `10xxx` | 通用 | `10001` 参数错误、`10002` 资源不存在、`10003` 状态冲突 |
| `104xx` | 认证授权 | `10401` 未登录、`10403` 无权限、`10429` 请求过于频繁 |
| `20xxx` | 租户 | `20001` 租户不存在/停用、`20002` 租户越权、`20003` 套餐超限 |
| `30xxx` | AI | `30001` 模型不可用、`30002` Token 额度不足、`30003` 知识库处理失败、`30004` 工具调用失败、`30005` 价格未配置、`30006` 能力/厂商不可用（含 BYOK 未授权）、`30007` AI 接入模式创建后不可修改 |
| `40xxx` | 应用市场 | `40001` 应用不存在、`40002` 版本不兼容、`40003` 安装失败、`40004` 签名校验失败 |
| `50xxx` | 装修 | `50001` 页面不存在、`50002` Schema 非法、`50003` 物料未注册 |
| `60xxx` | 计费 | `60001` 余额不足、`60002` 订单已关闭、`60003` 价格版本已失效 |
| `90xxx` | 系统 | `90000` 内部错误、`90001` 依赖不可用 |

HTTP 状态码与业务码并存：鉴权类返回 401/403，限流 429，其余默认 200 + 业务码（便于前端统一处理）。

### 10.4 端点目录（节选）

| 分组 | 方法 | 路径 | 说明 |
| --- | --- | --- | --- |
| 平台 | POST | `/api/v1/platform/auth/login` | 总后台登录 |
| 平台 | GET/POST | `/api/v1/platform/tenants` | 租户列表 / 开户（`aiMode` 必填） |
| 平台 | POST | `/api/v1/platform/tenants/{id}/suspend` | 停用租户 |
| 平台 | GET | `/api/v1/platform/ai/catalog` | 内置厂商与能力目录（含成本价） |
| 平台 | GET/POST | `/api/v1/platform/ai/providers` | 平台厂商实例与密钥（启用/停用、模型上下架） |
| 平台 | GET/POST | `/api/v1/platform/ai/price-books` | 成本价 / 默认进件价目表与版本 |
| 平台 | GET/PUT | `/api/v1/platform/tenants/{id}/pricing` | 租户专属进件价（价目表绑定或单条覆盖） |
| 平台 | POST | `/api/v1/platform/ai/quote` | 按租户与层级报价模拟 |
| 平台 | GET/POST | `/api/v1/platform/apps` | 应用池 / 上传应用包 |
| 平台 | POST | `/api/v1/platform/apps/{id}/versions/{ver}/publish` | 发布版本 |
| 平台 | GET/POST | `/api/v1/platform/plans` | 套餐管理 |
| 平台 | GET | `/api/v1/platform/metrics/overview` | 运营看板 |
| 租户 | POST | `/api/v1/admin/auth/login` | 租户后台登录 |
| 租户 | GET | `/api/v1/admin/menus` | 当前用户菜单树 |
| 租户 | GET/POST | `/api/v1/admin/members` | 成员管理 |
| 租户 | GET/POST | `/api/v1/admin/roles` | 角色与权限 |
| 租户 | GET | `/api/v1/admin/ai/access` | 当前 AI 接入模式、可用能力与厂商 |
| 租户 | GET/PUT | `/api/v1/admin/ai/providers` | BYOK 厂商密钥配置（`platform` 模式只读） |
| 租户 | GET | `/api/v1/admin/ai/pricing/inbound` | 我的进件价目表（只读） |
| 租户 | GET/PUT | `/api/v1/admin/ai/pricing/retail` | 零售价目表、套餐包、会员折扣 |
| 租户 | POST | `/api/v1/admin/ai/quote` | 报价模拟（含三层价格对比） |
| 租户 | GET/POST | `/api/v1/admin/knowledge-bases` | 知识库 |
| 租户 | POST | `/api/v1/admin/knowledge-bases/{id}/documents` | 上传文档 |
| 租户 | GET/POST | `/api/v1/admin/agents` | Agent 管理 |
| 租户 | POST | `/api/v1/admin/agents/{id}/run` | 调试运行 |
| 租户 | GET/POST | `/api/v1/admin/pages` | 页面列表 / 创建 |
| 租户 | PUT | `/api/v1/admin/pages/{id}/draft` | 保存草稿 |
| 租户 | POST | `/api/v1/admin/pages/{id}/publish` | 发布 |
| 租户 | GET | `/api/v1/admin/market/apps` | 可启用应用 |
| 租户 | POST | `/api/v1/admin/market/apps/{id}/enable` | 启用应用 |
| 用户端 | POST | `/api/v1/client/auth/login` | C 端登录（短信/微信） |
| 用户端 | GET | `/api/v1/client/pages/{code}` | 获取装修页面 |
| 用户端 | GET/POST | `/api/v1/client/conversations` | 会话列表 / 新建 |
| 用户端 | POST | `/api/v1/ai/chat/completions` | 流式对话（SSE） |
| 用户端 | POST | `/api/v1/ai/images/generations` | 生图任务（文生图/图生图/重绘/放大） |
| 用户端 | POST | `/api/v1/ai/videos/generations` | 生视频任务（文/图生视频） |
| 用户端 | POST | `/api/v1/ai/audio/speech` | TTS 语音合成 |
| 用户端 | POST | `/api/v1/ai/audio/transcriptions` | ASR 语音转写 |
| 用户端 | POST | `/api/v1/ai/music/generations` | 音乐生成 |
| 用户端 | GET | `/api/v1/ai/tasks/{id}` | 任务状态与结果 |
| 用户端 | POST | `/api/v1/ai/tasks/{id}/cancel` | 取消任务 |
| 租户 | GET | `/api/v1/admin/ai/tasks` | 任务列表、进度与失败重试 |
| 租户 | GET | `/api/v1/admin/assets` | 媒体资产库 |
| 用户端 | POST | `/api/v1/client/uploads` | 上传文件 |
| 用户端 | GET | `/api/v1/ai/catalog` | 可用能力与模型（仅零售价与实际可用性） |
| 用户端 | POST | `/api/v1/ai/quote` | 调用前报价（零售价） |
| 开放 | POST | `/api/v1/open/ai/chat` | 开放对话（API Key 签名） |
| 开放 | POST | `/api/v1/open/ai/images` | 开放生图（任务式） |
| 插件 | ANY | `/api/v1/ext/{appId}/*path` | 插件路由代理 |

### 10.5 限流与幂等

| 项 | 策略 |
| --- | --- |
| 限流算法 | Redis 滑动窗口（Lua 原子），维度：IP / 账号 / 租户 / 接口 |
| 默认阈值 | 登录 10/分钟/IP；发短信 1/分钟/手机号、5/小时；AI 对话 30/分钟/用户（租户可调） |
| 幂等 | 写操作支持 `X-Request-Id` 或 `Idempotency-Key`，Redis 存 10 分钟，重复请求返回首次结果 |
| 防重放 | 开放 API 签名含时间戳（±5 分钟）与 nonce（Redis 去重） |

---

## 11. 事件、任务与 Hook

### 11.1 事件总线

- 进程内同步事件（强一致场景：安装后刷新菜单缓存）。
- Redis Stream / Asynq 异步事件（最终一致：文档入库完成、用量结算）。
- 事件命名 `{domain}.{entity}.{action}`，如 `ai.chat.completed`、`ai.media.task.completed`、`ai.media.task.failed`、`market.app.installed`、`page.published`。
- 订阅方需幂等（事件 ID 去重），失败重试 3 次后进入死信表并在后台可见。

### 11.2 异步任务（Asynq）

| 队列 | 优先级 | 任务 |
| --- | --- | --- |
| `critical` | 高 | 账单结算、额度扣减补偿 |
| `default` | 中 | 文档解析/向量化、页面发布校验、通知发送 |
| `low` | 低 | 统计汇总、日志归档、缓存预热 |

### 11.3 Hook（供插件与内置应用扩展）

| Hook 点 | 时机 | 能力 |
| --- | --- | --- |
| `auth.after_login` | 登录成功后 | 附加信息、风控 |
| `ai.before_chat` | 调用模型前 | 改写消息、注入上下文、拦截 |
| `ai.after_chat` | 调用结束后 | 后处理、评分、审计 |
| `page.before_publish` | 发布前 | Schema 校验、注入物料 |
| `market.before_install` | 安装前 | 依赖检查、许可校验 |
| `user.after_register` | 注册后 | 初始化数据、发券 |

Hook 执行有超时（默认 3s）与异常隔离（单个 Hook 失败不阻断主流程，除非声明 `required`）。

---

## 12. 可观测性与安全

### 12.1 可观测

| 维度 | 实现 |
| --- | --- |
| Trace | OTel：HTTP → Service → DB → Provider → 插件 gRPC，`traceId` 返回前端 |
| Metric | HTTP QPS/错误率/P95、AI 首 token 延迟/Token 速率/成本、生成任务排队数/成功率/耗时、队列积压、插件健康 |
| Log | JSON 结构化，字段：`trace_id` `tenant_id` `user_id` `module` `latency` |
| 看板 | Grafana：运营概览、AI 用量、租户健康、异常告警 |
| 告警 | 模型错误率 > 10%、队列积压 > 1000、租户额度异常、插件崩溃 |

### 12.2 安全清单

1. 密钥：模型 Key / 存储 Key / 支付密钥使用 AES-256-GCM 加密存储，主密钥仅来自环境变量或 KMS。
2. 密码：Argon2id（memory 64MB, iterations 3, parallelism 4），禁止明文日志。
3. 注入：全部参数化查询；`Raw` 仅允许白名单包装函数。
4. 越权：资源级归属校验 + 多租户强制拦截 + 平台上下文白名单。
5. 文件：类型白名单、大小限制、图片二次编码、可选病毒扫描；下载走签名 URL。
6. 插件：包签名、哈希校验、路径穿越校验、子进程降权与资源限制。
7. 开放 API：API Key + HMAC 签名 + 时间窗 + nonce。
8. 脱敏：手机号/邮箱/身份证在列表与日志中脱敏，导出需二次授权。
9. 合规：支持数据导出与删除（租户注销）、审计留痕、隐私政策与协议版本记录。
10. 内容安全：提示词入队前文本审核；生成结果（图/视频/音频）出库前审核，命中 `blocked` 不返回资产；审核命中率与误杀率纳入运营看板。
11. 媒体资产：统一签名 URL + 防盗链 + 有效期；禁止直接暴露对象存储路径；水印按租户配置。
12. SSRF：Provider 返回的结果 URL 与插件出网请求均校验域名/IP，禁止内网与元数据地址；下载限制大小与超时。
13. 价格与密钥隔离：成本价仅平台可见，租户接口不得返回 `provider_cost`；BYOK 密钥仅本租户可用，解密只在内存中完成，任何日志、审计、接口响应与前端包均不出现明文；`ai_mode` 变更请求一律拒绝并告警。
