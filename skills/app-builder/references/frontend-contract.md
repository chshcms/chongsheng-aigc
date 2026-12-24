# 前端插件契约

模板目录：`assets/frontend/`，复制到 `web/apps/<code>/` 后替换 `__APP_CODE__`、`__APP_NAME__`、`__APP_TITLE__`。

## 入口模块

宿主通过浏览器原生 `import(entryUrl)` 加载 `module.mjs`，并调用：

```ts
export function mount(
  el: HTMLElement,
  ctx: PluginContext,
): void | (() => void) | Promise<void | (() => void)>
export function unmount(): void
```

宿主会 `await mount()`：异步准备（如加载样式）必须在 mount 内完成后再渲染，宿主保持加载态直到 Promise resolve。

契约类型来自 `@cs/plugin-contract`：

```ts
interface PluginContext {
  app: { code: string; version: string; settings: Record<string, unknown>; baseUrl?: string }
  tenant: { id: string; code: string; name: string }
  token?: string
  onAuthRequired?: () => void
  // 租户后台挂载时传入当前管理菜单 key，插件据此渲染对应管理页面。
  view?: string
}
```

## 租户后台管理页（admin 菜单）

应用需要后台管理功能（模板、记录、配置的增删改查等）时，按以下约定实现，不要另建工程或让用户去插件内部找入口：

1. **声明菜单**：manifest `menus` 中追加 `admin: true` 的菜单项，例如：

   ```json
   { "key": "templates", "title": "模板管理", "path": "/my-app/templates", "admin": true }
   ```

   站点侧边栏与站点路由会自动跳过 `admin` 菜单；租户后台「应用列表」的应用卡片会出现「管理」按钮。多个管理菜单时后台页面顶部自动生成 TAB。

2. **前端分支**：管理页与站点页共用同一个 `module.mjs`，在根组件按 `context.view` 渲染：

   ```ts
   const props = defineProps<{ context: PluginContext }>()
   const adminView = computed(() => String(props.context?.view || ''))

   // <RecordsManager v-if="adminView === 'records'" />
   // <TemplateManager v-else-if="adminView === 'templates'" />
   // <div v-else> ...站点页面... </div>
   ```

   宿主卸载/切换 TAB 时会重新 `mount`，不要缓存上一次的 `view`。

3. **接口权限**：后台管理接口在 `sdk.RequirePrincipal` 之后必须叠加租户管理员校验（见 `sdk-api.md`「租户管理员判定」）；普通成员只能读启用数据，写操作返回 403。

4. **样式与组件**：管理页在租户后台的普通容器中渲染，`--site-*` 变量可能未注入，所有样式变量必须带兜底值；不要依赖宿主 UI 组件库或全局 Element Plus 样式，管理页自包含。
5. **登录态**：租户后台令牌走同一个 `authInfo()`（`cs:token:tenant` + `X-Tenant-Code`），不要单独实现一套鉴权。
6. **返回入口**：管理页由宿主提供返回应用列表的导航，插件不要自行跳转 `/apps`；页面内如需二级切换（如列表 → 编辑弹窗），自行处理即可。

## 调用后端

统一走宿主代理，不要直连子进程端口：

```ts
const base = `/api/v1/client/plugins/${ctx.app.code}/proxy`
const res = await fetch(base + '/items')
```

模板 `src/api.ts` 已封装 `request()`，包含 JSON 处理与 401 时调用 `ctx.onAuthRequired`。

## 构建约束

`vite.config.ts` 必须保持：

```ts
build: {
  lib: { entry: './src/index.ts', formats: ['es'], fileName: () => 'module.mjs' },
  rollupOptions: { output: { assetFileNames: 'module.[ext]' } },
  cssCodeSplit: false,
},
define: { 'process.env.NODE_ENV': JSON.stringify('production') },
```

- 不能把 `vue` 设为 external，宿主没有 import map
- CSS 产物固定为 `module.css`，入口运行时按同名 fetch 注入
- 产物只有 `module.mjs` + `module.css`，由构建脚本拷贝到部署目录

## 宿主布局与宽度适配（必须）

插件挂载在宿主页面内部，必须与宿主容器严丝合缝，不能额外制造左右留白、重复页头或横向滚动。

### 站点前台（`/app/<code>`）

