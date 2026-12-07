// 插件入口：宿主通过 dynamic import 加载，mount/unmount 由宿主调用。
import { createApp, type App as VueApp } from 'vue'
import App from './App.vue'
import { setContext } from './api'
import type { PluginContext } from '@cs/plugin-contract'

let vueApp: VueApp<Element> | null = null

// 按 id 幂等注入：重复 mount 不会重复插入样式。
function injectStyle(id: string, cssText: string) {
  if (!cssText) return
  const attr = `data-app-css-${id}`
  if (document.querySelector(`style[${attr}]`)) return
  const style = document.createElement('style')
  style.setAttribute(attr, '')
  style.textContent = cssText
  document.head.appendChild(style)
}

// 尝试 fetch 同目录的 module.css（Vite build 产出的组件样式）。
async function loadModuleCss() {
  try {
    const cssUrl = new URL(/* @vite-ignore */ './module.css', import.meta.url)
    // 透传入口上的版本参数，避免命中旧缓存
    const v = new URL(import.meta.url).searchParams.get('v')
    if (v) cssUrl.searchParams.set('v', v)
    const res = await fetch(cssUrl.href)
    if (res.ok) injectStyle('scoped', await res.text())
  } catch {
    // 没有 module.css 或本地 dev 模式下忽略
  }
}

export function mount(el: HTMLElement, ctx: PluginContext) {
  setContext(ctx)
  loadModuleCss() // best-effort，不阻塞 mount
  el.setAttribute('data-app-root', '')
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
