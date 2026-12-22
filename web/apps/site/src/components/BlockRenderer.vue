<script setup lang="ts">
import { computed, nextTick, onErrorCaptured, onMounted, onUnmounted, ref, watch } from 'vue'
import type { CSSProperties } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Download, FullScreen, RefreshLeft, RefreshRight, ZoomIn, ZoomOut } from '@element-plus/icons-vue'
import { clientAiApi, clientAuthApi, type AIAsset, type AppView, type DecoBlock } from '@cs/api-sdk'
import { DecoBlockView } from '@cs/ui'
import { clearAuth, getToken } from '@cs/shared'
import AppModuleView from './AppModuleView.vue'
import { builtinViewByKey, builtinViewOf } from '../utils/appViews'
import AppMaterialView from './AppMaterialView.vue'
import AppUIView from './AppUIView.vue'
import InlineAiCreator from './InlineAiCreator.vue'
import { MediaPlayer, assetDetailQuery, setAssetDetail } from '@cs/ui'
import {
  evalCondition,
  normalizeBlocks,
  parseAppMaterialType,
  propBoolean,
  propNumber as num,
  propString as str,
  appMaterialDefinition,
  normalizeAppUI,
  COLOR_SCHEMES,
} from '@cs/page-schema'
import { applyDecoScheme, applySiteScheme, cycleSiteScheme, isLayoutBlock, openAuth, siteState } from '../utils/site'
import { siteTerminal } from '../utils/terminal'
import { sitePluginApps } from '../utils/plugins'
import { locale, setLocale, t, toggleLocale, transText } from '../utils/i18n'
import { localizeBlocks } from '../utils/content-i18n'

const props = defineProps<{
  blocks: DecoBlock[]
  pageStyle?: Record<string, unknown>
  // 统一应用入口当前应用：装修「应用容器」未指定编码时使用。
  app?: AppView
  appCode?: string
}>()

const router = useRouter()
const route = useRoute()
// bare=1：后台画布内嵌预览，容器背景与内边距已由画布外层绘制，避免重复叠加。
const bare = computed(() => String(route.query.bare || '') === '1')
const renderError = ref(false)
const now = ref(Date.now())
const apps = ref<AppView[]>([])
const works = ref<AIAsset[]>([])
const myAssets = ref<AIAsset[]>([])
const profileRaw = ref<{
  nickname?: string
  avatar?: string
  created?: number
  joined?: number
  points?: number
  planName?: string
} | null>(null)
const profileCard = computed<Record<string, unknown> | null>(() => {
  const raw = profileRaw.value
  if (!raw) return null
  return {
    nickname: raw.nickname,
    avatar: raw.avatar,
    stats: t('profile.stats', { created: raw.created ?? 0, joined: raw.joined ?? 0 }),
    points: raw.points,
    member: t('profile.memberComma', { name: raw.planName || t('profile.regularMember') }),
  }
})
const worksKind = ref('all')
// 作品分页：每页条数取装修配置的 limit，滚动触底自动追加下一页。
const worksPage = ref(1)
const worksHasMore = ref(false)
const worksLoading = ref(false)
const worksLoadingMore = ref(false)
const worksSentinel = ref<HTMLElement | null>(null)
let worksObserver: IntersectionObserver | null = null
// 我的资产分页：每页条数取装修配置的 pageSize，滚动触底自动追加下一页。
const assetsPage = ref(1)
const assetsHasMore = ref(false)
const assetsLoaded = ref(false)
const assetsTotal = ref(0)
const assetsLoading = ref(false)
const assetsLoadingMore = ref(false)
// 进行中的资产请求：多个模块同时需要资产数据时共用同一次请求，避免重复调用接口。
let assetsTask: Promise<void> | null = null
const assetsSentinel = ref<HTMLElement | null>(null)
let assetsObserver: IntersectionObserver | null = null
// 作品预览弹窗。
const preview = ref<AIAsset | null>(null)
const previewVisible = ref(false)
// 当前预览是否来自「我的资产」：公开作品不展示下载入口。
const allowDownload = ref(false)
// 图片放大使用 Element Plus 图片查看器。
const viewerImages = ref<string[]>([])
const viewerVisible = ref(false)
const viewerAsset = ref<AIAsset | null>(null)

// 结构非法的块直接丢弃，保证渲染与后台装修数据一致。
const normalizedBlocks = computed(() => normalizeBlocks(props.blocks) as DecoBlock[])
const scope = computed<Record<string, unknown>>(() => ({
  route: { path: route.path, query: route.query },
  now: now.value,
}))
// 应用页的作品只保留应用容器内的那一份：容器外旧装修遗留的作品物料与公开作品列表
// 都不再渲染，避免出现两份「我的作品」，与 WAP 端保持一致。
const isAppPage = computed(() => Boolean(props.app || props.appCode))
function isOuterAppWorks(block: DecoBlock): boolean {
  if (!isAppPage.value) return false
  return block.type === 'masonry' || appMaterialDefinition(block.type)?.view === 'works'
}
const visibleBlocks = computed(() =>
  localizeBlocks(
    normalizedBlocks.value.filter(
      (block) =>
        !isLayoutBlock(block.type || '') &&
        !isOuterAppWorks(block) &&
        evalCondition(str(block, 'visibleIf'), scope.value),
    ),
  ),
)

// 「我的资产」区块：按装修配置的每页数量分页加载。
const myAssetsBlock = computed(
  () => normalizedBlocks.value.find((block) => block.type === 'assets') || null,
)

