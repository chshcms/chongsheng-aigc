import { defineStore } from 'pinia'
import type { Router } from 'vue-router'
import { authApi, type MenuItem } from '@cs/api-sdk'
import type { PluginMenu } from '@cs/plugin-contract'
import { buildMenuRoutes, removeMenuRoutes } from '@/router/dynamic'
import { useUserStore } from '@/stores/user'

// 仅 BYOK 模式可见的租户菜单：平台托管模式使用平台模型，无需配置厂商密钥。
const BYOK_ONLY_MENUS = new Set(['admin-ai-access'])
// 仅平台托管模式可见的租户菜单：套餐订阅与钱包账单合并后仅平台托管租户可见。
const PLATFORM_ONLY_MENUS = new Set(['admin-billing-package'])

function filterMenusByAIMode(menus: MenuItem[], aiMode?: string): MenuItem[] {
  return menus
    .filter((menu) => {
      if (BYOK_ONLY_MENUS.has(menu.key) && aiMode !== 'byok') return false
      if (PLATFORM_ONLY_MENUS.has(menu.key) && aiMode !== 'platform') return false
      return true
    })
    .map((menu) => (menu.children ? { ...menu, children: filterMenusByAIMode(menu.children, aiMode) } : menu))
}

export const useMenuStore = defineStore('menu', {
  state: () => ({
    menus: [] as MenuItem[],
    // 插件应用提供的后台菜单，与后端菜单分开存放，渲染时合并为「应用」分组。
    pluginMenus: [] as PluginMenu[],
    loaded: false,
    routeNames: [] as string[],
  }),
  actions: {
    setPluginMenus(menus: PluginMenu[]): void {
      this.pluginMenus = menus
    },
    async load(router: Router): Promise<void> {
      const menus = await authApi.menus()
      const aiMode = useUserStore().tenant?.aiMode
      this.menus = filterMenusByAIMode(menus, aiMode)
      this.routeNames = buildMenuRoutes(router, this.menus)
      this.loaded = true
    },
    reset(router: Router): void {
      removeMenuRoutes(router, this.routeNames)
      this.menus = []
      this.pluginMenus = []
      this.routeNames = []
      this.loaded = false
    },
  },
})
