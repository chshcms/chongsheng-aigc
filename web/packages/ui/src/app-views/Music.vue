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
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Headset } from '@element-plus/icons-vue'
import { clientAiApi, type AIAsset, type AICatalogItem } from '@cs/api-sdk'
import { dateLocale, t } from '../i18n'
import { setAssetDetail } from '../assetDetail'
import { appInput } from '../appInput'
import { priceLabel } from '../utils/modelPrice'
import ModelSelect from './ModelSelect.vue'

const route = useRoute()
const router = useRouter()

// 读取当前选中模型的声明，用于按风格/时长匹配价目。
function selectedSpec() {
  const [providerKey, modelKey] = model.value.split('::')
  const provider = catalog.value.find((item) => item.providerKey === providerKey)
  return provider?.models.find((item) => item.key === modelKey)
}

// 读取所选模型声明的参数定义；未配置时回退到内置默认项。
function paramDefOf(paramKey: string) {
  const [providerKey, modelKey] = model.value.split('::')
  const provider = catalog.value.find((item) => item.providerKey === providerKey)
  const spec = provider?.models.find((item) => item.key === modelKey)
  return spec?.paramDefs?.find((item) => item.key === paramKey)
}

const defaultStyles = computed(() => [
  { value: '流行', label: t('music.stylePop') },
  { value: '轻音乐', label: t('music.styleLight') },
  { value: '钢琴', label: t('music.stylePiano') },
  { value: '电子', label: t('music.styleEdm') },
  { value: '国风', label: t('music.styleGuofeng') },
  { value: '氛围', label: t('music.styleAmbient') },
  { value: '摇滚', label: t('music.styleRock') },
])

const styles = computed(() => {
  const options = (paramDefOf('style')?.options || []).filter(Boolean)
  return options.length ? options.map((value) => ({ value, label: value })) : defaultStyles.value
})

const types = computed(() => [
  { value: 'song', label: t('ai.song') },
  { value: 'instrumental', label: t('ai.instrumental') },
])

const durations = computed(() => {
  const options = (paramDefOf('duration')?.options || [])
    .map((value) => Number(value))
    .filter((value) => Number.isFinite(value) && value > 0)
  const base = (options.length ? options : [10, 20, 30]).map((value) => ({
    value,
    label: t('music.seconds').replace('{n}', String(value)),
  }))
  return [{ value: 0, label: t('ai.autoDuration') }, ...base]
})

const form = ref({ prompt: '', type: 'song', style: '流行', duration: 0 })
const model = ref('')
// 模型目录用于读取所选模型的参数定义，让风格/时长跟随模型变化。
const catalog = ref<AICatalogItem[]>([])
const loading = ref(false)

// 按当前风格/时长匹配模型价目，无价格时不展示。
const estimatedPrice = computed(() =>
  priceLabel(selectedSpec(), {
    style: form.value.style,
    duration: form.value.duration > 0 ? String(form.value.duration) : '',
  }),
)

// 切换模型后当前风格/时长可能失效，回退到可用项。
watch([model, styles, durations], () => {
  if (styles.value.length && !styles.value.some((item) => item.value === form.value.style)) {
    form.value.style = styles.value[0].value
  }
  if (durations.value.length && !durations.value.some((item) => item.value === form.value.duration)) {
    form.value.duration = durations.value[0].value
  }
})
const asset = ref<AIAsset | null>(null)
const works = ref<AIAsset[]>([])
// 画布预览时直接跟随预览数据，改数量后立即刷新，不依赖接口或监听时序。
const shownWorks = computed(() => props.previewWorks ?? works.value)
const worksLoading = ref(false)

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

const canSubmit = computed(() => form.value.prompt.trim().length > 0 && !loading.value)

