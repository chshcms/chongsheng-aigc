import { getSiteCode, getTenantCode, getToken, isPlatform, isSite, portalAudience } from '@cs/shared'
import { ApiError, request } from './http'
import type { PageResult } from './types'

export interface AIModelParamOption {
  value: string
  label?: string
  /** 特征描述 */
  description?: string
  age?: string
  gender?: string
  language?: string
  tags?: string[]
}

export interface AIModelParam {
  key: string
  name: string
  /** 控件类型：select / number / text */
  type?: string
  options?: string[]
  /** 带描述的选项（如音色），存在时创作端展示名称与属性 */
  items?: AIModelParamOption[]
  default?: string
  unit?: string
  /** 该参数是否支持「自动」：关闭后创作端不展示自动选项 */
  autoSupported?: boolean
}

export interface AIModelPriceTier {
  costPrice: number
  inboundPrice: number
  retailPrice: number
  suggestPrice: number
}

export interface AIModelPrice {
  /** 参数组合条件，如 { resolution: '1080p', duration: '10' }；为空表示默认价目 */
  match: Record<string, string>
  unit?: string
  costPrice: number
  inboundPrice: number
  retailPrice: number
  suggestPrice: number
  /** 输入价格：按输入类型分别配置，未配置的类型不计算输入费用 */
  inputText?: AIModelPriceTier
  inputImage?: AIModelPriceTier
  inputVideo?: AIModelPriceTier
  inputAudio?: AIModelPriceTier
}

export interface AIModelSpec {
  key: string
  name: string
  capability: string
  unit: string
  spec?: string
  default?: boolean
  /** 模型标签：如 New、热门、优惠、超值，用于客户端模型选择展示 */
  badge?: string
  /** 模型级请求地址：完整 URL 或相对厂商根地址的路径，留空使用适配器默认 */
  endpoint?: string
  /** 模型级专属请求参数，请求时合并到厂商请求体 */
  params?: Record<string, unknown>
  /** 权重：同能力模型的排序与默认优先级，越大越优先 */
  weight?: number
  /** 支持的输入文件类型：text / image / video / audio / file */
  inputTypes?: string[]
  /** 支持的输出文件类型：text / image / video / audio / file */
  outputTypes?: string[]
  /** 按输入文件类型的限制：text 为最大字数，其余为可上传数量 */
  inputLimits?: Record<string, number>
  /** 模型参数定义，参数值可作为价目组合维度 */
  paramDefs?: AIModelParam[]
  /** 按参数组合配置的价目 */
  prices?: AIModelPrice[]
}

export interface AICatalogItem {
  providerKey: string
  name: string
  adapter: string
  defaultBaseUrl: string
  logo: string
  capabilities: string[]
  byokSupported: boolean
  notes: string
  models: AIModelSpec[]
  enabled: boolean
  catalogVersion: string
  overridden: boolean
}

export interface SaveCatalogPayload {
  providerKey: string
  name: string
  defaultBaseUrl: string
  logo?: string
  capabilities: string[]
  notes?: string
  models?: AIModelSpec[]
  enabled?: boolean
}

/** 厂商 API Key 条目：可按能力启用，权重越大越优先。 */
export interface AIProviderKey {
  id: string
  name: string
  apiKeyMasked: string
  hasApiKey: boolean
  capabilities: string[]
  weight: number
  enabled: boolean
}

/** 保存密钥条目；apiKey 留空表示保留已保存的密钥。 */
export interface AIProviderKeyInput {
  id?: string
  name?: string
  apiKey?: string
  capabilities?: string[]
  weight?: number
  enabled?: boolean
}

export interface AIProvider {
  id: string
  providerKey: string
  name: string
  adapter: string
  logo: string
  baseUrl: string
  apiKeyMasked: string
  hasApiKey: boolean
  keys: AIProviderKey[]
  capabilities: string[]
  models: AIModelSpec[]
  enabled: boolean
  scope: string
  createdAt: string
  updatedAt: string
}

export interface AIAccess {
  aiMode: string
  byokEditable: boolean
  providerCount: number
  capabilities: string[]
  platformProviders: AIProvider[]
  tenantProviders: AIProvider[]
}

export interface SaveProviderPayload {
  providerKey: string
  baseUrl?: string
  apiKey?: string
  keys?: AIProviderKeyInput[]
  enabled?: boolean
  models?: AIModelSpec[]
}

