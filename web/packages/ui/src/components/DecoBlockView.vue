<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { DecoBlock } from '@cs/api-sdk'
import { AI_CREATOR_MODES, itemString, propBoolean, propItems, propNumber, propString, shadowStyle } from '@cs/page-schema'
import { iconOf } from './icons'
import { t } from '../i18n'
import { thumbSrc } from '../utils/media'
import audioCover from '../assets/audio-cover.png'
import musicCover from '../assets/music-cover.png'

const props = defineProps<{
  block: DecoBlock
  editing?: boolean
  // 站点动态数据：应用中心、作品列表、我的资产与登录用户资料。
  apps?: Array<Record<string, unknown>>
  works?: Array<Record<string, unknown>>
  assets?: Array<Record<string, unknown>>
  profile?: Record<string, unknown>
  // 作品列表当前选中的分类（对应 filters 中的值）。
  activeFilter?: string
  // 当前站点路由，用于底部标签栏高亮。
  currentPath?: string
  // 当前登录用户：导航右侧的登录按钮按登录态显示头像与昵称，
  // 下拉菜单顶部展示会员状态与钱包余额。
  user?: {
    nickname?: string
    avatar?: string
    level?: string
    planName?: string
    planExpireAt?: string | null
    walletBalance?: number
  } | null
  // 用户菜单里的「退出登录」文案（由站点按语言传入）。
  logoutLabel?: string
  // 用户菜单里的「邀请有礼」文案（由站点按语言传入）。
  inviteLabel?: string
  // 用户菜单顶部会员信息文案（由站点按语言传入）。
  balanceLabel?: string
  expireLabel?: string
  noMemberLabel?: string
  rechargeLabel?: string
  // 用户菜单里的其它入口文案（由站点按语言传入）。
  profileLabel?: string
  assetsLabel?: string
  ledgerLabel?: string
  // 当前配色风格 key 与可选方案：导航「风格」按钮渲染为下拉选择。
  scheme?: string
  schemes?: Array<{ key: string; name: string; accent: string }>
  // 当前语言（zh / en）：导航「语言」按钮渲染为下拉选择。
  locale?: string
  // 把装修数据里的常见固定文案按当前语言替换。
  localize?: (value: string) => string
  // 外部控制侧边栏收起状态（如 PC 小屏自动收起）；不传则由组件内部维护。
  collapsed?: boolean
}>()
const emit = defineEmits<{
  'update:collapsed': [value: boolean]
  filter: [tag: string]
  navigate: [link: string, mode?: 'page' | 'modal']
  // 提交 AI 创作输入：mode 为物料配置的模式名称。
  'submit-ai': [payload: { text: string; mode: string }]
  // 打开作品 / 资产预览：index 对应传入数据数组的下标。
  'open-work': [index: number]
  'open-asset': [index: number]
  // 导航右侧用户菜单的退出登录。
  logout: []
  // 导航右侧「风格 / 语言」下拉选择。
  'switch-scheme': [key: string]
  'switch-locale': [value: string]
}>()

// 侧边栏收起状态，收起后仅保留图标，宽度由「收起后宽度」控制。
const innerCollapsed = ref(false)

// 同步外部传入的收起状态：小屏自动收起、宽屏自动展开。
watch(
  () => props.collapsed,
  (value) => {
    if (typeof value === 'boolean') innerCollapsed.value = value
  },
  { immediate: true },
)

function toggleSidebar() {
  innerCollapsed.value = !innerCollapsed.value
  emit('update:collapsed', innerCollapsed.value)
}

function sidebarWidth(): number {
  if (innerCollapsed.value) return Math.max(propNumber(props.block, 'collapsedWidth', 64), 40)
  return propNumber(props.block, 'width', 200)
}

// 吸顶导航滚动后切换背景色：监听所有滚动容器（预览区、站端页面）。
const rootEl = ref<HTMLElement | null>(null)
const scrolled = ref(false)
// 倒计时秒级刷新标记，站点态每秒递增触发重新计算。
const tick = ref(0)
let clockTimer: ReturnType<typeof setInterval> | null = null
const scrollable = computed(
  () => props.block.type === 'navbar' && propBoolean(props.block, 'sticky'),
)

function scrollParentOf(el: HTMLElement | null): HTMLElement | null {
  let node = el?.parentElement || null
  while (node) {
    const overflow = getComputedStyle(node).overflowY
    if (overflow === 'auto' || overflow === 'scroll' || overflow === 'overlay') return node
    node = node.parentElement
  }
  return null
}

// 吸顶偏移：导航自身或外层吸顶容器的 top（如 WAP 画布让出的状态栏高度）。
function stickyOffsetOf(el: HTMLElement): number {
  let node: HTMLElement | null = el
  for (let i = 0; i < 4 && node; i += 1) {
    const style = getComputedStyle(node)
    if (style.position === 'sticky' || style.position === '-webkit-sticky') {
      const top = Number.parseFloat(style.top)
      if (Number.isFinite(top)) return Math.max(top, 0)
    }
    node = node.parentElement
  }
  return 0
}

function updateScrolled() {
  const nav = rootEl.value?.querySelector('.pv-navbar') as HTMLElement | null
  if (!nav) {
    scrolled.value = false
    return
  }
  const container = scrollParentOf(nav)
  const containerTop = container ? container.getBoundingClientRect().top : 0
  const scrollTop = container ? container.scrollTop : window.scrollY
  const offset = stickyOffsetOf(nav)
  scrolled.value = scrollTop > 0 && nav.getBoundingClientRect().top <= containerTop + offset + 1
}

onMounted(() => {
  // 站点态倒计时按秒刷新，装修态保持静态便于编辑。
  if (!props.editing && props.block.type === 'countdown') {
    clockTimer = setInterval(() => (tick.value += 1), 1000)
  }
  // 首屏挂载后启动作品/资产列表的视口窗口化观察。
  remountWindowLists()
  // 装修画布滚动时也要切换背景，保证后台预览与站端一致。
  if (!scrollable.value) return
  document.addEventListener('scroll', updateScrolled, true)
  window.addEventListener('resize', updateScrolled)
  updateScrolled()
})

onBeforeUnmount(() => {
  if (clockTimer) {
    clearInterval(clockTimer)
    clockTimer = null
  }
  appsObserver?.disconnect()
  appsObserver = null
  worksWindowObserver?.disconnect()
  worksWindowObserver = null
  assetsWindowObserver?.disconnect()
  assetsWindowObserver = null
  document.removeEventListener('scroll', updateScrolled, true)
  window.removeEventListener('resize', updateScrolled)
})

// 组件文字颜色与字号以 CSS 变量的形式下发，避免各物料内置样式覆盖。
const rootStyle = computed<Record<string, string>>(() => {
  const style = props.block.props.style
  if (!style || typeof style !== 'object' || Array.isArray(style)) return {}
  const raw = style as Record<string, unknown>
  const vars: Record<string, string> = {}
  const color = String(raw.color ?? '').trim()
  if (color && !/gradient/i.test(color)) {
    vars['--pv-ink'] = color
    vars['--pv-muted'] = `color-mix(in srgb, ${color} 68%, transparent)`
  }
  const titleSize = Number(raw.titleSize)
  if (Number.isFinite(titleSize) && titleSize > 0) vars['--pv-title-size'] = `${titleSize}px`
  const textSize = Number(raw.textSize)
  if (Number.isFinite(textSize) && textSize > 0) vars['--pv-text-size'] = `${textSize}px`
  const background = String(raw.background ?? '').trim()
  if (background) {
    vars['--pv-bg'] = background
    // 背景同时画在组件根节点上，否则全屏浏览时只有物料内置背景生效，自定义背景会丢失。
    if (/gradient/i.test(background)) vars.backgroundImage = background
    else vars.backgroundColor = background
  }
  const backgroundImage = String(raw.backgroundImage ?? '').trim()
  if (backgroundImage) {
    const layer = `url(${backgroundImage})`
    vars.backgroundImage = vars.backgroundImage ? `${layer}, ${vars.backgroundImage}` : layer
    const fit = String(raw.imageFit ?? '').trim()
    vars.backgroundSize = fit === 'fill' ? '100% 100%' : fit === 'none' ? 'auto' : fit || 'cover'
    vars.backgroundPosition = 'center'
    vars.backgroundRepeat = 'no-repeat'
  }
  // 内外边距以变量下发，未设置时由各物料内置默认值兜底。
  const spacing = (key: string, name: string) => {
    if (raw[key] === undefined || raw[key] === null || raw[key] === '') return
    const value = Number(raw[key])
    if (Number.isFinite(value)) vars[name] = `${value}px`
  }
  spacing('paddingX', '--pv-pad-x')
  spacing('paddingY', '--pv-pad-y')
  // 四向内边距：单边优先，未设置时回退到上下 / 左右成对值。
  spacing('paddingTop', '--pv-pad-t')
  spacing('paddingRight', '--pv-pad-r')
  spacing('paddingBottom', '--pv-pad-b')
  spacing('paddingLeft', '--pv-pad-l')
  // 列表/按钮间距：配置后由样式表统一覆盖各列表容器。
  spacing('gap', '--pv-gap')
  // 外间距由外层容器（画布块 / 预览块）承担，组件内部置 0 避免重复留白。
  const hasValue = (key: string) => raw[key] !== undefined && raw[key] !== null && raw[key] !== ''
  if (hasValue('marginX')) vars['--pv-mar-x'] = '0px'
  if (hasValue('marginY')) vars['--pv-mar-y'] = '0px'
  if (hasValue('marginTop')) vars['--pv-mar-t'] = '0px'
  if (hasValue('marginRight')) vars['--pv-mar-r'] = '0px'
  if (hasValue('marginBottom')) vars['--pv-mar-b'] = '0px'
  if (hasValue('marginLeft')) vars['--pv-mar-l'] = '0px'
  const height = styleHeight()
  if (height > 0) vars['--pv-height'] = `${height}px`
  // 组件最大宽度：收窄组件自身并居中，0 表示铺满页面内容区。
  const maxWidth = Number(raw.maxWidth)
  if (Number.isFinite(maxWidth) && maxWidth > 0) vars['--pv-max-width'] = `${maxWidth}px`
  // 圆角需要组件自身裁剪，否则内部背景与图片会溢出直角。
  const radius = Number(raw.radius)
  if (Number.isFinite(radius) && radius > 0) {
    vars['--pv-radius'] = `${radius}px`
    vars.overflow = 'hidden'
  }
  return vars
})

// 列表/按钮间距是否已配置（0 或未设置时沿用物料默认间距）。
const gapSet = computed(() => {
  const style = props.block.props.style
  if (!style || typeof style !== 'object' || Array.isArray(style)) return false
  const value = Number((style as Record<string, unknown>).gap)
  return Number.isFinite(value) && value > 0
})

// 组件高度（0 表示自适应内容）。
function styleHeight(): number {
  const style = props.block.props.style
  if (!style || typeof style !== 'object' || Array.isArray(style)) return 0
  const value = Number((style as Record<string, unknown>).height)
  return Number.isFinite(value) && value > 0 ? value : 0
}

// 装修态禁止组件内的链接跳转；站点态把交互链接交给外层路由处理。
function onCaptureClick(event: MouseEvent) {
  const target = event.target as Element | null
  if (props.editing) {
    if (target?.closest?.('a')) event.preventDefault()
    return
  }
  const linkEl = target?.closest?.('[data-link]') as HTMLElement | null
  const link = linkEl?.dataset?.link || ''
  if (!link) return
  event.preventDefault()
  // 打开方式：登录/注册等链接可配置为弹窗打开，其余默认跳转页面。
  const mode = linkEl?.dataset?.mode === 'modal' ? 'modal' : 'page'
  emit('navigate', link, mode)
}

function s(key: string) {
  return propString(props.block, key)
}

// 点击事件以 event: 前缀存储，不生成链接地址，由站点执行对应交互。
function hrefOf(value: string) {
  return value && !value.startsWith('event:') ? value : undefined
}

function items(key: string) {
  return propItems(props.block, key)
}

// 登录按钮：已登录时替换为头像 + 昵称，点击进入个人中心。
function isLoginAction(item: Record<string, unknown>): boolean {
  const link = text(item, 'link')
  return link === '/login' || link.startsWith('/login?') || /登录|login|sign\s?in/i.test(text(item, 'label'))
}

// 顶部导航右侧按钮列表：每项可为文字、图标或图片。
function navbarActions(): Array<Record<string, unknown>> {
  const list = items('actions')
  const actions: Array<Record<string, unknown>> = list.length
    ? list
    : s('actionText')
      // 兼容旧版保存的单个登录按钮配置。
      ? [{ content: 'text', label: s('actionText'), variant: 'primary', link: s('actionLink') }]
      : []
  return actions.map((item) => {
    const label = text(item, 'label')
    const link = text(item, 'link')
    const iconName = text(item, 'icon')
    // 风格 / 语言按钮渲染为下拉选择，不再循环切换。
    // 兼容三种配置：内置事件链接、按钮文字、仅图标（文字被清空）。
    const schemeLike =
      link === 'event:switch-scheme' ||
      link === 'event:switch-theme' ||
      /风格|theme|style/i.test(label) ||
      (!label && /magic|brush|sunny|moon|palette/i.test(iconName))
    const localeLike =
      link === 'event:switch-locale' ||
      /语言|language|lang/i.test(label) ||
      (!label && /chat|lang|translat|global/i.test(iconName))
    if ((!link || link.startsWith('event:switch')) && schemeLike) {
      return { ...item, __kind: 'scheme' }
    }
    if ((!link || link.startsWith('event:switch')) && localeLike) {
      return { ...item, __kind: 'locale' }
    }
    if (props.user && isLoginAction(item)) {
      const avatar = String(props.user.avatar || '')
      return {
        ...item,
        content: avatar ? 'imageText' : 'text',
        image: avatar,
        label: String(props.user.nickname || t('nav.me')),
        link: '/me',
        variant: 'normal',
        __user: true,
      }
    }
    return item
  })
}

// 用户下拉菜单：退出登录交给站点清理登录态，其余入口按路由跳转。
function onUserCommand(command: string) {
  if (command === 'logout') {
    emit('logout')
    return
  }
  const routes: Record<string, string> = {
    settings: '/settings',
    invite: '/invite',
    assets: '/assets',
    ledger: '/ledger',
    recharge: '/recharge',
  }
  emit('navigate', routes[command] || '/me')
}

// 用户菜单顶部的会员名称：未开通会员时显示普通用户。
const memberName = computed(() => {
  const plan = String(props.user?.planName || '').trim()
  return plan || props.noMemberLabel || t('profile.regularUser')
})

// 会员到期时间：后端返回完整时间，菜单里只展示日期。
const memberExpire = computed(() => {
  const raw = String(props.user?.planExpireAt || '').trim()
  return raw ? raw.slice(0, 10) : ''
})

// 钱包余额：保留两位小数展示。
const memberBalance = computed(() => {
  const value = Number(props.user?.walletBalance ?? 0)
  return Number.isFinite(value) ? value.toFixed(2) : '0.00'
})

// 是否已开通会员：决定会员标签的强调样式。
const isMember = computed(() => Boolean(String(props.user?.planName || '').trim()))

// 配色风格下拉选择。
function onSchemeCommand(key: string) {
  emit('switch-scheme', key)
}

// 语言下拉选择。
function onLocaleCommand(value: string) {
  emit('switch-locale', value)
}

// 装修数据里的常见固定文案按当前语言替换。
function localizeText(value: string): string {
  return props.localize ? props.localize(value) : value
}

// 右侧按钮的内容组成：文字、图标、图片，或图标+文字、图片+文字。
function actionParts(item: Record<string, unknown>) {
  const content = text(item, 'content') || 'text'
  return {
    icon: content === 'icon' || content === 'iconText',
    image: content === 'image' || content === 'imageText',
    text: content === 'text' || content === 'iconText' || content === 'imageText',
  }
}

// 侧边栏标题支持文字 / 图标 / 图片及组合，与按钮项规则一致。
function sidebarTitleParts() {
  const content = s('titleContent') || 'text'
  return {
    icon: content === 'icon' || content === 'iconText',
    image: content === 'image' || content === 'imageText',
    text: content === 'text' || content === 'iconText' || content === 'imageText',
  }
}

function hasSidebarTitle(): boolean {
  const parts = sidebarTitleParts()
  if (parts.text && s('title')) return true
  if (parts.icon && s('titleIcon')) return true
  if (parts.image && s('titleImage')) return true
  return false
}

// 单张图片的显示方式（裁剪/完整/拉伸/原始）。
function fitStyle(value: string): Record<string, string> {
  const fit = String(value ?? '').trim()
  return fit ? { objectFit: fit } : {}
}

// 图片组件：多图列表，兼容旧的单图 url 配置。
function imageList(): Array<Record<string, unknown>> {
  const list = items('items').filter((item) => text(item, 'url'))
  if (list.length) return list
  if (s('url')) return [{ url: s('url'), title: s('title'), urlFit: s('urlFit') }]
  return []
}

function imageLayout() {
  return s('layout') || 'single'
}

function imageBoxStyle(item: Record<string, unknown>): Record<string, string> {
  return fitStyle(text(item, 'urlFit'))
}

// 顶部导航、AI 创作区、快捷入口、作品列表、页脚。
// 作品列表自动获取时用占位块演示，站端渲染时按数据源与每页数量拉取真实作品。
const WORKS_FILTER_KEYS: Record<string, string> = {
  all: 'me.kind.all',
  image: 'detail.kindImage',
  video: 'detail.kindVideo',
  audio: 'detail.kindAudio',
  digital: 'detail.kindDigital',
}

function worksFilterTags(): string[] {
  const raw = props.block.props.filters
  if (Array.isArray(raw)) {
    // 兼容旧版以对象存储的筛选项，统一回退到内置标签。
    const tags = raw.filter((tag): tag is string => typeof tag === 'string' && tag.trim() !== '')
    if (tags.length) return tags
  }
  return ['all', 'image', 'video']
}

function worksFilterLabel(tag: string): string {
  return WORKS_FILTER_KEYS[tag] ? t(WORKS_FILTER_KEYS[tag]) : localizeText(tag)
}

// 当前选中的筛选项：站点传入 activeFilter，装修态高亮第一项。
function activeFilterTag(): string {
  return props.activeFilter || worksFilterTags()[0]
}

// ---------- 站点交互 ----------
// AI 创作区：站点态可输入、切换模式并提交，按模式名称交给站点跳转创作页。
const aiText = ref('')
const aiMode = ref('')
const attachEl = ref<HTMLInputElement | null>(null)

