import type { Router } from 'vue-router'
import { ref } from 'vue'
import { appApi, type AppView } from '@cs/api-sdk'
import { getToken } from '@cs/shared'
import { setAssetDetail } from '@cs/ui'
import { registerMaterials, type MaterialDefinition } from '@cs/page-schema'
import {
  loadPluginModule,
  parsePluginManifest,
  pluginHost,
  type MaterialRenderPayload,
  type PluginContext,
  type PluginModule,
} from '@cs/plugin-contract'
import router from './router'
import { siteState } from './site'

// 站点插件装载：拉取已启用应用，注册清单/物料/插槽与前端模块。

interface LoadedPlugin {
  module: PluginModule
  context: PluginContext
}

const loaded = new Map<string, LoadedPlugin>()
let manifestsReady: Promise<void> | null = null
let modulesStarted = false
let appsCache: Promise<AppView[]> | null = null
// pluginEpoch 在插件前端模块加载完成后自增，驱动插槽等依赖方重新渲染。
const pluginEpoch = ref(0)

/** 已启用应用列表：进程内缓存，站点插件装载与插件页面共用同一份数据。
 * 传入 force 时丢弃缓存重新请求，供应用列表页在每次进入时获取最新应用。
 */
export function sitePluginApps(force = false): Promise<AppView[]> {
  if (force) appsCache = null
  if (!appsCache) {
    appsCache = appApi.publicEnabled().catch((err) => {
      appsCache = null
      throw err
    })
  }
  return appsCache
}

/** 构造插件挂载上下文，保持插槽与独立页面使用同一结构。 */
export function contextOf(
  code: string,
  version: string,
  settings: Record<string, unknown>,
  baseUrl?: string,
): PluginContext {
  return {
    app: { code, version, settings, baseUrl },
    portal: 'site',
    // 站点令牌直接下发，避免插件在同源存在其他后台令牌时误判终端。
    token: getToken(),
    tenant: {
      id: siteState.profile?.id || '',
      code: siteState.profile?.code || 'demo',
      name: siteState.profile?.name || '',
    },
    // 插件查看大图 / 任务详情统一进入站点资产详情页，不在插件内直接打开原文件。
    openAssetDetail(asset) {
      setAssetDetail(
        {
          id: asset.id || asset.taskId || '',
          kind: asset.kind || 'image',
          fileId: '',
          url: asset.url,
          thumbUrl: asset.cover || asset.url,
          width: 0,
          height: 0,
          durationMs: 0,
          sizeBytes: 0,
          mime: asset.mime || '',
          source: 'plugin',
          taskId: asset.taskId || '',
          moderationStatus: '',
          public: false,
          meta: {
            title: asset.title || '',
            prompt: asset.prompt || '',
          },
          createdAt: asset.createdAt || '',
        },
        asset.mine !== false,
      )
      // 详情页只带资产 ID，标题 / 尺寸 / 是否本人等由详情接口返回；
      // 插件没给 ID 时退回完整参数，保证链接仍能打开。
      const assetID = asset.id || asset.taskId || ''
      void router.push({
        path: '/asset-detail',
        query: assetID
          ? { id: assetID }
          : {
              kind: asset.kind || 'image',
              url: asset.url || '',
              cover: asset.cover || asset.url || '',
              mime: asset.mime || '',
              title: asset.title || '',
              createdAt: asset.createdAt || '',
              mine: asset.mine === false ? '0' : '1',
            },
      })
    },
  }
}

/**
 * 只加载应用清单：注册插件元数据、物料与菜单，不发请求加载前端模块。
 * 站点启动时先等它完成并注册路由，避免刷新插件页面时先渲染出 404。
 */
export async function loadSiteManifests(): Promise<void> {
  if (manifestsReady) return manifestsReady
  manifestsReady = (async () => {
    let apps: AppView[]
    try {
      apps = await sitePluginApps()
    } catch (err) {
      manifestsReady = null
      throw err
    }
    for (const item of apps) {
      const { manifest } = parsePluginManifest(item.manifest || {})
      pluginHost.registerModule(item.code, manifest)
      if (!manifest.materials?.length) continue
      const materials: MaterialDefinition[] = manifest.materials.map((m) => ({
        type: m.type,
        label: m.label,
        group: m.group || '插件',
        scope: 'app',
        terminal: m.terminal,
        defaults: () => ({ ...(m.defaults || {}) }),
      }))
      registerMaterials(materials, 'plugin', item.code)
    }
  })()
  return manifestsReady
}

