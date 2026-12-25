<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import type { AIModelParam, AIModelParamOption, AIModelPrice, AIModelSpec } from '@cs/api-sdk'
import ModelInputPrices from './ModelInputPrices.vue'

// 模型管理：列表展示模型，添加/编辑走弹窗；参数与价目按能力智能预置。
const props = defineProps<{
  modelValue: boolean
  title?: string
  capabilities: string[]
  models: AIModelSpec[]
  // 平台后台只维护建议零售价，零售价由租户自行填写。
  hideRetail?: boolean
  // BYOK 租户自行对接厂商，无需平台进件价与建议零售价。
  hidePlatformPrice?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'save', models: AIModelSpec[]): void
}>()

const CAP_OPTIONS = [
  { value: 'chat', label: '文本对话', unit: '1K tokens' },
  { value: 'image', label: '图片生成', unit: '张' },
  { value: 'video', label: '视频生成', unit: '秒' },
  { value: 'tts', label: '语音合成', unit: '千字符' },
  { value: 'asr', label: '语音识别', unit: '分钟' },
  { value: 'music', label: '音乐生成', unit: '首' },
  { value: 'digital_human', label: '数字人', unit: '秒' },
  { value: 'realtime_digital_human', label: '实时数字人', unit: '秒' },
  { value: 'voice_clone', label: '声音复刻', unit: '次' },
  { value: 'audio', label: '音频生成', unit: '秒' },
  { value: 'embedding', label: '向量', unit: '1K tokens' },
  { value: 'rerank', label: '重排', unit: '次' },
  { value: 'moderation', label: '内容审核', unit: '次' },
]

const FILE_TYPES = [
  { value: 'text', label: '文本' },
  { value: 'image', label: '图片' },
  { value: 'video', label: '视频' },
  { value: 'audio', label: '音频' },
  { value: 'file', label: '文件' },
]

// 输入文件类型的默认限制：文本为字数上限，其余为可上传数量。
const INPUT_LIMIT_DEFAULTS: Record<string, number> = { text: 500, image: 3, video: 1, audio: 1, file: 1 }

const PARAM_TYPES = [
  { value: 'select', label: '下拉选择' },
  { value: 'number', label: '数字' },
  { value: 'text', label: '文本' },
]
const VOICE_AGES = ['儿童', '少年', '青年', '中年', '老年']
const VOICE_GENDERS = ['男', '女', '中性']
const VOICE_LANGUAGES = [
  '中文',
  '英文',
  '中英',
  '多语言',
  '广东话',
  '东北话',
  '河南话',
  '湖南话',
  '陕西话',
  '山东话',
  '四川话',
  '安徽话',
  '日语',
  '韩语',
  '法语',
  '德语',
  '西班牙语',
  '葡萄牙语',
  '俄语',
  '意大利语',
  '阿拉伯语',
  '泰语',
  '越南语',
  '印尼语',
  '马来语',
  '土耳其语',
  '荷兰语',
  '波兰语',
  '印地语',
  '菲律宾语',
  '乌克兰语',
  '瑞典语',
]
// 模型标签预设，客户端模型选择中会展示在模型名称旁。
const MODEL_BADGES = ['New', '热门', '优惠', '超值']


const local = ref<AIModelSpec[]>([])
const editVisible = ref(false)
const editIndex = ref(-1)
// 音色参数使用独立编辑器维护标识、名称与属性。
const voiceVisible = ref(false)
const voiceIndex = ref(-1)
// 语言存量为逗号/顿号分隔的字符串，编辑器内用数组支持多选。
type VoiceRow = AIModelParamOption & { languages: string[] }
const voiceRows = ref<VoiceRow[]>([])
const form = ref<AIModelSpec>({
  key: '',
  name: '',
  capability: 'chat',
  unit: '',
  weight: 100,
  default: false,
  inputTypes: ['text'],
  outputTypes: ['text'],
  inputLimits: {},
  paramDefs: [],
  prices: [],
})
const defaultPrice = ref<AIModelPrice>(blankPrice())
const comboPrices = ref<AIModelPrice[]>([])

const capOptions = computed(() => {
  const allowed = props.capabilities.filter(Boolean)
  return allowed.length ? CAP_OPTIONS.filter((c) => allowed.includes(c.value)) : CAP_OPTIONS
})

// 已勾选的输入文件类型，逐项配置上传数量或字数上限。
const limitTypes = computed(() => FILE_TYPES.filter((ft) => (form.value.inputTypes || []).includes(ft.value)))