// 创作模式是固定能力标签：兼容旧数据（对象数组）与新数据（字符串数组）。
function aiModes(): Array<Record<string, unknown>> {
  const raw = props.block.props.modes
  const list = Array.isArray(raw)
    ? raw
        .map((item) => (typeof item === 'string' ? { label: item } : (item as Record<string, unknown>)))
        .filter((item) => Boolean(text(item, 'label')))
    : []
  // 老装修数据没有保存模式时回退到固定模式，避免标签整块消失。
  if (list.length) return list
  return AI_CREATOR_MODES.map((label) => ({ label }))
}

function aiModeLabel(index: number): string {
  return text(aiModes()[index] || {}, 'label')
}

function activeAiMode(): string {
  return aiMode.value || aiModeLabel(0)
}

function selectAiMode(index: number) {
  aiMode.value = aiModeLabel(index)
}

function submitAi() {
  const value = aiText.value.trim()
  if (!value) return
  emit('submit-ai', { text: value, mode: activeAiMode() })
  aiText.value = ''
}

function chooseAttach() {
  attachEl.value?.click()
}

// 附件先转为提示词带入创作页，保持与站点现有能力一致。
function onAttachChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (file) {
    emit('submit-ai', { text: aiText.value.trim() || `${t('ai.attachRef')}${file.name}`, mode: activeAiMode() })
  }
  input.value = ''
  aiText.value = ''
}

// 作品卡片点击：站点态交给外层打开预览。
function openWork(index: number) {
  if (props.editing) return
  masonryHover.value = -1
  emit('open-work', index)
}

function openAsset(index: number) {
  if (props.editing) return
  emit('open-asset', index)
}

// 底部标签栏高亮：按当前路由匹配链接，未匹配时回落第一项。
const TAB_ALIASES: Record<string, string> = {
  '/ai': '/chat',
  '/works': '/p/works',
  '/account': '/me',
}

function isActiveTab(link: string, index: number): boolean {
  const path = props.currentPath
  if (!path) return index === 0
  const clean = (link || '').split('?')[0]
  const target = TAB_ALIASES[clean] || clean
  if (!target) return false
  if (path === target) return true
  return target !== '/' && path.startsWith(`${target}/`)
}

// 作品列表：站点态使用真实公开作品，装修态使用占位瀑布流。
function masonryItems(): Array<Record<string, unknown>> {
  if (!props.editing && props.works) {
    return props.works.map((item) => ({
      image: text(item, 'image'),
      title: text(item, 'title'),
      author: text(item, 'author'),
      link: text(item, 'link'),
      // 视频/音频没有封面图时按类型展示第 2 秒画面或音符图标。
      kind: text(item, 'kind'),
      url: text(item, 'url'),
    }))
  }
  const count = Math.min(Math.max(Number(s('limit')) || 12, 1), 24)
  // 瀑布流演示使用高低错落的占位高度，24 个高度互不相同，避免列与列之间出现规律对齐。
  const heights = [
    150, 380, 220, 470, 300, 170, 430, 250, 360, 130, 490, 280,
    200, 410, 160, 340, 450, 240, 370, 140, 320, 440, 190, 270,
  ]
  const titles = [
    '赛博城市夜景', '国风山水插画', '未来机械少女', '极简产品海报',
    '奇幻森林场景', '潮流潮玩手办', '电影感分镜', '抽象艺术实验',
    '国潮品牌视觉', '科幻飞船概念', '清新治愈插画', '光影人像特写',
  ]
  const authors = ['@灵感研究所', '@像素工坊', '@未来视觉', '@拾光画室']
  return Array.from({ length: count }, (_, index) => ({
    height: heights[index % heights.length],
    title: titles[index % titles.length],
    author: authors[index % authors.length],
  }))
}

function worksStyle(): Record<string, string> {
  const cols = masonryColumns()
  if (s('layout') === 'list') {
    return { display: 'grid', gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }
  }
  return { columnCount: String(cols) }
}

// 我的资产：数据自动获取，装修态按每页数量生成占位卡片演示。
const ASSET_SAMPLES = [
  { kind: 'image', title: '赛博城市夜景' },
  { kind: 'image', title: '国风山水插画' },
  { kind: 'video', title: '电影感镜头' },
  { kind: 'audio', title: '氛围背景音乐' },
  { kind: 'digital', title: '数字人口播视频' },
]

// 我的资产：标签切换在客户端按类型筛选，不重新请求数据。
const assetKind = ref('all')

// 我的资产筛选标签：视频与数字人分开显示；旧装修配置没有数字人时自动补一个标签。
function assetFilterTags(): string[] {
  const tags = worksFilterTags()
  if (tags.includes('video') && !tags.includes('digital')) {
    const out: string[] = []
    for (const tag of tags) {
      out.push(tag)
      if (tag === 'video') out.push('digital')
    }
    return out
  }
  return tags
}

function assetFilterTag(): string {
  const tags = assetFilterTags()
  return tags.includes(assetKind.value) ? assetKind.value : tags[0]
}

function assetItems(): Array<Record<string, unknown>> {
  if (!props.editing && props.assets) {
    const list = props.assets.map((item, index) => ({
      dataIndex: index,
      kind: text(item, 'kind'),
      title: text(item, 'title'),
      date: text(item, 'date'),
      image: text(item, 'image'),
      url: text(item, 'url'),
    }))
    const kind = assetFilterTag()
    return kind === 'all' ? list : list.filter((item) => item.kind === kind)
  }
  const count = Math.min(Math.max(Number(s('pageSize')) || 12, 1), 60)
  const dates = ['今天 14:20', '昨天 09:12', '11-18 16:40', '11-17 10:05', '11-15 20:31', '11-12 08:47']
  return Array.from({ length: count }, (_, index) => ({
    ...ASSET_SAMPLES[index % ASSET_SAMPLES.length],
    date: dates[index % dates.length],
  }))
}

function assetKindLabel(kind: string): string {
  const key = WORKS_FILTER_KEYS[kind]
  return key ? t(key) : t('detail.kindOther')
}

// 视频/数字人资产没有封面图时，用视频第 2 秒的画面充当封面，避免首帧黑屏。
function assetVideoCover(url: string): string {
  if (!url) return ''
  return /#t=/.test(url) ? url : `${url}#t=2`
}

// 列表缩略图：作品与资产卡片按展示宽度加载服务端小图，减少原图解码与内存占用。
const listThumbFailed = ref<Record<string, boolean>>({})
const listPosterFailed = ref<Record<string, boolean>>({})
// 瀑布流图片加载前按 3:4 占位，避免未加载图片高度为 0 导致触底加载连续触发多页。
const masonryLoaded = ref<Record<string, boolean>>({})

function listImageSrc(url: string, width = 480): string {
  if (!url) return ''
  return listThumbFailed.value[url] ? url : thumbSrc(url, width)
}

function listPosterSrc(url: string, width = 480): string {
  if (!url) return ''
  return thumbSrc(url, width, 2)
}

function onListImageError(url: string) {
  if (!url || listThumbFailed.value[url]) return
  listThumbFailed.value = { ...listThumbFailed.value, [url]: true }
}

function onListPosterError(url: string) {
  if (!url || listPosterFailed.value[url]) return
  listPosterFailed.value = { ...listPosterFailed.value, [url]: true }
}

function onMasonryImageLoad(src: string) {
  if (!src || masonryLoaded.value[src]) return
  masonryLoaded.value = { ...masonryLoaded.value, [src]: true }
}

function masonryPending(src: string): boolean {
  return Boolean(src) && !masonryLoaded.value[src]
}

// 电脑端作品列表：鼠标悬停视频卡片时播放预览，移出即移除播放器停止加载。
const masonryHover = ref(-1)

function onMasonryEnter(index: number) {
  if (props.editing) return
  masonryHover.value = index
}

function onMasonryLeave(index: number) {
  if (masonryHover.value === index) masonryHover.value = -1
}

// 悬停预览视频就绪后主动静音播放，避免浏览器自动播放策略拦截。
function playMasonryPreview(event: Event) {
  const video = event.target as HTMLVideoElement
  if (!video) return
  video.muted = true
  video.loop = true
  const task = video.play()
  if (task && typeof task.catch === 'function') task.catch(() => {})
}

// 列表窗口化：卡片滑出视口一定距离后卸载内部节点（图片/视频随之释放），
// 仅保留同高度的占位卡片，滚回视口时重新挂载，避免长列表累积占用内存。
const WINDOW_MARGIN = '600px 0px'
const worksHostEl = ref<HTMLElement | null>(null)
const assetsHostEl = ref<HTMLElement | null>(null)
const worksWindowShown = ref<Record<string, boolean>>({})
const worksWindowHeights = ref<Record<string, number>>({})
const assetsWindowShown = ref<Record<string, boolean>>({})
const assetsWindowHeights = ref<Record<string, number>>({})
let worksWindowObserver: IntersectionObserver | null = null
let assetsWindowObserver: IntersectionObserver | null = null

// 卡片窗口状态按「内容标识 + 位置」作为键，筛选切换、分页追加时不会误用旧卡片的高度。
function worksCardKey(item: any, index: number): string {
  const id = text(item, 'url') || text(item, 'image') || text(item, 'title') || 'work'
  return `${index}:${id}`
}

function assetCardKey(item: any, index: number): string {
  const id = item && item.dataIndex != null ? String(item.dataIndex) : text(item, 'url') || text(item, 'title') || 'asset'
  return `${index}:${id}`
}

function worksCardShown(item: any, index: number): boolean {
  if (props.editing) return true
  return worksWindowShown.value[worksCardKey(item, index)] !== false
}

function worksCardStyle(item: any, index: number): Record<string, string> | undefined {
  if (worksCardShown(item, index)) return undefined
  const height = worksWindowHeights.value[worksCardKey(item, index)]
  return { height: `${height && height > 0 ? height : 280}px` }
}

function assetCardShown(item: any, index: number): boolean {
  if (props.editing) return true
  return assetsWindowShown.value[assetCardKey(item, index)] !== false
}

function assetCardStyle(item: any, index: number): Record<string, string> | undefined {
  if (assetCardShown(item, index)) return undefined
  const height = assetsWindowHeights.value[assetCardKey(item, index)]
  return { height: `${height && height > 0 ? height : 220}px` }
}

function setupWindowObserver(kind: 'works' | 'assets') {
  if (kind === 'works') {
    worksWindowObserver?.disconnect()
    worksWindowObserver = null
  } else {
    assetsWindowObserver?.disconnect()
    assetsWindowObserver = null
  }
  const host = kind === 'works' ? worksHostEl.value : assetsHostEl.value
  if (!host || props.editing || typeof IntersectionObserver === 'undefined') return
  const shownRef = kind === 'works' ? worksWindowShown : assetsWindowShown
  const heightRef = kind === 'works' ? worksWindowHeights : assetsWindowHeights
  const observer = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        const el = entry.target as HTMLElement
        const key = el.dataset.windowKey || ''
        if (!key) continue
        if (entry.isIntersecting) {
          if (shownRef.value[key] !== true) shownRef.value[key] = true
          continue
        }
        // 卸载前记录卡片实际高度，保证滚动条与瀑布流/网格布局不跳动。
        const height = el.offsetHeight
        if (height > 0) heightRef.value[key] = height
        if (shownRef.value[key] !== false) shownRef.value[key] = false
        if (kind === 'works' && masonryHover.value !== -1) masonryHover.value = -1
      }
    },
    { rootMargin: WINDOW_MARGIN },
  )
  host.querySelectorAll<HTMLElement>('[data-window-key]').forEach((node) => observer.observe(node))
  if (kind === 'works') worksWindowObserver = observer
  else assetsWindowObserver = observer
}

function remountWindowLists() {
  void nextTick(() => {
    setupWindowObserver('works')
    setupWindowObserver('assets')
  })
}

// 切换区块、筛选或布局时清空缓存，按当前列表重新建立窗口。
watch(
  () =>
    [
      props.block?.id || '',
      props.block?.type || '',
      props.editing ? '1' : '0',
      props.activeFilter || '',
      assetKind.value,
      propString(props.block, 'layout') || '',
    ].join('|'),
  () => {
    worksWindowShown.value = {}
    worksWindowHeights.value = {}
    assetsWindowShown.value = {}
    assetsWindowHeights.value = {}
    masonryHover.value = -1
    remountWindowLists()
  },
)

// 追加分页 / 切换筛选后数据量变化时，重新观察新增的卡片节点。
watch(
  () => `${masonryItems().length}|${assetItems().length}`,
  () => remountWindowLists(),
  { flush: 'post' },
)

function assetIsVideo(kind: string): boolean {
  return kind === 'video' || kind === 'digital'
}

// 元数据就绪后跳到第 2 秒，浏览器会解码该时间点的画面作为封面。
function seekAssetCover(event: Event) {
  const video = event.target as HTMLVideoElement
  if (!video || video.dataset.coverSeeked) return
  video.dataset.coverSeeked = '1'
  const duration = Number.isFinite(video.duration) ? video.duration : 0
  video.currentTime = duration > 0 ? Math.min(2, duration / 2) : 2
}

// 我的资产：每行显示列数，优先用装修配置，旧版两/三/四列样式按原列数兜底。
function assetColumns(): number {
  const value = Number(s('columns'))
  if (Number.isFinite(value) && value > 0) return Math.min(Math.max(Math.round(value), 1), 6)
  const legacy: Record<string, number> = { grid2: 2, grid3: 3, grid4: 4 }
  return legacy[s('layout')] || 3
}

// 列数通过 CSS 变量下发，窄屏时由媒体查询收敛为两列。
function assetGridStyle(): Record<string, string> {
  return { '--pv-assets-cols': String(assetColumns()) }
}

// 应用中心：数据自动获取，装修态按每页数量生成占位应用。
const APP_SAMPLES = [
  { name: 'AI 绘画', summary: '文生图、图生图与局部重绘' },
  { name: 'AI 视频', summary: '文生视频、图生视频' },
  { name: 'AI 音乐', summary: '一句话生成完整歌曲' },
  { name: '智能写作', summary: '文案、脚本与长文创作' },
  { name: '数字人', summary: '形象克隆与口播视频' },
  { name: '工作流', summary: '可视化编排自动化流程' },
  { name: '图像修复', summary: '老照片修复与画质增强' },
  { name: '语音合成', summary: '多音色自然语音合成' },
]

const APP_ICONS = ['MagicStick', 'VideoCamera', 'Headset', 'EditPen', 'Picture', 'Connection', 'Film', 'Microphone']

function appLayout(): string {
  // 旧版「按分组显示」已拆为展示方式，样式回退到卡片。
  const layout = s('layout') === 'group' ? 'card' : s('layout') || 'icons'
  // 旧版两/三/四列卡片统一按卡片渲染，列数由 columns 决定。
  if (layout.startsWith('grid')) return 'card'
  // 旧版 list 按文字列表渲染。
  if (layout === 'list') return 'text'
  return layout
}

// 展示方式：默认（不分组）/ 按分组；兼容旧数据 layout=group。
function appArrange(): string {
  const arrange = s('arrange')
  if (arrange) return arrange
  return s('layout') === 'group' ? 'group' : 'default'
}

// 每行显示列数：优先用装修配置，旧版两/三/四列卡片按原列数兜底。
function appColumns(): number {
  const value = Number(s('columns'))
  if (Number.isFinite(value) && value > 0) return Math.min(Math.max(Math.round(value), 1), 6)
  const legacy: Record<string, number> = { grid2: 2, grid3: 3, grid4: 4 }
  return legacy[s('layout')] || 3
}

// 列数通过 CSS 变量下发，窄屏时由媒体查询收敛为两列。
function appGridStyle(): Record<string, string> {
  return { '--pv-apps-cols': String(appColumns()) }
}

// 应用列表标题吸顶：装修里开启后，长列表滚动时标题固定在视口顶部。
function appStickyTitle(): boolean {
  return propBoolean(props.block, 'stickyTitle')
}

// 应用中心：支持自动获取已上架应用或手动指定应用。
interface AppCard {
  name: string
  summary: string
  icon?: string
  image?: string
  link?: string
  group?: string
}

// 每页数量：装修里配置的每页应用数，超出部分按页追加。
function appPageSize(): number {
  return Math.min(Math.max(Number(s('pageSize')) || 8, 1), 60)
}

// 完整应用数据源：手动指定用配置项，自动获取用站点已启用应用，装修态用示例占位。
function appSource(): AppCard[] {
  if (s('source') === 'manual') {
    const manual = items('items')
      .map((item) => ({
        name: text(item, 'name') || text(item, 'title'),
        summary: text(item, 'summary') || text(item, 'desc'),
        icon: text(item, 'icon'),
        image: text(item, 'image'),
        link: text(item, 'link'),
        group: text(item, 'group'),
      }))
      .filter((app) => app.name)
    if (manual.length || !props.editing) return manual
  }
  if (!props.editing && props.apps) {
    return props.apps
      .map((app) => {
        const name = text(app, 'name') || text(app, 'title')
        const icon = text(app, 'icon')
        const cover = text(app, 'image')
        const code = text(app, 'code')
        const isImage = /^(https?:\/\/|\/)/i.test(icon)
        return {
          name,
          summary: text(app, 'summary') || text(app, 'description'),
          icon: isImage ? '' : icon,
          // 应用封面优先于图标图片。
          image: cover || (isImage ? icon : ''),
          // 统一应用入口：所有应用都走 /app/<code>，由应用页决定装修与承载方式。
          link: code ? `/app/${code}` : text(app, 'entryPath') || text(app, 'link'),
          group: text(app, 'category') || t('deco.allApps'),
        }
      })
      .filter((app) => app.name)
  }
  const count = appPageSize()
  // 装修态按示例分组轮换，便于直接看到分组标题与组间距。
  const sampleGroups = ['AI 创作', '效率工具', '音频处理']
  return Array.from({ length: count }, (_, index) => ({
    ...APP_SAMPLES[index % APP_SAMPLES.length],
    icon: APP_ICONS[index % APP_ICONS.length],
    group: sampleGroups[index % sampleGroups.length],
  }))
}

// 应用列表分页：先渲染每页数量，滚动到底部继续追加，避免一次渲染全部应用。
const appShown = ref(0)
const appsMoreEl = ref<HTMLElement | null>(null)
let appsObserver: IntersectionObserver | null = null

function appItems(): AppCard[] {
  const all = appSource()
  // 手动配置的应用数量由运营自己控制，不做分页截断。
  if (s('source') === 'manual' && all.length) return all
  return all.slice(0, appShown.value > 0 ? appShown.value : appPageSize())
}

function appHasMore(): boolean {
  return appSource().length > appItems().length
}

// 每次追加一页；哨兵按钮进入视口时由观察器自动触发，点击则作为兜底。
function loadMoreApps() {
  if (!appHasMore()) return
  appShown.value = appItems().length + appPageSize()
}

