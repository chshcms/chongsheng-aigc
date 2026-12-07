import { RouterView, type RouteRecordRaw, type Router } from 'vue-router'
import type { MenuItem } from '@cs/api-sdk'

const viewModules = import.meta.glob('../views/**/*.vue')

function resolveView(component: string) {
  // 后端菜单仍携带 platform/ 前缀，应用拆分后目录已扁平化，这里兼容两种写法。
  const candidates = [component, component.replace(/^(platform|tenant)\//, '')]
  for (const name of candidates) {
    const view = viewModules[`../views/${name}.vue`]
    if (view) return view
  }
  return undefined
}

function toRoute(menu: MenuItem): RouteRecordRaw | null {
  const children = (menu.children ?? [])
    .map(toRoute)
    .filter((route): route is RouteRecordRaw => route !== null)
  const meta = {
    title: menu.title,
    icon: menu.icon,
    perm: menu.perm,
    menuKey: menu.key,
  }

  // 二级导航的父级只是分组容器，用 RouterView 透传子页面。
  const component = resolveView(menu.component)
  if (!component) {
    if (!children.length) {
      console.warn(`[menu] 未找到组件 ${menu.component}，菜单 ${menu.key} 已跳过`)
      return null
    }
    return {
      path: menu.path,
      name: menu.key,
      component: RouterView,
      redirect: children[0].path,
      meta,
      children,
    }
  }

  return {
    path: menu.path,
    name: menu.key,
    component,
    meta,
    children,
  }
}

export function buildMenuRoutes(router: Router, menus: MenuItem[]): string[] {
  const names: string[] = []
  for (const menu of menus) {
    const route = toRoute(menu)
    if (!route) {
      continue
    }
    router.addRoute('Layout', route)
    names.push(String(route.name))
    for (const child of route.children ?? []) {
      if (child.name) {
        names.push(String(child.name))
      }
    }
  }
  return names
}

export function removeMenuRoutes(router: Router, names: string[]): void {
  for (const name of names) {
    if (router.hasRoute(name)) {
      router.removeRoute(name)
    }
  }
}
