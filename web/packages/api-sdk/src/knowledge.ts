import { request } from './http'

export interface KnowledgeBase {
  id: string
  name: string
  description: string
  status: string
  isDefault: boolean
  docCount: number
  chunkCount: number
  createdAt: string
  updatedAt: string
}

export interface KnowledgeDocument {
  id: string
  baseId: string
  title: string
  sourceType: string
  charCount: number
  chunkCount: number
  status: string
  errorMsg: string
  createdAt: string
  updatedAt: string
}

export interface KnowledgeHit {
  chunkId: string
  docId: string
  docTitle: string
  seq: number
  content: string
  score: number
}

export interface KnowledgeSearchResult {
  query: string
  total: number
  tookMs: number
  hits: KnowledgeHit[]
}

export const knowledgeApi = {
  bases() {
    return request<KnowledgeBase[]>({ url: '/admin/knowledge/bases' })
  },
  saveBase(payload: { name: string; description?: string }, id?: string) {
    return request<KnowledgeBase>({
      url: id ? `/admin/knowledge/bases/${id}` : '/admin/knowledge/bases',
      method: id ? 'PUT' : 'POST',
      data: payload,
    })
  },
  deleteBase(id: string) {
    return request<null>({ url: `/admin/knowledge/bases/${id}`, method: 'DELETE' })
  },
  setDefaultBase(id: string) {
    return request<KnowledgeBase>({ url: `/admin/knowledge/bases/${id}/default`, method: 'POST' })
  },
  documents(baseId: string) {
    return request<KnowledgeDocument[]>({ url: `/admin/knowledge/bases/${baseId}/documents` })
  },
  createDocument(baseId: string, payload: { title: string; content: string; sourceType?: string }) {
    return request<KnowledgeDocument>({
      url: `/admin/knowledge/bases/${baseId}/documents`,
      method: 'POST',
      data: payload,
    })
  },
  reindexDocument(id: string) {
    return request<KnowledgeDocument>({ url: `/admin/knowledge/documents/${id}/reindex`, method: 'POST' })
  },
  deleteDocument(id: string) {
    return request<null>({ url: `/admin/knowledge/documents/${id}`, method: 'DELETE' })
  },
  search(baseId: string, query: string, topK = 5) {
    return request<KnowledgeSearchResult>({
      url: `/admin/knowledge/bases/${baseId}/search`,
      method: 'POST',
      data: { query, topK },
    })
  },
}
