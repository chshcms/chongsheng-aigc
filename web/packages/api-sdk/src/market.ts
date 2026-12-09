/**
 * 应用市场开放接口客户端（独立用户体系，与本项目账号互不干扰）。
 * 对应《崇胜AIGC-应用市场开放接口对接文档》v1.2。
 *
 * 请求链路：
 *   浏览器 → 本框架后端 /api/v1/platform/market/* → 应用市场后端。
 *   市场域名固定在服务端代码中，站点域名由后端从当前请求域名自动获取，
 *   前端只携带平台管理员登录态与市场用户 Token，因此市场改域名只需改后端一处常量。
 *
 * Header：
 *   - Authorization      平台管理员登录态（访问代理接口必需）
 *   - X-Site-Domain      由后端根据当前请求域名自动补齐，前端无需携带
 *   - X-User-Token       购买/下载/安装/试用/授权等接口的市场用户 Token
 *
 * 路径约定（原样经代理转发）：
 *   开放接口  /api/open/*
 *   用户接口  /api/user/*
 *   授权接口  /api/market/licenses/*
 *   支付方式  /api/payment/methods
 *
 * 用户 token 独立存于 localStorage，按浏览器隔离。
 */

import axios from 'axios'
import { getToken } from '@cs/shared'


export interface MarketUser {
  id: number
  email: string
  phone: string
  nickname: string
  avatar?: string
  status?: string
  total_spent?: number
}

export interface MarketAuthResult {
  registered: boolean
  token: string
  user: MarketUser
}

export interface MarketCategory {
  key: string
  name: string
  name_en?: string
  count?: number
}

export interface MarketApp {
  id: string
  name: string
  description: string
  long_desc?: string
  icon: string
  tags?: string[]
  category?: string
  category_key?: string
  category_name?: string
  price: number
  original_price?: number
  source_enabled?: boolean
  source_price?: number
  source_original_price?: number
  trial_enabled?: boolean
  trial_days?: number
  license?: string
  version: string
  rating?: number
  reviews?: number
  installs?: number
  is_free?: boolean
  is_hot?: boolean
  is_new?: boolean
  developer?: string
  developer_id?: number
  developer_name?: string
  screenshots?: string[]
  features?: string[]
  size?: string
  release_note?: string
  updated_at?: string
}

export interface MarketAppsPage {
  apps: MarketApp[]
  total: number
  page: number
  limit: number
}

export interface MarketVersion {
  id: string
  version: string
  size?: string
  status: string
  release_note?: string
  downloads?: number
  created_at?: string
}

export interface MarketVersionsResult {
  app_id: string
  versions: MarketVersion[]
}

/** 支付参数（付费订单 pending 时返回）。 */
export interface MarketPay {
  provider: string
  order_id: string
  amount: number
  qr_code?: string
  pay_url?: string
  short_url?: string
  mock?: boolean
  expires_in?: number
  message?: string
}

export type MarketEdition = 'license' | 'source'

export interface MarketOrder {
  order_id: string
  user_id?: number
  app_id: string
  app_name: string
  edition?: MarketEdition
  amount: number
  status: string
  developer_id?: number
  developer_income?: number
  platform_fee?: number
  buyer?: string
  pay_channel?: string
  paid_at?: string
  created_at?: string
  message?: string
  already_owned?: boolean
  pay?: MarketPay
}

export interface MarketDownloadResult {
  app_id: string
  version: string
  size?: string
  status: string
  downloads?: number
  app_price: number
  download_url: string
  message?: string
}

export interface MarketLicense {
  id: string
  license_key: string
  user_id?: number
  app_id: string
  app_name: string
  order_id?: string
  device_id?: string
  device_name?: string
  status: string
  is_trial: boolean
  expires_at?: string
  activations?: number
  activated_at?: string
  last_check_at?: string
  created_at?: string
}

export interface MarketInstallResult {
  user_id: number
  app_id: string
  app_name: string
  status: string
  license_key: string
  license: MarketLicense
  activated: boolean
  trial?: boolean
  trial_expires_at?: string
  message?: string
}

export interface MarketLicenseResult {
  license: MarketLicense
  activation_token?: string
  expires_at?: string
  valid?: boolean
  trial?: boolean
  trial_expires_at?: string
}

export interface MarketTrialResult {
  ok: boolean
  trial_id: string
  app_id: string
  edition: MarketEdition
  trial_days: number
  expires_at: string
  remaining_days: number
  message?: string
}

export interface MarketSourceDownloadResult {
  app_id: string
  kind: string
  file_name: string
  size?: string
  download_url: string
  message?: string
}

export interface MarketPaymentMethods {
  methods: string[]
  mock: boolean
  mobile: boolean
}

export interface MarketError extends Error {
  status: number
  body: Record<string, unknown>
}