- 宿主对应用页已取消版心与内边距：`.main` 是宽度 100%、无 `max-width`、无 `padding` 的弹性容器，插件的挂载节点也是 100% 宽。
- 插件根容器、页头内层、主内容区一律 `width: 100%; max-width: none; margin: 0`，**禁止**给它们设置 `max-width: 1180px / 1440px` 等固定版心并 `margin: 0 auto` 居中——宽屏下会出现左右大片空白，表现为「页面宽度不是 100%」。
- 只在主内容区与页头内层加左右内边距：PC 24px，窄屏（≤760px）12px；根容器加 `overflow-x: clip`，宽表格用 `overflow-x: auto` 容器包裹，保证 375px 下不横向滚动。
- 站点原生顶栏高 64px 且为 `sticky`，插件内页头不要再用 `position: sticky; top: 0`（会叠压站点顶栏），使用普通文档流；页头保持单行紧凑（品牌 + 页内 Tabs 左右排布，窄屏自动换行）。
- 应用页根容器可用 `min-height: calc(100vh - 64px)` 填满首屏，避免 `min-height: 100vh` 额外顶出滚动条。

### 租户后台管理页

- 宿主已有「返回应用列表」、多菜单时的顶部 `el-tabs`，后台 Layout 也已有背景与容器内边距；插件根容器必须 `padding: 0; min-height: 0; background: transparent;`，**不要**自建大标题 / 说明头 / 独立背景或 `min-height: 100vh`，否则出现双重留白、重复标题与额外滚动条。
- 管理页内容卡片宽度撑满宿主容器（`width: 100%`），不要固定 `max-width` 居中；多列表格外包 `overflow-x: auto`。
- 两栏编辑区（如配置表单 + 预览）在窄容器下用 `@media (max-width: 960px)` 折叠为单列。
- 后台未注入 `--site-*` 变量，变量必须带兜底（如 `var(--site-brand, var(--cs-brand, #2f6bff))`），且不应写死背景色。

### Teleport 到 body 的浮层（弹窗 / 自定义下拉）

- CSS 变量通常定义在插件根容器上，Teleport 到 `body` 的浮层不再是根容器后代，拿不到这些变量，会导致弹窗内的按钮、输入框、边框全部失样式。
- 给浮层根节点加独立 class（例如根容器 `xxx-root`、浮层 `xxx-layer`），全局样式用 `body :is(.xxx-root, .xxx-layer)` 同时下发变量与公共类样式；弹窗 / 下拉与根容器保持同一套主题。
- 弹窗 `max-width: 100%; max-height: 86vh`，底部按钮 `flex-wrap: wrap`，≤640px 收紧内边距；弹窗正文不要用 `white-space: pre-line`（模板里的换行会被渲染成多余空行）。

## 主题适配（必须）

站点会把当前装修配色下发为根节点 CSS 变量，插件不得写死颜色，也不得假设页面是浅色背景：

| 变量 | 用途 |
| --- | --- |
| `--site-bg` | 页面底色 |
| `--site-surface` | 卡片、弹层、输入框背景 |
| `--site-surface-soft` | 次级背景、悬停底色 |
| `--site-ink` | 主文字颜色 |
| `--site-muted` | 次要文字、说明文字 |
| `--site-line` | 边框、分割线 |
| `--site-brand` | 主色（按钮、高亮、链接） |

```css
.card {
  background: var(--site-surface, #fff);
  color: var(--site-ink, #1f2329);
  border: 1px solid var(--site-line, #e5e7eb);
}
```

- 禁止写死 `#fff`、`#1f2329` 等十六进制颜色作为最终值；确需兜底时放在 `var()` 的第二个参数。
- 半透明遮罩、阴影使用 `color-mix()` 或 `rgb(0 0 0 / 12%)` 之类的中性值，保证暗色下不突兀。
- 交付前在亮色与暗夜黑两套主题下各检查一次：文字可读、下拉/浮层不出现白底白字。

## 语言适配（必须）

站点支持中文 / 英文切换，语言状态存储于 `localStorage['cs-site-locale']`（`zh` / `en`），
响应式对象可从 `@cs/ui/i18n` 获取：

```ts
import { locale } from '@cs/ui/i18n'

const messages = {
  zh: { title: '示例应用', empty: '暂无数据' },
  en: { title: 'Example App', empty: 'No data yet' },
}
const t = (key: keyof typeof messages.zh) => messages[locale.value][key] ?? messages.zh[key]
```

使用前需在插件 `package.json` 的 `dependencies` 中加入 `"@cs/ui": "workspace:*"`，并在 `<root>/web` 下重新 `pnpm install`。

