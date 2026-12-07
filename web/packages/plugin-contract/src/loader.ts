import type { PluginContext, PluginModule } from './types'

// 插件模块加载：按 entryUrl 动态导入并缓存，统一管理清理函数。

export interface LoadedPluginModule {
  module: PluginModule
  dispose(): Promise<void>
}

const cache = new Map<string, Promise<LoadedPluginModule>>()

function cleanupOf(result: void | (() => void) | Promise<void | (() => void)>, set: (fn: () => void) => void) {
  if (typeof result === 'function') {
    set(result)
    return result
  }
  if (result && typeof (result as Promise<unknown>).then === 'function') {
    return (result as Promise<void | (() => void)>).then((value) => {
      if (typeof value === 'function') set(value)
      return value
    })
  }
  return result
}

async function loadFresh(entryUrl: string, ctx: PluginContext): Promise<LoadedPluginModule> {
  const exported = (await import(/* @vite-ignore */ entryUrl)) as Record<string, unknown>
  const raw = (exported?.default ?? exported) as PluginModule | undefined
  if (!raw || typeof raw !== 'object') {
    throw new Error(`插件模块无效：${entryUrl}`)
  }
  const mount = raw.mount
  const unmount = raw.unmount
  const renderMaterial = raw.renderMaterial
  if (mount !== undefined && typeof mount !== 'function') {
    throw new Error('插件 mount 必须是函数')
  }
  if (renderMaterial !== undefined && typeof renderMaterial !== 'function') {
    throw new Error('插件 renderMaterial 必须是函数')
  }
  if (typeof mount !== 'function' && typeof unmount !== 'function' && typeof renderMaterial !== 'function') {
    throw new Error('插件需导出 mount、unmount 或 renderMaterial')
  }

  let cleanup: (() => void) | null = null
  const setCleanup = (fn: () => void) => {
    cleanup = fn
  }

  const wrapped: PluginModule = {}
  if (typeof mount === 'function') {
    wrapped.mount = (el: HTMLElement, context: PluginContext) =>
      cleanupOf(mount.call(raw, el, context ?? ctx), setCleanup)
  }
  if (typeof unmount === 'function') {
    wrapped.unmount = () => {
      unmount.call(raw)
    }
  }
  if (typeof renderMaterial === 'function') {
    wrapped.renderMaterial = (el, context, payload) =>
      renderMaterial.call(raw, el, context, payload)
  }

  return {
    module: wrapped,
    async dispose() {
      try {
        if (cleanup) {
          const fn = cleanup
          cleanup = null
          fn()
        } else if (typeof wrapped.unmount === 'function') {
          wrapped.unmount()
        }
      } finally {
        cache.delete(entryUrl)
      }
    },
  }
}

/** 动态加载插件前端模块；相同 entryUrl 复用同一份加载结果。 */
export async function loadPluginModule(entryUrl: string, ctx: PluginContext): Promise<LoadedPluginModule> {
  if (!entryUrl || typeof entryUrl !== 'string') {
    throw new Error('插件 entryUrl 不能为空')
  }
  const cached = cache.get(entryUrl)
  if (cached) return cached
  const pending = loadFresh(entryUrl, ctx)
  cache.set(entryUrl, pending)
  try {
    return await pending
  } catch (err) {
    cache.delete(entryUrl)
    throw err
  }
}
