// 媒体文件工具：读取为 data URL、读取音视频时长，供各应用界面共用。

export function readAsDataUrl(file: File): Promise<string> {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error('read failed'))
    reader.readAsDataURL(file)
  })
}

// 列表缩略图地址：把站点媒体中转地址（/api/media/** 或 /storage/**）改写为服务端缩略图接口，
// 列表只按显示宽度加载小图，避免解码原图卡顿；非本机媒体地址原样返回。
// at 仅对视频生效：按指定秒抽取封面帧，不传则使用服务端默认值。
export function thumbSrc(url: string, width = 480, at?: number): string {
  const raw = String(url || '').trim()
  if (!raw) return ''
  const clean = raw.split(/[?#]/)[0]
  let path = ''
  if (clean.startsWith('/api/media/')) path = clean.slice('/api/media/'.length)
  else if (clean.startsWith('/storage/')) path = clean.slice('/storage/'.length)
  else return raw
  if (!path) return raw
  const query = [`w=${Math.round(width)}`]
  if (typeof at === 'number' && Number.isFinite(at)) query.push(`t=${at}`)
  return `/api/media-thumb/${path}?${query.join('&')}`
}

// 读取视频/音频时长（秒），用于按秒计费与预检；无法读取时返回 undefined。
export function readMediaDuration(src: string, kind: 'video' | 'audio'): Promise<number | undefined> {
  return new Promise((resolve) => {
    const el = document.createElement(kind)
    el.preload = 'metadata'
    el.onloadedmetadata = () => resolve(Number.isFinite(el.duration) ? el.duration : undefined)
    el.onerror = () => resolve(undefined)
    el.src = src
  })
}
