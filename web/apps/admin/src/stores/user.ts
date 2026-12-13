import { defineStore } from 'pinia'
import { authApi, type LoginPayload, type LoginResult, type TenantInfo, type UserInfo } from '@cs/api-sdk'
import { clearAuth, getToken, setRefreshToken, setToken } from '@cs/shared'

export const useUserStore = defineStore('user', {
  state: () => ({
    user: null as UserInfo | null,
    tenant: null as TenantInfo | null,
    loaded: false,
  }),
  getters: {
    isLoggedIn: () => Boolean(getToken()),
    displayName: (state) => state.user?.name || state.user?.id || '未登录',
  },
  actions: {
    async login(payload: LoginPayload): Promise<LoginResult> {
      const result = await authApi.login(payload)
      setToken(result.accessToken)
      // 保存刷新令牌，access token 过期后可静默续期，最长 14 天免登录。
      setRefreshToken(result.refreshToken || '')
      this.user = result.user
      this.tenant = result.tenant ?? null
      this.loaded = true
      return result
    },
    async fetchProfile(): Promise<void> {
      const result = await authApi.profile()
      this.user = result.user
      this.tenant = result.tenant
      this.loaded = true
    },
    hasPermission(code: string): boolean {
      const permissions = this.user?.permissions ?? []
      return permissions.includes('*') || permissions.includes(code)
    },
    async logout(): Promise<void> {
      try {
        await authApi.logout()
      } catch {
        // 服务端无状态登出失败不阻断本地清理
      }
      this.reset()
    },
    reset(): void {
      clearAuth()
      this.user = null
      this.tenant = null
      this.loaded = false
    },
  },
})
