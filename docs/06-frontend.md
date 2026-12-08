# 06 · 前端工程（后台 + 用户端）

## 1. Monorepo 结构

```text
web/                                    # pnpm workspace
├── pnpm-workspace.yaml
├── turbo.json
├── package.json                        # 根脚本：dev/build/lint/test
├── apps/
│   ├── admin/                          # 总后台 + 租户后台（双入口构建）
│   └── uni/                            # 用户端 uni-app x（H5 / 小程序 / App 预留）
└── packages/
    ├── ui/                             # 中后台基础组件（@cs/ui）
    ├── api-sdk/                        # OpenAPI 生成的请求层与类型（@cs/api-sdk）
    ├── shared/                         # 常量、权限码、工具、i18n（@cs/shared）
    ├── page-schema/                    # Schema 类型、校验、表达式求值（@cs/page-schema）
    ├── page-designer/                  # 装修器（@cs/page-designer）
    ├── page-renderer-vue/              # H5/PC 渲染器（@cs/page-renderer-vue）
    ├── plugin-runtime/                 # 前端插件加载器（@cs/plugin-runtime）
    ├── uni-ui/                         # 用户端 uvue 兼容组件库（@cs/uni-ui）
    └── uni-materials/                  # 用户端装修物料（@cs/uni-materials）
```

**依赖规则**：`apps/*` 可依赖 `packages/*`；`packages/*` 之间只允许单向依赖（`shared` ← `api-sdk` ← 业务包；`page-schema` ← `page-designer`/`page-renderer`）；禁止循环依赖（`dependency-cruiser` 校验）。

### 1.1 根脚本

```json
{
  "scripts": {
    "dev:admin": "pnpm --filter @cs/admin dev",
    "dev:uni:h5": "pnpm --filter @cs/uni dev:h5",
    "build:admin": "pnpm --filter @cs/admin build",
    "build:uni:h5": "pnpm --filter @cs/uni build:h5",
    "build:uni:mp": "pnpm --filter @cs/uni build:mp-weixin",
    "lint": "turbo run lint",
    "test": "turbo run test",
    "typecheck": "turbo run typecheck",
    "gen:api": "openapi-generator-cli generate -i ../server/api/openapi.yaml -g typescript-axios -o packages/api-sdk/src/generated"
  }
}
```

---

## 2. 后台工程（`apps/admin`）

### 2.1 目录结构

```text
apps/admin/
├── index.html
├── vite.config.ts                 # 双入口：VITE_PORTAL=platform|tenant
├── src/
│   ├── main.ts
│   ├── App.vue
│   ├── layouts/
│   │   ├── DefaultLayout.vue      # 侧边栏 + 顶栏 + 标签页 + 面包屑
│   │   └── BlankLayout.vue
│   ├── router/
│   │   ├── index.ts               # 静态路由（登录/错误页）
│   │   ├── dynamic.ts             # 后端菜单 → 路由转换
│   │   └── guard.ts               # 登录态、租户、权限、标题
│   ├── store/
│   │   ├── user.ts                # 身份、权限码、数据权限
│   │   ├── tenant.ts              # 租户信息（platform 模式下为当前代管租户）
│   │   ├── menu.ts                # 菜单树与标签页
│   │   └── app.ts                 # 主题、语言、布局设置
│   ├── api/                       # 模块化 API 封装（复用 @cs/api-sdk）
│   ├── views/
│   │   ├── platform/              # 总后台：租户、套餐、应用池、平台模型、监控
│   │   ├── tenant/                # 租户后台：AI、创作中心、知识库、应用市场、装修、成员
│   │   ├── system/                # 通用：登录、个人中心、404
│   │   └── apps/                  # 插件页面挂载点（动态路由）
│   ├── components/
│   ├── directives/perm.ts
│   └── styles/
└── .env.platform / .env.tenant
```

### 2.2 双入口构建

| 项 | 说明 |
| --- | --- |
| 入口差异 | `VITE_PORTAL=platform` 时注册平台路由与菜单，登录走 `/platform/auth/login`；`tenant` 走 `/admin/auth/login` |
| 构建产物 | `dist/platform`、`dist/tenant` 两套静态资源，可同域不同路径或独立域名部署 |
| 共享代码 | 布局、组件、请求层 100% 复用；差异集中在路由表、菜单、品牌文案 |
| 环境变量 | `VITE_API_BASE`、`VITE_PORTAL`、`VITE_APP_TITLE`、`VITE_CDN_BASE`、`VITE_SENTRY_DSN`（可选） |

