import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  clearAuth,
  getRefreshToken,
  getSiteCode,
  getTenantCode,
  getToken,
  setRefreshToken,
  setSiteCode,
  setTenantCode,
  setToken,
} from './auth'
import { portal } from './portal'

const store = new Map<string, string>()

beforeEach(() => {
  store.clear()
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => (store.has(key) ? store.get(key)! : null),
    setItem: (key: string, value: string) => {
      store.set(key, String(value))
    },
    removeItem: (key: string) => {
      store.delete(key)
    },
  })
})

describe('shared auth storage', () => {
  it('按当前门户隔离 token 与刷新令牌', () => {
    setToken('access-1')
    setRefreshToken('refresh-1')
    expect(getToken()).toBe('access-1')
    expect(getRefreshToken()).toBe('refresh-1')
    expect(store.get(`cs:token:${portal}`)).toBe('access-1')
    expect(store.get(`cs:refresh:${portal}`)).toBe('refresh-1')
  })

  it('清空刷新令牌与清除全部登录态', () => {
    setToken('access-2')
    setRefreshToken('refresh-2')
    setRefreshToken('')
    expect(getRefreshToken()).toBe('')
    expect(getToken()).toBe('access-2')
    clearAuth()
    expect(getToken()).toBe('')
  })

  it('租户编码与站点编码会去除首尾空白', () => {
    setTenantCode('  demo2  ')
    setSiteCode(' site-a ')
    expect(getTenantCode()).toBe('demo2')
    expect(getSiteCode()).toBe('site-a')
  })
})
