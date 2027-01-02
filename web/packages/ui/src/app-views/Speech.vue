<script setup lang="ts">
// 装修可覆盖标题与副标题：留空时沿用应用默认文案；容器属性控制自带作品区的开关与数量。
const props = defineProps<{
  title?: string
  subtitle?: string
  hideWorks?: boolean
  worksLimit?: number
  worksColumns?: number
  /** 后台画布预览用的示例作品，传入后不再请求真实作品数据。 */
  previewWorks?: AIAsset[]
}>()
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import type { UploadFile } from 'element-plus'
import { DocumentCopy, Loading, Microphone, UploadFilled, VideoPause, VideoPlay } from '@element-plus/icons-vue'
import { clientAiApi, type AIAsset, type AICatalogItem, type TranscriptionResult } from '@cs/api-sdk'
import { dateLocale, t } from '../i18n'
import { appInput } from '../appInput'
import { setAssetDetail } from '../assetDetail'
import { voicePreview } from '../voicePreview'
import { priceLabel } from '../utils/modelPrice'
import ModelSelect from './ModelSelect.vue'

const route = useRoute()
const router = useRouter()

// 我的作品：展示本人语音合成作品，数量跟随应用容器配置。
const works = ref<AIAsset[]>([])
const worksLoading = ref(false)
const shownWorks = computed(() => props.previewWorks ?? works.value)
const worksCount = computed(() => {
  const value = Math.round(Number(props.worksLimit) || 0)
  return value > 0 ? Math.min(value, 24) : 12
})

async function loadWorks() {
  if (props.hideWorks) return
  // 后台画布预览：直接使用预览作品，不请求客户接口。
  if (props.previewWorks) {
    works.value = props.previewWorks
    return
  }
  worksLoading.value = true
  try {
    const res = await clientAiApi.assets({ page: 1, pageSize: worksCount.value, kind: 'tts' })
    works.value = res.list || []
  } catch {
    works.value = []
  } finally {
    worksLoading.value = false
  }
}

function workTitle(item: AIAsset): string {
  const value = item.meta?.prompt
  if (typeof value === 'string' && value.trim()) {
    const text = value.trim()
    return text.length > 40 ? `${text.slice(0, 40)}…` : text
  }
  return t('speech.workTitle')
}

function workMeta(item: AIAsset): string {
  const voice = typeof item.meta?.voice === 'string' && item.meta.voice ? item.meta.voice : t('speech.tts')
  const date = item.createdAt ? new Date(item.createdAt).toLocaleString(dateLocale(), { hour12: false }) : ''
  return date ? `${voice} · ${date}` : voice
}

// 作品点击：进入作品详情页，与 WAP 端一致。
function openWork(item: AIAsset) {
  setAssetDetail(item, true)
  void router.push('/asset-detail')
}

watch(
  () => [props.hideWorks, props.worksLimit],
  () => {
    void loadWorks()
  },
)

interface VoiceOption {
  value: string
  label: string
  description?: string
  age?: string
  gender?: string
  language?: string
  tags?: string[]
}

// 未取到模型参数时的兜底音色（OpenAI 兼容）。
const defaultVoices = computed<VoiceOption[]>(() => [
  { value: 'alloy', label: t('speech.voiceAlloy') },
  { value: 'echo', label: t('speech.voiceEcho') },
  { value: 'fable', label: t('speech.voiceFable') },
  { value: 'nova', label: t('speech.voiceNova') },
  { value: 'shimmer', label: t('speech.voiceShimmer') },
])

const catalog = ref<AICatalogItem[]>([])

// 当前模型定义的音色参数，音色列表跟随模型切换。
const modelVoiceParam = computed(() => {
  const [providerKey, key] = model.value.split('::')
  const provider = catalog.value.find((item) => item.providerKey === providerKey)
  const spec = provider?.models.find((item) => item.key === key)
  return spec?.paramDefs?.find((item) => item.key === 'voice')
})

const voices = computed<VoiceOption[]>(() => {
  const param = modelVoiceParam.value
  const items: VoiceOption[] = (param?.items || []).map((item) => ({
    value: item.value,
    label: item.label || item.value,
    description: item.description || '',
    age: item.age || '',
    gender: item.gender || '',
    language: item.language || '',
    tags: item.tags || [],
  }))
  if (items.length) return items
  const options: VoiceOption[] = (param?.options || []).map((value) => ({ value, label: value }))
  if (options.length) return options
  return defaultVoices.value
})