function syncAppsObserver() {
  appsObserver?.disconnect()
  appsObserver = null
  const el = appsMoreEl.value
  if (!el || props.editing || !appHasMore() || typeof IntersectionObserver === 'undefined') return
  appsObserver = new IntersectionObserver(
    (entries) => {
      if (entries.some((entry) => entry.isIntersecting)) loadMoreApps()
    },
    // 提前一屏开始加载，缩短滚动到列表底部时的等待。
    { rootMargin: '0px 0px 200px 0px' },
  )
  appsObserver.observe(el)
}

// 切换区块或应用数量变化时回到第一页，避免沿用上一次已加载的数量。
watch(
  () => `${props.block?.id || ''}|${props.block?.type || ''}|${appSource().length}`,
  () => {
    appShown.value = 0
  },
)
watch(
  () => `${props.block?.type || ''}|${appHasMore()}|${appItems().length}`,
  syncAppsObserver,
  { flush: 'post' },
)

// 按分组展示：按应用分类聚合，保持配置顺序。
function appGroups(): Array<{ name: string; items: AppCard[] }> {
  const map = new Map<string, AppCard[]>()
  for (const app of appItems()) {
    const name = app.group || t('deco.allApps')
    const list = map.get(name) || []
    list.push(app)
    map.set(name, list)
  }
  return Array.from(map, ([name, list]) => ({ name, items: list }))
}

// 个人信息：数据自动获取，装修态使用占位用户信息。
function profileLayout(): string {
  return s('layout') || 'center'
}

function profilePointsLayout(): string {
  return s('pointsLayout') || 'row'
}

// 个人信息：站点态展示登录用户真实资料，装修态保留示例数据。
const profileInfo = computed<Record<string, unknown>>(() => props.profile || {})

function profileValue(key: string): string {
  const value = profileInfo.value[key]
  return value === undefined || value === null ? '' : String(value)
}

function profileName(): string {
  if (props.editing) return t('profile.editingName')
  return profileValue('nickname') || t('profile.guest')
}

function profileAvatar(): string {
  return props.editing ? '' : profileValue('avatar')
}

function profileStats(): string {
  if (props.editing) return t('profile.editingStats')
  return profileValue('stats')
}

function profilePoints(): string {
  const raw = props.editing ? '1288.50' : profileValue('points') || '0'
  const value = Number(raw)
  return Number.isFinite(value) ? value.toFixed(2) : raw
}

function profileMember(): string {
  if (props.editing) return t('profile.editingMember')
  return profileValue('member') || t('profile.member', { name: t('profile.regularMember') })
}

// 快捷导航：仅「一行一个」时展示右侧更多箭头。
function tabShowMore(): boolean {
  return s('layout') === 'list' && props.block.props.showMore !== false
}

// 快捷导航边框：关闭显示边框时透明，否则跟随自定义边框颜色；列表最后一项不画下划线。
function tabBorderStyle(index = 0, total = 0): Record<string, string> {
  const isLine = s('layout') === 'line'
  const isListLast = s('layout') === 'list' && index === total - 1
  if (isListLast) return { borderBottomColor: 'transparent' }
  if (props.block.props.showBorder === false) {
    return isLine ? { borderBottomColor: 'transparent' } : { borderColor: 'transparent' }
  }
  const color = s('borderColor')
  // 默认浅灰边框跟随页面配色，自定义颜色优先。
  if (!color || color.toLowerCase() === '#e2e8f0') {
    return isLine
      ? { borderBottomColor: 'var(--pv-border, #e2e8f0)' }
      : { borderColor: 'var(--pv-border, #e2e8f0)' }
  }
  return isLine ? { borderBottomColor: color } : { borderColor: color }
}

// 悬浮按钮：固定在页面指定位置；装修画布内以组件区域为参照演示。
function floatStyle(): Record<string, string> {
  const size = Math.max(Number(s('size')) || 56, 24)
  const offsetX = Math.max(Number(s('offsetX')) || 0, 0)
  const offsetY = Math.max(Number(s('offsetY')) || 0, 0)
  const style: Record<string, string> = {
    width: `${size}px`,
    height: `${size}px`,
  }
  const [side, vertical] = (s('position') || 'right-bottom').split('-')
  if (side === 'left') style.left = `${offsetX}px`
  else style.right = `${offsetX}px`
  if (vertical === 'top') {
    style.top = `${offsetY}px`
  } else if (vertical === 'bottom') {
    style.bottom = `${offsetY}px`
  } else {
    style.top = '50%'
    style.transform = 'translateY(-50%)'
  }
  return style
}

function masonryColumns(): number {
  const cols = Number(s('columns') || 4)
  return Number.isFinite(cols) && cols > 0 ? cols : 4
}

// 导航的滚动背景色与底部分割线颜色以变量下发，未设置时由样式表兜底。
function navbarStyle(): Record<string, string> {
  const style: Record<string, string> = {}
  const stickyBg = s('stickyBg').trim()
  if (stickyBg) style['--pv-sticky-bg'] = stickyBg
  const border = s('borderColor').trim()
  if (border) style['--pv-border'] = border
  return style
}

// 组合布局在设置了组件高度时按容器高度平分每行。
function mixStyle(): Record<string, string> {
  const height = styleHeight()
  return height > 0 ? { height: `${height}px`, gridAutoRows: '1fr' } : {}
}

// 元素级自定义样式：颜色、字号、背景、圆角、内边距、对齐、粗体。
function esProfile(key: string): Record<string, string | number> {
  const elements = props.block.props.elements
  const scoped = `${profileLayout()}.${key}`
  if (elements && typeof elements === 'object' && !Array.isArray(elements) && (elements as Record<string, unknown>)[scoped]) {
    return es(scoped)
  }
  return es(key)
}

function es(key: string): Record<string, string | number> {
  const elements = props.block.props.elements
  if (!elements || typeof elements !== 'object' || Array.isArray(elements)) return {}
  const raw = (elements as Record<string, unknown>)[key]
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {}
  const v = raw as Record<string, unknown>
  const css: Record<string, string | number> = {}
  const hasValue = (value: unknown) => value !== undefined && value !== null && value !== ''
  const color = String(v.color ?? '').trim()
  if (color) css.color = color
  const size = Number(v.fontSize)
  if (hasValue(v.fontSize) && Number.isFinite(size) && size >= 0) css.fontSize = `${size}px`
  const background = String(v.background ?? '').trim()
  if (background) css.background = background
  const borderWidth = Number(v.borderWidth)
  if (hasValue(v.borderWidth) && Number.isFinite(borderWidth) && borderWidth >= 0) {
    css.borderWidth = `${borderWidth}px`
    css.borderStyle = 'solid'
  }
  const borderColor = String(v.borderColor ?? '').trim()
  if (borderColor) css.borderColor = borderColor
  const radius = Number(v.radius)
  if (hasValue(v.radius) && Number.isFinite(radius) && radius >= 0) css.borderRadius = `${radius}px`
  const paddingX = Number(v.paddingX)
  if (hasValue(v.paddingX) && Number.isFinite(paddingX) && paddingX >= 0) {
    css.paddingLeft = `${paddingX}px`
    css.paddingRight = `${paddingX}px`
  }
  const paddingY = Number(v.paddingY)
  if (hasValue(v.paddingY) && Number.isFinite(paddingY) && paddingY >= 0) {
    css.paddingTop = `${paddingY}px`
    css.paddingBottom = `${paddingY}px`
  }
  // 四向内边距：单边设置覆盖上下 / 左右成对值。
  const paddingSide = (key: string, prop: 'paddingTop' | 'paddingRight' | 'paddingBottom' | 'paddingLeft') => {
    const value = Number(v[key])
    if (hasValue(v[key]) && Number.isFinite(value) && value >= 0) css[prop] = `${value}px`
  }
  paddingSide('paddingTop', 'paddingTop')
  paddingSide('paddingRight', 'paddingRight')
  paddingSide('paddingBottom', 'paddingBottom')
  paddingSide('paddingLeft', 'paddingLeft')
  const marginTop = Number(v.marginTop)
  if (hasValue(v.marginTop) && Number.isFinite(marginTop) && marginTop >= 0) css.marginTop = `${marginTop}px`
  const marginBottom = Number(v.marginBottom)
  if (hasValue(v.marginBottom) && Number.isFinite(marginBottom) && marginBottom >= 0) {
    css.marginBottom = `${marginBottom}px`
  }
  const marginLeft = Number(v.marginLeft)
  if (hasValue(v.marginLeft) && Number.isFinite(marginLeft) && marginLeft >= 0) {
    css.marginLeft = `${marginLeft}px`
  }
  const marginRight = Number(v.marginRight)
  if (hasValue(v.marginRight) && Number.isFinite(marginRight) && marginRight >= 0) {
    css.marginRight = `${marginRight}px`
  }
  const align = String(v.align ?? '').trim()
  if (align) css.textAlign = align
  if (v.bold === true) css.fontWeight = 700
  return css
}

// 组件展示样式（布局）类名，未设置时使用各组件默认样式。
function layoutClass(fallback: string): string {
  return `is-${s('layout') || fallback}`
}

function text(item: Record<string, unknown>, key: string) {
  return itemString(item, key)
}

function dividerOuter() {
  const height = propNumber(props.block, 'height', 24)
  return { paddingTop: `${height / 2}px`, paddingBottom: `${height / 2}px` }
}

function dividerInner() {
  return {
    borderTop: `1px ${propBoolean(props.block, 'dashed') ? 'dashed' : 'solid'} ${s('color') || 'var(--pv-border, #e5e7eb)'}`,
  }
}

function pad(value: number) {
  return String(value).padStart(2, '0')
}

// 静态渲染倒计时，用于装修画布预览。
function clock() {
  const raw = s('endTime')
  if (!raw) return []
  // 依赖 tick 触发秒级重新计算，装修态不启动定时器。
  void tick.value
  const normalized = raw.includes('T') ? raw : raw.replace(/-/g, '/')
  const end = new Date(normalized).getTime()
  const diff = Number.isNaN(end) ? 0 : end - Date.now()
  if (diff <= 0) return []
  return [
    { label: t('deco.countdownDay'), value: String(Math.floor(diff / 86400000)) },
    { label: t('deco.countdownHour'), value: pad(Math.floor((diff % 86400000) / 3600000)) },
    { label: t('deco.countdownMin'), value: pad(Math.floor((diff % 3600000) / 60000)) },
    { label: t('deco.countdownSec'), value: pad(Math.floor((diff % 60000) / 1000)) },
  ]
}
</script>

