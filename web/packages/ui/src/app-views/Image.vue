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
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Download, FullScreen, RefreshLeft, RefreshRight, ZoomIn, ZoomOut } from '@element-plus/icons-vue'
import { clientAiApi, type AIAsset, type AICatalogItem, type AITask } from '@cs/api-sdk'
import { t } from '../i18n'
import { setAssetDetail } from '../assetDetail'
import { appInput } from '../appInput'
import { imageSizeVariant, priceLabel } from '../utils/modelPrice'
import ModelSelect from './ModelSelect.vue'

const route = useRoute()
const router = useRouter()
// 作品每行显示列数：跟随容器属性，限制 2~6 列，未配置时默认 4 列。
const worksColumnCount = computed(() => {
  const value = Math.round(Number(props.worksColumns) || 0)
  return value >= 2 && value <= 6 ? value : 4
})
const form = reactive({ prompt: '', size: '1024x1024', n: 1 })
const model = ref('')
// 模型目录用于读取所选模型的参数定义，让尺寸等选项跟随模型变化。
const catalog = ref<AICatalogItem[]>([])
const creating = ref(false)

// 参考图：用于参考生图/改图，数量跟随模型声明限制。
interface RefImageItem {
  id: string
  name: string
  dataUrl: string
}
const refs = ref<RefImageItem[]>([])
const imageInput = ref<HTMLInputElement | null>(null)
const MAX_IMAGE_BYTES = 8 * 1024 * 1024
// 后端单任务最多支持 4 张参考图。
const IMAGE_LIMIT_MAX = 4
// 未配置限制时的默认值：文本为字数上限，图片为可上传数量。
const DEFAULT_INPUT_LIMITS: Record<string, number> = { text: 500, image: 3 }

// 读取当前选中模型的声明。
function selectedSpec() {
  const [providerKey, modelKey] = model.value.split('::')
  const provider = catalog.value.find((item) => item.providerKey === providerKey)
  return provider?.models.find((item) => item.key === modelKey)
}

function inputLimit(kind: string): number {
  const value = Number(selectedSpec()?.inputLimits?.[kind])
  if (Number.isFinite(value) && value > 0) {
    return kind === 'image' ? Math.min(value, IMAGE_LIMIT_MAX) : value
  }
  return DEFAULT_INPUT_LIMITS[kind] || 1
}

const promptLimit = computed(() => inputLimit('text'))

// 按当前尺寸档位匹配模型价目，无价格时不展示。
const estimatedPrice = computed(() =>
  priceLabel(selectedSpec(), { size: imageSizeVariant(form.size) }),
)

function canAddImage(): boolean {
  return refs.value.length < inputLimit('image')
}

function removeRef(index: number) {
  refs.value.splice(index, 1)
}

// 参考图按顺序命名：图片1、图片2…
function refLabel(index: number): string {
  return `${t('image.refImageShort')}${index + 1}`
}

function readAsDataUrl(file: File): Promise<string> {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error('read failed'))
    reader.readAsDataURL(file)
  })
}

async function onRefChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (!canAddImage()) {
    ElMessage.warning(t('image.msgRefLimit').replace('{n}', String(inputLimit('image'))))
    return
  }
  if (!file.type.startsWith('image/')) {
    ElMessage.warning(t('image.msgImageRequired'))
    return
  }
  if (file.size > MAX_IMAGE_BYTES) {
    ElMessage.warning(t('image.msgImageTooLarge'))
    return
  }
  const dataUrl = await readAsDataUrl(file)
  refs.value.push({
    id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    name: file.name,
    dataUrl,
  })
}

// 切换模型后字数上限可能变小，超出部分截断。
watch(promptLimit, (limit) => {
  if (form.prompt.length > limit) form.prompt = form.prompt.slice(0, limit)
})

