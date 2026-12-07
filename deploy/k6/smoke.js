// 崇胜 AIGC k6 冒烟压测脚本。
// 运行：
//   k6 run deploy/k6/smoke.js
//   BASE_URL=http://host:8080 TENANT_CODE=demo k6 run deploy/k6/smoke.js
// 前置条件：目标环境需已发布首页，否则公开页面详情会返回 404 并拉高失败率。

import http from 'k6/http'
import { check } from 'k6'

const BASE_URL = (__ENV.BASE_URL || 'http://127.0.0.1:8080').replace(/\/+$/, '')
const TENANT_CODE = __ENV.TENANT_CODE || 'demo'

export const options = {
  scenarios: {
    smoke: {
      executor: 'constant-vus',
      vus: 10,
      duration: '30s',
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p95<500'],
  },
}

const tenantHeaders = { 'X-Tenant-Code': TENANT_CODE }

// 按权重随机选择请求：公开页面相关权重更高。
const requests = [
  {
    name: 'healthz',
    weight: 2,
    run: () => http.get(`${BASE_URL}/api/healthz`, { tags: { name: 'GET /api/healthz' } }),
  },
  {
    name: 'public-pages',
    weight: 3,
    run: () =>
      http.get(`${BASE_URL}/api/v1/client/site/pages`, {
        headers: tenantHeaders,
        tags: { name: 'GET /api/v1/client/site/pages' },
      }),
  },
  {
    name: 'public-home',
    weight: 3,
    run: () =>
      http.get(`${BASE_URL}/api/v1/client/site/pages/home`, {
        headers: tenantHeaders,
        tags: { name: 'GET /api/v1/client/site/pages/home' },
      }),
  },
  {
    name: 'metrics',
    weight: 2,
    run: () => http.get(`${BASE_URL}/api/metrics`, { tags: { name: 'GET /api/metrics' } }),
  },
]

const totalWeight = requests.reduce((sum, item) => sum + item.weight, 0)

function pickRequest() {
  let cursor = Math.random() * totalWeight
  for (const item of requests) {
    cursor -= item.weight
    if (cursor <= 0) {
      return item
    }
  }
  return requests[requests.length - 1]
}

export default function () {
  const item = pickRequest()
  const res = item.run()
  check(
    res,
    {
      'status is 200': (r) => r.status === 200,
      'body is not empty': (r) => Boolean(r.body) && String(r.body).length > 0,
    },
    { endpoint: item.name },
  )
}
