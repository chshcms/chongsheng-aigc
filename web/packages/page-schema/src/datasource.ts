import { getByPath } from './expressions'

// 数据源描述：静态值与接口请求，供装修物料做动态内容渲染。

export interface StaticDataSource {
  type: 'static'
  value: unknown
}

export interface ApiDataSource {
  type: 'api'
  url: string
  method?: 'GET' | 'POST'
  headers?: Record<string, string>
  body?: unknown
  path?: string
}

export type DataSource = StaticDataSource | ApiDataSource

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function normalizeHeaders(raw: unknown): Record<string, string> | undefined {
  if (!isObject(raw)) return undefined
  const headers: Record<string, string> = {}
  for (const [key, value] of Object.entries(raw)) {
    if (typeof value === 'string') headers[key] = value
  }
  return Object.keys(headers).length ? headers : undefined
}

/** 归一化数据源描述，非法输入返回 null。 */
export function normalizeDataSource(raw: unknown): DataSource | null {
  if (!isObject(raw)) return null
  if (raw.type === 'static') {
    return { type: 'static', value: raw.value }
  }
  if (raw.type !== 'api') return null
  const url = typeof raw.url === 'string' ? raw.url.trim() : ''
  if (!url) return null
  const source: ApiDataSource = { type: 'api', url }
  if (raw.method === 'GET' || raw.method === 'POST') source.method = raw.method
  const headers = normalizeHeaders(raw.headers)
  if (headers) source.headers = headers
  if (raw.body !== undefined) source.body = raw.body
  if (typeof raw.path === 'string' && raw.path) source.path = raw.path
  return source
}

/** 解析数据源：静态值直接返回；接口失败返回 null，不抛异常。 */
export async function resolveDataSource(
  ds: DataSource | null,
  fetcher: (url: string, init?: RequestInit) => Promise<Response>,
): Promise<unknown> {
  if (!ds) return null
  if (ds.type === 'static') return ds.value
  try {
    const init: RequestInit = { method: ds.method || 'GET' }
    const headers: Record<string, string> = { ...(ds.headers || {}) }
    if (ds.body !== undefined) {
      if (!Object.keys(headers).some((key) => key.toLowerCase() === 'content-type')) {
        headers['Content-Type'] = 'application/json'
      }
      init.body = typeof ds.body === 'string' ? ds.body : JSON.stringify(ds.body)
    }
    if (Object.keys(headers).length) init.headers = headers
    const response = await fetcher(ds.url, init)
    if (!response || !response.ok) return null
    const data: unknown = await response.json()
    if (ds.path) {
      const scope = typeof data === 'object' && data !== null ? (data as Record<string, unknown>) : {}
      return getByPath(scope, ds.path)
    }
    return data
  } catch {
    return null
  }
}
