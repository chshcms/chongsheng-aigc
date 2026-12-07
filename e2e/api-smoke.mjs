#!/usr/bin/env node
// 崇胜 AIGC API 冒烟测试（零依赖，Node 18+，仅使用全局 fetch）。
// 用法：node e2e/api-smoke.mjs
// 环境变量：
//   CS_BASE_URL/CS_TENANT_CODE/CS_ADMIN_USER/CS_ADMIN_PASSWORD/CS_TENANT_PHONE
// 任一用例失败时进程退出码为 1。

const BASE_URL = (process.env.CS_BASE_URL || 'http://127.0.0.1:8080').replace(/\/+$/, '')
const TENANT_CODE = process.env.CS_TENANT_CODE || 'demo'
const ADMIN_USER = process.env.CS_ADMIN_USER || 'admin'
const ADMIN_PASSWORD = process.env.CS_ADMIN_PASSWORD || 'Admin@123456'
const TENANT_PHONE = process.env.CS_TENANT_PHONE || '13800000000'

const colorEnabled = Boolean(process.stdout.isTTY) && !process.env.NO_COLOR
const paint = (code, text) => (colorEnabled ? `\x1b[${code}m${text}\x1b[0m` : text)
const green = (text) => paint(32, text)
const red = (text) => paint(31, text)
const cyan = (text) => paint(36, text)
const dim = (text) => paint(2, text)

const results = []

async function call(method, path, options = {}) {
  const headers = { Accept: 'application/json', ...(options.headers || {}) }
  let body
  if (options.body !== undefined) {
    headers['Content-Type'] = 'application/json'
    body = JSON.stringify(options.body)
  }
  if (options.token) {
    headers.Authorization = `Bearer ${options.token}`
  }
  if (options.tenantCode) {
    headers['X-Tenant-Code'] = options.tenantCode
  }
  const res = await fetch(`${BASE_URL}${path}`, { method, headers, body })
  const text = await res.text()
  let json
  try {
    json = text ? JSON.parse(text) : undefined
  } catch {
    json = undefined
  }
  return { status: res.status, text, json }
}

function assert(condition, message) {
  if (!condition) {
    throw new Error(message)
  }
}

function assertOk(res, label) {
  assert(res.status === 200, `${label}: HTTP ${res.status}，响应 ${truncate(res.text)}`)
  assert(res.json && res.json.code === 0, `${label}: 业务码 ${res.json && res.json.code}，响应 ${truncate(res.text)}`)
}

function truncate(text, max = 240) {
  const value = String(text ?? '').replace(/\s+/g, ' ')
  return value.length > max ? `${value.slice(0, max)}…` : value
}

async function run(name, fn) {
  const startedAt = Date.now()
  try {
    const detail = await fn()
    results.push({ name, ok: true })
    const suffix = detail ? dim(` (${detail})`) : ''
    console.log(`${green('PASS')} ${name}${suffix} ${dim(`${Date.now() - startedAt}ms`)}`)
  } catch (err) {
    results.push({ name, ok: false, error: err })
    console.log(`${red('FAIL')} ${name}`)
    console.log(`     ${red(err.message)}`)
  }
}

const state = {}

