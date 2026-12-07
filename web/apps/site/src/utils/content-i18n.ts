import { ref } from 'vue'
import { clientAiApi } from '@cs/api-sdk'
import { locale, transText } from './i18n'

// 装修内容（运营填写的标题、副标题、按钮文字等）的运行时翻译：
// 英文模式下把中文文案交给站点 AI 翻译并缓存，不修改装修数据结构。
const CACHE_KEY = 'cs-content-i18n-v1'
const MAX_CACHE = 800
const BATCH_SIZE = 40

// 需要翻译的文案字段：只处理这些键，避免误翻链接、样式、图标等配置。
const TEXT_FIELDS = new Set([
  'title',
  'subtitle',
  'description',
  'desc',
  'label',
  'text',
  'content',
  'placeholder',
  'submitText',
  'attachText',
  'brand',
  'copyright',
  'tagline',
  'summary',
  'notice',
  'name',
  'caption',
  'tag',
  'hint',
  'actionText',
  'moreText',
  'emptyText',
  'modes',
])

const cache = ref<Record<string, string>>(loadCache())
// 翻译完成的版本号：渲染时读取它，译文写入后自动重新渲染。
const version = ref(0)
const pending = new Set<string>()
// 失败过的原文不再重试，避免翻译服务不可用时反复请求。
const failed = new Set<string>()
let timer: ReturnType<typeof setTimeout> | null = null
let batches = 0

function loadCache(): Record<string, string> {
  try {
    const raw = localStorage.getItem(CACHE_KEY)
    if (!raw) return {}
    const parsed = JSON.parse(raw) as unknown
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
      ? (parsed as Record<string, string>)
      : {}
  } catch {
    return {}
  }
}

function persist() {
  try {
    const entries = Object.entries(cache.value)
    // 只保留最近的条目，避免本地缓存无限增长。
    const trimmed = entries.slice(-MAX_CACHE)
    localStorage.setItem(CACHE_KEY, JSON.stringify(Object.fromEntries(trimmed)))
  } catch {
    // 隐私模式或超出配额时仅在当前会话生效。
  }
}

function hasChinese(value: string): boolean {
  return /[\u4e00-\u9fa5]/.test(value)
}

/**
 * 取文案的展示值：中文模式或非中文内容原样返回；
 * 英文模式返回缓存译文，未命中时先返回原文并排队翻译。
 */
export function localizedText(value: string): string {
  const text = String(value ?? '')
  // 读取版本号建立响应式依赖，译文写入后触发重新渲染。
  void version.value
  if (locale.value === 'zh' || !hasChinese(text)) return text
  const hit = cache.value[text]
  if (hit) return hit
  if (failed.has(text)) return text
  enqueue(text)
  return text
}

function enqueue(text: string) {
  if (pending.has(text)) return
  pending.add(text)
  if (timer) return
  // 合并同一轮渲染收集到的文案，减少 AI 调用次数。
  timer = setTimeout(flush, 300)
}

async function flush() {
  timer = null
  const batch = Array.from(pending).slice(0, BATCH_SIZE)
  batch.forEach((item) => pending.delete(item))
  if (!batch.length) return
  // 单次会话最多请求若干批，避免异常情况下持续产生调用。
  if (batches >= 30) {
    batch.forEach((item) => failed.add(item))
    pending.clear()
    return
  }
  batches += 1
  try {
    const translated = await translateBatch(batch)
    batch.forEach((source, index) => {
      const target = String(translated[index] ?? '').trim()
      // 服务端未命中且模型不可用时会原样返回，不能把原文写入缓存。
      if (target && target !== source) cache.value[source] = target
      else failed.add(source)
    })
    persist()
  } catch {
    // 翻译服务不可用（未登录、额度不足等）时保持原文，不阻断页面渲染。
    batch.forEach((item) => failed.add(item))
  }
  if (pending.size) timer = setTimeout(flush, 300)
  version.value += 1
}

// 批量翻译：交给服务端翻译接口，译文在服务端按原文缓存，所有访客共享。
async function translateBatch(batch: string[]): Promise<string[]> {
  const res = await clientAiApi.translate(batch, locale.value)
  const list = Array.isArray(res?.translations) ? res.translations : []
  return list.map((item) => String(item ?? ''))
}

/**
 * 把装修块里的文案字段替换为当前语言：
 * 中文模式、英文内容、非文案字段（链接/样式/图标等）保持原样。
 */
export function localizeBlocks<T>(input: T): T {
  const localizeValue = (value: unknown, key: string): unknown => {
    // 创作模式标签同时用于识别能力，不能整体替换成译文，展示时由词典转换。
    if (key === 'modes') return value
    if (typeof value === 'string') {
      if (locale.value === 'zh' || !TEXT_FIELDS.has(key) || !hasChinese(value)) return value
      // 常见固定词优先用内置词典，其余走运行时翻译。
      const mapped = transText(value)
      return mapped !== value ? mapped : localizedText(value)
    }
    if (Array.isArray(value)) return value.map((item) => localizeValue(item, key))
    if (value && typeof value === 'object') {
      const out: Record<string, unknown> = {}
      for (const [childKey, childValue] of Object.entries(value as Record<string, unknown>)) {
        out[childKey] = localizeValue(childValue, childKey)
      }
      return out
    }
    return value
  }
  return localizeValue(input, '') as T
}