const selectedVoice = computed(() => voices.value.find((item) => item.value === form.value.voice))
// 音色属性标签：性别 / 年龄 / 语言，附加模型配置的自定义标签。
function voiceTags(item: VoiceOption): string[] {
  return [item.gender, item.age, item.language, ...(item.tags || [])].filter(
    (value): value is string => Boolean(value),
  )
}
function voiceMeta(item: VoiceOption): string {
  return [item.gender, item.age, item.language].filter(Boolean).join(' · ')
}
type SpeechExpressionKey = 'dialect' | 'emotion' | 'role' | 'tone'

function modelParamDef(key: string) {
  return ttsSpec.value?.paramDefs?.find((item) => item.key === key)
}
function speechParamOptions(key: string): { value: string; label: string }[] {
  const param = modelParamDef(key)
  const items = (param?.items || []).map((item) => ({ value: item.value, label: item.label || item.value }))
  if (items.length) return items
  return (param?.options || []).map((value) => ({ value, label: value }))
}
const expressionFields = computed(() => {
  const defs: { key: SpeechExpressionKey; label: string }[] = [
    { key: 'dialect', label: t('speech.dialect') },
    { key: 'emotion', label: t('speech.emotion') },
    { key: 'role', label: t('speech.role') },
    { key: 'tone', label: t('speech.tone') },
  ]
  return defs
    .map((item) => ({ ...item, options: speechParamOptions(item.key) }))
    .filter((item) => item.options.length > 0)
})
const expressionParams = computed<Partial<Record<SpeechExpressionKey, string>>>(() => {
  const out: Partial<Record<SpeechExpressionKey, string>> = {}
  for (const key of ['dialect', 'emotion', 'role', 'tone'] as SpeechExpressionKey[]) {
    const value = form.value[key]
    if (value && speechParamOptions(key).some((item) => item.value === value)) out[key] = value
  }
  return out
})
// 试听文案：短句即可，合成结果按音色与表达配置缓存复用。
const previewVoice = (voice: string) => {
  void voicePreview.play(voice, { ...modelParams(), ...expressionParams.value, text: t('speech.voicePreviewText') })
}
onBeforeUnmount(() => voicePreview.stop())

const tab = ref<'tts' | 'asr'>('tts')

const form = ref({
  text: '',
  voice: 'alloy',
  format: 'mp3',
  dialect: '',
  emotion: '',
  role: '',
  tone: '',
})
const loading = ref(false)
const asset = ref<AIAsset | null>(null)
const model = ref('')

// 模型选择值 providerKey::model 拆成后端入参。
function modelParams(): { providerKey?: string; model?: string } {
  const [providerKey, key] = model.value.split('::')
  return providerKey && key ? { providerKey, model: key } : {}
}

const canSubmit = computed(() => form.value.text.trim().length > 0 && !loading.value)
const voiceLabel = computed(() => voices.value.find((item) => item.value === form.value.voice)?.label || form.value.voice)

// 语音合成：按当前音色匹配模型价目，无价格时不展示。
const ttsSpec = computed(() => {
  const [providerKey, key] = model.value.split('::')
  const provider = catalog.value.find((item) => item.providerKey === providerKey)
  return provider?.models.find((item) => item.key === key)
})
const estimatedPrice = computed(() => priceLabel(ttsSpec.value, { voice: form.value.voice }))

onMounted(() => {
  // 装修 AI 创作区跳转时带入的提示词。
  const prompt = String(route.query.prompt || '').trim()
  if (prompt) form.value.text = prompt
  // 读取语音合成目录，音色按所选模型的参数定义动态展示。
  clientAiApi
    .catalog('tts')
    .then((list) => {
      catalog.value = list
    })
    .catch(() => {
      catalog.value = []
    })
  void loadWorks()
})

// 页面物料点击后把文案写入输入框，应用界面无需重新挂载。
watch(
  () => appInput.seq,
  () => {
    if (appInput.code !== 'speech') return
    tab.value = 'tts'
    form.value.text = appInput.text
  },
)