```ts
// vite.config.ts（节选）
export default defineConfig(() => {
  const portal = process.env.VITE_PORTAL || 'tenant'
  return {
    build: { outDir: `dist/${portal}`, sourcemap: false },
    define: { __PORTAL__: JSON.stringify(portal) }
  }
})
```

### 2.3 路由与菜单（后端驱动）

```ts
// router/guard.ts
router.beforeEach(async (to) => {
  const user = useUserStore()
  if (to.meta.public) return true
  if (!user.token) return { path: loginPath(), query: { redirect: to.fullPath } }

  if (!user.loaded) {
    await user.fetchProfile()             // 身份 + 权限码 + 数据权限
    const menus = await user.fetchMenus() // 后端按权限过滤
    const routes = buildRoutes(menus)     // 菜单 → 路由（component 映射 views）
    routes.forEach(r => router.addRoute(r))
    useMenuStore().setMenus(menus)
    return { ...to, replace: true }
  }

  if (to.meta.perm && !user.hasPerm(to.meta.perm)) return { path: '/403' }
  return true
})
```

- 菜单字段：`key` `title` `icon` `path` `component` `children` `perm` `type`(menu/iframe/link/app)。
- 插件菜单由 `/api/v1/admin/menus` 一并返回，`component` 指向插件注册的路由名，由 `plugin-runtime` 解析。
- 标签页（多页签）与侧边栏均由菜单树生成，支持固定/收藏（本地存储）。

### 2.4 请求层

```ts
// packages/api-sdk/src/request.ts
const http = axios.create({ baseURL: import.meta.env.VITE_API_BASE, timeout: 30000 })

http.interceptors.request.use(cfg => {
  const token = useUserStore().token
  if (token) cfg.headers.Authorization = `Bearer ${token}`
  cfg.headers['X-Client'] = __PORTAL__ === 'platform' ? 'platform' : 'admin'
  cfg.headers['X-Request-Id'] = crypto.randomUUID()
  return cfg
})

http.interceptors.response.use(
  res => {
    const body = res.data
    if (body.code === 0) return body.data
    if (body.code === 10401) { useUserStore().logout(); router.push(loginPath()); }
    ElMessage.error(body.message || '请求失败')
    return Promise.reject(new ApiError(body.code, body.message, body.traceId))
  },
  err => {
    if (err.response?.status === 429) ElMessage.warning('操作过于频繁，请稍后再试')
    else if (!err.response) ElMessage.error('网络异常，请检查网络')
    return Promise.reject(err)
  }
)
```

- 取消重复请求：同 `method + url + params` 在 500ms 内只保留最后一次。
- 错误提示统一在拦截器；页面可通过 `{ silent: true }` 配置自行处理。
- SSE 不走 axios，使用 `fetch` + `ReadableStream`（后台调试对话用）。

### 2.5 权限控制

```ts
// directives/perm.ts
app.directive('perm', {
  mounted(el, binding) {
    const { value, modifiers } = binding
    const ok = useUserStore().hasPerm(value)
    if (modifiers.disable) { if (!ok) el.setAttribute('disabled', 'true') }
    else if (!ok) el.parentNode?.removeChild(el)
  }
})
```

```vue
<el-button v-perm="'ai:knowledge:create'" type="primary">新建知识库</el-button>
<el-button v-perm.disable="'market:app:install'">安装</el-button>
```

### 2.6 页面清单

**总后台 `/platform`**

| 模块 | 页面 |
| --- | --- |
| 工作台 | 运营概览（租户数、活跃、AI 用量、收入趋势） |
| 租户 | 租户列表、开户向导、租户详情（配置/配额/域名/代管登录）、停用与归档 |
| 套餐计费 | 套餐管理、订阅列表、账单、订单、支付记录、充值 |
| 厂商与模型 | 内置厂商目录（能力矩阵、BYOK 支持）、平台密钥实例、模型上下架、参数约束、场景路由、熔断状态 |
| 价格体系 | 成本价目表、默认进件价（加价率/固定价）、租户专属进件价（对比与单条覆盖）、报价模拟、价格版本与生效时间 |
| 应用池 | 应用列表、官方市场同步与站点授权、上传应用包、离线包导入、版本管理、审核、签名密钥、平台安装 |
| 应用授权 | 租户可用应用、灰度白名单、定价 |
| 平台内容 | 平台知识库、提示词模板、装修模板、运营位 |
| 系统 | 平台管理员、角色、权限、字典、配置、任务、审计、监控 |

