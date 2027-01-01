<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowLeft, Delete, Download, Warning } from '@element-plus/icons-vue'
import { MediaPlayer, assetDetailFromQuery, getAssetDetail, isAssetDetailMine } from '@cs/ui'
import { clientAiApi, clientUserApi } from '@cs/api-sdk'
import { getToken } from '@cs/shared'
import { dateLocale, t } from '../utils/i18n'

// 作品 / 资产详情页：与 WAP 端保持同一套信息与操作（预览、基本信息、创作内容、下载、举报）。
const router = useRouter()
const route = useRoute()
// 优先用地址参数还原：新标签页打开、刷新、小程序原生页跳转时内存里没有详情数据。
const item = ref(assetDetailFromQuery(route.query) || getAssetDetail())
const loading = ref(false)
const mine = ref(
  route.query.mine != null ? String(route.query.mine) !== '0' : isAssetDetailMine(),
)

const kind = computed(() => item.value?.kind || '')
const mime = computed(() => item.value?.mime || '')

const isImage = computed(() => kind.value === 'image' || mime.value.startsWith('image/'))
const isVideo = computed(
  () => !isImage.value && (kind.value === 'video' || mime.value.startsWith('video/')),
)
const isAudio = computed(
  () =>
    !isImage.value &&
    !isVideo.value &&
    (['audio', 'tts', 'music'].includes(kind.value) || mime.value.startsWith('audio/')),
)

const pageTitle = computed(() => (mine.value ? t('detail.assetTitle') : t('detail.title')))

// 详情页只带 id 跳转：标题、尺寸、是否本人等都由详情接口返回，
// 刷新、新标签页、小程序原生页打开都能还原；参数里的信息只用于首屏兜底。
async function loadDetail() {
  const id = String(route.query.id || item.value?.id || '')
  if (!id) return
  if (!item.value) loading.value = true
  try {
    const detail = await clientAiApi.assetDetail(id)
    if (!detail) return
    item.value = detail
    mine.value = Boolean(detail.mine)
  } catch {
    // 接口失败时保留内存 / 参数里的数据，都没有则展示「内容不存在」。
  } finally {
    loading.value = false
  }
}

const kindLabel = computed(() => {
  const map: Record<string, string> = {
    image: t('detail.kindImage'),
    video: t('detail.kindVideo'),
    audio: t('detail.kindAudio'),
    tts: t('detail.kindTts'),
    music: t('detail.kindMusic'),
    digital: t('detail.kindDigital'),
  }
  return map[kind.value] || t('detail.kindOther')
})

const promptText = computed(() => {
  const value = item.value?.meta?.prompt
  return typeof value === 'string' ? value : ''
})

const dateText = computed(() => {
  const value = item.value?.createdAt
  if (!value) return ''
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString(dateLocale(), { hour12: false })
})

const pixelText = computed(() => {
  const width = Number(item.value?.width || 0)
  const height = Number(item.value?.height || 0)
  return width > 0 && height > 0 ? `${width} × ${height}` : ''
})

const durationText = computed(() => {
  const ms = Number(item.value?.durationMs || 0)
  if (!ms || ms <= 0) return ''
  const total = Math.round(ms / 1000)
  const minutes = Math.floor(total / 60)
  const seconds = total % 60
  return `${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`
})

const sizeText = computed(() => {
  const bytes = Number(item.value?.sizeBytes || 0)
  if (!bytes || bytes <= 0) return ''
  if (bytes >= 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024 / 1024).toFixed(1)} GB`
  if (bytes >= 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(0)} KB`
  return `${bytes} B`
})

// 详情页标题：优先作品标题，其次创作内容首行，最后退回类型名。
const displayTitle = computed(() => {
  const metaTitle = item.value?.meta?.title
  if (typeof metaTitle === 'string' && metaTitle.trim()) return metaTitle.trim()
  const prompt = promptText.value.trim()
  if (prompt) {
    const firstLine = prompt.split('\n')[0]
    return firstLine.length > 40 ? `${firstLine.slice(0, 40)}…` : firstLine
  }
  return kindLabel.value
})

// 标题下方的一行摘要：时间、尺寸、时长、大小按有值拼接。
const metaLine = computed(() =>
  [dateText.value, pixelText.value, durationText.value, sizeText.value].filter(Boolean).join(' · '),
)

// 右侧信息栏最大高度跟随左侧预览区：创作内容超出时在栏内滚动。
const stageEl = ref<HTMLElement | null>(null)
const stageHeight = ref(0)
let stageObserver: ResizeObserver | null = null

