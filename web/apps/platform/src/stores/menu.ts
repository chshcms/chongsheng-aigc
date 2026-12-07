import { defineStore } from 'pinia'
import type { Router } from 'vue-router'
import { authApi, type MenuItem } from '@cs/api-sdk'
import { buildMenuRoutes, removeMenuRoutes } from '@/router/dynamic'

export const useMenuStore = defineStore('menu', {
  state: () => ({
    menus: [] as MenuItem[],
    loaded: false,
    routeNames: [] as string[],
  }),
  actions: {
    async load(router: Router): Promise<void> {
      const menus = await authApi.menus()
      this.menus = menus
      this.routeNames = buildMenuRoutes(router, menus)
      this.loaded = true
    },
    reset(router: Router): void {
      removeMenuRoutes(router, this.routeNames)
      this.menus = []
      this.routeNames = []
      this.loaded = false
    },
  },
})
