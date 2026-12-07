# 发布验证手册

本文档汇总 P8 阶段的自动化验证资产、实际执行结果与发布前演练步骤。**所有数字均来自本机实测；未执行的项明确标注「待执行」**。

- 实测日期：2026-11-18
- 实测环境：Windows + PowerShell 5.1，Go 1.26.3，Node.js v24.15.0
- 后端：`http://127.0.0.1:8080`（SQLite，`server/data/chongsheng.db`，已执行 `csctl seed --demo`）

## 1. 前置条件

```powershell
cd server
go run ./cmd/server
```

演示账号（见 `docs/09-quickstart.md`）：

| 入口 | 账号 | 密码 |
| --- | --- | --- |
| 平台后台 | `admin` | `Admin@123456` |
| 演示租户 `demo` | `13800000000` | `Admin@123456` |

验证健康检查与指标：

```powershell
Invoke-RestMethod http://127.0.0.1:8080/api/healthz
Invoke-RestMethod http://127.0.0.1:8080/api/metrics
```

## 2. API 冒烟测试（E2E）

脚本：`e2e/api-smoke.mjs`（Node 18+，零依赖，仅使用全局 `fetch`）。

```powershell
node e2e/api-smoke.mjs
# 自定义环境
$env:CS_BASE_URL = 'http://127.0.0.1:8080'
$env:CS_TENANT_CODE = 'demo'
$env:CS_ADMIN_USER = 'admin'
$env:CS_ADMIN_PASSWORD = 'Admin@123456'
$env:CS_TENANT_PHONE = '13800000000'
node e2e/api-smoke.mjs
```

覆盖用例（顺序执行，任一失败退出码为 1）：

1. `GET /api/healthz` 返回 200 且 `status=ok`
2. `POST /api/v1/platform/auth/login` 平台登录，取 `data.accessToken`
3. 平台 token 读取 `GET /api/v1/platform/tenants` 与 `GET /api/v1/platform/apps`
4. `POST /api/v1/admin/auth/login` 租户登录（请求头 `X-Tenant-Code`）
5. `GET /api/v1/admin/decoration/pages` 列表 + `GET /api/v1/admin/decoration/pages/:id` 详情
6. `GET /api/v1/client/site/pages` 公开页面列表（无需 token，需 `X-Tenant-Code`）
7. `GET /api/v1/admin/apps/market` 应用市场
8. `GET /api/metrics` 返回 200
9. 负向断言：不带 token 访问受保护接口，返回 401 或非 0 业务码

**本次实测结果：9/9 通过**（`healthz`、平台登录、平台租户/应用、租户登录、装修列表与详情、公开页面、应用市场、指标、未授权负向）。

> 说明：登录接口限流为 10 次/分钟，频繁重复执行脚本时请间隔等待，避免触发 429。

## 2.1 浏览器 E2E（Playwright）

配置：`web/playwright.config.ts`；用例：`web/e2e/browser/site.spec.ts`、`web/e2e/browser/admin.spec.ts`。

```powershell
cd web
pnpm install
pnpm test:e2e:install   # 首次安装 Chromium
pnpm test:e2e
```

- `site` 项目：打开 `/?site=demo`，校验顶栏与首页内容可见、无 `pageerror`，并校验公开页面接口可用。
- `admin` 项目：租户登录（站点编码 / 账号 / 密码）→ 跳转 `/dashboard` → 打开 `/decoration` 校验「页面装修」与「新建页面」；未登录访问 `/decoration` 自动跳转 `/login`。
- 可覆盖的环境变量：`E2E_TENANT_CODE`、`E2E_TENANT_PHONE`、`E2E_TENANT_PASSWORD`、`E2E_SITE_CODE`、`E2E_ADMIN_URL`、`E2E_SITE_URL`。
- Playwright 会按需启动 admin（5173）与 site（5175）开发服务器，后端需先运行在 8080。

**本次实测：4/4 通过（站点首页渲染、公开页面接口、租户登录并进入页面装修、未登录跳转），耗时约 16.5s。**

## 3. k6 性能冒烟

脚本：`deploy/k6/smoke.js`。

- 场景：`constant-vus`，10 VUs，持续 30s
- 请求权重：`healthz` 2、公开页面列表 3、公开页面详情（`home`）3、`metrics` 2
- 阈值：`http_req_failed: rate<0.01`、`http_req_duration: p95<500ms`
- Checks：状态码 200、响应体非空

前置条件：