// 模型选择值 providerKey::model 拆成后端入参。
function modelParams(): { providerKey?: string; model?: string } {
  const [providerKey, key] = model.value.split('::')
  return providerKey && key ? { providerKey, model: key } : {}
}
const task = ref<AITask | null>(null)
const assets = ref<AIAsset[]>([])
// 画布预览时直接跟随预览数据，改数量/列数后立即刷新，不依赖接口或监听时序。
const shownWorks = computed(() => props.previewWorks ?? assets.value)
const loading = ref(false)
// 作品点击后放大浏览，并支持下载原图（与「我的资产」一致）。
const viewerVisible = ref(false)
const viewerImages = ref<string[]>([])
const viewerAsset = ref<AIAsset | null>(null)

// 作品生成时使用的提示词，放大浏览时展示在图片下方。
const viewerPrompt = computed(() => {
  const value = viewerAsset.value?.meta?.prompt
  return typeof value === 'string' ? value : ''
})

// 作品点击：进入作品详情页，与 WAP 端一致。
function openWork(item: AIAsset) {
  setAssetDetail(item, true)
  void router.push('/asset-detail')
}

async function downloadViewerImage() {
  const url = viewerAsset.value?.url || viewerImages.value[0]
  if (!url) return
  const name = viewerAsset.value?.fileId || url.split('?')[0].split('/').pop() || 'image'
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

const defaultSizes = computed(() => [
  { label: t('image.sizeSquare'), value: '1024x1024' },
  { label: t('image.sizePortrait'), value: '768x1024' },
  { label: t('image.sizeLandscape'), value: '1024x768' },
])

// 读取所选模型声明的参数定义；未配置时回退到内置默认尺寸。
function paramDefOf(paramKey: string) {
  return selectedSpec()?.paramDefs?.find((item) => item.key === paramKey)
}

const sizes = computed(() => {
  const options = (paramDefOf('size')?.options || []).filter(Boolean)
  return options.length ? options.map((value) => ({ label: value, value })) : defaultSizes.value
})

// 切换模型后当前尺寸可能失效，回退到该模型的默认尺寸或首个选项。
watch([model, sizes], () => {
  if (!sizes.value.length) return
  if (sizes.value.some((item) => item.value === form.size)) return
  const preferred = paramDefOf('size')?.default || ''
  form.size = sizes.value.some((item) => item.value === preferred) ? preferred : sizes.value[0].value
})

async function loadAssets() {
  // 后台画布预览：直接使用预览作品，不请求客户接口。
  if (props.previewWorks) {
    assets.value = props.previewWorks
    return
  }
  loading.value = true
  try {
    // 每页条数跟随装修里「我的作品」物料的配置，未配置时默认 12。
    const size = Math.min(100, Math.max(1, Math.round(props.worksLimit || 12)))
    const res = await clientAiApi.assets({ page: 1, pageSize: size, kind: 'image' })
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
    ElMessage.warning(t('image.msgPromptRequired'))
    return
  }
  creating.value = true
  task.value = null
  try {
    const created = await clientAiApi.generateImage({
      prompt,
      size: form.size,
      n: form.n,
      ...modelParams(),
      refImages: refs.value.length ? refs.value.map((item) => item.dataUrl) : undefined,
      scene: 'site.image',
      requestId: `site-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    })
    task.value = created
    await poll(created.id)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('image.msgFail'))
  } finally {
    creating.value = false
  }
}

async function poll(id: string) {
  for (let i = 0; i < 60; i += 1) {
    const current = await clientAiApi.getTask(id)
    task.value = current
    if (current.status === 'succeeded' || current.status === 'failed' || current.status === 'canceled') {
      if (current.status === 'succeeded') ElMessage.success(t('image.msgSuccess'))
      if (current.status === 'failed') ElMessage.error(current.errorMsg || t('image.msgFail'))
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
    ElMessage.error(err instanceof Error ? err.message : t('image.msgCancelFail'))
  }
}

async function loadCatalog() {
  try {
    catalog.value = await clientAiApi.catalog('image')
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
    if (appInput.code !== 'image') return
    form.prompt = appInput.text
  },
)
</script>

<template>
  <div>
    <section class="head">
      <div>
        <h2 class="page-title">{{ title || t('image.title') }}</h2>
        <p class="page-sub">{{ subtitle || t('image.subtitle') }}</p>
      </div>
      <el-button @click="loadAssets">{{ t('image.refreshWorks') }}</el-button>
    </section>

    <section class="grid">
      <div class="card panel">
        <el-form label-position="top">
          <el-form-item class="prompt-item" required>
            <template #label>
              <div class="label-row">
                <span>{{ t('image.sceneDesc') }}</span>
                <el-button v-if="canAddImage()" type="primary" size="small" @click="imageInput?.click()">
                  {{ t('image.selectRef') }}
                </el-button>
              </div>
            </template>
            <div class="prompt-box">
              <!-- 已选参考图：缩略图卡片，底部覆盖序号，右上角可删除 -->
              <div v-if="refs.length" class="ref-tags">
                <div v-for="(item, index) in refs" :key="item.id" class="ref-item" :title="item.name">
                  <img class="ref-item-media" :src="item.dataUrl" alt="" />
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
                :placeholder="t('image.scenePlaceholder')"
              />
              <input ref="imageInput" class="ref-input" type="file" accept="image/*" @change="onRefChange" />
            </div>
          </el-form-item>
          <el-form-item :label="t('ai.model')">
            <ModelSelect v-model="model" capability="image" />
          </el-form-item>
          <el-form-item :label="t('ai.size')">
            <el-radio-group v-model="form.size">
              <el-radio-button v-for="item in sizes" :key="item.value" :value="item.value">
                {{ item.label }}
              </el-radio-button>
            </el-radio-group>
          </el-form-item>
          <el-form-item :label="t('image.count')">
            <el-input-number v-model="form.n" :min="1" :max="4" />
          </el-form-item>
        </el-form>
        <p v-if="estimatedPrice" class="estimate">{{ estimatedPrice }}</p>
        <div class="actions">
          <el-button type="primary" :loading="creating" @click="submit">{{ t('image.startGenerate') }}</el-button>
          <el-button v-if="task && (task.status === 'queued' || task.status === 'running')" @click="cancel">
            {{ t('image.cancelTask') }}
          </el-button>
        </div>

        <div v-if="task" class="task">
          <div class="task-head">
            <span>{{ t('image.task') }} {{ task.id.slice(-6) }}</span>
            <el-tag size="small" :type="task.status === 'succeeded' ? 'success' : task.status === 'failed' ? 'danger' : 'warning'">
              {{ task.status }}
            </el-tag>
          </div>
          <el-progress :percentage="task.progress" :status="task.status === 'failed' ? 'exception' : undefined" />
          <small v-if="task.errorMsg" class="error">{{ task.errorMsg }}</small>
        </div>
      </div>

      <div class="card panel">
        <h3 class="panel-title">{{ t('image.currentResult') }}</h3>
        <div v-if="task?.assets?.length" class="preview">
          <button
            v-for="asset in task.assets"
            :key="asset.id"
            type="button"
            class="preview-item"
            @click="openWork(asset)"
          >
            <img :src="asset.url" :alt="t('image.currentResult')" />
          </button>
        </div>
        <div v-else class="placeholder">
          <span>{{ t('image.resultPlaceholder') }}</span>
        </div>
      </div>
    </section>

    <section v-if="!hideWorks" class="works">
      <div class="works-head">
        <h3>{{ t('image.myWorks') }}</h3>
        <button type="button" class="works-more" @click="router.push('/assets')">{{ t('works.more') }}</button>
      </div>
      <div
        v-loading="loading"
        class="gallery"
        :style="{ gridTemplateColumns: `repeat(${worksColumnCount}, minmax(0, 1fr))` }"
      >
        <button v-for="asset in shownWorks" :key="asset.id" type="button" class="thumb" @click="openWork(asset)">
          <img :src="asset.thumbUrl || asset.url" :alt="t('works.untitled')" />
        </button>
        <p v-if="!loading && !shownWorks.length" class="empty">{{ t('image.noWorks') }}</p>
      </div>
    </section>

    <!-- 图片使用框架自带查看器放大预览，工具栏最右侧增加下载 -->
    <el-image-viewer
      v-if="viewerVisible"
      :url-list="viewerImages"
      :z-index="3000"
      teleported
      hide-on-click-modal
      @close="viewerVisible = false; viewerAsset = null"
    >
      <template #toolbar="{ actions, reset }">
        <el-icon @click="actions('zoomOut')"><ZoomOut /></el-icon>
        <el-icon @click="actions('zoomIn')"><ZoomIn /></el-icon>
        <i class="el-image-viewer__actions__divider" />
        <el-icon @click="reset"><FullScreen /></el-icon>
        <i class="el-image-viewer__actions__divider" />
        <el-icon @click="actions('anticlockwise')"><RefreshLeft /></el-icon>
        <el-icon @click="actions('clockwise')"><RefreshRight /></el-icon>
        <i class="el-image-viewer__actions__divider" />
        <el-icon class="viewer-download" @click="downloadViewerImage"><Download /></el-icon>
      </template>
    </el-image-viewer>
    <div v-if="viewerVisible && viewerPrompt" class="viewer-prompt">{{ viewerPrompt }}</div>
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
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 16px;
}

.panel {
  min-height: 320px;
}

.panel-title {
  margin: 0 0 14px;
  font-size: 15px;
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
  padding: 8px;
  border: 1px solid var(--el-border-color);
  border-radius: 8px;
  background: var(--site-surface, #fff);
}

.prompt-box :deep(.el-textarea__inner) {
  border: none;
  box-shadow: none;
  padding: 4px 0;
  resize: none;
}

.ref-input {
  display: none;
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
  pointer-events: none;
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
  margin-top: 18px;
  padding: 14px;
  border-radius: 12px;
  background: #f7f9fd;
}

.task-head {
  display: flex;
  justify-content: space-between;
  margin-bottom: 8px;
  font-size: 12.5px;
  color: #5c6b7e;
}

.error {
  display: block;
  margin-top: 8px;
  color: #c2410c;
}

.preview {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.preview-item {
  padding: 0;
  border: 0;
  background: none;
  cursor: zoom-in;
}

.preview img {
  width: 100%;
  border-radius: 12px;
  display: block;
}

.placeholder {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 240px;
  border-radius: 14px;
  border: 1px dashed var(--site-line);
  color: var(--site-muted);
  font-size: 12.5px;
  background: var(--site-surface-soft);
}

.works {
  margin-top: 28px;
}

.works-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.works-head h3 {
  margin: 0;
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
  gap: 10px;
  min-height: 80px;
}

.thumb {
  aspect-ratio: 1;
  border-radius: 12px;
  overflow: hidden;
  background: #e9eef7;
  padding: 0;
  border: 0;
  cursor: zoom-in;
}

.thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  transition: transform 0.18s ease;
}

.thumb:hover img {
  transform: scale(1.03);
}

.viewer-download {
  cursor: pointer;
}

.viewer-download:hover {
  color: #6aa1ff;
}

.viewer-prompt {
  position: fixed;
  left: 50%;
  bottom: 28px;
  z-index: 3001;
  max-width: min(760px, 82vw);
  padding: 10px 16px;
  border-radius: 10px;
  background: rgb(15 23 42 / 72%);
  color: #fff;
  font-size: 13px;
  line-height: 1.6;
  text-align: center;
  transform: translateX(-50%);
  pointer-events: none;
}

.empty {
  grid-column: 1 / -1;
  text-align: center;
  color: var(--site-muted);
  font-size: 12.5px;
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
