import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { fileURLToPath, URL } from 'node:url'

// 独立构建：产出单文件 module.mjs（ESM）+ module.css。
// 宿主用浏览器原生 import(entryUrl) 加载，没有 import map，
// 因此 vue 必须打包进 module.mjs，不能设为 external。
export default defineConfig(({ mode }) => {
  const isDev = mode === 'development'
  return {
    plugins: [vue()],
    // lib 模式不会自动替换 process.env.NODE_ENV，浏览器无 process 会直接报错
    define: {
      'process.env.NODE_ENV': JSON.stringify(isDev ? 'development' : 'production'),
    },
    resolve: {
      alias: {
        '@': fileURLToPath(new URL('./src', import.meta.url)),
      },
    },
    build: {
      outDir: 'dist',
      emptyOutDir: true,
      lib: {
        entry: fileURLToPath(new URL('./src/index.ts', import.meta.url)),
        formats: ['es'],
        fileName: () => 'module.mjs',
      },
      rollupOptions: {
        output: {
          // CSS 产物固定为 module.css，入口运行时按同名 fetch 注入
          assetFileNames: 'module.[ext]',
          sourcemap: isDev,
        },
      },
      target: 'es2020',
      cssCodeSplit: false,
    },
    server: {
      port: 5181,
      host: '0.0.0.0',
    },
  }
})