export interface AIChatMessage {
  role: string
  content: string
  /** 图片附件（data URL 或公网地址），供视觉模型理解 */
  images?: string[]
}

export interface AIConversation {
  id: string
  title: string
  model: string
  messageCount: number
  pinned: boolean
  createdAt: string
  updatedAt: string
}

export interface AIMessage {
  id: string
  conversationId: string
  role: string
  content: string
  reasoning: string
  citations?: AICitation[]
  tokensIn: number
  tokensOut: number
  latencyMs: number
  status: string
  createdAt: string
}

export interface AICitation {
  index: number
  chunkId: string
  docId: string
  docTitle: string
  content: string
  score: number
}

export interface AIPromptTemplate {
  id: string
  key: string
  name: string
  content: string
  enabled: boolean
  inherited: boolean
  variables: string[]
  createdAt: string
  updatedAt: string
}

export interface SavePromptPayload {
  id?: string
  key: string
  name: string
  content: string
  variables?: string[]
  enabled?: boolean
}

export interface AIModerationRule {
  id: string
  keyword: string
  level: string
  scene: string
  enabled: boolean
  createdAt: string
}

export interface SaveModerationPayload {
  id?: string
  keyword: string
  scene?: string
  enabled?: boolean
}

export interface AIUsageLog {
  id: string
  capability: string
  scene: string
  provider: string
  model: string
  userType: string
  userId: string
  nickname?: string
  phone?: string
  email?: string
  quantity: number
  unit: string
  tokensIn: number
  tokensOut: number
  costAmount: number
  retailAmount: number
  currency: string
  latencyMs: number
  requestId: string
  /** 上游异步任务 ID，用于追溯厂商侧任务。 */
  upstreamJobId?: string
  requestJson?: string
  responseJson?: string
  status?: string
  errorMsg?: string
  tenantId?: string
  tenantCode?: string
  tenantName?: string
  createdAt: string
}

export interface AIUsageLogStats {
  count: number
  tokensIn: number
  tokensOut: number
  retailAmount: number
  costAmount: number
  lastAt?: string | null
}

export interface AIAsset {
  id: string
  kind: string
  userType?: string
  userId?: string
  userName?: string
  fileId: string
  url: string
  thumbUrl: string
  width: number
  height: number
  durationMs: number
  sizeBytes: number
  mime: string
  source: string
  taskId: string
  moderationStatus: string
  // 是否在站点作品列表公开，可在后台资产列表切换。
  public: boolean
  meta: Record<string, unknown>
  createdAt: string
  // 详情接口返回：是否当前登录用户本人的资产（列表接口不返回）。
  mine?: boolean
}

export interface AITask {
  id: string
  capability: string
  scene: string
  provider: string
  model: string
  status: string
  progress: number
  userId?: string
  userType?: string
  nickname?: string
  phone?: string
  email?: string
  errorCode?: string
  errorMsg?: string
  params: Record<string, unknown>
  result: Record<string, unknown>
  assets: AIAsset[]
  requestId: string
  /** 上游异步任务 ID，用于追溯厂商侧任务。 */
  upstreamJobId?: string
  createdAt: string
  updatedAt: string
}

export interface AITaskLog {
  id: string
  status: string
  errorMsg?: string
  provider: string
  model: string
  requestId: string
  upstreamJobId?: string
  latencyMs?: number
  requestJson: string
  responseJson: string
  createdAt: string
}

export interface PlatformTaskDetail extends Omit<AITask, 'params' | 'result' | 'assets'> {
  tenantName?: string
  params?: Record<string, unknown>
  result?: Record<string, unknown>
  logs: AITaskLog[]
}

export interface GenerateImagePayload {
  prompt: string
  providerKey?: string
  model?: string
  size?: string
  scene?: string
  requestId?: string
  n?: number
  webhookUrl?: string
  /** 输出格式：gif 表示生成动图，仅支持动图的模型（如 gpt-image-2.6-flare）生效 */
  outputFormat?: 'gif' | 'png'
  /** 参考图：data URL 或公网图片地址，用于参考生图/改图 */
  refImage?: string
  /** 参考图列表：支持多图参考生图 */
  refImages?: string[]
}