**租户后台 `/admin`**

| 模块 | 页面 |
| --- | --- |
| 工作台 | 用量总览、会话趋势、额度预警、快捷入口 |
| AI 应用 | 对话应用、Agent 列表、Agent 编排（工作流画布）、运行记录、调试 |
| 创作中心 | 生图、生视频、配音/音乐、生成任务队列与进度、作品与素材库 |
| 知识库 | 知识库列表、文档管理、召回测试、解析状态 |
| 模型与接入 | 当前 AI 接入模式（只读展示，创建后不可改）、BYOK 厂商密钥、可用能力与模型、场景路由、用量明细 |
| 价格体系 | 我的进件价（只读）、零售价目表（固定价/加价率/套餐包/会员折扣）、免费额度、报价模拟器 |
| 应用市场 | 应用列表/详情、启用与配置、已启用管理、升级与卸载 |
| 装修 | 页面列表、装修器、模板市场、发布记录与回滚 |
| 用户 | C 端用户列表、标签、分群、反馈 |
| 组织 | 成员、角色、部门、数据权限 |
| 计费 | 套餐与额度、账单、充值、用量报表 |
| 设置 | 站点信息、域名、登录方式、支付、通知、素材库 |
| 系统 | 操作日志、文件管理、任务、消息 |

### 2.7 装修器与应用市场集成

- 装修器以路由页 `/admin/pages/:id/design` 嵌入，内部使用 `@cs/page-designer`，通过 `provide` 注入 API、租户信息、素材库、物料注册表。
- 应用市场页面通过 `@cs/plugin-runtime` 拉取插件前端 manifest 并渲染插槽组件（如应用详情页扩展区）。
- 插件路由由 `plugin-runtime` 动态 `addRoute`，失败时降级为提示页（不影响主体）。

---

## 3. 用户端（`apps/uni`，uni-app x）

### 3.1 目录结构

```text
web/apps/uni/                     # uni-app x 工程（用 HBuilderX 打开）
├── App.uvue                      # 应用入口与全局生命周期
├── main.uts                      # 运行时入口
├── manifest.json                 # 应用名称、AppID、各平台配置
├── pages.json                    # 页面路由、TabBar、分包
├── index.html                    # H5 入口模板
├── package.json
├── pages/                        # 页面（一个目录一个页面，入口 index.uvue）
│   ├── index/                    # 装修首页
│   ├── page/                     # 装修多页面入口
│   ├── apps/                     # 应用中心 / 应用详情（小程序、APP 用 web-view 加载 WAP 页）
│   ├── tasks/                    # 任务中心
│   ├── assets/ · asset-detail/   # 我的资产 / 资产明细
│   ├── mine/ · settings/         # 我的 / 设置
│   ├── login/ · forgot/          # 登录 / 找回密码
│   ├── invite/                   # 邀请
│   ├── ledger/ · orders/ · recharge/ · pricing/   # 账单 / 订单 / 充值 / 定价
│   └── agents/ · notices/ · help/ · contact/ · feedback/ · agreement/ · about/
├── components/                   # uvue 组件
│   ├── cs-page-renderer/         # 装修 JSON 渲染器
│   ├── cs-tabbar/                # 自定义 TabBar
│   ├── cs-navbar/                # 自定义导航栏
│   ├── cs-ai-creator/            # AI 创作面板
│   ├── cs-model-picker/          # 模型选择
│   ├── chat-view/                # 对话视图
│   ├── image-view/ · video-view/ · speech-view/ · music-view/ · digital-view/
├── utils/                        # 工具与请求封装
│   ├── config.uts                # 服务器域名派生（API / 站点 / WAP）
│   ├── config.local.example.uts  # 本地配置示例
│   ├── config.local.uts          # 真实域名（本地文件，不提交）
│   ├── request.uts               # 请求封装、401 登录处理
│   ├── i18n.uts · content-i18n.uts
│   ├── theme.uts · site-theme.uts
│   └── ...                       # 存储、分享、预览、缓存、安全区等
├── static/                       # 图标字体、封面、webview SDK
└── uni_modules/                  # 可选：uni 插件（安装后生成）
```

### 3.2 页面清单

