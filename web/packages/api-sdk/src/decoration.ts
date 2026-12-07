import { isPlatform } from '@cs/shared'
import { request } from './http'

// pageScope 页面装修接口在 platform 与 admin 两端都存在，根据当前运行端选择前缀。
const pageScope = () => (isPlatform ? '/platform/decoration' : '/admin/decoration')

export interface DecoBlock {
  id: string
  type: string
  props: Record<string, unknown>
}

export interface DecoPage {
  id: string
  key: string
  terminal?: string
  title: string
  status: string
  currentVersion: number
  blocks: DecoBlock[]
  style?: Record<string, unknown>
  publishedAt?: string | null
  createdAt: string
  updatedAt: string
}

export interface DecoVersion {
  id: string
  pageId: string
  version: number
  title: string
  createdAt: string
}

export interface PublicPage {
  key: string
  title: string
  version: number
  blocks: DecoBlock[]
  style?: Record<string, unknown>
}

export interface TemplateView {
  id: string
  tenantId?: string
  name: string
  category: string
  terminal: string
  description: string
  cover: string
  status: string
  blocks: DecoBlock[]
  style: Record<string, unknown>
  isDefault?: boolean
  createdAt: string
  updatedAt: string
}

export interface TemplatePayload {
  name: string
  category?: string
  terminal?: string
  description?: string
  cover?: string
  status?: string
  blocks?: DecoBlock[]
  style?: Record<string, unknown>
}

export interface PageAccess {
  id?: string
  key: string
  title: string
  status?: string
  terminal?: 'pc' | 'wap'
  builtin: boolean
  decoratable?: boolean
  isHome?: boolean
  h5Path: string
  h5Url: string
  miniAppPath: string
  h5Qr: string
}

export const decorationApi = {
  global(terminal = 'wap') {
    return request<{ terminal: string; enabled: boolean; blocks: DecoBlock[]; updatedAt?: string }>({
      url: `${pageScope()}/global`,
      params: { terminal },
    })
  },
  saveGlobal(payload: { terminal?: string; enabled: boolean; blocks: DecoBlock[] }) {
    return request<{ terminal: string; enabled: boolean; blocks: DecoBlock[]; updatedAt?: string }>({
      url: `${pageScope()}/global`,
      method: 'PUT',
      data: payload,
    })
  },
  pages() {
    return request<DecoPage[]>({ url: `${pageScope()}/pages` })
  },
  page(id: string) {
    return request<DecoPage>({ url: `${pageScope()}/pages/${id}` })
  },
  create(payload: { key: string; title?: string; terminal?: string; blocks?: DecoBlock[]; style?: Record<string, unknown> }) {
    return request<DecoPage>({ url: `${pageScope()}/pages`, method: 'POST', data: payload })
  },
  save(id: string, payload: { title?: string; blocks: DecoBlock[]; style?: Record<string, unknown> }) {
    return request<DecoPage>({ url: `${pageScope()}/pages/${id}`, method: 'PUT', data: payload })
  },
  remove(id: string) {
    return request<null>({ url: `${pageScope()}/pages/${id}`, method: 'DELETE' })
  },
  setHome(id: string) {
    return request<DecoPage>({ url: `${pageScope()}/pages/${id}/home`, method: 'POST' })
  },
  publish(id: string, grayPercent = 100) {
    return request<DecoPage>({
      url: `${pageScope()}/pages/${id}/publish`,
      method: 'POST',
      data: { grayPercent },
    })
  },
  duplicate(id: string, payload: { key?: string; title?: string }) {
    return request<DecoPage>({ url: `${pageScope()}/pages/${id}/duplicate`, method: 'POST', data: payload })
  },
  versions(id: string) {
    return request<DecoVersion[]>({ url: `${pageScope()}/pages/${id}/versions` })
  },
  rollback(id: string, version: number) {
    return request<DecoPage>({
      url: `${pageScope()}/pages/${id}/rollback`,
      method: 'POST',
      data: { version },
    })
  },
  preview(id: string) {
    return request<PublicPage>({ url: `${pageScope()}/pages/${id}/preview` })
  },
  publicPage(key: string, terminal?: 'pc' | 'wap') {
    return request<PublicPage>({
      url: `/client/site/pages/${key}`,
      params: terminal ? { terminal } : undefined,
    })
  },
  publicMenu(terminal?: 'pc' | 'wap') {
    return request<Array<{ key: string; title: string }>>({
      url: '/client/site/pages',
      params: terminal ? { terminal } : undefined,
    })
  },
  templates(params?: { keyword?: string; status?: string }) {
    return request<TemplateView[]>({ url: '/platform/templates', params })
  },
  createTemplate(payload: TemplatePayload) {
    return request<TemplateView>({ url: '/platform/templates', method: 'POST', data: payload })
  },
  template(id: string) {
    return request<TemplateView>({ url: `/platform/templates/${id}` })
  },
  uploadTemplateAsset(file: File, kind: 'image' | 'video' = 'image') {
    const data = new FormData()
    data.append('file', file)
    return request<{ url: string }>({ url: `/platform/templates/assets?kind=${kind}`, method: 'POST', data })
  },
  saveTemplate(id: string, payload: TemplatePayload) {
    return request<TemplateView>({ url: `/platform/templates/${id}`, method: 'PUT', data: payload })
  },
  setTemplateStatus(id: string, status: string) {
    return request<TemplateView>({ url: `/platform/templates/${id}/status`, method: 'PUT', data: { status } })
  },
  saveTemplateBlocks(id: string, blocks: DecoBlock[]) {
    return request<TemplateView>({ url: `/platform/templates/${id}/blocks`, method: 'PUT', data: { blocks } })
  },
  saveTemplateDesign(id: string, payload: { blocks: DecoBlock[]; style: Record<string, unknown> }) {
    return request<TemplateView>({ url: `/platform/templates/${id}/design`, method: 'PUT', data: payload })
  },
  removeTemplate(id: string) {
    return request<null>({ url: `/platform/templates/${id}`, method: 'DELETE' })
  },
  tenantTemplates(params?: { keyword?: string }) {
    return request<TemplateView[]>({ url: '/admin/decoration/templates', params })
  },
  setTenantDefaultTemplate(id: string) {
    return request<TemplateView>({ url: `/admin/decoration/templates/default/${id}`, method: 'POST' })
  },
  tenantTemplate(id: string) {
    return request<TemplateView>({ url: `/admin/decoration/templates/${id}` })
  },
  saveTenantTemplate(id: string, payload: TemplatePayload) {
    return request<TemplateView>({ url: `/admin/decoration/templates/${id}`, method: 'PUT', data: payload })
  },
  uploadTenantTemplateAsset(file: File, kind: 'image' | 'video' = 'image') {
    const data = new FormData()
    data.append('file', file)
    return request<{ url: string }>({ url: `/admin/decoration/templates/assets?kind=${kind}`, method: 'POST', data })
  },
  pageAccess(params?: { terminal?: string }) {
    return request<PageAccess[]>({ url: `${pageScope()}/page-access`, params })
  },
  pageMiniAppCode(key: string) {
    return request<{ image: string }>({ url: `${pageScope()}/page-access/miniapp`, params: { key } })
  },
  // 根据访问链接生成二维码图片，用于未绑定域名时按当前域名生成 H5 二维码。
  qrCode(url: string) {
    return request<{ image: string }>({ url: `${pageScope()}/qrcode`, method: 'POST', data: { url } })
  },
}