export interface VideoPayload {
  prompt: string
  providerKey?: string
  model?: string
  size?: string
  duration?: number
  /** 参考图片（data URL 或公网地址），用于参考生视频 */
  refImages?: string[]
  /** 参考视频（data URL 或公网地址），用于参考生视频 */
  refVideos?: string[]
  /** 参考音频（data URL 或公网地址），用于参考生视频 */
  refAudios?: string[]
  /** 参考视频时长（秒），用于按秒计算输入费用 */
  refVideoDurations?: number[]
  /** 参考音频时长（秒），用于按秒计算输入费用 */
  refAudioDurations?: number[]
  scene?: string
  requestId?: string
  webhookUrl?: string
}

export interface DigitalHumanPayload {
  /** 驱动文本；未上传音频时由服务端先合成语音再驱动口型 */
  prompt?: string
  /** 人物形象图片：data URL 或公网地址，必填 */
  image: string
  /** 驱动音频：data URL 或公网地址；为空时按文本驱动 */
  audio?: string
  /** 文本驱动时用于合成驱动音频的音色 */
  voice?: string
  /** 清晰度档位：fast / standard / 2k / 4k */
  mode?: string
  /** 驱动音频时长（秒），用于按秒计费 */
  duration?: number
  providerKey?: string
  model?: string
  scene?: string
  requestId?: string
  webhookUrl?: string
}

export interface SpeechPayload {
  text: string
  voice?: string
  format?: string
  providerKey?: string
  model?: string
  scene?: string
  requestId?: string
  speed?: number
  pitch?: number
  instructions?: string[]
  instruction?: string
  dialect?: string
  emotion?: string
  role?: string
  tone?: string
  sessionId?: string
}

export interface TranscriptionResult {
  text: string
  duration: number
  provider: string
  model: string
}

export interface MusicPayload {
  prompt: string
  style?: string
  duration?: number
  /** true 生成纯音乐，false（默认）按提示词生成歌曲 */
  instrumental?: boolean
  providerKey?: string
  model?: string
  scene?: string
  requestId?: string
}

export interface AutoCreatePayload {
  prompt: string
  /** 图片附件（data URL），是否作为参考图由后台根据输入判断 */
  images?: string[]
  /** 参考视频（data URL），上传后按参考生视频处理 */
  videos?: string[]
  /** 参考音频（data URL），上传后按参考生视频处理 */
  audios?: string[]
  scene?: string
  requestId?: string
}

// 流式自动创作：在自动创作入参基础上支持沿用会话与指定对话模型。
export interface AutoCreateStreamPayload extends AutoCreatePayload {
  conversationId?: string
  providerKey?: string
  model?: string
}

export interface AutoCreateResult {
  kind: 'chat' | 'image' | 'video' | 'music' | 'speech'
  /** 对话结果 */
  text?: string
  /** 音乐/语音结果 */
  asset?: AIAsset
  /** 图片/视频任务，需要继续轮询 */
  task?: AITask
}

export interface ChatStreamPayload {
  conversationId?: string
  providerKey?: string
  model?: string
  scene?: string
  temperature?: number
  maxTokens?: number
  messages: AIChatMessage[]
}

export interface ChatStreamHandlers {
  onStart?: (data: { conversationId: string; messageId: string; provider: string; model: string }) => void
  onDelta?: (delta: string) => void
  onReasoning?: (delta: string) => void
  onUsage?: (usage: { promptTokens: number; completionTokens: number; cachedTokens: number }) => void
  onDone?: (data: { finishReason: string; messageId: string }) => void
  /** Agent 模式：后台判断出的能力类型 */
  onDecision?: (data: { kind: string }) => void
  /** Agent 模式：非对话能力的最终结果（任务或资产） */
  onResult?: (data: AutoCreateResult) => void
}

