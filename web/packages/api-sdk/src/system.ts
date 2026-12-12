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

// 检查更新结果：以仓库最新提交为准，不再使用发行版版本号。
export interface UpdateCheckView {
  currentVersion: string
  latestVersion: string
  hasUpdate: boolean
  notes: string
  author: string
  latestCommit: string
  downloadUrl: string
  committedAt?: string | null
  checkedAt: string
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
  commits(limit = 30) {
    return request<CommitRecord[]>({ url: '/platform/system/commits', params: { limit } })
  },
}
