# 08 · 工程规范、CI/CD 与开源治理

## 1. 仓库与分支

| 项 | 规范 |
| --- | --- |
| 仓库形态 | Monorepo：`server/` `web/` `skills/` `deploy/` `docs/` |
| 主分支 | `main` 始终可部署；保护分支，禁止直推 |
| 开发分支 | `feat/{scope}-{short}`、`fix/{scope}-{short}`、`chore/*`、`docs/*` |
| 发布标签 | `v{MAJOR}.{MINOR}.{PATCH}`，与 CHANGELOG 对应 |
| 合并 | Squash Merge，标题需符合 Conventional Commits |
| 发布分支 | 需要维护旧版本时从 tag 拉 `release/1.x` |

## 2. 提交规范

```
<type>(<scope>): <subject>

<body 可选：为什么改、影响范围>

<footer 可选：BREAKING CHANGE / Closes #123>
```

| type | 场景 |
| --- | --- |
| `feat` | 新功能 |
| `fix` | 缺陷修复 |
| `refactor` | 重构（不改行为） |
| `perf` | 性能优化 |
| `docs` | 文档 |
| `test` | 测试 |
| `build` / `ci` / `chore` | 构建、流水线、杂项 |

`scope` 取值：`iam` `tenant` `ai` `market` `page` `billing` `system` `plugin` `admin` `uni` `deploy` `docs`。

## 3. Go 代码规范

| 项 | 规范 |
| --- | --- |
| 入口 | `cmd/*` 只做装配与参数解析，不含业务 |
| 依赖注入 | 构造函数注入 + `bootstrap` 容器，禁止包级可变全局状态（除日志/配置只读） |
| 错误 | 自定义 `core.AppError{Code, Msg, Cause}`；`errors.Is/As` 判定；禁止 `panic` 处理业务错误 |
| Context | 所有 IO 方法首参 `ctx context.Context`；超时与取消必须向下传递 |
| 日志 | `slog` 结构化；禁止打印密钥、Token、完整手机号 |
| 并发 | 明确 goroutine 生命周期与退出；共享状态用锁或 channel，禁止裸 `go func` 无回收 |
| 事务 | Service 层开启；`tx` 通过参数传递，禁止跨模块隐式事务 |
| SQL | 白名单 `Scoped()` 包装 `Raw`；禁止字符串拼接条件 |
| 时间 | 统一 UTC 存储，展示层按租户时区转换 |
| 生成物 | OpenAPI、mock、proto 生成物入库并标注 `DO NOT EDIT` |
| Lint | `golangci-lint`：govet、staticcheck、errcheck、gosec、revive、gocyclo(≤15)、misspell、bodyclose、sqlclosecheck |

## 4. 前端代码规范

| 项 | 规范 |
| --- | --- |
| 组件 | `<script setup lang="ts">` + 显式 import；组件名 PascalCase，页面文件 `index.vue` |
| 命名 | 变量/函数 camelCase，类型 PascalCase，常量 UPPER_SNAKE，CSS 类 `kebab-case` |
| 状态 | 页面内状态用 `ref/reactive`；跨页用 Pinia；禁止在 store 中直接操作 DOM |
| 请求 | 统一走 `@cs/api-sdk`，错误由拦截器统一提示，页面仅处理业务分支 |
| 样式 | UnoCSS 原子类优先；复杂布局用 scoped CSS；主题色走 CSS 变量 |
| 类型 | 禁止 `any`（除非有注释说明）；接口类型由 OpenAPI 生成 |
| 目录 | `views/{domain}/index.vue` + `components/`；可复用逻辑抽 `composables/` |
| 表单 | 统一使用 `@cs/ui` 的 FormTable 封装，校验规则集中定义 |
| 代码风格 | ESLint + Prettier（单引号、无分号、行长 120），Stylelint |
| 可访问性 | 交互元素需有可读文案；图片 `alt`；键盘可操作（中后台） |

## 5. 测试策略

| 层级 | 范围 | 工具 | 门禁 |
| --- | --- | --- | --- |
| 单元测试 | 表达式求值、树操作、权限、计费计算、Provider 参数映射、任务状态机 | `go test` / Vitest | 行覆盖 ≥ 70%（核心包 ≥ 80%） |
| 集成测试 | 多租户拦截、迁移、SSE、生成任务全链路、安装流程 | testcontainers（PG/Redis/MinIO） | 必须通过 |
| API 契约 | OpenAPI 与实际响应一致、插件协议 | schemathesis + proto 校验 | 必须通过 |
| E2E | 登录、开户、对话、装修发布、应用安装 | Playwright | 必须通过（mock 模型） |
| 性能 | 核心接口 P95、SSE 并发、扣减并发 | k6 | 报告归档 |
| 安全 | 依赖漏洞、越权用例、密钥泄漏扫描 | govulncheck、pnpm audit、gitleaks、自建用例集 | 无高危 |