<template>
  <div
    ref="rootEl"
    class="pv"
    :class="{
      'pv--sticky-host': block.type === 'navbar' && propBoolean(block, 'sticky'),
      'pv--float-host': block.type === 'float',
      'pv--tabbar-host': block.type === 'tabbar',
      'pv--sidebar-host': block.type === 'sidebar',
      'pv--sidebar-fixed': block.type === 'sidebar' && !editing,
      'pv--sidebar-collapsed': block.type === 'sidebar' && innerCollapsed,
      'pv--editing': editing,
      'pv--gap': gapSet,
    }"
    :style="rootStyle"
    @click.capture="onCaptureClick"
  >
    <div v-if="block.type === 'hero'" class="pv-hero" :class="layoutClass('left')">
      <h1 :style="es('title')">{{ s('title') }}</h1>
      <p :style="es('subtitle')">{{ s('subtitle') }}</p>
      <span v-if="s('buttonText')" class="pv-btn" :style="es('button')" :data-link="s('buttonLink')" :data-mode="s('buttonLinkMode')">{{ s('buttonText') }}</span>
    </div>

    <div v-else-if="block.type === 'image'" class="pv-section">
      <template v-if="imageList().length">
        <div v-if="imageLayout() === 'slider'" class="pv-slider">
          <figure v-for="(img, i) in imageList().slice(0, 1)" :key="i" class="pv-image-item">
            <img :src="text(img, 'url')" :alt="text(img, 'title')" class="pv-img" :style="imageBoxStyle(img)" />
            <figcaption v-if="text(img, 'title')" :style="es('title')">{{ text(img, 'title') }}</figcaption>
          </figure>
          <div v-if="imageList().length > 1" class="pv-slider__dots">
            <span v-for="(img, i) in imageList()" :key="i" :class="{ 'is-active': i === 0 }" />
          </div>
        </div>
        <div v-else-if="imageLayout() === 'single'" class="pv-image-single">
          <figure v-for="(img, i) in imageList().slice(0, 1)" :key="i" class="pv-image-item">
            <img :src="text(img, 'url')" :alt="text(img, 'title')" class="pv-img" :style="imageBoxStyle(img)" />
            <figcaption v-if="text(img, 'title')" :style="es('title')">{{ text(img, 'title') }}</figcaption>
          </figure>
        </div>
        <div v-else-if="imageLayout() === 'stack'" class="pv-image-stack">
          <figure v-for="(img, i) in imageList()" :key="i" class="pv-image-item">
            <img :src="text(img, 'url')" :alt="text(img, 'title')" class="pv-img" :style="imageBoxStyle(img)" />
            <figcaption v-if="text(img, 'title')" :style="es('title')">{{ text(img, 'title') }}</figcaption>
          </figure>
        </div>
        <div v-else class="pv-mix" :class="`is-${imageLayout()}`" :style="mixStyle()">
          <figure v-for="(img, i) in imageList()" :key="i">
            <img :src="text(img, 'url')" :alt="text(img, 'title')" :style="fitStyle(text(img, 'urlFit'))" />
            <figcaption v-if="text(img, 'title')" :style="es('title')">{{ text(img, 'title') }}</figcaption>
          </figure>
        </div>
      </template>
      <div v-else class="pv-img-empty">{{ t('detail.kindImage') }}</div>
    </div>

    <div v-else-if="block.type === 'divider'" class="pv-divider" :style="dividerOuter()">
      <span class="pv-divider-line" :style="dividerInner()" />
    </div>

    <div v-else-if="block.type === 'richText'" class="pv-section pv-rich" :style="es('content')" v-html="s('content')" />

    <div v-else-if="block.type === 'features'" class="pv-section">
      <h3 :style="es('title')">{{ s('title') }}</h3>
      <div class="pv-grid" :class="layoutClass('grid2')">
        <div v-for="(item, i) in items('items')" :key="i" class="pv-card" :style="es('card')" :data-link="text(item, 'link')" :data-mode="text(item, 'linkMode')">
          <el-icon v-if="iconOf(text(item, 'icon'))" class="pv-card__icon" :style="es('cardIcon')">
            <component :is="iconOf(text(item, 'icon'))" />
          </el-icon>
          <strong :style="es('cardTitle')">{{ text(item, 'title') }}</strong>
          <p :style="es('cardDesc')">{{ text(item, 'desc') }}</p>
        </div>
      </div>
    </div>

    <div v-else-if="block.type === 'apps'" class="pv-section">
      <div class="pv-apps-head" :class="{ 'is-sticky': appStickyTitle() }">
        <h3 :style="es('title')">{{ s('title') }}</h3>
        <p v-if="s('subtitle')" class="pv-muted" :style="es('subtitle')">{{ s('subtitle') }}</p>
      </div>
      <!-- 按分组展示：先按分组拆分，组内沿用当前展示样式。 -->
      <div v-if="appArrange() === 'group'" class="pv-apps-groups">
        <section v-for="group in appGroups()" :key="group.name" class="pv-apps-group">
          <h4 class="pv-apps-group__title">{{ group.name }}</h4>
          <div v-if="appLayout() === 'icons'" class="pv-apps-tiles">
            <div v-for="(app, i) in group.items" :key="`${app.name}-${i}`" class="pv-app-tile" :style="es('card')" :data-link="app.link">
              <span class="pv-app-tile__icon" :class="`is-${i % 4}`">
                <img v-if="app.image" :src="app.image" alt="" class="pv-app-tile__img" />
                <el-icon v-else-if="iconOf(app.icon || '')"><component :is="iconOf(app.icon || '')" /></el-icon>
                <template v-else>{{ app.name.slice(0, 2) }}</template>
              </span>
              <strong :style="es('cardTitle')">{{ app.name }}</strong>
            </div>
          </div>
          <div v-else-if="appLayout() === 'text'" class="pv-apps-rows">
            <div v-for="(app, i) in group.items" :key="`${app.name}-${i}`" class="pv-app-row" :style="es('card')" :data-link="app.link">
              <div class="pv-app-row__body">
                <strong :style="es('cardTitle')">{{ app.name }}</strong>
              </div>
              <span class="pv-app-row__arrow">›</span>
            </div>
          </div>
          <div v-else class="pv-apps-grid" :class="{ 'is-multi': appColumns() > 1 }" :style="appGridStyle()">
            <div
              v-for="(app, i) in group.items"
              :key="`${app.name}-${i}`"
              class="pv-app-card"
              :style="es('card')"
              :data-link="app.link"
            >
              <div class="pv-app-card__cover" :class="`is-${i % 4}`">
                <img v-if="app.image" :src="app.image" alt="" class="pv-app-card__img" />
                <el-icon v-else-if="iconOf(app.icon || '')"><component :is="iconOf(app.icon || '')" /></el-icon>
                <template v-else>{{ app.name.slice(0, 2) }}</template>
              </div>
              <strong :style="es('cardTitle')">{{ app.name }}</strong>
              <p :style="es('cardDesc')">{{ app.summary }}</p>
            </div>
          </div>
        </section>
      </div>

      <div v-else-if="appLayout() === 'icons'" class="pv-apps-tiles">
        <div v-for="(app, i) in appItems()" :key="i" class="pv-app-tile" :style="es('card')" :data-link="app.link">
          <span class="pv-app-tile__icon" :class="`is-${i % 4}`">
            <img v-if="app.image" :src="app.image" alt="" class="pv-app-tile__img" />
            <el-icon v-else-if="iconOf(app.icon || '')"><component :is="iconOf(app.icon || '')" /></el-icon>
            <template v-else>{{ app.name.slice(0, 2) }}</template>
          </span>
          <strong :style="es('cardTitle')">{{ app.name }}</strong>
        </div>
      </div>

      <div v-else-if="appLayout() === 'text'" class="pv-apps-rows">
        <div v-for="(app, i) in appItems()" :key="i" class="pv-app-row" :style="es('card')" :data-link="app.link">
          <div class="pv-app-row__body">
            <strong :style="es('cardTitle')">{{ app.name }}</strong>
          </div>
          <span class="pv-app-row__arrow">›</span>
        </div>
      </div>

      <div v-else class="pv-apps-grid" :class="{ 'is-multi': appColumns() > 1 }" :style="appGridStyle()">
        <div v-for="(app, i) in appItems()" :key="i" class="pv-app-card" :style="es('card')" :data-link="app.link">
          <div class="pv-app-card__cover" :class="`is-${i % 4}`">
            <img v-if="app.image" :src="app.image" alt="" class="pv-app-card__img" />
            <el-icon v-else-if="iconOf(app.icon || '')"><component :is="iconOf(app.icon || '')" /></el-icon>
            <template v-else>{{ app.name.slice(0, 2) }}</template>
          </div>
          <strong :style="es('cardTitle')">{{ app.name }}</strong>
          <p :style="es('cardDesc')">{{ app.summary }}</p>
        </div>
      </div>

      <!-- 触底自动追加下一页，按钮同时作为手动兜底 -->
      <button v-if="appHasMore()" ref="appsMoreEl" type="button" class="pv-apps-more" @click="loadMoreApps">
        {{ t('apps.loadMore') }}
      </button>

      <p v-if="editing" class="pv-muted pv-apps__hint">{{ t('deco.blockAppsHint') }}</p>
    </div>

    <div v-else-if="block.type === 'gallery'" class="pv-section">
      <h3 v-if="s('title')" :style="es('title')">{{ s('title') }}</h3>
      <div class="pv-gallery" :class="layoutClass('grid2')">
        <figure v-for="(item, i) in items('items')" :key="i">
          <img v-if="text(item, 'url')" :src="text(item, 'url')" :alt="text(item, 'title')" :style="fitStyle(text(item, 'urlFit'))" />
          <div v-else class="pv-gallery-empty">{{ t('detail.kindImage') }}</div>
          <figcaption v-if="text(item, 'title')" :style="es('caption')">{{ text(item, 'title') }}</figcaption>
        </figure>
      </div>
    </div>

    <div
      v-else-if="block.type === 'tabs'"
      class="pv-section"
      :class="{ 'is-sticky': propBoolean(block, 'sticky') }"
    >
      <h3 v-if="s('title')" :style="es('title')">{{ s('title') }}</h3>
      <div
        class="pv-tabs"
        :class="[
          layoutClass('grid2'),
          { 'is-borderless': block.props.showBorder === false },
        ]"
      >
        <span
          v-for="(item, i) in items('items')"
          :key="i"
          class="pv-tab"
          :style="[es('tab'), tabBorderStyle(i, items('items').length)]"
          :data-link="text(item, 'link')" :data-mode="text(item, 'linkMode')"
        >
          <el-icon
            v-if="propBoolean(block, 'showIcon') && iconOf(text(item, 'icon'))"
            class="pv-tab__icon"
            :style="es('tabIcon')"
          >
            <component :is="iconOf(text(item, 'icon'))" />
          </el-icon>
          <span class="pv-tab__label">{{ text(item, 'label') ? localizeText(text(item, 'label')) : t('deco.navFallback') }}</span>
          <span v-if="tabShowMore()" class="pv-tab__arrow">›</span>
        </span>
      </div>
    </div>

    <div v-else-if="block.type === 'faq'" class="pv-section">
      <h3 :style="es('title')">{{ s('title') }}</h3>
      <div v-for="(item, i) in items('items')" :key="i" class="pv-faq" :class="layoutClass('plain')">
        <strong :style="es('question')">{{ text(item, 'q') }}</strong>
        <p :style="es('answer')">{{ text(item, 'a') }}</p>
      </div>
    </div>

    <div v-else-if="block.type === 'stats'" class="pv-section">
      <h3 v-if="s('title')" :style="es('title')">{{ s('title') }}</h3>
      <div class="pv-stats" :class="layoutClass('grid2')">
        <div v-for="(item, i) in items('items')" :key="i" class="pv-stat" :style="es('item')">
          <strong :style="es('value')">{{ text(item, 'value') }}</strong>
          <span :style="es('label')">{{ text(item, 'label') }}</span>
        </div>
      </div>
    </div>

    <div v-else-if="block.type === 'brand'" class="pv-section">
      <h3 v-if="s('title')" :style="es('title')">{{ s('title') }}</h3>
      <div class="pv-brand" :class="layoutClass('wrap')">
        <span v-for="(item, i) in items('items')" :key="i" class="pv-brand-item" :style="es('brandItem')">{{ text(item, 'name') }}</span>
      </div>
    </div>

    <div v-else-if="block.type === 'notice'" class="pv-notice" :class="layoutClass('banner')">
      <span :style="es('text')">{{ s('text') }}</span>
      <strong v-if="s('linkText')" :style="es('linkText')" :data-link="s('link')" :data-mode="s('linkMode')">{{ s('linkText') }}</strong>
    </div>

    <div v-else-if="block.type === 'countdown'" class="pv-countdown" :class="layoutClass('column')">
      <div>
        <strong :style="es('title')">{{ s('title') }}</strong>
        <p :style="es('desc')">{{ s('desc') }}</p>
      </div>
      <div v-if="clock().length" class="pv-clock">
        <div v-for="unit in clock()" :key="unit.label" class="pv-clock-cell" :style="es('cell')">
          <strong :style="es('value')">{{ unit.value }}</strong>
          <span :style="es('label')">{{ unit.label }}</span>
        </div>
      </div>
      <span v-else class="pv-countdown-done" :style="es('desc')">{{ t('deco.eventEnded') }}</span>
    </div>

    <div v-else-if="block.type === 'coupon'" class="pv-coupon" :class="layoutClass('row')">
      <div class="pv-coupon-amount">
        <strong :style="es('amount')">{{ s('amount') }}</strong>
        <span :style="es('condition')">{{ s('condition') }}</span>
      </div>
      <div class="pv-coupon-body">
        <h4 :style="es('title')">{{ s('title') }}</h4>
        <p v-if="s('expire')" :style="es('expire')">{{ t('deco.validUntil', { date: s('expire') }) }}</p>
        <code v-if="s('code')" :style="es('code')">{{ s('code') }}</code>
      </div>
      <span v-if="s('buttonText')" class="pv-btn pv-btn--solid" :style="es('button')" :data-link="s('buttonLink')" :data-mode="s('buttonLinkMode')">{{ s('buttonText') }}</span>
    </div>

    <div v-else-if="block.type === 'cta'" class="pv-cta" :class="layoutClass('row')">
      <strong :style="es('title')">{{ s('title') }}</strong>
      <span v-if="s('buttonText')" class="pv-btn pv-btn--solid" :style="es('button')" :data-link="s('buttonLink')" :data-mode="s('buttonLinkMode')">{{ s('buttonText') }}</span>
    </div>

    <div v-else-if="block.type === 'video'" class="pv-section">
      <h3 v-if="s('title')" :style="es('title')">{{ s('title') }}</h3>
      <div class="pv-video">
        <video
          v-if="!editing && s('url')"
          :src="s('url')"
          class="pv-video__player"
          controls
          playsinline
        ></video>
        <template v-else>{{ t('deco.videoPrefix') }}{{ s('url') || t('deco.waiting') }}</template>
      </div>
    </div>

    <div v-else-if="block.type === 'contact'" class="pv-contact" :class="layoutClass('column')">
      <div>
        <strong :style="es('title')">{{ s('title') }}</strong>
        <p v-if="s('desc')" :style="es('desc')">{{ s('desc') }}</p>
        <p v-if="s('phone')" :style="es('desc')">{{ t('deco.phonePrefix') }}{{ s('phone') }}</p>
        <p v-if="s('wechat')" :style="es('desc')">{{ t('deco.wechatPrefix') }}{{ s('wechat') }}</p>
      </div>
      <span v-if="s('buttonText')" class="pv-btn pv-btn--solid" :style="es('button')" :data-link="s('buttonLink')" :data-mode="s('buttonLinkMode')">{{ s('buttonText') }}</span>
    </div>

    <div v-else-if="block.type === 'section'" class="pv-section pv-universal" :class="`is-${s('layout') || 'stack'}`">
      <div class="pv-universal__main">
        <h3 v-if="s('title')" :style="es('title')">{{ s('title') }}</h3>
        <p v-if="s('subtitle')" class="pv-muted" :style="es('subtitle')">{{ s('subtitle') }}</p>
        <p v-if="s('text')" class="pv-text" :style="es('text')">{{ s('text') }}</p>
        <span v-if="s('buttonText')" class="pv-btn pv-btn--solid" :style="es('button')" :data-link="s('buttonLink')" :data-mode="s('buttonLinkMode')">{{ s('buttonText') }}</span>
      </div>
      <img v-if="s('image')" :src="s('image')" :alt="s('title')" class="pv-universal__img" :style="fitStyle(s('imageFit'))" />
      <div v-if="items('items').length" class="pv-grid pv-universal__grid">
        <div v-for="(item, i) in items('items')" :key="i" class="pv-card" :style="es('card')" :data-link="text(item, 'link')" :data-mode="text(item, 'linkMode')">
          <img v-if="text(item, 'image')" :src="text(item, 'image')" :alt="text(item, 'title')" class="pv-card__img" :style="fitStyle(text(item, 'urlFit'))" />
          <strong :style="es('cardTitle')">{{ text(item, 'title') }}</strong>
          <p v-if="text(item, 'desc')" :style="es('cardDesc')">{{ text(item, 'desc') }}</p>
        </div>
      </div>
    </div>

    <!-- 底部标签栏：移动端固定在屏幕底部，装修画布内吸附在可视区底部 -->
    <nav
      v-else-if="block.type === 'tabbar'"
      class="pv-tabbar"
      :class="[`is-${s('layout') || 'iconText'}`, { 'is-editing': props.editing }]"
      :style="[es('bar'), { borderTopColor: s('borderColor') || 'var(--pv-border, #eef1f6)' }]"
    >
      <a
        v-for="(item, i) in items('items')"
        :key="i"
        class="pv-tabbar__item"
        :class="{ 'is-active': isActiveTab(text(item, 'link'), i) }"
        :style="isActiveTab(text(item, 'link'), i) ? es('itemActive') : es('item')"
        :href="hrefOf(text(item, 'link'))"
        :data-link="text(item, 'link')" :data-mode="text(item, 'linkMode')"
      >
        <el-icon v-if="iconOf(text(item, 'icon'))" class="pv-tabbar__icon">
          <component :is="iconOf(text(item, 'icon'))" />
        </el-icon>
        <img v-else-if="text(item, 'image')" :src="text(item, 'image')" alt="" class="pv-tabbar__img" />
        <span v-if="(s('layout') || 'iconText') !== 'icon'" class="pv-tabbar__label">
          {{ text(item, 'label') }}
        </span>
      </a>
    </nav>

    <a
      v-else-if="block.type === 'float'"
      class="pv-float"
      :class="{ 'is-editing': props.editing }"
      :style="floatStyle()"
      :href="hrefOf(s('link'))"
      :data-link="s('link')" :data-mode="s('linkMode')"
    >
      <el-icon v-if="s('content') === 'icon' && iconOf(s('icon'))" class="pv-float__icon">
        <component :is="iconOf(s('icon'))" />
      </el-icon>
      <img v-else-if="s('content') === 'image' && s('image')" :src="s('image')" alt="" />
      <span v-else>{{ s('text') || t('deco.fab') }}</span>
    </a>

    <div v-else-if="block.type === 'html'" class="pv-section">
      <div class="pv-html" v-html="s('html')" />
    </div>

    <header
      v-else-if="block.type === 'navbar'"
      class="pv-navbar"
      :class="[
        `is-${s('theme') || 'light'}`,
        { 'is-sticky': propBoolean(block, 'sticky'), 'is-scrollable': scrollable, 'is-scrolled': scrolled },
      ]"
      :style="navbarStyle()"
    >
      <div class="pv-navbar__brand" :data-link="s('brandLink') || '/'">
        <img
          v-if="s('logo')"
          :src="s('logo')"
          class="pv-navbar__logo"
          :style="fitStyle(s('logoFit'))"
        />
        <strong v-if="s('brand')" :style="es('brand')">{{ s('brand') }}</strong>
      </div>
      <nav class="pv-navbar__links">
        <span v-for="(item, i) in items('links')" :key="i" :style="es('link')" :data-link="text(item, 'link')" :data-mode="text(item, 'linkMode')">{{ localizeText(text(item, 'label')) }}</span>
      </nav>
      <div v-if="navbarActions().length" class="pv-navbar__actions">
        <template v-for="(item, i) in navbarActions()" :key="i">
          <!-- 已登录：头像 + 昵称，悬停下拉可退出登录。 -->
          <el-dropdown v-if="item.__user" trigger="hover" @command="onUserCommand">
            <span
              class="pv-action"
              :class="[`is-${text(item, 'content') || 'text'}`]"
              :style="es('action')"
              :data-link="text(item, 'link')" :data-mode="text(item, 'linkMode')"
            >
              <img
                v-if="text(item, 'image')"
                :src="text(item, 'image')"
                alt=""
                class="pv-action__avatar"
                :style="fitStyle(text(item, 'imageFit'))"
              />
              <span>{{ text(item, 'label') }}</span>
            </span>
            <template #dropdown>
              <div class="pv-user-menu">
                <el-dropdown-menu class="pv-user-menu__list">
                  <!-- 会员与余额概览：点击整块进入充值页。 -->
                  <el-dropdown-item command="recharge" class="pv-user-menu__card-item">
                    <div class="pv-user-menu__card" :class="{ 'is-normal': !isMember }">
                      <div class="pv-user-menu__head">
                        <span class="pv-user-menu__plan">{{ memberName }}</span>
                        <span v-if="memberExpire" class="pv-user-menu__expire">
                          {{ props.expireLabel || t('nav.expire') }} {{ memberExpire }}
                        </span>
                      </div>
                      <div class="pv-user-menu__wallet">
                        <span class="pv-user-menu__label">{{ props.balanceLabel || t('menu.balance') }}</span>
                        <strong class="pv-user-menu__amount">¥{{ memberBalance }}</strong>
                        <span class="pv-user-menu__recharge">
                          {{ props.rechargeLabel || t('nav.recharge') }}
                          <span class="pv-user-menu__arrow" aria-hidden="true">›</span>
                        </span>
                      </div>
                    </div>
                  </el-dropdown-item>
                  <el-dropdown-item command="settings">{{ props.profileLabel || t('nav.profileSettings') }}</el-dropdown-item>
                  <el-dropdown-item command="invite">{{ props.inviteLabel || t('nav.invite') }}</el-dropdown-item>
                  <el-dropdown-item command="assets">{{ props.assetsLabel || t('menu.myAssets') }}</el-dropdown-item>
                  <el-dropdown-item command="ledger">{{ props.ledgerLabel || t('menu.ledger') }}</el-dropdown-item>
                  <el-dropdown-item command="logout" divided>{{ props.logoutLabel || t('menu.logout') }}</el-dropdown-item>
                </el-dropdown-menu>
              </div>
            </template>
          </el-dropdown>
          <!-- 风格：下拉选择配色方案（跟随装修或预设方案）。 -->
          <el-dropdown v-else-if="item.__kind === 'scheme'" trigger="hover" @command="onSchemeCommand">
            <span class="pv-action" :class="[`is-${text(item, 'content') || 'text'}`]" :style="es('action')">
              <el-icon v-if="actionParts(item).icon && iconOf(text(item, 'icon'))">
                <component :is="iconOf(text(item, 'icon'))" />
              </el-icon>
              <span v-if="actionParts(item).text">{{ localizeText(text(item, 'label')) }}</span>
            </span>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="">{{ t('scheme.followDecoration') }}</el-dropdown-item>
                <el-dropdown-item v-for="option in (schemes || [])" :key="option.key" :command="option.key">
                  <span
                    :style="{
                      display: 'inline-block',
                      width: '8px',
                      height: '8px',
                      marginRight: '6px',
                      borderRadius: '50%',
                      backgroundColor: option.accent,
                    }"
                  ></span>
                  {{ localizeText(option.name) }}
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
          <!-- 语言：下拉选择中英文。 -->
          <el-dropdown v-else-if="item.__kind === 'locale'" trigger="hover" @command="onLocaleCommand">
            <span class="pv-action" :class="[`is-${text(item, 'content') || 'text'}`]" :style="es('action')">
              <el-icon v-if="actionParts(item).icon && iconOf(text(item, 'icon'))">
                <component :is="iconOf(text(item, 'icon'))" />
              </el-icon>
              <span v-if="actionParts(item).text">{{ localizeText(text(item, 'label')) }}</span>
            </span>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="zh">中文</el-dropdown-item>
                <el-dropdown-item command="en">English</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
          <span
            v-else
            class="pv-action"
            :class="[`is-${text(item, 'content') || 'text'}`, { 'is-primary': text(item, 'variant') === 'primary' }]"
            :style="text(item, 'variant') === 'primary' ? es('actionPrimary') : es('action')"
            :data-link="text(item, 'link')" :data-mode="text(item, 'linkMode')"
          >
            <el-icon v-if="actionParts(item).icon && iconOf(text(item, 'icon'))">
              <component :is="iconOf(text(item, 'icon'))" />
            </el-icon>
            <img
              v-if="actionParts(item).image && text(item, 'image')"
              :src="text(item, 'image')"
              alt=""
              class="pv-action__avatar"
              :style="fitStyle(text(item, 'imageFit'))"
            />
            <span v-if="actionParts(item).text">{{ localizeText(text(item, 'label')) }}</span>
          </span>
        </template>
      </div>
    </header>

    <div v-else-if="block.type === 'aiCreator'" class="pv-ai">
      <h2 :style="es('title')">{{ s('title') || t('ai.title') }}</h2>
      <div class="pv-ai__box" :style="[es('box'), shadowStyle(props.block.props.style)]">
        <div class="pv-ai__modes">
          <span
            v-for="(item, i) in aiModes()"
            :key="i"
            class="pv-ai__mode"
            :class="{ 'is-active': activeAiMode() === aiModeLabel(i) }"
            :style="es('mode')"
            @click="!editing && selectAiMode(i)"
          >{{ text(item, 'label') }}</span>
        </div>
        <input
          v-if="!editing"
          v-model="aiText"
          class="pv-ai__input"
          :style="es('placeholder')"
          :placeholder="s('placeholder') || t('ai.placeholder')"
          @keyup.enter="submitAi"
        />
        <div v-else class="pv-ai__input" :style="es('placeholder')">{{ s('placeholder') || t('ai.placeholder') }}</div>
        <div class="pv-ai__footer">
          <span v-if="propBoolean(block, 'showAttach')" class="pv-ai__attach" :style="es('attach')" @click="!editing && chooseAttach()">
            ＋ {{ propString(block, 'attachText') || t('ai.attach') }}
          </span>
          <input ref="attachEl" type="file" class="pv-ai__file" @change="onAttachChange" />
          <span class="pv-ai__hint" :style="es('hint')">{{ s('hint') }}</span>
          <span class="pv-ai__submit" :style="es('submit')" @click="!editing && submitAi()">{{ s('submitText') || t('ai.generate') }}</span>
        </div>
      </div>
    </div>

    <!-- 应用容器：站端由统一应用页挂载应用前端模块，这里只保留预览占位。 -->
    <div v-else-if="block.type === 'appView'" class="pv-section pv-app-view">
      <p class="pv-muted">{{ t('deco.appContainer') }}{{ s('code') || t('deco.currentApp') }}</p>
    </div>

    <div v-else-if="block.type === 'appEntries'" class="pv-section">
      <h3 class="pv-entries__title" :style="es('title')">{{ s('title') || t('deco.latest') }}</h3>
      <div class="pv-entries" :class="layoutClass('chips')">
        <div v-for="(item, i) in items('items')" :key="i" class="pv-entry" :style="es('entry')" :data-link="text(item, 'link')" :data-mode="text(item, 'linkMode')">
          <el-icon v-if="iconOf(text(item, 'icon'))" class="pv-entry__icon-svg" :style="es('entryIcon')">
            <component :is="iconOf(text(item, 'icon'))" />
          </el-icon>
          <img
            v-else-if="text(item, 'image')"
            :src="text(item, 'image')"
            class="pv-entry__icon"
            :style="fitStyle(text(item, 'iconFit'))"
          />
          <span>{{ text(item, 'title') }}</span>
        </div>
      </div>
    </div>

    <div v-else-if="block.type === 'masonry'" class="pv-section">
      <div class="pv-masonry__head">
        <h3 :style="es('title')">{{ s('title') || t('deco.galleryTitle') }}</h3>
        <div v-if="propBoolean(block, 'showFilter')" class="pv-masonry__filters">
          <span
            v-for="tag in worksFilterTags()"
            :key="tag"
            class="pv-masonry__filter"
            :class="{ 'is-active': tag === activeFilterTag() }"
            :style="es('filter')"
            @click="!editing && emit('filter', tag)"
          >{{ worksFilterLabel(tag) }}</span>
        </div>
      </div>
      <div
        v-if="masonryItems().length"
        ref="worksHostEl"
        class="pv-masonry"
        :class="{ 'is-list': s('layout') === 'list' }"
        :style="worksStyle()"
      >
        <figure
          v-for="(item, i) in masonryItems()"
          :key="i"
          :data-window-key="worksCardKey(item, i)"
          class="pv-masonry__item"
          :class="{ 'is-clickable': !editing, 'is-unmounted': !worksCardShown(item, i) }"
          :style="worksCardStyle(item, i)"
          @click="openWork(i)"
          @mouseenter="onMasonryEnter(i)"
          @mouseleave="onMasonryLeave(i)"
        >
          <template v-if="worksCardShown(item, i)">
            <img
              v-if="text(item, 'image')"
              :src="listImageSrc(text(item, 'image'))"
              :alt="text(item, 'title')"
              :style="fitStyle(text(item, 'imageFit'))"
              :class="{ 'is-pending': masonryPending(text(item, 'image')) }"
              loading="lazy"
              decoding="async"
              @load="onMasonryImageLoad(text(item, 'image'))"
              @error="onListImageError(text(item, 'image'))"
            />
            <img
              v-else-if="assetIsVideo(text(item, 'kind')) && text(item, 'url') && !listPosterFailed[text(item, 'url')]"
              class="pv-masonry__media"
              :class="{ 'is-pending': masonryPending(text(item, 'url')) }"
              :src="listPosterSrc(text(item, 'url'))"
              alt=""
              loading="lazy"
              decoding="async"
              @load="onMasonryImageLoad(text(item, 'url'))"
              @error="onListPosterError(text(item, 'url'))"
            />
            <video
              v-else-if="assetIsVideo(text(item, 'kind')) && text(item, 'url')"
              class="pv-masonry__media"
              :src="assetVideoCover(text(item, 'url'))"
              muted
              playsinline
              preload="metadata"
              @loadedmetadata="seekAssetCover"
            />
            <img
              v-else-if="text(item, 'kind') === 'audio'"
              class="pv-masonry__audio"
              :src="audioCover"
              alt=""
              aria-hidden="true"
            />
            <img
              v-else-if="text(item, 'kind') === 'music'"
              class="pv-masonry__audio"
              :src="musicCover"
              alt=""
              aria-hidden="true"
            />
            <div
              v-else
              class="pv-masonry__empty"
              :style="s('layout') === 'list'
                ? { aspectRatio: '3 / 4' }
                : { height: `${Number(item.height) || 180}px` }"
            >
              {{ t('works.untitled') }}
            </div>
            <!-- 鼠标悬停视频卡片时自动播放预览，盖在封面图上 -->
            <video
              v-if="!editing && masonryHover === i && assetIsVideo(text(item, 'kind')) && text(item, 'url')"
              class="pv-masonry__preview"
              :src="text(item, 'url')"
              :muted="true"
              autoplay
              loop
              playsinline
              preload="auto"
              @loadedmetadata="playMasonryPreview"
              @canplay="playMasonryPreview"
            />
            <figcaption v-if="text(item, 'title')">
              <strong :style="es('itemTitle')">{{ text(item, 'title') }}</strong>
            </figcaption>
          </template>
        </figure>
      </div>
      <div v-else class="pv-empty">
        <svg class="pv-empty__art" viewBox="0 0 64 64" fill="none" aria-hidden="true">
          <rect x="8" y="12" width="48" height="40" rx="6" stroke="currentColor" stroke-width="2.5" />
          <circle cx="23" cy="26" r="4" stroke="currentColor" stroke-width="2.5" />
          <path d="M12 44l14-13 9 8 7-6 10 11" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
        <p>{{ t('works.empty') }}</p>
      </div>
    </div>

    <div v-else-if="block.type === 'assets'" class="pv-section">
      <div class="pv-masonry__head">
        <h3 :style="es('title')">{{ s('title') || t('me.assets') }}</h3>
        <div v-if="propBoolean(block, 'showFilter')" class="pv-masonry__filters">
          <span
            v-for="tag in assetFilterTags()"
            :key="tag"
            class="pv-masonry__filter"
            :class="{ 'is-active': tag === assetFilterTag() }"
            :style="es('filter')"
            @click="!editing && (assetKind = tag)"
          >{{ worksFilterLabel(tag) }}</span>
        </div>
      </div>
      <div
        ref="assetsHostEl"
        class="pv-assets"
        :class="[`is-${propString(block, 'layout') || 'grid'}`, { 'is-multi': assetColumns() > 1 }]"
        :style="assetGridStyle()"
      >
        <figure
          v-for="(item, i) in assetItems()"
          :key="i"
          :data-window-key="assetCardKey(item, i)"
          class="pv-assets__item"
          :class="{ 'is-clickable': !editing, 'is-unmounted': !assetCardShown(item, i) }"
          :style="assetCardStyle(item, i)"
          @click="openAsset(Number(item.dataIndex ?? 0))"
        >
          <template v-if="assetCardShown(item, i)">
            <div class="pv-assets__thumb" :class="`is-${text(item, 'kind')}`">
              <img
                v-if="text(item, 'image')"
                :src="listImageSrc(text(item, 'image'))"
                alt=""
                class="pv-assets__img"
                loading="lazy"
                decoding="async"
                @error="onListImageError(text(item, 'image'))"
              />
              <img
                v-else-if="assetIsVideo(text(item, 'kind')) && text(item, 'url') && !listPosterFailed[text(item, 'url')]"
                class="pv-assets__img"
                :src="listPosterSrc(text(item, 'url'))"
                alt=""
                loading="lazy"
                decoding="async"
                @error="onListPosterError(text(item, 'url'))"
              />
              <video
                v-else-if="assetIsVideo(text(item, 'kind')) && text(item, 'url')"
                class="pv-assets__img"
                :src="assetVideoCover(text(item, 'url'))"
                muted
                playsinline
                preload="metadata"
                @loadedmetadata="seekAssetCover"
              />
              <img
                v-else-if="text(item, 'kind') === 'audio'"
                class="pv-assets__audio-cover"
                :src="audioCover"
                alt=""
                aria-hidden="true"
              />
              <img
                v-else-if="text(item, 'kind') === 'music'"
                class="pv-assets__audio-cover"
                :src="musicCover"
                alt=""
                aria-hidden="true"
              />
              <span class="pv-assets__kind">{{ assetKindLabel(text(item, 'kind')) }}</span>
            </div>
            <figcaption :style="es('itemTitle')">{{ text(item, 'title') }}</figcaption>
            <small>{{ text(item, 'date') }}</small>
          </template>
        </figure>
        <div v-if="!editing && props.assets && !assetItems().length" class="pv-empty">
          <svg class="pv-empty__art" viewBox="0 0 64 64" fill="none" aria-hidden="true">
            <rect x="8" y="12" width="48" height="40" rx="6" stroke="currentColor" stroke-width="2.5" />
            <circle cx="23" cy="26" r="4" stroke="currentColor" stroke-width="2.5" />
            <path d="M12 44l14-13 9 8 7-6 10 11" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          <p>{{ t('works.emptyAssets') }}</p>
        </div>
      </div>
      <p v-if="editing" class="pv-assets__hint">{{ t('deco.blockAssetsHint') }}</p>
    </div>

    <div v-else-if="block.type === 'profile'" class="pv-section pv-profile-wrap">
      <div class="pv-profile" :class="`is-${profileLayout()}`">
        <img
          v-if="profileLayout() === 'cover' && s('cover')"
          class="pv-profile__cover"
          :src="s('cover')"
          :style="fitStyle(s('coverFit'))"
          alt=""
        />
        <span v-else-if="profileLayout() === 'cover'" class="pv-profile__cover"></span>

        <div class="pv-profile__avatar" :class="{ 'is-sm': profileLayout() === 'card' || profileLayout() === 'row' }" data-link="/settings">
          <img v-if="profileAvatar()" :src="profileAvatar()" alt="" class="pv-profile__avatar-img" />
          <el-icon v-else><component :is="iconOf('User')" /></el-icon>
        </div>

        <div class="pv-profile__body">
          <strong :style="esProfile('name')">{{ profileName() }}</strong>
          <p v-if="block.props.showStats !== false && profileLayout() !== 'row'" :style="esProfile('meta')">
            {{ profileStats() }}
          </p>
        </div>

        <span
          v-if="['card', 'row', 'banner'].includes(profileLayout())"
          class="pv-profile__arrow"
          data-link="/me"
        >›</span>
      </div>

      <div
        v-if="block.props.showPoints !== false && (profileLayout() === 'center' || profileLayout() === 'cover')"
        class="pv-profile__points"
        :class="`is-${profilePointsLayout()}`"
      >
        <div class="pv-profile__points-head">
          <div>
            <span class="pv-profile__points-label" :style="esProfile('meta')">{{ t('menu.balance') }}</span>
            <strong :style="esProfile('points')">¥{{ profilePoints() }}</strong>
          </div>
          <span class="pv-profile__btn" :style="esProfile('button')" data-link="/recharge">{{ s('buttonText') || t('nav.recharge') }}</span>
        </div>
        <div class="pv-profile__member">
          <span>{{ profileMember() }}</span>
          <em data-link="/recharge?tab=redeem">{{ t('menu.redeem') }} ›</em>
        </div>
      </div>
    </div>

    <aside
      v-else-if="block.type === 'sidebar'"
      class="pv-sidebar"
      :class="[layoutClass('iconText'), { 'is-collapsed': innerCollapsed }]"
      :style="{ width: `${sidebarWidth()}px` }"
    >
      <div class="pv-sidebar__head">
        <div v-if="!innerCollapsed && hasSidebarTitle()" class="pv-sidebar__title">
          <span class="pv-sidebar__title-content" :style="es('title')">
            <el-icon v-if="sidebarTitleParts().icon && iconOf(s('titleIcon'))">
              <component :is="iconOf(s('titleIcon'))" />
            </el-icon>
            <img
              v-if="sidebarTitleParts().image && s('titleImage')"
              :src="s('titleImage')"
              alt=""
              class="pv-sidebar__title-img"
              :style="fitStyle(s('titleImageFit'))"
            />
            <span v-if="sidebarTitleParts().text && !innerCollapsed">{{ s('title') }}</span>
          </span>
        </div>
        <button
          v-if="propBoolean(block, 'collapsible')"
          type="button"
          class="pv-sidebar__toggle"
          :title="innerCollapsed ? localizeText('展开侧边栏') : localizeText('收起侧边栏')"
          @click.stop="toggleSidebar"
        >
          <el-icon><component :is="iconOf(innerCollapsed ? 'Expand' : 'Fold')" /></el-icon>
        </button>
      </div>
      <nav class="pv-sidebar__menu">
        <span
          v-for="(item, i) in items('items')"
          :key="i"
          class="pv-sidebar__item"
          :class="{ 'is-active': isActiveTab(text(item, 'link'), i) }"
          :style="isActiveTab(text(item, 'link'), i) ? es('itemActive') : es('item')"
          :data-link="text(item, 'link')" :data-mode="text(item, 'linkMode')"
        >
          <el-icon v-if="iconOf(text(item, 'icon'))">
            <component :is="iconOf(text(item, 'icon'))" />
          </el-icon>
          <span v-if="s('layout') !== 'icon'" class="pv-sidebar__label">{{ localizeText(text(item, 'label')) }}</span>
        </span>
      </nav>
      <div v-if="items('foot').length" class="pv-sidebar__foot">
        <span
          v-for="(item, i) in items('foot')"
          :key="i"
          class="pv-action"
          :class="[`is-${text(item, 'content') || 'text'}`, { 'is-primary': text(item, 'variant') === 'primary' }]"
          :style="text(item, 'variant') === 'primary' ? es('actionPrimary') : es('action')"
          :data-link="text(item, 'link')" :data-mode="text(item, 'linkMode')"
        >
          <el-icon v-if="actionParts(item).icon && iconOf(text(item, 'icon'))">
            <component :is="iconOf(text(item, 'icon'))" />
          </el-icon>
          <img
            v-if="actionParts(item).image && text(item, 'image')"
            :src="text(item, 'image')"
            alt=""
            class="pv-action__avatar"
            :style="fitStyle(text(item, 'imageFit'))"
          />
          <span v-if="actionParts(item).text">{{ localizeText(text(item, 'label')) }}</span>
        </span>
      </div>
    </aside>

    <footer v-else-if="block.type === 'footer'" class="pv-footer">
      <div class="pv-footer__brand">
        <strong :style="es('brand')">{{ s('brand') || '崇胜 AIGC' }}</strong>
        <p v-if="s('desc')" :style="es('desc')">{{ s('desc') }}</p>
      </div>
      <div class="pv-footer__links">
        <span v-for="(item, i) in items('links')" :key="i" :style="es('link')" :data-link="text(item, 'link')" :data-mode="text(item, 'linkMode')">{{ localizeText(text(item, 'label')) }}</span>
      </div>
      <div class="pv-footer__meta">
        <p v-if="s('contact')" :style="es('desc')">{{ s('contact') }}</p>
        <p v-if="s('copyright')" :style="es('copyright')">{{ s('copyright') }}</p>
        <p v-if="s('icp')" :style="es('copyright')">{{ s('icp') }}</p>
      </div>
    </footer>

    <div v-else class="pv-unknown">{{ String(block.type).indexOf('app:') === 0 ? t('deco.appSpecific') : t('deco.unsupported', { type: String(block.type) }) }}</div>
  </div>
