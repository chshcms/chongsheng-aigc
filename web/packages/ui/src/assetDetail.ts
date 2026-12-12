import type { AIAsset } from '@cs/api-sdk'

// 作品 / 资产详情页共享数据：列表页点击后写入，详情页读取。
// 与 WAP 端一致，仅用于站内跳转；同时落一份 sessionStorage，
// 手机上详情页被 WebView 重载（或从新窗口返回）时仍能显示图片。
const STORAGE_KEY = 'cs:asset-detail'
let currentAsset: AIAsset | null = null
let currentMine = false

export function setAssetDetail(item: AIAsset, mine = false) {
  currentAsset = item
  currentMine = mine
  try {
    sessionStorage.setItem(STORAGE_KEY, JSON.stringify({ item, mine }))
  } catch {
    // 隐私模式写入失败时忽略，不影响正常跳转。
  }
}

export function getAssetDetail(): AIAsset | null {
  if (currentAsset) return currentAsset
  try {
    const raw = sessionStorage.getItem(STORAGE_KEY)
    if (!raw) return null
    const saved = JSON.parse(raw) as { item?: AIAsset; mine?: boolean }
    currentAsset = saved.item || null
    currentMine = Boolean(saved.mine)
  } catch {
    currentAsset = null
  }
  return currentAsset
}

// 是否本人资产：仅本人资产提供原文件下载与「我的」相关操作。
export function isAssetDetailMine(): boolean {
  return currentMine
}

// 详情页地址参数：正常只带资产 ID，标题、尺寸、是否本人等由详情接口返回。
// 个别装修物料只给了资源地址（没有 ID）时退回完整参数，保证链接仍能打开。
export function assetDetailQuery(item: AIAsset, mine: boolean): Record<string, string> {
  const id = item.id || item.taskId || ''
  if (id) return { id }
  const title = typeof item.meta?.title === 'string' ? item.meta.title : ''
  return {
    kind: item.kind || 'image',
    url: item.url || '',
    cover: item.thumbUrl || item.url || '',
    mime: item.mime || '',
    title,
    createdAt: item.createdAt || '',
    mine: mine ? '1' : '0',
  }
}

// 从地址参数还原详情数据：没有 url 参数（或参数不完整）时返回 null，由调用方回退到内存数据。
export function assetDetailFromQuery(query: Record<string, unknown>): AIAsset | null {
  const text = (key: string): string => {
    const value = query[key]
    return typeof value === 'string' ? value : ''
  }
  const url = text('url')
  if (!url) return null
  const mine = text('mine') !== '0'
  return {
    id: text('id'),
    kind: text('kind') || 'image',
    fileId: '',
    url,
    thumbUrl: text('cover') || url,
    width: 0,
    height: 0,
    durationMs: 0,
    sizeBytes: 0,
    mime: text('mime'),
    source: 'plugin',
    taskId: '',
    moderationStatus: '',
    public: !mine,
    meta: { title: text('title') },
    createdAt: text('createdAt'),
  }
}
