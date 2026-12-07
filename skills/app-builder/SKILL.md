---
name: app-builder
description: Generate a shippable ChongshengAIGC app plugin from a feature description. Use when the user asks to create or scaffold an app for this framework. Do not use for framework core changes.
---

# 应用市场插件生成器

根据用户对功能的一句话描述，在本仓库生成一套可直接打包上架的插件应用：Go 子进程后端 + Vue 前端模块 + manifest + 构建产物 + zip 包。

## 适用范围

适用：

- “帮我做一个 xxx 应用/插件”
- “做一个团队待办、打卡、问卷、素材库、客户管理……”
- 给现有应用补充页面或数据模型

本技能生成 `runtime=process` 的子进程应用（绝大多数市场应用）。纯前端 `runtime=none` 应用参考 `docs/12-plugin-process-dev.md` 第 1 节，不在此技能范围内。

不适用：

- 修改 `server/internal` 框架核心、插件宿主、授权逻辑
- 修改 `web/packages` 公共包
- 只做线上运营配置，不产生新应用包

## 硬规则（违反即返工）

1. 只允许改三处：`server/cmd/<code>/`、`web/apps/<code>/`、`server/data/storage/apps/<code>/`。不得改框架与公共包。
2. 所有 GORM 表名必须以 `ext_<code 下划线化>_` 开头，例如 `todo-board` → `ext_todo_board_item`。
3. 后端入口必须是 `sdk.Run("<code>", register, autoMigrate...)`；需要登录的接口必须调用 `sdk.RequirePrincipal(c)`；租户数据必须用 `sdk.Scope` / `sdk.OwnerScope` 过滤。
4. 前端只能通过 `/api/v1/client/plugins/<code>/proxy/...` 调自身后端；AI 能力走 `/api/v1/client/ai/*`；禁止在插件里硬编码 AI Key。
5. manifest 只允许白名单字段，禁止写 `workDir`、`routePrefix`、`entryPath`，详见 `references/manifest-schema.md`。
6. 前端产物固定为 `module.mjs` + `module.css`；`vue` 必须打进包，不能设为 external。
7. 交付前必须通过 `scripts/verify.ps1`；验证失败不得声称完成。

## 工作流

下文用 `<root>` 表示框架仓库根目录，`<skill-dir>` 表示本技能目录（包含 SKILL.md）。

### Step -1 · 确认或安装框架

先运行预检，确认当前环境里已有 chongsheng-aigc 框架：

```powershell
powershell -ExecutionPolicy Bypass -File "<skill-dir>\scripts\prepare.ps1"
```

- 输出框架根目录 → 记为 `<root>`，继续下一步。
- 未找到框架 → 脚本自动从官方仓库 `https://gitee.com/chshcms/chongsheng-aigc.git` 克隆到当前目录下的 `chongsheng-aigc`，完成后输出 `<root>`，无需再询问仓库地址。

只有用户明确要求使用镜像或私有仓库时，才覆盖默认地址：

```powershell
powershell -ExecutionPolicy Bypass -File "<skill-dir>\scripts\prepare.ps1" -RepoUrl <git 地址> [-TargetDir <目录>]
```

也可设置环境变量 `CHONGSHENG_REPO_URL` 覆盖。脚本会 `git clone --depth 1`，并校验 `server/go.mod`、`server/internal/plugin/sdk/runtime.go`、`server/cmd/csctl`、`web/packages/plugin-contract` 四个标记。

规则：

- 默认使用官方 Gitee 仓库；只有用户明确给出其他地址时才覆盖。
- 克隆前确认目标目录为空，不要覆盖已有文件。
- 安装只负责拉取源码；Go / pnpm 依赖在首次构建时下载。
- 没有 git 时明确提示用户安装，不要尝试绕过。

### Step 0 · 提取需求

从描述中确定：`code`（小写字母/数字/连字符）、显示名、图标（Element Plus 图标名）、分类、一句话简介、数据实体、权限点、涉及终端。

能从描述推断的直接决定；只有关键项缺失（例如无法确定 code 或核心功能）时一次性追问，不要逐项确认。

### Step 1 · 生成后端骨架

在 `<root>` 下执行：

```powershell
cd <root>\server
go build -o bin\csctl.exe .\cmd\csctl
.\bin\csctl.exe plugin new <code>
```

产出：

- `<root>/server/cmd/<code>/main.go`（已含 `sdk.Run`、`/ping`、示例 model 与 `AutoMigrate`）
- `<root>/server/data/storage/apps/<code>/manifest.json`

### Step 2 · 实现后端

在 `<root>/server/cmd/<code>/main.go` 中实现业务：

- model：`TableName()` 返回 `ext_<code 下划线化>_xxx`，字段包含 `ID / TenantID / OwnerID / CreatedAt / UpdatedAt`
- 在 `sdk.Run` 的 `autoMigrate` 回调里 `AutoMigrate` 所有 model
- handler：先 `sdk.RequirePrincipal(c)`，再 `sdk.Scope(db, p)` 或 `sdk.OwnerScope(db, p)` 查询
- 路由分组由插件自己决定，宿主统一经 `/api/v1/client/plugins/<code>/proxy` 转发

