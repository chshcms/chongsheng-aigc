import { request } from './http'

export interface MiniAppTemplate {
  name: string
  templateId: string
  enabled: boolean
}

export interface MiniAppQuota {
  // chat / image / video / tts / asr / audio / embedding / rerank / music。
  key: string
  enabled: boolean
  // 每月包含额度。
  amount: number
}

// 能力价目，取自财务管理-价目配置，单位：元/额度单位。
export interface MiniAppQuotaPrice {
  key: string
  // 进件价。
  inbound: number
  // 建议零售价。
  retail: number
}

export interface MiniAppPackage {
  name: string
  productId: string
  // 单位：分。
  price: number
  quotas: MiniAppQuota[]
  // 到账/赠送余额，单位：分。
  balance: number
  // 会员天数，为 0 表示余额充值套餐。
  days: number
  description: string
  enabled: boolean
}

export interface MiniAppVirtualPay {
  enabled: boolean
  offerId: string
  // prod 正式 / sandbox 沙箱。
  env: string
  appKey?: string
}

export interface MiniAppConfigPayload {
  appId?: string
  appSecret?: string
  uploadKeyName?: string
  uploadKeyContent?: string
  certName?: string
  certContent?: string
  templates?: MiniAppTemplate[]
  virtualPay?: MiniAppVirtualPay
  packages?: MiniAppPackage[]
  clearUploadKey?: boolean
  clearCert?: boolean
}

export interface MiniAppVirtualPayView {
  enabled: boolean
  offerId: string
  env: string
  hasAppKey: boolean
}

export interface MiniAppConfigView {
  appId: string
  hasAppSecret: boolean
  hasUploadKey: boolean
  uploadKeyName: string
  certName: string
  hasCert: boolean
  templates: MiniAppTemplate[]
  virtualPay: MiniAppVirtualPayView
  packages: MiniAppPackage[]
  // 取自财务管理-价目配置的能力价目（只读）。
  quotaPrices: MiniAppQuotaPrice[]
}

export interface MiniAppRelease {
  id?: string
  version: string
  description: string
  status: string
  error: string
  createdAt: string
}

export interface MiniAppVersionView {
  currentVersion: string
  latestVersion: string
  sourceVersion: string
  hasUpdate: boolean
  projectReady: boolean
  latestBuildAt: string | null
  lastUploadAt: string | null
  lastUploadDesc: string
  lastUploadStatus: string
  lastUploadError: string
  releases: MiniAppRelease[]
}

export const miniappApi = {
  config() {
    return request<MiniAppConfigView>({ url: '/admin/miniapp/config' })
  },
  saveConfig(payload: MiniAppConfigPayload) {
    return request<MiniAppConfigView>({ url: '/admin/miniapp/config', method: 'PUT', data: payload })
  },
  version() {
    return request<MiniAppVersionView>({ url: '/admin/miniapp/version' })
  },
  publish(payload: { version: string; description?: string }) {
    return request<MiniAppRelease>({ url: '/admin/miniapp/publish', method: 'POST', data: payload })
  },
}

// 平台级小程序配置：最新版本与构建产物状态。
export interface MiniAppGlobalSettings {
  latestVersion: string
  projectReady: boolean
  latestBuildAt: string | null
}

export const platformMiniappApi = {
  settings() {
    return request<MiniAppGlobalSettings>({ url: '/platform/settings/miniapp' })
  },
  saveSettings(payload: { latestVersion: string }) {
    return request<MiniAppGlobalSettings>({ url: '/platform/settings/miniapp', method: 'PUT', data: payload })
  },
  uploadPackage(file: File) {
    const data = new FormData()
    data.append('file', file)
    return request<MiniAppGlobalSettings>({ url: '/platform/settings/miniapp/package', method: 'POST', data })
  },
}