| 页面 | 路由 | 说明 |
| --- | --- | --- |
| 首页 | `pages/index/index` | 装修首页（`page.code=home`），下拉刷新、骨架屏 |
| 应用中心 | `pages/apps/index` | 应用列表，下拉刷新 |
| 应用详情 | `pages/apps/detail` | 应用详情；小程序 / APP 用 web-view 加载 WAP 同名页面 |
| 智能体 | `pages/agents/index` | 智能体列表 |
| 智能体对话 | `pages/agents/detail` | 智能体对话，流式消息 |
| 任务记录 | `pages/tasks/index` | AI 任务列表、进度与结果查看 |
| 我的 | `pages/mine/index` | 用户中心：资产、订单、任务等入口 |
| 我的资产 | `pages/assets/index` | 资产列表 |
| 资产明细 | `pages/asset-detail/index` | 单条资产详情 |
| 账单流水 | `pages/ledger/index` | 余额 / 算力流水 |
| 我的订单 | `pages/orders/index` | 订单列表 |
| 充值中心 | `pages/recharge/index` | 套餐充值 / 支付 |
| 价格套餐 | `pages/pricing/index` | 套餐与模型价格展示 |
| 邀请有礼 | `pages/invite/index` | 邀请码与分享链接（使用 `WEB_BASE`） |
| 消息通知 | `pages/notices/index` | 站内公告 / 通知 |
| 登录注册 | `pages/login/index` | 手机号验证码 / 微信小程序授权 |
| 找回密码 | `pages/forgot/index` | 密码找回 |
| 账号设置 | `pages/settings/index` | 个人资料、密码、退出登录 |
| 帮助中心 | `pages/help/index` | 常见问题 |
| 在线反馈 | `pages/feedback/index` | 提交反馈 |
| 联系我们 | `pages/contact/index` | 联系方式 |
| 关于我们 | `pages/about/index` | 版本与简介 |
| 协议 | `pages/agreement/index` | 用户协议 / 隐私政策 |
| 装修自定义页 | `pages/page/index` | 通用装修页，由页面 Schema 决定内容 |

> 价格展示：涉及 AI 创作的页面在参数变化时调用 `/api/v1/ai/quote` 展示预估零售价与剩余额度；余额不足时置灰提交并引导充值或升级套餐，不在前端内置任何单价，避免与后台调价不一致。

### 3.3 环境配置

uni 端不用 Vite 环境变量，服务器地址统一在本地文件 `utils/config.local.uts` 中维护：

```ts
export const SERVER_ORIGIN = 'https://your-domain.com'
```

- 首次使用复制 `utils/config.local.example.uts` 为 `utils/config.local.uts`；该文件已被 `.gitignore` 忽略，真实域名不提交仓库。
- H5 本地开发：自动按当前访问 IP 拼接 8080（API）/ 5175（站点）/ 5176（WAP），无需修改配置。
- 生产 / APP / 小程序：`API_BASE`、`API_ORIGIN`、`WEB_BASE`、`WAP_BASE` 全部由 `SERVER_ORIGIN` 派生，要求同域部署 `/api/v1`、`/h5/` 与站点根路径。

### 3.4 网络层

```ts
// src/api/request.ts
export function request<T>(options: RequestOptions): Promise<T> {
  const token = useUserStore().token
  return new Promise((resolve, reject) => {
    uni.request({
      url: `${BASE_URL}${options.url}`,
      method: options.method || 'GET',
      data: options.data,
      header: {
        'Content-Type': 'application/json',
        'X-Client': 'client',
        'X-Request-Id': uuid(),
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...options.header
      },
      success: (res) => {
        const body = res.data as ApiResponse<T>
        if (body.code === 0) resolve(body.data)
        else if (body.code === 10401) { useUserStore().logout(); uni.reLaunch({ url: '/pages/login/index' }); reject(body) }
        else { uni.showToast({ title: body.message, icon: 'none' }); reject(body) }
      },
      fail: (err) => { uni.showToast({ title: '网络异常', icon: 'none' }); reject(err) }
    })
  })
}
```

### 3.5 流式对话（SSE / 分块）

