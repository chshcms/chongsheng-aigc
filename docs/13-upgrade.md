# 手动更新指南

崇胜AIGC 的系统更新页只负责读取仓库 `version.go` 判断是否有新版本、展示更新说明并跳转仓库，**不会自动下载或覆盖程序文件**。由于每个人的安装路径、前后端部署方式和服务器数量不同，版本升级统一由部署者拉取源码、重新编译并手动更新。

本文以源码部署（直接编译运行）为主，同时给出 Docker Compose 部署的更新步骤。

## 1. 更新前准备

1. 记录当前版本与提交号，便于回滚：

   ```bash
   cd <项目目录>
   git rev-parse HEAD
   ```

   当前版本可在总后台「系统更新」页查看，或直接看 `server/internal/version/version.go`。

2. 确认构建环境：Go 1.26+；需要重新构建前端时还需 Node.js 20+（推荐 22）与 pnpm 10+。

3. **先备份再更新**。数据库结构和应用数据一旦写入新版本，回退会受迁移影响：

   ```bash
   # 默认 SQLite（先停止后端，避免写入中备份）
   powershell -ExecutionPolicy Bypass -File deploy/scripts/backup.ps1

   # PostgreSQL
   pg_dump -Fc -h <host> -U <user> -d <dbname> -f backup-$(date +%Y%m%d-%H%M%S).dump

   # MySQL
   mysqldump -h <host> -u <user> -p --single-transaction <dbname> > backup-$(date +%Y%m%d-%H%M%S).sql
   ```

   使用对象存储（MinIO / S3）时，同时确认桶数据已有备份或版本保留；`server/data/storage` 目录建议一并备份。

4. 检查本地是否有未提交改动或自建插件代码，先提交或另存，避免 `git pull` 冲突或覆盖。

## 2. 拉取最新源码

```bash
cd <项目目录>
git status
git pull origin master
```

若存在本地修改，先处理冲突再继续。插件应用源码（`server/cmd/<code>`）和部署目录（`server/data/storage/apps/<code>`）可能被 `.gitignore` 忽略，不在框架仓库内，需要按第 5 节单独更新。

## 3. 更新后端

```bash
cd server
go mod download
go build -trimpath -ldflags "-s -w" -o bin/server ./cmd/server
```

数据库迁移有两种方式（取决于 `CS_AUTO_MIGRATE`）：

- `CS_AUTO_MIGRATE=true`（默认）：后端启动时自动执行尚未应用的迁移。
- 关闭了自动迁移时，先手动迁移再启动：

  ```bash
  cd server
  go run ./cmd/csctl migrate --all
  ```

升级步骤：

1. 停止正在运行的后端进程（systemd、Supervisor、nohup 或手动启动的进程）。
2. 用新编译的二进制替换旧文件。**不要直接覆盖正在运行的程序**，Windows 下会因文件占用失败，其他系统也建议先停后换。
3. 启动后端并观察日志：

   ```bash
   ./bin/server --role=all
   ```

   生产环境使用 systemd 等托管时，替换二进制后执行重启，例如 `systemctl restart chongsheng-server`。

## 4. 更新前端

前端若与后端分离部署（独立 Nginx、CDN 或多台服务器），需要重新构建并替换静态资源：

```bash
cd web
pnpm install
pnpm build:platform   # 平台总后台 → web/apps/platform/dist/platform
pnpm build:tenant     # 租户后台   → web/apps/admin/dist/tenant
pnpm build:site       # 站点       → web/apps/site/dist/site
```

按实际部署的端分别执行即可，然后将 `dist` 下的对应产物同步到 Nginx 静态目录（例如 `/usr/share/nginx/html/platform`、`/tenant`、站点目录）。替换后刷新浏览器缓存，确认加载的是新版本资源。

移动端 `web/apps/uni` 如需更新，用 HBuilderX 重新发行对应端；`config.local.uts` 不会被 Git 跟踪，升级后保留原有配置。

## 5. 更新插件应用

插件应用与框架主程序分开更新：

- **应用市场安装的应用**：在平台总后台「应用管理」点击「检查更新」→「升级」，更新应用登记信息与版本。随后到「插件实例」页对相关应用执行「重启」，或直接重启后端，让新版本插件子进程生效。
- **自研 / 私有插件**：将新版本的 `manifest.json`、`module.mjs`、`module.css` 与编译好的 `<code>` 可执行文件覆盖到
  `server/data/storage/apps/<code>/`，确认版本号与清单一致后，在「插件实例」页重启该应用。