function inputLimitOf(type: string) {
  const value = Number(form.value.inputLimits?.[type])
  return Number.isFinite(value) && value > 0 ? value : INPUT_LIMIT_DEFAULTS[type] || 1
}

function setInputLimit(type: string, value: number | undefined) {
  if (!form.value.inputLimits) form.value.inputLimits = {}
  const next = Number(value)
  if (Number.isFinite(next) && next > 0) form.value.inputLimits[type] = Math.floor(next)
  else delete form.value.inputLimits[type]
}

// 模型列表按能力顺序展示，同能力内权重高的在前，权重相同按名称排序。
const sortedModels = computed(() => {
  const order = new Map(CAP_OPTIONS.map((item, index) => [item.value, index]))
  return [...local.value].sort((a, b) => {
    const left = order.get(a.capability) ?? CAP_OPTIONS.length
    const right = order.get(b.capability) ?? CAP_OPTIONS.length
    if (left !== right) return left - right
    const weightDiff = (Number(b.weight) || 0) - (Number(a.weight) || 0)
    return weightDiff || (a.name || a.key).localeCompare(b.name || b.key)
  })
})

// 排序后行对象仍引用 local 中的元素，用对象反查原始下标。
function localIndexOf(row: AIModelSpec) {
  return local.value.indexOf(row)
}

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    local.value = (props.models || []).map((m) => cloneModel(m))
    editVisible.value = false
  },
  { immediate: true },
)

function cloneModel(model: AIModelSpec): AIModelSpec {
  return {
    ...model,
    inputTypes: [...(model.inputTypes || [])],
    outputTypes: [...(model.outputTypes || [])],
    inputLimits: { ...(model.inputLimits || {}) },
    paramDefs: (model.paramDefs || []).map((p) => ({
      ...p,
      options: [...(p.options || [])],
      items: (p.items || []).map((item) => ({ ...item, tags: [...(item.tags || [])] })),
      autoSupported: p.autoSupported !== false,
    })),
    prices: (model.prices || []).map((p) => ({ ...p, match: { ...(p.match || {}) } })),
  }
}

function blankPrice(unit = ''): AIModelPrice {
  return {
    match: {},
    unit,
    costPrice: 0,
    inboundPrice: 0,
    retailPrice: 0,
    suggestPrice: 0,
  }
}

function blankModel(): AIModelSpec {
  const capability = capOptions.value[0]?.value || 'chat'
  return {
    key: '',
    name: '',
    capability,
    unit: defaultUnit(capability),
    weight: 100,
    default: false,
    inputTypes: defaultInputs(capability),
    outputTypes: defaultOutputs(capability),
    inputLimits: {},
    paramDefs: presetParams(capability).map((p) => ({ ...p, autoSupported: true })),
    prices: [],
  }
}

function defaultUnit(capability: string) {
  return CAP_OPTIONS.find((c) => c.value === capability)?.unit || '1K tokens'
}

function capLabel(value: string) {
  return CAP_OPTIONS.find((c) => c.value === value)?.label || value
}

function defaultInputs(capability: string) {
  // 声音复刻：上传参考音频，产出可用于合成的音色。
  if (capability === 'voice_clone') return ['audio']
  return capability === 'chat' || capability === 'embedding' || capability === 'rerank' || capability === 'moderation'
    ? ['text']
    : ['text', 'image']
}

function defaultOutputs(capability: string) {
  switch (capability) {
    case 'image':
      return ['image']
    case 'video':
      return ['video']
    case 'tts':
    case 'voice_clone':
    case 'music':
    case 'audio':
      return ['audio']
    default:
      return ['text']
  }
}