/** 后台加载各插件前端模块；不阻塞首屏，加载完成后插槽会自动出现。 */
export async function loadSitePlugins(): Promise<void> {
  await loadSiteManifests().catch(() => undefined)
  if (modulesStarted) return
  modulesStarted = true
  let apps: AppView[]
  try {
    apps = await sitePluginApps()
  } catch {
    return
  }
  // 并行加载，避免某个插件入口不可用时拖慢其他插件。
  await Promise.allSettled(apps.map(async (item) => {
    const { manifest } = parsePluginManifest(item.manifest || {})
    if (!manifest.entry) return
    const settings = (item.install?.settings || {}) as Record<string, unknown>
    try {
      const entryUrl = new URL(manifest.entry, window.location.origin).href
      const result = await loadPluginModule(entryUrl, contextOf(item.code, item.version, settings, manifest.baseUrl))
      loaded.set(item.code, {
        module: result.module,
        context: contextOf(item.code, item.version, settings, manifest.baseUrl),
      })
      pluginHost.registerModule(item.code, manifest, result.module)
      pluginEpoch.value += 1
    } catch (err) {
      console.warn(`[plugin] 加载 ${item.code} 失败`, err)
    }
  }))
}

/** 该插槽下已加载前端模块的插件编码。 */
export function slotPlugins(name: string): string[] {
  // 读取版本号建立响应式依赖：模块后台加载完成后插槽会自动渲染。
  void pluginEpoch.value
  return pluginHost.slots(name).filter((code) => loaded.has(code))
}

/** 将插件前端模块挂载到插槽容器，返回清理函数。 */
export async function mountSlotPlugin(code: string, el: HTMLElement): Promise<(() => void) | undefined> {
  const record = loaded.get(code)
  if (!record?.module.mount) return undefined
  const result = await record.module.mount(el, record.context)
  return typeof result === 'function' ? result : undefined
}

/**
 * 渲染应用自定义装修物料：按应用编码懒加载前端模块并调用 renderMaterial。
 * 返回清理函数；应用不存在或未实现该能力时返回 null，由宿主降级为占位。
 */
export async function renderPluginMaterial(
  appCode: string,
  el: HTMLElement,
  payload: MaterialRenderPayload,
): Promise<(() => void) | null> {
  if (!appCode) return null
  let record = loaded.get(appCode)
  if (!record) {
    try {
      const apps = await sitePluginApps()
      const app = apps.find((item) => item.code === appCode)
      if (!app) return null
      const { manifest } = parsePluginManifest(app.manifest || {})
      // 兼容只配置了 entryPath 且指向脚本文件的历史应用。
      const entry = manifest.entry || (/\.m?js(\?|$)/.test(app.entryPath || '') ? app.entryPath : '')
      if (!entry) return null
      const settings = (app.install?.settings || {}) as Record<string, unknown>
      const entryUrl = new URL(entry, window.location.origin).href
      const result = await loadPluginModule(entryUrl, contextOf(app.code, app.version, settings, manifest.baseUrl))
      record = {
        module: result.module,
        context: contextOf(app.code, app.version, settings, manifest.baseUrl),
      }
      loaded.set(appCode, record)
      pluginHost.registerModule(appCode, manifest, result.module)
      pluginEpoch.value += 1
    } catch {
      return null
    }
  }
  const render = record.module.renderMaterial
  if (!render) return null
  try {
    const result = await render(el, record.context, payload)
    return typeof result === 'function' ? result : () => {}
  } catch {
    return null
  }
}

/**
 * 按插件清单声明的菜单注册路由，统一跳转到应用入口 /app/<code>。
 * 仅注册菜单中的精确路径（不做兜底匹配），与站点已有路由冲突时跳过。
 */
export function registerPluginRoutes(router: Router): void {
  const seen = new Set<string>()
  for (const menu of pluginHost.menus()) {
    // 标记为租户后台管理页的菜单不注册站点路由。
    if (menu.admin) continue
    const path = menu.path.startsWith('/') ? menu.path : `/${menu.path}`
    const name = `plugin-${menu.code}-${menu.key}`
    if (seen.has(path) || router.hasRoute(name)) continue
    // 同一路径已被站点原生路由占用时跳过，避免覆盖内置页面。
    if (router.resolve(path).matched.length) continue
    router.addRoute({
      path,
      name,
      redirect: `/app/${menu.code}`,
    })
    seen.add(path)
  }
}