export const aiApi = {
  catalog(capability?: string) {
    return request<AICatalogItem[]>({ url: '/ai/catalog', params: { capability } })
  },
  platformCatalog(capability?: string) {
    return request<AICatalogItem[]>({ url: '/platform/ai/catalog', params: { capability } })
  },
  createPlatformCatalog(payload: SaveCatalogPayload) {
    return request<AICatalogItem>({ url: '/platform/ai/catalog', method: 'POST', data: payload })
  },
  updatePlatformCatalog(providerKey: string, payload: SaveCatalogPayload) {
    return request<AICatalogItem>({ url: `/platform/ai/catalog/${providerKey}`, method: 'PUT', data: payload })
  },
  deletePlatformCatalog(providerKey: string) {
    return request<null>({ url: `/platform/ai/catalog/${providerKey}`, method: 'DELETE' })
  },
  platformProviders() {
    return request<AIProvider[]>({ url: '/platform/ai/providers' })
  },
  savePlatformProvider(payload: SaveProviderPayload) {
    return request<AIProvider>({ url: '/platform/ai/providers', method: 'POST', data: payload })
  },
  access() {
    return request<AIAccess>({ url: '/admin/ai/access' })
  },
  tenantProviders() {
    return request<AIProvider[]>({ url: '/admin/ai/providers' })
  },
  saveTenantProvider(payload: SaveProviderPayload) {
    return request<AIProvider>({ url: '/admin/ai/providers', method: 'PUT', data: payload })
  },
  prompts() {
    return request<AIPromptTemplate[]>({ url: '/admin/ai/prompts' })
  },
  savePrompt(payload: SavePromptPayload) {
    return request<AIPromptTemplate>({ url: '/admin/ai/prompts', method: 'POST', data: payload })
  },
  deletePrompt(id: string) {
    return request<null>({ url: `/admin/ai/prompts/${id}`, method: 'DELETE' })
  },
  moderationRules() {
    return request<AIModerationRule[]>({ url: '/admin/ai/moderation-rules' })
  },
  saveModerationRule(payload: SaveModerationPayload) {
    return request<AIModerationRule>({ url: '/admin/ai/moderation-rules', method: 'POST', data: payload })
  },
  deleteModerationRule(id: string) {
    return request<null>({ url: `/admin/ai/moderation-rules/${id}`, method: 'DELETE' })
  },
  conversations(params: { page?: number; pageSize?: number } = {}) {
    return request<PageResult<AIConversation>>({ url: '/admin/ai/conversations', params })
  },
  messages(id: string, params: { page?: number; pageSize?: number } = {}) {
    return request<PageResult<AIMessage>>({ url: `/admin/ai/conversations/${id}/messages`, params })
  },
  deleteConversation(id: string) {
    return request<null>({ url: `/admin/ai/conversations/${id}`, method: 'DELETE' })
  },
  tasks(params: { page?: number; pageSize?: number; status?: string; capability?: string } = {}) {
    return request<PageResult<AITask>>({ url: '/admin/ai/tasks', params })
  },
  assets(params: { page?: number; pageSize?: number; kind?: string; userType?: string; userId?: string; keyword?: string; public?: string } = {}) {
    return request<PageResult<AIAsset>>({ url: '/admin/ai/assets', params })
  },
  // 切换资产公开状态：隐藏后站点作品列表不再展示。
  setAssetPublic(id: string, publicValue: boolean) {
    return request<null>({ url: `/admin/ai/assets/${id}/public`, method: 'PATCH', data: { public: publicValue } })
  },
  // 软删除资产：仅从列表移除，文件与原记录保留。
  deleteAsset(id: string) {
    return request<null>({ url: `/admin/ai/assets/${id}`, method: 'DELETE' })
  },
  usageLogs(
    params: {
      page?: number
      pageSize?: number
      capability?: string
      provider?: string
      userType?: string
      userId?: string
      keyword?: string
      status?: string
    } = {},
  ) {
    return request<PageResult<AIUsageLog>>({ url: '/admin/ai/usage-logs', params })
  },
  usageLogStats(params: { capability?: string; provider?: string; userType?: string; userId?: string } = {}) {
    return request<AIUsageLogStats>({ url: '/admin/ai/usage-logs/stats', params })
  },
  // 平台侧查看指定站点的 AI 请求日志。
  platformLogs(
    params: { tenantId?: string; page?: number; pageSize?: number; capability?: string; provider?: string; status?: string; keyword?: string },
  ) {
    return request<PageResult<AIUsageLog>>({ url: '/platform/ai/logs', params })
  },
  platformUsageLogs(
    params: { tenantId: string; page?: number; pageSize?: number; capability?: string; provider?: string; keyword?: string; status?: string },
  ) {
    return request<PageResult<AIUsageLog>>({ url: '/platform/ai/usage-logs', params })
  },
  // 平台侧任务记录：跨站点查询，包含排队、执行中、失败与已完成任务。
  platformTasks(
    params: { tenantId?: string; page?: number; pageSize?: number; status?: string; capability?: string } = {},
  ) {
    return request<PageResult<AITask & { tenantName?: string }>>({ url: '/platform/ai/tasks', params })
  },
  // 平台侧任务详情：附带该任务关联 AI 日志里的上游原始请求与返回。
  platformTaskDetail(id: string) {
    return request<PlatformTaskDetail>({ url: `/platform/ai/tasks/${id}` })
  },
  generateImage(payload: GenerateImagePayload) {
    return request<AITask>({ url: '/ai/images/generations', method: 'POST', data: payload })
  },
  getTask(id: string) {
    return request<AITask>({ url: `/ai/tasks/${id}` })
  },
  cancelTask(id: string) {
    return request<AITask>({ url: `/ai/tasks/${id}/cancel`, method: 'POST' })
  },
}

