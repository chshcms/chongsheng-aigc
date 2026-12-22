<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  clientAiApi,
  clientAutoStream,
  clientChatStream,
  type AIAsset,
  type AIModelParam,
  type AIModelPrice,
  type AIModelPriceTier,
  type AITask,
  type AutoCreateResult,
  type DecoBlock,
} from '@cs/api-sdk'
import { getToken } from '@cs/shared'
import { AI_CREATOR_MODES, itemString, propString, shadowStyle } from '@cs/page-schema'
import { t, transText } from '../utils/i18n'
import { MediaPlayer, voicePreview } from '@cs/ui'
import { Loading, VideoPause, VideoPlay } from '@element-plus/icons-vue'

// AI 创作区：在装修区块内直接完成对话、图片、视频、音乐与语音创作。
const props = defineProps<{ block: DecoBlock; boxStyle?: Record<string, string> }>()

const route = useRoute()
const router = useRouter()

type CreatorKind = 'auto' | 'chat' | 'image' | 'video' | 'digital_human' | 'music' | 'speech'

function modeKind(label: string): CreatorKind {
  if (/图片|绘画|图像/.test(label)) return 'image'
  if (/数字人/.test(label)) return 'digital_human'
  if (/视频|短片/.test(label)) return 'video'
  if (/音乐|歌曲/.test(label)) return 'music'
  if (/语音|配音|播报/.test(label)) return 'speech'
  return 'chat'
}

// 列表/按钮间距：装修中配置后覆盖模式标签间距。
const modesGap = computed(() => {
  const style = props.block.props.style
  if (!style || typeof style !== 'object' || Array.isArray(style)) return ''
  const value = Number((style as Record<string, unknown>).gap)
  return Number.isFinite(value) && value > 0 ? `${value}px` : ''
})

// 创作模式是固定能力标签：兼容旧数据（对象数组）与新数据（字符串数组）。
const modes = computed(() => {
  const raw = props.block.props.modes
  const list = Array.isArray(raw)
    ? raw
        .map((item) => (typeof item === 'string' ? item : itemString(item as Record<string, unknown>, 'label')))
        .filter(Boolean)
    : []
  // 老装修数据没有保存模式时回退到固定模式，避免标签整块消失。
  return list.length ? list : [...AI_CREATOR_MODES]
})

// 空字符串表示 Agent 模式：不预先判断能力，由后台根据输入内容自动调用。
const activeMode = ref('')
const kind = computed<CreatorKind>(() => (activeMode.value ? modeKind(activeMode.value) : 'auto'))


const title = computed(() => propString(props.block, 'title') || t('ai.title'))
// 输入框占位：Agent 模式使用装修里配置的提示文案，选中具体能力后按能力展示对应提示。
const placeholder = computed(() => {
  if (kind.value === 'auto') return propString(props.block, 'placeholder') || t('ai.placeholder.auto')
  if (kind.value === 'digital_human' && digitalHumanDrive.value === 'audio') {
    return t('ai.placeholder.digital_human_audio')
  }
  return t(`ai.placeholder.${kind.value}`)
})
const submitText = computed(() => propString(props.block, 'submitText') || t('ai.generate'))
const hint = computed(() => propString(props.block, 'hint'))
// 附件入口默认展示，仅在装修中显式关闭时隐藏。
const showAttach = computed(() => props.block.props.showAttach !== false && props.block.props.showAttach !== 'false')

// 附件：文本类读取正文随提示词提交；图片、视频、音频转与 data URL 作为参考素材。
interface CreatorAttachment {
  id: string
  name: string
  kind: 'text' | 'image' | 'video' | 'audio'
  content?: string
  dataUrl?: string
  /** 视频/音频时长（秒），用于按秒计算输入费用 */
  duration?: number
}

const TEXT_FILE = /\.(txt|md|markdown|csv|tsv|json|xml|ya?ml|html?|css|scss|js|jsx|ts|tsx|vue|go|py|java|php|rb|rs|sql|log|ini|conf|toml|env)$/i
const MAX_ATTACH_BYTES = 5 * 1024 * 1024
const MAX_ATTACH_CHARS = 12000
// 图片最长边限制，避免请求体过大。
const MAX_IMAGE_EDGE = 1280
// 参考视频 音频体积限制（百炼要求视频 ≥ 00MB、音频 ≥ 5MB，这里保守限制）。
const MAX_VIDEO_BYTES = 20 * 1024 * 1024
const MAX_AUDIO_BYTES = 10 * 1024 * 1024

const prompt = ref('')
const attachments = ref<CreatorAttachment[]>([])
const busy = ref(false)
const error = ref('')
const progress = ref(0)
const asset = ref<AIAsset | null>(null)
// 生成结果的原图预览地址，非空时展示全屏大图。
const preview = ref('')
const chatMessages = ref<Array<{ role: string; content: string; images?: string[] }>>([])
// Agent 模式被判定为对话时隐藏进度条，改用流式文字展示。
const agentChatStream = ref(false)
const conversationId = ref('')
let controller: AbortController | null = null

// 按能力区分的提交参数：支持自动的参数默认留空交给厂商决定。
const imageSize = ref('')
const imageRatio = ref('')
const videoResolution = ref('')
const videoRatio = ref('')
const videoDuration = ref<number | ''>('')
// 数字人：形象图片 + 文本/音频驱动，清晰度决定单价档位。
const digitalHumanDrive = ref<'text' | 'audio'>('text')
const digitalHumanMode = ref('standard')
const musicStyle = ref('流行')
const musicType = ref<'song' | 'instrumental'>('song')
const musicDuration = ref(0)
const speechVoice = ref('alloy')
// 数字人文本驱动：复用语音合成目录的音色，提交时一并传给后台合成驱动音频。
const digitalHumanVoice = ref('')
const fileEl = ref<HTMLInputElement | null>(null)

// 参数选项：优先取所选模型的参数定义，未配置时使用内置默认项。
const IMAGE_TIERS = ['1K', '2K', '4K']
const IMAGE_RATIOS = ['1:1', '3:4', '4:3', '16:9', '9:16', '2:3', '3:2']
const VIDEO_RESOLUTIONS = ['480p', '720p', '1080p', '4K']
const VIDEO_RATIOS = ['16:9', '9:16', '1:1']
const VIDEO_DURATIONS = [5, 10]
const digitalHumanModes = computed(() => [
  { value: 'fast', label: t('ai.modeFast') },
  { value: 'standard', label: t('ai.modeStandard') },
  { value: '2k', label: '2K' },
  { value: '4k', label: '4K' },
])
const digitalHumanDrives = computed(() => [
  { value: 'text' as const, label: t('ai.driveText') },
  { value: 'audio' as const, label: t('ai.driveAudio') },
])
const VIDEO_RATIO_SIZES: Record<string, string> = {
  '16:9': '960x540',
  '9:16': '540x960',
  '1:1': '720x720',
  '4:3': '960x720',
  '3:4': '720x960',
}
// 不同模型清晰度写法有 720p / 720P 两种，统一按大写查找。
const RESOLUTION_HEIGHTS: Record<string, number> = { '480P': 480, '720P': 720, '1080P': 1080, '4K': 2160 }
function resolutionHeight(value: string): number {
  return RESOLUTION_HEIGHTS[String(value).toUpperCase()] || 0
}
const TIER_HEIGHTS: Record<string, number> = { '1K': 1024, '2K': 2048, '4K': 4096 }
// 同一时间只展开一个参数弹层；根据按钮位置决定向上或向下展开。
const openParam = ref('')
const popPlacement = ref<'up' | 'down'>('up')

function toggleParam(name: string, event?: MouseEvent) {
  if (openParam.value === name) {
    openParam.value = ''
    return
  }
  const el = event?.currentTarget as HTMLElement | undefined
  // 弹层最高约 320px，上方空间不足时改为向下展开。
  popPlacement.value = el && el.getBoundingClientRect().top < 340 ? 'down' : 'up'
  openParam.value = name
}

function closeParam() {
  openParam.value = ''
}

// 不同能力允许的附件类型：音乐、语音不支持附件。
function attachKinds(target: CreatorKind): Array<CreatorAttachment['kind']> {
  if (target === 'auto') return ['image', 'text', 'video', 'audio']
  if (target === 'chat') return ['image', 'text']
  if (target === 'image') return ['image']
  if (target === 'video') return ['image', 'video', 'audio']
  if (target === 'digital_human') return ['image', 'audio']
  return []
}

const supportsAttach = computed(() => attachKinds(kind.value).length > 0)

const attachAccept = computed(() => {
  const kinds = attachKinds(kind.value)
  const parts: string[] = []
  if (kinds.includes('image')) parts.push('image/*')
  if (kinds.includes('video')) parts.push('video/mp4,video/quicktime,.mp4,.mov')
  if (kinds.includes('audio')) parts.push('audio/mpeg,audio/wav,audio/x-wav,.mp3,.wav')
  if (kinds.includes('text')) parts.push('text/*,.txt,.md,.markdown,.csv,.tsv,.json,.xml,.yml,.yaml,.html,.css,.js,.ts,.vue,.go,.py,.java,.sql,.log,.ini,.conf,.toml')
  return parts.join(',')
})

function attachKindLabel(target: CreatorAttachment['kind']): string {
  if (target === 'image') return 'IMG'
  if (target === 'video') return 'VIDEO'
  if (target === 'audio') return 'AUDIO'
  return 'TXT'
}

function attachSizeLimit(target: CreatorAttachment['kind']): number {
  if (target === 'video') return MAX_VIDEO_BYTES
  if (target === 'audio') return MAX_AUDIO_BYTES
  return MAX_ATTACH_BYTES
}

// 依据文件类型与当前能力允许的类型判断附件归类。
function detectAttachKind(file: File, allowed: Array<CreatorAttachment['kind']>): CreatorAttachment['kind'] | '' {
  const isImage = file.type.startsWith('image/')
  const isVideo = /^video\/(mp4|quicktime)$/i.test(file.type) || /\.(mp4|mov)$/i.test(file.name)
  const isAudio = file.type.startsWith('audio/') || /\.(mp3|wav)$/i.test(file.name)
  const isText = TEXT_FILE.test(file.name) || file.type.startsWith('text/')
  if (isImage && allowed.includes('image')) return 'image'
  if (isVideo && allowed.includes('video')) return 'video'
  if (isAudio && allowed.includes('audio')) return 'audio'
  if (isText && allowed.includes('text')) return 'text'
  return ''
}

function removeAttachment(id: string) {
  attachments.value = attachments.value.filter((item) => item.id !== id)
}

// 模型选择：按能力懒加载目录，限 Agent 模式外提交时指定厂商与模型。
interface ModelChoice {
  value: string
  providerName: string
  logo: string
  badge: string
  name: string
  isDefault: boolean
  unit: string
  paramDefs: AIModelParam[]
  prices: AIModelPrice[]
}

