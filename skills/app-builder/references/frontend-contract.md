# 前端插件契约

模板目录：`assets/frontend/`，复制到 `web/apps/<code>/` 后替换 `__APP_CODE__`、`__APP_NAME__`、`__APP_TITLE__`。

## 入口模块

宿主通过浏览器原生 `import(entryUrl)` 加载 `module.mjs`，并调用：

```ts
export function mount(el: HTMLElement, ctx: PluginContext): void | (() => void)
export function unmount(): void
```

契约类型来自 `@cs/plugin-contract`：

```ts
interface PluginContext {
  app: { code: string; version: string; settings: Record<string, unknown>; baseUrl?: string }
  tenant: { id: string; code: string; name: string }
  token?: string
  onAuthRequired?: () => void
}
```

## 调用后端

统一走宿主代理，不要直连子进程端口：

```ts
const base = `/api/v1/client/plugins/${ctx.app.code}/proxy`
const res = await fetch(base + '/items')
```

模板 `src/api.ts` 已封装 `request()`，包含 JSON 处理与 401 时调用 `ctx.onAuthRequired`。

## 构建约束

`vite.config.ts` 必须保持：

```ts
build: {
  lib: { entry: './src/index.ts', formats: ['es'], fileName: () => 'module.mjs' },
  rollupOptions: { output: { assetFileNames: 'module.[ext]' } },
  cssCodeSplit: false,
},
define: { 'process.env.NODE_ENV': JSON.stringify('production') },
```

- 不能把 `vue` 设为 external，宿主没有 import map
- CSS 产物固定为 `module.css`，入口运行时按同名 fetch 注入
- 产物只有 `module.mjs` + `module.css`，由构建脚本拷贝到部署目录

## 样式

模板在 `index.ts` 里按 `./module.css` 相对路径注入样式，重复 mount 时按 id 去重。不要在入口里写死应用 `code`，从 `ctx.app.code` 推导。
