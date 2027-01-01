// 插件前端契约：插件清单、运行时上下文与前端挂载模块的类型定义。

/** 插件运行方式：http 远程服务 / process 本地进程 / none 纯前端 */
export type PluginRuntime = 'http' | 'internal' | 'process' | 'none'

/** 小程序/APP 端渲染方式：native 原生、webview H5 嵌入、fallback 通用降级 */
export type TerminalRenderer = 'native' | 'webview' | 'fallback'

/** 每个端的渲染配置；manifest 未声明时宿主回退到内置 if-else 兜底。 */
export interface TerminalHandler {
  renderer: TerminalRenderer
  /** webview 时填 H5 相对路径（如 "/canvas"），宿主会拼接 baseUrl 打开 */
  url?: string
  /** native 时填小程序组件 / 原生模块名（保留字段，当前主要用 webview + H5） */
  entry?: string
}

export interface PluginMenuItem {
  key: string
  title: string
  path: string
  icon?: string
  permission?: string
  /** 标记为租户后台独立管理页：由应用卡片「管理」入口打开，不作为站点菜单。 */
  admin?: boolean
}

export interface PluginMaterialMeta {
  type: string
  label: string
  group?: string
  /** 物料默认 props，装修器插入组件时使用。 */
  defaults?: Record<string, unknown>
  /** 适用端，缺省表示两端通用。 */
  terminal?: 'pc' | 'wap'
}

/** 自定义装修物料渲染入参：由宿主传入当前物料数据。 */
export interface MaterialRenderPayload {
  type: string
  props: Record<string, unknown>
  /** 完整装修块，包含 id 与未归一的原始 props。 */
  block?: { id: string; type: string; props: Record<string, unknown> }
}

/** 插件清单，字段与后端下发的 manifest 保持一致。 */
export interface PluginManifest {
  runtime: PluginRuntime
  baseUrl?: string
  healthPath?: string
  entry?: string
  menus?: PluginMenuItem[]
  slots?: string[]
  materials?: PluginMaterialMeta[]
  /** 应用界面 UI JSON：区块列表，后台与用户端按同一份数据渲染。 */
  ui?: unknown
  permissions?: string[]
  dailyQuota?: number
  /**
   * 每个终端的渲染方式：新增应用只需在 manifest 里声明，不必改宿主 detail.uvue 也不必重发版。
   * key 为终端标识，推荐值：
   *   h5 / wap          → native（宿主动态 import entry，Vue SPA mount）
   *   mp-weixin / mp-qq / mp-baidu / mp-alipay / mp-toutiao → webview（小程序打开 H5）
   *   app               → webview（APP WebView 打开 H5）
   * 未声明的终端宿主回退到内置 if-else 匹配，再不行就用通用 AI 创作界面兜底。
   */
  terminalHandlers?: Record<string, TerminalHandler>
}

/** 插件提交给宿主资产详情页的数据：查看大图、任务结果统一走该入口。 */
export interface PluginAssetDetail {
  /** 资产 ID；未知时可传 AITask ID，删除等操作仅在宿主能对应到资产时可用。 */
  id?: string
  /** 媒体类型：image / video / audio / music / tts / digital。 */
  kind: string
  title?: string
  url: string
  cover?: string
  /** 创作内容（提示词 / 场景描述）。 */
  prompt?: string
  mime?: string
  taskId?: string
  createdAt?: string
  /** 是否本人资产：决定详情页是否展示下载、删除等操作，默认 true。 */
  mine?: boolean
}

/** AI直推开播页默认数据：任意应用跳转宿主通用直推开播页时覆盖页面默认值。 */
export interface PluginLiveStudioOptions {
  /** RTMP / RTMPS 推流地址 */
  rtmp?: string
  /** 推流清晰度：SD / HD / FHD */
  mode?: string
  /** 语音合成与数字人音色 ID */
  voice?: string
  /** 口播文案：同时作为实时语音与实时数字人的默认文本 */
  text?: string
  /** 仅覆盖实时语音默认文本 */
  speechText?: string
  /** 仅覆盖实时数字人默认播报文本 */
  humanText?: string
  /** 数字人形象图片地址或 data URL */
  avatarImage?: string
  /** 数字人清晰度：fast / standard / 2k */
  avatarMode?: string
  /** 页面标题 */
  title?: string
  /** 原生后台播报模式：由宿主 APP 原生页承接播放、USB 声卡路由与悬浮窗 */
  broadcast?: boolean
  /** 后台播报对应的直播间 ID */
  roomId?: string
  /** 后台播报对应的直播场次 ID */
  sessionId?: string
}

/** 插件挂载上下文：宿主注入的租户与应用信息。 */
export interface PluginContext {
  app: {
    code: string
    version: string
    settings: Record<string, unknown>
    baseUrl?: string
  }
  tenant: {
    id: string
    code: string
    name: string
  }
  /** 宿主注入的登录令牌：H5 等宿主与站点存储格式不同时直接下发，插件优先使用。 */
  token?: string
  /** 当前挂载终端：站点前台 / 租户后台 / 平台后台，插件据此选择令牌与接口通道，不要靠 localStorage 猜测。 */
  portal?: 'site' | 'tenant' | 'platform'
  /** 宿主当前语言：手机端 web-view 与浏览器语言可能不同步，插件优先用该值初始化 i18n。 */
  locale?: 'zh' | 'en'
  /** 租户后台挂载时传入当前管理菜单 key，插件据此渲染对应的管理页面。 */
  view?: string
  /** 接口鉴权失败（401）时回调宿主：web-view 内由小程序 / APP 跳自己的登录页。 */
  onAuthRequired?: () => void
  /** 打开宿主资产详情页：查看大图、任务详情必须走该入口，不要直接打开原文件。 */
  openAssetDetail?: (asset: PluginAssetDetail) => void
  /** 宿主是否为原生 App（App 内 web-view）：原生后台播报、USB 声卡路由与悬浮窗仅此场景可用。 */
  isAppHost?: boolean
  /** 通用能力：打开宿主 AI直推开播页，可传默认数据覆盖目标页默认值。 */
  openLiveStudio?: (options?: PluginLiveStudioOptions) => void
}

/** 插件前端模块：由 entry 脚本导出。 */
export interface PluginModule {
  mount?(
    el: HTMLElement,
    ctx: PluginContext,
  ): void | (() => void) | Promise<void | (() => void)>
  unmount?(): void
  /** 渲染本插件声明的装修物料，返回清理函数。 */
  renderMaterial?(
    el: HTMLElement,
    ctx: PluginContext,
    payload: MaterialRenderPayload,
  ): void | (() => void) | Promise<void | (() => void)>
}
