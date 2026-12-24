# 交付前检查清单

`scripts/verify.ps1` 会自动检查下列项；这里列出人工复核重点。

## manifest

- [ ] `code`、`name`、`version` 与实际应用一致
- [ ] `runtime=process` 时 `command` 指向部署目录内的可执行文件
- [ ] `menus[].path` 以 `/` 开头，与前端路由一致
- [ ] 后台管理菜单已标 `admin: true`（站点侧边栏不出现这些菜单）
- [ ] `terminalHandlers` 覆盖 h5 / wap / mp-weixin / app
- [ ] 没有 `workDir`、`routePrefix`、`entryPath`

## 后端

- [ ] 入口为 `sdk.Run("<code>", ...)`
- [ ] 所有 model 的 `TableName()` 以 `ext_<code 下划线化>_` 开头
- [ ] C 端接口使用 `sdk.RequirePrincipal`，公共接口使用 `sdk.RequireTenant`
- [ ] 查询使用 `sdk.Scope` / `sdk.OwnerScope`
- [ ] 后台管理写接口叠加租户管理员判定（`UserType` 为 `member` / `platform_user`）
- [ ] 没有 import 框架业务 module
- [ ] `AutoMigrate` 在 `sdk.Run` 回调内调用
- [ ] `go build ./cmd/<code>` 零错误

## 前端

- [ ] `mount` 时调用 `setContext(ctx)`
- [ ] 有后台管理页时按 `ctx.view` 分支渲染，站点页与管理页共用同一 `module.mjs`
- [ ] 管理页样式变量带兜底值，不依赖宿主 UI 组件库
- [ ] `mount` 中先等待 `module.css` 注入完成，再创建并挂载 Vue 应用（允许返回 `Promise<cleanup>`）
- [ ] 样式按 `ctx.app.code` 幂等注入（`style[data-app-css-<code>]`），宿主已预加载 `link[data-cs-app]` 时复用
- [ ] 请求走 `/api/v1/client/plugins/<code>/proxy`
- [ ] 构建产出 `dist/module.mjs` + `dist/module.css`
- [ ] `vue` 已打包，未设 external

## 布局与宽度适配

- [ ] 站点页根容器、页头内层、主内容区均为 `width: 100%; max-width: none`，没有固定 `max-width`（1180 / 1440 等）居中造成的宽屏左右留白
- [ ] 站点页只在内容区保留左右内边距（PC 24px / 移动 12px），窄屏无横向滚动（宽表格有 `overflow-x: auto` 容器）
- [ ] 插件内页头不吸顶（不与站点 64px sticky 顶栏叠压），宽度撑满
- [ ] 后台管理页根容器 `padding: 0; min-height: 0; background: transparent`，没有自建重复标题 / 独立背景 / `min-height: 100vh`
- [ ] 后台表格、表单、弹窗宽度撑满宿主管理容器，两栏布局在窄容器下可折叠为单列
- [ ] Teleport 到 body 的弹窗 / 自定义下拉带独立浮层 class，内部按钮、输入框、边框与主题变量生效正常
- [ ] 在 1920 / 1440 / 768 / 375 宽度下分别检查前台与后台：无左右留白、无横向滚动、弹窗不溢出

## 主题与语言

- [ ] 颜色、背景、边框使用 `--site-*` 变量，没有写死十六进制色值
- [ ] 亮色主题下文字、边框、弹层清晰可读
- [ ] 暗夜黑主题下文字、边框、下拉/浮层没有白底白字或刺眼亮块
- [ ] 界面文案有中英两份，跟随站点语言（`cs-site-locale`）切换
- [ ] 在站点切换中 / 英文后，插件界面文案立即更新、无需刷新页面（使用响应式 `locale`，或监听 `cs-site-locale-change` 并更新 ref）
- [ ] 空状态、加载态、错误提示均已双语

## 登录态

- [ ] 统一请求封装在 401 时自动跳转登录（有 `ctx.onAuthRequired` 时优先调用）
- [ ] Web 端跳 `/login?redirect=<当前完整路径>`，登录页自身不重复跳转
- [ ] 手机端（uni H5 / APP / 小程序）跳 `/pages/login/index?redirect=<uni 路由>`，未硬编码 `/login`
- [ ] 需要登录的页面在未登录时显示说明文案 + 登录按钮入口
- [ ] 登录态判断兼容 `ctx.token` 与站点 / 租户 / 总后台三类 token 存储键