const modelCache: Record<string, ModelChoice[]> = {}
const modelSelections = ref<Record<string, string>>({})
const modelChoices = ref<ModelChoice[]>([])
const modelLoading = ref(false)
let modelSeq = 0

// 创作模式与后端能力的对应关系：语音对应 tts，Agent 不做模型选择。
function capabilityOf(target: CreatorKind): string {
  if (target === 'auto') return ''
  if (target === 'speech') return 'tts'
  return target
}

function ensureModelSelected(capability: string, choices: ModelChoice[]) {
  const current = modelSelections.value[capability]
  const valid = current && choices.some((item) => item.value === current)
  const next = valid ? current : choices.find((item) => item.isDefault)?.value || choices[0]?.value || ''
  modelSelections.value = { ...modelSelections.value, [capability]: next }
}

async function loadModels(target: CreatorKind) {
  const capability = capabilityOf(target)
  const seq = ++modelSeq
  if (!capability) {
    modelChoices.value = []
    modelLoading.value = false
    return
  }
  const cached = modelCache[capability]
  if (cached) {
    modelChoices.value = cached
    ensureModelSelected(capability, cached)
    return
  }
  modelChoices.value = []
  modelLoading.value = true
  try {
    const catalog = await clientAiApi.catalog(capability)
    const choices: ModelChoice[] = []
    for (const provider of catalog) {
      for (const model of provider.models || []) {
        choices.push({
          value: `${provider.providerKey}::${model.key}`,
          providerName: provider.name,
          logo: provider.logo || '',
          badge: model.badge || '',
          name: model.name || model.key,
          isDefault: model.default === true,
          unit: model.unit || '',
          paramDefs: model.paramDefs || [],
          prices: model.prices || [],
        })
      }
    }
    modelCache[capability] = choices
    // 快速切换能力时只应用最后一次请求的结果。
    if (seq !== modelSeq || capabilityOf(kind.value) !== capability) return
    modelChoices.value = choices
    ensureModelSelected(capability, choices)
  } catch {
    if (seq === modelSeq) modelChoices.value = []
  } finally {
    if (seq === modelSeq) modelLoading.value = false
  }
}

const modelValue = computed(() => {
  const capability = capabilityOf(kind.value)
  return capability ? modelSelections.value[capability] || '' : ''
})

const modelLabel = computed(() => {
  const hit = modelChoices.value.find((item) => item.value === modelValue.value)
  return hit ? hit.name : t('ai.modelDefault')
})

// 当前模型所属厂商 LOGO，展示在模型选择按钮最前面。
const selectedLogo = computed(() => {
  const hit = modelChoices.value.find((item) => item.value === modelValue.value)
  return hit?.logo || ''
})

// 参数选项优先取所选模型的参数定义，未配置时使用内置默认项。
function selectedModel(): ModelChoice | undefined {
  return modelChoices.value.find((item) => item.value === modelValue.value)
}
// 模型标签配色：按常见营销文案区分，自定义标签回退到主题色。
function badgeClass(badge: string): string {
  if (/new/i.test(badge)) return 'is-new'
  if (badge.includes('热门') || badge.includes('推荐')) return 'is-hot'
  if (badge.includes('优惠') || badge.includes('限时') || badge.includes('折扣')) return 'is-sale'
  if (badge.includes('超值') || badge.includes('旗舰')) return 'is-value'
  return ''
}

function paramDef(key: string): AIModelParam | undefined {
  return selectedModel()?.paramDefs.find((item) => item.key === key)
}
function paramOptions(key: string): string[] {
  return (paramDef(key)?.options || []).filter(Boolean)
}
function autoSupported(key: string): boolean {
  return paramDef(key)?.autoSupported !== false
}
function withAuto<T>(key: string, options: T[], autoOption: T): T[] {
  return autoSupported(key) ? [autoOption, ...options] : options
}

// 档位型模型（如万目 2.7 的 1K/2K）直接按档位出图，比例不参与尺寸组合。
const imageTierOnly = computed(() => {
  const options = paramOptions('size')
  return options.length > 0 && !options.some((value) => /\d+\s*[x*]\s*\d+/i.test(value))
})

const imageSizeOptions = computed(() => {
  const options = paramOptions('size')
  const base = (options.length ? options : IMAGE_TIERS).map((value) => ({ label: value, value }))
  return withAuto('size', base, { label: t('ai.autoDuration'), value: '' })
})
const imageRatioOptions = computed(() => {
  const options = paramOptions('ratio')
  const base = (options.length ? options : IMAGE_RATIOS).map((value) => ({ label: value, value }))
  return withAuto('ratio', base, { label: t('ai.autoDuration'), value: '' })
})
const videoResolutionOptions = computed(() => {
  const options = paramOptions('resolution')
  const base = (options.length ? options : VIDEO_RESOLUTIONS).map((value) => ({ label: value, value }))
  return withAuto('resolution', base, { label: t('ai.autoDuration'), value: '' })
})
const videoRatioOptions = computed(() => {
  const options = paramOptions('ratio')
  const base = (options.length ? options : VIDEO_RATIOS).map((value) => ({
    label: value,
    value,
    size: VIDEO_RATIO_SIZES[value] || '960x540',
  }))
  return withAuto('ratio', base, { label: t('ai.autoDuration'), value: '', size: '' })
})
const videoDurationOptions = computed<Array<{ label: string; value: number | '' }>>(() => {
  const options = paramOptions('duration')
    .map(Number)
    .filter((value) => Number.isFinite(value) && value > 0)
  const base = (options.length ? options : VIDEO_DURATIONS).map((value) => ({
    label: `${value}s`,
    value,
  }))
  return withAuto<{ label: string; value: number | '' }>('duration', base, { label: t('ai.autoDuration'), value: '' })
})
const musicStyleOptions = computed(() => {
  const options = paramOptions('style')
  return options.length ? options : MUSIC_STYLES
})
const musicDurationOptions = computed(() => {
  const options = paramOptions('duration')
    .map(Number)
    .filter((value) => Number.isFinite(value) && value > 0)
  const base = (options.length ? options : MUSIC_DURATIONS).map((value) => ({
    value,
    label: t('music.seconds').replace('{n}', String(value)),
  }))
  return autoSupported('duration') ? [{ value: 0, label: t('ai.autoDuration') }, ...base] : base
})
const voiceOptions = computed<
  Array<{ value: string; label: string; description?: string; age?: string; gender?: string; language?: string; tags?: string[] }>
>(() => {
  const items = paramDef('voice')?.items || []
  if (items.length) {
    return items.map((item) => ({ ...item, label: item.label || item.value }))
  }
  const options = paramOptions('voice')
  return (options.length ? options : VOICES).map((value) => ({ value, label: value }))
})

type VoiceOption = { value: string; label: string; description?: string; age?: string; gender?: string; language?: string; tags?: string[] }

// 数字人文本驱动的音色来自语音合成（tts）目录，与 WAP 端一致；仅进入数字人能力时加载。
const ttsVoiceOptions = ref<VoiceOption[]>([])
const ttsPreviewModel = ref<{ providerKey?: string; model?: string }>({})
let ttsVoicesLoaded = false

async function loadTtsVoices() {
  if (ttsVoicesLoaded) return
  ttsVoicesLoaded = true
  try {
    const catalog = await clientAiApi.catalog('tts')
    let fallback: { providerKey: string; spec: { key: string; default?: boolean; paramDefs?: AIModelParam[] } } | null = null
    let picked: { providerKey: string; spec: { key: string; default?: boolean; paramDefs?: AIModelParam[] } } | null = null
    for (const provider of catalog) {
      for (const spec of provider.models || []) {
        const param = (spec.paramDefs || []).find((item) => item.key === 'voice')
        if (!param || !((param.items || []).length || (param.options || []).length)) continue
        const hit = { providerKey: provider.providerKey, spec }
        if (!fallback) fallback = hit
        if (spec.default) {
          picked = hit
          break
        }
      }
      if (picked) break
    }
    const target = picked || fallback
    if (!target) return
    const param = (target.spec.paramDefs || []).find((item) => item.key === 'voice')
    const items: VoiceOption[] = (param?.items || []).map((item) => ({
      value: item.value,
      label: item.label || item.value,
      description: item.description || '',
      age: item.age || '',
      gender: item.gender || '',
      language: item.language || '',
      tags: item.tags || [],
    }))
    if (!items.length) {
      for (const value of param?.options || []) items.push({ value, label: value })
    }
    ttsVoiceOptions.value = items
    ttsPreviewModel.value = { providerKey: target.providerKey, model: target.spec.key }
    if (!digitalHumanVoice.value) digitalHumanVoice.value = items[0]?.value || ''
  } catch {
    // 目录不可用时保持空列表，数字人仍按后端默认音色合成。
  }
}

// 音色参数区：语音创作始终展示，数字人仅在文本驱动时展示。
const showVoiceParam = computed(
  () => kind.value === 'speech' || (kind.value === 'digital_human' && digitalHumanDrive.value === 'text'),
)
const activeVoiceOptions = computed<VoiceOption[]>(() =>
  kind.value === 'digital_human'
    ? ttsVoiceOptions.value.length
      ? ttsVoiceOptions.value
      : voiceOptions.value
    : voiceOptions.value,
)
// 语音与数字人各自维护音色，切换能力时互不覆盖。
const activeVoice = computed<string>({
  get: () => (kind.value === 'digital_human' ? digitalHumanVoice.value : speechVoice.value),
  set: (value: string) => {
    if (kind.value === 'digital_human') digitalHumanVoice.value = value
    else speechVoice.value = value
  },
})

// 试听使用当前能力对应的语音模型：语音创作取所选模型，数字人取语音合成默认模型。
function previewVoice(voice: string) {
  const params = kind.value === 'digital_human' ? ttsPreviewModel.value : modelParams('speech')
  void voicePreview.play(voice, { ...params, text: t('speech.voicePreviewText') })
}

// 数字人清晰度档位：优先使用所选模型配置，未配置时使用内置档位。
const digitalHumanModeOptions = computed(() => {
  const options = paramOptions('mode')
  if (!options.length) return digitalHumanModes.value
  const labels: Record<string, string> = {
    fast: t('ai.modeFast'),
    standard: t('ai.modeStandard'),
    '2k': '2K',
    '4k': '4K',
  }
  return options.map((value) => ({ value: value.toLowerCase(), label: labels[value.toLowerCase()] || value }))
})

// 图片尺寸由清晰度档位与比例组合而成；比例自动时交由厂商默认。
function composeImageSize(): string | undefined {
  if (imageTierOnly.value) return imageSize.value || undefined
  if (!imageRatio.value) return undefined
  const height = TIER_HEIGHTS[imageSize.value] || 1024
  const [width, ratioHeight] = imageRatio.value.split(':').map(Number)
  if (!width || !ratioHeight) return undefined
  return `${Math.round((height * width) / ratioHeight / 2) * 2}x${height}`
}

