<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch, type CSSProperties } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { clientAuthApi, decorationApi, type DecoBlock } from '@cs/api-sdk'
import { propNumber, COLOR_SCHEMES } from '@cs/page-schema'
import { DecoBlockView } from '@cs/ui'
import { clearAuth, getToken } from '@cs/shared'
import { ElMessage } from 'element-plus'
import { siteTerminal } from '../utils/terminal'
import { GLOBAL_PAGE_KEY, LAYOUT_BLOCK_TYPES, applySiteScheme, cycleSiteScheme, openAuth, siteState } from '../utils/site'
import { locale, setLocale, t, toggleLocale, transText } from '../utils/i18n'
import { localizeBlocks } from '../utils/content-i18n'

// 应用级全局外壳：在 App.vue 中包裹所有路由，统一渲染布局类组件
// （顶部导航 侧边标 页脚/悬浮按钮）：勾选「应用到所有页面」的全局配置优先，
// 保证各页面导航 侧栏/页脚一致；未配置时才使用页面自带的布局组件。
// 布局组件在应用级只挂载一次，切换页面只是替换数据，不会重新渲染或闪动。
const route = useRoute()
const router = useRouter()
const blocks = ref<DecoBlock[]>([])

const layout = computed<DecoBlock[]>(() => {
  // 装修页首屏数据返回前先不渲染，避免先显示页面自带布局再换成全局配置。
  if (siteState.decoPending && !siteState.pageBlocks.length) return []
  const picked: DecoBlock[] = []
  for (const type of LAYOUT_BLOCK_TYPES) {
    const shared = blocks.value.find((block) => block.type === type)
    const own = siteState.pageBlocks.find((block) => block.type === type)
    const block = shared || own
    if (block) picked.push(block)
  }
  // 全局组件的文案同样跟随语言：英文模式下按需运行时翻译并缓存。
  return localizeBlocks(picked)
})
const navbars = computed(() => layout.value.filter((block) => block.type === 'navbar'))
const sidebars = computed(() => layout.value.filter((block) => block.type === 'sidebar'))
const footers = computed(() => layout.value.filter((block) => block.type === 'footer'))
const floats = computed(() => layout.value.filter((block) => block.type === 'float'))

// 与装修页一致：侧边栏浏览态为 fixed 定位，内容整体右移让出宽度。
const sidebarCollapsed = ref(false)
// 小屏， 1280px）自动收起侧边栏，恢复宽屏后自动展开；同一宽度区间内仍可手动切换。
const SIDEBAR_AUTO_COLLAPSE_QUERY = '(max-width: 1279px)'
let sidebarMql: MediaQueryList | null = null
let sidebarMqlHandler: ((event: MediaQueryListEvent) => void) | null = null
// 手机等窄屏：侧边栏即使收起到 64px 也会挤占内容宽度，直接隐藏让内容铺满屏宽。
const NARROW_QUERY = '(max-width: 767px)'
const narrow = ref(false)
let narrowMql: MediaQueryList | null = null
let narrowMqlHandler: ((event: MediaQueryListEvent) => void) | null = null

// 小屏隐藏了侧边栏，用浮动菜单按钮 + 抽屉补回导航入口。
const drawerOpen = ref(false)

function openDrawer() {
  drawerOpen.value = true
}

function closeDrawer() {
  drawerOpen.value = false
}

function onDrawerNavigate(link: string, mode?: 'page' | 'modal') {
  drawerOpen.value = false
  go(link, mode)
}

// 回到宽屏后抽屉失去意义，直接关闭避免残留遮罩。
watch(narrow, (value) => {
  if (!value) drawerOpen.value = false
})

onMounted(() => {
  if (typeof window === 'undefined' || !window.matchMedia) return
  sidebarMql = window.matchMedia(SIDEBAR_AUTO_COLLAPSE_QUERY)
  sidebarCollapsed.value = sidebarMql.matches
  sidebarMqlHandler = (event) => {
    sidebarCollapsed.value = event.matches
  }
  sidebarMql.addEventListener('change', sidebarMqlHandler)

  narrowMql = window.matchMedia(NARROW_QUERY)
  narrow.value = narrowMql.matches
  narrowMqlHandler = (event) => {
    narrow.value = event.matches
  }
  narrowMql.addEventListener('change', narrowMqlHandler)
})

