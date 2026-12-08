// 插件 API 封装：统一走宿主代理，自动带 JSON、401 跳转登录。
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

/** 插件是否已登录：宿主下发 token 优先，其次读站点 / 租户 / 总后台本地令牌。 */
export function hasToken(): boolean {
  if (context?.token) return true
  if (typeof localStorage === 'undefined') return false
  return ['cs:token:site', 'cs:token:tenant', 'cs:token:platform'].some((key) => {
    try {
      return !!localStorage.getItem(key)
    } catch {
      return false
    }
  })
}

/** 触发登录：宿主优先；手机端跳 /pages/login/index，Web 端跳 /login。 */
export function requestLogin() {
  if (context?.onAuthRequired) {
    context.onAuthRequired()
    return
  }
  if (typeof window === 'undefined') return
  // uni H5 / APP / 小程序：登录页是 /pages/login/index，redirect 为 uni 路由（不带 #）。
  const uni = (window as any).uni
  if (uni?.navigateTo) {
    const hash = window.location.hash.replace(/^#/, '')
    const current = hash || window.location.pathname + window.location.search
    const redirect = current && current !== '/' ? current : '/pages/home/index'
    uni.navigateTo({ url: '/pages/login/index?redirect=' + encodeURIComponent(redirect) })
    return
  }
  const { pathname, search } = window.location
  if (pathname === '/login') return
  window.location.href = `/login?redirect=${encodeURIComponent(pathname + search)}`
}

/** 401 统一处理：与登录按钮共用同一跳转逻辑。 */
function handleUnauthorized() {
  requestLogin()
}

function failText(status: number) {
  const en =
    typeof localStorage !== 'undefined' && localStorage.getItem('cs-site-locale') === 'en'
  return en ? `Request failed (${status})` : `请求失败（${status}）`
}

export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers)
  if (init?.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  const res = await fetch(proxyBase() + path, { ...init, headers })
  if (res.status === 401) handleUnauthorized()
  const body = await res.json().catch(() => ({} as Record<string, unknown>))
  if (!res.ok) {
    const message = (body as { error?: string }).error || failText(res.status)
    throw new Error(message)
  }
  return (body as { data?: T }).data as T
}
