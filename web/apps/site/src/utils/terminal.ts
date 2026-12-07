import { ref } from 'vue'

export type SiteTerminal = 'pc' | 'wap'

// 按设备 UA 判断终端：PC 浏览器即使缩窄窗口也使用 PC 装修模板，
// 只有手机/平板等移动设备才加载 WAP 模板。
const MOBILE_UA = /Android|iPhone|iPad|iPod|HarmonyOS|Mobile|Windows Phone|MicroMessenger/i

function detect(): SiteTerminal {
  if (typeof navigator === 'undefined') return 'pc'
  return MOBILE_UA.test(navigator.userAgent || '') ? 'wap' : 'pc'
}

// 前台当前终端：装修页面与页面菜单按终端分别加载。
export const siteTerminal = ref<SiteTerminal>(detect())
