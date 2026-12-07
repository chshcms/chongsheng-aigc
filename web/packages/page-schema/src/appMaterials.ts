import type { AppUISchema, MaterialDefinition, PageBlock } from './types'

// 应用专属物料：每个应用提供自己的装修组件，应用页可在此基础上再使用系统基础物料。
// 物料类型统一命名空间化为 app:<应用编码>:<物料名>，避免不同应用的同名能力互相覆盖。

export const APP_MATERIAL_PREFIX = 'app:'

export function appMaterialType(code: string, name: string): string {
  return `${APP_MATERIAL_PREFIX}${code}:${name}`
}

export function parseAppMaterialType(type: string): { code: string; name: string } | null {
  if (!type || !type.startsWith(APP_MATERIAL_PREFIX)) return null
  const rest = type.slice(APP_MATERIAL_PREFIX.length)
  const index = rest.indexOf(':')
  if (index <= 0 || index === rest.length - 1) return null
  return { code: rest.slice(0, index), name: rest.slice(index + 1) }
}

/** 应用专属物料：view 决定站点的渲染方式。 */
export interface AppMaterialDefinition extends MaterialDefinition {
  /** 所属应用的规范编码 */
  app: string
  /** 物料名（不含命名空间） */
  name: string
  /** works：该应用的作品列表；composer：应用的真实交互区 */
  view: 'works' | 'composer'
  /** works 视图展示的作品类型；tts 用于语音合成，避免与音乐作品混在一起 */
  kind?: 'image' | 'video' | 'audio' | 'tts'
  /** 作为应用容器的内容块（推荐文案 / 作品列表），不再是可单独拖拽的组件 */
  inline?: boolean
}

// 应用编码历史别名 -> 内置应用规范编码。
const APP_ALIASES: Record<string, string> = {
  chat: 'chat',
  agent: 'chat',
  'ai-chat': 'chat',
  image: 'image',
  'ai-drawing': 'image',
  video: 'video',
  'short-video': 'video',
  music: 'music',
  'music-studio': 'music',
  speech: 'speech',
  audio: 'speech',
  'voice-studio': 'speech',
  digital: 'digital',
  'digital-human': 'digital',
}

export function builtinAppCodeOf(code: string): string {
  return APP_ALIASES[code] || code
}

// 内置应用展示名：装修预览等场景无需额外请求应用市场即可展示名称。
const APP_NAMES: Record<string, string> = {
  chat: 'AI 对话',
  image: 'AI 生图',
  video: 'AI 视频',
  music: '音乐工坊',
  speech: '语音工坊',
  digital: '数字人',
}

export function appDisplayName(code: string): string {
  if (!code) return '应用'
  return APP_NAMES[builtinAppCodeOf(code)] || code
}

/** 应用交互区：由各端按应用编码挂载真实应用视图，JSON 只描述外壳与参数。 */
function composerOf(
  app: string,
  label: string,
  title: string,
  placeholder: string,
  action: string,
  options: string[],
): AppMaterialDefinition {
  return {
    type: appMaterialType(app, 'composer'),
    label,
    group: '应用专属',
    scope: 'app',
    app,
    name: 'composer',
    view: 'composer',
    defaults: () => ({ title, placeholder, action, options: [...options] }),
  }
}

function worksOf(
  app: string,
  label: string,
  title: string,
  kind: 'image' | 'video' | 'audio' | 'tts',
): AppMaterialDefinition {
  return {
    type: appMaterialType(app, 'works'),
    label,
    group: '应用专属',
    scope: 'app',
    app,
    name: 'works',
    view: 'works',
    kind,
    inline: true,
    defaults: () => ({ show: true, title, limit: 8 }),
  }
}

/** 内置应用的专属物料：由前端静态注册表提供，插件应用改由清单 materials 声明。 */
export const BUILTIN_APP_MATERIALS: Record<string, AppMaterialDefinition[]> = {
  chat: [
    composerOf('chat', '对话输入', 'AI 对话', '发消息，Enter 发送', '发送', ['模型']),
  ],
  image: [
    composerOf('image', '生图输入', 'AI 生图', '描述你想要的画面…', '生成图片', ['模型', '风格', '比例']),
    worksOf('image', '我的作品', '我的作品', 'image'),
  ],
  video: [
    composerOf('video', '视频输入', 'AI 视频', '描述视频内容…', '生成视频', ['模型', '时长', '比例']),
    worksOf('video', '我的作品', '我的作品', 'video'),
  ],
  music: [
    composerOf('music', '音乐输入', '音乐工坊', '描述想要的音乐…', '生成音乐', ['模型', '风格', '时长']),
    worksOf('music', '我的作品', '我的作品', 'audio'),
  ],
  speech: [
    composerOf('speech', '配音输入', '语音工坊', '输入要合成的文字…', '开始合成', ['语言', '音色', '格式']),
    worksOf('speech', '我的作品', '我的作品', 'tts'),
  ],
  digital: [
    worksOf('digital', '我的作品', '我的作品', 'video'),
  ],
}

