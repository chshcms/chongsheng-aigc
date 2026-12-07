import { newBlockId } from './blocks'
import type { PageBlock, PageSchema, ValidationIssue } from './types'

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/**
 * 规范化块列表：过滤非法项、补齐缺失 ID 与 props。
 * 未知物料类型会保留，由渲染器显示占位提示（向前兼容）。
 */
export function normalizeBlocks(value: unknown): PageBlock[] {
  if (!Array.isArray(value)) return []
  const out: PageBlock[] = []
  for (const item of value) {
    if (!isObject(item)) continue
    const type = typeof item.type === 'string' ? item.type : ''
    if (!type) continue
    const id = typeof item.id === 'string' && item.id ? item.id : newBlockId()
    const props = isObject(item.props) ? item.props : {}
    out.push({ id, type, props })
  }
  return out
}

/** 校验块列表结构，返回问题清单（空数组表示通过）。 */
export function validateBlocks(value: unknown): ValidationIssue[] {
  if (!Array.isArray(value)) {
    return [{ path: 'blocks', message: 'blocks 必须是数组' }]
  }
  const issues: ValidationIssue[] = []
  value.forEach((item, index) => {
    const path = `blocks[${index}]`
    if (!isObject(item)) {
      issues.push({ path, message: '物料必须是对象' })
      return
    }
    if (typeof item.type !== 'string' || !item.type.trim()) {
      issues.push({ path: `${path}.type`, message: '物料 type 不能为空' })
    }
    if (item.id !== undefined && typeof item.id !== 'string') {
      issues.push({ path: `${path}.id`, message: '物料 id 必须是字符串' })
    }
    if (item.props !== undefined && !isObject(item.props)) {
      issues.push({ path: `${path}.props`, message: '物料 props 必须是对象' })
    }
  })
  return issues
}

/** 校验页面 Schema（key + blocks），用于导入/预览前的兜底校验。 */
export function validatePageSchema(value: unknown): ValidationIssue[] {
  if (!isObject(value)) {
    return [{ path: '', message: '页面 Schema 必须是对象' }]
  }
  const issues: ValidationIssue[] = []
  if (typeof value.key !== 'string' || !value.key.trim()) {
    issues.push({ path: 'key', message: '页面 key 不能为空' })
  }
  if (value.title !== undefined && typeof value.title !== 'string') {
    issues.push({ path: 'title', message: '页面 title 必须是字符串' })
  }
  return issues.concat(validateBlocks(value.blocks))
}

/** 解析为 PageSchema；非法输入返回 null。 */
export function parsePageSchema(value: unknown): PageSchema | null {
  if (!isObject(value) || typeof value.key !== 'string') return null
  return {
    key: value.key,
    title: typeof value.title === 'string' ? value.title : '',
    blocks: normalizeBlocks(value.blocks),
  }
}
