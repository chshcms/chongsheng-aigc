import type { PluginManifest, PluginMaterialMeta, PluginMenuItem, PluginRuntime } from './types'

// 清单解析：后端数据可能来自插件目录或历史版本，按宽松策略归一并收集问题。

const RUNTIMES: PluginRuntime[] = ['http', 'internal', 'process', 'none']

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function nonEmpty(value: unknown): string {
  return typeof value === 'string' ? value.trim() : ''
}

function parseStringList(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  return value.map(nonEmpty).filter(Boolean)
}

function parseMenus(value: unknown, issues: string[]): PluginMenuItem[] | undefined {
  if (!Array.isArray(value)) return undefined
  const menus: PluginMenuItem[] = []
  value.forEach((item, index) => {
    if (!isObject(item)) {
      issues.push(`menus[${index}] 不是对象`)
      return
    }
    const title = nonEmpty(item.title)
    const path = nonEmpty(item.path)
    if (!title || !path) {
      issues.push(`menus[${index}] 缺少 title 或 path`)
      return
    }
    const menu: PluginMenuItem = { key: nonEmpty(item.key) || path, title, path }
    const icon = nonEmpty(item.icon)
    if (icon) menu.icon = icon
    const permission = nonEmpty(item.permission)
    if (permission) menu.permission = permission
    if (item.admin === true) menu.admin = true
    menus.push(menu)
  })
  return menus
}

function parseMaterials(value: unknown, issues: string[]): PluginMaterialMeta[] | undefined {
  if (!Array.isArray(value)) return undefined
  const materials: PluginMaterialMeta[] = []
  value.forEach((item, index) => {
    if (!isObject(item)) {
      issues.push(`materials[${index}] 不是对象`)
      return
    }
    const type = nonEmpty(item.type)
    const label = nonEmpty(item.label)
    if (!type || !label) {
      issues.push(`materials[${index}] 缺少 type 或 label`)
      return
    }
    const material: PluginMaterialMeta = { type, label }
    const group = nonEmpty(item.group)
    if (group) material.group = group
    if (isObject(item.defaults)) material.defaults = { ...item.defaults }
    const terminal = nonEmpty(item.terminal)
    if (terminal === 'pc' || terminal === 'wap') material.terminal = terminal
    materials.push(material)
  })
  return materials
}

/** 解析插件清单，未知字段忽略、非法字段记录问题。 */
export function parsePluginManifest(raw: unknown): { manifest: PluginManifest; issues: string[] } {
  const issues: string[] = []
  if (!isObject(raw)) {
    issues.push('manifest 必须是对象')
    return { manifest: { runtime: 'none' }, issues }
  }
  const runtimeRaw = nonEmpty(raw.runtime)
  let runtime: PluginRuntime = 'none'
  if (runtimeRaw) {
    if (RUNTIMES.includes(runtimeRaw as PluginRuntime)) {
      runtime = runtimeRaw as PluginRuntime
    } else {
      issues.push(`未知 runtime：${runtimeRaw}`)
    }
  }
  const manifest: PluginManifest = { runtime }
  const baseUrl = nonEmpty(raw.baseUrl)
  if (baseUrl) manifest.baseUrl = baseUrl
  const healthPath = nonEmpty(raw.healthPath)
  if (healthPath) manifest.healthPath = healthPath
  const entry = nonEmpty(raw.entry)
  if (entry) manifest.entry = entry
  const menus = parseMenus(raw.menus, issues)
  if (menus) manifest.menus = menus
  const materials = parseMaterials(raw.materials, issues)
  if (materials) manifest.materials = materials
  if (Array.isArray(raw.slots)) {
    manifest.slots = Array.from(new Set(parseStringList(raw.slots)))
  }
  if (Array.isArray(raw.permissions)) {
    manifest.permissions = Array.from(new Set(parseStringList(raw.permissions)))
  }
  if (typeof raw.dailyQuota === 'number' && Number.isFinite(raw.dailyQuota) && raw.dailyQuota >= 0) {
    manifest.dailyQuota = raw.dailyQuota
  }
  // 应用界面 JSON 由 page-schema 的 normalizeAppUI 校验，这里原样透传。
  if (isObject(raw.ui)) manifest.ui = raw.ui
  return { manifest, issues }
}
