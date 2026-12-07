import { reactive } from 'vue'
import {
  clientAuthApi,
  decorationApi,
  siteApi,
  type DecoBlock,
  type EndUserView,
  type PublicPage,
  type SiteView,
} from '@cs/api-sdk'
import { COLOR_SCHEMES, isDarkPage, pageThemeVars, schemeOf, type ColorScheme } from '@cs/page-schema'
import { getToken } from '@cs/shared'

// 浏览者选择的配色风格持久化在本地；'' 表示跟随后台装修配色。
const SCHEME_STORAGE_KEY = 'cs-site-scheme'

function readStoredScheme(): string {
  try {
    const key = localStorage.getItem(SCHEME_STORAGE_KEY) || ''
    return schemeOf(key) ? key : ''
  } catch {
    return ''
  }
}

// 布局类组件（导航/侧栏/页脚/悬浮按钮）统一由 App.vue 的 GlobalShell 渲染：
// 页面自带同类型组件时优先使用页面的，没有时用「应用到所有页面」的全局配置补齐。
export const LAYOUT_BLOCK_TYPES = ['navbar', 'sidebar', 'footer', 'float'] as const

export function isLayoutBlock(type: string): boolean {
  return (LAYOUT_BLOCK_TYPES as readonly string[]).includes(type)
}

export const siteState = reactive<{
  profile: SiteView | null
  loading: boolean
  immersive: boolean
  decoPending: boolean
  // 全局组件（导航/侧栏/页脚/悬浮按钮）由 App.vue 统一渲染。
  globalPending: boolean
  globalNavbar: boolean
  // 当前装修页的全部物料，供 GlobalShell 从中挑选页面自带的布局组件。
  pageBlocks: DecoBlock[]
  // 当前装修页的页面底色，供 App 外层容器同步上色，避免内容不足时底部露出默认背景。
  pageBg: string
  // 当前装修页配色方案的主色，同步到 --site-brand，供登录、对话等未装修页面跟随。
  pageAccent: string
  // 浏览者选择的配色风格 key（'' 表示跟随装修配色）。
  scheme: string
  // 当前登录的站点用户，供导航右侧按钮显示头像与昵称。
  user: EndUserView | null
  // 当前路由是否处于应用页（/app/:code），以及应用编码；非应用页时为空。
  currentAppCode: string
  // 当前应用是否由内置界面承载（命中内置应用组件），外部模块应用为 false。
  currentAppBuiltin: boolean
  // 登录/注册弹窗：装修里的登录按钮可配置为弹窗打开。
  authVisible: boolean
  authMode: 'login' | 'register'
}>({
  profile: null,
  loading: false,
  // 装修页面自带导航（navbar/sidebar）时进入沉浸模式，隐藏站点原生顶栏与页脚。
  immersive: false,
  // 装修数据返回前不渲染原生顶栏/页脚，避免深色导航先闪一下。
  // 初始为 true：首屏路由尚未解析完成时也先不渲染原生顶栏，等确认非装修页后再显示。
  decoPending: true,
  globalPending: true,
  globalNavbar: false,
  pageBlocks: [],
  pageBg: '',
  pageAccent: '',
  scheme: readStoredScheme(),
  user: null,
  currentAppCode: '',
  currentAppBuiltin: false,
  authVisible: false,
  authMode: 'login',
})

// 打开登录/注册弹窗（登录按钮配置「弹窗」打开方式时使用）。
export function openAuth(mode: 'login' | 'register' = 'login'): void {
  siteState.authMode = mode
  siteState.authVisible = true
}

export function syncImmersive(blocks?: DecoBlock[] | null): void {
  siteState.pageBlocks = blocks || []
  siteState.immersive = Boolean(
    blocks && blocks.some((block) => block.type === 'navbar' || block.type === 'sidebar'),
  )
}

export async function loadSite(): Promise<void> {
  siteState.loading = true
  try {
    siteState.profile = await siteApi.publicSite()
    if (siteState.profile.themeColor) {
      applyDecoAccent(siteState.profile.themeColor)
    }
    if (siteState.profile.title) {
      document.title = siteState.profile.title
    }
  } catch {
    siteState.profile = null
  } finally {
    siteState.loading = false
  }
}

