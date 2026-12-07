import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { getToken, portalName } from '@cs/shared'
import PlatformLayout from '@/layouts/PlatformLayout.vue'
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
    component: PlatformLayout,
    redirect: '/dashboard',
    children: [
      {
        path: 'templates/editor/:id',
        name: 'TemplateEditor',
        component: () => import('@/views/template/editor.vue'),
        meta: { title: '模版装修' },
      },
    ],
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

  const userStore = useUserStore()
  const menuStore = useMenuStore()
  if (userStore.loaded && menuStore.loaded) {
    return true
  }

  try {
    if (!userStore.loaded) {
      await userStore.fetchProfile()
    }
    if (!menuStore.loaded) {
      await menuStore.load(router)
    }
    return { path: to.fullPath, replace: true }
  } catch {
    userStore.reset()
    menuStore.reset(router)
    return { path: '/login', query: { redirect: to.fullPath } }
  }
})

export default router
