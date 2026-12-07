import { defaultPropsOf } from './materials'
import type { PageBlock } from './types'

let seq = 0

/** 生成稳定的前端临时 ID（保存时由服务端重新分配 ID）。 */
export function newBlockId(): string {
  seq += 1
  return `blk-${Date.now().toString(36)}-${seq}-${Math.random().toString(36).slice(2, 7)}`
}

/** 按物料类型创建块。 */
export function createBlock(type: string, props?: Record<string, unknown>): PageBlock {
  return { id: newBlockId(), type, props: props ?? defaultPropsOf(type) }
}

/** 深拷贝块列表。 */
export function cloneBlocks(blocks: PageBlock[]): PageBlock[] {
  return JSON.parse(JSON.stringify(blocks)) as PageBlock[]
}

/** 追加块（原地修改并返回列表）。 */
export function appendBlock(blocks: PageBlock[], block: PageBlock): PageBlock[] {
  blocks.push(block)
  return blocks
}

/** 在指定位置插入块（原地修改并返回列表）。 */
export function insertBlockAt(blocks: PageBlock[], block: PageBlock, index: number): PageBlock[] {
  const at = Math.max(0, Math.min(index, blocks.length))
  blocks.splice(at, 0, block)
  return blocks
}

/** 删除块，返回新列表。 */
export function removeBlockAt(blocks: PageBlock[], index: number): PageBlock[] {
  if (index < 0 || index >= blocks.length) return blocks
  return blocks.filter((_, i) => i !== index)
}

/** 复制块并插入到原块之后，返回新列表。 */
export function duplicateBlockAt(blocks: PageBlock[], index: number): PageBlock[] {
  const source = blocks[index]
  if (!source) return blocks
  const copy = cloneBlocks([source])[0]
  copy.id = newBlockId()
  const next = blocks.slice()
  next.splice(index + 1, 0, copy)
  return next
}

/** 上移/下移块，返回新列表。 */
export function moveBlockBy(blocks: PageBlock[], index: number, delta: number): PageBlock[] {
  const target = index + delta
  if (index < 0 || index >= blocks.length || target < 0 || target >= blocks.length) return blocks
  const next = blocks.slice()
  const [item] = next.splice(index, 1)
  next.splice(target, 0, item)
  return next
}

/** 拖拽重排：把 from 位置的块移动到 insertIndex（以移除后的下标语义）。 */
export function reorderBlock(blocks: PageBlock[], from: number, insertIndex: number): PageBlock[] {
  if (from < 0 || from >= blocks.length) return blocks
  let insert = insertIndex
  if (from < insert) insert -= 1
  if (insert < 0) insert = 0
  if (insert > blocks.length - 1) insert = blocks.length - 1
  if (insert === from) return blocks
  const next = blocks.slice()
  const [item] = next.splice(from, 1)
  next.splice(insert, 0, item)
  return next
}

/** 合并更新块 props（原地修改）。 */
export function updateBlockProps(block: PageBlock, patch: Record<string, unknown>): PageBlock {
  block.props = { ...block.props, ...patch }
  return block
}

/** 列表型 props 的安全读取。 */
export function listItems(block: PageBlock, key: string): Array<Record<string, unknown>> {
  const value = block.props[key]
  return Array.isArray(value) ? (value as Array<Record<string, unknown>>) : []
}

/** 确保列表型 props 存在并返回引用。 */
export function ensureList(block: PageBlock, key: string): Array<Record<string, unknown>> {
  if (!Array.isArray(block.props[key])) block.props[key] = []
  return block.props[key] as Array<Record<string, unknown>>
}

export function appendListItem(block: PageBlock, key: string, item: Record<string, unknown>): void {
  ensureList(block, key).push(item)
}

export function removeListItem(block: PageBlock, key: string, index: number): void {
  ensureList(block, key).splice(index, 1)
}

export function setListItemField(
  block: PageBlock,
  key: string,
  index: number,
  field: string,
  value: unknown,
): void {
  const item = ensureList(block, key)[index]
  if (item) item[field] = value
}