/** 读取某个应用（含历史别名）的专属物料。 */
export function appMaterialsOf(code: string): AppMaterialDefinition[] {
  if (!code) return []
  return BUILTIN_APP_MATERIALS[builtinAppCodeOf(code)] || []
}

/** 按完整物料类型解析应用专属物料定义。 */
export function appMaterialDefinition(type: string): AppMaterialDefinition | undefined {
  const parsed = parseAppMaterialType(type)
  if (!parsed) return undefined
  return appMaterialsOf(parsed.code).find((item) => item.name === parsed.name)
}

let defaultSeq = 0

function defaultBlockId(): string {
  defaultSeq += 1
  return `app-blk-${Date.now().toString(36)}-${defaultSeq}`
}

/** 内置应用的默认界面 JSON：交互区 + 我的作品（作品只作为显示的开关与数量配置）。 */
export function defaultAppUI(code: string, terminal: 'pc' | 'wap' = 'pc'): AppUISchema | null {
  const definitions = BUILTIN_APP_MATERIALS[builtinAppCodeOf(code)]
  if (!definitions?.length) return null
  const blocks: PageBlock[] = definitions
    .filter((item) => !item.terminal || item.terminal === terminal)
    .map((item) => ({ id: defaultBlockId(), type: item.type, props: item.defaults() }))
  return blocks.length ? { version: 1, blocks } : null
}

/** 可作为应用容器内容的物料（推荐文案 / 作品列表），用于容器内容编辑器。 */
export function inlineAppMaterialsOf(code: string, terminal: 'pc' | 'wap' = 'pc'): AppMaterialDefinition[] {
  return appMaterialsOf(code).filter(
    (item) => item.inline && (!item.terminal || item.terminal === terminal),
  )
}

/** 应用容器的交互区区块：容器内容里必须保留，否则应用界面会消失。 */
export function defaultAppComposerBlock(code: string): PageBlock | null {
  const composer = appMaterialsOf(code).find((item) => item.view === 'composer')
  return composer ? { id: defaultBlockId(), type: composer.type, props: composer.defaults() } : null
}

/**
 * 把容器外单独摆放的作品列表并入应用容器的 UI JSON，并丢弃已下线的物料（如旧版推荐文案）。
 */
export function mergeAppMaterialsIntoContainer(
  blocks: PageBlock[],
  code: string,
  terminal: 'pc' | 'wap' = 'pc',
): PageBlock[] {
  if (!code || !blocks?.length) return blocks
  const app = builtinAppCodeOf(code)
  let appView: PageBlock | null = null
  let droppedPublicWorks = false
  const kept: PageBlock[] = []
  const collected: PageBlock[] = []
  for (const block of blocks) {
    if (appView == null && block.type === 'appView') {
      appView = block
      kept.push(block)
      continue
    }
    const parsed = parseAppMaterialType(block.type)
    if (parsed && builtinAppCodeOf(parsed.code) === app) {
      // 容器外的应用物料：作品列表并入容器；已下线的物料（如旧版灵感提示词）直接丢弃。
      const materialDef = appMaterialDefinition(block.type)
      if (materialDef?.inline) collected.push(block)
      continue
    }
    if (block.type === 'masonry') {
      // 应用页不需要公开作品列表：作品统一由容器内的「我的作品」提供。
      droppedPublicWorks = true
    } else kept.push(block)
  }
  if (appView == null) return blocks
  const existing = normalizeAppUI(appView.props?.ui)
  const existingHasComposer =
    existing != null && existing.blocks.some((item) => appMaterialDefinition(item.type)?.view === 'composer')
  const hasLegacyWorksTitle =
    existing != null &&
    existing.blocks.some(
      (item) => appMaterialDefinition(item.type)?.view === 'works' && isLegacyWorksTitle(item.props?.title),
    )
  // 旧页面可能只保存过「交互区 + 推荐文案」，缺少「我的作品」。
  // 用一个迁移标记只补齐一次，之后用户主动删除的作品块不再被加回。
  const viewOf = (block: PageBlock): string => appMaterialDefinition(block.type)?.view || ''
  const migrated = appView.props?.uiMigrated === 2
  const expectedViews: string[] = existing ? inlineAppMaterialsOf(code, terminal).map((item) => item.view) : []
  const presentViews = new Set(existing ? existing.blocks.map(viewOf) : [])
  const missingViews = expectedViews.filter((view) => !presentViews.has(view))
  if (
    existing &&
    existingHasComposer &&
    !collected.length &&
    !droppedPublicWorks &&
    !hasLegacyWorksTitle &&
    (migrated || !missingViews.length)
  ) {
    return blocks
  }
  // 没有容器内容时按默认内容初始化（交互区 + 推荐文案 + 我的作品），
  // 旧页面容器外已配置的同类型区块用其内容替换默认值，保留用户文案。
  const inner: PageBlock[] = []
  if (existing) inner.push(...existing.blocks)
  else {
    const defaults = defaultAppUI(code, terminal)
    if (defaults) inner.push(...defaults.blocks)
  }
  // 已有容器内容但缺少某类内容（推荐文案 / 我的作品）时，一次性补上默认块。
  if (existing && !migrated && missingViews.length) {
    const defaults = defaultAppUI(code, terminal)
    if (defaults) {
      for (const view of missingViews) {
        if (inner.some((item) => viewOf(item) === view)) continue
        const block = defaults.blocks.find((item) => viewOf(item) === view)
        if (block) inner.push({ ...block, id: defaultBlockId() })
      }
    }
  }
  for (const block of collected) {
    const view = appMaterialDefinition(block.type)?.view || ''
    const index = view === '' ? -1 : inner.findIndex((item) => appMaterialDefinition(item.type)?.view === view)
    const cloned: PageBlock = {
      id: block.id || defaultBlockId(),
      type: block.type,
      props: { ...(block.props || {}) },
    }
    if (index >= 0) inner[index] = cloned
    else inner.push(cloned)
  }
  if (!inner.some((item) => appMaterialDefinition(item.type)?.view === 'composer')) {
    const composer = defaultAppComposerBlock(code)
    if (composer) inner.unshift(composer)
  }
  // 作品块统一叫「我的作品」，旧版本默认标题一并纠正。
  const normalized: PageBlock[] = inner.map((item) => {
    if (appMaterialDefinition(item.type)?.view !== 'works') return item
    if (!isLegacyWorksTitle(item.props?.title)) return item
    return { ...item, props: { ...(item.props || {}), title: '我的作品' } }
  })
  const nextView: PageBlock = {
    ...appView,
    props: {
      ...(appView.props || {}),
      code: appView.props?.code || code,
      ui: { version: 1, blocks: normalized },
      uiMigrated: 2,
    },
  }
  return kept.map((block) => (block === appView ? nextView : block))
}