// 各能力的推荐参数，参数键与计费时注入的组合键保持一致。
function presetParams(capability: string): AIModelParam[] {
  switch (capability) {
    case 'image':
      return [
        { key: 'size', name: '清晰度', type: 'select', options: ['1K', '2K', '4K'], default: '', unit: '' },
        { key: 'ratio', name: '比例', type: 'select', options: ['1:1', '3:4', '4:3', '16:9'], default: '', unit: '' },
      ]
    case 'video':
      return [
        { key: 'resolution', name: '清晰度', type: 'select', options: ['480p', '720p', '1080p', '4K'], default: '', unit: '' },
        { key: 'ratio', name: '比例', type: 'select', options: ['16:9', '9:16', '1:1'], default: '', unit: '' },
        { key: 'duration', name: '时长', type: 'select', options: ['5', '10'], default: '', unit: '秒' },
      ]
    case 'tts':
      return [
        {
          key: 'voice',
          name: '音色',
          type: 'select',
          options: ['alloy', 'echo', 'fable', 'onyx', 'nova', 'shimmer'],
          items: [
            { value: 'alloy', label: 'Alloy', description: '中性平稳', age: '青年', gender: '中性', language: '中英', tags: ['通用'] },
            { value: 'echo', label: 'Echo', description: '温和清晰', age: '青年', gender: '男', language: '中英', tags: ['旁白'] },
            { value: 'fable', label: 'Fable', description: '活泼轻快', age: '少年', gender: '女', language: '中英', tags: ['故事'] },
            { value: 'onyx', label: 'Onyx', description: '低沉厚重', age: '中年', gender: '男', language: '中英', tags: ['纪录片'] },
            { value: 'nova', label: 'Nova', description: '明亮亲切', age: '青年', gender: '女', language: '中英', tags: ['口播'] },
            { value: 'shimmer', label: 'Shimmer', description: '温柔细腻', age: '青年', gender: '女', language: '中英', tags: ['情感'] },
          ],
          default: '',
          unit: '',
        },
      ]
    case 'music':
      return [
        { key: 'style', name: '风格', type: 'select', options: ['流行', '轻音乐', '摇滚', '电子', '民谣', '古风'], default: '', unit: '' },
        { key: 'duration', name: '时长', type: 'number', options: [], default: '', unit: '秒' },
      ]
    case 'audio':
      return [{ key: 'duration', name: '时长', type: 'number', options: [], default: '', unit: '秒' }]
    default:
      return []
  }
}

function openAdd() {
  editIndex.value = -1
  form.value = blankModel()
  defaultPrice.value = blankPrice(defaultUnit(form.value.capability))
  comboPrices.value = []
  editVisible.value = true
}

function openEdit(index: number) {
  editIndex.value = index
  form.value = cloneModel(local.value[index])
  const prices = form.value.prices || []
  const found = prices.find((p) => !Object.keys(p.match || {}).length)
  defaultPrice.value = found ? { ...found, match: {} } : blankPrice(form.value.unit)
  if (!defaultPrice.value.unit) defaultPrice.value.unit = form.value.unit
  comboPrices.value = prices.filter((p) => Object.keys(p.match || {}).length).map((p) => ({ ...p, match: { ...p.match } }))
  editVisible.value = true
}

// 切换能力时重设推荐参数与文件类型，组合价目因参数变化而清空。
function onCapabilityChange() {
  const capability = form.value.capability
  form.value.unit = defaultUnit(capability)
  form.value.inputTypes = defaultInputs(capability)
  form.value.outputTypes = defaultOutputs(capability)
  form.value.inputLimits = {}
  form.value.paramDefs = presetParams(capability)
  defaultPrice.value.unit = defaultUnit(capability)
  comboPrices.value = []
}

function usePresetParams() {
  form.value.paramDefs = presetParams(form.value.capability).map((p) => ({ ...p, autoSupported: true }))
  comboPrices.value = []
  ElMessage.info('已应用推荐参数')
}

function addParam() {
  if (!form.value.paramDefs) form.value.paramDefs = []
  form.value.paramDefs.push({ key: '', name: '', type: 'select', options: [], default: '', unit: '', autoSupported: true })
}

function removeParam(index: number) {
  form.value.paramDefs?.splice(index, 1)
}

// 音色条目：标识 + 名称 + 特征等属性，保存时同步到 options 供计费匹配。
function openVoiceEditor(index: number) {
  voiceIndex.value = index
  const param = form.value.paramDefs?.[index]
  const items: AIModelParamOption[] = param?.items?.length
    ? param.items
    : (param?.options || []).map((value) => ({ value }))
  voiceRows.value = items.map((item) => ({
    ...item,
    languages: splitLanguages(item.language),
    tags: [...(item.tags || [])],
  }))
  voiceVisible.value = true
}

function addVoiceRow() {
  voiceRows.value.push({ value: '', label: '', description: '', age: '', gender: '', languages: [], tags: [] })
}

// 语言字段兼容旧数据：支持顿号、逗号、斜杠分隔的多语言。
function splitLanguages(value?: string): string[] {
  return (value || '')
    .split(/[、,，/]/)
    .map((item) => item.trim())
    .filter(Boolean)
}

