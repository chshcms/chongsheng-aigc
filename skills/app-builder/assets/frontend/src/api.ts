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

/** 请求头：带上宿主下发的 token（站点 / 租户 / 总后台任一）。 */
function authHeaders(): Record<string, string> {
  if (context?.token) return { Authorization: `Bearer ${context.token}` }
  if (typeof localStorage === 'undefined') return {}
  for (const key of ['cs:token:site', 'cs:token:tenant', 'cs:token:platform']) {
    try {
      const token = localStorage.getItem(key)
      if (token) return { Authorization: `Bearer ${token}` }
    } catch {
      // 隐私模式下读取失败时忽略。
    }
  }
  return {}
}

/** 生成前的点数预检结果。 */
export interface PointsCheck {
  /** 是否真正拿到报价（false 表示接口异常，交给服务端兜底）。 */
  checked: boolean
  enough: boolean
  need: number
  available: number
}

/**
 * 扣点数的提交动作必须先用它预检额度：会员额度足够就放行，
 * 否则比较钱包余额与报价。只在站点前台生效，后台终端没有点数概念。
 */
export async function checkPoints(
  capability: string,
  provider: string,
  model: string,
  count: number,
): Promise<PointsCheck> {
  const skip: PointsCheck = { checked: false, enough: true, need: 0, available: 0 }
  if (count <= 0) return skip
  if (typeof fetch === 'undefined') return skip
  try {
    const headers = { ...authHeaders(), 'Content-Type': 'application/json' }
    const [summaryRes, quoteRes] = await Promise.all([
      fetch('/api/v1/client/billing/summary', { headers }),
      fetch('/api/v1/client/billing/quote', {
        method: 'POST',
        headers,
        body: JSON.stringify({ capability, provider, model, unit: '次', quantity: count }),
      }),
    ])
    if (!summaryRes.ok || !quoteRes.ok) return skip
    const summary = (await summaryRes.json()) as { data?: Record<string, any> }
    const quote = (await quoteRes.json()) as { data?: Record<string, any> }
    const need = Number(quote.data?.retailAmount ?? 0)
    if (!Number.isFinite(need) || need <= 0) return skip
    const quota = Array.isArray(summary.data?.subscription?.quota)
      ? (summary.data?.subscription?.quota as Array<Record<string, any>>).find(
          (item) => item?.capability === capability,
        )
      : null
    if (Number(quota?.remaining ?? 0) >= count) {
      return { checked: true, enough: true, need, available: need }
    }
    const balance = Number(summary.data?.wallet?.balance ?? 0)
    return { checked: true, enough: balance >= need, need, available: balance }
  } catch {
    return skip
  }
}

/** 打开充值页：小程序走原生页、uni 走 hash 路由、站点前台跳 /recharge。 */
export function openRecharge() {
  if (typeof window === 'undefined') return
  const w = window as any
  const ua = typeof navigator !== 'undefined' ? navigator.userAgent : ''
  if (ua.indexOf('miniProgram') >= 0 && w.wx?.miniProgram?.navigateTo) {
    w.wx.miniProgram.navigateTo({ url: '/pages/recharge/index' })
    return
  }
  if (w.uni?.navigateTo) {
    w.uni.navigateTo({ url: '/pages/recharge/index' })
    return
  }
  window.location.href = '/recharge'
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