// 切换模型后如果当前音色不属于新模型，重置为该模型的默认音色或首个音色。
watch(
  () => [model.value, voices.value] as const,
  () => {
    const list = voices.value
    if (!list.length) return
    if (list.some((item) => item.value === form.value.voice)) return
    const preferred = modelVoiceParam.value?.default || ''
    form.value.voice =
      (preferred && list.some((item) => item.value === preferred) ? preferred : list[0].value)
  },
)
// 切换模型后清理新模型不支持的方言/情感/角色/语气选项。
watch(
  () => [model.value, catalog.value] as const,
  () => {
    for (const key of ['dialect', 'emotion', 'role', 'tone'] as SpeechExpressionKey[]) {
      const value = form.value[key]
      if (!value) continue
      if (!speechParamOptions(key).some((item) => item.value === value)) form.value[key] = ''
    }
  },
)
// 以实际返回的 MIME 为准，避免上游未按请求格式输出时展示错误。
const resultFormat = computed(() => {
  const mime = asset.value?.mime || ''
  if (mime.includes('wav')) return 'WAV'
  if (mime.includes('ogg')) return 'OGG'
  if (mime.includes('aac')) return 'AAC'
  if (mime.includes('flac')) return 'FLAC'
  return 'MP3'
})

const asrFile = ref<File | null>(null)
const asrName = ref('')
const asrLoading = ref(false)
const asrResult = ref<TranscriptionResult | null>(null)
const asrLanguage = ref('')
// 语音识别模型：值 providerKey::model，由 ModelSelect 按 asr 能力加载。
const asrModel = ref('')

async function generate() {
  if (!canSubmit.value) return
  loading.value = true
  try {
    asset.value = await clientAiApi.speech({
      text: form.value.text.trim(),
      voice: form.value.voice,
      format: form.value.format,
      ...modelParams(),
      ...expressionParams.value,
    })
    ElMessage.success(t('speech.msgTtsSuccess'))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('speech.msgTtsFail'))
  } finally {
    loading.value = false
  }
}

function useSample() {
  form.value.text = t('speech.sampleText')
}

function onFileChange(file: UploadFile) {
  asrFile.value = file.raw || null
  asrName.value = file.name
  asrResult.value = null
}

function onFileRemove() {
  asrFile.value = null
  asrName.value = ''
  asrResult.value = null
}

async function transcribe() {
  if (!asrFile.value) {
    ElMessage.warning(t('speech.msgAudioRequired'))
    return
  }
  asrLoading.value = true
  try {
    const [providerKey, key] = asrModel.value.split('::')
    asrResult.value = await clientAiApi.transcribe(asrFile.value, {
      language: asrLanguage.value || undefined,
      ...(providerKey && key ? { providerKey, model: key } : {}),
    })
    ElMessage.success(t('speech.msgAsrSuccess'))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('speech.msgAsrFail'))
  } finally {
    asrLoading.value = false
  }
}

async function copyText() {
  if (!asrResult.value) return
  try {
    await navigator.clipboard.writeText(asrResult.value.text)
    ElMessage.success(t('speech.msgCopied'))
  } catch {
    ElMessage.warning(t('speech.msgCopyFail'))
  }
}
</script>