// 应用容器优先按应用记录渲染内置页面，仅有编码时回退到路由编码匹配。
const appViewComponent = computed(() => {
  const byApp = builtinViewOf(props.app)
  if (byApp) return byApp
  return props.appCode ? builtinViewByKey(props.appCode) : null
})

// 应用专属物料：命名空间类型的物料，或当前应用清单里声明过的物料。
const pluginMaterialTypes = computed(() => {
  const raw = props.app?.manifest?.materials
  const list = Array.isArray(raw) ? raw : []
  const types = list
    .map((item) => (item && typeof item === 'object' ? String((item as Record<string, unknown>).type || '') : ''))
    .filter(Boolean)
  return new Set(types)
})

function isAppMaterial(block: DecoBlock): boolean {
  return Boolean(parseAppMaterialType(block.type)) || pluginMaterialTypes.value.has(block.type)
}

// 应用容器属性：我的作品显示开关与展示数量（未设置时沿用旧数据的作品物料配置）。
function worksShowOf(block: DecoBlock): boolean | undefined {
  const value = block.props?.worksShow
  return value === undefined ? undefined : value !== false
}

function worksLimitOf(block: DecoBlock): number | undefined {
  const value = Number(block.props?.worksLimit)
  return Number.isFinite(value) && value > 0 ? Math.round(value) : undefined
}

function worksColumnsOf(block: DecoBlock): number | undefined {
  const value = Math.round(Number(block.props?.worksColumns) || 0)
  return value >= 2 && value <= 6 ? value : undefined
}

// 应用容器进入 UI JSON 模式：装修页覆盖的界面快照优先，其次使用插件清单声明的默认界面。
// 历史页面没有 ui 字段时保持旧的应用视图渲染，避免与页面里已有的应用物料重复。
const appUIs = computed(() => {
  const map = new Map<string, { blocks: DecoBlock[] }>()
  const manifestUI = normalizeAppUI(props.app?.manifest?.ui)
  for (const block of visibleBlocks.value) {
    if (block.type !== 'appView') continue
    const ui = normalizeAppUI(block.props?.ui) || manifestUI
    if (ui) map.set(block.id, ui)
  }
  return map
})

// 装修模板路径落到站点路由时做一次别名映射。
const routeAliases: Record<string, string> = {
  '/ai': '/chat',
  '/works': '/p/works',
  '/account': '/me',
}

// 登录 / 注册链接：按装修里配置的打开方式弹窗或跳转页面。
function authModeOf(target: string): 'login' | 'register' | null {
  if (target === 'event:register' || target === '/register' || target.startsWith('/register?')) return 'register'
  if (target === 'event:login' || target === '/login' || target.startsWith('/login?')) return 'login'
  return null
}

function go(link: string, mode: 'page' | 'modal' = 'page') {
  const target = (link || '').trim()
  if (!target) return
  const authMode = authModeOf(target)
  if (authMode) {
    if (mode === 'modal') {
      openAuth(authMode)
      return
    }
    router.push({
      path: '/login',
      query: {
        ...(authMode === 'register' ? { mode: 'register' } : {}),
        redirect: route.fullPath,
      },
    })
    return
  }
  if (target.startsWith('event:')) {
    switch (target) {
      case 'event:switch-theme':
        document.documentElement.classList.toggle('deco-dark')
        break
      case 'event:switch-scheme': {
        const scheme = cycleSiteScheme()
        ElMessage.success(
          scheme ? t('scheme.switched').replace('{name}', scheme.name) : t('scheme.followDefault'),
        )
        break
      }
      // 兼容「切换语言」与旧版「切换语言」事件值。
      case 'event:switch-language':
      case 'event:switch-locale':
        toggleLocale()
        break
      // 打开登录 / 注册弹窗（点击事件默认弹窗，与页面跳转区分）。
      case 'event:open-login':
        openAuth('login')
        break
      case 'event:open-register':
        openAuth('register')
        break
      case 'event:open-profile':
        if (getToken()) router.push('/me')
        else openAuth('login')
        break
      case 'event:logout':
        void handleLogout()
        break
      // 打开客服：跳转「联系我们」查看客服方式。
      case 'event:open-service':
        router.push('/contact')
        break
      case 'event:scroll-top':
        window.scrollTo({ top: 0, behavior: 'smooth' })
        break
      case 'event:share':
        void sharePage()
        break
    }
    return
  }
  if (/^https?:\/\//i.test(target)) {
    window.open(target, '_blank', 'noopener')
    return
  }
  // 应用入口（entryPath 指向前端模块）统一跳转 /app/<code>，由应用页承载，
  // 不再在弹窗里内嵌运行，保持与应用中心一致。
  if (/\.m?js(\?|$)/i.test(target)) {
    const app = apps.value.find((item) => item.entryPath === target)
    if (!app?.code) {
      ElMessage.info(t('deco.appUnavailable'))
      return
    }
    const path = `/app/${app.code}`
    if (!getToken()) {
      router.push({ path: '/login', query: { redirect: path } })
      return
    }
    router.push(path)
    return
  }
  const path = routeAliases[target] || target
  if (path.startsWith('/') && !router.resolve(path).matched.length) {
    ElMessage.info(t('deco.pageClosed'))
    return
  }
  router.push(path)
}

