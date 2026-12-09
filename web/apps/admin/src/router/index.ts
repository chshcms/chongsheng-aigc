import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { setTenantExpiredHandler, siteApi } from '@cs/api-sdk'
import { getTenantCode, getToken, portalName } from '@cs/shared'
import TenantLayout from '@/layouts/TenantLayout.vue'
import { adminPluginMenus, loadAdminPlugins, registerAdminPluginRoutes } from '@/plugins'
import { useMenuStore } from '@/stores/menu'
import { useUserStore } from '@/stores/user'

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'Login',
    component: () => import('@/views/login/index.vue'),
    meta: { title: '登录', public: true },
  },
  {
    path: '/',
    name: 'Layout',
    component: TenantLayout,
    redirect: '/dashboard',
    children: [
      {
        path: '/decoration/editor/:id',
        name: 'TenantPageEditor',
        component: () => import('@/views/decoration/editor.vue'),
        meta: { title: '页面装修' },
      },
      {
        path: '/apps/manage/:code',
        name: 'TenantAppManage',
        component: () => import('@/views/app/manage.vue'),
        meta: { title: '应用管理' },
      },
    ],
  },
  {
    path: '/expired',
    name: 'TenantExpired',
    component: () => import('@/views/expired/index.vue'),
    meta: { title: '租户已过期', public: true },
  },
  {
    path: '/403',
    name: 'Forbidden',
    component: () => import('@/views/error/403.vue'),
    meta: { title: '无权限' },
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'NotFound',
    component: () => import('@/views/error/404.vue'),
    meta: { title: '页面不存在' },
  },
]

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes,
  scrollBehavior: () => ({ top: 0 }),
})

// 在导航完成后设置标题：动态路由尚未注册时的临时 404 匹配不会覆盖页面标题。
router.afterEach((to) => {
  const title = to.meta.title as string | undefined
  document.title = title ? `${title} · ${portalName}` : portalName
})

// 到期状态缓存 60 秒，避免每次导航都请求，同时保证登录态下过期后能自动切到过期页。
let expireCheckedAt = 0
let cachedExpireState = ''

async function tenantExpired(): Promise<boolean> {
  if (Date.now() - expireCheckedAt < 60_000) {
    return cachedExpireState === 'expired'
  }
  expireCheckedAt = Date.now()
  try {
    const support = await siteApi.publicSupport(getTenantCode())
    cachedExpireState = support.expireState
  } catch {
    // 站点识别失败时按正常流程继续。
    cachedExpireState = ''
  }
  return cachedExpireState === 'expired'
}

// 已登录状态下任意接口返回「租户已过期」时，直接切到过期页。
setTenantExpiredHandler(() => {
  if (router.currentRoute.value.path !== '/expired') {
    void router.replace('/expired')
  }
})

router.beforeEach(async (to) => {
  const token = getToken()
  if (to.meta.public) {
    if (token && to.name === 'Login') {
      return { path: '/dashboard' }
    }
    return true
  }

  if (!token) {
    return { path: '/login', query: { redirect: to.fullPath } }
  }

  // 租户过期后后台接口会被统一拦截，登录态下也需要跳转过期页。
  if (await tenantExpired()) {
    return { path: '/expired', replace: true }
  }

  const userStore = useUserStore()
  const menuStore = useMenuStore()
  let needReload = false
  if (!userStore.loaded || !menuStore.loaded) {
    try {
      if (!userStore.loaded) {
        await userStore.fetchProfile()
      }
      if (!menuStore.loaded) {
        await menuStore.load(router)
      }
      needReload = true
    } catch {
      userStore.reset()
      menuStore.reset(router)
      return { path: '/login', query: { redirect: to.fullPath } }
    }
  }

  // 登录态已建立（token 与用户信息就绪）后再装载插件、注册插件路由。
  // loadAdminPlugins 内部有 started 标记，registerAdminPluginRoutes 会跳过已注册路由；
  // 需在重定向之前完成注册，保证首次直接访问插件路径时也能命中动态注册的路由。
  await loadAdminPlugins()
  registerAdminPluginRoutes(router)
  menuStore.setPluginMenus(adminPluginMenus())

  if (needReload) {
    return { path: to.fullPath, replace: true }
  }
  return true
})

export default router