```ts
// src/utils/sse.ts —— 编译期分端实现
export function chatStream(payload: ChatPayload, handlers: StreamHandlers) {
  // #ifdef H5
  const controller = new AbortController()
  fetch(`${BASE_URL}/api/v1/ai/chat/completions`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token()}` },
    body: JSON.stringify({ ...payload, stream: true }),
    signal: controller.signal
  }).then(async res => {
    const reader = res.body!.getReader()
    const decoder = new TextDecoder()
    let buf = ''
    while (true) {
      const { done, value } = await reader.read()
      if (done) break
      buf += decoder.decode(value, { stream: true })
      const events = buf.split('\n\n'); buf = events.pop() || ''
      events.forEach(e => handlers.onEvent(parseSSE(e)))
    }
    handlers.onDone()
  }).catch(err => handlers.onError(err))
  return () => controller.abort()
  // #endif

  // #ifdef MP-WEIXIN
  const task = uni.request({
    url: `${BASE_URL}/api/v1/ai/chat/completions`,
    method: 'POST',
    enableChunked: true,                       // 关键：开启分块接收
    header: { 'Content-Type': 'application/json', Authorization: `Bearer ${token()}` },
    data: { ...payload, stream: true }
  }) as UniApp.RequestTask
  let buf = ''
  task.onChunkReceived(({ data }) => {
    buf += new TextDecoder('utf-8').decode(new Uint8Array(data))
    const events = buf.split('\n\n'); buf = events.pop() || ''
    events.forEach(e => handlers.onEvent(parseSSE(e)))
  })
  task.onHeadersReceived(() => {})
  return () => task.abort()
  // #endif
}
```

- 事件处理：`message.delta` 追加文本（节流 50ms 触发视图更新），`reasoning.delta` 折叠展示，`citation` 展示来源，`usage` 更新额度，`done` 结束。
- 断线重连：非用户主动取消时，最多重试 2 次（带 `resumeMessageId`），仍失败提示「点击重试」。
- 小程序需在 `manifest.json` 配置 request 合法域名（HTTPS）。
- 图像/视频/音频**不走 SSE**：使用 `src/utils/task.ts` 创建任务后轮询（2s 起，指数退避至 10s），支持取消与进度展示；H5 可选用 SSE 订阅 `/ai/tasks/{id}/stream`。

### 3.6 装修渲染接入

```vue
<!-- pages/home/index.uvue -->
<script setup lang="uts">
const page = ref<PageSchema | null>(null)
const loading = ref(true)

onLoad(async () => {
  page.value = await api.getPage('home', target())
  loading.value = false
})
</script>

<template>
  <view class="page-root">
    <cs-skeleton v-if="loading" />
    <page-renderer v-else :schema="page!" :target="target()" />
    <cs-tabbar :config="page?.tabbar" />
  </view>
</template>
```

- `page-renderer` 与 H5 版共享 `@cs/page-schema` 的表达式求值与节点遍历逻辑，仅组件实现不同。
- 物料按需注册；未注册或端不支持的物料渲染占位（可配置隐藏）。
- 渲染日志：物料缺失/表达式错误上报 `/api/v1/client/telemetry/render-error`（采样 10%）。

### 3.7 自定义 TabBar

- `pages.json`：固定 2~5 个 tab 壳页面（`pages/home/index`、`pages/mine/index` 等），`tabBar.custom=true`。
- `cs-tabbar.uvue`：从页面配置（`page.type=tabbar`）读取图标/文案/顺序/跳转，使用 `uni.switchTab` 切换。
- 安全区：`const { safeAreaInsets } = uni.getSystemInfoSync()`，底部 padding 动态计算。
- PC/H5 宽屏：底部 TabBar 转为顶部导航（`#ifdef H5` + 媒体查询），保持同一份配置。

### 3.8 分包与性能

| 项 | 策略 |
| --- | --- |
| 主包 | 首页壳、登录、TabBar、基础组件、网络层 |
| 分包 | `pkg-chat`（对话）、`pkg-mine`（个人中心）、`pkg-diy`（装修物料按分组拆包） |
| 预加载 | 首页加载完成后 `uni.preloadSubpackage` 预载对话分包 |
| 图片 | CDN + WebP + `lazy-load`；头像缩略图 |
| 长列表 | 分页 + 触底加载，单页 ≤ 20 条；超过 200 节点拆分页面 |
| 首屏 | 骨架屏 + 数据并行请求；装修 Schema 走 CDN 缓存（ETag） |

### 3.9 uvue 兼容限制清单（物料开发必须遵守）