async function main() {
  console.log(cyan('崇胜 AIGC API 冒烟测试'))
  console.log(dim(`BASE_URL=${BASE_URL} TENANT_CODE=${TENANT_CODE}`))
  console.log('')

  await run('a. 健康检查 GET /api/healthz', async () => {
    const res = await call('GET', '/api/healthz')
    assert(res.status === 200, `期望 HTTP 200，实际 ${res.status}：${truncate(res.text)}`)
    assert(res.json && res.json.status === 'ok', `期望 status=ok，实际 ${truncate(res.text)}`)
    return 'status=ok'
  })

  await run('b. 平台登录 POST /api/v1/platform/auth/login', async () => {
    const res = await call('POST', '/api/v1/platform/auth/login', {
      body: { identifier: ADMIN_USER, password: ADMIN_PASSWORD },
    })
    assertOk(res, '平台登录')
    assert(res.json.data && res.json.data.accessToken, '响应缺少 data.accessToken')
    state.platformToken = res.json.data.accessToken
    return `user=${res.json.data.user ? res.json.data.user.name : '-'}`
  })

  await run('c. 平台接口 GET /api/v1/platform/tenants 与 /api/v1/platform/apps', async () => {
    assert(state.platformToken, '平台 token 缺失（上一步登录失败）')
    const tenants = await call('GET', '/api/v1/platform/tenants', { token: state.platformToken })
    assertOk(tenants, '平台租户列表')
    const apps = await call('GET', '/api/v1/platform/apps', { token: state.platformToken })
    assertOk(apps, '平台应用列表')
    return `tenants 响应 ${truncate(tenants.text, 80)}`
  })

  await run('d. 租户登录 POST /api/v1/admin/auth/login', async () => {
    const res = await call('POST', '/api/v1/admin/auth/login', {
      tenantCode: TENANT_CODE,
      body: { identifier: TENANT_PHONE, password: ADMIN_PASSWORD },
    })
    assertOk(res, '租户登录')
    assert(res.json.data && res.json.data.accessToken, '响应缺少 data.accessToken')
    state.tenantToken = res.json.data.accessToken
    return `tenantCode=${TENANT_CODE}`
  })

  await run('e. 租户装修页面列表与详情', async () => {
    assert(state.tenantToken, '租户 token 缺失（上一步登录失败）')
    const list = await call('GET', '/api/v1/admin/decoration/pages', {
      token: state.tenantToken,
      tenantCode: TENANT_CODE,
    })
    assertOk(list, '装修页面列表')
    assert(Array.isArray(list.json.data), '装修页面列表 data 不是数组')
    assert(list.json.data.length > 0, '装修页面列表为空')
    const page = list.json.data[0]
    assert(page && page.id, '装修页面缺少 id')
    const detail = await call('GET', `/api/v1/admin/decoration/pages/${page.id}`, {
      token: state.tenantToken,
      tenantCode: TENANT_CODE,
    })
    assertOk(detail, '装修页面详情')
    assert(detail.json.data && detail.json.data.id === page.id, '详情 id 与列表不一致')
    return `pages=${list.json.data.length} first=${page.key}`
  })

  await run('f. 公开页面列表 GET /api/v1/client/site/pages', async () => {
    const res = await call('GET', '/api/v1/client/site/pages', { tenantCode: TENANT_CODE })
    assertOk(res, '公开页面列表')
    assert(Array.isArray(res.json.data), '公开页面列表 data 不是数组')
    return `published=${res.json.data.length}`
  })

  await run('g. 租户应用市场 GET /api/v1/admin/apps/market', async () => {
    assert(state.tenantToken, '租户 token 缺失（上一步登录失败）')
    const res = await call('GET', '/api/v1/admin/apps/market', {
      token: state.tenantToken,
      tenantCode: TENANT_CODE,
    })
    assertOk(res, '应用市场列表')
    assert(Array.isArray(res.json.data), '应用市场 data 不是数组')
    return `apps=${res.json.data.length}`
  })

  await run('h. 指标 GET /api/metrics', async () => {
    const res = await call('GET', '/api/metrics')
    assert(res.status === 200, `期望 HTTP 200，实际 ${res.status}`)
    assert(res.text.length > 0, '指标响应为空')
    return `${res.text.split('\n').length} 行`
  })

  await run('i. 负向：无 token 访问受保护接口', async () => {
    const res = await call('GET', '/api/v1/admin/decoration/pages', { tenantCode: TENANT_CODE })
    const unauthorized = res.status === 401 || (res.json && res.json.code !== undefined && res.json.code !== 0)
    assert(
      unauthorized,
      `期望 401 或业务错误码，实际 HTTP ${res.status}，响应 ${truncate(res.text)}`,
    )
    return `HTTP ${res.status} code=${res.json && res.json.code}`
  })

  const passed = results.filter((item) => item.ok).length
  const total = results.length
  console.log('')
  const summary = `结果：${passed}/${total} 通过`
  console.log(passed === total ? green(summary) : red(summary))
  if (passed !== total) {
    process.exitCode = 1
  }
}

main().catch((err) => {
  console.error(red(`冒烟脚本异常：${err && err.stack ? err.stack : err}`))
  process.exitCode = 1
})