- 所有界面文案（按钮、标题、空状态、错误提示）都要有中文与英文两份。
- 组件卸载后重新挂载时以 `locale.value` 当前值为准，不要缓存首次语言。
- **切换语言必须实时生效，不能依赖刷新页面**：宿主 `setLocale` 会写入 `localStorage['cs-site-locale']` 并在同一窗口派发 `window` 事件 `cs-site-locale-change`（`event.detail` 为 `'zh' | 'en'`）。直接用 `@cs/ui/i18n` 的响应式 `locale` 即可自动更新；若插件自行读取 `cs-site-locale` 维护语言状态，必须注册监听并在回调中更新 Vue 响应式 `locale`，可同时监听 `storage`（`e.key === 'cs-site-locale'`）实现跨标签同步：

```ts
import { ref } from 'vue'

const locale = ref<'zh' | 'en'>(localStorage.getItem('cs-site-locale') === 'en' ? 'en' : 'zh')
window.addEventListener('cs-site-locale-change', (e) => {
  const detail = (e as CustomEvent).detail
  locale.value = detail === 'en' ? 'en' : detail === 'zh' ? 'zh' : (localStorage.getItem('cs-site-locale') === 'en' ? 'en' : 'zh')
})
```

- 禁止只在模块初始化或 `mount` 时读取一次语言；禁止监听不存在的自定义事件名（正确事件是 `cs-site-locale-change`，不是 `cs:locale-change`）。交付前必须在页面上实际切换一次站点语言，确认文案立即更新。
- 不要只写死中文；也不要把用户输入内容做自动翻译。

## 登录态与 401 处理（必须）

插件的登录令牌来源，按优先级：

1. `ctx.token`（宿主下发，uni H5 / 小程序 / APP 等存储格式不同的场景）
2. `localStorage`：站点 `cs:token:site`、租户后台 `cs:token:tenant`、总后台 `cs:token:platform`
3. 站点接口还需 `X-Site-Code` 头（`cs:site-code`）

**各端登录地址不同，不能统一写 `/login`：**

| 宿主 | 登录页地址 | 跳转方式 |
| --- | --- | --- |
| 站点 / 租户后台 / 总后台（Web） | `/login?redirect=<当前完整路径>` | 整页跳转 |
| uni H5 / APP / 小程序 | `/pages/login/index?redirect=<uni 路由>` | `uni.navigateTo`；优先 `ctx.onAuthRequired` |

接口返回 401 时必须自动跳转登录，不能静默失败；登录按钮与 401 共用同一套逻辑：

```ts
function requestLogin() {
  // 宿主提供回调时优先交给宿主（APP / 小程序原生登录）
  if (context?.onAuthRequired) {
    context.onAuthRequired()
    return
  }
  if (typeof window === 'undefined') return
  // 手机端：uni H5 登录页是 /pages/login/index，redirect 为 uni 路由（不带 #）
  const uni = (window as any).uni
  if (uni?.navigateTo) {
    const hash = window.location.hash.replace(/^#/, '')
    const current = hash || window.location.pathname + window.location.search
    const redirect = current && current !== '/' ? current : '/pages/home/index'
    uni.navigateTo({ url: '/pages/login/index?redirect=' + encodeURIComponent(redirect) })
    return
  }
  // Web 端：站点 / 租户后台 / 总后台统一跳 /login
  const { pathname, search } = window.location
  if (pathname === '/login') return // 避免登录页自身循环跳转
  window.location.href = `/login?redirect=${encodeURIComponent(pathname + search)}`
}
```

要求：

- 在统一请求封装里处理 401，业务代码不要每个接口重复判断。
- 手机端禁止跳 `/login`：uni 的登录路由是 `/pages/login/index`，`redirect` 传 uni 路由（如 `/pages/apps/detail?code=xxx`），登录成功后由登录页 `redirectTo` 返回。
- Web 端跳转前保留当前完整路径作为 `redirect`，登录成功后回到原页面。
- 需要登录才能使用的页面，未登录时不要只显示空白或错误：展示说明文案 + 登录按钮，按钮调用同一个 `requestLogin()`。
- 登录态判断按上面优先级取 token，不能只看某一个存储键。

## 资产详情跳转（必须）

任务列表、生成结果、作品卡片中的「查看大图 / 查看详情」统一进入宿主资产详情页，禁止直接打开原文件或新窗口：

```ts
const opened = ctx.openAssetDetail?.({
  id: asset.id,            // 宿主资产 ID，用于下载、删除；暂时拿不到时可留空
  kind: 'image',           // image / video / audio / music / tts / digital
  title: task.sceneTitle,
  url: resultUrl,
  cover: resultUrl,
  prompt: task.scenePrompt || task.prompt,
  mime: asset.mime,
  taskId: task.aiTaskId,
  createdAt: task.createdAt,
  mine: true,              // 仅本人资产展示下载、删除
})
// 兼容未实现该能力的旧宿主：仅此时才回退到原文件。
if (opened === false) window.open(resultUrl, '_blank', 'noopener')
```

