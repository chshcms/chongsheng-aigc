import { request } from './http'

export interface UserFavorite {
  id: string
  targetType: string
  targetId: string
  title: string
  meta: Record<string, unknown>
  createdAt: string
}

export interface UserFeedback {
  id: string
  ownerId?: string
  content: string
  contact: string
  page: string
  status: string
  reply: string
  createdAt: string
}

export const clientUserApi = {
  favorites(targetType?: string) {
    return request<UserFavorite[]>({ url: '/client/favorites', params: targetType ? { targetType } : undefined })
  },
  addFavorite(payload: { targetType: string; targetId: string; title?: string; meta?: Record<string, unknown> }) {
    return request<UserFavorite>({ url: '/client/favorites', method: 'POST', data: payload })
  },
  removeFavorite(id: string) {
    return request<void>({ url: `/client/favorites/${id}`, method: 'DELETE' })
  },
  feedbacks() {
    return request<UserFeedback[]>({ url: '/client/feedback' })
  },
  createFeedback(payload: { content: string; contact?: string; page?: string }) {
    return request<UserFeedback>({ url: '/client/feedback', method: 'POST', data: payload })
  },
  track(name: string, page?: string, meta?: Record<string, unknown>) {
    return request<void>({ url: '/client/events', method: 'POST', data: { name, page, meta } }).catch(() => undefined)
  },
}

export const userAdminApi = {
  feedbacks(status?: string) {
    return request<UserFeedback[]>({ url: '/admin/user-feedbacks', params: status ? { status } : undefined })
  },
  reply(id: string, reply: string) {
    return request<UserFeedback>({ url: `/admin/user-feedbacks/${id}/reply`, method: 'POST', data: { reply } })
  },
}
