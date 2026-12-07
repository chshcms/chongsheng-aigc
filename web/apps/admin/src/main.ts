import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import * as ElementPlusIcons from '@element-plus/icons-vue'
import 'element-plus/dist/index.css'
import 'virtual:uno.css'
import './styles/index.css'
import { setUnauthorizedHandler } from '@cs/api-sdk'
import { portalName, setTenantCode, setToken } from '@cs/shared'
import App from './App.vue'
import router from './router'
import { permission } from './directives/permission'

// 代管登录：平台携带一次性 token 打开租户后台时接管登录态。
const params = new URLSearchParams(window.location.search)
const token = params.get('token')
if (token) {
  setToken(token)
  const tenantCode = params.get('tenant')
  if (tenantCode) setTenantCode(tenantCode)
  params.delete('token')
  params.delete('tenant')
  const query = params.toString()
  const next = `${window.location.pathname}${query ? `?${query}` : ''}${window.location.hash}`
  window.history.replaceState({}, '', next)
}

const app = createApp(App)

app.use(createPinia())
app.use(router)
app.use(ElementPlus, { locale: zhCn })

for (const [name, component] of Object.entries(ElementPlusIcons)) {
  app.component(name, component)
}

app.directive('perm', permission)

setUnauthorizedHandler(() => {
  if (router.currentRoute.value.path !== '/login') {
    void router.replace({ path: '/login', query: { redirect: router.currentRoute.value.fullPath } })
  }
})

document.title = portalName
app.mount('#app')