</template>

<style scoped>
.pv {
  min-height: var(--pv-height, auto);
  max-width: var(--pv-max-width, none);
  margin-left: auto;
  margin-right: auto;
  /* 所有组件默认透明，露出页面配色背景；需要底色时在装修里单独设置。 */
  background: var(--pv-bg, transparent);
  border-radius: var(--pv-radius, 0);
  font-size: var(--pv-text-size, inherit);
  color: var(--pv-ink, inherit);
  line-height: 1.6;
}

/* 吸顶导航需脱离自身短容器，否则 sticky 只能在导航高度内移动。 */
.pv--sticky-host {
  display: contents;
}

/* display: contents 的根节点无法承载宽度限制，转交内部元素。 */
.pv--sticky-host > * {
  max-width: var(--pv-max-width, none);
  margin-left: auto;
  margin-right: auto;
}

.pv h1,
.pv h3,
.pv h4 {
  margin: 0;
  color: var(--pv-ink, inherit);
}

.pv-hero {
  padding: var(--pv-pad-t, var(--pv-pad-y, 40px)) var(--pv-pad-r, var(--pv-pad-x, 28px)) var(--pv-pad-b, var(--pv-pad-y, 40px)) var(--pv-pad-l, var(--pv-pad-x, 28px));
  margin: var(--pv-mar-t, var(--pv-mar-y, 0)) var(--pv-mar-r, var(--pv-mar-x, 0)) var(--pv-mar-b, var(--pv-mar-y, 0)) var(--pv-mar-l, var(--pv-mar-x, 0));
  /* 默认使用页面背景，文字色跟随页面配色。 */
  background: var(--pv-bg, transparent);
  color: var(--pv-ink, inherit);
}

.pv-hero h1 {
  margin-bottom: 10px;
  font-size: var(--pv-title-size, 30px);
  color: var(--pv-ink, inherit);
}

.pv-hero p {
  margin: 0 0 18px;
  opacity: 0.92;
}