function joinLanguages(languages: string[]): string {
  return Array.from(new Set(languages.map((item) => item.trim()).filter(Boolean))).join('、')
}

function removeVoiceRow(index: number) {
  voiceRows.value.splice(index, 1)
}

function saveVoices() {
  const param = form.value.paramDefs?.[voiceIndex.value]
  if (!param) return
  const rows = voiceRows.value.filter((item) => (item.value || '').trim())
  param.items = rows.map(({ languages, ...item }) => ({
    ...item,
    value: item.value.trim(),
    language: joinLanguages(languages),
    tags: [...(item.tags || [])],
  }))
  param.options = rows.map((item) => item.value.trim())
  voiceVisible.value = false
}

function matchableParams() {
  return (form.value.paramDefs || []).filter((p) => (p.key || '').trim())
}

function addCombo() {
  const match: Record<string, string> = {}
  for (const param of matchableParams()) match[param.key.trim()] = ''
  comboPrices.value.push(blankPrice(form.value.unit || defaultUnit(form.value.capability)))
  comboPrices.value[comboPrices.value.length - 1].match = match
}

function removeCombo(index: number) {
  comboPrices.value.splice(index, 1)
}

function confirmEdit() {
  const key = (form.value.key || '').trim()
  const name = (form.value.name || '').trim()
  if (!key) {
    ElMessage.warning('请填写模型标识')
    return
  }
  if (!name) {
    ElMessage.warning('请填写显示名称')
    return
  }
  const duplicated = local.value.some((m, i) => i !== editIndex.value && (m.key || '').trim() === key)
  if (duplicated) {
    ElMessage.warning('模型标识已存在')
    return
  }
  const paramDefs = (form.value.paramDefs || []).filter((p) => (p.key || '').trim() && (p.name || '').trim())
  const unit = defaultUnit(form.value.capability)
  const prices: AIModelPrice[] = []
  if (hasPrice(defaultPrice.value)) {
    prices.push(normalizeInputPrice({ ...defaultPrice.value, unit, match: {} }))
  }
  for (const price of comboPrices.value) {
    const match: Record<string, string> = {}
    for (const [k, v] of Object.entries(price.match || {})) {
      if ((v || '').trim()) match[k] = v.trim()
    }
    if (!Object.keys(match).length) continue
    prices.push(normalizeInputPrice({ ...price, unit, match }))
  }
  const saved: AIModelSpec = {
    ...form.value,
    key,
    name,
    badge: (form.value.badge || '').trim(),
    unit,
    weight: Number(form.value.weight) || 0,
    inputLimits: sanitizeInputLimits(),
    paramDefs,
    prices,
  }
  if (editIndex.value >= 0) local.value.splice(editIndex.value, 1, saved)
  else local.value.push(saved)
  editVisible.value = false
  persist()
}

// 列表每次变更立即提交给父级保存到后端，无需再点「保存模型」。
function persist() {
  emit('save', local.value.map((model) => cloneModel(model)))
}

// 只保留已勾选输入类型的正整数限制，未手改时写入默认值，避免残留无效配置。
function sanitizeInputLimits(): Record<string, number> {
  const out: Record<string, number> = {}
  for (const type of form.value.inputTypes || []) out[type] = inputLimitOf(type)
  return out
}

function hasPrice(price: AIModelPrice) {
  return Boolean(
    price.costPrice || price.inboundPrice || price.retailPrice || price.suggestPrice ||
      price.inputText || price.inputImage || price.inputVideo || price.inputAudio,
  )
}

const TOKEN_CAPS = ['chat', 'embedding', 'rerank']

// 按能力与已选输入文件类型清理不适用的输入计价项，避免保存无效配置。
function normalizeInputPrice(price: AIModelPrice): AIModelPrice {
  const next: AIModelPrice = { ...price }
  const types = form.value.inputTypes || []
  if (TOKEN_CAPS.includes(form.value.capability)) {
    delete next.inputImage
    delete next.inputVideo
    delete next.inputAudio
    if (!types.some((t) => ['text', 'image', 'video', 'audio'].includes(t))) delete next.inputText
    return next
  }
  delete next.inputText
  if (form.value.capability === 'image') {
    if (!types.includes('image')) delete next.inputImage
    delete next.inputVideo
    delete next.inputAudio
  } else if (form.value.capability === 'video') {
    if (!types.includes('image')) delete next.inputImage
    if (!types.includes('video')) delete next.inputVideo
    if (!types.includes('audio')) delete next.inputAudio
  } else {
    delete next.inputImage
    delete next.inputVideo
    delete next.inputAudio
  }
  return next
}