// 全局组件页标识：后台勾选「应用到所有页面」的导航/侧栏/页脚/悬浮按钮存放在该页面，
// 由 App.vue 的 GlobalShell 统一渲染到所有路由。
export const GLOBAL_PAGE_KEY = '__global__'

// 按终端读取装修页面：PC 与移动端各自独立，PC 未装修时不再回退到移动端版本。
async function fetchPage(key: string, terminal: 'pc' | 'wap'): Promise<PublicPage> {
  return decorationApi.publicPage(key, terminal)
}

// 读取已发布的装修页面，供首页、自定义页与应用中心/资产/我的等内置页共用。
export async function fetchDecoratedPage(
  key: string,
  terminal: 'pc' | 'wap',
): Promise<PublicPage | null> {
  return fetchPage(key, terminal).catch(() => null)
}

// 装修配色方案的主色下发到 --site-brand（Element Plus 主色也映射到该变量），
// 让登录、AI 对话、绘画等未装修页面跟随装修配色。
export function applyDecoAccent(accent?: unknown, dark = false, background = ''): void {
  const color = String(accent ?? '').trim()
  if (!color) return
  siteState.pageAccent = color
  const root = document.documentElement
  root.style.setProperty('--site-brand', color)
  // Element Plus 的浅色衍生色是编译期写死的默认蓝，这里按主色重新计算，
  // 保证按钮 hover、禁用等状态也跟随装修配色。
  // 暗色页面下反向混合：混白会得到刺眼的浅色块，下拉菜单悬停尤其明显。
  const blend = dark ? '#000000' : '#ffffff'
  root.style.setProperty('--el-color-primary-light-3', `color-mix(in srgb, ${color} 70%, ${blend})`)
  root.style.setProperty('--el-color-primary-light-5', `color-mix(in srgb, ${color} 50%, ${blend})`)
  root.style.setProperty('--el-color-primary-light-7', `color-mix(in srgb, ${color} 30%, ${blend})`)
  root.style.setProperty('--el-color-primary-light-8', `color-mix(in srgb, ${color} 20%, ${blend})`)
  // light-9 用于下拉菜单/选择器的悬停底色：暗色时在页面底色里混入少量主色，
  // 悬停块比弹层略亮且带主色，既看得见悬停又不突兀。
  root.style.setProperty(
    '--el-color-primary-light-9',
    dark
      ? `color-mix(in srgb, ${color} 16%, ${background || '#0f172a'})`
      : `color-mix(in srgb, ${color} 10%, #ffffff)`,
  )
  root.style.setProperty('--el-color-primary-dark-2', `color-mix(in srgb, ${color} 80%, #000000)`)
}

// 把装修页面的配色（主色、背景、文字色）整体下发到站点级变量，
// 未装修页面（登录、对话、绘画等）也跟随同一套配色风格。
// 最近一次应用的页面配色，切换风格时用它重新计算站点变量。
let lastPageStyle: Record<string, unknown> | null = null