- 安装 k6（三选一）：`winget install k6`、`choco install k6`，或从 <https://k6.io/docs/get-started/installation/> 下载二进制
- 目标租户已发布首页（`home`），否则公开页面详情返回 404，会拉高失败率
- 本机未安装 k6 时可用 `node --check deploy/k6/smoke.js` 做语法校验

运行：

```powershell
k6 run deploy/k6/smoke.js
$env:BASE_URL = 'http://127.0.0.1:8080'; $env:TENANT_CODE = 'demo'; k6 run deploy/k6/smoke.js
```

**本次实测：`node --check` 语法通过；k6 压测结果待执行（本机未安装 k6，未编造性能数据）。**

## 4. 后端覆盖率

脚本：`deploy/scripts/coverage.ps1`，在 `server` 目录执行：

```powershell
powershell -ExecutionPolicy Bypass -File deploy/scripts/coverage.ps1
powershell -ExecutionPolicy Bypass -File deploy/scripts/coverage.ps1 -Min 80
```

行为：

- 执行 `go test -coverprofile coverage.out ./internal/...`
- 用 `go tool cover -func coverage.out` 解析 `total` 百分比（不伪造结果）
- 生成 `server/coverage.html`
- 低于 `-Min`（默认 70）时输出 WARN 并以退出码 1 结束

**本次实测：总覆盖率 80.7%（阈值 70%，达标）；报告位于 `server/coverage.html`。主要包：ai 79.5%、billing 74.3%、iam 80.3%、app 85.9%、plugin 92.4%、bootstrap 84.6%、decoration 88.9%、tenant 86.8%、user 90.1%、notice 86.9%、knowledge 87.3%、vectorstore 85.1%、middleware 93.6%。**

## 5. 备份与恢复演练

脚本：

- `deploy/scripts/backup.ps1`
- `deploy/scripts/restore.ps1`

默认仓库根取脚本上级的上级；可用 `-Root` 覆盖。备份内容为 `server/data/chongsheng.db`（含 `-wal`/`-shm`）与 `server/data/storage`，输出到 `backups/backup-yyyyMMdd-HHmmss.zip`。

演练步骤：

```powershell
# 1. 停止后端，确保 SQLite 与 storage 不再写入
# 2. 备份
powershell -ExecutionPolicy Bypass -File deploy/scripts/backup.ps1

# 3. 确认归档生成
Get-ChildItem backups

# 4. 恢复（当前库会先另存为 chongsheng.db.bak-yyyyMMdd-HHmmss）
powershell -ExecutionPolicy Bypass -File deploy/scripts/restore.ps1 -Archive backups\backup-yyyyMMdd-HHmmss.zip -Force

# 5. 启动后端并验证
cd server; go run ./cmd/server
Invoke-RestMethod http://127.0.0.1:8080/api/healthz
node e2e/api-smoke.mjs
```

说明：

- 交互环境执行 `restore.ps1` 时会要求输入 `yes` 确认；非交互环境必须显式加 `-Force`，否则退出码为 2
- 数据路径缺失时 `backup.ps1` 会明确报错并以非 0 退出
- **本次实测：已在停止后端后完成完整演练。`backup.ps1` 生成 `backups/backup-20261118-152143.zip`（0.63 MB）；`restore.ps1 -Archive ... -Force` 将当前库另存为 `server/data/chongsheng.db.bak-20261118-152259` 后恢复成功；重启后端 `GET /api/healthz` 返回 `status=ok`，`node e2e/api-smoke.mjs` 再次 9/9 通过。**

## 6. 三种租户隔离模式开户验证

命令来自 `server/cmd/csctl/main.go`：

```powershell
cd server

# shared（共享库）
go run ./cmd/csctl tenant create --code=demo-shared --name=共享隔离验证 --ai-mode=platform --isolation-mode=shared --admin-phone=13900000001 --admin-password=Admin@123456

# schema（独立 Schema；SQLite 下使用独立库文件）
go run ./cmd/csctl tenant create --code=demo-schema --name=Schema隔离验证 --ai-mode=platform --isolation-mode=schema --admin-phone=13900000002 --admin-password=Admin@123456

# database（独立数据库；SQLite 下生成 data/tenants/<code>.db）
go run ./cmd/csctl tenant create --code=demo-database --name=数据库隔离验证 --ai-mode=platform --isolation-mode=database --admin-phone=13900000003 --admin-password=Admin@123456
```