// AI 创作区外框：背景、圆角、文字色与标题字号（对应装修预览的 .pv 根节点）。
function creatorFrameStyle(block: DecoBlock): CSSProperties {
  const raw = block.props?.style
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {}
  const data = raw as Record<string, unknown>
  const textOf = (key: string) => String(data[key] ?? '').trim()
  const numberOf = (key: string) => {
    const value = Number(data[key])
    return Number.isFinite(value) ? value : NaN
  }
  const css: CSSProperties = {}
  const background = textOf('background')
  if (background) {
    if (/gradient/i.test(background)) css.backgroundImage = background
    else css.background = background
    // 页面底色下发给物料，导航滚动后的默认背景等可直接跟随页面配色。
    ;(css as Record<string, unknown>)['--pv-page-bg'] = background
  }
  if (textOf('backgroundImage')) {
    css.backgroundImage = `url(${textOf('backgroundImage')})`
    const fit = textOf('imageFit')
    css.backgroundSize = fit === 'fill' ? '100% 100%' : fit === 'none' ? 'auto' : fit || 'cover'
    css.backgroundPosition = 'center'
    css.backgroundRepeat = 'no-repeat'
  }
  if (textOf('color')) css.color = textOf('color')
  // 标题字号与后台预览一致，通过 CSS 变量下发组 AI 创作区标题。
  const titleSize = numberOf('titleSize')
  if (Number.isFinite(titleSize) && titleSize > 0) {
    (css as Record<string, unknown>)['--pv-title-size'] = `${titleSize}px`
  }
  const radius = numberOf('radius')
  if (Number.isFinite(radius) && radius > 0) {
    css.borderRadius = `${radius}px`
    css.overflow = 'hidden'
  }
  const maxWidth = numberOf('maxWidth')
  if (Number.isFinite(maxWidth) && maxWidth > 0) {
    css.maxWidth = `${maxWidth}px`
    css.marginLeft = 'auto'
    css.marginRight = 'auto'
  }
  return css
}

// AI 创作区内边距：与后台预览一致，落在 .pv-ai 根节点上。
function creatorSpacingStyle(block: DecoBlock): Record<string, string> {
  const raw = block.props?.style
  const data = raw && typeof raw === 'object' && !Array.isArray(raw) ? (raw as Record<string, unknown>) : {}
  const numberOf = (key: string) => {
    const value = Number(data[key])
    return Number.isFinite(value) ? value : NaN
  }
  const padX = numberOf('paddingX')
  const padY = numberOf('paddingY')
  const pad = (key: string, fallback: number) => {
    const value = numberOf(key)
    return Number.isFinite(value) ? value : fallback
  }
  const top = pad('paddingTop', Number.isFinite(padY) ? padY : 56)
  const right = pad('paddingRight', Number.isFinite(padX) ? padX : 32)
  const bottom = pad('paddingBottom', Number.isFinite(padY) ? padY : 56)
  const left = pad('paddingLeft', Number.isFinite(padX) ? padX : 32)
  return { padding: `${top}px ${right}px ${bottom}px ${left}px` }
}

// 导航语言下拉：字符串来自物料，限制为中英两种。
function handleLocaleCommand(value: string) {
  setLocale(value === 'en' ? 'en' : 'zh')
}

// 导航右侧用户菜单退出登录：清理本地登录态并回到登录页。
async function handleLogout() {
  try {
    await clientAuthApi.logout()
  } catch {
    // 令牌过期等情况下也继续清理本地状态。
  }
  clearAuth()
  siteState.user = null
  router.push('/login')
}

// 分享页面：优先调用系统分享，不支持时复制当前链接。
async function sharePage() {
  const url = window.location.href
  if (navigator.share) {
    try {
      await navigator.share({ title: document.title, url })
    } catch {
      // 用户取消分享时不提示。
    }
    return
  }
  try {
    await navigator.clipboard.writeText(url)
    ElMessage.success(t('deco.linkCopied'))
  } catch {
    ElMessage.info(url)
  }
}

// 公开作品：进入作品详情页，与 WAP 端一致；不提供下载入口。
function openWork(index: number) {
  const item = works.value[index]
  if (!item) return
  setAssetDetail(item, false)
  void router.push({ path: '/asset-detail', query: assetDetailQuery(item, false) })
}

// 我的资产：进入资产详情页，允许下载原文件。
function openAsset(index: number) {
  const item = myAssets.value[index]
  if (!item) return
  setAssetDetail(item, true)
  void router.push({ path: '/asset-detail', query: assetDetailQuery(item, true) })
}

// 下载当前放大的图片：优先可 blob 按原文件名保存，失败时退化为直接打开。
async function downloadViewerImage() {
  const item = viewerAsset.value
  const url = item?.url || viewerImages.value[0]
  if (!url) return
  const name = item?.fileId || url.split('?')[0].split('/').pop() || 'image'
  try {
    const res = await fetch(url)
    if (!res.ok) throw new Error('fetch failed')
    const blob = await res.blob()
    const href = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = href
    link.download = name
    link.click()
    URL.revokeObjectURL(href)
  } catch {
    window.open(url, '_blank', 'noopener')
  }
}

function closePreview() {
  preview.value = null
}

function isVideo(item: AIAsset): boolean {
  return /^video\//i.test(item.mime || '') || item.kind === 'video' || item.kind === 'digital'
}

function isAudio(item: AIAsset): boolean {
  return /^audio\//i.test(item.mime || '') || /audio|music|tts/.test(item.kind)
}

// 弹窗标题取提示词，过长时截断，避免标题换行挤占内容。
const PREVIEW_TITLE_MAX = 30
const previewTitle = computed(() => {
  const item = preview.value
  if (!item) return t('preview.work')
  const prompt = item.meta && typeof item.meta === 'object' ? item.meta.prompt : ''
  const raw = String(prompt || kindLabel(item.kind) || t('preview.work'))
  const chars = Array.from(raw)
  return chars.length > PREVIEW_TITLE_MAX ? `${chars.slice(0, PREVIEW_TITLE_MAX).join('')}…` : raw
})

