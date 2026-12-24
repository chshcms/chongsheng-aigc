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
7. 前端必须适配站点主题：颜色、背景、边框只用站点下发的 `--site-*` CSS 变量（可带兜底值），禁止写死十六进制色值，禁止假设浅色背景；交付前必须在亮色与暗夜黑主题下各检查一次文字与背景对比度。
8. 界面文案必须中英双语并跟随站点语言（`@cs/ui/i18n` 的 `locale` 或 `localStorage['cs-site-locale']`），禁止只写死中文文案。切换站点语言时界面文案必须**实时响应、无需刷新页面**：优先 import `@cs/ui/i18n` 的响应式 `locale`；若自行读取 `cs-site-locale`，必须监听宿主派发的 `window` 事件 `cs-site-locale-change`（可同时监听 `storage` 跨标签同步）并更新 Vue 响应式变量，禁止只在模块初始化 / `mount` 时读取一次语言或监听不存在的事件名（`scripts/verify.ps1` 会静态校验）。
9. 涉及模型选择时，直接使用 `/api/v1/client/ai/catalog?capability=<能力>` 返回的全部可用厂商与模型，只过滤禁用厂商（`enabled === false`）；禁止再按 `overridden === true`、模型是否声明支持图片/视频输入等前端自定义条件二次过滤（`overridden` 仅表示「内置目录被平台改过」，BYOK 厂商恒为 false，按它过滤会误杀可用模型）。每个选项必须同时显示厂商 LOGO（无 LOGO 用厂商首字占位）、模型名称、输入价格（如有）与输出价格。
10. 交付必须产出并汇报两个包，缺一不可：
    - `dist/<code>-<version>.zip`：运行包，可直接导入总后台完成上架；
    - `dist/<code>-<version>-src.zip`：源码包，根目录为 `<code>-source/`，含 `manifest.json`、`module.mjs`、`module.css`（可选）与 `backend/`（`go.mod`、`go.sum`、`cmd/<code>/main.go`）；不包含 `web/apps/<code>/` 前端源码，也不包含 `server/internal/plugin` 目录，用于提交上架审核 / 源码交付。
    版本规则：新建应用的初版 `version` 一律从 `1.0.0` 开始（不要用 `0.1.0`、`1.0`、日期等自定义起始版本）；首个正式发布前可用同一 `version` 重新打包；已提交上架或分发后再次改动需先提升 manifest `version`。只交源码或只构建不打包视为未完成。
11. 交付前必须通过 `scripts/verify.ps1`；验证失败不得声称完成。
12. 登录态必须显式处理：接口 401 与登录按钮统一走同一跳转逻辑，优先调用 `ctx.onAuthRequired`。Web 端（站点 / 租户后台 / 总后台）登录页为 `/login?redirect=<当前完整路径>`；手机端（uni H5 / APP / 小程序）登录页为 `/pages/login/index?redirect=<uni 路由>`，禁止跳 `/login`。需要登录才能使用的页面，未登录时必须显示登录按钮入口，不能只留空白或直接报错。
13. 任务结果、作品列表中的「查看大图 / 查看详情」必须跳转宿主资产详情页：调用 `ctx.openAssetDetail({ id, kind, title, url, cover, prompt, mime, taskId, createdAt, mine })`，禁止用 `window.open` 或 `<a target="_blank">` 直接打开原文件；仅当宿主未提供该能力时才允许回退到原文件。能取到资产 ID 时应先补齐 `id`，保证详情页的下载、删除可用。
14. 首屏样式必须先于挂载：有样式的插件必须在 `mount` 中先等待 `module.css` 注入完成，再 `createApp().mount()`；允许 `mount` 返回 `Promise<cleanup>`（宿主会 await 并保持加载态）。禁止先挂载再异步补样式，导致首屏无样式闪动。样式按 `ctx.app.code` 幂等注入（`style[data-app-css-<code>]`）；宿主已用 `<link data-cs-app="<code>">` 预加载时直接复用，不要重复 fetch。
15. 自定义下拉 / 浮层必须做方向自适应：展开前测量触发元素上下方的视口剩余空间，下方不足以容纳面板且上方更宽裕时向上展开，并设置 `max-height` + 内部滚动；禁止固定向下展开导致面板被视口裁切、必须滚动页面才能看到选项。
16. 应用需要租户后台管理能力（如模板、记录、配置的增删改查）时，必须通过 manifest `menus` 中 `admin: true` 的菜单声明后台管理页，不能混进站点菜单；前端按 `ctx.view`（菜单 key）渲染对应管理页，包含多个管理菜单时租户后台会自动在页面顶部生成 TAB；后台写接口必须叠加租户管理员校验（`p.UserType` 为 `member` / `platform_user`），不能只做登录校验。详见 `references/frontend-contract.md` 的「租户后台管理页」与 `references/sdk-api.md` 的「租户管理员判定」。

