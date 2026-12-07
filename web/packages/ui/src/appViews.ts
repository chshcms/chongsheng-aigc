import { defineAsyncComponent, defineComponent, h, type Component } from 'vue'
import { ElIcon } from 'element-plus'
import { Loading } from '@element-plus/icons-vue'
import type { AppView } from '@cs/api-sdk'

// 应用界面按需加载：首次进入时先展示加载占位，避免应用容器高度为 0
// 导致页面下方的作品区块先出现、随后被上方容器顶下去。
const ViewLoading = defineComponent({
  name: 'BuiltinAppViewLoading',
  setup() {
    return () =>
      h(
        'div',
        {
          style:
            'display:flex;align-items:center;justify-content:center;min-height:360px;color:var(--el-text-color-secondary,#94a3b8);',
        },
        [h(ElIcon, { class: 'is-loading', size: 26 }, () => h(Loading))],
      )
  },
})

function asyncView(loader: () => Promise<any>): Component {
  return defineAsyncComponent({ loader, loadingComponent: ViewLoading, delay: 0 })
}

// 内置应用界面：装修后台与用户端共用同一份组件，保证两边样式完全一致。
export const BUILTIN_APP_VIEWS: Record<string, Component> = {
  chat: asyncView(() => import('./app-views/Chat.vue')),
  image: asyncView(() => import('./app-views/Image.vue')),
  video: asyncView(() => import('./app-views/Video.vue')),
  music: asyncView(() => import('./app-views/Music.vue')),
  speech: asyncView(() => import('./app-views/Speech.vue')),
  'digital-human': asyncView(() => import('./app-views/DigitalHuman.vue')),
}

// 应用编码/历史入口到内置界面的别名映射。
const BUILTIN_ALIASES: Record<string, string> = {
  agent: 'chat',
  'ai-chat': 'chat',
  'ai-drawing': 'image',
  'short-video': 'video',
  'music-studio': 'music',
  'voice-studio': 'speech',
  digital: 'digital-human',
  'image-human': 'digital-human',
}

export function builtinAppViewByKey(key: string): Component | null {
  const name = BUILTIN_ALIASES[key] || key
  return BUILTIN_APP_VIEWS[name] || null
}

export function builtinAppViewOf(app: AppView | null | undefined): Component | null {
  if (!app) return null
  const byCode = builtinAppViewByKey(app.code)
  if (byCode) return byCode
  const entry = String(app.entryPath || '').replace(/^\/+/, '').split(/[?#]/)[0]
  return builtinAppViewByKey(entry)
}
