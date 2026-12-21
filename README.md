# 崇胜AIGC（ChongshengAIGC）

> 基于 Go + Vue 3 + uni-app 构建的开源 AIGC 应用底座：多租户 SaaS、全模态 AI 能力、官方应用市场、可视化页面装修，开箱即用。

[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8.svg)](https://go.dev/)
[![Vue](https://img.shields.io/badge/Vue-3-42b883.svg)](https://vuejs.org/)
[![pnpm](https://img.shields.io/badge/pnpm-10+-F69220.svg)](https://pnpm.io/)

崇胜AIGC 把企业做 AIGC 产品时最容易重复投入的部分做成底座：账号、组织、权限、租户、计费、模型接入、异步任务、知识库、Agent、应用市场、页面装修。你可以直接在此之上开发业务，也可以私有化部署。

## 核心能力

- **多租户 SaaS**：租户开户/停用、域名绑定、共享/独立库隔离、套餐与额度、平台与租户双层后台。
- **统一 IAM**：平台管理员、租户成员、C 端用户、组织部门、RBAC 角色权限、菜单/按钮权限码、多端 Token。
- **全模态 AI 网关**：对话、文生图、图生图、文生视频、TTS/ASR、音乐生成共用模型供给、任务、计费与资产体系。
- **异步任务引擎**：排队、进度、取消、重试、回调/Webhook、失败补偿，支持 API/Worker/Scheduler 角色拆分。
- **计费与价格体系**：成本价 → 租户进件价 → 租户零售价，版本化、价格快照、双账本，支持平台供能与 BYOK。
- **知识库与 Agent**：文档解析、分块、向量化、混合检索、重排、引用，以及提示词、工具调用、DAG 工作流。
- **官方应用市场**：对接官方市场，应用安装/升级/卸载、授权与租户启停，支持子进程插件热插拔。
- **可视化页面装修**：物料协议、拖拽编辑器、多端渲染、模板市场、版本发布与回滚。
- **可观测性**：结构化日志、Prometheus 指标、链路追踪、健康检查与就绪检查。

官方应用市场地址固定为 **https://aigc.chshsaas.net**，无需额外配置。

## 技术栈

| 层 | 技术 |
| --- | --- |
| 后端 | Go 1.26、Gin、GORM、SQLite / PostgreSQL(pgvector) / MySQL、Redis、asynq、MinIO、JWT、Viper |
| 前端 | Vue 3、TypeScript、Vite、Element Plus、Pinia、UnoCSS、Vitest、Playwright |
| 移动端 | uni-app x（H5 / App / 小程序） |
| 部署 | Docker Compose、Dockerfile、Helm、Nginx、Prometheus / Grafana / Loki、k6 |

## 目录结构

```text
.
├── server/            # Go 后端
│   ├── cmd/           # server / csctl / canvas-plugin / probe
│   ├── config/        # default.yaml / dev.yaml / prod.yaml
│   ├── internal/      # 核心模块（iam、tenant、ai、billing、app、plugin、knowledge、agent、decoration…）
│   └── tests/         # 后端集成测试
├── web/               # pnpm monorepo
│   ├── apps/          # admin（租户后台）/ platform（平台后台）/ site（站点）/ uni（移动端）
│   └── packages/      # shared / ui / api-sdk / page-schema / plugin-contract
├── skills/            # AI 辅助开发技能（app-builder 应用生成器）
├── deploy/            # Dockerfile、Helm、Nginx、Postgres、可观测性、k6
├── docs/              # VitePress 文档
└── e2e/               # 端到端测试
```

## 快速开始

### 环境要求

| 组件 | 版本 | 说明 |
| --- | --- | --- |
| Go | 1.26+ | 后端编译与测试 |
| Node.js | 20+（推荐 22） | 前端与文档站 |
| pnpm | 10+ | 前端包管理 |
| SQLite | 内置 | 默认开发库，无需额外安装 |

可选：PostgreSQL 16+（含 pgvector）、MySQL 8、Redis、MinIO、Qdrant，用于生产形态验证。

### 1. 启动后端

```bash
cd server
go mod download
go run ./cmd/server
```

默认行为：

- 监听 `:8080`
- 使用 SQLite `data/chongsheng.db`，首次启动自动迁移
- 自动同步内置官方应用目录

健康检查：

```bash
curl http://127.0.0.1:8080/api/healthz
curl http://127.0.0.1:8080/api/readyz
```

### 2. 写入演示数据

```bash
cd server
go run ./cmd/csctl seed --demo
```

| 入口 | 账号 | 密码 |
| --- | --- | --- |
| 平台后台 | `admin` | `Admin@123456` |
| 演示租户管理员 | `13800000000` | `Admin@123456` |

> 以上仅供本地体验。生产环境必须覆盖初始口令、`jwt.secret` 与 `crypto.master_key`；生产环境使用默认密钥会直接拒绝启动。

### 3. 启动前端

```bash
cd web
pnpm install
pnpm dev            # 租户后台，默认 http://localhost:5173
pnpm dev:platform   # 平台总后台
pnpm dev:site       # 站点，默认 http://localhost:5175
```

Vite 会把 `/api` 与 `/storage` 代理到 `http://127.0.0.1:8080`，可通过 `VITE_PROXY_TARGET` 覆盖。

移动端：用 HBuilderX 打开 `web/apps/uni`，运行到浏览器 / App / 小程序。首次使用先复制 `web/apps/uni/utils/config.local.example.uts` 为 `config.local.uts`，填写服务器域名 `SERVER_ORIGIN`（该文件已被 `.gitignore` 忽略，不会提交）。

- H5 本地开发：自动按当前访问 IP 拼接 8080（API）/ 5175（站点）/ 5176（WAP），无需改配置
- 生产 / APP / 小程序：所有地址由 `SERVER_ORIGIN` 一处派生，要求同域部署 `/api/v1`、`/h5/` 与站点根路径

## 配置说明

配置优先级：**`CS_*` 环境变量 > `server/config/{env}.yaml` > 代码默认值**。环境由 `CS_ENV` 决定，默认 `dev`；生产使用 `prod`。

生产环境关键变量：

| 变量 | 说明 |
| --- | --- |
| `CS_ENV` | 固定为 `prod` |
| `CS_DB_DRIVER` / `CS_DB_DSN` | `postgres` / `mysql` / `sqlite` 及连接串 |
| `CS_REDIS_ADDR` | Redis 地址，留空时降级为进程内缓存与队列 |
| `CS_JWT_SECRET` | JWT 密钥，至少 32 字节，必须替换默认值 |
| `CS_CRYPTO_MASTER_KEY` | 主密钥，32 字节或其 base64 编码，必须替换默认值 |
| `CS_TENANT_ADMIN_PASSWORD` | 新建租户的管理员初始口令，必须为强口令 |
| `CS_STORAGE_DRIVER` / `CS_STORAGE_ENDPOINT` / `CS_STORAGE_ACCESS_KEY` / `CS_STORAGE_SECRET_KEY` | 生产建议使用 MinIO |

完整变量见 [.env.example](.env.example)。官方 Registry、向量索引、应用包签名等可选能力见 [快速开始](docs/09-quickstart.md)。

## 容器化部署

```bash
cp .env.example .env
# 修改 .env 中的 JWT 密钥、主密钥与管理员口令
docker compose up -d --build
```

- API：http://localhost:8080
- 平台后台：http://localhost:8081/platform/
- 租户后台：http://localhost:8081/tenant/
- MinIO 控制台：http://localhost:9001

也可以使用 `make up` 一键启动。生产环境可参考 `deploy/helm` 与 [工程化文档](docs/08-engineering.md)。

## 应用与插件开发

创建子进程插件骨架：

```bash
cd server
go run ./cmd/csctl plugin new my-app
```

详见 [应用市场与插件](docs/03-plugin-market.md) 与 [子进程插件开发](docs/12-plugin-process-dev.md)。

### AI 辅助生成应用（`skills/app-builder`）

仓库内置 `app-builder` 技能：支持 `SKILL.md` 的 AI 编码助手可以根据一句话需求，直接生成可上架的应用插件（Go 子进程后端 + Vue 前端 + manifest + zip 包）。

- 技能说明与硬性规则：[skills/app-builder/SKILL.md](skills/app-builder/SKILL.md)
- 应用后台管理：manifest `menus` 中 `admin: true` 的菜单即租户后台管理页，租户后台应用卡片会出现「管理」入口（多菜单自动 TAB），插件前端按 `PluginContext.view` 渲染对应页面，详见 [子进程插件开发](docs/12-plugin-process-dev.md) 第 6.4 节
- 环境预检：`scripts/prepare.ps1`，未安装框架时自动拉取官方仓库
- 构建 / 自检 / 打包：`scripts/build.ps1`、`scripts/verify.ps1`、`scripts/pack.ps1`
- 本地启动 / 停止：`scripts/run.ps1`、`scripts/stop.ps1`
- 产物：`dist/<code>-<version>.zip`，在平台后台「应用管理 → 导入应用包」上传即可

适用于团队待办、打卡、问卷、素材库、客户管理等 `runtime=process` 应用；框架核心与公共包不在生成范围内。

## 开发与测试

```bash
# 后端
cd server
gofmt -l .
go vet ./...
go test ./...

# 前端
cd web
pnpm typecheck
pnpm test
pnpm test:e2e:install && pnpm test:e2e
```

CI 配置见 [.github/workflows/ci.yml](.github/workflows/ci.yml)，覆盖后端构建与测试、前端类型检查与构建、文档构建。

## 文档

| 文档 | 内容 |
| --- | --- |
| [架构设计](docs/01-architecture.md) | 模块划分、请求链路、多租户与插件架构 |
| [后端](docs/02-backend.md) | 模块、路由、鉴权、数据访问 |
| [应用市场与插件](docs/03-plugin-market.md) | 应用契约、安装升级、插件机制 |
| [页面装修](docs/04-page-builder.md) | 物料协议、编辑器、多端渲染 |
| [数据模型](docs/05-data-model.md) | 核心表与多租户隔离 |
| [前端](docs/06-frontend.md) | monorepo、状态管理、构建与部署 |
| [路线图](docs/07-roadmap.md) | 版本规划与能力演进 |
| [工程化](docs/08-engineering.md) | 本地开发、CI/CD、发布与运维 |
| [快速开始](docs/09-quickstart.md) | 10 分钟跑通全栈 |
| [常见问题](docs/10-faq.md) | 常见问题排查 |
| [发布验证](docs/11-release-verification.md) | 发布前检查清单 |
| [子进程插件开发](docs/12-plugin-process-dev.md) | 插件进程通信与调试 |
| [手动更新指南](docs/13-upgrade.md) | 拉取源码、重建前后端、更新插件与回滚步骤 |

## 贡献

欢迎提交 Issue 与 Pull Request。

## 许可证

本项目采用 [MIT License](LICENSE) 开源，版权归 **桂林崇胜网络科技有限公司** 所有。

MIT 许可证不授予使用项目名称、Logo 与商标的权利。项目依赖的第三方组件分别遵循其各自许可证。