每个租户创建后按同一套核心链路验证（将 `<code>` 与手机号替换为实际值）：

```powershell
# 1. 租户管理员登录
$body = '{"identifier":"1390000000X","password":"Admin@123456"}'
$login = Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8080/api/v1/admin/auth/login `
  -Headers @{'X-Tenant-Code'='<code>'} -ContentType 'application/json' -Body $body
$h = @{ 'Authorization' = "Bearer $($login.data.accessToken)"; 'X-Tenant-Code' = '<code>' }

# 2. 装修页面可读（首次访问会初始化默认页面）
Invoke-RestMethod -Uri http://127.0.0.1:8080/api/v1/admin/decoration/pages -Headers $h

# 3. 应用市场可读
Invoke-RestMethod -Uri http://127.0.0.1:8080/api/v1/admin/apps/market -Headers $h

# 4. 公开站点接口可用（无需 token）
Invoke-RestMethod -Uri http://127.0.0.1:8080/api/v1/client/site/pages -Headers @{'X-Tenant-Code'='<code>'}
```

**本次实测：`demo` 租户（`shared`，由 `csctl seed --demo` 创建）登录、装修页面、公开页面、应用市场均通过（含在 E2E 9/9 中）。`schema` 与 `database` 模式已实际开户：`demo-schema`（`isolationMode=schema`、`schemaName=t_demo_schema`）与 `demo-database`（`isolationMode=database`）均返回 `status=active`，并在 `server/data/tenants/` 下生成独立库文件 `t_demo_schema.db`、`demo-database.db`；两者 `GET /api/v1/client/site/pages`（`X-Tenant-Code` 分别为对应编码）均返回 200。**

## 7. 安全扫描建议

发布前建议执行（标注「待执行」的项本次未执行）：

```powershell
# Go 静态检查
cd server
go vet ./...

# Go 依赖漏洞扫描
go install golang.org/x/vuln/cmd/govulncheck@latest
govulncheck ./...

# 前端依赖审计
cd web
pnpm audit
```

建议将 `go vet ./...`、`govulncheck ./...`、`pnpm audit` 纳入 CI 或发布检查清单；高危项修复后再发布。

**本次实测：`go vet ./...` 通过；`pnpm audit --prod` 无已知漏洞；`govulncheck ./...` 已将业务依赖（`golang-jwt/jwt` v5.2.2、`pgx` v5.9.2、`go-redis` v9.7.3、`x/net` v0.60.0、`x/text` v0.42.0）升级至修复版本，剩余 21 项均来自 Go 1.26.3 标准库（`net/http`、`crypto/tls` 等），需将工具链升级到 Go 1.26.11 后消除。**

## 8. 本次实测汇总

| 项目 | 结果 |
| --- | --- |
| `e2e/api-smoke.mjs` | 9/9 通过 |
| `web` Playwright 浏览器 E2E | 4/4 通过（16.5s） |
| `deploy/k6/smoke.js` | 语法校验通过；压测待执行（本机未安装 k6） |
| `deploy/scripts/coverage.ps1` | 总覆盖率 80.7%，达标（阈值 70%） |
| `deploy/scripts/backup.ps1` / `restore.ps1` | 备份与完整恢复演练均通过，恢复后 healthz 与 E2E 9/9 正常 |
| `deploy/scripts/deploy.ps1` | 语法校验通过；需 Docker 环境实测（本机未安装 Docker） |
| 隔离模式 | `shared`（demo）、`schema`（demo-schema）、`database`（demo-database）均已实际开户并验证 |
| 安全扫描 | `go vet ./...` 通过；`pnpm audit` 无已知漏洞；`govulncheck` 业务依赖已修复，剩余 21 项为 Go 1.26.3 标准库问题（升级到 Go 1.26.11 可消除） |

## 9. 一键部署（Docker Compose）

```powershell
# 首次部署（自动复制 .env.example → .env 并构建镜像）
powershell -ExecutionPolicy Bypass -File deploy/scripts/deploy.ps1

# 已构建过镜像，仅重启
powershell -ExecutionPolicy Bypass -File deploy/scripts/deploy.ps1 -NoBuild

# 指定仓库根目录
powershell -ExecutionPolicy Bypass -File deploy/scripts/deploy.ps1 -Root G:\goweb\chongsheng-aigc
```

脚本会等待 `http://127.0.0.1:8080/api/healthz` 返回 `ok` 后退出；超时会提示执行 `docker compose logs server` 排查。

