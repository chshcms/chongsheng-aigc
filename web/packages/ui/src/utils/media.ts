// 媒体文件工具：读取为 data URL、读取音视频时长，供各应用界面共用。

export function readAsDataUrl(file: File): Promise<string> {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error('read failed'))
    reader.readAsDataURL(file)
  })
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
