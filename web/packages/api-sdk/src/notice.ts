import { request } from './http'
import type { PageResult } from './types'

export interface NoticeView {
  id: string
  title: string
  content: string
  kind: string
  level: string
  status: string
  pinned: boolean
  /** 是否在站点首页以弹窗展示 */
  popup: boolean
  publishedAt?: string | null
  sort: number
  createdAt: string
  updatedAt: string
}

export interface NoticePayload {
  title: string
  content?: string
  kind?: string
  level?: string
  status?: string
  pinned?: boolean
  /** 是否在站点首页以弹窗展示 */
  popup?: boolean
  sort?: number
}

export interface ClientNoticeView extends NoticeView {
  read: boolean
}

export interface ClientNoticePage {
  list: ClientNoticeView[]
  total: number
  unreadCount: number
  page: number
  pageSize: number
}

export const noticeApi = {
  list(params: { page?: number; pageSize?: number; status?: string; keyword?: string } = {}) {
    return request<PageResult<NoticeView>>({ url: '/admin/notices', params })
  },
  save(payload: NoticePayload, id?: string) {
    return request<NoticeView>({
      url: id ? `/admin/notices/${id}` : '/admin/notices',
      method: id ? 'PUT' : 'POST',
      data: payload,
    })
  },
  remove(id: string) {
    return request<null>({ url: `/admin/notices/${id}`, method: 'DELETE' })
  },
  publish(id: string) {
    return request<NoticeView>({ url: `/admin/notices/${id}/publish`, method: 'POST' })
  },
}

export const clientNoticeApi = {
  list(params: { page?: number; pageSize?: number } = {}) {
    return request<ClientNoticePage>({ url: '/client/notices', params })
  },
  unread() {
    return request<{ unreadCount: number }>({ url: '/client/notices/unread' })
  },
  /** 首页弹窗公告，无弹窗通知时返回 null */
  popup() {
    return request<ClientNoticeView | null>({ url: '/client/notices/popup' })
  },
  read(id: string) {
    return request<{ unreadCount: number }>({ url: `/client/notices/${id}/read`, method: 'POST' })
  },
  readAll() {
    return request<{ unreadCount: number }>({ url: '/client/notices/read-all', method: 'POST' })
  },
}