onUnmounted(() => {
  if (sidebarMql && sidebarMqlHandler) {
    sidebarMql.removeEventListener('change', sidebarMqlHandler)
  }
  sidebarMql = null
  sidebarMqlHandler = null
  if (narrowMql && narrowMqlHandler) {
    narrowMql.removeEventListener('change', narrowMqlHandler)
  }
  narrowMql = null
  narrowMqlHandler = null
})
const sidebarOffset = computed(() => {
  const block = sidebars.value[0]
  if (!block || narrow.value) return 0
  const width = sidebarCollapsed.value
    ? propNumber(block, 'collapsedWidth', 64)
    : propNumber(block, 'width', 200)
  return Math.max(width, 40)
})
const shellStyle = computed<CSSProperties>(() => {
  const style: Record<string, string> = {}
  if (sidebarOffset.value) style.paddingLeft = `${sidebarOffset.value}px`
  // 全局导航/侧栏/页脚在装修页之外渲染，不在 .deco-page 作用域内，
  // 需要把当前页面配色主色透传进来，主按钮、选中项才能跟随页面配色。
  if (siteState.pageAccent) style['--pv-accent'] = 'var(--site-brand)'
  return style as CSSProperties
})

// 登录 / 注册链接：按装修里配置的打开方式弹窗或跳转页面。
function authModeOf(target: string): 'login' | 'register' | null {
  if (target === 'event:register' || target === '/register' || target.startsWith('/register?')) return 'register'
  if (target === 'event:login' || target === '/login' || target.startsWith('/login?')) return 'login'
  return null
}

// 与装修页一致的跳转规则：外链新开、路由别名转换、模块应用先登录。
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
  if (/^https?:\/\//.test(target)) {
    window.open(target, '_blank', 'noopener')
    return
  }
  if (target.endsWith('.mjs')) {
    router.push(`/login?redirect=${encodeURIComponent(route.fullPath)}`)
    return
  }
  const aliases: Record<string, string> = { '/ai': '/chat', '/works': '/p/works', '/account': '/me' }
  router.push(aliases[target] || target)
}

// 导航语言下拉：字符串来自物料，限制为中英两种。
function handleLocaleCommand(value: string) {
  setLocale(value === 'en' ? 'en' : 'zh')
}

// 全局导航右侧用户菜单退出登录。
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

// 原生顶栏是否需要让位给全局导航。
function syncFlags() {
  siteState.globalNavbar = navbars.value.length > 0
}

watch(layout, syncFlags)

async function load() {
  try {
    const page = await decorationApi.publicPage(GLOBAL_PAGE_KEY, siteTerminal.value)
    blocks.value = page.blocks || []
  } catch {
    // PC 与移动端各自独立：PC 未装修时直接不渲染全局组件，不回退移动端配置。
    blocks.value = []
  }
  syncFlags()
  siteState.globalPending = false
}

onMounted(() => {
  void load()
})

// PC / 移动端各自维护一份全局组件页，切换终端后重新读取。
watch(siteTerminal, () => {
  blocks.value = []
  void load()
})
</script>