// 视频尺寸由清晰度与比例组合；清晰度自动时使用比例默认尺寸，
// 只选清晰度时按 16:9 出图，保证所选清晰度与对应组合价生效。
function composeVideoSize(): string | undefined {
  if (!videoRatio.value) {
    const onlyHeight = resolutionHeight(videoResolution.value)
    if (!onlyHeight) return undefined
    return `${Math.round((onlyHeight * 16) / 9 / 2) * 2}x${onlyHeight}`
  }
  const height = resolutionHeight(videoResolution.value)
  if (!height) return VIDEO_RATIO_SIZES[videoRatio.value] || '960x540'
  const [width, ratioHeight] = videoRatio.value.split(':').map(Number)
  if (!width || !ratioHeight) return VIDEO_RATIO_SIZES[videoRatio.value]
  return `${Math.round((height * width) / ratioHeight / 2) * 2}x${height}`
}

// 切换模型后选项可能变化，回退到可用项。
watch([modelValue, kind], () => {
  if (!imageSizeOptions.value.some((item) => item.value === imageSize.value)) {
    imageSize.value = imageSizeOptions.value[0]?.value ?? ''
  }
  if (!imageRatioOptions.value.some((item) => item.value === imageRatio.value)) {
    imageRatio.value = imageRatioOptions.value[0]?.value ?? ''
  }
  if (!videoResolutionOptions.value.some((item) => item.value === videoResolution.value)) {
    videoResolution.value = videoResolutionOptions.value[0]?.value ?? ''
  }
  if (!videoRatioOptions.value.some((item) => item.value === videoRatio.value)) {
    videoRatio.value = videoRatioOptions.value[0]?.value ?? ''
  }
  if (!videoDurationOptions.value.some((item) => item.value === videoDuration.value)) {
    videoDuration.value = videoDurationOptions.value[0]?.value ?? ''
  }
  if (!musicStyleOptions.value.includes(musicStyle.value)) {
    musicStyle.value = musicStyleOptions.value[0] || ''
  }
  if (!musicDurationOptions.value.some((item) => item.value === musicDuration.value)) {
    musicDuration.value = musicDurationOptions.value[0]?.value ?? 0
  }
  if (!voiceOptions.value.some((item) => item.value === speechVoice.value)) {
    speechVoice.value = voiceOptions.value[0]?.value || ''
  }
  if (
    kind.value === 'digital_human' &&
    activeVoiceOptions.value.length &&
    !activeVoiceOptions.value.some((item) => item.value === digitalHumanVoice.value)
  ) {
    digitalHumanVoice.value = activeVoiceOptions.value[0].value
  }
  if (!digitalHumanModeOptions.value.some((item) => item.value === digitalHumanMode.value)) {
    digitalHumanMode.value = digitalHumanModeOptions.value[0]?.value || 'standard'
  }
})

function selectModel(item: ModelChoice) {
  const capability = capabilityOf(kind.value)
  if (capability) modelSelections.value = { ...modelSelections.value, [capability]: item.value }
  closeParam()
}

// 把当前能力选中的模型转成请求参数，未选中时交给后台按默认模型处理。
function modelParams(target: CreatorKind): { providerKey?: string; model?: string } {
  const capability = capabilityOf(target)
  const value = capability ? modelSelections.value[capability] : ''
  if (!value) return {}
  const [providerKey, model] = value.split('::')
  if (!providerKey || !model) return {}
  return { providerKey, model }
}

watch(
  kind,
  (value) => {
    closeParam()
    // 切换能力后移除新能力不支持的附件。
    const allowed = attachKinds(value)
    const kept = attachments.value.filter((item) => allowed.includes(item.kind))
    if (kept.length !== attachments.value.length) attachments.value = kept
    // 数字人文本驱动的音色来自语音合成目录，首次进入时加载。
    if (value === 'digital_human') void loadTtsVoices()
    void loadModels(value)
  },
  // 首次进入也要加载默认能力的模型，否则价格与参数缺失。
  { immediate: true },
)

// 按比例绘制选项图标，自动用虚线方框。
function ratioIconStyle(label: string): Record<string, string> {
  if (label === t('ai.autoDuration')) {
    return { width: '14px', height: '14px', borderStyle: 'dashed' }
  }
  const parts = label.split(':').map(Number)
  if (parts.length !== 2 || !parts[0] || !parts[1]) {
    return { width: '14px', height: '14px' }
  }
  const scale = 16 / Math.max(parts[0], parts[1])
  return {
    width: `${Math.max(9, Math.round(parts[0] * scale))}px`,
    height: `${Math.max(9, Math.round(parts[1] * scale))}px`,
  }
}

const imageSizeLabel = computed(
  () => imageSizeOptions.value.find((item) => item.value === imageSize.value)?.label || t('ai.autoDuration'),
)
const imageRatioLabel = computed(
  () => imageRatioOptions.value.find((item) => item.value === imageRatio.value)?.label || t('ai.autoDuration'),
)
const videoResolutionLabel = computed(
  () => videoResolutionOptions.value.find((item) => item.value === videoResolution.value)?.label || t('ai.autoDuration'),
)
const videoRatioLabel = computed(
  () => videoRatioOptions.value.find((item) => item.value === videoRatio.value)?.label || t('ai.autoDuration'),
)
const speechVoiceLabel = computed(
  () => voiceOptions.value.find((item) => item.value === speechVoice.value)?.label || speechVoice.value,
)
const digitalHumanVoiceLabel = computed(
  () =>
    activeVoiceOptions.value.find((item) => item.value === digitalHumanVoice.value)?.label ||
    digitalHumanVoice.value,
)
const digitalHumanModeLabel = computed(
  () => digitalHumanModeOptions.value.find((item) => item.value === digitalHumanMode.value)?.label || digitalHumanMode.value,
)

// 能力参数合并到一个弹窗：按钮上展示当前参数摘要，模型选择仍独立。
const MUSIC_STYLE_KEYS: Record<string, string> = {
  流行: 'music.stylePop',
  轻音乐: 'music.styleLight',
  摇滚: 'music.styleRock',
  电子: 'music.styleEdm',
  民谣: 'music.styleFolk',
  古风: 'music.styleAncient',
}

function musicStyleLabel(style: string): string {
  const key = MUSIC_STYLE_KEYS[style]
  return key ? t(key) : style
}

const paramSummary = computed(() => {
  switch (kind.value) {
    case 'image':
      return imageTierOnly.value
        ? imageSizeLabel.value
        : `${imageSizeLabel.value} · ${imageRatioLabel.value}`
    case 'video':
      return [
        videoResolutionLabel.value,
        videoRatioLabel.value,
        videoDuration.value === '' ? t('ai.autoDuration') : `${videoDuration.value}s`,
      ].join(' · ')
    case 'digital_human':
      return [
        digitalHumanDrive.value === 'audio' ? t('ai.driveAudio') : t('ai.driveText'),
        ...(digitalHumanDrive.value === 'text' && digitalHumanVoiceLabel.value
          ? [digitalHumanVoiceLabel.value]
          : []),
        digitalHumanModeLabel.value,
      ].join(' · ')
    case 'music':
      return [
        musicType.value === 'song' ? t('ai.song') : t('ai.instrumental'),
        musicStyleLabel(musicStyle.value),
        musicDuration.value === 0 ? t('ai.autoDuration') : `${musicDuration.value}s`,
      ].join(' · ')
    case 'speech':
      return speechVoiceLabel.value
    default:
      return ''
  }
})

// 与后台计费一致的价格规格归一化：图片 1K/2K/4K，视频 480p/720p/1080p/4K。
function sizeVariant(size: string, target: 'image' | 'video'): string {
  const s = size.toUpperCase()
  if (!s) return ''
  if (target === 'video') {
    if (s.includes('4K') || s.includes('2160')) return '4K'
    if (s.includes('1080')) return '1080p'
    if (s.includes('720')) return '720p'
    if (s.includes('480')) return '480p'
    return ''
  }
  if (s.includes('4K') || s.includes('4096') || s.includes('3840')) return '4K'
  if (s.includes('2K') || s.includes('2048')) return '2K'
  if (s.includes('1K') || s.includes('1024')) return '1K'
  const maxDim = Math.max(...s.split(/[X*×]/).map((part) => Number(part) || 0))
  if (maxDim >= 2800) return '4K'
  if (maxDim >= 1500) return '2K'
  return maxDim > 0 ? '1K' : ''
}

// 数字人清晰度档位与后台价目规格保持一致：fast / standard / 2K / 4K。
function digitalHumanVariant(mode: string): string {
  const value = (mode || 'standard').toLowerCase()
  if (value === '2k') return '2K'
  if (value === '4k') return '4K'
  return value
}

// 当前选择对应的计费参数，键与后台结算时注入的参数保持一致。
function priceParams(): Record<string, string> {
  const params: Record<string, string> = {}
  if (kind.value === 'image') {
    const variant = sizeVariant(composeImageSize() || '', 'image')
    if (variant) params.size = variant
  } else if (kind.value === 'video') {
    const variant = sizeVariant(composeVideoSize() || '', 'video')
    if (variant) params.resolution = variant
    if (videoDuration.value !== '') params.duration = String(videoDuration.value)
  } else if (kind.value === 'digital_human') {
    params.mode = digitalHumanVariant(digitalHumanMode.value)
  } else if (kind.value === 'music') {
    if (musicStyle.value) params.style = musicStyle.value
    if (musicDuration.value) params.duration = String(musicDuration.value)
  } else if (kind.value === 'speech' && speechVoice.value) {
    params.voice = speechVoice.value
  }
  return params
}

// 按参数组合匹配价目：命中键越多优先级越高，未命中组合时回落默认价。
const selectedPrice = computed<AIModelPrice | undefined>(() => {
  const prices = selectedModel()?.prices || []
  if (!prices.length) return undefined
  const params = priceParams()
  let best: AIModelPrice | undefined
  let bestScore = -1
  for (const price of prices) {
    const match = price.match || {}
    const keys = Object.keys(match)
    // 分辨率等规格在不同模型里大小写不一致（720p / 720P），统一忽略大小写。
    if (!keys.every((key) => String(params[key] ?? '').toLowerCase() === String(match[key]).toLowerCase())) continue
    if (keys.length > bestScore) {
      best = price
      bestScore = keys.length
    }
  }
  return best
})

// 展示租户零售价；未配置零售价时使用平台建议零售价。
function moneyText(value: number) {
  return Number(value.toFixed(4)).toString()
}

