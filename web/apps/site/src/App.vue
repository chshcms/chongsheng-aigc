<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import en from 'element-plus/es/locale/lang/en'
import { clearAuth, getToken } from '@cs/shared'
import { clientNoticeApi } from '@cs/api-sdk'
import { siteState, loadSiteScheme, loadSiteUser } from './utils/site'
import { locale, t } from './utils/i18n'
import { siteTerminal } from './utils/terminal'
import GlobalShell from './components/GlobalShell.vue'
import AuthDialog from './components/AuthDialog.vue'

const route = useRoute()
const router = useRouter()
// embed=1：后台装修预览内嵌应用真实界面，只渲染内容，不渲染站点顶栏与全局组件。
const embed = computed(() => String(route.query.embed || '') === '1')
// Element Plus 组件（分页、空状态等）跟随站点语言切换。
const elLocale = computed(() => (locale.value === 'en' ? en : zhCn))
const loggedIn = ref(Boolean(getToken()))
const unread = ref(0)
// 站点可配置是否在顶部导航展示消息未读数，默认展示。
const showUnread = computed(() => siteState.profile?.showUnreadBadge !== false)

// 支持装修的页面（首页与自定义页）：数据返回前只显示加载态，不渲染站点原生顶标 页脚。
// 首屏路由可能尚未解析（name 为空），因此同时按路径判断，避免深色顶栏先渲染再隐藏。
function isDecoratedRoute(name: unknown, path: string): boolean {
  return (
    name === 'home' ||
    name === 'page' ||
    name === 'apps' ||
    name === 'me' ||
    path === '/' ||
    path === '/apps' ||
    path === '/me' ||
    path === '/assets' ||
    path.startsWith('/p/')
  )
}

siteState.decoPending = isDecoratedRoute(route.name, route.path)

// 邀请链接直接落在首页（/?invite=CODE）：先保存邀请码，注册时随请求提交。
const INVITE_STORAGE_KEY = 'cs-invite-code'
function rememberInvite(code: unknown) {
  const value = String(code ?? '').trim()
  if (!value) return
  try {
    localStorage.setItem(INVITE_STORAGE_KEY, value.toUpperCase())
  } catch {
    // 隐私模式下写入失败时忽略，不影响正常浏览。
  }
}

rememberInvite(route.query.invite)
watch(() => route.query.invite, rememberInvite)

async function refreshUnread() {
  if (!loggedIn.value || !showUnread.value) {
    unread.value = 0
    return
  }
  try {
    const res = await clientNoticeApi.unread()
    unread.value = res.unreadCount
  } catch {
    unread.value = 0
  }
}

// 应用页（/app/*）取消站点 PC 最小宽度，让插件应用在手机上按屏宽自适应。
function syncAppRouteBody(path: string) {
  document.body.classList.toggle('is-app-route', path.startsWith('/app/'))
}
syncAppRouteBody(route.path)

watch(
  () => route.fullPath,
  () => {
    syncAppRouteBody(route.path)
    loggedIn.value = Boolean(getToken())
    // 登录状态可能在别的标签页变化，切路由时同步一次用户信息。
    void loadSiteUser()
    // 路由切换时先退出沉浸模式，由装修页面加载完成后重新决定。
    siteState.immersive = false
    const decorated = isDecoratedRoute(route.name, route.path)
    siteState.decoPending = decorated
    // 非装修页没有页面物料来接管布局组件，直接清空回退到全局配置，
    // 装修页保留到新页面数据返回后再替换，避免切换时导航 侧栏闪空。
    if (!decorated) siteState.pageBlocks = []
    refreshUnread()
  },
)

// 站点默认顶部导航固定入口，不随装修自定义页面增减。
const navs = computed(() => [
  { name: 'home', label: t('nav.home'), path: '/' },
  { name: 'apps', label: t('nav.apps'), path: '/apps' },
  { name: 'agents', label: t('nav.agents'), path: '/agents' },
  { name: 'works', label: t('nav.works'), path: '/p/works' },
  { name: 'assets', label: t('nav.assets'), path: '/assets' },
])

onMounted(() => {
  refreshUnread()
  void loadSiteUser()
  // 直接进入登录页等未装修页面时，也要先拿到装修配色（主色 背景/文字色）。
  void loadSiteScheme(siteTerminal.value)
})

watch(siteTerminal, (terminal) => {
  void loadSiteScheme(terminal)
})

function isActive(path: string): boolean {
  // 资产页是独立路由 /assets，同时兼容历史装修链接残留的 /p/assets。
  if (path === '/works' || path === '/p/works') return route.path === '/works' || route.path === '/p/works'
  if (path === '/assets') return route.path === '/assets' || route.path === '/p/assets'
  return route.path === path
}

function logout() {
  clearAuth()
  router.push('/login')
}

// 立即判断（不依赖 AppPage 加载顺序）
const isAppRoute = computed(() => route.path.startsWith('/app/'))
const appCodeFromRoute = computed(() =>
  isAppRoute.value ? String(route.params.code || '') : ''
)
// 是否内置应用仍需共享包判断，可随时调用：
import { builtinViewByKey } from './utils/appViews'
const isBuiltinByRoute = computed(() => Boolean(builtinViewByKey(appCodeFromRoute.value)))
</script>

