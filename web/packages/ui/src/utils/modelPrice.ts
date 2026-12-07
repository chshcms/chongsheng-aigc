// AI 应用价目匹配与展示：PC 端各独立应用页共用。
// 价目组合键与后台保持一致：size / resolution / duration / mode / style / voice / audio。
import type { AIModelPrice, AIModelPriceTier } from '@cs/api-sdk'
import { t } from '../i18n'

/** 当前参数，值为可参与 match 比较的标量。 */
export type PriceParams = Record<string, string | number | undefined>

/** 价目匹配所需的模型字段，目录中的 AIModelSpec 可直接传入。 */
export interface PriceModel {
  prices?: AIModelPrice[]
  unit?: string
}

/** 价目档位金额：优先租户零售价，未配置时使用平台建议零售价。 */
export function tierAmount(tier?: AIModelPriceTier): number {
  if (!tier) return 0
  return tier.retailPrice > 0 ? tier.retailPrice : tier.suggestPrice
}

/** 单条价目金额：优先租户零售价，未配置时使用平台建议零售价。 */
export function priceAmount(price?: AIModelPrice): number {
  if (!price) return 0
  return price.retailPrice > 0 ? price.retailPrice : price.suggestPrice
}

export function moneyText(value: number): string {
  return Number(value.toFixed(4)).toString()
}

// 无参数组合命中时的兜底：取金额最低的价目。
function lowestPrice(prices: AIModelPrice[]): AIModelPrice | undefined {
  let best: AIModelPrice | undefined
  for (const price of prices) {
    if (!(priceAmount(price) > 0)) continue
    if (!best || priceAmount(price) < priceAmount(best)) best = price
  }
  return best || prices[0]
}

/**
 * 按当前参数匹配价目：match 的键值全部与参数相等即命中，命中键越多越具体；
 * 无命中时回退最低价。规格大小写在不同模型里不一致（720p / 720P），统一忽略大小写。
 */
export function modelPrice(model?: PriceModel | null, params: PriceParams = {}): AIModelPrice | undefined {
  const prices = model?.prices || []
  if (!prices.length) return undefined
  let best: AIModelPrice | undefined
  let bestScore = -1
  for (const price of prices) {
    const match = price.match || {}
    const keys = Object.keys(match)
    const hit = keys.every(
      (key) => String(params[key] ?? '').toLowerCase() === String(match[key]).toLowerCase(),
    )
    if (hit && keys.length > bestScore) {
      best = price
      bestScore = keys.length
    }
  }
  return best || lowestPrice(prices)
}

function unitSuffix(price: AIModelPrice, model?: PriceModel | null): string {
  const unit = price.unit || model?.unit || ''
  return unit ? ` / ${unit}` : ''
}

/** 生成按钮附近的预估价格，如「预计 ¥0.5 / 张」；无价格或价格为 0 时返回 ''。 */
export function priceLabel(model?: PriceModel | null, params: PriceParams = {}): string {
  const price = modelPrice(model, params)
  if (!price) return ''
  const amount = priceAmount(price)
  if (!(amount > 0)) return ''
  return `${t('ai.estimate')} ¥${moneyText(amount)}${unitSuffix(price, model)}`
}

/** 输入计费参考：模型配置了 inputImage / inputVideo / inputAudio 时展示。 */
export function inputPriceLabel(price?: AIModelPrice): string {
  if (!price) return ''
  const parts: string[] = []
  const image = tierAmount(price.inputImage)
  if (image > 0) parts.push(`${t('ai.inputPrice')} ¥${moneyText(image)} / ${t('ai.perImage')}`)
  const video = tierAmount(price.inputVideo)
  if (video > 0) parts.push(`${t('ai.inputPrice')} ¥${moneyText(video)} / ${t('ai.perSecond')}`)
  const audio = tierAmount(price.inputAudio)
  if (audio > 0) parts.push(`${t('ai.inputPrice')} ¥${moneyText(audio)} / ${t('ai.perSecond')}`)
  return parts.join(' · ')
}

// ---------- 参数归档 ----------
// 图片尺寸归档：与后台组合价配置的 size 对齐（1K / 2K / 4K）。
export function imageSizeVariant(value: string): string {
  const s = (value || '').toUpperCase()
  if (!s) return ''
  if (s.includes('4K') || s.includes('4096') || s.includes('3840')) return '4K'
  if (s.includes('2K') || s.includes('2048')) return '2K'
  if (s.includes('1K') || s.includes('1024')) return '1K'
  const maxDim = Math.max(...s.split(/[X*×]/).map((part) => Number(part) || 0))
  if (maxDim >= 2800) return '4K'
  if (maxDim >= 1500) return '2K'
  return maxDim > 0 ? '1K' : ''
}

// 视频清晰度归档：与后台 VideoVariant 对齐（4K / 1080p / 720p / 480p）。
export function videoVariant(value: string): string {
  const s = (value || '').toUpperCase().trim()
  if (!s) return ''
  if (s.includes('4K') || s.includes('2160')) return '4K'
  if (s.includes('1080')) return '1080p'
  if (s.includes('720')) return '720p'
  if (s.includes('480')) return '480p'
  return ''
}

// 数字人清晰度档位：统一成后台组合价里的小写写法（fast / standard / 2k / 4k）。
export function digitalHumanVariant(value: string): string {
  const v = (value || 'standard').toLowerCase()
  return v
}
