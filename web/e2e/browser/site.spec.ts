import { expect, test } from '@playwright/test'

const siteCode = process.env.E2E_SITE_CODE || 'demo'

test('站点首页可渲染且无脚本错误', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', (err) => errors.push(err.message))

  await page.goto(`/?site=${siteCode}`)

  await expect(page.locator('header.topbar')).toBeVisible()
  await expect(page.locator('header.topbar nav a', { hasText: '首页' })).toBeVisible()
  await expect(page.locator('main.main')).toBeVisible()
  await expect(page.locator('main.main h1, main.main h2').first()).toBeVisible()

  expect(errors, `页面脚本错误: ${errors.join(' | ')}`).toEqual([])
})

test('站点公开页面接口可访问', async ({ request }) => {
  const res = await request.get('/api/v1/client/site/pages', {
    headers: { 'X-Tenant-Code': siteCode },
  })
  expect(res.status()).toBe(200)
  const body = (await res.json()) as { code: number }
  expect(body.code).toBe(0)
})