<template>
  <div class="speech-page">
    <section class="head">
      <div>
        <h2 class="page-title">{{ title || t('speech.title') }}</h2>
        <p class="page-sub">{{ subtitle || t('speech.subtitle') }}</p>
      </div>
      <el-tag effect="plain">{{ tab === 'tts' ? t('speech.tts') : t('speech.asr') }}</el-tag>
    </section>

    <section class="switcher">
      <button :class="{ active: tab === 'tts' }" @click="tab = 'tts'">{{ t('speech.tts') }}</button>
      <button :class="{ active: tab === 'asr' }" @click="tab = 'asr'">{{ t('speech.asr') }}</button>
    </section>

    <div v-if="tab === 'tts'" class="grid">
      <section class="card editor">
        <div class="editor-head">
          <h3>{{ t('speech.synthesisText') }}</h3>
          <el-button link type="primary" @click="useSample">{{ t('speech.insertSample') }}</el-button>
        </div>
        <el-input
          v-model="form.text"
          type="textarea"
          :rows="10"
          maxlength="2000"
          show-word-limit
          resize="none"
          :placeholder="t('speech.textPlaceholder')"
        />
        <div class="options">
          <div class="option">
            <span>{{ t('ai.model') }}</span>
            <ModelSelect v-model="model" capability="tts" />
          </div>
          <div class="option">
            <span>{{ t('ai.voice') }}</span>
            <!-- 音色弹层：展示性别、年龄、语言等属性，并支持逐条试听 -->
            <el-popover placement="bottom-start" :width="360" trigger="click" :teleported="false">
              <template #reference>
                <button type="button" class="voice-trigger">
                  <span class="voice-trigger__text">
                    <span class="voice-trigger__name">{{ voiceLabel }} {{ selectedVoice && voiceMeta(selectedVoice) ? voiceMeta(selectedVoice) : '' }}</span>
                  </span>
                  <span class="voice-trigger__arrow">▾</span>
                </button>
              </template>
              <div class="voice-list">
                <div
                  v-for="item in voices"
                  :key="item.value"
                  class="voice-item"
                  :class="{ 'is-active': form.voice === item.value }"
                  role="button"
                  tabindex="0"
                  @click="form.voice = item.value"
                  @keydown.enter="form.voice = item.value"
                >
                  <div class="voice-item__main">
                    <div class="voice-item__top">
                      <span class="voice-item__name">{{ item.label }}</span>
                      <span v-for="tag in voiceTags(item)" :key="tag" class="voice-item__tag">{{ tag }}</span>
                    </div>
                    <p v-if="item.description" class="voice-item__desc">{{ item.description }}</p>
                  </div>
                  <button
                    type="button"
                    class="voice-item__play"
                    :class="{ 'is-playing': voicePreview.playingVoice.value === item.value }"
                    :title="t('speech.voicePreview')"
                    @click.stop="previewVoice(item.value)"
                  >
                    <el-icon v-if="voicePreview.loadingVoice.value === item.value" class="is-loading" :size="14"><Loading /></el-icon>
                    <el-icon v-else-if="voicePreview.playingVoice.value === item.value" :size="14"><VideoPause /></el-icon>
                    <el-icon v-else :size="14"><VideoPlay /></el-icon>
                  </button>
                </div>
              </div>
            </el-popover>
          </div>
          <div v-for="field in expressionFields" :key="field.key" class="option">
            <span>{{ field.label }}</span>
            <el-select v-model="form[field.key]" clearable :placeholder="t('speech.auto')" size="default">
              <el-option v-for="item in field.options" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </div>
          <div class="option">
            <span>{{ t('speech.format') }}</span>
            <el-select v-model="form.format" size="default">
              <el-option label="MP3" value="mp3" />
              <el-option label="WAV" value="wav" />
            </el-select>
          </div>
        </div>
        <p v-if="estimatedPrice" class="estimate">{{ estimatedPrice }}</p>
        <el-button type="primary" size="large" class="submit" :loading="loading" :disabled="!canSubmit" @click="generate">
          {{ t('speech.generate') }}
        </el-button>
      </section>

      <section class="card result">
        <h3>{{ t('speech.result') }}</h3>
        <template v-if="asset">
          <audio class="player" :src="asset.url" controls />
          <div class="meta">
            <span>{{ voiceLabel }} · {{ resultFormat }}</span>
            <a :href="asset.url" target="_blank" rel="noreferrer">{{ t('speech.downloadAudio') }}</a>
          </div>
          <p class="tip">{{ t('speech.tip') }}</p>
        </template>
        <div v-else class="empty">
          <el-icon class="empty-icon"><Microphone /></el-icon>
          <p>{{ t('speech.emptyResult') }}</p>
          <small>{{ t('speech.demoTip') }}</small>
        </div>
      </section>
    </div>

    <div v-else class="grid">
      <section class="card editor">
        <div class="editor-head">
          <h3>{{ t('speech.uploadAudio') }}</h3>
          <el-button link type="primary" @click="onFileRemove" :disabled="!asrFile">{{ t('speech.clear') }}</el-button>
        </div>
        <el-upload
          drag
          action="#"
          :auto-upload="false"
          :limit="1"
          accept="audio/*"
          :show-file-list="false"
          :on-change="onFileChange"
          :on-exceed="() => ElMessage.warning(t('speech.msgClearFirst'))"
          class="uploader"
        >
          <el-icon class="upload-icon"><UploadFilled /></el-icon>
          <div class="upload-text">
            <p>{{ asrName || t('speech.uploadHint') }}</p>
            <small>{{ t('speech.uploadTip') }}</small>
          </div>
        </el-upload>
        <div class="options">
          <div class="option">
            <span>{{ t('speech.language') }}</span>
            <el-select v-model="asrLanguage" size="default">
              <el-option :label="t('speech.autoDetect')" value="" />
              <el-option :label="t('speech.langZh')" value="zh" />
              <el-option :label="t('speech.langEn')" value="en" />
            </el-select>
          </div>
          <div class="option">
            <span>{{ t('ai.model') }}</span>
            <ModelSelect v-model="asrModel" capability="asr" />
          </div>
        </div>
        <el-button type="primary" size="large" class="submit" :loading="asrLoading" :disabled="!asrFile" @click="transcribe">
          {{ t('speech.startAsr') }}
        </el-button>
      </section>

      <section class="card result">
        <div class="editor-head">
          <h3>{{ t('speech.asrResult') }}</h3>
          <el-button v-if="asrResult" link type="primary" @click="copyText">
            <el-icon><DocumentCopy /></el-icon>
            {{ t('speech.copyText') }}
          </el-button>
        </div>
        <template v-if="asrResult">
          <p class="transcript">{{ asrResult.text }}</p>
          <div class="meta">
            <span>{{ asrResult.provider }} · {{ asrResult.model }}</span>
            <span v-if="asrResult.duration">{{ t('speech.aboutSeconds').replace('{n}', String(Math.round(asrResult.duration))) }}</span>
          </div>
        </template>
        <div v-else class="empty">
          <el-icon class="empty-icon"><Microphone /></el-icon>
          <p>{{ t('speech.asrEmpty') }}</p>
          <small>{{ t('speech.asrDemoTip') }}</small>
        </div>
      </section>
    </div>

    <section v-if="!hideWorks" class="card works">
      <div class="works-head">
        <h3>{{ t('speech.myWorks') }}</h3>
        <button type="button" class="works-more" @click="router.push('/assets')">{{ t('works.more') }}</button>
      </div>
      <p v-if="worksLoading" class="works-muted">{{ t('works.loadingMore') }}</p>
      <p v-else-if="!shownWorks.length" class="works-muted">{{ t('speech.noWorks') }}</p>
      <div v-else class="works-list">
        <button v-for="item in shownWorks" :key="item.id" type="button" class="works-row" @click="openWork(item)">
          <span class="works-cover">
            <img v-if="item.thumbUrl" :src="item.thumbUrl" alt="" />
            <span v-else class="works-glyph">♪</span>
          </span>
          <span class="works-info">
            <span class="works-name">{{ workTitle(item) }}</span>
            <small>{{ workMeta(item) }}</small>
          </span>
          <span class="works-arrow">›</span>
        </button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: 16px;
}