<template>
  <el-config-provider :locale="elLocale">
    <div class="shell">
      <header v-if="!embed && !siteState.immersive && !siteState.decoPending && !siteState.globalPending && !siteState.globalNavbar" class="topbar">
        <div class="brand" @click="router.push('/')">
          <img v-if="siteState.profile?.logo" :src="siteState.profile.logo" alt="logo" />
          <span>{{ siteState.profile?.title || siteState.profile?.name || t('deco.defaultTitle') }}</span>
        </div>
        <nav>
          <router-link
            v-for="item in navs"
            :key="item.name"
            :to="item.path"
            :class="{ active: isActive(item.path) }"
          >
            {{ item.label }}
          </router-link>
        </nav>
        <div class="actions">
          <template v-if="loggedIn">
            <el-badge :value="unread" :hidden="!unread || !showUnread" :max="99" class="bell">
              <el-button text @click="router.push('/notices')">{{ t('nav.messages') }}</el-button>
            </el-badge>
            <el-button text @click="router.push('/me')">{{ t('nav.me') }}</el-button>
            <el-button text @click="logout">{{ t('nav.logout') }}</el-button>
          </template>
          <el-button v-else type="primary" @click="router.push('/login')">{{ t('nav.login') }}</el-button>
        </div>
      </header>

      <!-- 全局组件（应用到所有页面）统一在应用级渲染，覆盖登录页、创作页等全部路用 -->
      <!-- 内嵌预览模式：不加载全局导航/侧栏/页脚，只输出应用界面本身 -->
      <main v-if="embed" class="main embed">
        <router-view v-slot="{ Component }">
          <component :is="Component" class="page-root" />
        </router-view>
      </main>
      <GlobalShell v-else>
        <main
          class="main"
          :class="{
            immersive: siteState.immersive,
            decorated: siteState.pageBlocks.length > 0,
            'maxw1440px':
              !siteState.decoPending &&
              !siteState.pageBlocks.length &&
              !(isAppRoute && !isBuiltinByRoute),
          }"
          :style="siteState.pageBg ? { background: 'var(--site-bg)' } : undefined"
        >
          <router-view v-slot="{ Component }">
            <component :is="Component" class="page-root" />
          </router-view>
        </main>
      </GlobalShell>
      <!-- 登录 / 注册弹窗：装修里的登录按钮可配置为弹窗打开 -->
      <AuthDialog />
    </div>
  </el-config-provider>
</template>

<style scoped>
.shell {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
}

.topbar {
  height: 64px;
  display: flex;
  align-items: center;
  gap: 28px;
  padding: 0 32px;
  background: #0d1624;
  color: #fff;
  position: sticky;
  top: 0;
  z-index: 20;
}

.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  font-weight: 650;
  cursor: pointer;
  min-width: 180px;
}

.brand img {
  width: 30px;
  height: 30px;
  border-radius: 8px;
  object-fit: cover;
}

nav {
  display: flex;
  gap: 8px;
  flex: 1;
}

nav a {
  padding: 7px 14px;
  border-radius: 8px;
  color: #aebacb;
  font-size: 13.5px;
}

nav a.active,
nav a:hover {
  background: rgba(255, 255, 255, 0.08);
  color: #fff;
}

.actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

/* 窄屏（手机 / 缩窄窗口）：站点原生顶栏整体可收缩，导航链接横向滚动，
   避免品牌名与按钮把整页撑出横向滚动条。 */
@media (max-width: 720px) {
  .topbar {
    gap: 12px;
    padding: 0 12px;
  }

  .brand {
    flex: none;
    min-width: 0;
    max-width: 40%;
  }

  .brand span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  nav {
    flex: 1;
    min-width: 0;
    gap: 4px;
    overflow-x: auto;
    scrollbar-width: none;
  }

  nav::-webkit-scrollbar {
    display: none;
  }

  nav a {
    flex: none;
    padding: 6px 10px;
  }

  /* 右侧按钮放不下时内部横向滚动，不撑宽页面。 */
  .actions {
    flex: 0 1 auto;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }

  .actions::-webkit-scrollbar {
    display: none;
  }
}

.main {
  flex: 1;
  width: 100%;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
}

/* 非装修内容（登录、对话、创作等）限制版心宽度并居中。 */
.main.maxw1440px {
  max-width: 1440px;
  padding: 28px 24px 40px;
}

/* 路由页面根节点撑满剩余高度，装修页背景色才能铺满整屏（内容不足时底部不留白）。
   只设置高度不停 display 覆盖，避免影响登录页等页面自身的 grid/flex 布局。 */
.page-root {
  flex: 1 1 auto;
  min-height: 0;
}

/* 装修页面整页设计：取消站点容器约束，让装修内容全宽展示。
   decorated 覆盖没有导航/侧栏的装修页，避免加载后被版心宽度和内边距收窄。 */
.main.decorated,
.main.immersive,
.main.embed {
  max-width: none;
  padding: 0;
}
</style>