17. 「我的任务 / 作品」列表不得直接内嵌可播放的 `<video controls>` 或 `<audio controls>`：视频用首帧作为封面（`<video :src="\`${url}#t=0.1\`" preload="metadata" muted playsinline>` 或宿主缩略图），音频使用音频封面图 + 播放角标；点击统一走 `ctx.openAssetDetail` 打开详情页播放。列表卡片必须保持统一比例与紧凑尺寸，禁止单条占满整行或高度过大。详见 `references/frontend-contract.md` 的「任务 / 作品列表媒体展示」。

18. 扣点数的操作必须在落库前预检额度：创建任务、批次、订单等会扣点数的提交动作，先查会员额度与钱包余额（`GET /api/v1/client/billing/summary` + `POST /api/v1/client/billing/quote`，前端模板 `src/api.ts` 已提供 `checkPoints()`），额度不足时**不创建任何记录、不发起任务**，只弹窗提示「点数不足」并给出「去充值 / 取消」两个选择（`openRecharge()` 按终端打开 `/recharge`、`/pages/recharge/index` 或小程序原生充值页）。禁止先提交再靠失败记录、失败状态或报错文案体现余额不足。仅站点 C 端适用，租户后台 / 总后台没有点数概念。

19. 跳转内置页面必须交给宿主，插件内禁止自行跳 H5 地址：登录、资产/作品详情、充值、其他应用等一律通过 `ctx.onAuthRequired`、`ctx.openAssetDetail`、`openRecharge()` 等宿主能力完成；禁止 `window.location.href`、`window.open`、`<a href target="_blank">` 直接跳内置 H5 地址。小程序以 web-view 承载插件时，宿主会把 `uni.navigateTo / redirectTo / switchTab / reLaunch` 接管为小程序原生页面，插件不得绕过。详情类数据必须写进 URL 参数（如 `?id=&kind=&url=&title=&createdAt=&mine=`），不能只靠内存或 `sessionStorage` 传递，保证刷新、新标签页打开、小程序原生页打开都能还原。

20. 异步任务「生成中」的进度条不得长期停在 0% 或静止不动：后端没有实时进度时，前端必须基于任务已耗时做模拟进度，按「先快后慢」曲线推进（如 `95 * (1 - Math.exp(-elapsedSeconds / 20))`，定时器周期不超过 1 秒），真实进度更高时取真实值，未完成前上限封顶 95%；任务完成或失败后由真实结果 / 失败态替换进度条，并在卸载时清理定时器。

21. 严禁使用原生 JS 弹窗（`alert()`、`confirm()`、`prompt()`、`window.alert/confirm/prompt`）：包括删除确认、错误提示、普通告知等所有场景，必须使用应用内自定义弹窗组件（沿用站点 `--site-*` 主题变量、`modal-mask/modal` 样式，支持遮罩点击与 Esc 关闭、确认/取消按钮、危险操作红色主按钮），文案中英双语跟随站点语言；`scripts/verify.ps1` 会扫描前端源码，命中原生弹窗直接判定自检失败。