.grid {
  display: grid;
  grid-template-columns: minmax(0, 1.3fr) minmax(280px, 0.7fr);
  gap: 16px;
}

.switcher {
  display: flex;
  gap: 6px;
  margin-bottom: 14px;
}

.switcher button {
  border: 0;
  background: transparent;
  padding: 8px 16px;
  border-radius: 9px;
  font-size: 13.5px;
  color: var(--site-muted);
  cursor: pointer;
}

.switcher button.active {
  background: var(--site-surface);
  color: var(--site-ink);
  font-weight: 600;
  box-shadow: 0 1px 4px rgba(19, 36, 63, 0.08);
}

.uploader {
  display: block;
}

.uploader :deep(.el-upload-dragger) {
  padding: 28px 16px;
  border-radius: 14px;
  border-color: var(--site-line);
  background: var(--site-surface-soft);
}

.upload-icon {
  font-size: 32px;
  color: var(--site-muted);
}

.upload-text p {
  margin: 8px 0 4px;
  font-size: 13px;
  color: #435064;
}

.upload-text small {
  font-size: 11.5px;
  color: var(--site-muted);
}

.transcript {
  margin: 0 0 12px;
  padding: 14px;
  border-radius: 12px;
  background: #f7f9fd;
  font-size: 13.5px;
  line-height: 1.8;
  color: #2c3a4d;
  white-space: pre-wrap;
  word-break: break-word;
}

.card {
  padding: 20px;
  border-radius: 16px;
  background: var(--site-surface);
  border: 1px solid #e9eef6;
}

.editor-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.card h3 {
  margin: 0 0 12px;
  font-size: 15px;
}

.options {
  display: flex;
  align-items: center;
  gap: 16px;
  margin-top: 14px;
}

.option {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
  color: var(--site-muted);
}

.option :deep(.el-select) {
  width: 132px;
}

