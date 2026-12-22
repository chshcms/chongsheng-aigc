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
import { onMounted, computed, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { clientAiApi, type AIAsset, type AICatalogItem, type AITask } from '@cs/api-sdk'
import { dateLocale, t } from '../i18n'
import { setAssetDetail } from '../assetDetail'
import { appInput } from '../appInput'
import { readAsDataUrl, readMediaDuration } from '../utils/media'
import { priceLabel, videoVariant } from '../utils/modelPrice'
import ModelSelect from './ModelSelect.vue'
import MediaPlayer from './MediaPlayer.vue'

const route = useRoute()
const router = useRouter()
// 作品每行显示列数：跟随容器属性，限制 2~6 列，未配置时默认 4 列。
const worksColumnCount = computed(() => {
  const value = Math.round(Number(props.worksColumns) || 0)
  return value >= 2 && value <= 6 ? value : 4
})
const form = reactive({ prompt: '', size: '960x540', resolution: '720P', ratio: '16:9', duration: 5 })
const model = ref('')
// 模型目录用于读取所选模型的参数定义，让尺寸/时长跟随模型变化。
const catalog = ref<AICatalogItem[]>([])
const creating = ref(false)
const task = ref<AITask | null>(null)
const assets = ref<AIAsset[]>([])
// 画布预览时直接跟随预览数据，改数量/列数后立即刷新，不依赖接口或监听时序。
const shownWorks = computed(() => props.previewWorks ?? assets.value)
const loading = ref(false)
// 历史作品点击后弹窗播放，不在列表中直接渲染播放器。
const preview = ref<AIAsset | null>(null)
const previewVisible = ref(false)

// 作品生成时使用的提示词，弹窗播放时展示。
const previewPrompt = computed(() => {
  const value = preview.value?.meta?.prompt
  return typeof value === 'string' ? value : ''
})

// 作品点击：进入作品详情页，与 WAP 端一致。
function openWork(item: AIAsset) {
  setAssetDetail(item, true)
  void router.push('/asset-detail')
}

// 模型选择值 providerKey::model 拆成后端入参。
function modelParams(): { providerKey?: string; model?: string } {
  const [providerKey, key] = model.value.split('::')
  return providerKey && key ? { providerKey, model: key } : {}
}

// 参考素材：图片/视频/音频可多个，统一在画面描述框内展示与删除。
type RefKind = 'image' | 'video' | 'audio'
interface RefItem {
  id: string
  kind: RefKind
  name: string
  dataUrl: string
  duration?: number
}
const refs = ref<RefItem[]>([])
const imageInput = ref<HTMLInputElement | null>(null)
const videoInput = ref<HTMLInputElement | null>(null)
const audioInput = ref<HTMLInputElement | null>(null)
const MAX_VIDEO_BYTES = 20 * 1024 * 1024
const MAX_AUDIO_BYTES = 10 * 1024 * 1024

// 未配置限制时的默认值：文本为字数上限，其余为可上传数量。
const DEFAULT_INPUT_LIMITS: Record<string, number> = { text: 500, image: 3, video: 1, audio: 1, file: 1 }

function selectedSpec() {
  const [providerKey, modelKey] = model.value.split('::')
  const provider = catalog.value.find((item) => item.providerKey === providerKey)
  return provider?.models.find((item) => item.key === modelKey)
}

function inputLimit(kind: string): number {
  const value = Number(selectedSpec()?.inputLimits?.[kind])
  return Number.isFinite(value) && value > 0 ? value : DEFAULT_INPUT_LIMITS[kind] || 1
}

const promptLimit = computed(() => inputLimit('text'))

// 按当前清晰度/时长/是否有参考音频匹配价目，无价格时不展示。
const estimatedPrice = computed(() =>
  priceLabel(selectedSpec(), {
    // 模型按清晰度计价时直接使用所选清晰度，否则按尺寸换算。
    resolution: hasSizeOptions.value ? videoVariant(form.size) : form.resolution,
    duration: form.duration > 0 ? String(form.duration) : '',
    audio: refs.value.some((item) => item.kind === 'audio') ? '有' : '',
  }),
)

function refCount(kind: RefKind): number {
  return refs.value.filter((item) => item.kind === kind).length
}

function canAddRef(kind: RefKind): boolean {
  return refCount(kind) < inputLimit(kind)
}

function removeRef(index: number) {
  refs.value.splice(index, 1)
}

// 附件按类型顺序命名：图片1、图片2、视频1、音频1…
function refLabel(index: number): string {
  const item = refs.value[index]
  if (!item) return ''
  let order = 0
  for (let i = 0; i <= index; i += 1) {
    if (refs.value[i].kind === item.kind) order += 1
  }
  const name =
    item.kind === 'image'
      ? t('video.refImageShort')
      : item.kind === 'video'
        ? t('video.refVideoShort')
        : t('video.refAudioShort')
  return `${name}${order}`
}

function selectRef(command: unknown) {
  const kind = String(command)
  if (kind !== 'image' && kind !== 'video' && kind !== 'audio') return
  if (!canAddRef(kind)) {
    ElMessage.warning(t('video.msgRefLimit').replace('{n}', String(inputLimit(kind))))
    return
  }
  if (kind === 'image') imageInput.value?.click()
  else if (kind === 'video') videoInput.value?.click()
  else audioInput.value?.click()
}

async function onRefChange(kind: RefKind, event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (!canAddRef(kind)) {
    ElMessage.warning(t('video.msgRefLimit').replace('{n}', String(inputLimit(kind))))
    return
  }
  if (kind === 'image' && !file.type.startsWith('image/')) {
    ElMessage.warning(t('video.msgImageRequired'))
    return
  }
  if (kind === 'video' && (!/^video\/(mp4|quicktime)$/i.test(file.type) && !/\.(mp4|mov)$/i.test(file.name))) {
    ElMessage.warning(t('video.msgVideoFormat'))
    return
  }
  if (kind === 'video' && file.size > MAX_VIDEO_BYTES) {
    ElMessage.warning(t('video.msgVideoTooLarge'))
    return
  }
  if (kind === 'audio' && (!file.type.startsWith('audio/') && !/\.(mp3|wav)$/i.test(file.name))) {
    ElMessage.warning(t('video.msgAudioFormat'))
    return
  }
  if (kind === 'audio' && file.size > MAX_AUDIO_BYTES) {
    ElMessage.warning(t('video.msgAudioTooLarge'))
    return
  }
  const dataUrl = await readAsDataUrl(file)
  const item: RefItem = {
    id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    kind,
    name: file.name,
    dataUrl,
  }
  if (kind === 'video' || kind === 'audio') item.duration = await readMediaDuration(dataUrl, kind)
  refs.value.push(item)
}

// 切换模型后字数上限可能变小，超出部分截断。
watch(promptLimit, (limit) => {
  if (form.prompt.length > limit) form.prompt = form.prompt.slice(0, limit)
})

// 读取所选模型声明的参数定义；未配置时回退到内置默认项。
function paramDefOf(paramKey: string) {
  const [providerKey, modelKey] = model.value.split('::')
  const provider = catalog.value.find((item) => item.providerKey === providerKey)
  const spec = provider?.models.find((item) => item.key === modelKey)
  return spec?.paramDefs?.find((item) => item.key === paramKey)
}

// 常见比例到默认分辨率的映射：模型只给比例时按此组合实际尺寸。
const RATIO_SIZES: Record<string, string> = {
  '16:9': '960x540',
  '9:16': '540x960',
  '1:1': '720x720',
  '4:3': '960x720',
  '3:4': '720x960',
}

// 清晰度 + 比例组合成实际像素尺寸，随模型给出的可选值变化。
const RESOLUTION_SIZES: Record<string, Record<string, string>> = {
  '480P': { '16:9': '854x480', '9:16': '480x854', '1:1': '480x480', '4:3': '640x480', '3:4': '480x640' },
  '720P': { '16:9': '1280x720', '9:16': '720x1280', '1:1': '720x720', '4:3': '960x720', '3:4': '720x960' },
  '1080P': { '16:9': '1920x1080', '9:16': '1080x1920', '1:1': '1080x1080', '4:3': '1440x1080', '3:4': '1080x1440' },
}

function sizeOfResolution(resolution: string, ratio: string): string {
  const table = RESOLUTION_SIZES[resolution.toUpperCase()]
  return table?.[ratio] || RATIO_SIZES[ratio] || '960x540'
}

// 部分模型直接给尺寸选项（如 960x540），此时不再展示清晰度/比例。
const hasSizeOptions = computed(() => (paramDefOf('size')?.options || []).filter(Boolean).length > 0)

const resolutions = computed(() => {
  const options = (paramDefOf('resolution')?.options || []).filter(Boolean)
  if (options.length) return options
  const sizeOptions = (paramDefOf('size')?.options || []).filter(Boolean)
  if (sizeOptions.length) return sizeOptions
  return ['720P', '1080P']
})

const ratios = computed(() => {
  const options = (paramDefOf('ratio')?.options || []).filter(Boolean)
  return options.length ? options : ['16:9', '9:16', '1:1']
})

const durations = computed(() => {
  const options = (paramDefOf('duration')?.options || [])
    .map((value) => Number(value))
    .filter((value) => Number.isFinite(value) && value > 0)
  const base = (options.length ? options : [3, 5, 10]).map((value) => ({
    label: t('video.seconds').replace('{n}', String(value)),
    value,
  }))
  return [{ label: t('ai.autoDuration'), value: 0 }, ...base]
})

// 按当前清晰度/比例计算提交尺寸，模型直接给尺寸时沿用所选值。
function syncSize() {
  if (hasSizeOptions.value) {
    if (!resolutions.value.includes(form.size)) form.size = resolutions.value[0]
    return
  }
  form.size = sizeOfResolution(form.resolution, form.ratio)
}

// 切换模型后当前清晰度/比例/时长可能失效，回退到可用项。
watch([model, resolutions, ratios, durations], () => {
  if (!hasSizeOptions.value) {
    if (!resolutions.value.includes(form.resolution)) form.resolution = resolutions.value[0]
    if (!ratios.value.includes(form.ratio)) form.ratio = ratios.value[0]
  }
  syncSize()
  if (durations.value.length && !durations.value.some((item) => item.value === form.duration)) {
    form.duration = durations.value[0].value
  }
})

async function loadAssets() {
  // 后台画布预览：直接使用预览作品，不请求客户接口。
  if (props.previewWorks) {
    assets.value = props.previewWorks
    return
  }
  loading.value = true
  try {
    // 每页条数跟随装修里「我的作品」物料的配置，未配置时默认 12
    const size = Math.min(100, Math.max(1, Math.round(props.worksLimit || 12)))
    const res = await clientAiApi.assets({ page: 1, pageSize: size, kind: 'video' })
    assets.value = res.list
  } catch {
    assets.value = []
  } finally {
    loading.value = false
  }
}

// 画布修改作品数量/列数时同步预览列表。
watch(
  () => props.previewWorks,
  (list) => {
    if (list) assets.value = list
  },
)

async function submit() {
  const prompt = form.prompt.trim()
  if (!prompt) {
    ElMessage.warning(t('video.msgPromptRequired'))
    return
  }
  // 提交前按最新清晰度/比例同步实际尺寸。
  syncSize()
  creating.value = true
  task.value = null
  try {
    const images = refs.value.filter((item) => item.kind === 'image').map((item) => item.dataUrl)
    const videos = refs.value.filter((item) => item.kind === 'video')
    const audios = refs.value.filter((item) => item.kind === 'audio')
    const videoDurations = videos.map((item) => item.duration || 0)
    const audioDurations = audios.map((item) => item.duration || 0)
    const created = await clientAiApi.generateVideo({
      prompt,
      size: form.size,
      duration: form.duration,
      ...modelParams(),
      refImages: images.length ? images : undefined,
      refVideos: videos.length ? videos.map((item) => item.dataUrl) : undefined,
      refAudios: audios.length ? audios.map((item) => item.dataUrl) : undefined,
      refVideoDurations:
        videos.length && videoDurations.every((value) => value > 0) ? videoDurations : undefined,
      refAudioDurations:
        audios.length && audioDurations.every((value) => value > 0) ? audioDurations : undefined,
      scene: 'site.video',
      requestId: `site-video-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    })
    task.value = created
    await poll(created.id)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('video.msgFail'))
  } finally {
    creating.value = false
  }
}

async function poll(id: string) {
  for (let i = 0; i < 80; i += 1) {
    const current = await clientAiApi.getTask(id)
    task.value = current
    if (current.status === 'succeeded' || current.status === 'failed' || current.status === 'canceled') {
      if (current.status === 'succeeded') ElMessage.success(t('video.msgSuccess'))
      if (current.status === 'failed') ElMessage.error(current.errorMsg || t('video.msgFail'))
      await loadAssets()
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
    ElMessage.error(err instanceof Error ? err.message : t('video.msgCancelFail'))
  }
}

async function loadCatalog() {
  try {
    catalog.value = await clientAiApi.catalog('video')
  } catch {
    catalog.value = []
  }
}

onMounted(() => {
  // 装修 AI 创作区跳转时带入的提示词。
  const prompt = String(route.query.prompt || '').trim()
  if (prompt) form.prompt = prompt
  // 容器内已有「我的作品」物料时，自带作品区不渲染，也不再请求作品数据。
  if (!props.hideWorks) void loadAssets()
  void loadCatalog()
})

// 页面物料点击后把文案写入输入框，应用界面无需重新挂载。
watch(
  () => appInput.seq,
  () => {
    if (appInput.code !== 'video') return
    form.prompt = appInput.text
  },
)
</script>

<template>
  <div>
    <section class="head">
      <div>
        <h2 class="page-title">{{ title || t('video.title') }}</h2>
        <p class="page-sub">{{ subtitle || t('video.subtitle') }}</p>
      </div>
      <el-button @click="loadAssets">{{ t('video.refreshWorks') }}</el-button>
    </section>

    <section class="grid">
      <div class="card panel">
        <el-form label-position="top">
          <el-form-item class="prompt-item" required>
            <template #label>
              <div class="label-row">
                <span>{{ t('video.sceneDesc') }}</span>
                <el-dropdown trigger="click" @command="selectRef">
                  <el-button type="primary" size="small">＋ {{ t('video.selectAttach') }}</el-button>
                  <template #dropdown>
                    <el-dropdown-menu>
                      <el-dropdown-item command="image" :disabled="!canAddRef('image')">
                        {{ t('video.refImageShort') }}
                      </el-dropdown-item>
                      <el-dropdown-item command="video" :disabled="!canAddRef('video')">
                        {{ t('video.refVideoShort') }}
                      </el-dropdown-item>
                      <el-dropdown-item command="audio" :disabled="!canAddRef('audio')">
                        {{ t('video.refAudioShort') }}
                      </el-dropdown-item>
                    </el-dropdown-menu>
                  </template>
                </el-dropdown>
              </div>
            </template>
            <div class="prompt-box">
              <!-- 已选参考：缩略图卡片，底部覆盖类型序号，右上角可删除 -->
              <div v-if="refs.length" class="ref-tags">
                <div v-for="(item, index) in refs" :key="item.id" class="ref-item" :title="item.name">
                  <img v-if="item.kind === 'image'" class="ref-item-media" :src="item.dataUrl" alt="" />
                  <video
                    v-else-if="item.kind === 'video'"
                    class="ref-item-media"
                    :src="item.dataUrl"
                    muted
                    playsinline
                    preload="metadata"
                  />
                  <div v-else class="ref-item-media ref-item-audio">
                    <svg class="ref-item-wave" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                      <rect x="4" y="10" width="2" height="4" rx="1" fill="#64748b" />
                      <rect x="8" y="7" width="2" height="10" rx="1" fill="#64748b" />
                      <rect x="12" y="4" width="2" height="16" rx="1" fill="#64748b" />
                      <rect x="16" y="8" width="2" height="8" rx="1" fill="#64748b" />
                      <rect x="20" y="11" width="2" height="2" rx="1" fill="#64748b" />
                    </svg>
                  </div>
                  <span class="ref-item-label">{{ refLabel(index) }}</span>
                  <i class="ref-item-remove" @click.stop="removeRef(index)">×</i>
                </div>
              </div>
              <el-input
                v-model="form.prompt"
                type="textarea"
                :rows="5"
                :maxlength="promptLimit"
                show-word-limit
                :placeholder="t('video.scenePlaceholder')"
              />
              <input ref="imageInput" type="file" accept="image/*" class="ref-input" @change="onRefChange('image', $event)" />
              <input ref="videoInput" type="file" accept="video/mp4,video/quicktime,.mp4,.mov" class="ref-input" @change="onRefChange('video', $event)" />
              <input ref="audioInput" type="file" accept="audio/mpeg,audio/wav,audio/x-wav,.mp3,.wav" class="ref-input" @change="onRefChange('audio', $event)" />
            </div>
          </el-form-item>
          <el-form-item :label="t('ai.model')">
            <ModelSelect v-model="model" capability="video" />
          </el-form-item>
          <el-form-item v-if="hasSizeOptions" :label="t('video.aspect')">
            <el-radio-group v-model="form.size">
              <el-radio-button v-for="value in resolutions" :key="value" :value="value">
                {{ value }}
              </el-radio-button>
            </el-radio-group>
          </el-form-item>
          <template v-else>
            <el-form-item :label="t('video.resolution')">
              <el-radio-group v-model="form.resolution">
                <el-radio-button v-for="value in resolutions" :key="value" :value="value">
                  {{ value }}
                </el-radio-button>
              </el-radio-group>
            </el-form-item>
            <el-form-item :label="t('video.aspect')">
              <el-radio-group v-model="form.ratio">
                <el-radio-button v-for="value in ratios" :key="value" :value="value">
                  {{ value }}
                </el-radio-button>
              </el-radio-group>
            </el-form-item>
          </template>
          <el-form-item :label="t('video.duration')">
            <el-radio-group v-model="form.duration">
              <el-radio-button v-for="item in durations" :key="item.value" :value="item.value">
                {{ item.label }}
              </el-radio-button>
            </el-radio-group>
          </el-form-item>
        </el-form>
        <p v-if="estimatedPrice" class="estimate">{{ estimatedPrice }}</p>
        <div class="actions">
          <el-button type="primary" :loading="creating" @click="submit">{{ t('video.startGenerate') }}</el-button>
          <el-button v-if="task && (task.status === 'queued' || task.status === 'running')" @click="cancel">
            {{ t('video.cancelTask') }}
          </el-button>
        </div>

        <div v-if="task" class="task">
          <div class="task-head">
            <span>{{ t('video.task') }} {{ task.id.slice(-6) }}</span>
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
          <video
            v-for="asset in task.assets"
            :key="asset.id"
            class="video"
            :src="asset.url"
            controls
            playsinline
          />
          <a class="download" :href="task.assets[0].url" target="_blank" rel="noreferrer">{{ t('video.downloadVideo') }}</a>
        </div>
        <div v-else class="placeholder">
          <span>{{ t('video.resultPlaceholder') }}</span>
        </div>
      </div>
    </section>

    <section v-if="!hideWorks" class="works">
      <div class="works-head">
        <h3>{{ t('video.myVideos') }}</h3>
        <button type="button" class="works-more" @click="router.push('/assets')">{{ t('works.more') }}</button>
      </div>
      <div
        v-loading="loading"
        class="gallery"
        :style="{ gridTemplateColumns: `repeat(${worksColumnCount}, minmax(0, 1fr))` }"
      >
        <button v-for="asset in shownWorks" :key="asset.id" type="button" class="work" @click="openWork(asset)">
          <span class="work-cover">
            <!-- 用 #t=0.1 让浏览器在加载元数据时渲染视频第 1 帧作为封面 -->
            <img v-if="asset.thumbUrl" class="work-frame" :src="asset.thumbUrl" :alt="t('appMaterial.videoCover')" />
            <video
              v-else
              class="work-frame"
              :src="`${asset.url}#t=0.1`"
              muted
              playsinline
              preload="metadata"
            />
            <span class="work-play">▶</span>
          </span>
          <small>{{ new Date(asset.createdAt).toLocaleString(dateLocale(), { hour12: false }) }}</small>
        </button>
        <el-empty v-if="!loading && !shownWorks.length" :description="t('video.noWorks')" />
      </div>
    </section>

    <el-dialog v-model="previewVisible" :title="t('video.myVideos')" width="760px" destroy-on-close>
      <template v-if="preview">
        <MediaPlayer :src="preview.url" kind="video" />
        <p v-if="previewPrompt" class="work-prompt">{{ previewPrompt }}</p>
        <div class="work-dialog-meta">
          <span>{{ new Date(preview.createdAt).toLocaleString(dateLocale(), { hour12: false }) }}</span>
          <a :href="preview.url" target="_blank" rel="noreferrer" download>{{ t('video.downloadVideo') }}</a>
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

.estimate {
  margin: 0 0 10px;
  font-size: 12.5px;
  color: var(--site-muted);
}

.actions {
  display: flex;
  gap: 10px;
}

/* 标题行与按钮同行：覆盖 Element Plus 标签默认行内布局，避免必填星号换行 */
.prompt-item :deep(.el-form-item__label) {
  display: flex;
  align-items: center;
  width: 100%;
}

.label-row {
  display: flex;
  flex: 1;
  align-items: center;
  justify-content: space-between;
  min-width: 0;
}

.prompt-box {
  width: 100%;
  padding: 4px 10px 8px;
  border: 1px solid var(--site-line);
  border-radius: 8px;
  background: var(--site-surface);
  transition: border-color 0.2s;
}

.prompt-box:focus-within {
  border-color: var(--site-brand);
}

.prompt-box :deep(.el-textarea__inner) {
  padding: 4px 0;
  box-shadow: none;
  background: transparent;
}

.ref-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 8px;
}

.ref-item {
  position: relative;
  flex: none;
  width: 55px;
  height: 55px;
  border-radius: 8px;
  overflow: hidden;
  background: var(--site-surface-soft);
}

.ref-item-media {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  /* 缩略图仅作标识，不响应点击播放 */
  pointer-events: none;
}

.ref-item-audio {
  display: flex;
  align-items: center;
  justify-content: center;
  background: #f1f5f9;
}

.ref-item-wave {
  width: 26px;
  height: 26px;
}

.ref-item-label {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  line-height: 20px;
  text-align: center;
  font-size: 11px;
  color: #fff;
  background: rgba(0, 0, 0, 0.45);
}

.ref-item-remove {
  position: absolute;
  top: 2px;
  right: 2px;
  width: 16px;
  height: 16px;
  line-height: 16px;
  text-align: center;
  border-radius: 50%;
  background: rgba(0, 0, 0, 0.5);
  color: #fff;
  font-size: 11px;
  font-style: normal;
  cursor: pointer;
}

.ref-input {
  display: none;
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
  background-color: #0b1220;
}

.work-frame {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  pointer-events: none;
}

.work-play {
  position: relative;
  display: grid;
  place-items: center;
  width: 44px;
  height: 44px;
  padding-left: 3px;
  border-radius: 50%;
  background: rgb(15 23 42 / 55%);
  border: 1px solid rgb(255 255 255 / 40%);
  color: #fff;
  font-size: 16px;
  transition: transform 0.18s ease, background 0.18s ease;
}

.work:hover .work-play {
  background: rgb(15 23 42 / 75%);
  transform: scale(1.06);
}

.work small {
  font-size: 11.5px;
  color: var(--site-muted);
}

.work-dialog-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 12px;
  font-size: 12.5px;
  color: var(--site-muted);
}

.work-dialog-meta a {
  color: var(--site-brand);
  text-decoration: none;
}

.work-prompt {
  margin: 12px 0 0;
  padding: 10px 12px;
  border-radius: 10px;
  background: var(--site-surface-soft, #f7f9fc);
  color: var(--site-ink);
  font-size: 12.5px;
  line-height: 1.7;
  white-space: pre-wrap;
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
