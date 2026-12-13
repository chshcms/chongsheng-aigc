import { portal } from './portal'

const TOKEN_PREFIX = 'cs:token:'
// 刷新令牌单独存放：access token 2 小时过期后用它静默续期，最长 14 天免登录。
const REFRESH_PREFIX = 'cs:refresh:'
const TENANT_KEY = 'cs:tenant-code'
const SITE_KEY = 'cs:site-code'

export function getToken(): string {
  return localStorage.getItem(TOKEN_PREFIX + portal) || ''
}

export function setToken(token: string): void {
  localStorage.setItem(TOKEN_PREFIX + portal, token)
}

export function getRefreshToken(): string {
  return localStorage.getItem(REFRESH_PREFIX + portal) || ''
}

/** 保存刷新令牌；传空串时清除。 */
export function setRefreshToken(token: string): void {
  const key = REFRESH_PREFIX + portal
  if (token) localStorage.setItem(key, token)
  else localStorage.removeItem(key)
}

export function clearToken(): void {
  localStorage.removeItem(TOKEN_PREFIX + portal)
}

export function getTenantCode(): string {
  return localStorage.getItem(TENANT_KEY) || import.meta.env.VITE_DEFAULT_TENANT || 'demo'
}

export function setTenantCode(code: string): void {
  localStorage.setItem(TENANT_KEY, code.trim())
}

export function getSiteCode(): string {
  return localStorage.getItem(SITE_KEY) || (import.meta.env.VITE_SITE_CODE as string) || 'demo'
}

export function setSiteCode(code: string): void {
  localStorage.setItem(SITE_KEY, code.trim())
}

export function clearAuth(): void {
  clearToken()
  setRefreshToken('')
}