/* 音色选择：触发器展示当前音色与属性，弹层内支持试听 */
.voice-trigger {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 168px;
  max-width: 240px;
  padding: 6px 10px;
  border: 1px solid var(--el-border-color, #dcdfe6);
  border-radius: 8px;
  background: var(--el-bg-color, #fff);
  font-family: inherit;
  text-align: left;
  cursor: pointer;
  transition: border-color 0.15s ease;
}

.voice-trigger:hover {
  border-color: var(--site-brand, #4b6bff);
}

.voice-trigger__text {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}

.voice-trigger__name {
  overflow: hidden;
  font-size: 13px;
  color: var(--el-text-color-primary, #303133);
  white-space: nowrap;
  text-overflow: ellipsis;
}

.voice-trigger__text small {
  overflow: hidden;
  font-size: 11px;
  color: var(--site-muted, #909399);
  white-space: nowrap;
  text-overflow: ellipsis;
}

.voice-trigger__arrow {
  flex: none;
  font-size: 11px;
  color: var(--site-muted, #909399);
}

.voice-list {
  max-height: 340px;
  margin: -4px;
  overflow-y: auto;
}

.voice-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px;
  border-radius: 10px;
  cursor: pointer;
}

.voice-item:hover {
  background: var(--el-fill-color-light, #f5f7fa);
}

.voice-item.is-active {
  background: var(--el-color-primary-light-9, #ecf5ff);
}

.voice-item__main {
  flex: 1;
  min-width: 0;
}

.voice-item__top {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.voice-item__name {
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-primary, #303133);
}

.voice-item__tag {
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba(107, 140, 255, 0.12);
  font-size: 11px;
  color: #5b6b8c;
}

.voice-item__desc {
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.4;
  color: var(--site-muted, #909399);
}

.voice-item__play {
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 50%;
  background: rgba(107, 140, 255, 0.12);
  color: var(--site-brand, #4b6bff);
  cursor: pointer;
}

.voice-item__play:hover,
.voice-item__play.is-playing {
  background: rgba(107, 140, 255, 0.24);
}

.count {
  margin-left: auto;
  font-size: 12px;
  color: var(--site-muted);
}

.estimate {
  margin: 14px 0 0;
  font-size: 12.5px;
  color: var(--site-muted);
}

.submit {
  width: 100%;
  margin-top: 16px;
}

.result {
  display: flex;
  flex-direction: column;
}

.player {
  width: 100%;
  margin: 4px 0 14px;
}

.meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12.5px;
  color: var(--site-muted);
}

.meta a {
  color: var(--site-brand);
  text-decoration: none;
}

.tip {
  margin: 10px 0 0;
  font-size: 11.5px;
  color: var(--site-muted);
}

.empty {
  display: flex;
  flex: 1;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 220px;
  color: var(--site-muted);
  text-align: center;
}

.empty-icon {
  font-size: 34px;
  color: var(--site-muted);
}

.empty p {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--site-muted);
}

.empty small {
  font-size: 11.5px;
}

@media (max-width: 900px) {
  .grid {
    grid-template-columns: 1fr;
  }

  .options {
    flex-wrap: wrap;
  }
}

/* 我的作品：标题 + 更多，列表行展示配音作品。 */
.works {
  margin-top: 16px;
}

.works-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
}

.works-head h3 {
  margin: 0;
  font-size: 15px;
}

.works-more {
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--site-muted);
  font-size: 12.5px;
  cursor: pointer;
}

.works-more:hover {
  color: var(--el-color-primary);
}

.works-muted {
  margin: 6px 0;
  color: var(--site-muted);
  font-size: 13px;
}

.works-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.works-row {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  padding: 8px;
  border: 0;
  border-radius: 12px;
  background: var(--site-surface-soft, #f7f9fd);
  text-align: left;
  cursor: pointer;
}

.works-row:hover {
  background: #eef3fb;
}

.works-cover {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  flex: none;
  overflow: hidden;
  border-radius: 10px;
  background: linear-gradient(135deg, #dbe7ff 0%, #8fb2ff 100%);
}

.works-cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.works-glyph {
  font-size: 20px;
  color: #fff;
}

.works-info {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: column;
  gap: 3px;
}

.works-name {
  overflow: hidden;
  font-size: 13.5px;
  color: #2c3a4d;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.works-info small {
  font-size: 11.5px;
  color: var(--site-muted);
}

.works-arrow {
  color: var(--site-muted);
  font-size: 18px;
}
</style>
