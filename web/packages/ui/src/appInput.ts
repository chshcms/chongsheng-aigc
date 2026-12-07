import { reactive } from 'vue'
import { builtinAppCodeOf } from '@cs/page-schema'

// 应用专属物料的推荐文案需要写回应用输入框：物料区块与应用界面是同页兄弟组件，
// 这里用轻量共享状态通信；seq 保证重复点击同一条文案也能再次触发。
export const appInput = reactive({ code: '', text: '', seq: 0 })

// 已支持「点击推荐文案自动填入输入框」的应用，其余应用仍走复制文案的降级逻辑。
const FILLABLE_APPS = new Set(['image', 'video', 'music', 'speech'])

export function canFillAppInput(code: string): boolean {
  return FILLABLE_APPS.has(builtinAppCodeOf(String(code || '')))
}

export function requestAppInput(code: string, text: string): boolean {
  const target = builtinAppCodeOf(String(code || ''))
  const value = String(text || '').trim()
  if (!FILLABLE_APPS.has(target) || !value) return false
  appInput.code = target
  appInput.text = value
  appInput.seq += 1
  return true
}
