import { request } from './http'
import type { PageResult, TenantInfo, TenantSummary, UserInfo } from './types'
import type { SiteStorageConfig, SiteStorageConfigPayload } from './site'

export interface TenantListParams {
  page?: number
  pageSize?: number
  keyword?: string
  status?: string
}

export interface CreateTenantPayload {
  code: string
  name: string
  isolationMode: string
  aiMode: string
  contactName?: string
  contactPhone?: string
  adminPhone?: string
  adminEmail?: string
  adminPassword?: string
  expireAt?: string
  appIds?: string[]
}

export type TenantResolveMode = 'code' | 'domain'

export interface TenantSettings {
  graceDays: number
  resolveMode: TenantResolveMode
  wildcardDomain: string
  supportWechatQr: string
  supportPhone: string
}

export interface ImpersonateResult {
  accessToken: string
  refreshToken: string
  expiresIn: number
  user: UserInfo
  tenant: TenantInfo
}

export const tenantApi = {
  list(params: TenantListParams = {}) {
    return request<PageResult<TenantSummary>>({ url: '/platform/tenants', params })
  },
  create(payload: CreateTenantPayload) {
    return request<TenantSummary>({ url: '/platform/tenants', method: 'POST', data: payload })
  },
  get(id: string) {
    return request<TenantSummary>({ url: `/platform/tenants/${id}` })
  },
  suspend(id: string) {
    return request<null>({ url: `/platform/tenants/${id}/suspend`, method: 'POST' })
  },
  resume(id: string) {
    return request<null>({ url: `/platform/tenants/${id}/resume`, method: 'POST' })
  },
  remove(id: string) {
    return request<null>({ url: `/platform/tenants/${id}`, method: 'DELETE' })
  },
  impersonate(id: string) {
    return request<ImpersonateResult>({ url: `/platform/tenants/${id}/impersonate`, method: 'POST' })
  },
  renew(id: string, expireAt: string) {
    return request<null>({ url: `/platform/tenants/${id}/expire`, method: 'PUT', data: { expireAt } })
  },
  getSettings() {
    return request<TenantSettings>({ url: '/platform/settings/tenant' })
  },
  saveSettings(payload: TenantSettings) {
    return request<TenantSettings>({ url: '/platform/settings/tenant', method: 'PUT', data: payload })
  },
  // 平台自身附件存储：总后台上传的模板素材、平台资产使用该配置，与租户站点存储隔离。
  storageConfig() {
    return request<SiteStorageConfig>({ url: '/platform/settings/storage' })
  },
  saveStorageConfig(payload: SiteStorageConfigPayload) {
    return request<SiteStorageConfig>({ url: '/platform/settings/storage', method: 'PUT', data: payload })
  },
}
