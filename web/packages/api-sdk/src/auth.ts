import { portalAudience } from '@cs/shared'
import { request } from './http'
import type { LoginPayload, LoginResult, MenuItem, ProfileResult } from './types'

export const authApi = {
  login(payload: LoginPayload) {
    return request<LoginResult>({
      url: `/${portalAudience}/auth/login`,
      method: 'POST',
      data: payload,
    })
  },
  profile() {
    return request<ProfileResult>({ url: `/${portalAudience}/auth/profile` })
  },
  menus() {
    return request<MenuItem[]>({ url: `/${portalAudience}/menus` })
  },
  logout() {
    return request<null>({ url: `/${portalAudience}/auth/logout`, method: 'POST' })
  },
  changePassword(payload: { oldPassword: string; newPassword: string }) {
    return request<null>({ url: `/${portalAudience}/auth/password`, method: 'POST', data: payload })
  },
  refresh(refreshToken: string) {
    return request<LoginResult>({
      url: `/${portalAudience}/auth/refresh`,
      method: 'POST',
      data: { refreshToken },
    })
  },
}
