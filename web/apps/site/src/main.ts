import { createApp } from 'vue'
import ElementPlus from 'element-plus'
import 'element-plus/dist/index.css'
import { setSiteCode } from '@cs/shared'
import { setUnauthorizedHandler } from '@cs/api-sdk'
import App from './App.vue'
import router from './utils/router'
import './styles.css'
import { loadSite } from './utils/site'
import { loadSiteManifests, loadSitePlugins, registerPluginRoutes } from './utils/plugins'

const querySite = new URLSearchParams(window.location.search).get('site')
if (querySite) setSiteCode(querySite)
// 后台装修内嵌预览：取消站点 PC 最小宽度，让应用界面跟随画布宽度自适应，避免横向滚动条。
if (new URLSearchParams(window.location.search).get('embed') === '1') {
  document.body.classList.add('is-embed')
}

// 先装载插件清单并注册菜单路由，再挂载应用；前端模块转为后台加载，不阻塞首屏。
async function bootstrap() {
  loadSite()
  try {
    await loadSiteManifests()
  } catch {
    // 应用清单加载失败不应阻塞站点本身。
  }
  registerPluginRoutes(router)

  createApp(App).use(ElementPlus).use(router).mount('#app')

  // 插件前端模块（插槽用）在首屏之后并行加载。
  void loadSitePlugins()

  setUnauthorizedHandler(() => {
    // embed=1 是后台装修内嵌预览：未登录时应用界面照常渲染（数据接口失败由组件自行降级），
    // 不能把预览 iframe 重定向到登录页。
    if (new URLSearchParams(window.location.search).get('embed') === '1') return
    if (router.currentRoute.value.path !== '/login') {
      void router.replace({ path: '/login', query: { redirect: router.currentRoute.value.fullPath } })
    }
  })
}

void bootstrap()