**测试数据**：固定种子（`csctl seed --demo`），包含 2 个租户、3 个角色、1 个知识库、2 个示例应用，保证 E2E 可重复。

## 6. CI/CD

```yaml
# .github/workflows/ci.yml（示意）
name: ci
on:
  pull_request:
  push:
    branches: [main]

jobs:
  backend:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: '1.24', cache: true }
      - run: cd server && go mod download
      - run: cd server && golangci-lint run ./...
      - run: cd server && go test ./... -race -coverprofile=cover.out
      - run: cd server && go build -trimpath -ldflags "-s -w" -o bin/server ./cmd/server
      - run: govulncheck ./...

  frontend:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: pnpm/action-setup@v4
        with: { version: 10 }
      - uses: actions/setup-node@v4
        with: { node-version: 22, cache: pnpm, cache-dependency-path: web/pnpm-lock.yaml }
      - run: cd web && pnpm install --frozen-lockfile
      - run: cd web && pnpm lint && pnpm typecheck
      - run: cd web && pnpm test -- --run
      - run: cd web && VITE_PORTAL=platform pnpm build:admin
      - run: cd web && VITE_PORTAL=tenant pnpm build:admin
      - run: cd web && pnpm build:uni:h5
      - run: cd web && pnpm build:uni:mp

  docker:
    needs: [backend]
    if: github.ref == 'refs/heads/main'
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: docker build -f deploy/Dockerfile -t ghcr.io/chongsheng-aigc/server:${{ github.sha }} .
      - run: docker push ghcr.io/chongsheng-aigc/server:${{ github.sha }}
```

| 触发 | 动作 |
| --- | --- |
| PR | lint + 单测 + 集成测试 + 构建 + 安全扫描 |
| main | 以上全部 + 镜像构建推送 + 部署 staging |
| tag `v*` | 生成 Release、CHANGELOG、镜像多架构、Helm Chart 打包 |
| 定时（每日） | 依赖漏洞扫描、E2E 全量回归、性能基线 |

## 7. 部署

### 7.1 Compose 服务清单

| 服务 | 镜像 | 说明 |
| --- | --- | --- |
| `nginx` | nginx:1.27-alpine | 静态资源 + API 反代 + SSE 配置 |
| `server` | chongsheng/server | `--role=all`，挂载 `data/`、`config/` |
| `postgres` | pgvector/pgvector:pg16 | 初始化扩展 `vector` `pg_trgm` |
| `redis` | redis:7-alpine | 持久化 AOF |
| `minio` | minio/minio | 对象存储 |
| `worker`（可选） | chongsheng/server | `--role=worker`，文档解析、生成任务、媒体处理与账单 |
| `scheduler`（可选） | chongsheng/server | `--role=scheduler` |

Nginx 关键配置：

```nginx
location /api/ {
    proxy_pass http://server:8080;
    proxy_http_version 1.1;
    proxy_set_header Connection '';
    proxy_buffering off;            # SSE 必须关闭缓冲
    proxy_cache off;
    proxy_read_timeout 300s;
    proxy_send_timeout 300s;
}
```

### 7.2 环境变量（关键项）

| 变量 | 必填 | 说明 |
| --- | --- | --- |
| `CS_ENV` | ✅ | `dev` / `staging` / `prod` |
| `CS_HTTP_ADDR` | ✅ | 默认 `:8080` |
| `CS_DB_DRIVER` / `CS_DB_DSN` | ✅ | `postgres` / `mysql` / `sqlite` |
| `CS_REDIS_ADDR` / `CS_REDIS_PASSWORD` | ✅ | - |
| `CS_JWT_SECRET` | ✅ | ≥ 32 字节随机串 |
| `CS_CRYPTO_MASTER_KEY` | ✅ | 32 字节 Base64，用于字段加密 |
| `CS_STORAGE_DRIVER` | ✅ | `local` / `minio` / `s3` |
| `CS_STORAGE_ENDPOINT` / `..._ACCESS_KEY` / `..._SECRET_KEY` | 按需 | - |
| `CS_VECTOR_DRIVER` | ✅ | `pgvector` / `qdrant` |
| `CS_PLUGIN_ENABLED` | ✅ | `true` 时启用插件宿主 |
| `CS_PLUGIN_PUBLIC_KEY` | 按需 | Ed25519 公钥（Base64） |
| `CS_MARKET_OFFICIAL_URL` | 按需 | 官方应用市场 Registry 地址 |
| `CS_MARKET_SITE_ID` / `CS_MARKET_SITE_LICENSE` | 按需 | 站点标识与授权码 |
| `CS_MEDIA_FFMPEG_PATH` | 按需 | FFmpeg 路径（未配置时跳过转码与抽帧） |
| `CS_MEDIA_MAX_CONCURRENCY` | 按需 | 媒体处理并发上限，默认 4 |
| `CS_AI_DEFAULT_MARKUP_RATE` | 按需 | 默认进件价加价率（成本 × (1 + r)），默认 0.2 |
| `CS_AI_PRICE_CACHE_TTL` | 按需 | 价目表缓存时长，默认 10m |
| `CS_TENANT_DEFAULT_CODE` | 按需 | 单租户私有化模式 |