function priceSummary(model: AIModelSpec) {
  return (model.prices || []).length
}

function removeModel(index: number) {
  local.value.splice(index, 1)
  persist()
}

function close() {
  emit('update:modelValue', false)
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    :title="title || '模型管理'"
    width="880px"
    class="model-manage"
    destroy-on-close
    :close-on-click-modal="false"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="mm-head">
      <p class="mm-tip">权重越大越优先；输入计价可按文本/图片/视频/音频分别配置，未配置的输入类型不计费；添加、编辑、删除后立即保存。</p>
      <el-button type="primary" @click="openAdd">+ 添加模型</el-button>
    </div>

    <el-table :data="sortedModels" border size="small" empty-text="暂无模型，请点击右上角添加">
      <el-table-column prop="name" label="模型名称" min-width="150">
        <template #default="{ row }">
          <div class="mm-name">
            <div class="mm-name__top">
              <strong>{{ row.name }}</strong>
              <el-tag v-if="row.badge" size="small" effect="plain" class="mm-badge">{{ row.badge }}</el-tag>
            </div>
            <span>{{ row.key }}</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="能力" width="110">
        <template #default="{ row }">{{ capLabel(row.capability) }}</template>
      </el-table-column>
      <el-table-column label="文件类型" min-width="160">
        <template #default="{ row }">
          <span class="mm-flow">{{ (row.inputTypes || []).join('/') || '-' }} → {{ (row.outputTypes || []).join('/') || '-' }}</span>
        </template>
      </el-table-column>
      <el-table-column prop="weight" label="权重" width="80" />
      <el-table-column label="默认" width="70">
        <template #default="{ row }">
          <el-tag v-if="row.default" size="small" type="success" effect="plain">默认</el-tag>
          <span v-else class="mm-muted">-</span>
        </template>
      </el-table-column>
      <el-table-column label="价目" width="90">
        <template #default="{ row }">{{ priceSummary(row) }} 条</template>
      </el-table-column>
      <el-table-column label="操作" width="120" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click="openEdit(localIndexOf(row))">编辑</el-button>
          <el-button link type="danger" @click="removeModel(localIndexOf(row))">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <template #footer>
      <el-button @click="close">关闭</el-button>
    </template>

    <el-dialog
      v-model="editVisible"
      :title="editIndex >= 0 ? '编辑模型' : '添加模型'"
      width="880px"
      append-to-body
      class="model-manage-edit"
      :close-on-click-modal="false"
    >
      <div class="mm-grid">
        <el-form-item label="模型标识" required>
          <el-input v-model="form.key" placeholder="如 wan3.0-video" />
        </el-form-item>
        <el-form-item label="显示名称" required>
          <el-input v-model="form.name" placeholder="如 万相 3.0 全能视频" />
        </el-form-item>
        <el-form-item label="能力">
          <el-select v-model="form.capability" class="mm-full" @change="onCapabilityChange">
            <el-option v-for="cap in capOptions" :key="cap.value" :label="cap.label" :value="cap.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="权重">
          <el-input-number v-model="form.weight" :min="0" :max="9999" class="mm-full" />
        </el-form-item>
        <el-form-item label="标签">
          <el-select
            v-model="form.badge"
            class="mm-full"
            clearable
            filterable
            allow-create
            default-first-option
            placeholder="如 New / 热门 / 优惠 / 超值"
          >
            <el-option v-for="badge in MODEL_BADGES" :key="badge" :label="badge" :value="badge" />
          </el-select>
        </el-form-item>
        <el-form-item label="默认模型">
          <el-switch v-model="form.default" />
        </el-form-item>
      </div>

      <div class="mm-grid">
        <el-form-item label="输入文件类型">
          <el-checkbox-group v-model="form.inputTypes" class="mm-checks">
            <el-checkbox v-for="ft in FILE_TYPES" :key="ft.value" :value="ft.value">{{ ft.label }}</el-checkbox>
          </el-checkbox-group>
        </el-form-item>
        <el-form-item label="输出文件类型">
          <el-checkbox-group v-model="form.outputTypes" class="mm-checks">
            <el-checkbox v-for="ft in FILE_TYPES" :key="ft.value" :value="ft.value">{{ ft.label }}</el-checkbox>
          </el-checkbox-group>
        </el-form-item>
      </div>

      <div v-if="limitTypes.length" class="mm-limits">
        <div class="mm-section-head">
          <strong>输入限制</strong>
          <small class="mm-muted">文本为字数上限，其余为可上传数量；前台按此限制创作端</small>
        </div>
        <div class="mm-limit-grid">
          <div v-for="ft in limitTypes" :key="ft.value" class="mm-limit-item">
            <span class="mm-limit-label">{{ ft.label }}{{ ft.value === 'text' ? '字数上限' : '可上传数量' }}</span>
            <el-input-number
              :model-value="inputLimitOf(ft.value)"
              :min="1"
              :max="ft.value === 'text' ? 20000 : 50"
              size="small"
              controls-position="right"
              @update:model-value="(value: number | undefined) => setInputLimit(ft.value, value)"
            />
          </div>
        </div>
      </div>

      <div class="mm-section">
        <div class="mm-section-head">
          <strong>参数定义</strong>
          <div>
            <el-button link type="primary" @click="usePresetParams">推荐参数</el-button>
            <el-button link type="primary" @click="addParam">+ 添加参数</el-button>
          </div>
        </div>
        <small class="mm-hint">
          参数用于价目组合：视频常用 resolution（清晰度）与 duration（时长秒），图片用 size，语音用 voice，音乐用 style。
        </small>
        <div class="mm-row mm-field-head">
          <span class="mm-w160">参数键</span>
          <span class="mm-w120">参数名称</span>
          <span class="mm-w110">控件类型</span>
          <span class="mm-flex">可选值（回车添加）</span>
          <span class="mm-w90">单位</span>
          <span class="mm-w70">支持自动</span>
          <span class="mm-op">操作</span>
        </div>
        <div v-for="(param, pIdx) in form.paramDefs" :key="pIdx" class="mm-row">
          <el-input v-model="param.key" placeholder="参数键，如 resolution" class="mm-w160" />
          <el-input v-model="param.name" placeholder="参数名，如 清晰度" class="mm-w120" />
          <el-select v-model="param.type" class="mm-w110">
            <el-option v-for="pt in PARAM_TYPES" :key="pt.value" :label="pt.label" :value="pt.value" />
          </el-select>
          <div v-if="param.key === 'voice'" class="mm-flex">
            <el-button size="small" @click="openVoiceEditor(pIdx)">
              编辑音色（{{ (param.items?.length || param.options?.length || 0) }}）
            </el-button>
          </div>
          <el-select
            v-else
            v-model="param.options"
            multiple
            collapse-tags
            collapse-tags-tooltip
            :max-collapse-tags="1"
            filterable
            allow-create
            default-first-option
            placeholder="回车添加，可多选"
            class="mm-flex"
          />
          <el-input v-model="param.unit" placeholder="单位" class="mm-w90" />
          <el-checkbox v-model="param.autoSupported" class="mm-w70" />
          <el-button link type="danger" @click="removeParam(pIdx)">删除</el-button>
        </div>
        <small v-if="!(form.paramDefs || []).length" class="mm-hint">该能力无需参数组合，只使用下方默认价格。</small>
      </div>

      <div class="mm-section">
        <div class="mm-section-head">
          <strong>默认价格</strong>
          <span class="mm-muted">未命中任何组合时使用</span>
        </div>
        <p v-if="form.capability === 'tts' || form.capability === 'asr'" class="mm-note">
          {{
            form.capability === 'tts'
              ? '语音合成按输入文本字数计费（千字符），直接在基础价填写单价即可。'
              : '语音识别按输入音频时长计费（分钟），直接在基础价填写单价即可。'
          }}
        </p>
        <div class="mm-price-fields mm-field-head">
          <span class="mm-w110">计价单位</span>
          <span class="mm-w120">成本价</span>
          <span v-if="!hidePlatformPrice" class="mm-w120">进件价</span>
          <span v-if="!hideRetail" class="mm-w120">零售价</span>
          <span v-if="!hidePlatformPrice" class="mm-w130">建议零售价</span>
        </div>
        <div class="mm-price-fields">
          <span class="mm-unit">{{ defaultUnit(form.capability) }}</span>
          <el-input-number v-model="defaultPrice.costPrice" :min="0" :precision="4" :controls="false" placeholder="成本价" class="mm-w120" />
          <el-input-number v-if="!hidePlatformPrice" v-model="defaultPrice.inboundPrice" :min="0" :precision="4" :controls="false" placeholder="进件价" class="mm-w120" />
          <el-input-number v-if="!hideRetail" v-model="defaultPrice.retailPrice" :min="0" :precision="4" :controls="false" placeholder="零售价" class="mm-w120" />
          <el-input-number v-if="!hidePlatformPrice" v-model="defaultPrice.suggestPrice" :min="0" :precision="4" :controls="false" placeholder="建议零售价" class="mm-w130" />
        </div>
        <ModelInputPrices
          :price="defaultPrice"
          :capability="form.capability"
          :input-types="form.inputTypes"
          :hide-retail="hideRetail"
          :hide-platform-price="hidePlatformPrice"
        />
      </div>

      <div v-if="matchableParams().length" class="mm-section">
        <div class="mm-section-head">
          <strong>组合价目</strong>
          <el-button link type="primary" @click="addCombo">+ 添加组合</el-button>
        </div>
        <small class="mm-hint">为参数选择具体值，命中越多越优先；不填的参数表示任意值。</small>
        <template v-if="comboPrices.length">
          <div class="mm-price-fields mm-field-head">
            <span class="mm-w110">计价单位</span>
            <span class="mm-w120">成本价</span>
            <span v-if="!hidePlatformPrice" class="mm-w120">进件价</span>
            <span v-if="!hideRetail" class="mm-w120">零售价</span>
            <span v-if="!hidePlatformPrice" class="mm-w130">建议零售价</span>
          </div>
          <div v-for="(price, prIdx) in comboPrices" :key="prIdx" class="mm-price">
            <div class="mm-match">
              <template v-for="param in matchableParams()" :key="param.key">
                <span class="mm-match-label">{{ param.name || param.key }}</span>
                <el-select v-model="price.match[param.key.trim()]" clearable placeholder="任意" class="mm-w140">
                  <el-option v-for="opt in param.options || []" :key="opt" :label="opt" :value="opt" />
                </el-select>
              </template>
              <el-button link type="danger" @click="removeCombo(prIdx)">删除</el-button>
            </div>
            <div class="mm-price-fields">
              <span class="mm-unit">{{ defaultUnit(form.capability) }}</span>
              <el-input-number v-model="price.costPrice" :min="0" :precision="4" :controls="false" placeholder="成本价" class="mm-w120" />
              <el-input-number v-if="!hidePlatformPrice" v-model="price.inboundPrice" :min="0" :precision="4" :controls="false" placeholder="进件价" class="mm-w120" />
              <el-input-number v-if="!hideRetail" v-model="price.retailPrice" :min="0" :precision="4" :controls="false" placeholder="零售价" class="mm-w120" />
              <el-input-number v-if="!hidePlatformPrice" v-model="price.suggestPrice" :min="0" :precision="4" :controls="false" placeholder="建议零售价" class="mm-w130" />
            </div>
            <ModelInputPrices
              :price="price"
              :capability="form.capability"
              :input-types="form.inputTypes"
              :hide-retail="hideRetail"
            />
          </div>
        </template>
        <p v-else class="mm-empty">暂无组合价目，点击右上角「添加组合」为不同参数组合单独设置价格。</p>
      </div>

      <template #footer>
        <el-button @click="editVisible = false">取消</el-button>
        <el-button type="primary" @click="confirmEdit">确定</el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="voiceVisible"
      title="编辑音色"
      width="900px"
      append-to-body
      :close-on-click-modal="false"
    >
      <div class="mm-voice-grid">
        <span class="mm-voice-head">标识</span>
        <span class="mm-voice-head">名称</span>
        <span class="mm-voice-head">特征</span>
        <span class="mm-voice-head">年龄</span>
        <span class="mm-voice-head">性别</span>
        <span class="mm-voice-head">语言</span>
        <span class="mm-voice-head">标签</span>
        <span />
        <template v-for="(row, rIdx) in voiceRows" :key="rIdx">
          <el-input v-model="row.value" placeholder="如 alloy" />
          <el-input v-model="row.label" placeholder="如 磁性男声" />
          <el-input v-model="row.description" placeholder="如 低沉厚重" />
          <el-select v-model="row.age" filterable allow-create clearable placeholder="年龄">
            <el-option v-for="age in VOICE_AGES" :key="age" :label="age" :value="age" />
          </el-select>
          <el-select v-model="row.gender" filterable allow-create clearable placeholder="性别">
            <el-option v-for="gender in VOICE_GENDERS" :key="gender" :label="gender" :value="gender" />
          </el-select>
          <el-select
            v-model="row.languages"
            multiple
            filterable
            allow-create
            collapse-tags
            :max-collapse-tags="1"
            placeholder="可多选"
          >
            <el-option v-for="lang in VOICE_LANGUAGES" :key="lang" :label="lang" :value="lang" />
          </el-select>
          <el-select
            v-model="row.tags"
            multiple
            filterable
            allow-create
            collapse-tags
            :max-collapse-tags="1"
            placeholder="回车添加标签"
          />
          <el-button link type="danger" @click="removeVoiceRow(rIdx)">删除</el-button>
        </template>
      </div>
      <el-button class="mm-voice-add" @click="addVoiceRow">+ 添加音色</el-button>
      <template #footer>
        <el-button @click="voiceVisible = false">取消</el-button>
        <el-button type="primary" @click="saveVoices">保存音色</el-button>
      </template>
    </el-dialog>
  </el-dialog>
</template>

<style scoped>
.mm-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
}

