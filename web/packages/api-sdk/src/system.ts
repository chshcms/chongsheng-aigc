import { request } from './http'

export interface MigrationView {
  module: string
  version: number
  name: string
  appliedAt: string
}

export interface SystemInfoView {
  version: string
  goVersion: string
  platform: string
  buildTime: string
  commit: string
  migrations: MigrationView[]
}

export interface UpdateCheckView {
  currentVersion: string
  latestVersion: string
  hasUpdate: boolean
  notes: string
  downloadUrl: string
  publishedAt?: string | null
  checkedAt: string
}

export interface UpdateRecord {
  id: string
  action: string
  currentVersion: string
  latestVersion: string
  result: string
  message: string
  notes: string
  createdAt: string
}

export interface CommitRecord {
  hash: string
  shortHash: string
  message: string
  author: string
  committedAt: string
}

export const systemApi = {
  info() {
    return request<SystemInfoView>({ url: '/platform/system/info' })
  },
  checkUpdate() {
    return request<UpdateCheckView>({ url: '/platform/system/update/check', method: 'POST' })
  },
  updateRecords(limit = 30) {
    return request<UpdateRecord[]>({ url: '/platform/system/update/records', params: { limit } })
  },
  commits(limit = 30) {
    return request<CommitRecord[]>({ url: '/platform/system/commits', params: { limit } })
  },
}