.pv-btn {
  display: inline-block;
  padding: 8px 18px;
  border-radius: 999px;
  background: #fff;
  color: var(--pv-accent, #2f6bff);
  font-size: 13px;
  font-weight: 600;
}

.pv-btn--solid {
  background: var(--pv-accent, #2f6bff);
  color: #fff;
}

.pv-section {
  padding: var(--pv-pad-t, var(--pv-pad-y, 22px)) var(--pv-pad-r, var(--pv-pad-x, 24px)) var(--pv-pad-b, var(--pv-pad-y, 22px)) var(--pv-pad-l, var(--pv-pad-x, 24px));
  margin: var(--pv-mar-t, var(--pv-mar-y, 0)) var(--pv-mar-r, var(--pv-mar-x, 0)) var(--pv-mar-b, var(--pv-mar-y, 0)) var(--pv-mar-l, var(--pv-mar-x, 0));
}

.pv-section h3 {
  margin-bottom: 12px;
  font-size: var(--pv-title-size, 17px);
}

/* 个人信息：组件自带内边距，外层不再叠加 pv-section 的默认留白 */
.pv-profile-wrap {
  padding: var(--pv-pad-t, var(--pv-pad-y, 0)) var(--pv-pad-r, var(--pv-pad-x, 0)) var(--pv-pad-b, var(--pv-pad-y, 0)) var(--pv-pad-l, var(--pv-pad-x, 0));
}

.pv-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.pv-card {
  padding: 14px;
  border: 1px solid var(--pv-border, #eef1f6);
  border-radius: 10px;
}

.pv-card p {
  margin: 6px 0 0;
  color: var(--pv-muted, #6b7280);
  font-size: var(--pv-text-size, 13px);
}

.pv-muted {
  color: var(--pv-muted, #6b7280);
  font-size: var(--pv-text-size, 13px);
}

.pv-rich {
  white-space: pre-wrap;
  color: var(--pv-ink, inherit);
}

.pv-img {
  display: block;
  width: 100%;
  height: var(--pv-height, auto);
  aspect-ratio: 16 / 9;
  border-radius: 10px;
  object-fit: cover;
}

.pv-img-empty,
.pv-gallery-empty {
  display: grid;
  place-items: center;
  aspect-ratio: 16 / 9;
  border-radius: 10px;
  background: var(--pv-surface-soft, #f1f5f9);
  color: #94a3b8;
  font-size: 12px;
}

.pv-divider {
  padding-left: 24px;
  padding-right: 24px;
}

.pv-divider-line {
  display: block;
  width: 100%;
}

.pv-image-item {
  margin: 0;
}

.pv-image-item figcaption {
  padding: 6px 2px 0;
  font-size: var(--pv-text-size, 12px);
  color: var(--pv-muted, #6b7280);
}

.pv-image-stack {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.pv-slider {
  position: relative;
}

.pv-slider__dots {
  position: absolute;
  right: 0;
  bottom: 10px;
  left: 0;
  display: flex;
  justify-content: center;
  gap: 6px;
}

.pv-slider__dots span {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  background: rgb(255 255 255 / 60%);
}

.pv-slider__dots span.is-active {
  width: 16px;
  background: #fff;
}

.pv-mix {
  display: grid;
  gap: 8px;
  grid-auto-rows: 150px;
}

.pv-mix figure {
  position: relative;
  margin: 0;
  overflow: hidden;
  border-radius: 10px;
}

.pv-mix img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.pv-mix figcaption {
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  padding: 4px 8px;
  background: rgb(15 23 42 / 45%);
  color: #fff;
  font-size: var(--pv-text-size, 12px);
}

.pv-mix.is-left1right2 {
  grid-template-columns: 2fr 1fr;
}

.pv-mix.is-left1right2 > :nth-child(1) {
  grid-column: 1;
  grid-row: 1 / span 2;
}

.pv-mix.is-left1right2 > :nth-child(2) {
  grid-column: 2;
  grid-row: 1;
}

.pv-mix.is-left1right2 > :nth-child(3) {
  grid-column: 2;
  grid-row: 2;
}

.pv-mix.is-left2right1 {
  grid-template-columns: 1fr 2fr;
}

.pv-mix.is-left2right1 > :nth-child(1) {
  grid-column: 1;
  grid-row: 1;
}

.pv-mix.is-left2right1 > :nth-child(2) {
  grid-column: 1;
  grid-row: 2;
}

.pv-mix.is-left2right1 > :nth-child(3) {
  grid-column: 2;
  grid-row: 1 / span 2;
}

.pv-mix.is-top1bottom2 {
  grid-template-columns: 1fr 1fr;
}

.pv-mix.is-top1bottom2 > :nth-child(1) {
  grid-column: 1 / span 2;
  grid-row: 1;
}

.pv-mix.is-top1bottom2 > :nth-child(2) {
  grid-column: 1;
  grid-row: 2;
}

.pv-mix.is-top1bottom2 > :nth-child(3) {
  grid-column: 2;
  grid-row: 2;
}

.pv-mix.is-top2bottom1 {
  grid-template-columns: 1fr 1fr;
}

.pv-mix.is-top2bottom1 > :nth-child(1) {
  grid-column: 1;
  grid-row: 1;
}

.pv-mix.is-top2bottom1 > :nth-child(2) {
  grid-column: 2;
  grid-row: 1;
}

.pv-mix.is-top2bottom1 > :nth-child(3) {
  grid-column: 1 / span 2;
  grid-row: 2;
}

.pv-gallery {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 10px;
}

.pv-gallery figure {
  margin: 0;
  overflow: hidden;
  border: 1px solid var(--pv-border, #eef1f6);
  border-radius: 10px;
  background: var(--pv-surface-soft, #f8fafc);
}

.pv-gallery img {
  display: block;
  width: 100%;
  aspect-ratio: 4 / 3;
  object-fit: cover;
}

.pv-gallery figcaption {
  padding: 6px 8px;
  font-size: var(--pv-text-size, 12px);
  color: var(--pv-ink, inherit);
}

.pv-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.pv-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 14px;
  border: 1px solid var(--pv-border, #e2e8f0);
  border-radius: 999px;
  font-size: var(--pv-text-size, 12px);
  color: var(--pv-ink, inherit);
  cursor: pointer;
}

.pv-tab__icon {
  font-size: 15px;
  color: var(--pv-accent, var(--cs-brand, #2f6bff));
}

/* 快捷导航：一行一个 / 一行多个 */
.pv-tabs.is-list {
  flex-direction: column;
  align-items: stretch;
}

.pv-tabs.is-grid2,
.pv-tabs.is-grid3,
.pv-tabs.is-grid4 {
  display: grid;
  gap: 10px;
}

.pv-tabs.is-grid2 {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.pv-tabs.is-grid3 {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

.pv-tabs.is-grid4 {
  grid-template-columns: repeat(4, minmax(0, 1fr));
}

.pv-tabs.is-list .pv-tab,
.pv-tabs.is-grid2 .pv-tab,
.pv-tabs.is-grid3 .pv-tab,
.pv-tabs.is-grid4 .pv-tab {
  justify-content: flex-start;
  width: 100%;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--pv-surface, #fff);
}

.pv-tabs.is-grid3 .pv-tab,
.pv-tabs.is-grid4 .pv-tab {
  justify-content: center;
  padding: 12px 8px;
}

/* 关闭边框时不显示分割线 */
.pv-tabs.is-borderless .pv-tab {
  border-color: transparent;
}

/* 一行一个：行间下划线分隔，去掉卡片底色与圆角 */
.pv-tabs.is-list .pv-tab {
  padding: 12px 2px;
  border: none;
  border-bottom: 1px solid #e2e8f0;
  border-radius: 0;
  background: transparent;
}

.pv-tabs.is-list .pv-tab:last-child {
  border-bottom-color: transparent;
}

/* 一行一个时右侧更多箭头 */
.pv-tabs.is-list .pv-tab__arrow {
  margin-left: auto;
  color: inherit;
  font-size: 15px;
  opacity: 0.4;
}

.pv-tabs.is-list .pv-tab__label {
  flex: 1;
  min-width: 0;
}

.pv-faq p {
  margin: 4px 0 12px;
  color: var(--pv-muted, #6b7280);
  font-size: var(--pv-text-size, 13px);
}

.pv-stats {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 10px;
}

.pv-stat {
  padding: 14px;
  border-radius: 12px;
  background: var(--pv-surface-soft, #f8fafc);
  text-align: center;
}

.pv-stat strong {
  display: block;
  font-size: var(--pv-title-size, 20px);
  color: var(--pv-accent, #2f6bff);
}

.pv-stat span {
  font-size: var(--pv-text-size, 12px);
  color: var(--pv-muted, #6b7280);
}

.pv-brand {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}

.pv-brand-item {
  padding: 12px 16px;
  border: 1px solid var(--pv-border, #eef1f6);
  border-radius: 10px;
  font-size: var(--pv-text-size, 12px);
  color: var(--pv-ink, inherit);
}

.pv-notice {
  display: flex;
  align-items: center;
  gap: 10px;
  margin: var(--pv-mar-t, var(--pv-mar-y, 12px)) var(--pv-mar-r, var(--pv-mar-x, 24px)) var(--pv-mar-b, var(--pv-mar-y, 12px)) var(--pv-mar-l, var(--pv-mar-x, 24px));
  padding: var(--pv-pad-t, var(--pv-pad-y, 10px)) var(--pv-pad-r, var(--pv-pad-x, 14px)) var(--pv-pad-b, var(--pv-pad-y, 10px)) var(--pv-pad-l, var(--pv-pad-x, 14px));
  border-radius: 10px;
  background: var(--pv-bg, transparent);
  color: var(--pv-ink, #b45309);
  font-size: var(--pv-text-size, 12px);
}

.pv-notice span {
  flex: 1;
}

.pv-countdown {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin: var(--pv-mar-t, var(--pv-mar-y, 12px)) var(--pv-mar-r, var(--pv-mar-x, 24px)) var(--pv-mar-b, var(--pv-mar-y, 12px)) var(--pv-mar-l, var(--pv-mar-x, 24px));
  padding: var(--pv-pad-t, var(--pv-pad-y, 18px)) var(--pv-pad-r, var(--pv-pad-x, 18px)) var(--pv-pad-b, var(--pv-pad-y, 18px)) var(--pv-pad-l, var(--pv-pad-x, 18px));
  border-radius: 16px;
  background: var(--pv-bg, transparent);
  color: var(--pv-ink, #fff);
}

.pv-countdown p {
  margin: 4px 0 0;
  color: var(--pv-muted, #b9c6d8);
  font-size: var(--pv-text-size, 12px);
}

.pv-clock {
  display: flex;
  gap: 8px;
}

.pv-clock-cell {
  min-width: 46px;
  padding: 6px 4px;
  border-radius: 10px;
  background: rgb(255 255 255 / 12%);
  text-align: center;
}

.pv-clock-cell strong {
  display: block;
  font-size: var(--pv-title-size, 18px);
}

.pv-clock-cell span {
  font-size: var(--pv-text-size, 11px);
  color: var(--pv-muted, #b9c6d8);
}

.pv-countdown-done {
  font-size: var(--pv-text-size, 12px);
  color: var(--pv-muted, #b9c6d8);
}

.pv-coupon {
  display: flex;
  align-items: center;
  gap: 12px;
  margin: var(--pv-mar-t, var(--pv-mar-y, 12px)) var(--pv-mar-r, var(--pv-mar-x, 24px)) var(--pv-mar-b, var(--pv-mar-y, 12px)) var(--pv-mar-l, var(--pv-mar-x, 24px));
  padding: var(--pv-pad-t, var(--pv-pad-y, 14px)) var(--pv-pad-r, var(--pv-pad-x, 16px)) var(--pv-pad-b, var(--pv-pad-y, 14px)) var(--pv-pad-l, var(--pv-pad-x, 16px));
  border: 1px dashed #f4b183;
  border-radius: 14px;
  background: var(--pv-bg, transparent);
}

.pv-coupon-amount {
  padding-right: 12px;
  border-right: 1px dashed #f4b183;
  text-align: center;
}

.pv-coupon-amount strong {
  display: block;
  font-size: var(--pv-title-size, 22px);
  color: var(--pv-ink, #e26a00);
}

.pv-coupon-amount span {
  font-size: var(--pv-text-size, 11px);
  color: var(--pv-muted, #a16207);
}

.pv-coupon-body {
  flex: 1;
}

.pv-coupon-body h4 {
  font-size: var(--pv-title-size, 14px);
}

.pv-coupon-body p {
  margin: 4px 0 0;
  font-size: var(--pv-text-size, 12px);
  color: var(--pv-muted, #a16207);
}

.pv-coupon-body code {
  display: inline-block;
  margin-top: 6px;
  padding: 1px 8px;
  border-radius: 6px;
  background: #ffe7cf;
  color: #b45309;
  font-size: 11px;
}

.pv-coupon .pv-btn {
  padding: 6px 12px;
  background: #e26a00;
  color: #fff;
  font-size: 12px;
}

.pv-cta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: var(--pv-pad-t, var(--pv-pad-y, 22px)) var(--pv-pad-r, var(--pv-pad-x, 24px)) var(--pv-pad-b, var(--pv-pad-y, 22px)) var(--pv-pad-l, var(--pv-pad-x, 24px));
  margin: var(--pv-mar-t, var(--pv-mar-y, 0)) var(--pv-mar-r, var(--pv-mar-x, 0)) var(--pv-mar-b, var(--pv-mar-y, 0)) var(--pv-mar-l, var(--pv-mar-x, 0));
  background: var(--pv-bg, transparent);
}

.pv-video {
  display: grid;
  place-items: center;
  aspect-ratio: 16 / 9;
  border-radius: 12px;
  background: #0f172a;
  color: #94a3b8;
  font-size: 12px;
}

/* 站点态视频直接播放 */
.pv-video__player {
  width: 100%;
  height: 100%;
  border-radius: inherit;
  background: #000;
}

.pv-contact {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin: var(--pv-mar-t, var(--pv-mar-y, 12px)) var(--pv-mar-r, var(--pv-mar-x, 24px)) var(--pv-mar-b, var(--pv-mar-y, 12px)) var(--pv-mar-l, var(--pv-mar-x, 24px));
  padding: var(--pv-pad-t, var(--pv-pad-y, 18px)) var(--pv-pad-r, var(--pv-pad-x, 18px)) var(--pv-pad-b, var(--pv-pad-y, 18px)) var(--pv-pad-l, var(--pv-pad-x, 18px));
  border-radius: 16px;
  background: var(--pv-bg, transparent);
}

.pv-contact p {
  margin: 4px 0 0;
  font-size: var(--pv-text-size, 12px);
  color: var(--pv-muted, #6b7280);
}

.pv-contact .pv-btn {
  align-self: flex-start;
}

.pv-unknown {
  margin: 12px 24px;
  padding: 18px;
  border: 1px dashed #cbd5e1;
  border-radius: 10px;
  color: #94a3b8;
  font-size: 12px;
  text-align: center;
}

.pv-universal.is-split {
  display: grid;
  grid-template-columns: 1.1fr 1fr;
  gap: 18px;
  align-items: center;
}

.pv-universal__main {
  min-width: 0;
}

.pv-universal__main .pv-btn {
  margin-top: 10px;
}

.pv-universal__img {
  width: 100%;
  aspect-ratio: 16 / 9;
  border-radius: 12px;
  object-fit: cover;
}

.pv-universal__grid {
  margin-top: 14px;
}

.pv-card__img {
  width: 100%;
  margin-bottom: 8px;
  border-radius: 8px;
  aspect-ratio: 16 / 9;
  object-fit: cover;
}

.pv-text {
  margin: 8px 0 0;
  color: var(--pv-muted, #4b5563);
  white-space: pre-wrap;
}

.pv-html {
  overflow: hidden;
}

.pv-html :deep(img) {
  max-width: 100%;
}

/* 组件展示样式变体 */
.pv-hero.is-center {
  text-align: center;
}

.pv-grid.is-grid3 {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

.pv-grid.is-grid4 {
  grid-template-columns: repeat(4, minmax(0, 1fr));
}

.pv-grid.is-list {
  grid-template-columns: 1fr;
}

.pv-gallery.is-grid3 {
  grid-template-columns: repeat(3, 1fr);
}

.pv-gallery.is-grid4 {
  grid-template-columns: repeat(4, 1fr);
}

.pv-gallery.is-stack {
  grid-template-columns: 1fr;
}

.pv-tabs.is-line .pv-tab {
  border-color: transparent;
  border-bottom: 2px solid #e2e8f0;
  border-radius: 0;
}

.pv-tabs.is-block .pv-tab {
  border-radius: 6px;
}

/* 快捷导航吸顶：滚动到顶部时固定在画布顶部。 */
.pv-section.is-sticky {
  position: sticky;
  top: 0;
  z-index: 10;
  background: var(--pv-bg, transparent);
}

.pv-faq.is-card {
  margin-bottom: 10px;
  padding: 12px 14px;
  border: 1px solid var(--pv-border, #eef1f6);
  border-radius: 10px;
}

.pv-faq.is-card p {
  margin-bottom: 0;
}

.pv-stats.is-grid3 {
  grid-template-columns: repeat(3, 1fr);
}

.pv-stats.is-grid4 {
  grid-template-columns: repeat(4, 1fr);
}

.pv-brand.is-row {
  flex-wrap: nowrap;
  overflow-x: auto;
}

.pv-brand.is-row .pv-brand-item {
  flex: 0 0 auto;
}

.pv-notice.is-card {
  flex-direction: column;
  align-items: flex-start;
  gap: 6px;
}

.pv-countdown.is-row {
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
}

.pv-countdown.is-row > div:first-child {
  flex: 1;
}

.pv-coupon.is-column {
  flex-direction: column;
  align-items: stretch;
}

.pv-coupon.is-column .pv-coupon-amount {
  padding-right: 0;
  padding-bottom: 10px;
  border-right: none;
  border-bottom: 1px dashed #f4b183;
  text-align: left;
}

.pv-coupon.is-column .pv-btn {
  align-self: flex-start;
}

.pv-cta.is-center {
  flex-direction: column;
  justify-content: center;
  gap: 12px;
  text-align: center;
}

.pv-cta.is-column {
  flex-direction: column;
  align-items: flex-start;
}

.pv-contact.is-row {
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
}

.pv-contact.is-row .pv-btn {
  align-self: center;
}

/* 顶部导航 */
.pv-navbar {
  display: flex;
  align-items: center;
  gap: 20px;
  margin: var(--pv-mar-t, var(--pv-mar-y, 0)) var(--pv-mar-r, var(--pv-mar-x, 0)) var(--pv-mar-b, var(--pv-mar-y, 0)) var(--pv-mar-l, var(--pv-mar-x, 0));
  padding: var(--pv-pad-t, var(--pv-pad-y, 14px)) var(--pv-pad-r, var(--pv-pad-x, 32px)) var(--pv-pad-b, var(--pv-pad-y, 14px)) var(--pv-pad-l, var(--pv-pad-x, 32px));
  background: var(--pv-bg, transparent);
  color: var(--pv-ink, inherit);
  border-bottom: 1px solid var(--pv-border, #f5f5f5);
}

.pv-navbar.is-dark {
  background: var(--pv-bg, transparent);
  color: var(--pv-ink, #f8fafc);
  border-bottom-color: var(--pv-border, rgba(255, 255, 255, 0.08));
}

/* 吸顶时保持较低层级，避免盖住编辑区选中框与操作按钮。 */
.pv-navbar.is-sticky {
  position: sticky;
  top: 0;
  z-index: 10;
}

/* 开启滚动固定后：顶部保持透明，滚动后切换为设定的背景色。 */
.pv-navbar.is-scrollable {
  background: var(--pv-bg, transparent);
  transition: background-color 0.2s ease;
}

.pv-navbar.is-dark.is-scrollable {
  background: var(--pv-bg, transparent);
}

.pv-navbar.is-scrollable.is-scrolled {
  /* 未单独设置滚动背景时跟随页面配色底色，避免滚动后突然变成白色。 */
  background: var(--pv-sticky-bg, var(--pv-page-bg, #ffffff));
  border-bottom-color: var(--pv-border, #f5f5f5);
}

/* 滚动后的投影只显示在导航下方，用底部渐变代替四周泛光的 box-shadow。 */
.pv-navbar.is-sticky.is-scrollable.is-scrolled::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  top: 100%;
  height: 10px;
  background: linear-gradient(180deg, rgba(15, 23, 42, 0.16), rgba(15, 23, 42, 0));
  pointer-events: none;
}

.pv-navbar.is-dark.is-scrollable.is-scrolled {
  background: var(--pv-sticky-bg, var(--pv-page-bg, #0f172a));
  border-bottom-color: var(--pv-border, rgba(255, 255, 255, 0.08));
}

.pv-navbar__links span:hover {
  color: var(--pv-ink, inherit);
}

.pv-navbar__brand {
  display: flex;
  align-items: center;
  gap: 8px;
}

.pv-navbar__logo {
  width: 26px;
  height: 26px;
  border-radius: 8px;
  object-fit: cover;
}

.pv-navbar__links {
  display: flex;
  flex: 1;
  gap: 20px;
  margin-left: 12px;
}

.pv-navbar__links span {
  font-size: var(--pv-text-size, 13px);
  color: var(--pv-muted, #475569);
  white-space: nowrap;
}

.pv-navbar__actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

/* 窄屏（手机 / 缩窄窗口）：品牌与操作区保持不挤压，导航链接横向滚动，
   避免整行把页面撑出横向滚动条。 */
@media (max-width: 720px) {
  .pv-navbar {
    gap: 8px;
    padding-left: 12px;
    padding-right: 12px;
  }

  .pv-navbar__brand {
    flex: 0 1 auto;
    min-width: 0;
    max-width: 46%;
  }

  .pv-navbar__brand strong {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .pv-navbar__links {
    flex: 1 1 0;
    min-width: 0;
    gap: 12px;
    margin-left: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }

  .pv-navbar__links::-webkit-scrollbar {
    display: none;
  }

  /* 按钮区放不下时在自身内部横向滚动，不再把整页撑宽。 */
  .pv-navbar__actions {
    flex: 0 1 auto;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }

  .pv-navbar__actions::-webkit-scrollbar {
    display: none;
  }

  .pv-navbar__actions > * {
    flex: none;
  }
}

.pv-action {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 8px 14px;
  border-radius: 8px;
  background: var(--pv-surface-soft, #f1f5f9);
  color: var(--pv-ink, inherit);
  font-size: 13px;
  white-space: nowrap;
  cursor: pointer;
}

.pv-action.is-primary {
  background: var(--pv-accent, #2f6bff);
  color: #ffffff;
}

.pv-action.is-icon,
.pv-action.is-image {
  width: 34px;
  height: 34px;
  padding: 0;
  overflow: hidden;
}

.pv-action.is-iconText,
.pv-action.is-imageText {
  gap: 6px;
}

.pv-action.is-imageText .pv-action__avatar {
  flex: none;
  width: 22px;
  height: 22px;
  border-radius: 6px;
}

.pv-action .el-icon {
  font-size: 16px;
}

.pv-action__avatar {
  display: block;
  flex: none;
  width: 22px;
  height: 22px;
  max-width: 22px;
  max-height: 22px;
  border-radius: 6px;
  object-fit: cover;
}

/* 用户下拉菜单：顶部会员与余额概览。 */
.pv-user-menu {
  min-width: 220px;
}

/* 顶部渐变卡片贴合弹层上边缘，不留菜单默认的内边距。 */
.pv-user-menu__list {
  padding-top: 0;
}

/* 卡片作为整块菜单项：去掉菜单项默认内边距与悬停底色。 */
.pv-user-menu :deep(.pv-user-menu__card-item) {
  display: block;
  padding: 0;
  margin: 0;
  --el-dropdown-menuItem-hover-fill: transparent;
  --el-dropdown-menuItem-hover-color: inherit;
}

.pv-user-menu__card {
  padding: 12px 16px 14px;
  border-bottom: 1px solid var(--el-border-color-lighter, rgba(15, 23, 42, 0.08));
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--pv-accent, #2f6bff) 14%, transparent),
    color-mix(in srgb, var(--pv-accent, #2f6bff) 2%, transparent) 70%
  );
  cursor: pointer;
  transition: background 0.2s ease;
}

.pv-user-menu__card:hover {
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--pv-accent, #2f6bff) 22%, transparent),
    color-mix(in srgb, var(--pv-accent, #2f6bff) 5%, transparent) 70%
  );
}

.pv-user-menu__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.pv-user-menu__plan {
  display: inline-flex;
  align-items: center;
  padding: 2px 9px;
  border-radius: 999px;
  background: var(--pv-accent, #2f6bff);
  color: #ffffff;
  font-size: 12px;
  font-weight: 600;
  line-height: 18px;
  white-space: nowrap;
}

/* 未开通会员：标签改为中性灰，避免与付费会员混淆。 */
.pv-user-menu__card.is-normal .pv-user-menu__plan {
  background: color-mix(in srgb, var(--pv-ink, #0f172a) 12%, transparent);
  color: var(--pv-muted, #64748b);
}

.pv-user-menu__expire {
  color: var(--pv-muted, var(--el-text-color-secondary, #64748b));
  font-size: 11.5px;
  white-space: nowrap;
}

.pv-user-menu__wallet {
  display: flex;
  align-items: baseline;
  gap: 6px;
  margin-top: 10px;
}

.pv-user-menu__label {
  color: var(--pv-muted, var(--el-text-color-secondary, #64748b));
  font-size: 12px;
  white-space: nowrap;
}

.pv-user-menu__amount {
  color: var(--pv-ink, var(--el-text-color-primary, #0f172a));
  font-size: 20px;
  font-weight: 700;
  line-height: 1;
  letter-spacing: -0.01em;
}

.pv-user-menu__recharge {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  margin-left: auto;
  color: var(--pv-accent, var(--el-color-primary, #2f6bff));
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}

.pv-user-menu__arrow {
  font-size: 15px;
  line-height: 1;
}

/* AI 创作区 */
.pv-ai {
  margin: var(--pv-mar-t, var(--pv-mar-y, 0)) var(--pv-mar-r, var(--pv-mar-x, 0)) var(--pv-mar-b, var(--pv-mar-y, 0)) var(--pv-mar-l, var(--pv-mar-x, 0));
  padding: var(--pv-pad-t, var(--pv-pad-y, 56px)) var(--pv-pad-r, var(--pv-pad-x, 32px)) var(--pv-pad-b, var(--pv-pad-y, 56px)) var(--pv-pad-l, var(--pv-pad-x, 32px));
}

.pv-ai h2 {
  margin: 0 0 18px;
  font-size: var(--pv-title-size, 24px);
  text-align: center;
}

.pv-ai__box {
  width: 100%;
  box-sizing: border-box;
  padding: 16px;
  border: 1px solid var(--pv-border, #e8eefb);
  border-radius: 18px;
  background: var(--pv-surface, #ffffff);
  box-shadow: 0 18px 50px rgba(47, 107, 255, 0.12);
}

.pv-ai__modes {
  display: flex;
  flex-wrap: nowrap;
  gap: 8px;
  margin-bottom: 12px;
  /* 标签超出预览宽度时不换行挤压输入框。 */
  overflow-x: hidden;
  overflow-y: hidden;
  white-space: nowrap;
}

.pv-ai__mode {
  flex: 0 0 auto;
  padding: 5px 12px;
  border-radius: 999px;
  background: var(--pv-surface-soft, #f1f5f9);
  color: var(--pv-muted, #475569);
  font-size: 13px;
  white-space: nowrap;
  cursor: pointer;
}

.pv-ai__mode.is-active {
  background: var(--pv-accent, #2f6bff);
  color: #ffffff;
}

.pv-ai__input {
  min-height: 84px;
  padding: 12px;
  border-radius: 12px;
  background: var(--pv-surface-soft, #f8fafc);
  color: #94a3b8;
  font-size: 14px;
}

/* 站点态真实输入框：沿用装修占位外观，去掉原生边框 */
input.pv-ai__input {
  display: block;
  width: 100%;
  border: none;
  outline: none;
  font-family: inherit;
}

input.pv-ai__input:focus {
  box-shadow: inset 0 0 0 1px #c7d2fe;
}

.pv-ai__file {
  display: none;
}

.pv:not(.pv--editing) .pv-ai__mode,
.pv:not(.pv--editing) .pv-ai__attach,
.pv:not(.pv--editing) .pv-ai__submit {
  cursor: pointer;
}

.pv-ai__footer {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 12px;
}

.pv-ai__attach {
  font-size: 12px;
  color: var(--pv-muted, #475569);
}

.pv-ai__hint {
  flex: 1;
  font-size: 12px;
  color: #94a3b8;
}

.pv-ai__submit {
  padding: 10px 22px;
  border-radius: 10px;
  background: var(--pv-accent, #2f6bff);
  color: #ffffff;
  font-size: 14px;
}

/* 快捷入口 */
.pv-entries__title {
  margin: 0 0 12px;
  font-size: var(--pv-title-size, 16px);
}

.pv-entries {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}

.pv-entries.is-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
}

.pv-entry {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 14px;
  border: 1px solid var(--pv-border, #eef1f6);
  border-radius: 999px;
  background: var(--pv-surface, #ffffff);
  color: var(--pv-ink, inherit);
  font-size: 13px;
}

.pv-entries.is-grid .pv-entry {
  padding: 12px;
  border-radius: 12px;
}

.pv-entry__icon {
  width: 20px;
  height: 20px;
  border-radius: 6px;
  object-fit: cover;
}

.pv-entry__icon-svg {
  font-size: 20px;
  color: var(--pv-brand, #2f6bff);
}

.pv-card__icon {
  display: block;
  margin-bottom: 8px;
  font-size: 20px;
  color: var(--pv-brand, #2f6bff);
}

/* 作品瀑布流 */
.pv-masonry__head {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
}

.pv-masonry__head h3 {
  flex: 0 0 auto;
  margin: 0;
  font-size: var(--pv-title-size, 20px);
}

.pv-masonry__filters {
  display: flex;
  gap: 8px;
  /* 标签靠右，超出宽度时可横向滑动。 */
  margin-left: auto;
  min-width: 0;
  overflow-x: auto;
  overflow-y: hidden;
  white-space: nowrap;
}

.pv-masonry__filter {
  flex: 0 0 auto;
  padding: 4px 10px;
  border-radius: 999px;
  color: var(--pv-muted, #64748b);
  font-size: 13px;
  white-space: nowrap;
  cursor: pointer;
}

.pv-masonry__filter:hover {
  color: var(--pv-accent, #2f6bff);
}

.pv-masonry__filter.is-active {
  background: var(--pv-accent, #2f6bff);
  color: #ffffff;
}

.pv-masonry {
  column-gap: 12px;
}

.pv-masonry__item {
  position: relative;
  margin: 0 0 12px;
  overflow: hidden;
  border-radius: 12px;
  background: #eef2f7;
  break-inside: avoid;
}

.pv-masonry__item img {
  display: block;
  width: 100%;
  height: auto;
}

/* 缩略图未加载完成前按 3:4 占位，稳定瀑布流高度，避免连续触底加载多页。 */
.pv-masonry:not(.is-list) .pv-masonry__item img.is-pending {
  aspect-ratio: 3 / 4;
  object-fit: cover;
}

/* 滑出视口后卸载内部节点的占位卡片：高度由内联样式固定，仅保留轻量骨架。 */
.pv-masonry__item.is-unmounted,
.pv-assets__item.is-unmounted {
  background: linear-gradient(135deg, #eef2ff, #f8fafc);
  border-radius: 12px;
}

.pv-masonry__empty {
  display: grid;
  place-items: center;
  background: linear-gradient(135deg, #eef2ff, #e0f2fe);
  color: #93a4bd;
  font-size: 12px;
}

/* 作品列表无封面时的视频/音频占位：视频取第 2 秒画面并保持原始宽高比，音频展示音符图标。 */
.pv-masonry__media {
  display: block;
  width: 100%;
  height: auto;
  min-height: 120px;
  object-fit: cover;
  background: #0b1220;
  pointer-events: none;
}

.pv-masonry__audio {
  display: block;
  width: 100%;
  aspect-ratio: 1 / 1;
  object-fit: cover;
  background: #dbe7ff;
  pointer-events: none;
}

/* 悬停预览视频：绝对定位覆盖封面图，跟随卡片尺寸自适应裁切。 */
.pv-masonry__preview {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  background: #0b1220;
  pointer-events: none;
}

.pv-masonry__item figcaption strong {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pv-masonry__item figcaption {
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 10px;
  background: linear-gradient(transparent, rgba(15, 23, 42, 0.65));
  color: #ffffff;
}

/* 应用中心：图标 / 标题 / 上图下标题 / 左图右标题 */
/* 应用列表标题吸顶：长列表滚动时标题固定在顶部，PC 与手机端一致。
   --pv-sticky-top 用于让出宿主吸顶导航的高度，默认贴顶。
   背景按「物料背景 → 页面背景 → 站点背景」取值，未配置时不能写死白色，
   否则页面是彩色 / 深色时会出现一条突兀的白色色块（后台画布同理）。 */
.pv-apps-head.is-sticky {
  position: sticky;
  top: var(--pv-sticky-top, 0px);
  z-index: 5;
  padding: 10px 0 8px;
  background: var(--pv-bg, var(--pv-page-bg, var(--site-bg, #ffffff)));
}

.pv-apps-head.is-sticky h3 {
  margin-bottom: 8px;
}

@media (max-width: 640px) {
  .pv-apps-head.is-sticky {
    padding: 8px 0 6px;
  }

  .pv-apps-head.is-sticky h3 {
    margin-bottom: 6px;
  }
}

.pv-apps-tiles {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(84px, 1fr));
  gap: 10px;
}

.pv-app-tile {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 7px;
  padding: 14px 8px;
  border: 1px solid var(--pv-border, #e2e8f0);
  border-radius: 12px;
  background: var(--pv-surface, #fff);
}

.pv-app-tile__icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  border-radius: 12px;
  background: var(--pv-accent, #2f6bff);
  color: #fff;
  font-size: 20px;
  font-weight: 600;
}

.pv-app-tile__icon.is-1 {
  background: #7c4dff;
}

.pv-app-tile__icon.is-2 {
  background: #f4623a;
}

.pv-app-tile__icon.is-3 {
  background: #15a06e;
}

/* 应用图标支持图片地址，铺满图标底色区域 */
.pv-app-tile__img {
  width: 100%;
  height: 100%;
  border-radius: inherit;
  object-fit: cover;
}

.pv-app-tile strong {
  max-width: 100%;
  overflow: hidden;
  color: var(--pv-ink, inherit);
  font-size: 12px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pv-apps-grid {
  display: grid;
  /* 每行显示列数由装修配置下发，默认三列。 */
  grid-template-columns: repeat(var(--pv-apps-cols, 3), minmax(0, 1fr));
  gap: 10px;
}

/* 按分组显示：分组标题 + 组内网格 */
.pv-apps-groups {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.pv-apps-group__title {
  margin: 0 0 10px;
  color: var(--pv-muted, #64748b);
  font-size: 13px;
  font-weight: 600;
}

.pv-app-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px;
  border: 1px solid var(--pv-border, #e2e8f0);
  border-radius: 12px;
  background: var(--pv-surface, #fff);
}

.pv-app-card__cover,
.pv-app-row__cover {
  border-radius: 9px;
  background: linear-gradient(135deg, #dbe7ff, #eef2ff);
}

.pv-app-card__cover {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  aspect-ratio: 1 / 1;
  overflow: hidden;
  color: var(--pv-accent, #2f6bff);
  font-size: 22px;
  font-weight: 600;
}

.pv-app-card__img {
  width: 100%;
  height: 100%;
  border-radius: inherit;
  object-fit: cover;
}

.pv-app-card__cover.is-1,
.pv-app-row__cover.is-1 {
  background: linear-gradient(135deg, #e9dcff, #f4edff);
}

.pv-app-card__cover.is-2,
.pv-app-row__cover.is-2 {
  background: linear-gradient(135deg, #ffe3d6, #fff2ec);
}

.pv-app-card__cover.is-3,
.pv-app-row__cover.is-3 {
  background: linear-gradient(135deg, #d6f5e3, #edfbf3);
}

.pv-app-card strong,
.pv-app-row__body strong {
  color: var(--pv-ink, inherit);
  font-size: 13px;
  font-weight: 600;
}

.pv-app-card p,
.pv-app-row__body p {
  margin: 0;
  overflow: hidden;
  color: var(--pv-muted, #94a3b8);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pv-apps-rows {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.pv-app-row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px;
  border: 1px solid var(--pv-border, #e2e8f0);
  border-radius: 12px;
  background: var(--pv-surface, #fff);
}

.pv-app-row__cover {
  width: 52px;
  height: 52px;
  flex: none;
}

.pv-app-row__body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.pv-app-row__arrow {
  color: #cbd5e1;
  font-size: 16px;
}

.pv-apps__hint {
  margin: 10px 0 0;
  font-size: 11px;
}

/* 应用列表加载更多：触底自动加载时的兜底按钮，与列表同宽居中 */
.pv-apps-more {
  display: block;
  width: 100%;
  margin-top: 12px;
  padding: 9px 16px;
  border: 1px solid var(--site-line, rgba(120, 130, 150, 0.28));
  border-radius: 10px;
  background: var(--site-surface-soft, rgba(255, 255, 255, 0.7));
  color: var(--site-muted, #6b7280);
  font-size: 13px;
  line-height: 20px;
  cursor: pointer;
}
.pv-apps-more:hover {
  color: var(--site-brand, #2f6bff);
  border-color: var(--site-brand, #2f6bff);
}

/* 个人信息：居中大头像 / 左侧卡片 / 封面大图 / 极简一行 */
.pv-profile {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 18px 12px 8px;
}

.pv-profile.is-center .pv-profile__body {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 4px;
  text-align: center;
}

.pv-profile__avatar {
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 96px;
  height: 96px;
  border: 3px solid #fff;
  border-radius: 50%;
  background: var(--pv-accent, #ffbfa0);
  box-shadow: 0 10px 24px rgb(15 23 42 / 12%);
  color: #fff;
  font-size: 38px;
}

.pv-profile__avatar.is-sm {
  width: 56px;
  height: 56px;
  border-width: 2px;
  box-shadow: none;
  font-size: 24px;
}

/* 站点态展示真实头像 */
.pv-profile__avatar {
  overflow: hidden;
  cursor: pointer;
}

.pv-profile__avatar-img {
  width: 100%;
  height: 100%;
  border-radius: inherit;
  object-fit: cover;
}

.pv-profile__body strong {
  color: inherit;
  font-size: 18px;
  font-weight: 700;
}

.pv-profile__body p {
  margin: 0;
  color: inherit;
  font-size: 12px;
  opacity: 0.6;
}

.pv-profile.is-card,
.pv-profile.is-row {
  flex-direction: row;
  align-items: center;
  gap: 12px;
  padding: 14px;
  border: 1px solid var(--pv-border, #e2e8f0);
  border-radius: 14px;
  background: var(--pv-surface, #fff);
}

.pv-profile.is-row {
  padding: 10px 4px;
  border: none;
  background: transparent;
}

/* 卡片表面色跟随页面配色，文字继承页面文字色 */
.pv-profile.is-card {
  color: inherit;
}

.pv-profile.is-card .pv-profile__body p {
  color: var(--pv-muted, #8a7f74);
  opacity: 1;
}

.pv-profile.is-card .pv-profile__body,
.pv-profile.is-row .pv-profile__body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.pv-profile.is-card .pv-profile__body strong,
.pv-profile.is-row .pv-profile__body strong {
  font-size: 15px;
}

.pv-profile__arrow {
  color: inherit;
  font-size: 16px;
  opacity: 0.35;
}

/* 主色横幅：头像在左，昵称与统计在右，整条主色背景 */
.pv-profile.is-banner {
  flex-direction: row;
  align-items: center;
  gap: 14px;
  padding: 18px;
  border-radius: 16px;
  background: linear-gradient(135deg, var(--pv-accent, #f4623a), rgb(15 23 42 / 25%));
  color: #fff;
}

.pv-profile.is-banner .pv-profile__avatar {
  width: 64px;
  height: 64px;
  border-color: rgb(255 255 255 / 45%);
  background: rgb(255 255 255 / 22%);
  box-shadow: none;
  font-size: 26px;
}

.pv-profile.is-banner .pv-profile__body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.pv-profile.is-banner .pv-profile__body p {
  opacity: 0.78;
}

.pv-profile.is-cover {
  position: relative;
  align-items: flex-start;
  gap: 4px;
  padding: 0 0 14px;
  overflow: hidden;
  border-radius: 16px;
}

.pv-profile__cover {
  display: block;
  width: 100%;
  height: 120px;
  background: linear-gradient(135deg, var(--pv-accent, #ffb38a), rgb(15 23 42 / 22%));
}

.pv-profile.is-cover .pv-profile__avatar {
  width: 76px;
  height: 76px;
  margin: -38px 0 0 16px;
  font-size: 30px;
}

.pv-profile.is-cover .pv-profile__body {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 0 16px;
}

.pv-profile.is-cover .pv-profile__body strong {
  font-size: 16px;
}

.pv-profile__points {
  margin-top: 12px;
  padding: 16px;
  border: 1px solid var(--pv-border, #eef1f6);
  border-radius: 16px;
  background: var(--pv-surface, #fff);
  box-shadow: 0 8px 24px rgb(15 23 42 / 6%);
  color: inherit;
}

.pv-profile__points-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.pv-profile__points-label {
  display: block;
  color: var(--pv-muted, #8a7f74);
  font-size: 12px;
}

.pv-profile__points-head strong {
  color: var(--pv-accent, #f4623a);
  font-size: 30px;
  font-weight: 700;
  line-height: 1.15;
}

.pv-profile__points-head strong small {
  margin-left: 2px;
  font-size: 12px;
  font-weight: 600;
}

.pv-profile__btn {
  flex: none;
  padding: 10px 22px;
  border-radius: 999px;
  background: var(--pv-accent, #f4623a);
  color: #fff;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.pv-profile__member {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-top: 14px;
  padding-top: 12px;
  border-top: 1px solid var(--pv-border, #f3f4f6);
  color: var(--pv-muted, #8a7f74);
  font-size: 12px;
}

.pv-profile__member em {
  color: var(--pv-accent, #f4623a);
  font-style: normal;
  cursor: pointer;
}

/* 点数卡片：居中排列 */
.pv-profile__points.is-center {
  text-align: center;
}

.pv-profile__points.is-center .pv-profile__points-head {
  flex-direction: column;
  justify-content: center;
  gap: 12px;
}

.pv-profile__points.is-center .pv-profile__btn {
  width: 100%;
  text-align: center;
}

.pv-profile__points.is-center .pv-profile__member {
  justify-content: center;
}

/* 点数卡片：简约横条，无卡片底色 */
.pv-profile__points.is-split {
  padding: 0;
  border: none;
  background: transparent;
  box-shadow: none;
  color: inherit;
}

.pv-profile__points.is-split .pv-profile__points-label {
  color: inherit;
  opacity: 0.6;
}

.pv-profile__points.is-split .pv-profile__member {
  display: none;
}

/* 点数卡片：双列卡片（点数 + 会员） */
.pv-profile__points.is-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
  padding: 0;
  border: none;
  background: transparent;
  box-shadow: none;
}

.pv-profile__points.is-grid .pv-profile__points-head,
.pv-profile__points.is-grid .pv-profile__member {
  flex-direction: column;
  align-items: flex-start;
  justify-content: center;
  gap: 8px;
  margin: 0;
  padding: 14px;
  border: 1px solid var(--pv-border, #eef1f6);
  border-radius: 14px;
  background: var(--pv-surface, #fff);
}

.pv-profile__points.is-grid .pv-profile__points-head strong {
  font-size: 26px;
}

.pv-profile__points.is-grid .pv-profile__btn {
  width: 100%;
  text-align: center;
}

.pv-assets {
  display: grid;
  /* 每行显示列数由装修配置下发，默认三列。 */
  grid-template-columns: repeat(var(--pv-assets-cols, 3), minmax(0, 1fr));
  gap: 12px;
}

/* 资产的多种展示样式：宫格列数由配置控制，横向滑动与一行一个单独排布 */
.pv-assets.is-row {
  display: flex;
  gap: 12px;
  overflow-x: auto;
  padding-bottom: 4px;
  scroll-snap-type: x proximity;
}

.pv-assets.is-row .pv-assets__item {
  flex: 0 0 132px;
  scroll-snap-align: start;
}

.pv-assets.is-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.pv-assets.is-list .pv-assets__item {
  display: grid;
  grid-template-columns: 76px minmax(0, 1fr);
  grid-template-rows: auto auto;
  align-items: center;
  column-gap: 12px;
  padding: 7px;
  border: 1px solid var(--pv-border, #e9eef6);
  border-radius: 12px;
  background: var(--pv-surface, #fff);
}

.pv-assets.is-list .pv-assets__thumb {
  grid-row: 1 / span 2;
  width: 76px;
}

.pv-assets.is-list .pv-assets__item figcaption {
  margin-top: 0;
  white-space: normal;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

@media (max-width: 640px) {
  /* 窄屏最多两列；显式配置为一列时保持一列。 */
  .pv-assets.is-multi {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.pv-assets__item {
  margin: 0;
  min-width: 0;
}

.pv-assets__thumb {
  position: relative;
  aspect-ratio: 1 / 1;
  overflow: hidden;
  border: 1px solid var(--pv-border, #e2e8f0);
  border-radius: 12px;
  background: linear-gradient(135deg, #eef2ff, #f8fafc);
}

.pv-assets__thumb.is-video {
  background: linear-gradient(135deg, #e0f2fe, #f8fafc);
}

.pv-assets__thumb.is-audio {
  background: linear-gradient(135deg, #fef3c7, #f8fafc);
}

.pv-assets__thumb.is-digital {
  background: linear-gradient(135deg, #e6dcff, #f8fafc);
}

.pv-assets__kind {
  position: absolute;
  top: 8px;
  left: 8px;
  padding: 1px 7px;
  border-radius: 999px;
  /* 图片上的角标固定深底白字，不随页面配色变化，暗色下也清晰。 */
  background: rgb(15 23 42 / 62%);
  color: #ffffff;
  font-size: 10px;
  z-index: 1;
}

/* 站点态资产缩略图与点击预览 */
.pv-assets__img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

/* 视频缩略图只做封面展示，点击仍由外层卡片触发预览 */
.pv-assets__thumb video {
  pointer-events: none;
}

/* 音频资产使用音符图标作为封面 */
.pv-assets__audio-cover {
  position: absolute;
  inset: 0;
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.pv-masonry__item.is-clickable,
.pv-assets__item.is-clickable {
  cursor: pointer;
}

.pv-assets__item figcaption {
  margin-top: 6px;
  overflow: hidden;
  color: var(--pv-ink, inherit);
  font-size: var(--pv-text-size, 12px);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pv-assets__item small {
  display: block;
  color: var(--pv-muted, #94a3b8);
  font-size: 11px;
}

.pv-assets__hint {
  margin: 10px 0 0;
  color: var(--pv-muted, #94a3b8);
  font-size: 11px;
}

.pv-masonry.is-list {
  column-count: auto;
  gap: 12px;
}

.pv-masonry.is-list .pv-masonry__item {
  margin: 0;
}

.pv-masonry.is-list .pv-masonry__item img,
.pv-masonry.is-list .pv-masonry__media,
.pv-masonry.is-list .pv-masonry__audio,
.pv-masonry.is-list .pv-masonry__empty {
  height: auto;
  min-height: 0;
  aspect-ratio: 3 / 4;
  object-fit: cover;
}

/* 站点作品/资产为空时的缺省状态：图标与文案整体居中 */
.pv-empty {
  column-span: all;
  flex: 1 0 100%;
  grid-column: 1 / -1;
  width: 100%;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 40px 16px;
  text-align: center;
  color: var(--pv-muted, #94a3b8);
}

.pv-empty__art {
  width: 64px;
  height: 64px;
  color: var(--pv-border, currentColor);
  opacity: 0.9;
}

.pv-empty p {
  margin: 0;
  font-size: 13px;
}

/* 站点态可交互元素显示手型，装修态保持编辑语义 */
.pv:not(.pv--editing) [data-link]:not([data-link='']) {
  cursor: pointer;
}

/* 悬浮按钮：不占据页面布局高度 */
.pv--float-host {
  position: relative;
  height: 0;
  min-height: 0;
}

/* 底部标签栏：铺满屏幕底部并预留安全区，顶部一条可配置颜色的分割线。 */
.pv--tabbar-host {
  display: contents;
}

.pv-tabbar {
  position: fixed;
  right: 0;
  bottom: 0;
  left: 0;
  z-index: 85;
  display: flex;
  align-items: center;
  padding: 6px 8px calc(6px + env(safe-area-inset-bottom));
  background: var(--pv-tabbar-bg, var(--pv-surface, #fff));
  border-top: 1px solid var(--pv-border, #eef1f6);
}

/* 装修画布内由画布浮层接管定位，组件自身不再做视口固定。 */
.pv-tabbar.is-editing {
  position: static;
  width: 100%;
}

.pv-tabbar__item {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 2px;
  align-items: center;
  justify-content: center;
  padding: 4px 0;
  font-size: 11px;
  color: #94a3b8;
  text-decoration: none;
}

.pv-tabbar__item.is-active {
  color: var(--pv-accent, var(--cs-brand, #2f6bff));
}

.pv-tabbar__icon {
  font-size: 20px;
}

.pv-tabbar__img {
  width: 22px;
  height: 22px;
  object-fit: contain;
}

/* 侧边栏在浏览时固定在屏幕左侧；装修画布内由画布布局接管定位。 */
.pv--sidebar-fixed {
  position: fixed;
  top: 0;
  bottom: 0;
  left: 0;
  z-index: 20;
}

.pv--sidebar-host .pv-sidebar {
  height: var(--pv-height, 100%);
  box-sizing: border-box;
}

.pv-float {
  position: fixed;
  z-index: 90;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  font-size: 14px;
  color: var(--pv-ink, #ffffff);
  text-align: center;
  text-decoration: none;
  cursor: pointer;
  /* 未单独设置背景时使用页面主色，跟随页面配色方案。 */
  background: var(--pv-bg, var(--pv-accent, #2f6bff));
  border-radius: var(--pv-radius, 999px);
  box-shadow: 0 10px 24px rgb(15 23 42 / 22%);
}

.pv-float.is-editing {
  position: absolute;
}

.pv-float img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.pv-float__icon {
  font-size: 22px;
}

/* 侧边栏 */
.pv-sidebar {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin: var(--pv-mar-t, var(--pv-mar-y, 0)) var(--pv-mar-r, var(--pv-mar-x, 0)) var(--pv-mar-b, var(--pv-mar-y, 0)) var(--pv-mar-l, var(--pv-mar-x, 0));
  padding: var(--pv-pad-t, var(--pv-pad-y, 20px)) var(--pv-pad-r, var(--pv-pad-x, 16px)) var(--pv-pad-b, var(--pv-pad-y, 20px)) var(--pv-pad-l, var(--pv-pad-x, 16px));
  min-height: var(--pv-height, auto);
  /* 未单独配置背景时沿用页面背景，避免侧边栏透出底下的空白。 */
  background: var(--pv-bg, var(--pv-page-bg, var(--site-bg, #ffffff)));
  color: var(--pv-ink, inherit);
  border-right: 1px solid var(--pv-border, #eef1f6);
  border-radius: var(--pv-radius, 0);
}

.pv-sidebar__head {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 0 0 6px 12px;
}

.pv-sidebar__title {
  display: flex;
  align-items: center;
  min-width: 0;
  /* 给右侧收起按钮留出位置，避免标题文字被按钮压住。 */
  padding-right: 34px;
}

.pv-sidebar__title-content {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  /* 与右侧 28px 的收起按钮同高，保证图标/文字与按钮垂直对齐。 */
  min-height: 28px;
  font-size: 13px;
  color: var(--pv-muted, #94a3b8);
}

.pv-sidebar__title-content .el-icon {
  display: inline-flex;
  align-items: center;
  font-size: 16px;
}

.pv-sidebar__title-img {
  flex: none;
  width: 20px;
  height: 20px;
  border-radius: 5px;
  object-fit: cover;
}

.pv-sidebar__toggle {
  position: absolute;
  top: 0;
  right: 0;
  display: grid;
  place-items: center;
  flex: none;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--pv-muted, #94a3b8);
  cursor: pointer;
}

.pv-sidebar__toggle:hover {
  background: var(--pv-surface-soft, #f1f5f9);
  color: var(--pv-accent, #2f6bff);
}

/* 收起后只保留图标；左右内边距收紧，菜单项按侧边栏宽度铺满。 */
.pv-sidebar.is-collapsed {
  padding-left: 8px;
  padding-right: 8px;
}

.pv-sidebar.is-collapsed .pv-sidebar__head {
  justify-content: center;
  padding: 0 0 8px;
}

.pv-sidebar.is-collapsed .pv-sidebar__toggle {
  position: static;
}

.pv-sidebar.is-collapsed .pv-sidebar__item {
  justify-content: center;
  width: 100%;
  padding: 10px 0;
}

.pv-sidebar.is-collapsed .pv-sidebar__label {
  display: none;
}

.pv-sidebar.is-collapsed .pv-sidebar__foot {
  width: 100%;
}

.pv-sidebar.is-collapsed .pv-sidebar__foot .pv-action {
  justify-content: center;
  width: 100%;
  padding: 10px 0;
}

.pv-sidebar.is-collapsed .pv-sidebar__foot .pv-action span {
  display: none;
}

.pv-sidebar__menu {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.pv-sidebar__foot {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: auto;
  padding-top: 12px;
}

.pv-sidebar__foot .pv-action {
  justify-content: flex-start;
}

.pv-sidebar__item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border-radius: 10px;
  color: var(--pv-muted, #475569);
  font-size: 14px;
  cursor: pointer;
}

.pv-sidebar__item:hover {
  background: color-mix(in srgb, var(--pv-accent, #2f6bff) 12%, transparent);
  color: var(--pv-accent, #2f6bff);
}

.pv-sidebar__item.is-active {
  background: color-mix(in srgb, var(--pv-accent, #2f6bff) 18%, transparent);
  color: var(--pv-accent, #2f6bff);
  font-weight: 600;
}

.pv-sidebar__item .el-icon {
  font-size: 16px;
}

.pv-sidebar.is-icon {
  align-items: center;
}

.pv-sidebar.is-icon .pv-sidebar__head {
  justify-content: center;
  padding: 0 0 8px;
}

.pv-sidebar.is-icon .pv-sidebar__toggle {
  position: static;
}

.pv-sidebar.is-icon .pv-sidebar__item {
  justify-content: center;
  width: 40px;
  padding: 10px 0;
}

/* 页脚 */
.pv-footer {
  display: flex;
  flex-wrap: wrap;
  gap: 32px;
  margin: var(--pv-mar-t, var(--pv-mar-y, 0)) var(--pv-mar-r, var(--pv-mar-x, 0)) var(--pv-mar-b, var(--pv-mar-y, 0)) var(--pv-mar-l, var(--pv-mar-x, 0));
  padding: var(--pv-pad-t, var(--pv-pad-y, 32px)) var(--pv-pad-r, var(--pv-pad-x, 32px)) var(--pv-pad-b, var(--pv-pad-y, 32px)) var(--pv-pad-l, var(--pv-pad-x, 32px));
  /* 页脚默认深色底，未单独设置背景时使用黑色。 */
  background: var(--pv-bg, #000000);
  color: var(--pv-ink, #e2e8f0);
  /* 黑底上的次要文字由页脚文字色派生，避免继承页面配色后深灰看不清。 */
  --pv-footer-muted: color-mix(in srgb, var(--pv-ink, #e2e8f0) 72%, transparent);
}

.pv-footer__brand {
  flex: 1;
  min-width: 180px;
}

.pv-footer__brand strong {
  display: block;
  margin-bottom: 8px;
  font-size: var(--pv-title-size, 16px);
  color: var(--pv-ink, #ffffff);
}

.pv-footer__brand p {
  margin: 0;
  font-size: var(--pv-text-size, 12px);
  color: var(--pv-footer-muted, #94a3b8);
}

.pv-footer__links {
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: var(--pv-text-size, 12px);
  color: var(--pv-footer-muted, #94a3b8);
}

.pv-footer__meta {
  text-align: right;
  font-size: var(--pv-text-size, 12px);
  color: var(--pv-footer-muted, #94a3b8);
}

.pv-footer__meta p {
  margin: 0 0 6px;
}

/* 装修中设置的列表/按钮间距：仅在配置后覆盖，未配置沿用各物料默认间距。 */
.pv--gap :is(
  .pv-apps-grid,
  .pv-apps-tiles,
  .pv-apps-rows,
  .pv-apps-groups,
  .pv-apps-group,
  .pv-grid,
  .pv-tabs,
  .pv-gallery,
  .pv-stats,
  .pv-brand,
  .pv-faq,
  .pv-entries,
  .pv-assets,
  .pv-tabbar,
  .pv-ai__modes
) {
  gap: var(--pv-gap);
}

.pv--gap .pv-masonry {
  column-gap: var(--pv-gap);
}

</style>