.mm-tip {
  margin: 0;
  font-size: 12.5px;
  color: var(--cs-muted, #64748b);
}

.mm-name {
  display: flex;
  flex-direction: column;
  line-height: 1.35;
}

.mm-name__top {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.mm-badge {
  flex: none;
  font-size: 10px;
  line-height: 16px;
  padding: 0 5px;
}

.mm-name span,
.mm-muted {
  font-size: 11.5px;
  color: #98a3b2;
}

.mm-flow {
  font-size: 12px;
  color: #52627a;
}

.mm-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.mm-full {
  width: 100%;
}

.mm-checks {
  display: flex;
  flex-wrap: wrap;
  gap: 2px 12px;
}

.mm-limits {
  padding: 12px 14px;
  margin-bottom: 12px;
  background: #f8fafc;
  border: 1px solid #eef2f8;
  border-radius: 10px;
}

.mm-limit-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px 16px;
}

.mm-limit-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.mm-limit-label {
  font-size: 12.5px;
  color: #52627a;
}

.mm-section {
  padding: 12px 14px;
  margin-bottom: 12px;
  background: #f8fafc;
  border: 1px solid #eef2f8;
  border-radius: 10px;
}

.mm-section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}

.mm-note {
  margin: 0 0 10px;
  padding: 7px 10px;
  font-size: 12px;
  line-height: 1.6;
  color: #5b6b82;
  background: #eef4fb;
  border-radius: 6px;
}