const priceLabel = computed(() => {
  const price = selectedPrice.value
  if (!price) return ''
  const amount = price.retailPrice > 0 ? price.retailPrice : price.suggestPrice
  if (!(amount > 0)) return ''
  const unit = price.unit || selectedModel()?.unit || ''
  const suffix = unit ? ` / ${unit}` : ''
  if (kind.value === 'chat' && price.inputText) {
    const input = price.inputText.retailPrice > 0 ? price.inputText.retailPrice : price.inputText.suggestPrice
    if (input > 0) {
      return t('ai.priceInOut', { input: moneyText(input), output: moneyText(amount), suffix })
    }
  }
  return `¥${moneyText(amount)}${suffix}`
})

// 模型列表里的价格：当前模型按当前参数匹配，其余模型展示最低起价。
function modelPriceText(item: ModelChoice) {
  const prices = item.prices || []
  if (!prices.length) return ''
  let price: AIModelPrice | undefined
  if (item.value === modelValue.value) price = selectedPrice.value
  if (!price) {
    let minAmount = 0
    for (const candidate of prices) {
      const amount = candidate.retailPrice > 0 ? candidate.retailPrice : candidate.suggestPrice
      if (amount > 0 && (minAmount === 0 || amount < minAmount)) {
        minAmount = amount
        price = candidate
      }
    }
  }
  if (!price) return ''
  const amount = price.retailPrice > 0 ? price.retailPrice : price.suggestPrice
  if (!(amount > 0)) return ''
  const unit = price.unit || item.unit || ''
  const suffix = unit ? ` / ${unit}` : ''
  if (kind.value === 'chat' && price.inputText) {
    const input = price.inputText.retailPrice > 0 ? price.inputText.retailPrice : price.inputText.suggestPrice
    if (input > 0) return t('ai.priceInOut', { input: moneyText(input), output: moneyText(amount), suffix })
  }
  return `¥${moneyText(amount)}${suffix}`
}

// 附加参考素材时展示输入价格，口径与结算一致：图片按张，视频 音频按秒。
const inputPriceLabel = computed(() => {
  const price = selectedPrice.value
  if (!price || kind.value === 'auto' || kind.value === 'chat') return ''
  const attached = new Set(attachments.value.map((item) => item.kind))
  const tierPrice = (tier?: AIModelPriceTier) =>
    tier ? (tier.retailPrice > 0 ? tier.retailPrice : tier.suggestPrice) : 0
  const parts: string[] = []
  if (attached.has('image')) {
    const value = tierPrice(price.inputImage)
    if (value > 0) parts.push(t('ai.inputPriceImage', { price: moneyText(value) }))
  }
  if (attached.has('video')) {
    const value = tierPrice(price.inputVideo)
    if (value > 0) parts.push(t('ai.inputPriceSecond', { price: moneyText(value) }))
  }
  if (attached.has('audio')) {
    const value = tierPrice(price.inputAudio)
    if (value > 0) parts.push(t('ai.inputPriceSecond', { price: moneyText(value) }))
  }
  return parts.join(' · ')
})

const MUSIC_STYLES = ['流行', '轻音乐', '摇滚', '电子', '民谣', '古风']
const musicTypeOptions = [
  { value: 'song', label: t('ai.song') },
  { value: 'instrumental', label: t('ai.instrumental') },
] as const
const MUSIC_DURATIONS = [10, 20, 30]
const VOICES = ['alloy', 'echo', 'fable', 'onyx', 'nova', 'shimmer']

const needLogin = computed(() => !getToken())

// 元素级自定义样式：与后台装修预览（DecoBlockView）使用同一套规则。
function es(key: string): Record<string, string | number> {
  const elements = props.block.props.elements
  if (!elements || typeof elements !== 'object' || Array.isArray(elements)) return {}
  const raw = (elements as Record<string, unknown>)[key]
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {}
  const v = raw as Record<string, unknown>
  const css: Record<string, string | number> = {}
  const hasValue = (value: unknown) => value !== undefined && value !== null && value !== ''
  const color = String(v.color ?? '').trim()
  if (color) css.color = color
  const size = Number(v.fontSize)
  if (hasValue(v.fontSize) && Number.isFinite(size) && size >= 0) css.fontSize = `${size}px`
  const background = String(v.background ?? '').trim()
  if (background) css.background = background
  const borderWidth = Number(v.borderWidth)
  if (hasValue(v.borderWidth) && Number.isFinite(borderWidth) && borderWidth >= 0) {
    css.borderWidth = `${borderWidth}px`
    css.borderStyle = 'solid'
  }
  const borderColor = String(v.borderColor ?? '').trim()
  if (borderColor) css.borderColor = borderColor
  const radius = Number(v.radius)
  if (hasValue(v.radius) && Number.isFinite(radius) && radius >= 0) css.borderRadius = `${radius}px`
  const paddingX = Number(v.paddingX)
  if (hasValue(v.paddingX) && Number.isFinite(paddingX) && paddingX >= 0) {
    css.paddingLeft = `${paddingX}px`
    css.paddingRight = `${paddingX}px`
  }
  const paddingY = Number(v.paddingY)
  if (hasValue(v.paddingY) && Number.isFinite(paddingY) && paddingY >= 0) {
    css.paddingTop = `${paddingY}px`
    css.paddingBottom = `${paddingY}px`
  }
  const marginTop = Number(v.marginTop)
  if (hasValue(v.marginTop) && Number.isFinite(marginTop) && marginTop >= 0) css.marginTop = `${marginTop}px`
  const marginBottom = Number(v.marginBottom)
  if (hasValue(v.marginBottom) && Number.isFinite(marginBottom) && marginBottom >= 0) css.marginBottom = `${marginBottom}px`
  const marginLeft = Number(v.marginLeft)
  if (hasValue(v.marginLeft) && Number.isFinite(marginLeft) && marginLeft >= 0) css.marginLeft = `${marginLeft}px`
  const marginRight = Number(v.marginRight)
  if (hasValue(v.marginRight) && Number.isFinite(marginRight) && marginRight >= 0) css.marginRight = `${marginRight}px`
  const align = String(v.align ?? '').trim()
  if (align) css.textAlign = align
  if (v.bold === true) css.fontWeight = 700
  return css
}

function goLogin() {
  router.push({ path: '/login', query: { redirect: route.fullPath } })
}

function selectMode(label: string) {
  if (busy.value) return
  activeMode.value = label
  error.value = ''
  asset.value = null
}

function chooseAttach() {
  if (!supportsAttach.value) return
  fileEl.value?.click()
}

// 读取文件与 data URL（视频、音频不压缩）。
function readAsDataUrl(file: File): Promise<string> {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error('read failed'))
    reader.readAsDataURL(file)
  })
}

// 读取参考视频 音频时长（秒），用于按秒计算输入费用。
function readMediaDuration(dataUrl: string, kind: 'video' | 'audio'): Promise<number | undefined> {
  return new Promise((resolve) => {
    const el = document.createElement(kind)
    el.preload = 'metadata'
    el.onloadedmetadata = () => resolve(Number.isFinite(el.duration) ? el.duration : undefined)
    el.onerror = () => resolve(undefined)
    el.src = dataUrl
  })
}

// 图片压缩与 data URL：超长边缩放到 1280，输出 JPEG，动图 / SVG 保持原样。
async function imageToDataUrl(file: File): Promise<string> {
  const raw = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error('read failed'))
    reader.readAsDataURL(file)
  })
  if (/^image\/(gif|svg)/i.test(file.type)) return raw
  try {
    const img = await new Promise<HTMLImageElement>((resolve, reject) => {
      const el = new Image()
      el.onload = () => resolve(el)
      el.onerror = () => reject(new Error('decode failed'))
      el.src = raw
    })
    const scale = Math.min(1, MAX_IMAGE_EDGE / Math.max(img.width, img.height))
    if (scale >= 1 && raw.length < 1_500_000) return raw
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.round(img.width * scale))
    canvas.height = Math.max(1, Math.round(img.height * scale))
    const ctx = canvas.getContext('2d')
    if (!ctx) return raw
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
    return canvas.toDataURL('image/jpeg', 0.85)
  } catch {
    return raw
  }
}

