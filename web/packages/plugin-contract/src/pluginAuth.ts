export type PluginAuthMode = 'site' | 'tenant' | 'platform'

export interface PluginAuthContext {
  token?: string
  portal?: string
}

function readStorage(key: string): string {
  try {
    return localStorage.getItem(key) || ''
  } catch {
    return ''
  }
}

function writeStorage(key: string, value: string) {
  try {
    if (value) localStorage.setItem(key, value)
    else localStorage.removeItem(key)
  } catch {
    // 隐私模式下忽略存储异常
  }
}

function tokenExp(token: string): number {
  try {
    const payload = token.split('.')[1]
    if (!payload) return 0
    const decoded = atob(payload.replace(/-/g, '+').replace(/_/g, '/'))
    const data = JSON.parse(decoded)
    return Number(data?.exp || 0)
  } catch {
    return 0
  }
}

const refreshPromises: Partial<Record<PluginAuthMode, Promise<string>>> = {}

async function refreshToken(
  mode: PluginAuthMode,
  usedToken: string,
  context?: PluginAuthContext | null,
): Promise<string> {
  const pending = refreshPromises[mode]
  if (pending) return pending
  const refreshToken = readStorage(`cs:refresh:${mode}`)
  if (!refreshToken) return ''
  const audience = mode === 'site' ? 'client' : mode === 'tenant' ? 'admin' : 'platform'
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    'X-Client': mode === 'site' ? 'client' : 'admin',
  }
  if (mode === 'site') headers['X-Site-Code'] = readStorage('cs:site-code') || 'demo'
  if (mode === 'tenant') headers['X-Tenant-Code'] = readStorage('cs:tenant-code') || 'demo'

  const task = (async () => {
    try {
      const res = await fetch(`/api/v1/${audience}/auth/refresh`, {
        method: 'POST',
        headers,
        body: JSON.stringify({ refreshToken }),
      })
      const body = await res.json().catch(() => ({}))
      const data = body?.data || body || {}
      const nextToken = String(data.accessToken || '')
      if (!res.ok || !nextToken) return ''
      writeStorage(`cs:token:${mode}`, nextToken)
      if (data.refreshToken) writeStorage(`cs:refresh:${mode}`, String(data.refreshToken))
      if (context && nextToken !== usedToken) context.token = nextToken
      return nextToken
    } catch {
      return ''
    }
  })()
  refreshPromises[mode] = task
  void task.finally(() => {
    if (refreshPromises[mode] === task) delete refreshPromises[mode]
  })
  return task
}

/**
 * 插件统一鉴权请求：401 时自动用刷新令牌续期并重放一次。
 * 宿主静默续期后本地令牌可能已更新，因此续期失败时再检查一次本地最新令牌。
 */
export async function pluginFetchWithAuth(
  url: string,
  init: RequestInit | undefined,
  options: { mode: PluginAuthMode; token: string; context?: PluginAuthContext | null },
): Promise<Response> {
  const usedToken = options.token
  const res = await fetch(url, init)
  if (res.status !== 401) return res

  let nextToken = await refreshToken(options.mode, usedToken, options.context)
  if (!nextToken) {
    const latest = readStorage(`cs:token:${options.mode}`) || options.context?.token || ''
    if (latest && latest !== usedToken) nextToken = latest
  }
  if (!nextToken) return res

  const headers = new Headers(init?.headers)
  headers.set('Authorization', `Bearer ${nextToken}`)
  const retried = await fetch(url, { ...init, headers })
  if (retried.status === 401 && tokenExp(nextToken) <= tokenExp(usedToken)) return res
  return retried
}