async function generate() {
  if (!canSubmit.value) return
  loading.value = true
  try {
    asset.value = await clientAiApi.music({
      prompt: form.value.prompt.trim(),
      style: form.value.style,
      duration: form.value.duration || undefined,
      instrumental: form.value.type === 'instrumental',
      ...modelParams(),
      scene: 'site.music',
      requestId: `site-music-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    })
    ElMessage.success(t('music.msgSuccess'))
    await loadWorks()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('music.msgFail'))
  } finally {
    loading.value = false
  }
}

async function loadWorks() {
  // 后台画布预览：直接使用预览作品，不请求客户接口。
  if (props.previewWorks) {
    works.value = props.previewWorks
    return
  }
  worksLoading.value = true
  try {
    // 每页条数跟随装修里「我的作品」物料的配置，未配置时默认 12。
    const size = Math.min(100, Math.max(1, Math.round(props.worksLimit || 12)))
    const res = await clientAiApi.assets({ page: 1, pageSize: size, kind: 'music' })
    works.value = res.list
  } catch {
    works.value = []
  } finally {
    worksLoading.value = false
  }
}

// 画布修改作品数量/列数时同步预览列表。
watch(
  () => props.previewWorks,
  (list) => {
    if (list) works.value = list
  },
)

function useSample() {
  form.value.type = 'song'
  form.value.style = '流行'
  form.value.prompt = t('music.samplePrompt')
}

function styleLabel(item: AIAsset): string {
  const value = item.meta?.style
  return typeof value === 'string' && value ? value : t('music.fallbackLabel')
}

async function loadCatalog() {
  try {
    catalog.value = await clientAiApi.catalog('music')
  } catch {
    catalog.value = []
  }
}

onMounted(() => {
  // 装修 AI 创作区跳转时带入的提示词。
  const prompt = String(route.query.prompt || '').trim()
  if (prompt) form.value.prompt = prompt
  // 容器内已有「我的作品」物料时，自带作品区不渲染，也不再请求作品数据。
  if (!props.hideWorks) void loadWorks()
  void loadCatalog()
})

// 页面物料点击后把文案写入输入框，应用界面无需重新挂载。
watch(
  () => appInput.seq,
  () => {
    if (appInput.code !== 'music') return
    form.value.prompt = appInput.text
  },
)
</script>

<template>
  <div class="music-page">
    <section class="head">
      <div>
        <h2 class="page-title">{{ title || t('music.title') }}</h2>
        <p class="page-sub">{{ subtitle || t('music.subtitle') }}</p>
      </div>
      <el-tag effect="plain">{{ t('music.tag') }}</el-tag>
    </section>

    <div class="grid">
      <section class="card">
        <div class="editor-head">
          <h3>{{ t('music.creationDesc') }}</h3>
          <el-button link type="primary" @click="useSample">{{ t('music.insertSample') }}</el-button>
        </div>
        <el-input
          v-model="form.prompt"
          type="textarea"
          :rows="6"
          maxlength="300"
          show-word-limit
          resize="none"
          :placeholder="t('music.promptPlaceholder')"
        />
        <div class="options">
          <div class="option">
            <span>{{ t('ai.model') }}</span>
            <ModelSelect v-model="model" capability="music" />
          </div>
          <div class="option">
            <span>{{ t('music.type') }}</span>
            <el-radio-group v-model="form.type" size="default">
              <el-radio-button v-for="item in types" :key="item.value" :value="item.value">
                {{ item.label }}
              </el-radio-button>
            </el-radio-group>
          </div>
          <div class="option">
            <span>{{ t('music.style') }}</span>
            <el-select v-model="form.style" size="default">
              <el-option v-for="item in styles" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </div>
          <div class="option">
            <span>{{ t('music.duration') }}</span>
            <el-radio-group v-model="form.duration" size="default">
              <el-radio-button v-for="item in durations" :key="item.value" :value="item.value">
                {{ item.label }}
              </el-radio-button>
            </el-radio-group>
          </div>
        </div>
        <p v-if="estimatedPrice" class="estimate">{{ estimatedPrice }}</p>
        <el-button type="primary" size="large" class="submit" :loading="loading" :disabled="!canSubmit" @click="generate">
          {{ t('music.generate') }}
        </el-button>
      </section>

      <section class="card result">
        <h3>{{ t('music.result') }}</h3>
        <template v-if="asset">
          <audio class="player" :src="asset.url" controls />
          <div class="meta">
            <span>{{ form.style }} · {{ t('music.seconds').replace('{n}', String(Math.round((asset.durationMs || 0) / 1000))) }}</span>
            <a :href="asset.url" target="_blank" rel="noreferrer">{{ t('music.downloadAudio') }}</a>
          </div>
          <p class="tip">{{ t('music.tip') }}</p>
        </template>
        <div v-else class="empty">
          <el-icon class="empty-icon"><Headset /></el-icon>
          <p>{{ t('music.emptyResult') }}</p>
          <small>{{ t('music.demoTip') }}</small>
        </div>
      </section>
    </div>

    <section v-if="!hideWorks" class="card works">
      <div class="works-head">
        <h3>{{ t('music.myMusic') }}</h3>
        <button type="button" class="works-more" @click="router.push('/assets')">{{ t('works.more') }}</button>
      </div>
      <p v-if="worksLoading" class="works-muted">{{ t('works.loadingMore') }}</p>
      <p v-else-if="!shownWorks.length" class="works-muted">{{ t('music.noWorks') }}</p>
      <div v-else class="works-list">
        <button v-for="item in shownWorks" :key="item.id" type="button" class="works-row" @click="openWork(item)">
          <span class="works-cover">
            <img v-if="item.thumbUrl" :src="item.thumbUrl" alt="" />
            <span v-else class="works-glyph">♪</span>
          </span>
          <span class="works-info">
            <span class="works-name">{{ styleLabel(item) }}</span>
            <small>{{ new Date(item.createdAt).toLocaleString(dateLocale(), { hour12: false }) }}</small>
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

.card {
  padding: 20px;
  border-radius: 16px;
  background: var(--site-surface);
  border: 1px solid var(--site-line);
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
  flex-wrap: wrap;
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


@media (max-width: 900px) {
  .grid {
    grid-template-columns: 1fr;
  }

  .list {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
