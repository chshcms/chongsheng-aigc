import type { Component } from 'vue'
import type { AppView } from '@cs/api-sdk'
import { BUILTIN_APP_VIEWS, builtinAppViewByKey, builtinAppViewOf } from '@cs/ui'

// 内置应用页面：装修后台与用户端共用共享包里的同一份组件。
export const BUILTIN_VIEWS: Record<string, Component> = BUILTIN_APP_VIEWS

// 应用编码/历史入口到内置页面的别名映射（实现在共享包内）。
export function builtinViewByKey(key: string): Component | null {
  return builtinAppViewByKey(key)
}

export function builtinViewOf(app: AppView | null | undefined): Component | null {
  return builtinAppViewOf(app)
}