onMounted(() => {
  // 先并行拉详情：首屏可能只有 id，其余信息都要等接口返回。
  void loadDetail()
  const el = stageEl.value
  if (!el) return
  stageObserver = new ResizeObserver(() => {
    stageHeight.value = el.offsetHeight
  })
  stageObserver.observe(el)
})

onBeforeUnmount(() => {
  stageObserver?.disconnect()
  stageObserver = null
})

// 举报原因：展示用文案与提交时记录的中文原文一一对应，与 WAP 端保持一致。
const REASONS = [
  { value: '内容不准确', labelKey: 'detail.reason1' },
  { value: '含有有害或违规内容', labelKey: 'detail.reason2' },
  { value: '侵犯隐私或版权', labelKey: 'detail.reason3' },
  { value: '其他问题', labelKey: 'detail.reason4' },
]
const reportVisible = ref(false)
const reportReason = ref('')
// 「其他问题」需要补充问题描述，用于后台定位具体问题。
const reportOther = ref('')
const reportSubmitting = ref(false)

function goBack() {
  if (window.history.length > 1) router.back()
  else router.push('/assets')
}

// 下载原文件：拉取 blob 后按原文件名保存，失败时退回新窗口打开。
async function download() {
  const url = item.value?.url
  if (!url) return
  const name = item.value?.fileId || url.split('?')[0].split('/').pop() || 'asset'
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

function openReport() {
  if (!getToken()) {
    ElMessage.warning(t('detail.reportLogin'))
    router.push({ name: 'login', query: { redirect: '/asset-detail' } })
    return
  }
  reportReason.value = ''
  reportOther.value = ''
  reportVisible.value = true
}

// 删除本人资产：二次确认后调用接口，成功后返回「我的作品」列表。
async function removeAsset() {
  const id = item.value?.id
  if (!id) return
  try {
    await ElMessageBox.confirm(t('detail.deleteConfirm'), t('detail.delete'), {
      type: 'warning',
      confirmButtonText: t('detail.delete'),
      cancelButtonText: t('detail.cancel'),
    })
  } catch {
    return
  }
  try {
    await clientAiApi.deleteAsset(id)
    ElMessage.success(t('detail.deleteSuccess'))
    router.replace('/assets')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('detail.deleteFail'))
  }
}

async function submitReport() {
  if (!reportReason.value) {
    ElMessage.warning(t('detail.reportRequired'))
    return
  }
  const other = reportOther.value.trim()
  // 选择「其他问题」时必须补充问题描述，否则后台无法定位具体问题。
  if (reportReason.value === '其他问题' && !other) {
    ElMessage.warning(t('detail.reportOtherRequired'))
    return
  }
  const target = item.value
  if (!target) return
  const detail = promptText.value || target.url || ''
  const reasonText = other ? `${reportReason.value}：${other}` : reportReason.value
  let content = `${kindLabel.value}举报｜原因：${reasonText}｜页面：/asset-detail｜内容：${detail}`
  if (content.length > 500) content = `${content.slice(0, 500)}…`
  reportSubmitting.value = true
  try {
    await clientUserApi.createFeedback({ content, contact: '', page: '/asset-detail' })
    reportVisible.value = false
    reportReason.value = ''
    reportOther.value = ''
    ElMessage.success(t('detail.reportSuccess'))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('detail.reportFail'))
  } finally {
    reportSubmitting.value = false
  }
}
</script>