/** 旧版本默认的作品标题，迁移时统一为「我的作品」。 */
function isLegacyWorksTitle(title: unknown): boolean {
  if (typeof title !== 'string') return false
  return ['图片作品', '视频作品', '音乐作品', '配音作品', '我的图片', '我的视频', '我的音乐', '我的配音'].indexOf(title) >= 0
}

/** 校验并规范化应用界面 JSON（来自装修覆盖或插件清单）。 */
export function normalizeAppUI(value: unknown): AppUISchema | null {
  if (!value || typeof value !== 'object') return null
  const raw = (value as { blocks?: unknown }).blocks
  if (!Array.isArray(raw)) return null
  const blocks: PageBlock[] = raw
    .filter((block): block is PageBlock => Boolean(block) && typeof block === 'object' && typeof (block as PageBlock).type === 'string')
    .map((block) => ({
      id: String(block.id || defaultBlockId()),
      type: block.type,
      props: { ...(block.props || {}) },
    }))
  return blocks.length ? { version: 1, blocks } : null
}

/**
 * 解析应用界面 JSON：装修覆盖 > 应用清单默认 > 内置默认。
 * 三者都没有时返回 null，调用方回退到旧的应用视图或占位。
 */
export function resolveAppUI(code: string, override?: unknown, fallback?: unknown): AppUISchema | null {
  return normalizeAppUI(override) || normalizeAppUI(fallback) || defaultAppUI(code)
}

/** 容器内容的默认区块间距（px）：未单独设置时，区块之间保留的基础距离。 */
export const APP_BLOCK_GAP = 12

/**
 * 容器内容区块的上下间距：上方默认 0、下方默认 12，可按区块单独调整。
 * 装修、站点与移动端读取同一份数值，保证三端间距一致。
 */
export function appBlockSpacing(block: PageBlock): { top: number; bottom: number } {
  const props = block.props || {}
  const top = Number(props.gapTop)
  const bottom = Number(props.gapBottom)
  return {
    top: Number.isFinite(top) ? top : 0,
    bottom: Number.isFinite(bottom) ? bottom : APP_BLOCK_GAP,
  }
}

/**
 * 新建应用装修页的默认区块：只有应用容器，推荐文案等内容作为容器内容随 UI JSON 一起保存。
 */
export function defaultAppPageBlocks(code: string, terminal: 'pc' | 'wap' = 'pc'): PageBlock[] {
  if (!code) return []
  const ui = defaultAppUI(code, terminal)
  const props: Record<string, unknown> = { code }
  if (ui) props.ui = ui
  return [{ id: defaultBlockId(), type: 'appView', props }]
}
