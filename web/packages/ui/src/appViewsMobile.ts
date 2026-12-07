import { defineAsyncComponent, type Component } from 'vue'

// 移动端应用界面：WAP 真机是 uni-app 组件，无法直接在 Web 画布运行，
// 这里按真机样式复刻一套 Web 版本，供装修后台手机版画布做样式浏览。
export const MOBILE_APP_VIEWS: Record<string, Component> = {
  chat: defineAsyncComponent(() => import('./app-views-mobile/Chat.vue')),
  image: defineAsyncComponent(() => import('./app-views-mobile/Image.vue')),
  video: defineAsyncComponent(() => import('./app-views-mobile/Video.vue')),
  music: defineAsyncComponent(() => import('./app-views-mobile/Music.vue')),
  speech: defineAsyncComponent(() => import('./app-views-mobile/Speech.vue')),
  digital: defineAsyncComponent(() => import('./app-views-mobile/Digital.vue')),
}

const MOBILE_ALIASES: Record<string, string> = {
  agent: 'chat',
  'ai-chat': 'chat',
  'ai-drawing': 'image',
  'short-video': 'video',
  'music-studio': 'music',
  audio: 'speech',
  'voice-studio': 'speech',
  'digital-human': 'digital',
}

export function mobileAppViewByKey(key: string): Component | null {
  if (!key) return null
  const name = MOBILE_ALIASES[key] || key
  return MOBILE_APP_VIEWS[name] || null
}
