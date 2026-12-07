import { expect, test } from '@playwright/test'

const tenantCode = process.env.E2E_TENANT_CODE || 'demo'
const identifier = process.env.E2E_TENANT_PHONE || '13800000000'
const password = process.env.E2E_TENANT_PASSWORD || 'Admin@123456'

test('租户管理员登录并打开页面装修', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', (err) => errors.push(err.message))

  await page.goto('/login')

  await page.getByPlaceholder('请输入站点编码').fill(tenantCode)
  await page.getByPlaceholder('管理员账号').fill(identifier)
  await page.getByPlaceholder('登录密码').fill(password)
  await page.getByRole('button', { name: '登录' }).click()

  await expect(page).toHaveURL(/\/dashboard/, { timeout: 20_000 })

  const aside = page.locator('.tenant-aside')
  for (const title of ['数据概括', '站点运营', '模版装修', '用户管理', '财务管理', '应用管理', '管理权限']) {
    await expect(aside.getByText(title, { exact: true })).toBeVisible()
  }

  // 手风琴二级导航：每次只展开一个分组。
  const groups: Array<[string, string]> = [
    ['站点运营', '站点配置'],
    ['模版装修', '模版列表'],
    ['用户管理', '用户列表'],
    ['财务管理', '用量报表'],
    ['应用管理', '应用列表'],
    ['管理权限', '管理员列表'],
  ]
  for (const [group, child] of groups) {
    await aside.getByText(group, { exact: true }).click()
    await expect(aside.getByText(child, { exact: true })).toBeVisible()
  }
  await expect(aside.getByText('站点配置', { exact: true })).toBeHidden()

  // 数据概括：多维度统计卡片与趋势图。
  await expect(page.getByText('本月 AI 调用', { exact: true })).toBeVisible()
  await expect(page.getByText('钱包余额', { exact: true }).first()).toBeVisible()
  await expect(page.getByRole('heading', { name: '用量趋势' })).toBeVisible()
  await expect(page.locator('.trend-chart').first()).toBeVisible()
  await page.locator('.trend-panel').first().getByText('近 30 天', { exact: true }).click()
  await expect(page.locator('.trend-chart').first()).toBeVisible()

  // 用户充值统计卡片与充值趋势。
  await expect(page.getByText('今日充值', { exact: true })).toBeVisible()
  await expect(page.getByText('本月充值', { exact: true })).toBeVisible()
  await expect(page.getByText('本月充值用户', { exact: true })).toBeVisible()
  await expect(page.getByText('累计充值', { exact: true })).toBeVisible()
  await expect(page.getByRole('heading', { name: '充值趋势' })).toBeVisible()
  await expect(page.getByRole('heading', { name: '能力用量分布' })).toHaveCount(0)
  const rechargeChart = page.locator('.recharge-panel .trend-chart')
  await expect(rechargeChart).toBeVisible()
  await rechargeChart.hover({ position: { x: 240, y: 90 } })
  await expect(page.locator('.recharge-panel .chart-tip')).toBeVisible()
  await expect(page.getByText('快捷入口', { exact: true })).toHaveCount(0)
  await expect(page.getByText('开通进度', { exact: true })).toHaveCount(0)

  // 顶部：站点首页入口带文字，下拉菜单为修改密码。
  await expect(page.locator('.home-link')).toContainText('首页')
  await page.locator('.user-entry').click()
  await expect(page.getByText('修改密码', { exact: true })).toBeVisible()
  await expect(page.getByText('返回首页', { exact: true })).toHaveCount(0)
  await page.keyboard.press('Escape')

  await page.goto('/decoration')
  await expect(page.getByRole('heading', { name: '页面装修' })).toBeVisible()
  await expect(page.getByRole('button', { name: '新建页面' })).toBeVisible()

  expect(errors, `页面脚本错误: ${errors.join(' | ')}`).toEqual([])
})

test('未登录访问后台会跳转登录页', async ({ page }) => {
  await page.goto('/decoration')
  await expect(page).toHaveURL(/\/login/)
})

test('小屏侧边栏默认隐藏并可展开收起', async ({ page }) => {
  await page.setViewportSize({ width: 640, height: 900 })
  await page.goto('/login')
  await page.getByPlaceholder('请输入站点编码').fill(tenantCode)
  await page.getByPlaceholder('管理员账号').fill(identifier)
  await page.getByPlaceholder('登录密码').fill(password)
  await page.getByRole('button', { name: '登录' }).click()
  await expect(page).toHaveURL(/\/dashboard/, { timeout: 20_000 })

  const layout = page.locator('.tenant-layout')
  await expect(layout).not.toHaveClass(/nav-open/)
  await expect(page.locator('.trend-chart').first()).toHaveClass(/compact/)

  await page.locator('.nav-toggle').click()
  await expect(layout).toHaveClass(/nav-open/)
  await page.locator('.tenant-aside').getByText('数据概括', { exact: true }).click()
  await expect(layout).not.toHaveClass(/nav-open/)
})