| 限制 | 说明 |
| --- | --- |
| CSS 子集 | 仅支持 flex 布局与常用属性；不支持 `grid`、`backdrop-filter`、复杂伪元素、`float` |
| 选择器 | 仅支持类选择器与少量伪类；禁止标签/后代选择器嵌套过深 |
| 动态样式 | 通过 `:style` 绑定对象，避免拼接字符串 |
| DOM 操作 | 无 `document`；动画用 CSS transition 或 `uni.createAnimation` |
| 富文本 | `rich-text` 仅支持有限标签；复杂内容转图片或原生组件 |
| 三方库 | 仅使用 uvue 兼容库；`@cs/uni-ui` 已做兼容封装 |
| 单位 | 统一 `rpx`（设计稿 375），1px 边框用 `0.5px` 或 `transform: scale` |

> 物料同时提供 H5 与 MP 两个实现时，H5 分支可用标准 Vue + CSS，但需保证**视觉一致**。

### 3.10 构建与发布

| 目标 | 命令 | 产物 |
| --- | --- | --- |
| H5 | `pnpm build:h5` | `dist/build/h5` → Nginx/CDN |
| 微信小程序 | `pnpm build:mp-weixin` | `dist/build/mp-weixin` → `miniprogram-ci` 上传 |
| App（预留） | HBuilderX 云打包 | Android/iOS（v1 不联调） |

CI 中使用 `miniprogram-ci` 上传体验版，需配置 `private.{appid}.key` 与 IP 白名单（生产密钥不入库，放 CI Secret）。

---

## 4. 共享包职责

| 包 | 内容 | 消费方 |
| --- | --- | --- |
| `@cs/shared` | 枚举、权限码常量、日期/金额格式化、校验规则、i18n 基础 | 全部 |
| `@cs/api-sdk` | OpenAPI 生成类型 + axios 封装 + 模块 API | admin、插件 |
| `@cs/ui` | 页面容器、查询表单、数据表格、上传、图标、空态、确认框 | admin、插件 |
| `@cs/page-schema` | Schema TS 类型、JSON Schema 校验、表达式求值、节点操作 | designer、renderer、uni |
| `@cs/page-designer` | 画布、拖拽、属性面板、层级树、命令栈 | admin |
| `@cs/page-renderer-vue` | H5/PC 渲染器与内置物料 | admin 预览、用户端 H5 |
| `@cs/plugin-runtime` | manifest 拉取、宿主单例、路由/插槽/物料注册 | admin |
| `@cs/uni-ui` | uvue 兼容基础组件 | uni |
| `@cs/uni-materials` | uvue 装修物料 | uni |

---

## 5. 构建矩阵与环境变量

| 变量 | admin | uni | 说明 |
| --- | --- | --- | --- |
| `VITE_API_BASE` | ✅ | - | admin API 网关地址 |
| `SERVER_ORIGIN`（`utils/config.local.uts`） | - | ✅ | uni 服务器域名，API / 站点 / WAP 均由它派生（本地文件，不提交） |
| `VITE_PORTAL` | ✅ | - | `platform` / `tenant` |
| `VITE_APP_TITLE` | ✅ | ✅ | 品牌名 |
| `VITE_CDN_BASE` | ✅ | ✅ | 静态资源与素材 CDN |
| `VITE_TENANT_CODE` | - | ✅ | 单租户私有化模式默认租户 |
| `VITE_WX_APPID` | - | ✅ | 小程序 AppID |

构建组合：`admin × {platform, tenant}`、`uni × {h5, mp-weixin}`；CI 产出 4 个制品并附带 commit hash 与构建时间。

---

## 6. 前端质量保障

| 项 | 工具/策略 |
| --- | --- |
| 类型 | `vue-tsc --noEmit` 全量检查（CI 门禁） |
| 规范 | ESLint 9（flat config）+ Prettier + Stylelint |
| 提交 | Husky + lint-staged + commitlint（Conventional Commits） |
| 单测 | Vitest：`page-schema` 表达式与树操作、请求封装、store |
| 组件测试 | Vue Test Utils（关键业务组件） |
| E2E | Playwright：登录、装修发布、启用应用、AI 对话（mock 模型） |
| 视觉回归 | Playwright 截图对比（装修器与运营页，可选） |
| 体积 | `rollup-plugin-visualizer` + CI 阈值告警（admin 首包 ≤ 1.5MB gzip） |
| 监控 | 前端错误上报（Sentry 兼容）+ 性能指标（LCP/FCP） |
