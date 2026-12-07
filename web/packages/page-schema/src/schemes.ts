// 快速配色方案：主色用于按钮 / 高亮，背景与文字色写入页面样式。
// 后台「配色风格」与站点浏览者的风格切换共用同一套预设。

export interface ColorScheme {
  key: string
  name: string
  accent: string
  background: string
  color: string
}

export const COLOR_SCHEMES: ColorScheme[] = [
  { key: 'blue', name: '经典蓝', accent: '#2f6bff', background: '#f5f8ff', color: '#0f172a' },
  { key: 'plain', name: '极简白', accent: '#111827', background: '#ffffff', color: '#111827' },
  { key: 'coral', name: '珊瑚橙', accent: '#f4623a', background: '#fff8f4', color: '#3a2620' },
  { key: 'forest', name: '森野绿', accent: '#1f8a5b', background: '#f3faf6', color: '#14291f' },
  { key: 'grape', name: '葡萄紫', accent: '#7c4dff', background: '#f7f4ff', color: '#241a3f' },
  { key: 'night', name: '暗夜黑', accent: '#7ad9ff', background: '#0f172a', color: '#e8eefc' },
]

/** 按 key 查找配色方案。 */
export function schemeOf(key: string): ColorScheme | undefined {
  return COLOR_SCHEMES.find((item) => item.key === key)
}
