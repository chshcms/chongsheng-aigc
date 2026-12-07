import type { PageBlock } from './types'

/** 读取字符串型 props。 */
export function propString(block: PageBlock, key: string): string {
  const value = block.props?.[key]
  return value === undefined || value === null ? '' : String(value)
}

/** 读取数字型 props。 */
export function propNumber(block: PageBlock, key: string, fallback: number): number {
  const value = Number(block.props?.[key])
  return Number.isFinite(value) ? value : fallback
}

/** 读取布尔型 props（兼容 'true' 字符串）。 */
export function propBoolean(block: PageBlock, key: string): boolean {
  return block.props?.[key] === true || block.props?.[key] === 'true'
}

/** 读取数组型 props（元素保证为对象）。 */
export function propItems(block: PageBlock, key: string): Array<Record<string, unknown>> {
  const value = block.props?.[key]
  return Array.isArray(value) ? (value as Array<Record<string, unknown>>) : []
}

/** 读取数组元素中的字符串字段。 */
export function itemString(item: Record<string, unknown>, key: string): string {
  const value = item[key]
  return value === undefined || value === null ? '' : String(value)
}

/**
 * 组件阴影：关闭时返回 none；自定义颜色/模糊/偏移时返回 box-shadow 值；
 * 未配置时返回 undefined，沿用样式表默认阴影。
 */
export function shadowCss(style: unknown): string | undefined {
  if (!style || typeof style !== 'object' || Array.isArray(style)) return undefined
  const data = style as Record<string, unknown>
  if (data.shadow === false || data.shadow === 'false') return 'none'
  const custom =
    data.shadowColor !== undefined || data.shadowBlur !== undefined || data.shadowY !== undefined
  if (!custom) return undefined
  const color = String(data.shadowColor || 'rgba(47, 107, 255, 0.12)')
  const blur = Number(data.shadowBlur)
  const offsetY = Number(data.shadowY)
  return `0 ${Number.isFinite(offsetY) ? offsetY : 18}px ${Number.isFinite(blur) ? blur : 50}px ${color}`
}

/** 组件阴影内联样式；返回空对象表示不覆盖默认阴影。 */
export function shadowStyle(style: unknown): Record<string, string> {
  const value = shadowCss(style)
  return value ? { boxShadow: value } : {}
}
