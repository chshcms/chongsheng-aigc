// 插件 API 封装：统一走宿主代理，自动带 JSON 与 401 回调。
import type { PluginContext } from '@cs/plugin-contract'

let context: PluginContext | null = null

/** 插件 mount 时注入上下文，代理路径由 ctx.app.code 推导。 */
export function setContext(ctx: PluginContext) {
  context = ctx
}

/** 子进程代理 base：/api/v1/client/plugins/<code>/proxy */
export function proxyBase(): string {
  const code = context?.app.code || '__APP_CODE__'
  return `/api/v1/client/plugins/${code}/proxy`
}

export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers)
  if (init?.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  const res = await fetch(proxyBase() + path, { ...init, headers })
  if (res.status === 401) context?.onAuthRequired?.()
  const body = await res.json().catch(() => ({} as Record<string, unknown>))
  if (!res.ok) {
    const message = (body as { error?: string }).error || `请求失败（${res.status}）`
    throw new Error(message)
  }
  return (body as { data?: T }).data as T
}