完整 API 与示例见 `references/sdk-api.md`。

### Step 3 · 生成前端（有 UI 才做）

```powershell
$dst = "<root>\web\apps\<code>"
New-Item -ItemType Directory -Force -Path $dst | Out-Null
Copy-Item -Recurse -Force "<skill-dir>\assets\frontend\*" $dst
Get-ChildItem -Recurse -File $dst | ForEach-Object {
  $t = Get-Content $_.FullName -Raw
  $t = $t.Replace('__APP_CODE__', '<code>').Replace('__APP_NAME__', '<显示名>').Replace('__APP_TITLE__', '<标题>')
  [System.IO.File]::WriteAllText($_.FullName, $t)
}
```

随后按需求改写 `<root>/web/apps/<code>/src/App.vue`，`src/api.ts` 的 `request()` 已封装代理地址与 401 回调。

首次安装依赖：

```powershell
cd <root>\web
pnpm install
```

具体契约见 `references/frontend-contract.md`。

### Step 4 · 编写 manifest

编辑 `<root>/server/data/storage/apps/<code>/manifest.json`，按白名单填写：

- 必须：`code`、`name`、`version`、`runtime`；`runtime=process` 时必须有 `command`
- 推荐：`menus`、`terminalHandlers`、`summary`、`icon`、`category`
- 可省略：`entry`（导入时自动补 `/storage/apps/<code>/module.mjs`）、`healthPath`（默认 `/healthz`）、`timeoutSeconds`（默认 5）
- 没有前端时删除 `entry`；有前端时确保 `module.mjs` 会打进部署目录

字段说明与示例见 `references/manifest-schema.md`。

### Step 5 · 构建

```powershell
powershell -ExecutionPolicy Bypass -File "<skill-dir>\scripts\build.ps1" -Code <code> -Root "<root>"
```

脚本依次完成：编译 `csctl`、编译插件二进制、构建前端（若存在）、把 `module.mjs` / `module.css` 拷入部署目录。

### Step 6 · 自检

```powershell
powershell -ExecutionPolicy Bypass -File "<skill-dir>\scripts\verify.ps1" -Code <code> -Root "<root>"
```

检查 manifest 字段、表名前缀、鉴权调用、禁用依赖、产物完整性。任何 FAIL 都必须修复后重跑，直到通过。

### Step 7 · 打包

```powershell
powershell -ExecutionPolicy Bypass -File "<skill-dir>\scripts\pack.ps1" -Code <code> -Root "<root>"
```

输出 `dist/<code>-<version>.zip`，zip 根目录包含 `manifest.json`、可执行文件、`module.mjs`、`module.css`。

### Step 8 · 启动本地环境（刚安装框架或用户要求时）

```powershell
powershell -ExecutionPolicy Bypass -File "<skill-dir>\scripts\run.ps1" -Root "<root>"
```

脚本会安装依赖、执行迁移与演示数据初始化、启动后端和三个前端，等待端口就绪后输出地址。只启动后端加 `-SkipFrontend`；端口已占用时复用现有服务；日志在 `<root>/.run/`。

| 入口 | 地址 | 默认账号 |
| --- | --- | --- |
| 后端 API | http://127.0.0.1:8080/api | — |
| 总后台（平台） | http://localhost:5174 | admin / Admin@123456 |
| 租户后台 | http://localhost:5173 | 13800000000 / Admin@123456 |
| 站点 | http://localhost:5175 | 演示租户数据 |

停止：

```powershell
powershell -ExecutionPolicy Bypass -File "<skill-dir>\scripts\stop.ps1" -Root "<root>"
```

### Step 9 · 导入应用包并汇报

向用户说明时必须包含导入流程：

1. 打开总后台 http://localhost:5174，登录 `admin / Admin@123456`
2. 左侧「应用管理」→ 右上「导入应用包」→ 选择 `<root>/dist/<code>-<version>.zip` → 导入；导入后即为已上架状态
3. 打开租户后台 http://localhost:5173，登录 `13800000000 / Admin@123456`
4. 左侧「应用市场」→ 找到该应用 → 点击「安装」→ 填写配置 → 保存
5. 打开站点 http://localhost:5175，刷新后即可在菜单中看到该应用

同时汇报：

- 应用 `code` 与已实现功能
- 数据表清单（`ext_*`）
- 可导入总后台的 zip 产物路径
- 自检结果
- 本地服务地址；如果启动了服务，附上停止命令

## 参考

- `references/manifest-schema.md` — manifest 字段白名单与默认值
- `references/sdk-api.md` — 后端 SDK 与鉴权/隔离写法
- `references/frontend-contract.md` — 前端挂载契约与构建配置
- `references/qa-checklist.md` — 交付前人工检查项
- 仓库完整教程：`docs/12-plugin-process-dev.md`
