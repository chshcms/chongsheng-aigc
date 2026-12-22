<script setup lang="ts">
// 装修可覆盖标题与副标题：留空时沿用应用默认文案；容器属性控制自带作品区的开关、数量与列数。
const props = defineProps<{
  title?: string
  subtitle?: string
  hideWorks?: boolean
  worksLimit?: number
  worksColumns?: number
  /** 后台画布预览用的示例作品，传入后不再请求真实作品数据。 */
  previewWorks?: AIAsset[]
}>()
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Loading, VideoPause, VideoPlay } from '@element-plus/icons-vue'
import { clientAiApi, type AIAsset, type AICatalogItem, type AIModelParam, type AITask } from '@cs/api-sdk'
import { dateLocale, t } from '../i18n'
import { setAssetDetail } from '../assetDetail'
import { voicePreview } from '../voicePreview'
import { readAsDataUrl, readMediaDuration } from '../utils/media'
import { digitalHumanVariant, priceLabel } from '../utils/modelPrice'
import ModelSelect from './ModelSelect.vue'
import MediaPlayer from './MediaPlayer.vue'

const route = useRoute()
const router = useRouter()
// 作品每行显示列数：跟随容器属性，限制 2~6 列，未配置时默认 4 列。
const worksColumnCount = computed(() => {
  const value = Math.round(Number(props.worksColumns) || 0)
  return value >= 2 && value <= 6 ? value : 4
})
const form = reactive({ prompt: '', drive: 'text' as 'text' | 'audio', mode: 'standard' })
const model = ref('')
// 数字人模型目录：用于读取所选模型的组合价目。
const dhCatalog = ref<AICatalogItem[]>([])
// 形象图片：单个 data URL。
const portrait = ref('')
const portraitInput = ref<HTMLInputElement | null>(null)
// 驱动音频：音频模式下必填。
const audioUrl = ref('')
const audioName = ref('')
const audioDuration = ref(0)
const audioInput = ref<HTMLInputElement | null>(null)
const MAX_IMAGE_BYTES = 5 * 1024 * 1024
const MAX_AUDIO_BYTES = 10 * 1024 * 1024

// 文本驱动音色：来自语音合成目录，试听复用服务端按租户缓存的接口。
interface TtsVoice {
  value: string
  label: string
  description?: string
  age?: string
  gender?: string
  language?: string
  tags?: string[]
}
const voice = ref('')
const voiceOptions = ref<TtsVoice[]>([])
const voicePreviewModel = ref<{ providerKey?: string; model?: string }>({})
const selectedVoiceLabel = computed(
  () => voiceOptions.value.find((item) => item.value === voice.value)?.label || voice.value,
)

