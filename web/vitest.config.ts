import { defineConfig } from 'vitest/config'

// 单元测试与 Playwright e2e 分离：e2e 目录由 playwright test 单独执行。
export default defineConfig({
  test: {
    exclude: ['**/node_modules/**', '**/dist/**', 'e2e/**'],
  },
})
