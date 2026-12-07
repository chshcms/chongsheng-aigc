// 页面动作描述与执行：装修物料上的点击行为统一用 PageAction 描述，
// 由宿主（站点/管理端）提供 handlers 决定实际行为。

export type PageActionType = 'none' | 'navigate' | 'openUrl' | 'toast' | 'copy' | 'call'

export interface PageAction {
  type: PageActionType
  value?: string
  params?: Record<string, unknown>
  confirm?: string
}

export interface ActionHandlers {
  navigate?(path: string): void
  openUrl?(url: string): void
  toast?(message: string): void
  copy?(text: string): Promise<void> | void
  call?(name: string, params?: Record<string, unknown>): void
}

const ACTION_TYPES: PageActionType[] = ['none', 'navigate', 'openUrl', 'toast', 'copy', 'call']

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/** 把任意输入归一为合法的 PageAction，非法时返回 { type: 'none' }。 */
export function normalizeAction(raw: unknown): PageAction {
  if (!isObject(raw)) return { type: 'none' }
  const type = typeof raw.type === 'string' ? raw.type : ''
  if (!ACTION_TYPES.includes(type as PageActionType)) return { type: 'none' }
  const action: PageAction = { type: type as PageActionType }
  if (typeof raw.value === 'string') action.value = raw.value
  if (isObject(raw.params)) action.params = raw.params
  if (typeof raw.confirm === 'string' && raw.confirm) action.confirm = raw.confirm
  return action
}

function isHttpUrl(value: string): boolean {
  return /^https?:\/\//i.test(value) || value.startsWith('/')
}

/** 执行动作：缺少 handler 或参数不合法时静默跳过，不抛异常。 */
export async function runAction(action: PageAction | undefined | null, handlers: ActionHandlers): Promise<void> {
  if (!action || action.type === 'none' || !handlers) return
  const value = typeof action.value === 'string' ? action.value : ''
  try {
    switch (action.type) {
      case 'navigate':
        if (handlers.navigate && value.startsWith('/')) handlers.navigate(value)
        return
      case 'openUrl':
        if (handlers.openUrl && isHttpUrl(value)) handlers.openUrl(value)
        return
      case 'toast':
        if (handlers.toast && value) handlers.toast(value)
        return
      case 'copy':
        if (handlers.copy && value) await handlers.copy(value)
        return
      case 'call':
        if (handlers.call && value) handlers.call(value, action.params)
        return
      default:
        return
    }
  } catch {
    // 宿主回调异常不影响页面渲染
  }
}