22. 调用 ffmpeg / ffprobe 等外部命令行工具时必须使用公共 SDK 的 `sdk.ResolveFFmpeg()` / `sdk.ResolveFFprobe()`（其他工具用 `sdk.ResolveExecutable(configKey, fallbackName)`），禁止硬编码 `exec.Command("ffmpeg", ...)`；路径优先级为环境变量（`CS_` 前缀，如 `CS_MEDIA_FFMPEG_PATH`）> 配置文件（如 `media.ffmpeg_path`）> 系统 PATH。读取其他配置项统一用 `sdk.ConfigString(key)`，禁止各应用重复实现配置文件加载逻辑。

23. 宿主布局与宽度必须 100% 适配，禁止给根容器 / 页头内层 / 主内容区设置固定 `max-width`（如 1180px、1440px）并 `margin: 0 auto` 居中：站点应用页 `/app/<code>` 的宿主 `.main` 已是全宽、无内边距，插件只需 `width: 100%; max-width: none` + 左右内边距（PC 24px / 移动 12px），否则宽屏出现左右大片留白（表现为「页面宽度不是 100%」）。租户后台宿主已提供返回栏、TAB、容器内边距与背景，插件根容器必须 `padding: 0; min-height: 0; background: transparent`，不要自建重复大标题 / 独立背景 / `min-height: 100vh`；插件内页头不得 `sticky` 吸顶（避免与站点 64px 顶栏叠压）。Teleport 到 `body` 的弹窗 / 自定义下拉必须带独立浮层 class 承载同一套 CSS 变量与公共样式，否则浮层内按钮、输入框、边框全部失样式。详见 `references/frontend-contract.md` 的「宿主布局与宽度适配」。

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
- 外部工具：需要 ffmpeg / ffprobe 时直接用 `sdk.ResolveFFmpeg()` / `sdk.ResolveFFprobe()` 获取路径，不要写死命令名；自定义配置项用 `sdk.ConfigString("your.key")`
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

实现界面时必须遵守：

- 主题：样式统一使用 `var(--site-bg)`、`var(--site-surface)`、`var(--site-surface-soft)`、`var(--site-ink)`、`var(--site-muted)`、`var(--site-line)`、`var(--site-brand)`，不要写死颜色；暗色主题由站点装修配色下发。
- 语言：文案走中英双语词条，跟随站点语言（`@cs/ui/i18n` 的 `locale`，存储键 `cs-site-locale`），不要在模板里只写死中文；切换语言必须实时更新界面、无需刷新——宿主切换时会派发 `window` 事件 `cs-site-locale-change`（`detail` 为 `'zh' | 'en'`），自定义 `t()` 必须基于 Vue 响应式的 `locale` ref 并在该事件（及 `storage`）中更新，不能缓存首次语言。
- 模型选择：调用 `/api/v1/client/ai/catalog?capability=<能力>` 后，直接展示返回的全部厂商与模型，仅过滤禁用厂商（`enabled === false`）；不要再按 `overridden === true` 或模型输入类型做二次过滤。选项展示厂商 LOGO、模型名、输入价格（如有）和输出价格。
- 默认模型优先：目录中带 `default: true` 的模型必须排在选项列表最前（跨厂商时同样置顶；用稳定排序保留其余模型的相对顺序），并作为初始选中值；没有 `default` 标记时回退该能力目录的第一个模型。不要只按厂商返回顺序渲染，也不要只用首个厂商的模型做默认值。
- 登录态：401 与登录按钮统一处理；Web 端跳 `/login?redirect=<当前路径>`，手机端（uni）跳 `/pages/login/index?redirect=<uni 路由>`；需要登录的页面未登录时展示登录按钮入口。参考 `references/frontend-contract.md` 的「登录态与 401 处理」。
- 首屏样式：`src/index.ts` 必须在 `mount` 里 `await ensureCss(ctx.app.code)` 后再创建 Vue 应用（模板已实现），样式按应用 code 幂等注入；不要先挂载再异步补样式。
- 下拉 / 浮层：自定义下拉按视口空间自动向上或向下展开（下方不足时向上），面板设置 `max-height` + 内部滚动，避免移动端被底部裁切或必须滚动整页。
- 后台管理页：有管理需求时，在同一个 `App.vue` 里按 `props.context.view`（管理菜单 key）分支渲染管理界面；站点页面与管理页共用同一份 `module.mjs`。管理页自包含（不依赖宿主 UI 组件库），样式变量在租户后台可能未注入，必须带兜底值。
- 布局与宽度：根容器、页头内层、主内容区一律 `width: 100%; max-width: none`，禁止固定 `max-width`（1440 / 1180 等）居中导致宽屏左右留白；站点应用页只加左右内边距（PC 24px、移动 12px）并 `overflow-x: clip`，页头不要吸顶；后台管理页去掉插件自身 `padding` / 背景 / `min-height: 100vh` 与重复页头，只渲染内容区；Teleport 到 `body` 的浮层要带独立 class 让 CSS 变量与按钮样式生效。参考 `references/frontend-contract.md` 的「宿主布局与宽度适配」。
- 点数：扣点数的提交动作先用 `checkPoints()` 预检，不足时弹窗「去充值 / 取消」且不落库，详见 `references/frontend-contract.md` 的「点数预检」。
- 跨端跳转：登录、详情、充值等只用宿主能力，详情数据写进 URL 参数，不自行跳 H5，详见「跨端跳转由宿主接管」。
- 弹窗：删除确认、错误提示等一律使用应用内自定义弹窗（跟随站点主题与中英文切换），禁止 `alert()`、`confirm()`、`prompt()` 等原生 JS 弹窗。

