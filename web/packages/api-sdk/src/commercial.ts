import { request } from './http'

export interface CommercialLicense {
  id: string
  licenseNo: string
  publicKey: string
  privateKey: string
  fingerprint: string
  domain: string
  durationDays: number
  startedAt: string
  expiresAt?: string | null
  status: string
  redeemCode: string
  createdAt: string
}

export interface CommercialStatus {
  authorized: boolean
  permanent: boolean
  expiresAt: string
  domain: string
  publicKey: string
  fingerprint: string
  licenseCount: number
}

export interface CommercialPost {
  id: number
  title: string
  url?: string
  published_at?: string
  created_at?: string
}

export interface CommercialSummary {
  authorized: boolean
  public_key?: string
  fingerprint?: string
  license?: Record<string, unknown>
  posts?: CommercialPost[]
  server_time?: string
}

export const commercialApi = {
  // domain：当前访问域名，本地授权未绑域名时由后端据此向市场核对域名授权状态。
  status(domain?: string) {
    const query = domain ? `?domain=${encodeURIComponent(domain)}` : ''
    return request<CommercialStatus>({ url: `/platform/commercial/status${query}` })
  },
  licenses() {
    return request<{ list: CommercialLicense[] }>({ url: '/platform/commercial/licenses' })
  },
  redeem(payload: { code: string; domain: string }) {
    return request<{ license: CommercialLicense }>({
      url: '/platform/commercial/redeem',
      method: 'POST',
      data: payload,
    })
  },
  summary() {
    return request<CommercialSummary>({ url: '/platform/commercial/summary' })
  },
}