- **源码包更新**：从 `dist/源码包/<code>-<version>-src.zip` 获取源码，在 `server` 下执行 `go build ./cmd/<code>` 编译，再替换部署目录中的可执行文件。版本号必须与 `manifest.json` 一致。
- **外部工具配置确认**：短漫剧、一键出海、爆款复刻等应用通过 `CS_MEDIA_FFMPEG_PATH` / `CS_MEDIA_FFPROBE_PATH`、配置文件 `media.ffmpeg_path` / `media.ffprobe_path` 或系统 PATH 解析 `ffmpeg` / `ffprobe`，更新后可到应用前台跑一次最短流程确认工具可用。

插件版本升级后如出现旧进程残留，可在「插件实例」页先「停止」再「启动」；仍异常时重启后端。

## 6. 更新后验证

1. 健康检查：

   ```bash
   curl http://127.0.0.1:8080/api/healthz
   curl http://127.0.0.1:8080/api/readyz
   ```

2. 登录平台总后台，打开「系统更新」页，确认当前版本已变为新版本；「提交记录」可看到最新提交。
3. 打开「应用管理」「应用市场」「插件实例」，确认版本号、安装状态与插件运行状态正常。
4. 用租户账号 / 前台账号登录一次，打开核心页面与至少一个 AI 应用，确认接口和资源加载正常。
5. 可选执行接口冒烟（需后端运行并已初始化数据，见[发布验证](./11-release-verification.md)）：

   ```bash
   node e2e/api-smoke.mjs
   ```

## 7. 回滚

更新失败或功能异常时按以下顺序回退：

1. 停止后端（以及需要回退的插件进程）。
2. 恢复更新前的数据库与 `storage`：

   ```bash
   # SQLite
   powershell -ExecutionPolicy Bypass -File deploy/scripts/restore.ps1 -Archive backups\<备份文件>.zip -Force

   # PostgreSQL
   pg_restore -h <host> -U <user> -d <dbname> --clean --if-exists <备份文件>.dump

   # MySQL
   mysql -h <host> -u <user> -p <dbname> < <备份文件>.sql
   ```

3. 切回旧代码并重新编译前后端：

   ```bash
   git checkout <更新前的 commit>
   cd server && go build -trimpath -ldflags "-s -w" -o bin/server ./cmd/server
   cd ../web && pnpm install && pnpm build:platform && pnpm build:tenant
   ```

   将旧前端产物同步回静态目录；插件可执行文件也需同步切回旧版本。

4. 启动服务并检查健康接口，确认版本与核心功能恢复。

> 数据库迁移设计要求向后兼容，但回滚仍必须恢复配套备份，不能只回退程序文件。

## 8. Docker Compose 部署更新

```bash
cd <项目目录>
git pull origin master

# 先备份数据库/数据卷，再重建镜像并滚动启动
docker compose build server nginx
docker compose up -d
docker compose logs -f server
```

也可使用一键部署脚本（首次会构建镜像，已有镜像可加 `-NoBuild` 仅重启）：

```bash
powershell -ExecutionPolicy Bypass -File deploy/scripts/deploy.ps1
powershell -ExecutionPolicy Bypass -File deploy/scripts/deploy.ps1 -NoBuild
```

说明：

- 数据保存在 Compose 数据卷中，重建镜像不会清空数据库与存储，但仍建议升级前备份。
- 容器内运行的后端会自动执行迁移（`CS_AUTO_MIGRATE=true`），启动后等待 `/api/healthz` 返回正常再验证业务。
- 若调整了 `nginx` 静态资源或构建配置，需同时重建 `nginx` 镜像，避免只更新后端而前端仍是旧资源。

## 9. 常见问题

- **为什么系统更新页不能一键更新？** 安装路径不固定、可能多机部署或前后端/CDN 分离，宿主无法可靠地定位并覆盖所有运行文件；统一手动更新更稳妥。
- **只更新了后端，前端要不要一起更新？** 1.x 内接口向后兼容，但正式升级建议前后端同步构建，避免界面缺少新功能或提示文案不一致。
- **多台服务器怎么更新？** 每台机器或每个静态资源目录都要各自拉取、构建、重启；可结合脚本或 CI/CD 统一发布，避免遗漏节点。
- **插件为什么没跟着变版本？** 插件应用独立于框架仓库，需要单独升级或替换部署目录中的文件，并在「插件实例」页重启。
- **Docker 部署如何确认当前版本？** 登录总后台「系统更新」页查看，或执行 `docker compose exec server /app/server version`。
