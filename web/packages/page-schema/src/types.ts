// 页面装修 Schema：装修器、站点渲染器与 uni 渲染器共用的数据结构。

/** 单个物料块 */
export interface PageBlock {
  id: string
  type: string
  props: Record<string, unknown>
}

/** 页面 Schema */
export interface PageSchema {
  key: string
  title?: string
  blocks: PageBlock[]
}

/**
 * 应用界面 UI JSON：每个应用自带的区块列表。
 * 后台装修画布与用户端都按同一份数据渲染布局与样式，新增应用只需提供这份 JSON。
 */
export interface AppUISchema {
  version: number
  blocks: PageBlock[]
}

/** 物料定义 */
export interface MaterialDefinition {
  type: string
  label: string
  group: string
  defaults: () => Record<string, unknown>
  /** 物料来源：system 为系统基础物料（所有页面可用），app 为应用专属物料。 */
  scope?: 'system' | 'app'
  /** 适用端，缺省表示 PC / WAP 通用。 */
  terminal?: 'pc' | 'wap'
}

/** 校验问题 */
export interface ValidationIssue {
  path: string
  message: string
}