/** 市场协议文档（由官方市场统一维护，按语言返回）。 */
export interface MarketLegalDoc {
  eyebrow?: string
  intro?: string
  title: string
  updated?: string
  sections: Array<{ h: string; ps: string[] }>
}

export type MarketLegalDocKey =
  | 'user-agreement'
  | 'privacy-policy'
  | 'purchase-agreement'
  | 'developer-agreement'
  | 'platform-rules'

export interface MarketLegalDocsResult {
  docs: Record<string, { zh?: MarketLegalDoc; en?: MarketLegalDoc }>
}

/* ─── 配置 ────────────────────────────────────────────────────── */

const env = import.meta.env as Record<string, string>
const config = {
  // 统一经本框架后端代理转发；市场地址固定在服务端，站点域名由后端从请求中获取。
  proxyBase: `${(env.VITE_API_BASE || '/api/v1').replace(/\/+$/, '')}/platform/market`,
}

const USER_TOKEN_KEY = 'market.userToken'
const USER_INFO_KEY = 'market.userInfo'

function getUserToken(): string {
  return typeof localStorage !== 'undefined' ? localStorage.getItem(USER_TOKEN_KEY) || '' : ''
}

function setUserToken(token: string) {
  if (typeof localStorage === 'undefined') return
  if (token) localStorage.setItem(USER_TOKEN_KEY, token)
  else localStorage.removeItem(USER_TOKEN_KEY)
}

function setUserInfo(user: MarketUser) {
  if (typeof localStorage === 'undefined') return
  localStorage.setItem(USER_INFO_KEY, JSON.stringify(user))
}

export function getCachedMarketUser(): MarketUser | null {
  if (typeof localStorage === 'undefined') return null
  const raw = localStorage.getItem(USER_INFO_KEY)
  if (!raw) return null
  try {
    return JSON.parse(raw) as MarketUser
  } catch {
    return null
  }
}

/* ─── 底层请求 ────────────────────────────────────────────────── */

function joinQuery(path: string, params?: Record<string, unknown>): string {
  if (!params) return path
  const qs = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === '') continue
    qs.append(k, String(v))
  }
  const s = qs.toString()
  return s ? `${path}?${s}` : path
}

async function marketRequest<T>(
  method: 'GET' | 'POST',
  path: string,
  opts?: {
    params?: Record<string, unknown>
    body?: unknown
    needUserToken?: boolean
    timeoutMs?: number
  },
): Promise<T> {
  const fullPath = joinQuery(path, opts?.params)
  const headers: Record<string, string> = { 'X-Client': 'platform' }
  // 平台管理员登录态：后端据此校验代理接口访问权限。
  const token = getToken()
  if (token) headers.Authorization = `Bearer ${token}`
  if (opts?.needUserToken) {
    const userToken = getUserToken()
    if (!userToken) {
      const err = new Error('缺少应用市场登录态') as MarketError
      err.status = 401
      err.body = { error: 'missing user token' }
      throw err
    }
    headers['X-User-Token'] = userToken
  }
  try {
    const res = await axios.request<T>({
      url: config.proxyBase + fullPath,
      method,
      headers,
      data: opts?.body,
      timeout: opts?.timeoutMs ?? 60_000,
    })
    return res.data
  } catch (err) {
    if (axios.isAxiosError(err)) {
      const body = (err.response?.data as Record<string, unknown>) || {}
      const message =
        (typeof body.error === 'string' && body.error) ||
        (typeof body.message === 'string' && body.message) ||
        (err.code === 'ECONNABORTED' ? '请求超时' : err.message) ||
        '请求失败'
      const e = new Error(message) as MarketError
      e.status = err.response?.status ?? 0
      e.body = body
      throw e
    }
    throw err
  }
}

/**
 * 经平台代理下载市场受控文件（二进制）。
 * 市场下载链接与签发用户绑定，必须携带 X-User-Token 请求，浏览器直接打开链接无法通过校验。
 */
async function marketDownload(pathWithQuery: string): Promise<Blob> {
  const headers: Record<string, string> = { 'X-Client': 'platform' }
  const token = getToken()
  if (token) headers.Authorization = `Bearer ${token}`
  const userToken = getUserToken()
  if (!userToken) {
    const err = new Error('缺少应用市场登录态') as MarketError
    err.status = 401
    err.body = { error: 'missing user token' }
    throw err
  }
  headers['X-User-Token'] = userToken
  try {
    const res = await axios.request<Blob>({
      url: config.proxyBase + pathWithQuery,
      method: 'GET',
      headers,
      responseType: 'blob',
      timeout: 120_000,
    })
    return res.data
  } catch (err) {
    if (axios.isAxiosError(err)) {
      let message = err.code === 'ECONNABORTED' ? '下载超时' : '下载失败'
      const data = err.response?.data
      if (data instanceof Blob) {
        try {
          const body = JSON.parse(await data.text()) as Record<string, unknown>
          message =
            (typeof body.error === 'string' && body.error) ||
            (typeof body.message === 'string' && body.message) ||
            message
        } catch {
          // 非 JSON 错误体，保留默认提示
        }
      }
      const e = new Error(message) as MarketError
      e.status = err.response?.status ?? 0
      e.body = {}
      throw e
    }
    throw err
  }
}