// 站点前台（C 端）创作接口：数据按 C 端用户隔离。
export const clientAiApi = {
  catalog(capability?: string) {
    return request<AICatalogItem[]>({ url: '/client/ai/catalog', params: { capability } })
  },
  conversations(params: { page?: number; pageSize?: number } = {}) {
    return request<PageResult<AIConversation>>({ url: '/client/ai/conversations', params })
  },
  messages(id: string, params: { page?: number; pageSize?: number } = {}) {
    return request<PageResult<AIMessage>>({ url: `/client/ai/conversations/${id}/messages`, params })
  },
  deleteConversation(id: string) {
    return request<null>({ url: `/client/ai/conversations/${id}`, method: 'DELETE' })
  },
  tasks(params: { page?: number; pageSize?: number; status?: string; capability?: string } = {}) {
    return request<PageResult<AITask>>({ url: '/client/ai/tasks', params })
  },
  assets(params: { page?: number; pageSize?: number; kind?: string } = {}) {
    return request<PageResult<AIAsset>>({ url: '/client/ai/assets', params })
  },
  deleteAsset(id: string) {
    return request<null>({ url: `/client/ai/assets/${id}`, method: 'DELETE' })
  },
  // 资产详情：本人资产或公开作品，详情页只带 id 跳转，其余信息由接口返回。
  assetDetail(id: string) {
    return request<AIAsset>({ url: `/client/ai/assets/${id}` })
  },
  // 站点公开作品：审核通过的作品，无需登录；page 从 1 开始，配合 limit 分页。
  publicWorks(params: { kind?: string; limit?: number; page?: number } = {}) {
    return request<AIAsset[]>({ url: '/client/site/works', params })
  },
  // 站点装修文案翻译：译文由服务端缓存，同一文案只会翻译一次。
  translate(texts: string[], locale: string) {
    return request<{ translations: string[] }>({
      url: '/client/site/translate',
      method: 'POST',
      data: { texts, locale },
      timeout: 60_000,
    })
  },
  generateImage(payload: GenerateImagePayload) {
    return request<AITask>({ url: '/client/ai/images/generations', method: 'POST', data: payload })
  },
  speech(payload: SpeechPayload) {
    return request<AIAsset>({ url: '/client/ai/audio/speech', method: 'POST', data: payload })
  },
  // 音色试听：服务端按租户全局缓存音频文件，所有 C 端用户共用，不创建用户资产。
  previewSpeech(payload: { text?: string; voice?: string; providerKey?: string; model?: string; speed?: number; pitch?: number; instructions?: string[]; instruction?: string; dialect?: string; emotion?: string; role?: string; tone?: string }) {
    return request<{ url: string }>({ url: '/client/ai/audio/speech/preview', method: 'POST', data: payload })
  },
  transcribe(file: File, options: { language?: string; providerKey?: string; model?: string; scene?: string } = {}) {
    const form = new FormData()
    form.append('file', file)
    if (options.language) form.append('language', options.language)
    if (options.providerKey) form.append('providerKey', options.providerKey)
    if (options.model) form.append('model', options.model)
    form.append('scene', options.scene || 'site.speech.transcribe')
    form.append('requestId', `site-asr-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`)
    return request<TranscriptionResult>({ url: '/client/ai/audio/transcriptions', method: 'POST', data: form })
  },
  music(payload: MusicPayload) {
    // 音乐生成需等待厂商异步任务完成，放宽到 3 分钟。
    return request<AIAsset>({ url: '/client/ai/music/generations', method: 'POST', data: payload, timeout: 180_000 })
  },
  generateVideo(payload: VideoPayload) {
    return request<AITask>({ url: '/client/ai/videos/generations', method: 'POST', data: payload })
  },
  // 数字人：独立能力，上传形象图片后按文本或音频驱动，价格按秒。
  digitalHuman(payload: DigitalHumanPayload) {
    return request<AITask>({ url: '/client/ai/digital-human/generations', method: 'POST', data: payload })
  },
  // 自动创作：能力由后台根据输入内容判断，可能转调耗时较长的音乐/视频能力。
  auto(payload: AutoCreatePayload) {
    return request<AutoCreateResult>({ url: '/client/ai/auto', method: 'POST', data: payload, timeout: 180_000 })
  },
  getTask(id: string) {
    return request<AITask>({ url: `/client/ai/tasks/${id}` })
  },
  cancelTask(id: string) {
    return request<AITask>({ url: `/client/ai/tasks/${id}/cancel`, method: 'POST' })
  },
}

