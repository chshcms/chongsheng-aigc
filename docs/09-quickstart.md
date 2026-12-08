# 快速开始

本指南帮助你在 10 分钟内本地跑通后端、租户后台、站点与移动端骨架。

## 环境要求

| 组件 | 版本 | 说明 |
| --- | --- | --- |
| Go | 1.23+ | 后端编译与测试 |
| Node.js | 20+ | 前端与文档站 |
| pnpm | 9+ | 前端包管理 |
| SQLite | 内置 | 默认开发库，无需额外安装 |

可选：PostgreSQL 16+（含 pgvector 扩展）、MySQL 8、Redis、MinIO、Qdrant，用于生产形态验证。

## 1. 启动后端

```bash
cd server
go mod download
go run ./cmd/server
```

默认行为：

- 监听 `:8080`
- 数据库 `data/chongsheng.db`（SQLite，自动迁移）
- 自动同步内置官方应用目录
- 健康检查 `GET /api/healthz`，指标 `GET /api/metrics`

验证：

```bash
curl http://localhost:8080/api/healthz
curl http://localhost:8080/api/metrics
```

首次启动会写入演示数据：

| 入口 | 账号 | 密码 |
| --- | --- | --- |
| 平台后台 | `admin` | `Admin@123456` |
| 演示租户管理员 | 手机号 `13800000000` | `Admin@123456` |

生产环境务必通过环境变量覆盖初始密码与 JWT/主密钥。

## 2. 启动后台与站点

```bash
cd web
pnpm install
pnpm --filter @cs/admin dev     # http://localhost:5173（默认租户门户）
pnpm --filter @cs/site dev      # http://localhost:5175
```

切换平台门户：

```bash
cd web/apps/admin
$env:VITE_PORTAL="platform"; pnpm dev    # Windows PowerShell
VITE_PORTAL=platform pnpm dev            # macOS / Linux
```

Vite 会把 `/api` 与 `/storage` 代理到 `http://127.0.0.1:8080`，可用 `VITE_PROXY_TARGET` 覆盖。

## 3. 启动 uni-app x

用 HBuilderX 打开 `web/apps/uni`，选择「运行到浏览器 / App / 小程序」。

首次使用先复制 `web/apps/uni/utils/config.local.example.uts` 为 `config.local.uts`，填写服务器域名：

```ts
export const SERVER_ORIGIN = 'https://your-domain.com'
```

- `config.local.uts` 已被 `.gitignore` 忽略，真实域名不要提交到仓库
- H5 本地开发：自动按当前访问 IP 拼接 8080（API）/ 5175（站点）/ 5176（WAP），无需修改
- 生产 / APP / 小程序：API、站点、WAP 地址全部由 `SERVER_ORIGIN` 派生，要求同域部署 `/api/v1`、`/h5/` 与站点根路径

移动端已包含物料渲染器（`cs-page-renderer`）、自定义 TabBar（`cs-tabbar`）与装修多页面入口（`pages/page/index`）。

## 4. 配置可选能力

所有配置支持 `CS_` 前缀环境变量（点号转下划线），优先级高于 `config/{env}.yaml`。

### 官方 Registry

```bash
CS_MARKET_REGISTRY_URL=https://market.example.com/api/catalog
CS_MARKET_SITE_ID=site-alpha
CS_MARKET_SITE_LICENSE=license-001
CS_MARKET_REGISTRY_SECRET=your-registry-secret
CS_MARKET_CACHE_DIR=data/market
```

同步接口：

- `POST /api/platform/apps/registry/sync`：拉取签名目录并写入官方应用
- `GET /api/platform/apps/registry/status`：查看最近同步状态、缓存时间与错误

远程拉取或验签失败时自动回退到 `CS_MARKET_CACHE_DIR` 下的本地缓存；无缓存则返回错误且不阻塞启动。

### 向量索引

```bash
# 默认：数据库内 JSON 向量（无需额外组件）
CS_VECTOR_DRIVER=json

# Qdrant
CS_VECTOR_DRIVER=qdrant
CS_QDRANT_URL=http://localhost:6333
CS_QDRANT_API_KEY=
CS_VECTOR_COLLECTION=knowledge

# PostgreSQL + pgvector（仅 Postgres 生效）
CS_VECTOR_DRIVER=pgvector
```

外部向量库不可用时会自动回退数据库 JSON 向量，检索仍可用。

### 应用包签名

```bash
APP_PACKAGE_SECRET=your-app-package-secret
```

服务端导入导出与示例 CLI 必须使用同一密钥。

## 5. 应用导入

平台后台「应用市场 → 导入」支持上传打包好的应用包。仓库不内置示例应用，应用目录结构、打包与签名方式见《应用市场与插件》文档。

## 6. 生产配置要点

```bash
CS_ENV=prod
CS_DB_DRIVER=postgres
CS_DB_DSN="host=127.0.0.1 user=cs password=*** dbname=chongsheng sslmode=disable"
CS_REDIS_ADDR=127.0.0.1:6379
CS_JWT_SECRET=<至少 32 字节随机串>
CS_CRYPTO_MASTER_KEY=<32 字节或 base64 编码的 32 字节>
CS_STORAGE_DRIVER=minio
CS_STORAGE_ENDPOINT=minio:9000
CS_STORAGE_ACCESS_KEY=***
CS_STORAGE_SECRET_KEY=***
```

## 7. 提交前验证

```bash
cd server && gofmt -l . && go build ./... && go test ./internal/...
cd web && pnpm -r typecheck
cd web && pnpm --filter @cs/admin build:tenant && pnpm --filter @cs/site build
cd docs && pnpm docs:build
```

更多问题见 [常见问题](./10-faq.md)。