/* ─── 对外 API ────────────────────────────────────────────────── */

export const marketClient = {
  /* 鉴权 */
  sendCode(payload: { channel: 'email' | 'phone'; target: string; purpose?: 'register' | 'reset' | 'bind' }) {
    return marketRequest<{ ok: boolean; expires_in: number; delivered: boolean; debug_code?: string }>(
      'POST',
      '/api/open/auth/send-code',
      { body: payload },
    )
  },
  register(payload: { email?: string; phone?: string; code: string; password: string; agree_terms: boolean }) {
    return marketRequest<MarketAuthResult>('POST', '/api/open/auth/register', { body: payload }).then((res) => {
      if (res.token) setUserToken(res.token)
      if (res.user) setUserInfo(res.user)
      return res
    })
  },
  login(payload: { account: string; password: string }) {
    return marketRequest<MarketAuthResult>('POST', '/api/open/auth/login', { body: payload }).then((res) => {
      if (res.token) setUserToken(res.token)
      if (res.user) setUserInfo(res.user)
      return res
    })
  },
  resetPassword(payload: { channel: 'email' | 'phone'; account: string; code: string; password: string }) {
    return marketRequest<{ ok: boolean; message?: string }>('POST', '/api/user/reset-password', { body: payload })
  },
  logout() {
    setUserToken('')
    if (typeof localStorage !== 'undefined') localStorage.removeItem(USER_INFO_KEY)
  },
  me() {
    return marketRequest<MarketUser>('GET', '/api/open/auth/me', { needUserToken: true }).then((u) => {
      setUserInfo(u)
      return u
    })
  },
  getUserToken,

  /* 协议（官方市场统一维护，无需登录） */
  legalDocs() {
    return marketRequest<MarketLegalDocsResult>('GET', '/api/legal/docs')
  },

  /* 浏览 */
  categories() {
    return marketRequest<{ categories: MarketCategory[] }>('GET', '/api/open/market/categories')
  },
  apps(params: { category?: string; keyword?: string; sort?: string; page?: number; limit?: number } = {}) {
    return marketRequest<MarketAppsPage>('GET', '/api/open/market/apps', { params })
  },
  app(id: string) {
    return marketRequest<MarketApp>('GET', `/api/open/market/apps/${id}`)
  },
  versions(appId: string) {
    return marketRequest<MarketVersionsResult>('GET', `/api/open/market/apps/${appId}/versions`)
  },
  paymentMethods() {
    return marketRequest<MarketPaymentMethods>('GET', '/api/payment/methods')
  },

  /* 购买 / 下载 / 安装 */
  order(payload: { app_id: string; edition?: MarketEdition; channel?: string; agree_terms?: boolean }) {
    return marketRequest<MarketOrder>('POST', '/api/open/market/orders', { body: payload, needUserToken: true })
  },
  getOrder(id: string) {
    return marketRequest<MarketOrder>('GET', `/api/open/market/orders/${id}`, { needUserToken: true })
  },
  download(id: string) {
    return marketRequest<MarketDownloadResult>('GET', `/api/open/market/versions/${id}/download`, {
      needUserToken: true,
    })
  },
  install(payload: { app_id: string; order_id?: string; device_id?: string; device_name?: string }) {
    return marketRequest<MarketInstallResult>('POST', '/api/open/market/install', {
      body: payload,
      needUserToken: true,
    })
  },

  /* 试用 / 授权 / 源码版 */
  trial(appId: string) {
    return marketRequest<MarketTrialResult>('POST', `/api/user/apps/${appId}/trial`, { needUserToken: true })
  },
  license(appId: string) {
    return marketRequest<MarketLicenseResult>('GET', `/api/user/apps/${appId}/license`, { needUserToken: true })
  },
  trials() {
    return marketRequest<{ trials: MarketTrialResult[] }>('GET', '/api/user/trials', { needUserToken: true })
  },
  sourceDownload(appId: string, kind: 'source' | 'installer' = 'source') {
    return marketRequest<MarketSourceDownloadResult>('GET', `/api/user/apps/${appId}/source-download`, {
      params: { kind },
      needUserToken: true,
    })
  },
  /** 下载受控文件，pathWithQuery 取市场返回地址的 pathname + search。 */
  downloadBlob(pathWithQuery: string) {
    return marketDownload(pathWithQuery)
  },
}
