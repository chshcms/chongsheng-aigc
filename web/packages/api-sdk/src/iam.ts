import { request } from './http'
import type { PageResult } from './types'

export interface RoleBrief {
  id: string
  code: string
  name: string
}

export interface Member {
  id: string
  accountId: string
  phone: string
  email: string
  nickname: string
  avatar: string
  deptId: string
  deptName: string
  status: string
  roles: RoleBrief[]
  createdAt: string
}

export interface MemberListParams {
  page?: number
  pageSize?: number
  keyword?: string
  deptId?: string
  status?: string
}

export interface CreateMemberPayload {
  phone?: string
  email?: string
  nickname: string
  password: string
  deptId?: string
  roleIds?: string[]
}

export interface UpdateMemberPayload {
  nickname?: string
  avatar?: string
  deptId?: string
  status?: string
}

export interface Role {
  id: string
  code: string
  name: string
  dataScope: string
  builtin: boolean
  memberCount: number
  permissions: string[]
  createdAt: string
}

export interface CreateRolePayload {
  code: string
  name: string
  dataScope: string
  permissions: string[]
}

export interface Permission {
  code: string
  name: string
  module: string
  type: string
  parentId?: string
}

// PermissionMenuNode 按后台导航菜单归类的权限项。
export interface PermissionMenuNode {
  key: string
  group: string
  title: string
  path: string
  code: string
  buttons: Permission[]
}

export interface PermissionTree {
  menus: PermissionMenuNode[]
  others: Permission[]
}

export interface AuditLog {
  id: string
  tenantId: string
  actorType: string
  actorId: string
  module: string
  action: string
  object: string
  result: string
  traceId: string
  createdAt: string
}

export interface LoginLog {
  id: string
  tenantId: string
  subjectType: string
  subjectId: string
  ip: string
  ua: string
  result: string
  createdAt: string
}

export interface AuditListParams {
  page?: number
  pageSize?: number
  module?: string
  action?: string
  result?: string
  keyword?: string
}

export const iamApi = {
  members: {
    list(params: MemberListParams = {}) {
      return request<PageResult<Member>>({ url: '/admin/members', params })
    },
    create(payload: CreateMemberPayload) {
      return request<Member>({ url: '/admin/members', method: 'POST', data: payload })
    },
    update(id: string, payload: UpdateMemberPayload) {
      return request<null>({ url: `/admin/members/${id}`, method: 'PUT', data: payload })
    },
    setRoles(id: string, roleIds: string[]) {
      return request<null>({ url: `/admin/members/${id}/roles`, method: 'PUT', data: { roleIds } })
    },
    resetPassword(id: string, password: string) {
      return request<null>({ url: `/admin/members/${id}/reset-password`, method: 'POST', data: { password } })
    },
    kick(id: string) {
      return request<null>({ url: `/admin/members/${id}/kick`, method: 'POST' })
    },
    remove(id: string) {
      return request<null>({ url: `/admin/members/${id}`, method: 'DELETE' })
    },
  },
  roles: {
    list() {
      return request<Role[]>({ url: '/admin/roles' })
    },
    create(payload: CreateRolePayload) {
      return request<Role>({ url: '/admin/roles', method: 'POST', data: payload })
    },
    update(id: string, payload: { name?: string; dataScope?: string }) {
      return request<null>({ url: `/admin/roles/${id}`, method: 'PUT', data: payload })
    },
    setPermissions(id: string, permissions: string[]) {
      return request<null>({ url: `/admin/roles/${id}/permissions`, method: 'PUT', data: { permissions } })
    },
    remove(id: string) {
      return request<null>({ url: `/admin/roles/${id}`, method: 'DELETE' })
    },
  },
  permissions: {
    list() {
      return request<Permission[]>({ url: '/admin/permissions' })
    },
    tree() {
      return request<PermissionTree>({ url: '/admin/permissions/tree' })
    },
  },
  audit: {
    list(params: AuditListParams = {}) {
      return request<PageResult<AuditLog>>({ url: '/admin/audit-logs', params })
    },
    loginLogs(params: { page?: number; pageSize?: number } = {}) {
      return request<PageResult<LoginLog>>({ url: '/admin/login-logs', params })
    },
  },
}

// PlatformUser 总后台管理员账号。
export interface PlatformUser {
  id: string
  username: string
  nickname: string
  avatar: string
  status: string
  mfaEnabled: boolean
  lastLoginAt: string | null
  createdAt: string
  // self 标记当前登录账号，前端据此禁用禁用/删除操作。
  self: boolean
}

export interface PlatformUserListParams {
  page?: number
  pageSize?: number
  keyword?: string
  status?: string
}

export interface CreatePlatformUserPayload {
  username: string
  nickname?: string
  password: string
}

export interface UpdatePlatformUserPayload {
  nickname?: string
  avatar?: string
  status?: string
}

// platformUsersApi 总后台管理员管理，仅平台端可用。
export const platformUsersApi = {
  list(params: PlatformUserListParams = {}) {
    return request<PageResult<PlatformUser>>({ url: '/platform/users', params })
  },
  create(payload: CreatePlatformUserPayload) {
    return request<PlatformUser>({ url: '/platform/users', method: 'POST', data: payload })
  },
  update(id: string, payload: UpdatePlatformUserPayload) {
    return request<null>({ url: `/platform/users/${id}`, method: 'PUT', data: payload })
  },
  resetPassword(id: string, password: string) {
    return request<null>({ url: `/platform/users/${id}/reset-password`, method: 'POST', data: { password } })
  },
  remove(id: string) {
    return request<null>({ url: `/platform/users/${id}`, method: 'DELETE' })
  },
}