- 能拿到资产 ID 时，先通过任务详情接口补齐 `id` / `mime` 再打开，保证详情页的下载、删除等操作可用。
- 宿主会自行适配终端路由（PC 站点 `/asset-detail`、WAP `/pages/asset-detail/index`），插件不需要判断终端或拼接路由。
- 不要把「查看大图」做成原文件直链、`target="_blank"` 或插件内自建预览弹窗。

## 点数预检（必须）

创建任务、批次、订单等**扣点数**的提交动作，必须在落库前预检额度：

```ts
import { checkPoints, openRecharge } from './api'

// 提交前：会员额度 + 钱包余额 vs 本次报价
const cost = await checkPoints('image', providerKey, model, sceneCount)
if (cost.checked && !cost.enough) {
  pointsDialog.value = { need: cost.need, available: cost.available }
  return // 不创建任何记录，也不发起生图任务
}
await request('/batches', { method: 'POST', body: JSON.stringify(payload) })
```

- `checkPoints()` 内部并行请求 `GET /api/v1/client/billing/summary` 与 `POST /api/v1/client/billing/quote`（模板已实现）：会员额度按次/张抵扣，够本次用量直接放行，否则比较钱包余额与报价。
- 额度不足时**只弹窗**：标题「点数不足」+「本次需要 X 点，当前可用 Y 点」，按钮「取消 / 去充值」，`openRecharge()` 按终端打开站点 `/recharge`、uni `/pages/recharge/index` 或小程序原生充值页。
- 禁止先提交、再让失败记录或报错文案体现余额不足；预检接口异常时放行（`checked === false`），由服务端校验兜底。
- 后台终端（租户后台 / 总后台）没有点数概念，不需要预检。

## 跨端跳转由宿主接管（必须）

小程序用 `web-view` 承载插件，宿主的 H5 会把 `uni.navigateTo / redirectTo / switchTab / reLaunch` 接管为小程序原生页面；插件侧要做的是**不要绕开宿主**：

- 跳登录、资产/作品详情、充值、其他应用，只用 `ctx.onAuthRequired`、`ctx.openAssetDetail`、`openRecharge()` 等宿主能力；禁止 `window.location.href`、`window.open`、`<a href target="_blank">` 直接跳内置 H5 地址。
- 详情类数据必须写进 URL 参数（`?id=&kind=&url=&title=&createdAt=&mine=`），不能只靠内存变量或 `sessionStorage`：小程序原生页、刷新、新标签页都拿不到插件内存。
- 需要登录时由宿主关闭当前 web-view 页再跳登录页（`redirectTo`），插件不要自己拼登录地址或叠加页面。

## 任务 / 作品列表媒体展示（必须）

「我的任务」「作品」等列表只做预览，不内嵌播放器：

