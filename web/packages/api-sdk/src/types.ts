export interface ApiResponse<T> {
  code: number
  message: string
  data: T
  traceId: string
  timestamp: number
}

export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  pageSize: number
}

export interface UserInfo {
  id: string
  name: string
  avatar: string
  roles: string[]
  permissions: string[]
}

export interface TenantInfo {
  id: string
  code: string
  name: string
  aiMode: string
}

export interface LoginPayload {
  identifier: string
  password: string
}

export interface LoginResult {
  accessToken: string
  refreshToken?: string
  expiresIn: number
  user: UserInfo
  tenant?: TenantInfo
}

export interface ProfileResult {
  user: UserInfo
  tenant: TenantInfo | null
}

export interface MenuItem {
  key: string
  title: string
  icon: string
  path: string
  component: string
  perm: string
  sort: number
  children?: MenuItem[]
}

export interface TenantSummary {
  id: string
  code: string
  name: string
  logo: string
  isolationMode: string
  aiMode: string
  status: string
  planCode: string
  schemaName?: string
  contactName?: string
  contactPhone?: string
  expireAt: string | null
  expireState?: 'normal' | 'expiring' | 'grace' | 'expired'
  graceUntil?: string
  primaryDomain?: string
  /** 当前套餐名称（仅平台托管站点） */
  planName?: string
  /** 钱包余额（仅平台托管站点） */
  balance?: number
  createdAt: string
  updatedAt?: string
}
