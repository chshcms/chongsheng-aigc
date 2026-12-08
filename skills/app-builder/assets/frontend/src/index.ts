// 插件入口：宿主通过 dynamic import 加载，mount/unmount 由宿主调用。
import { createApp, type App as VueApp } from 'vue'
import App from './App.vue'
import { setContext } from './api'
import type { PluginContext } from '@cs/plugin-contract'

let vueApp: VueApp<Element> | null = null
// 每个应用单独缓存样式加载结果，避免多个插件共用同一个样式标记。
const cssTasks = new Map<string, Promise<void>>()

// 按应用 code 幂等注入：重复 mount 不会重复插入样式。
function injectStyle(code: string, cssText: string) {
  if (!cssText) return
  const attr = `data-app-css-${code}`
  if (document.querySelector(`style[${attr}]`)) return
  const style = document.createElement('style')
  style.setAttribute(attr, '')
  style.textContent = cssText
  document.head.appendChild(style)
}

// 尝试 fetch 同目录的 module.css（Vite build 产出的组件样式）。
async function loadModuleCss(code: string) {
  // 宿主可能已经用 <link data-cs-app> 预加载了同目录样式，直接复用避免重复请求。
  if (document.querySelector(`link[data-cs-app="${code}"]`)) return
  try {
    const cssUrl = new URL(/* @vite-ignore */ './module.css', import.meta.url)
    // 透传入口上的版本参数，避免命中旧缓存
    const v = new URL(import.meta.url).searchParams.get('v')
    if (v) cssUrl.searchParams.set('v', v)
    const res = await fetch(cssUrl.href)
    if (res.ok) injectStyle(code, await res.text())
  } catch {
    // 没有 module.css 或本地 dev 模式下忽略
  }
}

function ensureCss(code: string): Promise<void> {
  let task = cssTasks.get(code)
  if (!task) {
    task = loadModuleCss(code)
    cssTasks.set(code, task)
  }
  return task
}

export async function mount(el: HTMLElement, ctx: PluginContext) {
  setContext(ctx)
  const code = ctx.app?.code || 'default'
  el.setAttribute('data-app-root', '')
  // 先等样式就绪再创建 Vue 应用，避免首屏渲染出无样式内容造成闪动。
  await ensureCss(code)
  vueApp = createApp(App, { context: ctx })
  vueApp.mount(el)
  return () => unmount()
}

export function unmount() {
  if (vueApp) {
    vueApp.unmount()
    vueApp = null
  }
}

export default { mount, unmount }