function apiBase(): string {
  const base = (import.meta.env.VITE_API_BASE as string) || '/api/v1'
  return base.replace(/\/$/, '')
}

/**
 * 流式对话：SSE 需要逐帧读取，因此直接使用 fetch，而不是 axios。
 * 契约见 docs/02-backend.md 5.4。
 */
export async function chatStream(
  payload: ChatStreamPayload,
  handlers: ChatStreamHandlers,
  signal?: AbortSignal,
): Promise<void> {
  return streamSSE('ai/chat/completions', payload, handlers, signal)
}

// 站点前台流式对话。
export async function clientChatStream(
  payload: ChatStreamPayload,
  handlers: ChatStreamHandlers,
  signal?: AbortSignal,
): Promise<void> {
  return streamSSE('client/ai/chat/completions', payload, handlers, signal)
}

// 站点前台流式自动创作：先返回能力判断，对话类继续推送增量，生成类推送最终结果。
export async function clientAutoStream(
  payload: AutoCreateStreamPayload,
  handlers: ChatStreamHandlers,
  signal?: AbortSignal,
): Promise<void> {
  return streamSSE('client/ai/auto/stream', payload, handlers, signal)
}

async function streamSSE(
  path: string,
  payload: unknown,
  handlers: ChatStreamHandlers,
  signal?: AbortSignal,
): Promise<void> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    'X-Client': portalAudience,
  }
  const token = getToken()
  if (token) headers.Authorization = `Bearer ${token}`
  if (isSite) headers['X-Site-Code'] = getSiteCode()
  else if (!isPlatform) headers['X-Tenant-Code'] = getTenantCode()

  const res = await fetch(`${apiBase()}/${path}`, {
    method: 'POST',
    headers,
    body: JSON.stringify(payload),
    signal,
  })

  if (!res.ok || !res.body || !(res.headers.get('content-type') || '').includes('text/event-stream')) {
    let code = res.status || 90000
    let message = `请求失败（${res.status}）`
    try {
      const body = (await res.json()) as { code?: number; message?: string }
      code = body.code ?? code
      message = body.message || message
    } catch {
      /* 非 JSON 响应，保留默认提示 */
    }
    throw new ApiError(code, message)
  }

  const reader = res.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''

  const dispatch = (raw: string) => {
    const lines = raw.split('\n')
    let event = 'message'
    let data = ''
    for (const line of lines) {
      if (line.startsWith('event:')) event = line.slice(6).trim()
      else if (line.startsWith('data:')) data += line.slice(5).trim()
    }
    if (!data) return
    let parsed: Record<string, unknown>
    try {
      parsed = JSON.parse(data) as Record<string, unknown>
    } catch {
      return
    }
    switch (event) {
      case 'message.start':
        handlers.onStart?.(parsed as never)
        break
      case 'message.delta':
        handlers.onDelta?.(String(parsed.delta ?? ''))
        break
      case 'reasoning.delta':
        handlers.onReasoning?.(String(parsed.delta ?? ''))
        break
      case 'usage':
        handlers.onUsage?.(parsed as never)
        break
      case 'done':
        handlers.onDone?.(parsed as never)
        break
      case 'agent.decision':
        handlers.onDecision?.(parsed as never)
        break
      case 'agent.result':
        handlers.onResult?.(parsed as never)
        break
      case 'error':
        throw new ApiError(Number(parsed.code ?? 30001), String(parsed.message ?? 'AI 服务异常'))
      default:
        break
    }
  }

  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    buffer += decoder.decode(value, { stream: true })
    let idx = buffer.indexOf('\n\n')
    while (idx >= 0) {
      const frame = buffer.slice(0, idx)
      buffer = buffer.slice(idx + 2)
      if (frame.trim() && !frame.startsWith(':')) {
        dispatch(frame)
      }
      idx = buffer.indexOf('\n\n')
    }
  }
  if (buffer.trim() && !buffer.startsWith(':')) {
    dispatch(buffer)
  }
}