## 模型选择（涉及 AI 模型时）

- [ ] 目录接口使用 `/api/v1/client/ai/catalog?capability=<能力>`
- [ ] 直接使用目录接口返回的全部厂商与模型，仅过滤禁用厂商（`enabled === false`）
- [ ] 未按 `overridden === true` 或模型是否支持图片输入等条件二次过滤
- [ ] 选项显示厂商 LOGO（无则首字占位）和模型名称
- [ ] 选项显示输入价格（如有，文本/图片等）和输出价格
- [ ] 价格优先 `retailPrice`，为 0 时回退 `suggestPrice`
- [ ] 带 `default: true` 的模型在列表最前（跨厂商置顶）并作为初始选中；无 default 时回退该能力首个模型
- [ ] 无可用模型时有明确空状态提示

## 点数 / 计费

- [ ] 扣点数的提交动作（创建任务、批次、订单）在落库前先预检额度
- [ ] 预检同时考虑会员额度（按次/张）与钱包余额，额度够本次用量时不会误判为余额不足
- [ ] 不足时不创建任何记录、不发起任务，只弹窗「点数不足」+「去充值 / 取消」
- [ ] 「去充值」按终端打开充值页：站点 `/recharge`、uni `/pages/recharge/index`、小程序原生充值页
- [ ] 预检接口异常时不阻断下单（放行交给服务端兜底），但不得静默吞掉明确的余额不足

## 跨端跳转（小程序 web-view）

- [ ] 内置页面跳转统一走宿主能力（`ctx.openAssetDetail`、`openRecharge`、`ctx.onAuthRequired` 等）
- [ ] 没有用 `window.location.href`、`window.open`、`<a target="_blank">` 直跳内置 H5 地址
- [ ] 详情类跳转把数据写进 URL 参数，刷新 / 新标签页 / 小程序原生页打开都能还原
- [ ] 小程序 web-view 内 H5 的页面跳转由宿主接管为原生页，web-view 内 hash 不变化
- [ ] 未登录拦截在小程序里关闭当前 web-view 页再跳登录页（`redirectTo`），不是叠加一层

## 部署目录与交付包

- [ ] `server/data/storage/apps/<code>/manifest.json`
- [ ] `server/data/storage/apps/<code>/<code>[.exe]`
- [ ] `server/data/storage/apps/<code>/module.mjs`（有前端时）
- [ ] `server/data/storage/apps/<code>/module.css`（有样式时）
- [ ] 新建应用初版 manifest `version` 为 `1.0.0`（禁止从 `0.x` 或日期版本起步）
- [ ] manifest `version` 已按状态处理：从未提交上架可保持原版本；已提交上架或分发后再次改动必须提升
- [ ] 已执行 `scripts/pack.ps1` 生成 `dist/<code>-<version>.zip`，可导入总后台提交上架
- [ ] 已生成源码包 `dist/<code>-<version>-src.zip`（根目录 `<code>-source/`：`manifest.json`、`module.mjs`、`module.css` 与 `backend/`（`go.mod`、`go.sum`、`cmd/<code>/main.go`）；不含前端源码，也不包含 `server/internal/plugin` 目录）

## 体验

- [ ] 首次进入页面无样式闪动，宿主加载态保持到真正挂载完成
- [ ] 自定义下拉 / 浮层按视口空间自动向上或向下展开，不被视口底部裁切
- [ ] 选项较多时面板 `max-height` + 内部滚动，不需要滚动整个页面才能看到选项
- [ ] 空状态、加载态、错误提示齐全
- [ ] 删除确认、错误提示等所有弹窗均为应用内自定义弹窗（跟随 `--site-*` 主题与中英文），未使用原生 `alert/confirm/prompt`；`scripts/verify.ps1` 原生弹窗扫描通过
- [ ] 异步任务「生成中」进度条不会停在 0% 或静止：按耗时先快后慢推进，封顶 95%，完成后由真实结果替换
- [ ] 移动端可用，按钮不溢出
- [ ] 不依赖主框架未开放的接口