async function loadVoices() {
  try {
    const catalog = await clientAiApi.catalog('tts')
    for (const provider of catalog) {
      const specs = provider.models || []
      const spec = specs.find((item) => item.default) || specs[0]
      const param: AIModelParam | undefined = (spec?.paramDefs || []).find((item) => item.key === 'voice')
      const items: TtsVoice[] = (param?.items || []).map((item) => ({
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
      if (!items.length) continue
      voiceOptions.value = items
      voicePreviewModel.value = { providerKey: provider.providerKey, model: spec.key }
      if (!voice.value) voice.value = items[0].value
      return
    }
  } catch {
    voiceOptions.value = []
  }
}

function voiceMeta(item: TtsVoice): string {
  return [item.gender, item.age, item.language, item.description].filter(Boolean).join(' · ')
}

function previewVoice(item: TtsVoice) {
  void voicePreview.play(item.value, { ...voicePreviewModel.value, text: t('speech.voicePreviewText') })
}

onBeforeUnmount(() => voicePreview.stop())

const MODES = computed(() => [
  { label: t('digital.modeFast'), value: 'fast' },
  { label: t('digital.modeStandard'), value: 'standard' },
  { label: '2K', value: '2k' },
  { label: '4K', value: '4k' },
])

const creating = ref(false)
const task = ref<AITask | null>(null)
const works = ref<AIAsset[]>([])
// 画布预览时直接跟随预览数据，改数量/列数后立即刷新，不依赖接口或监听时序。
const shownWorks = computed(() => props.previewWorks ?? works.value)
const loadingWorks = ref(false)
const preview = ref<AIAsset | null>(null)
const previewVisible = ref(false)

const previewPrompt = computed(() => {
  const value = preview.value?.meta?.prompt
  return typeof value === 'string' ? value : ''
})

// 模型选择值 providerKey::model 拆成后端入参。
function modelParams(): { providerKey?: string; model?: string } {
  const [providerKey, key] = model.value.split('::')
  return providerKey && key ? { providerKey, model: key } : {}
}

// 读取当前选中模型的声明，用于按清晰度/时长匹配价目。
function selectedSpec() {
  const [providerKey, modelKey] = model.value.split('::')
  const provider = dhCatalog.value.find((item) => item.providerKey === providerKey)
  return provider?.models.find((item) => item.key === modelKey)
}

// 按当前清晰度与驱动时长匹配价目：文本驱动时 duration 为空，音频驱动取音频秒数。
const estimatedPrice = computed(() =>
  priceLabel(selectedSpec(), {
    mode: digitalHumanVariant(form.mode),
    duration: form.drive === 'audio' && audioDuration.value > 0 ? String(audioDuration.value) : '',
  }),
)

async function loadDhCatalog() {
  try {
    dhCatalog.value = await clientAiApi.catalog('digital_human')
  } catch {
    dhCatalog.value = []
  }
}

async function onPortraitChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (!file.type.startsWith('image/')) {
    ElMessage.warning(t('digital.msgImageFormat'))
    return
  }
  if (file.size > MAX_IMAGE_BYTES) {
    ElMessage.warning(t('digital.msgImageTooLarge'))
    return
  }
  portrait.value = await readAsDataUrl(file)
}

async function onAudioChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (!file.type.startsWith('audio/') && !/\.(mp3|wav)$/i.test(file.name)) {
    ElMessage.warning(t('digital.msgAudioFormat'))
    return
  }
  if (file.size > MAX_AUDIO_BYTES) {
    ElMessage.warning(t('digital.msgAudioTooLarge'))
    return
  }
  const dataUrl = await readAsDataUrl(file)
  audioUrl.value = dataUrl
  audioName.value = file.name
  audioDuration.value = (await readMediaDuration(dataUrl, 'audio')) || 0
}

function clearAudio() {
  audioUrl.value = ''
  audioName.value = ''
  audioDuration.value = 0
}

async function loadWorks() {
  // 后台画布预览：直接使用预览作品，不请求客户接口。
  if (props.previewWorks) {
    works.value = props.previewWorks
    return
  }
  loadingWorks.value = true
  try {
    // 每页条数跟随装修里「我的作品」物料的配置，未配置时默认 12。
    const size = Math.min(100, Math.max(1, Math.round(props.worksLimit || 12)))
    const res = await clientAiApi.assets({ page: 1, pageSize: size, kind: 'digital' })
    works.value = res.list
  } catch {
    works.value = []
  } finally {
    loadingWorks.value = false
  }
}

// 画布修改作品数量/列数时同步预览列表。
watch(
  () => props.previewWorks,
  (list) => {
    if (list) works.value = list
  },
)

// 作品点击：进入作品详情页，与 WAP 端一致。
function openWork(item: AIAsset) {
  setAssetDetail(item, true)
  void router.push('/asset-detail')
}

async function submit() {
  const prompt = form.prompt.trim()
  if (!portrait.value) {
    ElMessage.warning(t('digital.msgPortraitRequired'))
    return
  }
  if (form.drive === 'text' && !prompt) {
    ElMessage.warning(t('digital.msgScriptRequired'))
    return
  }
  if (form.drive === 'audio' && !audioUrl.value) {
    ElMessage.warning(t('digital.msgAudioRequired'))
    return
  }
  if (creating.value) return
  creating.value = true
  task.value = null
  try {
    const created = await clientAiApi.digitalHuman({
      prompt: form.drive === 'text' ? prompt : undefined,
      image: portrait.value,
      audio: form.drive === 'audio' ? audioUrl.value : undefined,
      duration: form.drive === 'audio' ? audioDuration.value || undefined : undefined,
      voice: form.drive === 'text' ? voice.value || undefined : undefined,
      mode: form.mode,
      ...modelParams(),
      scene: 'site.digital-human',
      requestId: `site-digital-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    })
    task.value = created
    await poll(created.id)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('digital.msgFail'))
  } finally {
    creating.value = false
  }
}

async function poll(id: string) {
  for (let i = 0; i < 160; i += 1) {
    const current = await clientAiApi.getTask(id)
    task.value = current
    if (current.status === 'succeeded' || current.status === 'failed' || current.status === 'canceled') {
      if (current.status === 'succeeded') ElMessage.success(t('digital.msgSuccess'))
      if (current.status === 'failed') ElMessage.error(current.errorMsg || t('digital.msgFail'))
      await loadWorks()
      return
    }
    await new Promise((resolve) => setTimeout(resolve, 1500))
  }
}

async function cancel() {
  if (!task.value) return
  try {
    task.value = await clientAiApi.cancelTask(task.value.id)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('digital.msgCancelFail'))
  }
}

onMounted(() => {
  const prompt = String(route.query.prompt || '').trim()
  if (prompt) form.prompt = prompt
  void loadVoices()
  void loadDhCatalog()
  // 容器内已有「我的作品」物料时，自带作品区不渲染，也不再请求作品数据。
  if (!props.hideWorks) void loadWorks()
})
</script>

<template>
  <div>
    <section class="head">
      <div>
        <h2 class="page-title">{{ title || t('digital.title') }}</h2>
        <p class="page-sub">{{ subtitle || t('digital.subtitle') }}</p>
      </div>
      <el-button @click="loadWorks">{{ t('digital.refreshWorks') }}</el-button>
    </section>

    <section class="grid">
      <div class="card panel">
        <el-form label-position="top">
          <el-form-item :label="t('digital.portrait')" required>
            <div class="portrait" @click="portraitInput?.click()">
              <img v-if="portrait" :src="portrait" alt="" />
              <div v-else class="portrait-empty">
                <span class="portrait-plus">＋</span>
                <small>{{ t('digital.uploadPortrait') }}</small>
                <p class="tip">{{ t('digital.portraitTip') }}</p>
              </div>
              <i v-if="portrait" class="portrait-remove" @click.stop="portrait = ''">×</i>
            </div>
            <input ref="portraitInput" type="file" accept="image/*" class="file-input" @change="onPortraitChange" />
          </el-form-item>

          <el-form-item :label="t('digital.driveMode')">
            <el-radio-group v-model="form.drive">
              <el-radio-button value="text">{{ t('digital.driveText') }}</el-radio-button>
              <el-radio-button value="audio">{{ t('digital.driveAudio') }}</el-radio-button>
            </el-radio-group>
          </el-form-item>

          <el-form-item v-if="form.drive === 'text'" :label="t('digital.script')" required>
            <el-input
              v-model="form.prompt"
              type="textarea"
              :rows="5"
              maxlength="300"
              show-word-limit
              :placeholder="t('digital.scriptPlaceholder')"
            />
          </el-form-item>

          <el-form-item v-if="form.drive === 'text' && voiceOptions.length" :label="t('ai.voice')">
            <el-popover placement="bottom-start" :width="360" trigger="click" :teleported="false">
              <template #reference>
                <button type="button" class="voice-trigger">
                  <span class="voice-trigger__name">{{ selectedVoiceLabel }}</span>
                  <span class="voice-trigger__arrow">▾</span>
                </button>
              </template>
              <div class="voice-list">
                <div
                  v-for="item in voiceOptions"
                  :key="item.value"
                  class="voice-item"
                  :class="{ 'is-active': voice === item.value }"
                  role="button"
                  tabindex="0"
                  @click="voice = item.value"
                  @keydown.enter="voice = item.value"
                >
                  <div class="voice-item__main">
                    <span class="voice-item__name">{{ item.label }}</span>
                    <span v-if="voiceMeta(item)" class="voice-item__desc">{{ voiceMeta(item) }}</span>
                  </div>
                  <button
                    type="button"
                    class="voice-item__play"
                    :title="t('speech.voicePreview')"
                    @click.stop="previewVoice(item)"
                  >
                    <el-icon v-if="voicePreview.loadingVoice.value === item.value" class="is-loading" :size="14"><Loading /></el-icon>
                    <el-icon v-else-if="voicePreview.playingVoice.value === item.value" :size="14"><VideoPause /></el-icon>
                    <el-icon v-else :size="14"><VideoPlay /></el-icon>
                  </button>
                </div>
              </div>
            </el-popover>
          </el-form-item>

          <el-form-item v-if="form.drive === 'audio'" :label="t('digital.audio')" required>
            <div class="audio-box" @click="audioInput?.click()">
              <template v-if="audioName">
                <span class="audio-name">{{ audioName }}</span>
                <small v-if="audioDuration">{{ audioDuration.toFixed(1) }}s</small>
                <i class="audio-remove" @click.stop="clearAudio">×</i>
              </template>
              <template v-else>
                <span class="audio-cta">＋ {{ t('digital.uploadAudio') }}</span>
                <small class="tip">{{ t('digital.audioTip') }}</small>
              </template>
            </div>
            <audio v-if="audioUrl" :src="audioUrl" class="audio-player" controls @click.stop />
            <input
              ref="audioInput"
              type="file"
              accept="audio/mpeg,audio/wav,audio/x-wav,.mp3,.wav"
              class="file-input"
              @change="onAudioChange"
            />
          </el-form-item>

          <el-form-item :label="t('digital.resolution')">
            <el-radio-group v-model="form.mode">
              <el-radio-button v-for="item in MODES" :key="item.value" :value="item.value">
                {{ item.label }}
              </el-radio-button>
            </el-radio-group>
          </el-form-item>

          <el-form-item :label="t('ai.model')">
            <ModelSelect v-model="model" capability="digital_human" />
          </el-form-item>
        </el-form>

        <p v-if="estimatedPrice" class="estimate">{{ estimatedPrice }}</p>
        <div class="actions">
          <el-button type="primary" :loading="creating" @click="submit">{{ t('digital.startGenerate') }}</el-button>
          <el-button v-if="task && (task.status === 'queued' || task.status === 'running')" @click="cancel">
            {{ t('digital.cancelTask') }}
          </el-button>
        </div>

        <div v-if="task" class="task">
          <div class="task-head">
            <span>{{ t('digital.task') }} {{ task.id.slice(-6) }}</span>
            <el-tag
              size="small"
              :type="task.status === 'succeeded' ? 'success' : task.status === 'failed' ? 'danger' : 'warning'"
            >
              {{ task.status }}
            </el-tag>
          </div>
          <el-progress :percentage="task.progress" :status="task.status === 'failed' ? 'exception' : undefined" />
          <small v-if="task.errorMsg" class="error">{{ task.errorMsg }}</small>
        </div>
      </div>

      <div class="card panel">
        <h3 class="panel-title">{{ t('video.currentResult') }}</h3>
        <div v-if="task?.assets?.length" class="preview">
          <video v-for="asset in task.assets" :key="asset.id" class="video" :src="asset.url" controls playsinline />
          <a class="download" :href="task.assets[0].url" target="_blank" rel="noreferrer">{{ t('digital.download') }}</a>
        </div>
        <div v-else class="placeholder">
          <span>{{ t('digital.resultPlaceholder') }}</span>
        </div>
      </div>
    </section>

    <section v-if="!hideWorks" class="works">
      <div class="works-head">
        <h3>{{ t('digital.myVideos') }}</h3>
        <button type="button" class="works-more" @click="router.push('/assets')">{{ t('works.more') }}</button>
      </div>
      <div
        v-loading="loadingWorks"
        class="gallery"
        :style="{ gridTemplateColumns: `repeat(${worksColumnCount}, minmax(0, 1fr))` }"
      >
        <button v-for="asset in shownWorks" :key="asset.id" type="button" class="work" @click="openWork(asset)">
          <span class="work-cover">
            <img v-if="asset.thumbUrl" class="work-frame" :src="asset.thumbUrl" alt="" />
            <video v-else class="work-frame" :src="`${asset.url}#t=0.1`" muted playsinline preload="metadata" />
            <span class="work-play">▶</span>
          </span>
          <small>{{ new Date(asset.createdAt).toLocaleString(dateLocale(), { hour12: false }) }}</small>
        </button>
        <el-empty v-if="!loadingWorks && !shownWorks.length" :description="t('digital.noWorks')" />
      </div>
    </section>

    <el-dialog v-model="previewVisible" :title="t('digital.myVideos')" width="760px" destroy-on-close>
      <template v-if="preview">
        <MediaPlayer :src="preview.url" kind="video" />
        <p v-if="previewPrompt" class="work-prompt">{{ previewPrompt }}</p>
        <div class="work-dialog-meta">
          <span>{{ new Date(preview.createdAt).toLocaleString(dateLocale(), { hour12: false }) }}</span>
          <a :href="preview.url" target="_blank" rel="noreferrer" download>{{ t('digital.download') }}</a>
        </div>
      </template>
    </el-dialog>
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
  grid-template-columns: minmax(0, 1fr) minmax(300px, 0.9fr);
  gap: 16px;
}

.card {
  padding: 20px;
  border-radius: 16px;
  background: var(--site-surface);
  border: 1px solid var(--site-line);
}

.panel-title {
  margin: 0 0 12px;
  font-size: 15px;
}

.file-input {
  display: none;
}

.portrait {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  height: 148px;
  border: 1px dashed var(--site-line);
  border-radius: 12px;
  overflow: hidden;
  cursor: pointer;
  background: var(--site-surface-soft);
}

.portrait img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.portrait-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--site-muted);
  text-align: center;
  padding: 0 10px;
}

.portrait-plus {
  font-size: 22px;
  line-height: 1;
}

.portrait-remove {
  position: absolute;
  top: 4px;
  right: 4px;
  width: 18px;
  height: 18px;
  line-height: 18px;
  text-align: center;
  border-radius: 50%;
  background: rgba(0, 0, 0, 0.5);
  color: #fff;
  font-size: 11px;
  font-style: normal;
  cursor: pointer;
}

.tip {
  font-size: 11.5px;
  color: var(--site-muted);
  margin: 0;
  padding: 0;
}

.audio-box {
  position: relative;
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 12px 14px;
  border: 1px dashed var(--site-line);
  border-radius: 10px;
  background: var(--site-surface-soft);
  cursor: pointer;
  font-size: 12.5px;
  color: var(--site-muted);
}

.audio-name {
  color: var(--site-ink);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.audio-remove {
  margin-left: auto;
  width: 16px;
  height: 16px;
  line-height: 16px;
  text-align: center;
  border-radius: 50%;
  background: rgba(0, 0, 0, 0.45);
  color: #fff;
  font-size: 11px;
  font-style: normal;
}

.audio-player {
  width: 100%;
  margin-top: 8px;
}

.estimate {
  margin: 0 0 10px;
  font-size: 12.5px;
  color: var(--site-muted);
}

.actions {
  display: flex;
  gap: 10px;
}

.task {
  margin-top: 16px;
  padding: 12px;
  border-radius: 10px;
  background: var(--site-surface-soft);
}

.task-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
  font-size: 12.5px;
  color: var(--site-muted);
}

.error {
  display: block;
  margin-top: 6px;
  color: #c2410c;
  font-size: 12px;
}

.preview {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.video {
  width: 100%;
  max-height: 380px;
  border-radius: 12px;
  background: #0b1220;
}

.download {
  font-size: 12.5px;
  color: var(--site-brand);
  text-decoration: none;
}

.placeholder {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 240px;
  border-radius: 12px;
  background: var(--site-surface-soft);
  color: var(--site-muted);
  font-size: 12.5px;
}

.works {
  margin-top: 22px;
}

.works-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.works-head h3 {
  margin: 0;
  font-size: 16px;
}

.works-head span {
  font-size: 12px;
  color: var(--site-muted);
}

.works-more {
  padding: 0;
  border: 0;
  background: none;
  font-size: 12px;
  color: var(--site-muted);
  cursor: pointer;
}

.works-more:hover {
  color: var(--el-color-primary, #6366f1);
}

.gallery {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  min-height: 120px;
}

.work {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 0;
  border: 0;
  background: transparent;
  text-align: left;
  cursor: pointer;
}

.work-cover {
  position: relative;
  display: grid;
  place-items: center;
  width: 100%;
  aspect-ratio: 1 / 1;
  border-radius: 12px;
  overflow: hidden;
  background: #0b1220;
}

.work-frame {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.work-play {
  position: absolute;
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  border-radius: 50%;
  background: rgba(0, 0, 0, 0.45);
  color: #fff;
  font-size: 13px;
}

.work-prompt {
  margin: 10px 0 0;
  font-size: 12.5px;
  color: var(--site-muted);
}

.work-dialog-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 10px;
  font-size: 12px;
  color: var(--site-muted);
}

/* 音色选择：触发器展示当前音色，弹层内展示属性并支持试听 */
.voice-trigger {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 180px;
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

.voice-trigger__name {
  flex: 1;
  overflow: hidden;
  font-size: 13px;
  color: var(--el-text-color-primary, #303133);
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
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.voice-item__name {
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-primary, #303133);
}

.voice-item__desc {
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

.voice-item__play:hover {
  background: rgba(107, 140, 255, 0.24);
}

@media (max-width: 900px) {
  .grid {
    grid-template-columns: 1fr;
  }

  .gallery {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