- 视频：展示首帧封面，不渲染 `controls`。优先用宿主返回的缩略图；没有缩略图时用 `#t=0.1` 让浏览器渲染第一帧：
  ```html
  <video :src="`${resultUrl}#t=0.1`" preload="metadata" muted playsinline />
  ```
- 音频：使用音频封面图（如内置音乐封面）叠加播放角标，不要直接放 `<audio controls>`。
- 点击卡片统一调用 `ctx.openAssetDetail(...)` 进入宿主详情页播放/下载，回退规则见上一节。
- 列表卡片保持统一比例（建议 4:5 或 16:9 固定比例 + `object-fit: cover`）与紧凑尺寸；宽屏下按 2～3 列排布，禁止单条占满整行。

## 模型选择（必须）

需要让用户选择模型时，调用宿主目录接口：

```ts
const list = await aiRequest<CatalogProvider[]>('/catalog?capability=image')
```

规则：

1. **直接展示接口返回的全部厂商与模型，只过滤禁用厂商（`enabled === false`）**。服务端已按能力筛选并排除了未配置密钥的厂商，前端不要再做二次过滤：
   - 不要按 `overridden === true` 过滤：`overridden` 只表示「内置目录被平台改过」，BYOK 接入的厂商恒为 false，按它过滤会把可用模型误杀；
   - 不要按「模型是否声明支持图片 / 视频输入」等 `ModelSpec` 字段过滤，能力过滤已由 `/catalog?capability=` 完成。
2. 每个选项必须同时展示：
   - 厂商 LOGO（`provider.logo`，为空时用厂商名称首字占位）
   - 模型名称
   - 输入价格（如有，如 `输入图片 ¥0.03 / 张`、`输入文本 ¥0.002 / 1K tokens`）
   - 输出价格（如 `输出 ¥0.15 / 张`）
3. 价格优先取 `prices[].retailPrice`（租户零售价），为 0 时回退 `suggestPrice`（平台建议零售价）；同一模型有多个规格时取最低价作为起价。
4. 输入价格来自 `prices[].inputText / inputImage / inputVideo / inputAudio`，未配置的输入类型不展示。
5. 没有可用模型时给出明确空状态（提示先在总后台完成厂商接入与模型配置），不要静默显示空下拉。

## 样式注入与首屏（必须）

Vite 产物只有 `module.css`，入口负责按 `./module.css` 相对路径加载并注入：

- 必须在 `mount` 中先等待样式就绪，再 `createApp().mount(el)`；允许返回 `Promise<cleanup>`，宿主会 await 并保持加载态，避免首屏无样式闪动。
- 样式按应用 code 幂等注入：`style[data-app-css-<code>]`。不要用全局固定标记（如 `data-app-css-scoped`），避免多个插件互相覆盖。
- 宿主可能已用 `<link rel="stylesheet" data-cs-app="<code>">` 预加载 `module.css`，存在时直接复用，不要重复 fetch。
- 入口 URL 上的 `?v=` 版本参数要透传给 `module.css`，避免命中旧缓存。
- 没有 CSS（dev 模式 / 静态插件）时要容错，不能阻塞挂载。

参考实现（模板 `assets/frontend/src/index.ts` 已包含）：

```ts
const cssTasks = new Map<string, Promise<void>>()

function injectStyle(code: string, cssText: string) {
  if (!cssText) return
  const attr = `data-app-css-${code}`
  if (document.querySelector(`style[${attr}]`)) return
  const style = document.createElement('style')
  style.setAttribute(attr, '')
  style.textContent = cssText
  document.head.appendChild(style)
}

async function loadModuleCss(code: string) {
  if (document.querySelector(`link[data-cs-app="${code}"]`)) return
  try {
    const cssUrl = new URL(/* @vite-ignore */ './module.css', import.meta.url)
    const v = new URL(import.meta.url).searchParams.get('v')
    if (v) cssUrl.searchParams.set('v', v)
    const res = await fetch(cssUrl.href)
    if (res.ok) injectStyle(code, await res.text())
  } catch {
    // 没有 module.css 或 dev 模式下忽略
  }
}

function ensureCss(code: string): Promise<void> {
  let task = cssTasks.get(code)
  if (!task) {
    task = loadModuleCss(code)
    cssTasks.set(code, task)
  }
  return task
}

export async function mount(el: HTMLElement, ctx: PluginContext) {
  setContext(ctx)
  const code = ctx.app?.code || 'default'
  el.setAttribute('data-app-root', '')
  await ensureCss(code)
  vueApp = createApp(App, { context: ctx })
  vueApp.mount(el)
  return () => unmount()
}
```

## 下拉 / 浮层方向（必须）

自定义下拉、菜单、气泡等浮层不得固定向下展开：

- 展开前用 `getBoundingClientRect()` 测量触发元素，结合 `window.innerHeight` 计算上下可用空间。
- 下方空间不足以容纳面板（可按 `min(300, 选项数 * 56 + 16)` 估算）且上方更宽裕时，改为向上展开。
- 面板设置 `max-height`（建议 300px）与 `overflow-y: auto`，选项多时在面板内滚动。
- 只用一个方向 class（如 `is-up`）切换，不要维护两套 DOM。
- 移动端 WebView 同样用 `window.innerHeight`，不要按整页高度或 `document.body.scrollHeight` 判断。

```ts
const menuUp = ref(false)

function placementForMenu(): boolean {
  const rect = triggerEl.value?.getBoundingClientRect()
  if (!rect) return false
  const estimated = Math.min(300, options.value.length * 56 + 16)
  const below = window.innerHeight - rect.bottom - 12
  const above = rect.top - 12
  return below < estimated && above > below
}

function toggleMenu() {
  if (!open.value) menuUp.value = placementForMenu()
  open.value = !open.value
}
```

```css
.menu {
  position: absolute;
  top: calc(100% + 6px);
  max-height: 300px;
  overflow-y: auto;
}

.menu.is-up {
  top: auto;
  bottom: calc(100% + 6px);
}
```