<template>
  <div class="g-shell" :style="shellStyle">
    <DecoBlockView
      v-for="block in navbars"
      :key="block.type"
      :block="block"
      :current-path="route.path"
      :user="siteState.user"
      :logout-label="t('nav.logout')"
      :invite-label="t('nav.invite')"
      :balance-label="t('me.balance')"
      :expire-label="t('nav.expire')"
      :no-member-label="t('settings.normalUser')"
      :recharge-label="t('nav.recharge')"
      :profile-label="t('nav.profileSettings')"
      :assets-label="t('me.assets')"
      :ledger-label="t('ledger.title')"
      :scheme="siteState.scheme"
      :schemes="COLOR_SCHEMES"
      :locale="locale"
      :localize="transText"
      @navigate="go"
      @logout="handleLogout"
      @switch-scheme="applySiteScheme"
      @switch-locale="handleLocaleCommand"
    />
    <div class="g-shell__body">
      <DecoBlockView
        v-for="block in narrow ? [] : sidebars"
        :key="block.type"
        :block="block"
        :current-path="route.path"
        :locale="locale"
        :localize="transText"
        :collapsed="sidebarCollapsed"
        @navigate="go"
        @update:collapsed="sidebarCollapsed = $event"
      />
      <div class="g-shell__main">
        <slot />
      </div>
    </div>
    <DecoBlockView
      v-for="block in footers"
      :key="block.type"
      class="g-shell__footer"
      :block="block"
      :current-path="route.path"
      :locale="locale"
      :localize="transText"
      @navigate="go"
    />
    <DecoBlockView
      v-for="block in floats"
      :key="block.type"
      :block="block"
      :current-path="route.path"
      :locale="locale"
      :localize="transText"
      @navigate="go"
    />

    <!-- 小屏导航入口：浮动菜单按钮 + 左侧抽屉侧边栏 -->
    <template v-if="narrow && sidebars.length">
      <button class="g-shell__fab" type="button" :aria-label="locale === 'en' ? 'Menu' : '菜单'" @click="openDrawer">
        <span class="g-shell__fab-line" />
        <span class="g-shell__fab-line" />
        <span class="g-shell__fab-line" />
      </button>
      <div v-if="drawerOpen" class="g-shell__mask" @click="closeDrawer" />
      <aside class="g-shell__drawer" :class="{ 'is-open': drawerOpen }">
        <DecoBlockView
          v-for="block in sidebars"
          :key="block.type"
          :block="block"
          :current-path="route.path"
          :locale="locale"
          :localize="transText"
          :collapsed="false"
          @navigate="onDrawerNavigate"
        />
      </aside>
    </template>
  </div>
</template>

<style scoped>
.g-shell {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
}

.g-shell__body {
  display: flex;
  flex: 1;
  align-items: stretch;
  min-height: 0;
}

.g-shell__main {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-width: 0;
}

/* 页脚通栏：物料根节点自带左右 auto 外边距，作为 flex 项会收缩成内容宽度。
   宽度撑满同时保留 auto 外边距，保证设置了最大宽度后水平居中。 */
.g-shell__footer {
  width: 100%;
  margin-left: auto;
  margin-right: auto;
}

/* 小屏浮动菜单按钮：放在右下角，避免压住导航栏 logo 与搜索 */
.g-shell__fab {
  position: fixed;
  right: 18px;
  bottom: 22px;
  z-index: 70;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 4px;
  width: 48px;
  height: 48px;
  padding: 0 13px;
  border: 1px solid var(--site-line, rgba(120, 130, 150, 0.28));
  border-radius: 50%;
  background: var(--site-bg, #fff);
  box-shadow: 0 8px 24px rgba(15, 23, 42, 0.18);
  cursor: pointer;
}

.g-shell__fab-line {
  display: block;
  width: 18px;
  height: 2px;
  border-radius: 1px;
  background: var(--site-ink, #1f2430);
}

.g-shell__mask {
  position: fixed;
  inset: 0;
  z-index: 80;
  background: rgba(15, 23, 42, 0.45);
}

/* 抽屉内的侧边栏改由容器定位，宽度取配置宽度 */
.g-shell__drawer {
  position: fixed;
  top: 0;
  bottom: 0;
  left: 0;
  z-index: 81;
  display: flex;
  max-width: 82vw;
  overflow-y: auto;
  background: var(--site-bg, #fff);
  box-shadow: 0 12px 40px rgba(15, 23, 42, 0.24);
  transform: translateX(-100%);
  visibility: hidden;
  transition: transform 0.22s ease, visibility 0.22s ease;
}

.g-shell__drawer.is-open {
  transform: translateX(0);
  visibility: visible;
}

.g-shell__drawer :deep(.pv--sidebar-fixed) {
  position: relative;
  top: auto;
  bottom: auto;
  left: auto;
  z-index: auto;
  height: 100%;
}
</style>