// ---------- 页面级样式（与后台装修「页面」样式保持一致） ----------
const pageStyle = computed<Record<string, unknown>>(() => {
  const raw = props.pageStyle
  return raw && typeof raw === 'object' && !Array.isArray(raw) ? raw : {}
})

const pageCss = computed<CSSProperties>(() => {
  const raw = pageStyle.value
  const css: CSSProperties = {}
  const text = (key: string) => String(raw[key] ?? '').trim()
  const number = (key: string) => {
    const value = Number(raw[key])
    return Number.isFinite(value) ? value : 0
  }
  // 页面配色引用站点变量：浏览者切换配色风格时底色/文字/主色一起变化。
  if (text('background')) css.background = 'var(--site-bg)'
  if (text('backgroundImage')) {
    css.backgroundImage = `url(${text('backgroundImage')})`
    const fit = text('imageFit')
    css.backgroundSize = fit === 'fill' ? '100% 100%' : fit === 'none' ? 'auto' : fit || 'cover'
    css.backgroundPosition = 'center'
    css.backgroundRepeat = 'no-repeat'
  }
  if (text('color')) css.color = 'var(--site-ink)'
  if (number('fontSize') > 0) css.fontSize = `${number('fontSize')}px`
  if (number('radius') > 0) css.borderRadius = `${number('radius')}px`
  if (text('accent')) (css as Record<string, unknown>)['--pv-accent'] = 'var(--site-brand)'
  return css
})

// 装修配色（主色 背景/文字色）同步到全站：非装修页面（登录、对话等）跟随统一配色。
watch(
  () => pageStyle.value,
  (style) => applyDecoScheme(style),
  { immediate: true, deep: true },
)

// 页面内容层：最大宽度居中。导航 侧栏等布局组件用 GlobalShell 在应用级渲染，
// 这里只负责页面内容物料。
const innerCss = computed<CSSProperties>(() => {
  const css: CSSProperties = {}
  const maxWidth = Number(pageStyle.value.maxWidth)
  if (Number.isFinite(maxWidth) && maxWidth > 0) {
    css.maxWidth = `${maxWidth}px`
    css.marginLeft = 'auto'
    css.marginRight = 'auto'
  }
  return css
})

// 组件外层只承担外间距与限宽，背景由物料自身绘制，避免出现双重留白。
// container=true 用于「应用容器」这类不经过 DecoBlockView 的区块：应用界面不读取区块样式，
// 背景、内边距需要在包装层生效，否则装修里调整的内边距在用户端看不到变化。
function blockWrapStyle(block: DecoBlock, container = false): CSSProperties {
  const raw = block.props?.style
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {
    padding: '24px',
  }
  const css: CSSProperties = {}
  const data = raw as Record<string, unknown>
  const has = (key: string) => data[key] !== undefined && data[key] !== null && data[key] !== ''
  const number = (key: string) => {
    const value = Number(data[key])
    return Number.isFinite(value) ? value : 0
  }
  if (number('maxWidth') > 0) {
    css.maxWidth = `${number('maxWidth')}px`
    css.marginLeft = 'auto'
    css.marginRight = 'auto'
  }
  if (has('marginX')) {
    css.marginLeft = `${number('marginX')}px`
    css.marginRight = `${number('marginX')}px`
  }
  if (has('marginY')) {
    css.marginTop = `${number('marginY')}px`
    css.marginBottom = `${number('marginY')}px`
  }
  // 四向间距：单边设置优先于上下 / 左右成对值。
  const side = (key: string, pairKey: string, prop: 'marginTop' | 'marginRight' | 'marginBottom' | 'marginLeft') => {
    if (has(key)) css[prop] = `${number(key)}px`
    else if (has(pairKey)) css[prop] = `${number(pairKey)}px`
  }
  side('marginTop', 'marginY', 'marginTop')
  side('marginRight', 'marginX', 'marginRight')
  side('marginBottom', 'marginY', 'marginBottom')
  side('marginLeft', 'marginX', 'marginLeft')
  if (container) {
    // 内边距：单边设置优先于上与左右成对值；应用容器未设置时按端使用默认值，
    // 应用界面自身的页面留白已迁移到容器，保证装修里看到的内间距就是实际生效值。
    const padDefaults =
      block.type === 'appView' && siteTerminal.value === 'wap'
        ? { top: 14, right: 16, bottom: 32, left: 16 }
        : null
    const pad = (
      key: string,
      pairKey: string,
      prop: 'paddingTop' | 'paddingRight' | 'paddingBottom' | 'paddingLeft',
      fallback: number,
    ) => {
      if (has(key)) css[prop] = `${number(key)}px`
      else if (has(pairKey)) css[prop] = `${number(pairKey)}px`
      else if (padDefaults) css[prop] = `${fallback}px`
    }
    pad('paddingTop', 'paddingY', 'paddingTop', padDefaults ? padDefaults.top : 0)
    pad('paddingRight', 'paddingX', 'paddingRight', padDefaults ? padDefaults.right : 0)
    pad('paddingBottom', 'paddingY', 'paddingBottom', padDefaults ? padDefaults.bottom : 0)
    pad('paddingLeft', 'paddingX', 'paddingLeft', padDefaults ? padDefaults.left : 0)
    const background = String(data.background ?? '').trim()
    if (background) css.background = background
    const image = String(data.backgroundImage ?? '').trim()
    if (image) {
      css.backgroundImage = `url(${image})`
      const fit = String(data.imageFit ?? '').trim()
      css.backgroundSize = fit === 'fill' ? '100% 100%' : fit === 'none' ? 'auto' : fit || 'cover'
      css.backgroundPosition = 'center'
      css.backgroundRepeat = 'no-repeat'
    }
    if (number('radius') > 0) css.borderRadius = `${number('radius')}px`
  }
  return css
}

