import type { PluginManifest, PluginMaterialMeta, PluginModule } from './types'

// 插件宿主：统一收集各插件的清单、前端模块、菜单/插槽/物料贡献。

export interface PluginRoute {
  code: string
  key: string
  title: string
  path: string
  icon?: string
  permission?: string
  /** 租户后台独立管理页菜单：站点不注册，由应用卡片「管理」入口打开。 */
  admin?: boolean
}

export type PluginMenu = PluginRoute

export interface PluginMaterialRef extends PluginMaterialMeta {
  appCode: string
}

export interface PluginSnapshotItem {
  code: string
  manifest: PluginManifest
  hasModule: boolean
}

interface PluginRecord {
  manifest: PluginManifest
  module?: PluginModule
}

export class PluginHost {
  private readonly plugins = new Map<string, PluginRecord>()

  /** 注册插件；重复注册会先清理旧记录。 */
  registerModule(code: string, manifest: PluginManifest, module?: PluginModule): void {
    if (!code || !manifest) return
    this.plugins.delete(code)
    const record: PluginRecord = { manifest }
    if (module) record.module = module
    this.plugins.set(code, record)
  }

  unregister(code: string): void {
    this.plugins.delete(code)
  }

  getModule(code: string): PluginModule | undefined {
    return this.plugins.get(code)?.module
  }

  /** 全部插件的菜单，按注册顺序展开。 */
  menus(): PluginMenu[] {
    const out: PluginMenu[] = []
    for (const [code, record] of this.plugins) {
      for (const menu of record.manifest.menus || []) {
        out.push({ code, ...menu })
      }
    }
    return out
  }

  /** 路由视图：与 menus 同构，便于路由注册直接使用。 */
  routes(): PluginRoute[] {
    return this.menus()
  }

  /** 返回声明了该插槽的插件编码列表。 */
  slots(name: string): string[] {
    if (!name) return []
    const out: string[] = []
    for (const [code, record] of this.plugins) {
      if ((record.manifest.slots || []).includes(name)) out.push(code)
    }
    return out
  }

  materials(): PluginMaterialRef[] {
    const out: PluginMaterialRef[] = []
    for (const [code, record] of this.plugins) {
      for (const material of record.manifest.materials || []) {
        out.push({ appCode: code, ...material })
      }
    }
    return out
  }

  /** 当前宿主状态快照（只读，便于调试与展示）。 */
  snapshot(): PluginSnapshotItem[] {
    return Array.from(this.plugins, ([code, record]) => ({
      code,
      manifest: record.manifest,
      hasModule: Boolean(record.module),
    }))
  }
}

export const pluginHost = new PluginHost()
