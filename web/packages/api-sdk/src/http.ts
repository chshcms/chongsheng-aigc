import axios, { type AxiosRequestConfig } from 'axios'
import { clearAuth, getSiteCode, getTenantCode, getToken, isPlatform, isSite, portalAudience } from '@cs/shared'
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

export async function request<T>(config: AxiosRequestConfig): Promise<T> {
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