// 吸顶 / 浮层 / 导航类物料不加外层容器，避免限制 sticky 与固定定位。
function directRender(block: DecoBlock): boolean {
  return block.type === 'navbar' || block.type === 'float' || propBoolean(block, 'sticky')
}

// ---------- 动态数据 ----------
// 应用中心：站点已启用的应用，字段与装修占位数据保持同名。
const appCards = computed<Array<Record<string, unknown>>>(() =>
  apps.value.map((app) => ({
    name: app.name,
    summary: app.summary || app.description,
    icon: app.icon,
    // 应用配置了封面图时优先展示封面，未配置时回退图标。
    image: app.cover || '',
    entryPath: app.entryPath,
    category: app.category,
  })),
)

// 作品与资产统一转为装修物料需要的展示字段。
const KIND_LABEL_KEYS: Record<string, string> = {
  image: 'detail.kindImage',
  video: 'detail.kindVideo',
  audio: 'detail.kindAudio',
  music: 'detail.kindAudio',
  tts: 'detail.kindAudio',
  digital: 'detail.kindDigital',
}

function kindLabel(kind: string): string {
  const key = KIND_LABEL_KEYS[kind]
  return key ? t(key) : ''
}

function mediaKind(kind: string): string {
  // 音乐与语音 音频使用不同封面，保留 music 类型以便前端区分。
  if (kind === 'music') return 'music'
  return /tts|audio/.test(kind) ? 'audio' : kind
}

