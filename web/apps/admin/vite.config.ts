import { fileURLToPath, URL } from 'node:url'
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import UnoCSS from 'unocss/vite'

export default defineConfig(({ command }) => ({
  // 生产产物由 Nginx 挂载在 /tenant/ 子目录；本地开发仍从根路径启动。
  base: command === 'build' ? process.env.VITE_BASE || '/tenant/' : '/',
  plugins: [vue(), UnoCSS()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
      '@cs/shared': fileURLToPath(new URL('../../packages/shared/src/index.ts', import.meta.url)),
      '@cs/api-sdk': fileURLToPath(new URL('../../packages/api-sdk/src/index.ts', import.meta.url)),
      '@cs/page-schema': fileURLToPath(new URL('../../packages/page-schema/src/index.ts', import.meta.url)),
      '@cs/plugin-contract': fileURLToPath(new URL('../../packages/plugin-contract/src/index.ts', import.meta.url)),
      '@cs/ui/i18n': fileURLToPath(new URL('../../packages/ui/src/i18n.ts', import.meta.url)),
      '@cs/ui/appInput': fileURLToPath(new URL('../../packages/ui/src/appInput.ts', import.meta.url)),
      '@cs/ui': fileURLToPath(new URL('../../packages/ui/src/index.ts', import.meta.url)),
    },
  },
  server: {
    port: 5173,
    host: '0.0.0.0',
    proxy: {
      '/api': {
        target: process.env.VITE_PROXY_TARGET || 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
      '/storage': {
        target: process.env.VITE_PROXY_TARGET || 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir: 'dist/tenant',
    emptyOutDir: true,
    chunkSizeWarningLimit: 1500,
  },
}))