### 7.3 K8s（Helm）

```text
deploy/helm/chongsheng/
├── Chart.yaml
├── values.yaml
├── templates/
│   ├── deployment-server.yaml
│   ├── deployment-worker.yaml
│   ├── cronjob-scheduler.yaml
│   ├── service.yaml
│   ├── ingress.yaml            # 需支持 SSE（proxy-buffering: off）
│   ├── configmap.yaml
│   ├── secret.yaml             # 引用外部 Secret
│   └── hpa.yaml
```

- 探针：`/api/healthz`（liveness）、`/api/readyz`（检查 DB/Redis）。
- 优雅退出：`terminationGracePeriodSeconds: 45`，SSE 连接排空。
- 资源建议：API 4C8G 起，worker 内存按文档解析并发调整。

### 7.4 备份与升级

| 项 | 策略 |
| --- | --- |
| 数据库 | 每日全量 + WAL 归档；独立库租户逐个备份 |
| 对象存储 | 桶版本化 + 跨区域同步（可选） |
| Redis | AOF + 每日 RDB（仅缓存，可丢） |
| 配置 | Git 管理非密配置；密钥走 Secret |
| 升级 | 先迁移（向后兼容）→ 滚动更新 → 观察 30 分钟 → 必要时回滚 |
| 回滚 | 镜像标签回退 + 迁移向前修复（不依赖 down 脚本） |

## 8. 版本与发布

| 项 | 规范 |
| --- | --- |
| 版本号 | SemVer；宿主 `1.x` 对应插件协议 v1 |
| 兼容承诺 | `1.x` 内 API 不破坏（仅新增字段）；破坏性变更升 `2.0` |
| LTS | 每个大版本提供至少 12 个月安全修复 |
| CHANGELOG | Keep a Changelog 格式，按 Added/Changed/Fixed/Security 分类 |
| 发布物 | 源码 tag、多架构镜像、Helm Chart、Compose 包、二进制（Windows/Linux/macOS） |
| 发布检查清单 | 见第 10 节 |

## 9. 开源治理

| 文档 | 内容 |
| --- | --- |
| `LICENSE` | MIT |
| `GOVERNANCE.md` | 维护者职责、提案（RFC）流程、版本发布决策 |
| `ROADMAP.md` | 与 [07-roadmap.md](./07-roadmap.md) 同步 |
| Issue 模板 | Bug（含环境/复现/日志）、Feature（含场景/方案）、Plugin（应用 ID/版本） |
| PR 模板 | 变更说明、影响范围、测试方式、截图、Checklist |
| 文档站 | VitePress：快速开始、部署、配置、API、插件开发、物料开发、FAQ |

**贡献流程**：Fork → 分支 → 提交（Signed-off-by）→ PR → CI 全绿 → 1 位维护者 Approve → Squash Merge。

**安全响应**：确认后 7 天内出补丁计划；高危漏洞先私密修复再披露，披露时同步 CVE 申请（如适用）。

## 10. 发布检查清单

- [ ] 全量测试通过（单测/集成/E2E/契约）
- [ ] 数据库迁移在空库与存量库均验证通过，且具备回滚方案
- [ ] 三种租户隔离模式各完成一次开户与核心链路验证
- [ ] 应用安装/升级/卸载在干净环境验证，无残留
- [ ] 装修发布/回滚在 H5 与小程序真机验证
- [ ] 生图 / 生视频 / 音频任务全链路、失败退款与内容审核验证
- [ ] 官方市场同步、授权、离线包导入验证
- [ ] 密钥、日志、接口响应无敏感信息泄漏
- [ ] 性能基线达标，SSE 并发压测通过
- [ ] 依赖漏洞扫描无高危，镜像扫描通过
- [ ] 文档、CHANGELOG、版本号、镜像标签一致
- [ ] 备份与恢复演练完成（至少一次从备份恢复）
- [ ] Demo 环境与一键部署脚本可用