具体契约见 `references/frontend-contract.md`。

### Step 4 · 编写 manifest

编辑 `<root>/server/data/storage/apps/<code>/manifest.json`，按白名单填写：

- 必须：`code`、`name`、`version`、`runtime`；`runtime=process` 时必须有 `command`
- `version` 初版固定写 `1.0.0`（`csctl plugin new` 已默认生成），后续改动先升版本号再打包，不要沿用旧版本号覆盖
- 推荐：`menus`、`terminalHandlers`、`summary`、`icon`、`category`
- 有租户后台管理页时：在 `menus` 中追加 `admin: true` 的菜单（如 `{ "key": "templates", "title": "模板管理", "path": "/<code>/templates", "admin": true }`），站点侧边栏会自动跳过这些菜单，租户后台应用卡片会出现「管理」入口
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

### Step 7 · 打包（必做）

```powershell
powershell -ExecutionPolicy Bypass -File "<skill-dir>\scripts\pack.ps1" -Code <code> -Root "<root>"
```

输出 `dist/<code>-<version>.zip`，zip 根目录包含 `manifest.json`、可执行文件、`module.mjs`、`module.css`，可直接导入总后台提交上架。

同时必须产出源码包 `dist/<code>-<version>-src.zip`，根目录为 `<code>-source/`：

```text
<code>-source/
├── manifest.json            # 插件清单（必需）
├── module.mjs               # 前端 ESM 入口（有界面时必需）
├── module.css               # 前端样式（可选）
└── backend/                 # Go 后端源码
    ├── go.mod               # 必需
    ├── go.sum
    └── cmd/
        └── <code>/
            └── main.go      # package main（必需）
```

- 前端不交付源码，禁止把 `web/apps/<code>/` 打进源码包；`module.mjs` / `module.css` 直接取构建产物。
- 源码包**不要**连同 `server/internal/plugin` 目录一起打包（不需要附带 `plugin/sdk` 等框架公共包源码），只保留应用自身的 `cmd/<code>/` 后端源码。
- `backend/go.mod` 的 module 路径与主框架一致（`github.com/chongsheng-aigc/server`），在 `backend/` 执行 `go mod tidy` 补全依赖与 `go.sum` 后再打包。

- 版本处理：从未在总后台提交 / 上架过的包，可直接用同一 `version` 重新构建打包覆盖；已经提交上架或分发后再改动，必须先提升 manifest `version` 再打包，避免缓存与版本混淆。
- 没有这两个 zip 就不要声称任务完成；汇报时必须给出两个路径。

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
6. 若应用声明了 `admin: true` 的管理菜单：回到租户后台「应用列表」，应用卡片上会出现「管理」按钮，进入即可使用后台管理页（多个管理菜单自动显示顶部 TAB）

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