.mm-empty {
  margin: 2px 0;
  font-size: 12px;
  color: #98a3b2;
}

.mm-hint {
  display: block;
  margin-bottom: 6px;
  font-size: 11.5px;
  color: #98a3b2;
}

.mm-price {
  margin-bottom: 12px;
}

.mm-row,
.mm-price-fields,
.mm-match {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 8px;
}

.mm-price-fields :deep(.el-input__inner) {
  text-align: left;
}

.mm-match-label {
  font-size: 12px;
  color: var(--cs-muted, #64748b);
}

.mm-field-head {
  margin-bottom: 4px;
  font-size: 11.5px;
  line-height: 18px;
  color: var(--cs-muted, #64748b);
}

.mm-op {
  width: 40px;
  flex: none;
}

.mm-w70 {
  width: 70px;
  flex: none;
}

.mm-voice-grid {
  display: grid;
  grid-template-columns: 110px 130px minmax(120px, 1fr) 90px 80px 90px minmax(120px, 1fr) 44px;
  align-items: center;
  gap: 8px 10px;
}

.mm-voice-head {
  font-size: 12px;
  color: var(--cs-muted, #64748b);
}

.mm-voice-add {
  margin-top: 12px;
}

.mm-w90 {
  width: 90px;
}

.mm-w110 {
  width: 110px;
}

.mm-w120 {
  width: 120px;
}

.mm-w130 {
  width: 130px;
}

.mm-w140 {
  width: 140px;
}

.mm-w160 {
  width: 160px;
}

.mm-unit-box {
  display: flex;
  flex-direction: column;
  gap: 2px;
  width: 100%;
}

.mm-unit {
  width: 110px;
  flex: none;
  font-size: 12px;
  color: #52627a;
  line-height: 32px;
}

.mm-flex {
  flex: 1;
  min-width: 160px;
}
</style>
