import axios, { type AxiosRequestConfig } from 'axios'
import {
  clearAuth,
  getRefreshToken,
  getSiteCode,
  getTenantCode,
  getToken,
  isPlatform,
  isSite,
  portalAudience,
  setRefreshToken,
  setToken,
} from '@cs/shared'
import type { ApiResponse } from './types'

export class ApiError extends Error {
  readonly code: number
  readonly traceId: string

  constructor(code: number, message: string, traceId = '') {
    super(message)
    this.name = 'ApiError'
    this.code = code
    this.traceId = traceId
  }
}

let unauthorizedHandler: (() => void) | null = null

export function setUnauthorizedHandler(handler: () => void): void {
  unauthorizedHandler = handler
}

// 租户已过期时的全局回调：任意后台接口返回"租户已过期"都跳转过期页。
let tenantExpiredHandler: (() => void) | null = null

export function setTenantExpiredHandler(handler: () => void): void {
  tenantExpiredHandler = handler
}

const http = axios.create({
  baseURL: import.meta.env.VITE_API_BASE || '/api/v1',
  timeout: 60_000,
})

http.interceptors.request.use((config) => {
  const token = getToken()
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  config.headers['X-Client'] = portalAudience
  // 站点识别请求不携带本地缓存编码，交由服务端按访问域名解析。
  const skipTenant = Boolean(config.headers['X-No-Tenant'])
  if (skipTenant) {
    delete config.headers['X-No-Tenant']
  }
  if (isSite) {
    config.headers['X-Site-Code'] = getSiteCode()
  } else if (!isPlatform && !skipTenant) {
    config.headers['X-Tenant-Code'] = getTenantCode()
  }
  return config
})

// 静默续期：并发请求同时 401 时只发一次刷新请求，成功后各自重放。
let refreshPromise: Promise<string> | null = null

async function refreshAccessToken(): Promise<string> {
  const refreshToken = getRefreshToken()
  if (!refreshToken) throw new ApiError(401, '缺少刷新令牌')
  // 直接走 axios 实例绕开 request()，避免续期本身失败时递归触发登出。
  // 端点按终端区分：站点 /client，租户后台 /admin，平台后台 /platform。
  const res = await http.post<ApiResponse<{ accessToken: string; refreshToken?: string }>>(
    `/${portalAudience}/auth/refresh`,
    { refreshToken },
  )
  const body = res.data
  if (body.code !== 0 || !body.data?.accessToken) {
    throw new ApiError(body.code ?? 90000, body.message || '登录已过期，请重新登录')
  }
  setToken(body.data.accessToken)
  if (body.data.refreshToken) setRefreshToken(body.data.refreshToken)
  return body.data.accessToken
}

interface RetriableConfig extends AxiosRequestConfig {
  /** 已续期并重放过，避免无限重试。 */
  authRetried?: boolean
}

async function renewAndRetry<T>(config: RetriableConfig, usedToken: string): Promise<T | null> {
  if (config.authRetried) return null
  try {
    if (!refreshPromise) {
      const pending = refreshAccessToken()
      refreshPromise = pending
      void pending.finally(() => {
        if (refreshPromise === pending) refreshPromise = null
      }).catch(() => undefined)
    }
    await refreshPromise
  } catch {
    // 其他标签页可能刚续期成功并轮换了令牌，这里直接用新令牌重放即可。
    if (getToken() && getToken() !== usedToken) {
      return request<T>({ ...config, authRetried: true })
    }
    return null
  }
  return request<T>({ ...config, authRetried: true })
}

export async function request<T>(config: RetriableConfig): Promise<T> {
  const usedToken = getToken()
  try {
    const res = await http.request<ApiResponse<T>>(config)
    const body = res.data
    if (body.code !== 0) {
      throw new ApiError(body.code, body.message, body.traceId)
    }
    return body.data
  } catch (err) {
    if (err instanceof ApiError) {
      throw err
    }
    if (axios.isAxiosError(err)) {
      const body = err.response?.data as ApiResponse<unknown> | undefined
      if (err.response?.status === 401) {
        // 先用刷新令牌静默续期并重放一次，续期不了才清理登录态跳登录页。
        const renewed = await renewAndRetry<T>(config, usedToken)
        if (renewed !== null) return renewed
        clearAuth()
        unauthorizedHandler?.()
      }
      // 租户过期后后台接口统一返回 403「租户已过期」，直接切到过期页。
      if (body?.code === 20001 && (body.message || '').includes('已过期')) {
        tenantExpiredHandler?.()
      }
      throw new ApiError(
        body?.code ?? 90000,
        body?.message || err.message || '网络异常，请稍后重试',
        body?.traceId ?? '',
      )
    }
    throw err
  }
}
