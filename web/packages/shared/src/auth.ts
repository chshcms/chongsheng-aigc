import { portal } from './portal'

const TOKEN_PREFIX = 'cs:token:'
const TENANT_KEY = 'cs:tenant-code'
const SITE_KEY = 'cs:site-code'

export function getToken(): string {
  return localStorage.getItem(TOKEN_PREFIX + portal) || ''
}

export function setToken(token: string): void {
  localStorage.setItem(TOKEN_PREFIX + portal, token)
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
}