export function applyDecoScheme(style?: Record<string, unknown> | null): void {
  if (!style) return
  lastPageStyle = style
  // 浏览者选择了配色风格时优先使用预设方案，否则跟随后台装修配色。
  const scheme = schemeOf(siteState.scheme)
  const resolved = scheme
    ? { ...style, accent: scheme.accent, background: scheme.background, color: scheme.color }
    : style
  const root = document.documentElement
  const background = String(resolved.background ?? '').trim()
  const color = String(resolved.color ?? '').trim()
  // 暗色页面（如暗夜黑）使用向黑色混合的 Element Plus 衍生色，
  // 避免下拉菜单悬停、按钮 hover 出现浅色亮块。
  applyDecoAccent(resolved.accent, isDarkPage(background, color) === true, background)
  if (background) {
    root.style.setProperty('--site-bg', background)
    // 表面色：在页面底色里混入少量白色，得到卡片/输入框背景，保证文字可读。
    root.style.setProperty('--site-surface', `color-mix(in srgb, ${background} 92%, #ffffff)`)
    root.style.setProperty('--site-surface-soft', `color-mix(in srgb, ${background} 84%, #ffffff)`)
    // 导航吸顶后的默认背景跟随当前配色风格。
    root.style.setProperty('--pv-page-bg', background)
  }
  if (color) {
    root.style.setProperty('--site-ink', color)
    if (background) {
      // 次要文字/边框：在文字色与底色之间取中间值，适配亮/暗两套配色。
      root.style.setProperty('--site-muted', `color-mix(in srgb, ${color} 55%, ${background})`)
      root.style.setProperty('--site-line', `color-mix(in srgb, ${color} 16%, ${background})`)
    }
    // Element Plus 文本/边框/背景变量跟随配色，避免表单、标签在深色主题下看不清。
    root.style.setProperty('--el-text-color-primary', color)
    root.style.setProperty('--el-text-color-regular', `color-mix(in srgb, ${color} 80%, var(--site-bg))`)
    root.style.setProperty('--el-text-color-secondary', `var(--site-muted)`)
    root.style.setProperty('--el-text-color-placeholder', `color-mix(in srgb, ${color} 45%, var(--site-bg))`)
    root.style.setProperty('--el-border-color', `var(--site-line)`)
    root.style.setProperty('--el-border-color-light', `color-mix(in srgb, ${color} 10%, var(--site-bg))`)
    root.style.setProperty('--el-fill-color-blank', `var(--site-surface)`)
    root.style.setProperty('--el-bg-color', `var(--site-surface)`)
    root.style.setProperty('--el-bg-color-page', `var(--site-bg)`)
    root.style.setProperty('--el-fill-color', `var(--site-surface-soft)`)
    // 弹层（下拉菜单、气泡、选择器）与悬停态同样跟随配色，暗夜黑下不再出现白色浮层。
    root.style.setProperty('--el-bg-color-overlay', `var(--site-surface)`)
    root.style.setProperty('--el-fill-color-light', `color-mix(in srgb, ${color} 8%, ${background})`)
    root.style.setProperty('--el-fill-color-lighter', `color-mix(in srgb, ${color} 5%, ${background})`)
    root.style.setProperty('--el-fill-color-dark', `color-mix(in srgb, ${color} 12%, ${background})`)
    root.style.setProperty('--el-border-color-lighter', `color-mix(in srgb, ${color} 10%, ${background})`)
    root.style.setProperty('--el-border-color-extra-light', `color-mix(in srgb, ${color} 6%, ${background})`)
    root.style.setProperty('--el-mask-color', `color-mix(in srgb, ${background} 82%, transparent)`)
  }
  // 物料内部表面色：按页面明暗下发，卡片、输入框、边框自动适配暗色主题。
  for (const [key, value] of Object.entries(pageThemeVars(resolved))) {
    root.style.setProperty(key, value)
  }
}

// 切换配色风格：'' 表示恢复后台装修配色，其余为预设方案 key。
export function applySiteScheme(key: string): ColorScheme | null {
  const next = schemeOf(key) ? key : ''
  siteState.scheme = next
  try {
    if (next) localStorage.setItem(SCHEME_STORAGE_KEY, next)
    else localStorage.removeItem(SCHEME_STORAGE_KEY)
  } catch {
    // 隐私模式下写入失败时仅在当前会话生效。
  }
  if (lastPageStyle) applyDecoScheme(lastPageStyle)
  return schemeOf(next) || null
}

// 循环切换：跟随装修 → 各预设风格 → 回到跟随装修。
export function cycleSiteScheme(): ColorScheme | null {
  const keys = ['', ...COLOR_SCHEMES.map((item) => item.key)]
  const index = keys.indexOf(siteState.scheme)
  const next = keys[(index + 1) % keys.length]
  return applySiteScheme(next)
}

// 加载当前登录用户：导航右侧按钮按登录态显示头像/昵称。
export async function loadSiteUser(): Promise<void> {
  if (!getToken()) {
    siteState.user = null
    return
  }
  try {
    siteState.user = await clientAuthApi.profile()
  } catch {
    siteState.user = null
  }
}

// 应用启动时读取首页配色：直接打开登录页等非装修页也能用上装修主色。
export async function loadSiteScheme(terminal: 'pc' | 'wap'): Promise<void> {
  const page = await fetchDecoratedPage('home', terminal)
  applyDecoScheme(page?.style)
}