<template>
  <div class="asset-detail">
    <div class="asset-detail__bar">
      <el-button text :icon="ArrowLeft" @click="goBack">{{ t('detail.back') }}</el-button>
      <span class="asset-detail__crumb">{{ pageTitle }}</span>
    </div>

    <section v-if="!item && !loading" class="asset-detail__card asset-detail__empty">
      <p>{{ t('detail.invalid') }}</p>
      <el-button @click="goBack">{{ t('detail.back') }}</el-button>
    </section>

    <template v-else-if="item">
      <!-- 顶部标题区：类型标签 + 标题 + 摘要，右侧放操作按钮 -->
      <header class="asset-detail__head">
        <div class="asset-detail__head-main">
          <h1 class="asset-detail__title">{{ displayTitle }}</h1>
          <p v-if="metaLine" class="asset-detail__meta">{{ metaLine }}</p>
        </div>
        <div class="asset-detail__head-actions">
          <el-button v-if="mine" type="primary" :icon="Download" @click="download">
            {{ t('detail.download') }}
          </el-button>
          <el-button v-if="mine" type="danger" :icon="Delete" @click="removeAsset">
            {{ t('detail.delete') }}
          </el-button>
          <el-button :icon="Warning" @click="openReport">{{ t('detail.report') }}</el-button>
        </div>
      </header>

      <div class="asset-detail__body">
        <!-- 左侧大画布：图片 / 视频 / 音频预览 -->
        <section
          ref="stageEl"
          class="asset-detail__stage"
          :class="{ 'asset-detail__stage--audio': isAudio, 'asset-detail__stage--empty': !isImage && !isVideo && !isAudio }"
        >
          <img v-if="isImage" class="asset-detail__image" :src="item.url" alt="" />
          <!-- 音视频统一使用站点自定义播放器，避免浏览器原生控件样式不一致 -->
          <MediaPlayer
            v-else-if="isVideo"
            class="asset-detail__player"
            :src="item.url"
            kind="video"
            :poster="item.thumbUrl || undefined"
          />
          <div v-else-if="isAudio" class="asset-detail__audio">
            <div class="asset-detail__cover">
              <img v-if="item.thumbUrl" :src="item.thumbUrl" alt="" />
              <span v-else class="asset-detail__cover-glyph">♪</span>
            </div>
            <div class="asset-detail__audio-main">
              <p class="asset-detail__audio-name">{{ displayTitle }}</p>
              <small>{{ kindLabel }}</small>
              <MediaPlayer class="asset-detail__player" :src="item.url" kind="audio" />
            </div>
          </div>
          <p v-else class="asset-detail__unsupported">{{ t('detail.unsupported') }}</p>
        </section>

        <!-- 右侧信息栏：基本信息 / 创作内容 -->
        <aside
          class="asset-detail__side"
          :style="stageHeight ? { maxHeight: `${stageHeight}px` } : undefined"
        >
          <section class="asset-detail__card">
            <h3 class="asset-detail__section-title">{{ t('detail.basic') }}</h3>
            <div class="asset-detail__row">
              <span>{{ t('detail.type') }}</span>
              <span>{{ kindLabel }}</span>
            </div>
            <div v-if="dateText" class="asset-detail__row">
              <span>{{ t('detail.createdAt') }}</span>
              <span>{{ dateText }}</span>
            </div>
            <div v-if="pixelText" class="asset-detail__row">
              <span>{{ t('detail.size') }}</span>
              <span>{{ pixelText }}</span>
            </div>
            <div v-if="durationText" class="asset-detail__row">
              <span>{{ t('detail.duration') }}</span>
              <span>{{ durationText }}</span>
            </div>
            <div v-if="sizeText" class="asset-detail__row">
              <span>{{ t('detail.fileSize') }}</span>
              <span>{{ sizeText }}</span>
            </div>
            <div v-if="mime" class="asset-detail__row">
              <span>{{ t('detail.format') }}</span>
              <span>{{ mime }}</span>
            </div>
          </section>

          <section v-if="promptText" class="asset-detail__card asset-detail__card--scroll">
            <h3 class="asset-detail__section-title">{{ t('detail.content') }}</h3>
            <p class="asset-detail__content">{{ promptText }}</p>
          </section>
        </aside>
      </div>
    </template>

    <el-dialog v-model="reportVisible" :title="t('detail.reportTitle')" width="420px">
      <el-radio-group v-model="reportReason" class="asset-detail__reasons">
        <el-radio v-for="reason in REASONS" :key="reason.value" :value="reason.value">
          {{ t(reason.labelKey) }}
        </el-radio>
      </el-radio-group>
      <el-input
        v-if="reportReason === '其他问题'"
        v-model="reportOther"
        class="asset-detail__report-other"
        type="textarea"
        :rows="3"
        maxlength="200"
        show-word-limit
        :placeholder="t('detail.reportOtherPlaceholder')"
      />
      <template #footer>
        <el-button @click="reportVisible = false">{{ t('detail.cancel') }}</el-button>
        <el-button type="primary" :loading="reportSubmitting" @click="submitReport">
          {{ t('detail.reportSubmit') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.asset-detail {
  width: 100%;
  margin: 0 auto;
  padding-bottom: 40px;
}
.asset-detail__bar {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 16px;
}
.asset-detail__crumb {
  font-size: 13px;
  color: var(--el-text-color-secondary, #909399);
}
/* 顶部标题区：左侧类型/标题/摘要，右侧操作按钮 */
.asset-detail__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 24px;
  margin-bottom: 20px;
}
.asset-detail__head-main {
  flex: 1;
  min-width: 0;
}
.asset-detail__kind {
  margin-bottom: 10px;
}
.asset-detail__title {
  margin: 0 0 8px;
  font-size: 26px;
  font-weight: 650;
  line-height: 1.3;
  word-break: break-word;
}
.asset-detail__meta {
  margin: 0;
  font-size: 13px;
  color: var(--el-text-color-secondary, #909399);
}
.asset-detail__head-actions {
  display: flex;
  flex: none;
  gap: 12px;
}
/* 主体双栏：左侧大预览，右侧信息栏 */
.asset-detail__body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 360px;
  gap: 20px;
  align-items: start;
}
.asset-detail__stage {
  position: sticky;
  top: 88px;
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 420px;
  padding: 16px;
  overflow: hidden;
  border-radius: 18px;
  background: #0e1523;
}
.asset-detail__stage--audio,
.asset-detail__stage--empty {
  background: var(--el-fill-color-light, #f5f7fa);
}
.asset-detail__side {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}
.asset-detail__side .asset-detail__card {
  flex: none;
}
/* 创作内容卡片撑满信息栏剩余高度，文字过长时卡片内部滚动 */
.asset-detail__card--scroll {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  min-height: 0;
}
.asset-detail__card--scroll .asset-detail__content {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
}
.asset-detail__card {
  background: var(--el-bg-color, #fff);
  border: 1px solid var(--el-border-color-lighter, #ebeef5);
  border-radius: 14px;
  padding: 20px;
}
.asset-detail__image {
  max-width: 100%;
  max-height: 76vh;
  border-radius: 12px;
  object-fit: contain;
}
.asset-detail__player {
  width: 100%;
}
.asset-detail__audio {
  display: flex;
  align-items: center;
  gap: 20px;
  width: 100%;
  max-width: 620px;
  padding: 24px;
  border-radius: 16px;
  background: var(--el-bg-color, #fff);
}
.asset-detail__cover {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 120px;
  height: 120px;
  flex: none;
  overflow: hidden;
  border-radius: 14px;
  background: linear-gradient(135deg, #dbe7ff 0%, #8fb2ff 100%);
}
.asset-detail__cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.asset-detail__cover-glyph {
  font-size: 36px;
  color: #fff;
}
.asset-detail__audio-main {
  flex: 1;
  min-width: 0;
}
.asset-detail__audio-name {
  margin: 0 0 4px;
  font-size: 16px;
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.asset-detail__audio-main small {
  color: var(--el-text-color-secondary, #909399);
}
.asset-detail__audio-main .asset-detail__player {
  margin-top: 10px;
}
.asset-detail__unsupported {
  margin: 0;
  color: var(--el-text-color-secondary, #909399);
}
.asset-detail__section-title {
  margin: 0 0 12px;
  font-size: 15px;
  font-weight: 600;
}
.asset-detail__row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 24px;
  padding: 8px 0;
  font-size: 14px;
  border-bottom: 1px solid var(--el-border-color-lighter, #ebeef5);
}
.asset-detail__row:last-child {
  border-bottom: 0;
}
.asset-detail__row span:first-child {
  color: var(--el-text-color-secondary, #909399);
}
.asset-detail__row span:last-child {
  text-align: right;
  word-break: break-all;
}
.asset-detail__content {
  margin: 0;
  font-size: 14px;
  line-height: 1.7;
  white-space: pre-wrap;
  max-height: 245px;
  overflow-y: auto;
  overflow-x: hidden;
}
.asset-detail__empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 16px;
  padding: 56px 20px;
  color: var(--el-text-color-secondary, #909399);
}
.asset-detail__reasons {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
}
.asset-detail__report-other {
  margin-top: 12px;
}
/* 窄屏回落单列，避免信息栏被挤压 */
@media (max-width: 1200px) {
  .asset-detail__head {
    flex-direction: column;
    gap: 16px;
  }
  .asset-detail__body {
    grid-template-columns: 1fr;
  }
  .asset-detail__stage {
    position: static;
    min-height: 0;
  }
  /* 单列时不再限制信息栏高度，内容自然展开 */
  .asset-detail__side {
    max-height: none !important;
  }
  .asset-detail__card--scroll {
    flex: none;
  }
  .asset-detail__card--scroll .asset-detail__content {
    max-height: 220px;
    overflow-y: auto;
    overflow-x: hidden;
    -webkit-overflow-scrolling: touch;
  }
  .asset-detail__title {
    font-size: 22px;
  }
}
</style>
