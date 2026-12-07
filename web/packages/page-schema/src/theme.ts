// 页面配色的明暗推导：把页面底色/文字色转换成物料内部使用的表面色变量，
// 让卡片、输入框、边框在暗色主题（如暗夜黑）下自动适配。

function firstHex(value: string): string {
  const match = /#([0-9a-f]{3}|[0-9a-f]{6})\b/i.exec(value)
  return match ? match[0] : ''
}

function isDarkHex(hex: string): boolean {
  const raw = hex.slice(1)
  const full = raw.length === 3 ? raw.split('').map((char) => char + char).join('') : raw
  const r = parseInt(full.slice(0, 2), 16)
  const g = parseInt(full.slice(2, 4), 16)
  const b = parseInt(full.slice(4, 6), 16)
  return 0.2126 * r + 0.7152 * g + 0.0722 * b < 128
}

/** 页面是否暗色主题：优先用底色判断，底色为渐变/图片时用文字色反推。 */
export function isDarkPage(background: string, color: string): boolean | null {
  const bg = firstHex(background)
  if (bg) return isDarkHex(bg)
  const ink = firstHex(color)
  if (ink) return !isDarkHex(ink)
  return null
}

/** 页面配色对应的物料表面色变量（半透明，适配纯色 / 渐变 / 图片背景）。 */
export function pageThemeVars(style?: Record<string, unknown> | null): Record<string, string> {
  if (!style || typeof style !== 'object' || Array.isArray(style)) return {}
  const background = String(style.background ?? '').trim()
  const color = String(style.color ?? '').trim()
  if (!background && !color) return {}
  const dark = isDarkPage(background, color)
  if (dark === null) return {}
  // 弹层底色必须是实色：半透明表面色叠在暗色页面上会透出背后的输入框。
  const surface = firstHex(background) || (dark ? '#0f172a' : '#ffffff')
  if (dark) {
    return {
      '--pv-surface': 'rgba(255, 255, 255, 0.08)',
      '--pv-surface-soft': 'rgba(255, 255, 255, 0.05)',
      '--pv-border': 'rgba(255, 255, 255, 0.16)',
      '--pv-muted': 'rgba(232, 238, 252, 0.66)',
      '--pv-pop-bg': `color-mix(in srgb, ${surface} 86%, #ffffff)`,
      // 底部标签栏用实色深底：半透明会透出滚动内容，页面上显得发白。
      '--pv-tabbar-bg': surface,
    }
  }
  return {
    '--pv-surface': 'rgba(255, 255, 255, 0.85)',
    '--pv-surface-soft': 'rgba(15, 23, 42, 0.04)',
    '--pv-border': 'rgba(15, 23, 42, 0.12)',
    '--pv-muted': 'rgba(15, 23, 42, 0.62)',
    '--pv-pop-bg': '#ffffff',
  }
}
