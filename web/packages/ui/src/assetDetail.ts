import type { AIAsset } from '@cs/api-sdk'

// 作品 / 资产详情页共享数据：列表页点击后写入，详情页读取。
// 与 WAP 端一致，仅用于站内跳转；直接刷新详情页时无数据，展示「内容不存在或已失效」。
let currentAsset: AIAsset | null = null
let currentMine = false

export function setAssetDetail(item: AIAsset, mine = false) {
  currentAsset = item
  currentMine = mine
}

export function getAssetDetail(): AIAsset | null {
  return currentAsset
}

// 是否本人资产：仅本人资产提供原文件下载与「我的」相关操作。
export function isAssetDetailMine(): boolean {
  return currentMine
}