async function onAttachChange(event: Event) {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files || [])
  input.value = ''
  if (!files.length) return
  const allowed = attachKinds(kind.value)
  const accepted: CreatorAttachment[] = []
  for (const file of files) {
    const type = detectAttachKind(file, allowed)
    if (!type) {
      ElMessage.warning(t('ai.attachUnsupported'))
      continue
    }
    if (file.size > attachSizeLimit(type)) {
      ElMessage.warning(t('ai.attachTooLarge'))
      continue
    }
    try {
      if (type === 'image') {
        accepted.push({ id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`, name: file.name, kind: type, dataUrl: await imageToDataUrl(file) })
        continue
      }
      if (type === 'text') {
        const content = await file.text()
        if (!content.trim()) {
          ElMessage.warning(t('ai.attachEmpty'))
          continue
        }
        if (content.length > MAX_ATTACH_CHARS) {
          ElMessage.info(t('ai.attachTruncated').replace('{n}', String(MAX_ATTACH_CHARS)))
        }
        accepted.push({ id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`, name: file.name, kind: type, content })
        continue
      }
      const dataUrl = await readAsDataUrl(file)
      const duration = type === 'video' || type === 'audio' ? await readMediaDuration(dataUrl, type) : undefined
      accepted.push({ id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`, name: file.name, kind: type, dataUrl, duration })
    } catch {
      ElMessage.error(t('ai.attachEmpty'))
    }
  }
  if (!accepted.length) return
  // 图片创作只支持一张参考图，新选择直接替换旧图。
  if (kind.value === 'image') {
    attachments.value = accepted.slice(0, 1)
    return
  }
  // 数字人：形象图片与驱动音频各一份，新选择替换同类旧附件。
  if (kind.value === 'digital_human') {
    const merged = [...attachments.value]
    for (const item of accepted) {
      const index = merged.findIndex((prev) => prev.kind === item.kind)
      if (index >= 0) merged.splice(index, 1, item)
      else merged.push(item)
    }
    attachments.value = merged.slice(-2)
    return
  }
  attachments.value = [...attachments.value, ...accepted]
}

// 文本附件正文随提示词提交，超出上限时截取，避免请求过大。
function promptWithAttachments(text: string): string {
  const files = attachments.value.filter((item) => item.kind === 'text')
  if (!files.length) return text
  const limit = kind.value === 'chat' || kind.value === 'auto' ? MAX_ATTACH_CHARS : 3000
  const body = files
    .map((file) => `${t('ai.attachRef')}${file.name}\n${(file.content || '').slice(0, limit)}`)
    .join('\n\n')
  return `${text}\n\n${body}`
}

// 将进度统一列 0-100，兼容上游返图 0-1 的情况。
function normalizeProgress(value: number): number {
  if (!Number.isFinite(value) || value <= 0) return 0
  return Math.min(100, Math.round(value <= 1 ? value * 100 : value))
}

// 上游多数生成任务不返回真实进度，按耗时做渐近式预估，越接近结束增长越慢。
let progressTimer: ReturnType<typeof setInterval> | null = null
let progressStartedAt = 0

// 各能力的预估总耗时（秒）：进度按该时长匀速推进到 90%，再缓慢逼近 99%。
const progressEstimate: Record<CreatorKind, number> = {
  auto: 25,
  chat: 20,
  image: 15,
  video: 60,
  digital_human: 60,
  music: 45,
  speech: 8,
}

function startFakeProgress() {
  stopFakeProgress(false)
  progressStartedAt = Date.now()
  progress.value = Math.max(progress.value, 3)
  const total = (progressEstimate[kind.value] || 25) * 1000
  progressTimer = setInterval(() => {
    if (!busy.value) return
    const elapsed = Date.now() - progressStartedAt
    // 预估时间内线性推进，避免前期就冲到很高；超出预估后再缓慢逼近 99%。
    const estimate =
      elapsed <= total
        ? 3 + 87 * (elapsed / total)
        : 90 + 9 * (1 - Math.exp(-(elapsed - total) / (total * 0.8)))
    progress.value = Math.min(99, Math.max(progress.value, estimate))
  }, 500)
}

function stopFakeProgress(success: boolean) {
  if (progressTimer) {
    clearInterval(progressTimer)
    progressTimer = null
  }
  if (success) progress.value = 100
}

const assetIsImage = computed(() => /^image\//i.test(asset.value?.mime || ''))
const assetIsVideo = computed(() => /^video\//i.test(asset.value?.mime || ''))

// 下载生成结果：优先按原文件名保存，跨域受限时退化为新窗口打开。
async function downloadAsset() {
  const url = asset.value?.url
  if (!url) return
  const name = asset.value?.fileId || url.split('?')[0].split('/').pop() || 'file'
  try {
    const res = await fetch(url)
    if (!res.ok) throw new Error('fetch failed')
    const blob = await res.blob()
    const href = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = href
    link.download = name
    link.click()
    URL.revokeObjectURL(href)
  } catch {
    window.open(url, '_blank', 'noopener')
  }
}

async function pollTask(id: string, maxTries: number) {
  for (let i = 0; i < maxTries; i += 1) {
    const current = await clientAiApi.getTask(id)
    progress.value = Math.max(progress.value, Math.min(99, normalizeProgress(current.progress)))
    if (current.status === 'succeeded') {
      asset.value = current.assets?.[0] || null
      if (!asset.value) throw new Error(t('ai.emptyResult'))
      return
    }
    if (current.status === 'failed' || current.status === 'canceled') {
      throw new Error(current.errorMsg || t('ai.failed'))
    }
    await new Promise((resolve) => setTimeout(resolve, 1500))
  }
  throw new Error(t('ai.timeout'))
}

async function runTask(factory: () => Promise<AITask>, maxTries: number) {
  const created = await factory()
  progress.value = Math.max(progress.value, Math.min(99, normalizeProgress(created.progress)))
  await pollTask(created.id, maxTries)
}

async function runChat(text: string, images: string[] = []) {
  chatMessages.value.push({ role: 'user', content: text, images })
  chatMessages.value.push({ role: 'assistant', content: '' })
  // 通过数组下标取响应式代理再累加，直接改原始对象不会触发视图更新，流式内容会攒到最后一次性出现。
  const assistantIndex = chatMessages.value.length - 1
  controller = new AbortController()
  await clientChatStream(
    {
      conversationId: conversationId.value || undefined,
      ...modelParams('chat'),
      messages: chatMessages.value
        .slice(0, -1)
        .filter((msg) => msg.content || msg.images?.length)
        .map((msg) => ({
          role: msg.role,
          content: msg.content,
          ...(msg.images?.length ? { images: msg.images } : {}),
        })),
    },
    {
      onStart: (data) => {
        conversationId.value = data.conversationId
      },
      onDelta: (delta) => {
        const current = chatMessages.value[assistantIndex]
        if (current) current.content += delta
      },
    },
    controller.signal,
  )
}

async function submit() {
  if (needLogin.value) {
    goLogin()
    return
  }
  const value = prompt.value.trim()
  const digitalHuman = kind.value === 'digital_human'
  // 数字人：形象图片必填；音频驱动必须有音频，文本驱动必须有文本。
  const dhImage = digitalHuman ? attachments.value.find((item) => item.kind === 'image') : undefined
  const dhAudio = digitalHuman ? attachments.value.find((item) => item.kind === 'audio') : undefined
  if (digitalHuman) {
    if (!dhImage?.dataUrl) {
      ElMessage.warning(t('digital.msgPortraitRequired'))
      return
    }
    if (digitalHumanDrive.value === 'text' && !value) {
      ElMessage.warning(t('ai.driveTextRequired'))
      return
    }
    if (digitalHumanDrive.value === 'audio' && !dhAudio?.dataUrl) {
      ElMessage.warning(t('digital.msgAudioRequired'))
      return
    }
  } else if (!value) {
    ElMessage.warning(t('ai.promptRequired'))
    return
  }
  if (busy.value) return
  // 按附件类型分发：图片/视频/音频作为参考素材，文本正文拼接到提示词。
  const images = attachments.value
    .filter((item) => item.kind === 'image')
    .map((item) => item.dataUrl || '')
    .filter(Boolean)
  const videos = attachments.value
    .filter((item) => item.kind === 'video')
    .map((item) => item.dataUrl || '')
    .filter(Boolean)
  const audios = attachments.value
    .filter((item) => item.kind === 'audio')
    .map((item) => item.dataUrl || '')
    .filter(Boolean)
  const videoDurations = attachments.value
    .filter((item) => item.kind === 'video' && item.dataUrl)
    .map((item) => item.duration || 0)
  const audioDurations = attachments.value
    .filter((item) => item.kind === 'audio' && item.dataUrl)
    .map((item) => item.duration || 0)

  busy.value = true
  error.value = ''
  asset.value = null
  progress.value = 0
  agentChatStream.value = false
  const text = promptWithAttachments(value)
  // 提交后立即清空输入框与附件，生成结果在下方展示。
  prompt.value = ''
  attachments.value = []
  const requestId = `deco-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
  // 对话不展示进度条，其余能力用预估进度保持反馈。
  if (kind.value !== 'chat') startFakeProgress()
  let succeeded = false

  try {
    switch (kind.value) {
      case 'auto': {
        let decided = ''
        let agentResult: AutoCreateResult | null = null
        let assistantIndex = -1
        controller = new AbortController()
        await clientAutoStream(
          {
            prompt: text,
            images: images.length ? images : undefined,
            videos: videos.length ? videos : undefined,
            audios: audios.length ? audios : undefined,
            scene: 'site.deco',
            requestId,
            conversationId: conversationId.value || undefined,
          },
          {
            onDecision: (data) => {
              decided = data.kind
              // 对话类在决策后立即占位助手消息，随后按增量逐字更新。
              if (decided === 'chat') {
                agentChatStream.value = true
                chatMessages.value.push(
                  { role: 'user', content: value },
                  { role: 'assistant', content: '' },
                )
                assistantIndex = chatMessages.value.length - 1
              }
            },
            onStart: (data) => {
              conversationId.value = data.conversationId
            },
            onDelta: (delta) => {
              const current = chatMessages.value[assistantIndex]
              if (current) current.content += delta
            },
            onResult: (data) => {
              agentResult = data
            },
          },
          controller.signal,
        )
        if (decided === 'chat') {
          if (!chatMessages.value[assistantIndex]?.content) throw new Error(t('ai.emptyResult'))
        } else {
          const result = agentResult as AutoCreateResult | null
          if (!result) throw new Error(t('ai.emptyResult'))
          if (result.kind === 'image' || result.kind === 'video') {
            if (!result.task) throw new Error(t('ai.emptyResult'))
            progress.value = Math.max(progress.value, Math.min(99, normalizeProgress(result.task.progress)))
            await pollTask(result.task.id, result.kind === 'image' ? 60 : 80)
          } else {
            asset.value = result.asset || null
            if (!asset.value) throw new Error(t('ai.emptyResult'))
          }
        }
        break
      }
      case 'image':
        await runTask(
          () => clientAiApi.generateImage({
            prompt: text,
            ...modelParams('image'),
            size: composeImageSize(),
            n: 1,
            refImage: images[0] || undefined,
            scene: 'site.deco',
            requestId,
          }),
          60,
        )
        break
      case 'video':
        await runTask(
          () => clientAiApi.generateVideo({
            prompt: text,
            ...modelParams('video'),
            size: composeVideoSize(),
            duration: videoDuration.value || undefined,
            refImages: images.length ? images : undefined,
            refVideos: videos.length ? videos : undefined,
            refAudios: audios.length ? audios : undefined,
            refVideoDurations: videos.length ? videoDurations : undefined,
            refAudioDurations: audios.length ? audioDurations : undefined,
            scene: 'site.deco',
            requestId,
          }),
          80,
        )
        break
      case 'digital_human':
        await runTask(
          () => clientAiApi.digitalHuman({
            prompt: digitalHumanDrive.value === 'text' ? text : value || undefined,
            image: dhImage?.dataUrl || '',
            audio: digitalHumanDrive.value === 'audio' ? dhAudio?.dataUrl : undefined,
            voice:
              digitalHumanDrive.value === 'text'
                ? digitalHumanVoice.value || undefined
                : undefined,
            mode: digitalHumanMode.value,
            duration:
              digitalHumanDrive.value === 'audio' && dhAudio?.duration
                ? Math.round(dhAudio.duration)
                : undefined,
            ...modelParams('digital_human'),
            scene: 'site.deco',
            requestId,
          }),
          400,
        )
        break
      case 'music':
        asset.value = await clientAiApi.music({
          prompt: text,
          ...modelParams('music'),
          style: musicStyle.value,
          instrumental: musicType.value === 'instrumental',
          duration: musicDuration.value || undefined,
          scene: 'site.deco',
          requestId,
        })
        break
      case 'speech':
        asset.value = await clientAiApi.speech({ text, ...modelParams('speech'), voice: speechVoice.value, format: 'mp3', scene: 'site.deco', requestId })
        break
      default:
        await runChat(text, images)
    }
    succeeded = true
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('ai.failed')
  } finally {
    stopFakeProgress(succeeded)
    busy.value = false
    progress.value = 0
  }
}

function clearResult() {
  asset.value = null
  chatMessages.value = []
  error.value = ''
  prompt.value = ''
  attachments.value = []
}

onMounted(() => {
  document.addEventListener('click', closeParam)
})

onUnmounted(() => {
  document.removeEventListener('click', closeParam)
  stopFakeProgress(false)
  voicePreview.stop()
  controller?.abort()
})
</script>

<template>
  <div class="pv-ai" :style="boxStyle">
    <h2 :style="es('title')">{{ title }}</h2>

    <div class="pv-ai__box" :style="[es('box'), shadowStyle(props.block.props.style)]">
      <div class="pv-ai__modes" :style="{ gap: modesGap || undefined }">
        <span
          class="pv-ai__mode"
          :class="{ 'is-active': !activeMode }"
          :style="es('mode')"
          @click="selectMode('')"
        >{{ t('ai.auto') }}</span>
        <span
          v-for="label in modes"
          :key="label"
          class="pv-ai__mode"
          :class="{ 'is-active': label === activeMode }"
          :style="es('mode')"
          @click="selectMode(label)"
        >{{ transText(label) }}</span>
      </div>

      <!-- 输入框：已选附件显示在文字上方，支持多个且逐个删除 -->
      <div class="pv-ai__input-wrap">
        <div v-if="attachments.length" class="pv-ai__attachments">
          <span v-for="item in attachments" :key="item.id" class="pv-ai__file-chip">
            <img v-if="item.kind === 'image' && item.dataUrl" :src="item.dataUrl" alt="" />
            <span v-else class="pv-ai__file-type">{{ attachKindLabel(item.kind) }}</span>
            <span class="pv-ai__file-name">{{ item.name }}</span>
            <i class="pv-ai__file-del" @click="removeAttachment(item.id)">×</i>
          </span>
        </div>

        <textarea
          v-model="prompt"
          class="pv-ai__input"
          :style="es('placeholder')"
          :placeholder="placeholder"
          rows="3"
          @keydown.enter.exact.prevent="submit"
        />
      </div>

      <div class="pv-ai__footer" :class="{ 'is-pop-down': popPlacement === 'down' }">
        <span
          v-if="showAttach"
          class="pv-ai__attach"
          :class="{ 'is-disabled': !supportsAttach }"
          :style="es('attach')"
          @click="chooseAttach"
        >+ {{ propString(props.block, 'attachText') || t('ai.attach') }}</span>
        <input ref="fileEl" type="file" class="pv-ai__file" :accept="attachAccept" multiple @change="onAttachChange" />
        <!-- 模型选择：除 Agent 模式外都可指定厂商与模型 -->
        <span v-if="kind !== 'auto'" class="pv-ai__field pv-ai__field--model">
          <button
            type="button"
            class="pv-ai__select"
            :class="{ 'is-open': openParam === 'model' }"
            @click.stop="toggleParam('model', $event)"
          >
            <img v-if="selectedLogo" :src="selectedLogo" alt="" class="pv-ai__select-logo" />
            <span v-else class="pv-ai__star">✅</span>
            {{ t('ai.model') }} {{ modelLabel }}
            <i class="pv-ai__caret" />
          </button>
          <div v-if="openParam === 'model'" class="pv-ai__pop is-model" @click.stop>
            <div class="pv-ai__pop-title">{{ t('ai.model') }}</div>
            <div class="pv-ai__pop-list">
              <button
                v-for="item in modelChoices"
                :key="item.value"
                type="button"
                class="pv-ai__model-item"
                :class="{ 'is-active': modelValue === item.value }"
                @click="selectModel(item)"
              >
                <img v-if="item.logo" :src="item.logo" alt="" class="pv-ai__model-logo" />
                <span v-else class="pv-ai__model-logo is-fallback">{{ item.providerName.slice(0, 1) }}</span>
                <span class="pv-ai__model-title">
                  <span class="pv-ai__model-name">{{ item.name }}</span>
                  <span v-if="item.badge" class="pv-ai__model-badge" :class="badgeClass(item.badge)">{{ item.badge }}</span>
                  <span class="pv-ai__model-provider">{{ item.providerName }}</span>
                </span>
                <span v-if="modelPriceText(item)" class="pv-ai__model-price">{{ modelPriceText(item) }}</span>
              </button>
              <p v-if="!modelLoading && !modelChoices.length" class="pv-ai__pop-empty">{{ t('ai.modelEmpty') }}</p>
            </div>
          </div>
        </span>
        <!-- 能力参数合并为一个弹窗，模型选择保持独立 -->
        <div v-if="kind !== 'chat' && kind !== 'auto'" class="pv-ai__options">
          <span class="pv-ai__field">
            <button
              type="button"
              class="pv-ai__select"
              :class="{ 'is-open': openParam === 'params' }"
              :title="t('ai.params')"
              @click.stop="toggleParam('params', $event)"
            >
              <span class="pv-ai__select-value">{{ paramSummary }}</span>
              <i class="pv-ai__caret" />
            </button>
            <div v-if="openParam === 'params'" class="pv-ai__pop is-params" @click.stop>
              <div v-if="kind === 'image'" class="pv-ai__param-group">
                <div class="pv-ai__pop-title">{{ t('ai.resolution') }}</div>
                <div class="pv-ai__pop-grid">
                  <button
                    v-for="item in imageSizeOptions"
                    :key="item.label"
                    type="button"
                    class="pv-ai__card is-text"
                    :class="{ 'is-active': imageSize === item.value }"
                    @click="imageSize = item.value"
                  >{{ item.label }}</button>
                </div>
              </div>
              <div v-if="kind === 'image' && !imageTierOnly" class="pv-ai__param-group">
                <div class="pv-ai__pop-title">{{ t('ai.ratio') }}</div>
                <div class="pv-ai__pop-grid">
                  <button
                    v-for="item in imageRatioOptions"
                    :key="item.label"
                    type="button"
                    class="pv-ai__card"
                    :class="{ 'is-active': imageRatio === item.value }"
                    @click="imageRatio = item.value"
                  >
                    <span class="pv-ai__card-icon" :style="ratioIconStyle(item.label)" />
                    <span class="pv-ai__card-label">{{ item.label }}</span>
                  </button>
                </div>
              </div>
              <div v-if="kind === 'video'" class="pv-ai__param-group">
                <div class="pv-ai__pop-title">{{ t('ai.resolution') }}</div>
                <div class="pv-ai__pop-grid">
                  <button
                    v-for="item in videoResolutionOptions"
                    :key="item.label"
                    type="button"
                    class="pv-ai__card is-text"
                    :class="{ 'is-active': videoResolution === item.value }"
                    @click="videoResolution = item.value"
                  >{{ item.label }}</button>
                </div>
              </div>
              <div v-if="kind === 'video'" class="pv-ai__param-group">
                <div class="pv-ai__pop-title">{{ t('ai.ratio') }}</div>
                <div class="pv-ai__pop-grid">
                  <button
                    v-for="item in videoRatioOptions"
                    :key="item.label"
                    type="button"
                    class="pv-ai__card"
                    :class="{ 'is-active': videoRatio === item.value }"
                    @click="videoRatio = item.value"
                  >
                    <span class="pv-ai__card-icon" :style="ratioIconStyle(item.label)" />
                    <span class="pv-ai__card-label">{{ item.label }}</span>
                  </button>
                </div>
              </div>
              <div v-if="kind === 'video'" class="pv-ai__param-group">
                <div class="pv-ai__pop-title">{{ t('ai.duration') }}</div>
                <div class="pv-ai__pop-grid">
                  <button
                    v-for="item in videoDurationOptions"
                    :key="item.label"
                    type="button"
                    class="pv-ai__card is-text"
                    :class="{ 'is-active': videoDuration === item.value }"
                    @click="videoDuration = item.value"
                  >{{ item.label }}</button>
                </div>
              </div>
              <div v-if="kind === 'digital_human'" class="pv-ai__param-group">
                <div class="pv-ai__pop-title">{{ t('ai.drive') }}</div>
                <div class="pv-ai__pop-grid">
                  <button
                    v-for="item in digitalHumanDrives"
                    :key="item.value"
                    type="button"
                    class="pv-ai__card is-text"
                    :class="{ 'is-active': digitalHumanDrive === item.value }"
                    @click="digitalHumanDrive = item.value"
                  >{{ item.label }}</button>
                </div>
              </div>
              <div v-if="kind === 'digital_human'" class="pv-ai__param-group">
                <div class="pv-ai__pop-title">{{ t('ai.resolution') }}</div>
                <div class="pv-ai__pop-grid">
                  <button
                    v-for="item in digitalHumanModeOptions"
                    :key="item.value"
                    type="button"
                    class="pv-ai__card is-text"
                    :class="{ 'is-active': digitalHumanMode === item.value }"
                    @click="digitalHumanMode = item.value"
                  >{{ item.label }}</button>
                </div>
              </div>
              <div v-if="kind === 'music'" class="pv-ai__param-group">
                <div class="pv-ai__pop-title">{{ t('ai.musicType') }}</div>
                <div class="pv-ai__pop-grid">
                  <button
                    v-for="item in musicTypeOptions"
                    :key="item.value"
                    type="button"
                    class="pv-ai__card is-text"
                    :class="{ 'is-active': musicType === item.value }"
                    @click="musicType = item.value"
                  >{{ item.label }}</button>
                </div>
              </div>
              <div v-if="kind === 'music'" class="pv-ai__param-group">
                <div class="pv-ai__pop-title">{{ t('ai.style') }}</div>
                <div class="pv-ai__pop-grid">
                  <button
                    v-for="style in musicStyleOptions"
                    :key="style"
                    type="button"
                    class="pv-ai__card is-text"
                    :class="{ 'is-active': musicStyle === style }"
                    @click="musicStyle = style"
                  >{{ musicStyleLabel(style) }}</button>
                </div>
              </div>
              <div v-if="kind === 'music'" class="pv-ai__param-group">
                <div class="pv-ai__pop-title">{{ t('ai.duration') }}</div>
                <div class="pv-ai__pop-grid">
                  <button
                    v-for="item in musicDurationOptions"
                    :key="item.value"
                    type="button"
                    class="pv-ai__card is-text"
                    :class="{ 'is-active': musicDuration === item.value }"
                    @click="musicDuration = item.value"
                  >{{ item.value === 0 ? t('ai.autoDuration') : item.label }}</button>
                </div>
              </div>
              <div v-if="showVoiceParam" class="pv-ai__param-group">
                <div class="pv-ai__pop-title">{{ t('ai.voice') }}</div>
                <div class="pv-ai__pop-voices">
                  <div
                    v-for="voice in activeVoiceOptions"
                    :key="voice.value"
                    class="pv-ai__voice"
                    :class="{ 'is-active': activeVoice === voice.value }"
                    role="button"
                    tabindex="0"
                    @click="activeVoice = voice.value"
                    @keydown.enter="activeVoice = voice.value"
                  >
                    <span class="pv-ai__voice-main">
                      <span class="pv-ai__voice-name">{{ voice.label }}</span>
                      <span v-if="voice.description || voice.gender || voice.age || voice.language" class="pv-ai__voice-meta">
                        {{ [voice.gender, voice.age, voice.language, voice.description].filter(Boolean).join(' · ') }}
                      </span>
                      <span v-if="voice.tags?.length" class="pv-ai__voice-tags">{{ voice.tags.join(' / ') }}</span>
                    </span>
                    <button
                      type="button"
                      class="pv-ai__voice-play"
                      :title="t('speech.voicePreview')"
                      @click.stop="previewVoice(voice.value)"
                    >
                      <el-icon v-if="voicePreview.loadingVoice.value === voice.value" class="is-loading" :size="13"><Loading /></el-icon>
                      <el-icon v-else-if="voicePreview.playingVoice.value === voice.value" :size="13"><VideoPause /></el-icon>
                      <el-icon v-else :size="13"><VideoPlay /></el-icon>
                    </button>
                  </div>
                </div>
              </div>
            </div>
          </span>
        </div>
        <span v-if="kind === 'chat'" class="pv-ai__hint" :style="es('hint')">{{ busy ? t('ai.busy') : hint }}</span>
        <span v-else class="pv-ai__spacer" />
        <span v-if="kind !== 'auto' && priceLabel" class="pv-ai__price">
          ≥ <b>{{ priceLabel }}</b>
        </span>
        <span v-if="inputPriceLabel" class="pv-ai__price pv-ai__price--input">{{ inputPriceLabel }}</span>
        <span v-if="needLogin" class="pv-ai__submit" :style="es('submit')" @click="goLogin">{{ t('ai.loginRequired') }}</span>
        <span
          v-else
          class="pv-ai__submit"
          :class="{ 'is-busy': busy }"
          :style="es('submit')"
          @click="submit"
        >{{ busy ? t('ai.generating') : submitText }}</span>
      </div>

      <div v-if="busy && kind !== 'chat' && !agentChatStream" class="pv-ai__progress">
        <span :style="{ width: `${progress}%` }" />
      </div>
      <p v-if="error" class="pv-ai__error">{{ error }}</p>
    </div>

    <!-- 对话结果 -->
    <div v-if="chatMessages.length" class="pv-ai__result pv-ai__chat">
      <div
        v-for="(msg, i) in chatMessages"
        :key="i"
        class="pv-ai__bubble"
        :class="`is-${msg.role}`"
      >
        <div v-if="msg.images?.length" class="pv-ai__bubble-imgs">
          <img v-for="(src, k) in msg.images" :key="k" :src="src" alt="" />
        </div>
        {{ msg.content || t('ai.thinking') }}
      </div>
      <span class="pv-ai__clear" @click="clearResult">{{ t('ai.clear') }}</span>
    </div>

    <!-- 生成结果 -->
    <div v-if="asset" class="pv-ai__result">
      <img
        v-if="assetIsImage"
        :src="asset.url"
        alt=""
        class="pv-ai__media"
        @click="preview = asset!.url"
      />
      <div v-else-if="assetIsVideo" class="pv-ai__player">
        <MediaPlayer :src="asset.url" kind="video" />
      </div>
      <div v-else class="pv-ai__player">
        <MediaPlayer :src="asset.url" kind="audio" />
      </div>
      <div class="pv-ai__actions">
        <button type="button" class="pv-ai__action" @click="downloadAsset">{{ t('ai.download') }}</button>
        <button type="button" class="pv-ai__action is-primary" @click="clearResult">{{ t('ai.again') }}</button>
      </div>
    </div>

    <!-- 点击结果图查看大图 -->
    <Teleport to="body">
      <div v-if="preview" class="pv-ai-lightbox" @click="preview = ''">
        <img :src="preview" alt="" />
        <button type="button" class="pv-ai-lightbox__close" @click.stop="preview = ''">×</button>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
/* 与后台装修预览（DecoBlockView 的
.pv-ai）保持同一套结构与样式 */
.pv-ai {
  width: 100%;
  box-sizing: border-box;
}

.pv-ai h2 {
  margin: 0 0 18px;
  font-size: var(--pv-title-size, 24px);
  text-align: center;
}

.pv-ai__box {
  width: 100%;
  box-sizing: border-box;
  padding: 16px;
  border: 1px solid var(--pv-border, #e8eefb);
  border-radius: 18px;
  background: var(--pv-surface, #ffffff);
  box-shadow: 0 18px 50px rgb(47 107 255 / 12%);
}

.pv-ai__modes {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}

.pv-ai__mode {
  padding: 5px 12px;
  border-radius: 999px;
  background: var(--pv-surface-soft, #f1f5f9);
  color: var(--pv-muted, #475569);
  font-size: 13px;
  cursor: pointer;
}

.pv-ai__mode.is-active {
  background: var(--pv-accent, #2f6bff);
  color: #ffffff;
}

/* 输入框容器：附件与正文共用一个输入区域 */
.pv-ai__input-wrap {
  padding: 10px 12px;
  border-radius: 12px;
  background: var(--pv-surface-soft, #f8fafc);
}

.pv-ai__input-wrap .pv-ai__input {
  min-height: 64px;
  background: transparent;
}

.pv-ai__input {
  display: block;
  width: 100%;
  min-height: 84px;
  padding: 5px 0;
  border: none;
  border-radius: 12px;
  outline: none;
  background: var(--pv-surface-soft, #f8fafc);
  color: inherit;
  font-family: inherit;
  font-size: 14px;
  resize: vertical;
  box-sizing: border-box;
}

.pv-ai__input::placeholder {
  color: var(--pv-muted, #94a3b8);
}

.pv-ai__detected {
  margin: 6px 0 0;
  font-size: 12px;
  color: var(--pv-muted, #94a3b8);
}

.pv-ai__options {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: var(--pv-muted, #475569);
}

.pv-ai__spacer {
  flex: 1;
  min-width: 8px;
}

/* 生成前展示当前参数对应的价格 */
.pv-ai__price {
  margin-right: 10px;
  color: var(--pv-muted, #64748b);
  font-size: 12px;
  white-space: nowrap;
}

.pv-ai__price b {
  color: var(--pv-accent, #2f6bff);
  font-weight: 600;
}

.pv-ai__attach {
  font-size: 12px;
  color: var(--pv-muted, #475569);
  cursor: pointer;
}

.pv-ai__attach.is-disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

/* 已选附件：输入框内文字上方一行展示，可逐个删除 */
.pv-ai__attachments {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 8px;
}

.pv-ai__file-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: 220px;
  padding: 3px 8px 3px 4px;
  border: 1px solid var(--pv-border, #e8eefb);
  border-radius: 10px;
  background: var(--pv-pop-bg, #ffffff);
  font-size: 12px;
  color: var(--pv-muted, #475569);
}

.pv-ai__file-chip img {
  flex: none;
  width: 26px;
  height: 26px;
  border-radius: 6px;
  object-fit: cover;
}

.pv-ai__file-type {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  border-radius: 6px;
  background: color-mix(in srgb, var(--site-ink, #0f172a) 8%, var(--pv-pop-bg, #ffffff));
  color: var(--pv-muted, #64748b);
  font-size: 9px;
  letter-spacing: 0.2px;
}

.pv-ai__file-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pv-ai__file-del {
  flex: none;
  font-style: normal;
  cursor: pointer;
  color: var(--pv-muted, #94a3b8);
}

.pv-ai__file-del:hover {
  color: #ef4444;
}

.pv-ai__divider {
  width: 1px;
  height: 16px;
  background: var(--pv-border, #e8eefb);
}

.pv-ai__field {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

/* 参数选择：按钥
+ 卡片网格弹层 */
.pv-ai__select {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid var(--pv-border, #e8eefb);
  border-radius: 8px;
  background: var(--pv-surface, #ffffff);
  color: var(--pv-muted, #475569);
  font-family: inherit;
  font-size: 12px;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color 0.15s ease, color 0.15s ease, background-color 0.15s ease;
}

.pv-ai__select:hover,
.pv-ai__select.is-open {
  border-color: var(--pv-accent, #2f6bff);
  color: var(--pv-accent, #2f6bff);
  background: color-mix(in srgb, var(--pv-accent, #2f6bff) 14%, var(--pv-pop-bg, #ffffff));
}

/* 模型选择与能力参数按钮保持同一高度 */
.pv-ai__field--model .pv-ai__select,
.pv-ai__options .pv-ai__select {
  height: 34px;
  padding: 0 14px;
  border-radius: 10px;
  font-size: 13px;
  font-weight: 500;
}

.pv-ai__select-icon {
  display: inline-block;
  border: 1.5px solid currentColor;
  border-radius: 2px;
}

.pv-ai__caret {
  width: 0;
  height: 0;
  margin-left: 2px;
  border-top: 4px solid currentColor;
  border-left: 3.5px solid transparent;
  border-right: 3.5px solid transparent;
}

.pv-ai__pop {
  position: absolute;
  left: 0;
  bottom: calc(100% + 8px);
  z-index: 30;
  min-width: 272px;
  max-width: calc(100vw - 48px);
  box-sizing: border-box;
  padding: 12px;
  border: 1px solid var(--pv-border, #e8eefb);
  border-radius: 14px;
  background: var(--pv-pop-bg, #ffffff);
  box-shadow: 0 12px 32px rgb(0 0 0 / 24%);
}

/* 下方空间不足时由脚本切换为向下展开 */
.pv-ai__footer.is-pop-down .pv-ai__pop {
  top: calc(100% + 8px);
  bottom: auto;
}

.pv-ai__pop-title {
  margin-bottom: 10px;
  font-size: 12px;
  color: var(--pv-muted, #94a3b8);
}

/* 参数合并弹窗：多组参数纵向排列，超出可滚动 */
.pv-ai__pop.is-params {
  width: 340px;
  max-height: min(380px, calc(100vh - 200px));
  overflow-y: auto;
}

.pv-ai__param-group + .pv-ai__param-group {
  margin-top: 14px;
}

.pv-ai__select-value {
  color: inherit;
  font-weight: 400;
}

.pv-ai__param-icon {
  font-size: 13px;
}

.pv-ai__pop-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 8px;
}

.pv-ai__card {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 56px;
  padding: 8px 4px;
  border: 1px solid transparent;
  border-radius: 10px;
  background: color-mix(in srgb, var(--site-ink, #0f172a) 5%, var(--pv-pop-bg, #ffffff));
  color: var(--pv-muted, #475569);
  font-family: inherit;
  font-size: 12px;
  line-height: 1;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}

.pv-ai__card:hover {
  background: color-mix(in srgb, var(--site-ink, #0f172a) 10%, var(--pv-pop-bg, #ffffff));
}

.pv-ai__card.is-active {
  border-color: var(--pv-accent, #2f6bff);
  background: color-mix(in srgb, var(--pv-accent, #2f6bff) 16%, var(--pv-pop-bg, #ffffff));
  color: var(--pv-accent, #2f6bff);
}

.pv-ai__card.is-text {
  min-height: 40px;
}

/* 音色列表：展示名称与年龄/性别/语言等属态 */
.pv-ai__pop-voices {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  max-height: 260px;
  overflow-y: auto;
}

.pv-ai__voice {
  position: relative;
  display: flex;
  flex-direction: row;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border: 1px solid transparent;
  border-radius: 10px;
  background: color-mix(in srgb, var(--site-ink, #0f172a) 5%, var(--pv-pop-bg, #ffffff));
  color: var(--pv-muted, #475569);
  font-family: inherit;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.pv-ai__voice-main {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.pv-ai__voice-play {
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  padding: 0;
  border: none;
  border-radius: 50%;
  background: color-mix(in srgb, var(--pv-accent, #2f6bff) 14%, transparent);
  color: var(--pv-accent, #2f6bff);
  cursor: pointer;
}

.pv-ai__voice-play:hover {
  background: color-mix(in srgb, var(--pv-accent, #2f6bff) 26%, transparent);
}

.pv-ai__voice:hover {
  background: color-mix(in srgb, var(--site-ink, #0f172a) 10%, var(--pv-pop-bg, #ffffff));
}

.pv-ai__voice.is-active {
  border-color: var(--pv-accent, #2f6bff);
  background: color-mix(in srgb, var(--pv-accent, #2f6bff) 16%, var(--pv-pop-bg, #ffffff));
}

.pv-ai__voice-name {
  font-size: 13px;
  font-weight: 500;
  color: inherit;
}

.pv-ai__voice-meta {
  font-size: 11px;
  line-height: 15px;
  color: var(--pv-muted, #64748b);
}

.pv-ai__voice-tags {
  font-size: 11px;
  color: var(--pv-muted, #94a3b8);
}

.pv-ai__card-icon {
  display: inline-block;
  border: 1.5px solid currentColor;
  border-radius: 2px;
}

/* 模型选择弹层：竖向列表，展示模型名与厂商 */
.pv-ai__star {
  font-size: 12px;
  color: var(--pv-accent, #2f6bff);
}

.pv-ai__select-logo {
  flex: none;
  width: 16px;
  height: 16px;
  border-radius: 4px;
  object-fit: contain;
}

.pv-ai__pop.is-model {
  width: 340px;
  max-width: calc(100vw - 32px);
}

.pv-ai__pop-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-right: 6px;
  max-height: 240px;
  overflow-y: auto;
}

.pv-ai__model-item {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  align-items: center;
  column-gap: 12px;
  row-gap: 2px;
  padding: 8px 10px;
  border: 1px solid transparent;
  border-radius: 10px;
  background: color-mix(in srgb, var(--site-ink, #0f172a) 5%, var(--pv-pop-bg, #ffffff));
  color: var(--pv-muted, #475569);
  font-family: inherit;
  font-size: 12px;
  line-height: 1.2;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}

.pv-ai__model-item:hover {
  background: color-mix(in srgb, var(--site-ink, #0f172a) 10%, var(--pv-pop-bg, #ffffff));
}

.pv-ai__model-item.is-active {
  border-color: var(--pv-accent, #2f6bff);
  background: color-mix(in srgb, var(--pv-accent, #2f6bff) 16%, var(--pv-pop-bg, #ffffff));
  color: var(--pv-accent, #2f6bff);
}

.pv-ai__model-logo {
  flex: none;
  width: 22px;
  height: 22px;
  padding: 2px;
  box-sizing: border-box;
  border-radius: 6px;
  object-fit: contain;
  background: color-mix(in srgb, var(--site-ink, #0f172a) 6%, var(--pv-pop-bg, #ffffff));
}

.pv-ai__model-logo.is-fallback {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  font-size: 11px;
  font-weight: 600;
  line-height: 1;
  color: var(--pv-muted, #64748b);
  text-transform: uppercase;
}

.pv-ai__model-title {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.pv-ai__model-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pv-ai__model-badge {
  flex: none;
  padding: 1px 5px;
  border-radius: 999px;
  font-size: 10px;
  line-height: 14px;
  color: var(--pv-accent, #2f6bff);
  background: color-mix(in srgb, var(--pv-accent, #2f6bff) 16%, transparent);
}

.pv-ai__model-badge.is-new {
  color: color-mix(in srgb, #16a34a 82%, var(--site-ink, #0f172a));
  background: color-mix(in srgb, #22c55e 18%, transparent);
}

.pv-ai__model-badge.is-hot {
  color: color-mix(in srgb, #ea580c 82%, var(--site-ink, #0f172a));
  background: color-mix(in srgb, #f97316 18%, transparent);
}

.pv-ai__model-badge.is-sale {
  color: color-mix(in srgb, #b45309 82%, var(--site-ink, #0f172a));
  background: color-mix(in srgb, #f59e0b 20%, transparent);
}

.pv-ai__model-badge.is-value {
  color: color-mix(in srgb, #7c3aed 82%, var(--site-ink, #0f172a));
  background: color-mix(in srgb, #8b5cf6 18%, transparent);
}

.pv-ai__model-provider {
  flex: none;
  margin-left: auto;
  font-size: 11px;
  color: var(--pv-muted, #94a3b8);
}

/* 模型价格独立一行，避免与名称、厂商挤在一起换行错作 */
.pv-ai__model-price {
  grid-column: 2;
  overflow: hidden;
  font-size: 11px;
  font-weight: 600;
  line-height: 1.3;
  color: var(--pv-accent, #2f6bff);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pv-ai__pop-empty {
  margin: 4px 0;
  font-size: 12px;
  color: var(--pv-muted, #94a3b8);
  text-align: center;
}

.pv-ai__label {
  color: var(--pv-muted, #94a3b8);
}

.pv-ai__chips {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
  overflow-x: auto;
  scrollbar-width: none;
}

.pv-ai__chips::-webkit-scrollbar {
  display: none;
}

.pv-ai__chip {
  flex: none;
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--pv-border, #e8eefb);
  border-radius: 999px;
  background: var(--pv-surface, #ffffff);
  color: var(--pv-muted, #475569);
  font-family: inherit;
  font-size: 12px;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color 0.15s ease, color 0.15s ease, background-color 0.15s ease;
}

.pv-ai__chip:hover {
  border-color: var(--pv-accent, #2f6bff);
  color: var(--pv-accent, #2f6bff);
}

.pv-ai__chip.is-active {
  border-color: var(--pv-accent, #2f6bff);
  background: var(--pv-accent, #2f6bff);
  color: #ffffff;
}

.pv-ai__file {
  display: none;
}

.pv-ai__footer {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  margin-top: 12px;
}

.pv-ai__bubble-imgs {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 6px;
}

.pv-ai__bubble-imgs img {
  width: 120px;
  max-height: 120px;
  border-radius: 8px;
  object-fit: cover;
}

.pv-ai__hint {
  flex: 1;
  min-width: 120px;
  font-size: 12px;
  color: var(--pv-muted, #94a3b8);
}

.pv-ai__submit {
  padding: 10px 22px;
  border-radius: 10px;
  background: var(--pv-accent, #2f6bff);
  color: #ffffff;
  font-size: 14px;
  cursor: pointer;
}

.pv-ai__submit.is-busy {
  opacity: 0.6;
  cursor: not-allowed;
}

.pv-ai__progress {
  height: 4px;
  margin-top: 12px;
  overflow: hidden;
  border-radius: 999px;
  background: var(--pv-border, #eef1f6);
}

.pv-ai__progress span {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--pv-accent, #2f6bff);
  transition: width 0.3s ease;
}

.pv-ai__error {
  margin: 10px 0 0;
  color: #dc2626;
  font-size: 13px;
}

.pv-ai__result {
  width: 100%;
  box-sizing: border-box;
  margin-top: 14px;
  padding: 16px;
  border: 1px solid var(--pv-border, #e8eefb);
  border-radius: 18px;
  background: var(--pv-surface, #ffffff);
}

.pv-ai__media {
  display: block;
  width: auto;
  height: auto;
  max-width: min(100%, 640px);
  max-height: 360px;
  border-radius: 12px;
  cursor: zoom-in;
  background: #0f172a;
  object-fit: contain;
}

/* 结果大图预览 */
.pv-ai-lightbox {
  position: fixed;
  inset: 0;
  z-index: 9999;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background: rgb(15 23 42 / 78%);
  cursor: zoom-out;
}

.pv-ai-lightbox img {
  max-width: 94vw;
  max-height: 90vh;
  border-radius: 10px;
  box-shadow: 0 24px 80px rgb(0 0 0 / 45%);
  object-fit: contain;
}

.pv-ai-lightbox__close {
  position: fixed;
  top: 16px;
  right: 20px;
  width: 34px;
  height: 34px;
  border: none;
  border-radius: 50%;
  background: rgb(255 255 255 / 14%);
  color: #ffffff;
  font-size: 20px;
  line-height: 1;
  cursor: pointer;
}

.pv-ai-lightbox__close:hover {
  background: rgb(255 255 255 / 26%);
}

.pv-ai__player {
  width: 100%;
  max-width: 640px;
}

.pv-ai__actions {
  display: flex;
  gap: 10px;
  margin-top: 12px;
}

.pv-ai__action {
  padding: 8px 18px;
  font-family: inherit;
  font-size: 13px;
  color: inherit;
  cursor: pointer;
  background: transparent;
  border: 1px solid var(--pv-border, #e8eefb);
  border-radius: 999px;
  transition: color 0.16s ease, border-color 0.16s ease, filter 0.16s ease;
}

.pv-ai__action:hover {
  color: var(--pv-accent, #2f6bff);
  border-color: var(--pv-accent, #2f6bff);
}

.pv-ai__action.is-primary {
  color: #fff;
  background: var(--pv-accent, #2f6bff);
  border-color: transparent;
}

.pv-ai__action.is-primary:hover {
  color: #fff;
  filter: brightness(1.06);
}

.pv-ai__chat {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.pv-ai__bubble {
  max-width: 86%;
  padding: 9px 12px;
  border-radius: 12px;
  font-size: 13.5px;
  line-height: 1.6;
  white-space: pre-wrap;
}

.pv-ai__bubble.is-user {
  align-self: flex-end;
  background: var(--pv-accent, #2f6bff);
  color: #fff;
}

.pv-ai__bubble.is-assistant {
  align-self: flex-start;
  background: var(--pv-surface-soft, #f1f5f9);
  color: inherit;
}

.pv-ai__clear {
  align-self: flex-end;
  color: var(--pv-muted, #94a3b8);
  font-size: 12px;
  cursor: pointer;
}
</style>
