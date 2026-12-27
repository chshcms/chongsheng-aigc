import type { RouteRecordRaw, Router } from 'vue-router'
import { appApi, type AppView } from '@cs/api-sdk'
import { getTenantCode } from '@cs/shared'
import {
  loadPluginModule,
  parsePluginManifest,
  pluginHost,
  type PluginContext,
  type PluginMenu,
  type PluginModule,
} from '@cs/plugin-contract'
import { useUserStore } from '@/stores/user'

// 租户后台插件宿主：先注册应用清单与菜单，前端模块按需加载，避免阻塞后台首屏。

interface LoadedAdminPlugin {
  module: PluginModule
  context: PluginContext
}

const loaded = new Map<string, LoadedAdminPlugin>()
const appsByCode = new Map<string, AppView>()
const modulePromises = new Map<string, Promise<void>>()
const registeredRouteNames = new Set<string>()
let manifestsReady: Promise<void> | null = null

function contextOf(app: AppView): PluginContext {
  // 租户信息优先取登录态中的实时数据，未加载时回退到本地缓存的租户编码。
  const tenant = useUserStore().tenant
  return {
    app: {
      code: app.code,
      version: app.install?.version || app.version,
      settings: (app.install?.settings || {}) as Record<string, unknown>,
      baseUrl: (app.manifest?.baseUrl as string | undefined) || undefined,
    },
    portal: 'tenant',
    tenant: {
      id: tenant?.id || '',
      code: tenant?.code || getTenantCode(),
      name: tenant?.name || '',
    },
  }
}

/** 确保某个插件的前端模块已加载；未声明 entry 时直接返回。 */
export function ensureAdminPluginModule(code: string): Promise<void> {
  if (loaded.has(code)) return Promise.resolve()
  const existing = modulePromises.get(code)
  if (existing) return existing
  const promise = (async () => {
    const app = appsByCode.get(code)
    if (!app) return
    const { manifest } = parsePluginManifest(app.manifest || {})
    if (!manifest.entry) return
    const entryUrl = new URL(manifest.entry, window.location.origin)
    // 开发态追加时间戳，避免浏览器缓存插件旧构建导致后台管理页改动刷新后不生效。
    if (import.meta.env.DEV) entryUrl.searchParams.set('v', String(Date.now()))
    const ctx = contextOf(app)
    const result = await loadPluginModule(entryUrl.href, ctx)
    loaded.set(code, { module: result.module, context: ctx })
    pluginHost.registerModule(code, manifest, result.module)
  })().catch((err) => {
    // 失败后移除缓存，允许后续进入页面时重试。
    modulePromises.delete(code)
    throw err
  })
  modulePromises.set(code, promise)
  return promise
}

/**
 * 拉取租户已安装应用并注册菜单/路由元数据；前端模块在后台并行加载。
 * 只拉一份清单，失败后允许下次导航重试。
 */
export async function loadAdminPlugins(): Promise<void> {
  if (manifestsReady) return manifestsReady
  manifestsReady = (async () => {
    let apps: AppView[]
    try {
      apps = await appApi.installed()
    } catch (err) {
      manifestsReady = null
      console.warn('[plugin] 获取已安装应用失败', err)
      return
    }
    for (const app of apps) {
      appsByCode.set(app.code, app)
      const { manifest } = parsePluginManifest(app.manifest || {})
      pluginHost.registerModule(app.code, manifest)
      if (!manifest.entry) continue
      void ensureAdminPluginModule(app.code).catch((err) => {
        console.warn(`[plugin] 加载 ${app.code} 失败`, err)
      })
    }
  })()
  return manifestsReady
}

/** 插件提供的后台菜单，按注册顺序排列；管理页菜单走应用卡片入口，不在侧边栏展开。 */
export function adminPluginMenus(): PluginMenu[] {
  return pluginHost.menus().filter((menu) => !menu.admin)
}

/** 应用清单里声明的租户后台管理菜单（应用卡片「管理」入口使用）。 */
export function appAdminMenus(app: AppView): PluginMenu[] {
  const { manifest } = parsePluginManifest(app.manifest || {})
  return (manifest.menus || [])
    .filter((menu) => menu.admin)
    .map((menu) => ({ code: app.code, ...menu }))
}

/** 判断插件是否已加载可挂载的前端模块。 */
export function hasAdminPluginModule(code: string): boolean {
  const record = loaded.get(code)
  return typeof record?.module.mount === 'function'
}

/** 将插件前端模块挂载到容器，返回清理函数；未提供模块时返回 undefined。 */
export async function mountAdminPlugin(
  code: string,
  el: HTMLElement,
  view?: string,
): Promise<(() => void) | undefined> {
  await ensureAdminPluginModule(code)
  const record = loaded.get(code)
  if (!record?.module.mount) return undefined
  // 按菜单 key 注入 view，插件据此渲染对应的后台管理页面。
  const ctx = view ? { ...record.context, view } : record.context
  const result = await record.module.mount(el, ctx)
  return typeof result === 'function' ? result : undefined
}

/** 为插件菜单注册后台路由，挂在租户布局下；重复注册同一路由名会被跳过。 */
export function registerAdminPluginRoutes(router: Router): void {
  for (const menu of adminPluginMenus()) {
    const name = `plugin-${menu.code}-${menu.key}`
    if (registeredRouteNames.has(name) || router.hasRoute(name)) continue
    const route: RouteRecordRaw = {
      path: menu.path,
      name,
      component: () => import('@/views/plugin/index.vue'),
      meta: {
        title: menu.title,
        pluginCode: menu.code,
        perm: menu.permission,
      },
    }
    router.addRoute('Layout', route)
    registeredRouteNames.add(name)
  }
}
