import { MATERIALS, materialByType } from './materials'
import type { MaterialDefinition } from './types'

// 物料注册表：内置物料 + 插件物料统一登记，渲染器按 type 查找定义。

export interface MaterialRegistryEntry {
  definition: MaterialDefinition
  source: 'builtin' | 'plugin'
  appCode?: string
}

export class MaterialRegistry {
  private readonly items = new Map<string, MaterialRegistryEntry>()

  register(definition: MaterialDefinition, source: 'builtin' | 'plugin' = 'builtin', appCode?: string): void {
    if (!definition || typeof definition.type !== 'string' || !definition.type) return
    const entry: MaterialRegistryEntry = { definition, source }
    if (appCode) entry.appCode = appCode
    this.items.set(definition.type, entry)
  }

  /** 注册某个插件提供的全部物料。 */
  registerPlugin(appCode: string, materials: MaterialDefinition[]): void {
    if (!appCode || !Array.isArray(materials)) return
    for (const material of materials) this.register(material, 'plugin', appCode)
  }

  get(type: string): MaterialDefinition | undefined {
    return this.items.get(type)?.definition
  }

  list(): MaterialDefinition[] {
    return Array.from(this.items.values()).map((entry) => entry.definition)
  }

  entries(): MaterialRegistryEntry[] {
    return Array.from(this.items.values())
  }

  /** 移除某插件注册的物料（内置物料不受影响）。 */
  clearPlugin(appCode: string): void {
    for (const [type, entry] of this.items) {
      if (entry.source === 'plugin' && entry.appCode === appCode) this.items.delete(type)
    }
  }
}

export const materialRegistry = new MaterialRegistry()

for (const material of MATERIALS) {
  materialRegistry.register(material, 'builtin')
}

/** 批量注册物料的便捷入口。 */
export function registerMaterials(
  defs: MaterialDefinition[],
  source: 'builtin' | 'plugin' = 'builtin',
  appCode?: string,
): void {
  if (!Array.isArray(defs)) return
  for (const definition of defs) materialRegistry.register(definition, source, appCode)
}

/** 解析物料定义：先查注册表，再回退到内置 MATERIALS。 */
export function resolveMaterial(type: string): MaterialDefinition | undefined {
  return materialRegistry.get(type) || materialByType(type)
}