function assetCard(item: AIAsset, withDate = false): Record<string, unknown> {
  const cover = item.thumbUrl || (/^image\//i.test(item.mime || '') ? item.url : '')
  const prompt = item.meta && typeof item.meta === 'object' ? item.meta.prompt : ''
  const card: Record<string, unknown> = {
    image: cover,
    title: String(prompt || kindLabel(item.kind) || t('works.untitled')),
    author: item.userName || '',
    link: cover,
    kind: mediaKind(item.kind),
    url: item.url,
  }
  if (withDate) {
    const date = new Date(item.createdAt)
    card.date = Number.isNaN(date.getTime())
      ? ''
      : `${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')} ${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
  }
  return card
}

// 作品列表：审核通过的公开作品，未登录也能浏览。
const workCards = computed<Array<Record<string, unknown>>>(() =>
  works.value.map((work) => assetCard(work)),
)

// 我的资产：登录后自动获取当前用户的资产。
const assetCards = computed<Array<Record<string, unknown>>>(() =>
  myAssets.value.map((item) => assetCard(item, true)),
)

// 每页条数：沿用「我的资产」物料配置的 pageSize（默认 12，上限 60）。
function assetsPageSize(block?: DecoBlock | null): number {
  return block ? Math.min(Math.max(num(block, 'pageSize', 12), 1), 60) : 12
}

async function loadMyAssets(force = false) {
  // 已加载且非强制刷新时复用结果；进行中的请求直接复用，避免同一接口重复调用。
  if (!force && assetsLoaded.value) return
  if (assetsTask) return assetsTask
  assetsTask = (async () => {
    if (!getToken()) {
      myAssets.value = []
      assetsHasMore.value = false
      assetsTotal.value = 0
      assetsLoaded.value = true
      return
    }
    assetsLoading.value = true
    try {
      const size = assetsPageSize(myAssetsBlock.value)
      const res = await clientAiApi.assets({ page: 1, pageSize: size })
      const list = res.list || []
      myAssets.value = list
      assetsPage.value = 1
      assetsTotal.value = res.total ?? list.length
      // 不足一页说明已到末尾，停止继续加载。
      assetsHasMore.value = list.length >= size
      assetsLoaded.value = true
    } catch {
      myAssets.value = []
      assetsHasMore.value = false
    } finally {
      assetsLoading.value = false
      void nextTick(setupAssetsObserver)
    }
  })()
  try {
    await assetsTask
  } finally {
    assetsTask = null
  }
}

// 滚动触底加载下一页：追加到现有列表，失败时保留已加载内容。
async function loadMoreAssets() {
  if (assetsLoading.value || assetsLoadingMore.value || !assetsHasMore.value) return
  const size = assetsPageSize(myAssetsBlock.value)
  const page = assetsPage.value + 1
  assetsLoadingMore.value = true
  try {
    const res = await clientAiApi.assets({ page, pageSize: size })
    const list = res.list || []
    myAssets.value = myAssets.value.concat(list)
    assetsPage.value = page
    assetsHasMore.value = list.length >= size
  } catch {
    // 加载失败保持当前列表，等待下次触底重试。
  } finally {
    assetsLoadingMore.value = false
    void nextTick(setupAssetsObserver)
  }
}

// 资产列表哨兵：进入视口前 120px 提前加载，避免滚动卡顿。
function setupAssetsObserver() {
  if (typeof IntersectionObserver === 'undefined') return
  if (assetsObserver) {
    assetsObserver.disconnect()
    assetsObserver = null
  }
  if (!assetsSentinel.value) return
  assetsObserver = new IntersectionObserver(
    (entries) => {
      if (entries.some((entry) => entry.isIntersecting)) void loadMoreAssets()
    },
    { rootMargin: '120px 0px' },
  )
  assetsObserver.observe(assetsSentinel.value)
}

// 个人信息物料：登录后展示真实昵称、头像、余额与会员信息。
// 挂载与装修数据变化可能先后触发加载，进行中直接复用，避免资料/资产接口重复请求。
let profileLoading = false

async function loadProfile() {
  if (profileLoading) return
  if (!getToken()) {
    profileRaw.value = null
    return
  }
  profileLoading = true
  try {
    // 作品数取当前用户资产总数：页面已有资产列表时复用同一次请求，避免重复调用。
    const assetsCount = hasType('assets')
      ? loadMyAssets().then(() => assetsTotal.value)
      : clientAiApi
          .assets({ page: 1, pageSize: 1 })
          .then((res) => res.total ?? 0)
          .catch(() => 0)
    // 余额与会员信息由资料接口返回真实数据。
    const [me, created] = await Promise.all([clientAuthApi.profile(), assetsCount])
    const joinedAt = new Date(me.createdAt).getTime()
    const joined = Number.isNaN(joinedAt)
      ? 0
      : Math.max(1, Math.floor((Date.now() - joinedAt) / 86400000))
    profileRaw.value = {
      nickname: me.nickname || me.phone || me.email,
      avatar: me.avatar,
      created,
      joined,
      points: me.walletBalance,
      planName: me.planName,
    }
  } catch {
    profileRaw.value = null
  } finally {
    profileLoading = false
  }
}

// 应用页不渲染容器外的公开作品列表，也就无需绑定分页哨兵。
const masonryBlock = computed(() =>
  isAppPage.value ? null : normalizedBlocks.value.find((block) => block.type === 'masonry') || null,
)

// 每页条数：沿用装修里配置的 limit（默认 24，上限 60），作为分页大小。
function worksLimit(block?: DecoBlock | null): number {
  return block ? Math.min(Math.max(num(block, 'limit', 24), 1), 60) : 24
}

async function loadWorks(block?: DecoBlock | null) {
  const limit = worksLimit(block)
  const kind = worksKind.value === 'all' ? '' : worksKind.value
  worksLoading.value = true
  try {
    const list = await clientAiApi.publicWorks({ kind, limit, page: 1 })
    works.value = list
    worksPage.value = 1
    // 返回条数不足一页说明已到末尾，停止继续加载。
    worksHasMore.value = list.length >= limit
  } catch {
    works.value = []
    worksHasMore.value = false
  } finally {
    worksLoading.value = false
    // 重新绑定哨兵：列表变化后若哨兵仍在视口内，可继续自动加载下一页。
    void nextTick(setupWorksObserver)
  }
}

// 滚动触底加载下一页：追加到现有列表，失败时保留已加载内容。
async function loadMoreWorks() {
  if (worksLoading.value || worksLoadingMore.value || !worksHasMore.value) return
  const limit = worksLimit(masonryBlock.value)
  const kind = worksKind.value === 'all' ? '' : worksKind.value
  const page = worksPage.value + 1
  worksLoadingMore.value = true
  try {
    const list = await clientAiApi.publicWorks({ kind, limit, page })
    works.value = works.value.concat(list)
    worksPage.value = page
    worksHasMore.value = list.length >= limit
  } catch {
    // 加载失败保持当前列表，等待下次触底重请
  } finally {
    worksLoadingMore.value = false
    void nextTick(setupWorksObserver)
  }
}

// 用哨兵元素监听触底：进入视口前 120px 就提前加载，避免滚动卡顿。
function setupWorksObserver() {
  if (typeof IntersectionObserver === 'undefined') return
  if (worksObserver) {
    worksObserver.disconnect()
    worksObserver = null
  }
  if (!worksSentinel.value) return
  worksObserver = new IntersectionObserver(
    (entries) => {
      if (entries.some((entry) => entry.isIntersecting)) void loadMoreWorks()
    },
    { rootMargin: '120px 0px' },
  )
  worksObserver.observe(worksSentinel.value)
}

function selectKind(tag: string) {
  if (worksKind.value === tag) return
  worksKind.value = tag
}

// 应用列表每次渲染重新请求：安装或启用新应用后进入页面即可看到最新列表。
const appsLoaded = ref(false)
const appsLoading = ref(false)

async function loadApps() {
  if (appsLoaded.value || appsLoading.value) return
  appsLoading.value = true
  try {
    apps.value = await sitePluginApps(true)
  } catch {
    apps.value = []
  } finally {
    appsLoaded.value = true
    appsLoading.value = false
  }
}

function hasType(type: string): boolean {
  return normalizedBlocks.value.some((block) => block.type === type)
}

onErrorCaptured((error) => {
  console.error('[deco] block render error', error)
  renderError.value = true
  return false
})

onMounted(() => {
  if (hasType('apps')) void loadApps()
  if (hasType('assets')) void loadMyAssets()
  if (hasType('profile')) void loadProfile()
  if (masonryBlock.value) void loadWorks(masonryBlock.value)
})

watch(worksKind, () => void loadWorks(masonryBlock.value))

// 作品区块挂载或装修数据变化后，重新绑定触底哨兵。
watch(
  () => masonryBlock.value,
  () => {
    void nextTick(setupWorksObserver)
  },
  { flush: 'post', immediate: true },
)

// 资产区块挂载后同样绑定触底哨兵。
watch(
  () => myAssetsBlock.value,
  () => {
    void nextTick(setupAssetsObserver)
  },
  { flush: 'post', immediate: true },
)

// 页面切换或装修数据更新时重新拉取自动获取类物料的数据。
watch(normalizedBlocks, (list) => {
  if (list.some((block) => block.type === 'apps') && !apps.value.length) void loadApps()
  if (list.some((block) => block.type === 'assets')) void loadMyAssets()
  if (list.some((block) => block.type === 'profile') && !profileCard.value) void loadProfile()
  if (list.some((block) => block.type === 'masonry')) void loadWorks(masonryBlock.value)
})

// 页面底色同步组 App 外层容器：页面高度不足一屏时，底部与左右留白也使用页面背景色。
watch(
  () => pageCss.value.background,
  (background) => {
    siteState.pageBg = typeof background === 'string' ? background : ''
  },
  { immediate: true },
)
onUnmounted(() => {
  siteState.pageBg = ''
  if (worksObserver) {
    worksObserver.disconnect()
    worksObserver = null
  }
  if (assetsObserver) {
    assetsObserver.disconnect()
    assetsObserver = null
  }
})

let clock: ReturnType<typeof setInterval> | null = null
onMounted(() => {
  clock = setInterval(() => (now.value = Date.now()), 30000)
})
onUnmounted(() => {
  if (clock) {
    clearInterval(clock)
    clock = null
  }
})
</script>

<template>
  <div v-if="renderError" class="deco-unknown">{{ t('deco.renderError') }}</div>
  <div v-else class="deco-page" :style="pageCss">
    <div class="deco-inner" :style="innerCss">
      <template v-for="block in visibleBlocks" :key="block.id">
        <DecoBlockView
          v-if="directRender(block)"
          :block="block"
          :apps="appCards"
          :works="workCards"
          :assets="assetCards"
          :profile="profileCard || undefined"
          :active-filter="worksKind"
          :current-path="route.path"
          :user="siteState.user"
          :logout-label="t('nav.logout')"
          :scheme="siteState.scheme"
          :schemes="COLOR_SCHEMES"
          :locale="locale"
          :localize="transText"
          @filter="selectKind"
          @navigate="go"
          @logout="handleLogout"
          @switch-scheme="applySiteScheme"
          @switch-locale="handleLocaleCommand"
          @open-work="openWork"
          @open-asset="openAsset"
        />
        <!-- AI 创作区在当前区块内完成创作，不跳转其他页面 -->
        <div
          v-else-if="block.type === 'aiCreator'"
          class="deco-block"
          :style="{ ...blockWrapStyle(block), ...creatorFrameStyle(block) }"
        >
          <InlineAiCreator :block="block" :box-style="creatorSpacingStyle(block)" />
        </div>
        <!-- 应用交互区：展开编辑后可能作为独立区块存在，挂载应用真实视图 -->
        <div
          v-else-if="appMaterialDefinition(block.type)?.view === 'composer'"
          class="deco-block"
          :style="blockWrapStyle(block, true)"
        >
          <AppUIView :blocks="[block]" :app="props.app" :app-code="props.appCode" />
        </div>
        <!-- 应用容器：UI JSON 模式按应用区渲染，历史页面挂载内置组件或前端模块 -->
        <div
          v-else-if="block.type === 'appView'"
          class="deco-block"
          data-app-view
          :style="bare ? {} : blockWrapStyle(block, true)"
        >
          <!-- UI JSON 模式：按应用自带的区块列表渲染，与后台画布同源 -->
          <AppUIView
            v-if="appUIs.get(block.id)"
            :blocks="appUIs.get(block.id)!.blocks"
            :app="props.app"
            :app-code="props.appCode"
            :title="str(block, 'title')"
            :subtitle="str(block, 'subtitle')"
            :works-show="worksShowOf(block)"
            :works-limit="worksLimitOf(block)"
            :works-columns="worksColumnsOf(block)"
          >
            <template #block="{ block: inner }">
              <div v-if="isAppMaterial(inner)" class="deco-block" :style="blockWrapStyle(inner)">
                <AppMaterialView :block="inner" :app="props.app" :app-code="props.appCode" inset />
              </div>
              <div v-else class="deco-block" :style="blockWrapStyle(inner)">
                <DecoBlockView
                  :block="inner"
                  :apps="appCards"
                  :works="workCards"
                  :assets="assetCards"
                  :profile="profileCard || undefined"
                  :active-filter="worksKind"
                  :current-path="route.path"
                  :user="siteState.user"
                  :logout-label="t('nav.logout')"
                  :scheme="siteState.scheme"
                  :schemes="COLOR_SCHEMES"
                  :locale="locale"
                  :localize="transText"
                  @filter="selectKind"
                  @navigate="go"
                  @logout="handleLogout"
                  @switch-scheme="applySiteScheme"
                  @switch-locale="handleLocaleCommand"
                  @open-work="openWork"
                  @open-asset="openAsset"
                />
              </div>
            </template>
          </AppUIView>
          <template v-else>
            <!-- 历史页面：内置应用直接渲染原页面组件，外部应用挂载前端模块 -->
            <component
              :is="appViewComponent"
              v-if="appViewComponent"
              :title="str(block, 'title')"
              :subtitle="str(block, 'subtitle')"
            />
            <AppModuleView
              v-else-if="props.app && (!str(block, 'code') || str(block, 'code') === props.appCode || str(block, 'code') === props.app.code)"
              :app="props.app"
            />
            <div v-else class="pv-muted">{{ t('deco.appContainer') }}{{ str(block, 'code') || props.appCode || t('deco.appUnspecified') }}</div>
          </template>
        </div>
        <!-- 应用专属物料：由应用注册表或插件入口模块渲染 -->
        <div
          v-else-if="isAppMaterial(block)"
          class="deco-block"
          :style="blockWrapStyle(block)"
        >
          <AppMaterialView :block="block" :app="props.app" :app-code="props.appCode" />
        </div>
        <div
          v-else
          class="deco-block"
          :style="blockWrapStyle(block)"
        >
          <DecoBlockView
            :block="block"
            :apps="appCards"
            :works="workCards"
            :assets="assetCards"
            :profile="profileCard || undefined"
            :active-filter="worksKind"
            :current-path="route.path"
            :user="siteState.user"
            :logout-label="t('nav.logout')"
            :scheme="siteState.scheme"
            :schemes="COLOR_SCHEMES"
            :locale="locale"
            :localize="transText"
            @filter="selectKind"
            @navigate="go"
            @logout="handleLogout"
            @switch-scheme="applySiteScheme"
            @switch-locale="handleLocaleCommand"
            @open-work="openWork"
            @open-asset="openAsset"
          />
        </div>
      </template>
      <!-- 作品列表滚动触底加载哨兵：进入视口前自动加载下一页，也可点击加载 -->
      <div v-if="masonryBlock" ref="worksSentinel" class="deco-works-more" @click="loadMoreWorks">
        <span v-if="worksLoadingMore">{{ t('works.loadingMore') }}</span>
        <span v-else-if="worksHasMore">{{ t('works.loadMore') }}</span>
        <span v-else-if="works.length">{{ t('works.noMore') }}</span>
      </div>
      <!-- 我的资产滚动触底加载哨兵：与作品列表一致，自动加载 + 点击加载 -->
      <div v-if="myAssetsBlock" ref="assetsSentinel" class="deco-works-more" @click="loadMoreAssets">
        <span v-if="assetsLoadingMore">{{ t('works.loadingMore') }}</span>
        <span v-else-if="assetsHasMore">{{ t('works.loadMore') }}</span>
        <span v-else-if="myAssets.length">{{ t('works.noMore') }}</span>
      </div>
    </div>

    <!-- 图片使用框架自带查看器放大预览，工具栏最右侧增加下载 -->
    <el-image-viewer
      v-if="viewerVisible"
      :url-list="viewerImages"
      :z-index="3000"
      teleported
      hide-on-click-modal
      @close="viewerVisible = false; viewerAsset = null"
    >
      <template #toolbar="{ actions, reset }">
        <el-icon @click="actions('zoomOut')"><ZoomOut /></el-icon>
        <el-icon @click="actions('zoomIn')"><ZoomIn /></el-icon>
        <i class="el-image-viewer__actions__divider" />
        <el-icon @click="reset"><FullScreen /></el-icon>
        <i class="el-image-viewer__actions__divider" />
        <el-icon @click="actions('anticlockwise')"><RefreshLeft /></el-icon>
        <el-icon @click="actions('clockwise')"><RefreshRight /></el-icon>
        <i class="el-image-viewer__actions__divider" />
        <el-icon v-if="allowDownload" class="deco-viewer__download" @click="downloadViewerImage"><Download /></el-icon>
      </template>
    </el-image-viewer>

    <!-- 公开作品 / 我的资产预览 -->
    <el-dialog
      v-model="previewVisible"
      :title="previewTitle"
      width="720px"
      destroy-on-close
      @closed="closePreview"
    >
      <div v-if="preview" class="deco-preview">
        <MediaPlayer v-if="isVideo(preview)" :src="preview.url" kind="video" />
        <MediaPlayer v-else-if="isAudio(preview)" :src="preview.url" kind="audio" />
        <a v-else :href="preview.url" target="_blank" rel="noopener">{{ t('preview.open') }}</a>
        <p class="deco-preview__meta">{{ preview.userName || t('preview.anonymous') }} · {{ preview.createdAt }}</p>
        <a
          v-if="allowDownload"
          :href="preview.url"
          :download="preview.fileId || true"
          target="_blank"
          rel="noopener"
          class="deco-preview__download"
        >
          {{ t('preview.download') }}
        </a>
      </div>
    </el-dialog>
  </div>
</template>

<style scoped>
.deco-page {
  min-height: 100%;
  /* 作为路由页面的弹性子项撑满剩余高度：页面背景色在内容不足时也铺满整屏。 */
  flex: 1 1 auto;
  visibility: visible;
}

.deco-inner {
  display: flex;
  flex-direction: column;
  min-height: 100%;
}

.deco-block {
  width: 100%;
}

.deco-unknown {
  padding: 20px;
  border-radius: 12px;
  background: #fff7ed;
  color: #b45309;
  font-size: 13px;
}

/* 作品列表触底加载提示 */
.deco-works-more {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px 4px;
  color: var(--pv-muted, #94a3b8);
  font-size: 13px;
  cursor: pointer;
}

.deco-preview {
  display: flex;
  flex-direction: column;
  gap: 12px;
  align-items: flex-start;
}

.deco-viewer__download {
  cursor: pointer;
}

.deco-viewer__download:hover {
  color: #6aa1ff;
}

.deco-preview__meta {
  margin: 0;
  color: #94a3b8;
  font-size: 12.5px;
}

.deco-preview__download {
  color: #2563eb;
  font-size: 13px;
}
</style>
