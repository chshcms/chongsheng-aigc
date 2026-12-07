import { defineConfig, devices } from '@playwright/test'

const adminURL = process.env.E2E_ADMIN_URL || 'http://127.0.0.1:5173'
const siteURL = process.env.E2E_SITE_URL || 'http://127.0.0.1:5175'
const reuse = !process.env.CI

export default defineConfig({
  testDir: './e2e/browser',
  timeout: 45_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  reporter: [['list']],
  use: {
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [
    {
      name: 'site',
      testMatch: /site\.spec\.ts/,
      use: { ...devices['Desktop Chrome'], baseURL: siteURL },
    },
    {
      name: 'admin',
      testMatch: /admin\.spec\.ts/,
      use: { ...devices['Desktop Chrome'], baseURL: adminURL },
    },
  ],
  webServer: [
    {
      command: 'pnpm --filter @cs/admin dev --port 5173 --strictPort',
      url: adminURL,
      reuseExistingServer: reuse,
      timeout: 120_000,
    },
    {
      command: 'pnpm --filter @cs/site dev --port 5175 --strictPort',
      url: siteURL,
      reuseExistingServer: reuse,
      timeout: 120_000,
    },
  ],
})
