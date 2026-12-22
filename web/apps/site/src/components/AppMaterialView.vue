<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  ArrowRight,
  Download,
  FullScreen,
  RefreshLeft,
  RefreshRight,
  VideoPlay,
  ZoomIn,
  ZoomOut,
} from '@element-plus/icons-vue'
import { clientAiApi, type AIAsset, type AppView, type DecoBlock } from '@cs/api-sdk'
import {
  appMaterialDefinition,
  parseAppMaterialType,
  propNumber,
  propString,
} from '@cs/page-schema'
import musicCover from '../assets/music-cover.png'
import { renderPluginMaterial } from '../utils/plugins'
import { MediaPlayer, assetDetailQuery, setAssetDetail, thumbSrc } from '@cs/ui'
import { dateLocale, t } from '../utils/i18n'

// 应用专属物料：内置应用按静态注册表渲染，外部应用调用清单入口模块的 renderMaterial。
const props = defineProps<{
  block: DecoBlock
  app?: AppView
  appCode?: string
  /** 位于应用容器内：容器已提供内边距，内容块不再叠加左右留白。 */
  inset?: boolean
}>()

const def = computed(() => appMaterialDefinition(props.block.type))
const title = computed(() => propString(props.block, 'title'))
const router = useRouter()
// 「我的作品」右上角更多：跳转到我的资产页面。
function goAssets() {
  router.push('/assets')
}
const works = ref<AIAsset[]>([])
const worksLoading = ref(false)
const unsupported = ref(false)
const host = ref<HTMLElement>()
// 音视频作品点击后弹窗用自定义播放器播放；图片作品用放大查看器（带下载）。
const preview = ref<AIAsset | null>(null)
const previewVisible = ref(false)
const viewerVisible = ref(false)
const viewerImages = ref<string[]>([])
const viewerAsset = ref<AIAsset | null>(null)

const kind = computed(() => def.value?.kind || 'image')
const isAudio = computed(() => kind.value === 'audio' || kind.value === 'tts')
const isVideo = computed(() => kind.value === 'video')

// 作品卡片使用服务端缩略图，视频用抽帧封面代替 video 元素，避免多卡片同时解码卡顿。
const thumbFailed = ref<Record<string, boolean>>({})
const posterFailed = ref<Record<string, boolean>>({})

function workImageSrc(url: string): string {
  if (!url) return ''
  return thumbFailed.value[url] ? url : thumbSrc(url, 480)
}

function workPosterSrc(url: string): string {
  if (!url) return ''
  return thumbSrc(url, 480, 2)
}

function onWorkImageError(url: string) {
  if (!url || thumbFailed.value[url]) return
  thumbFailed.value = { ...thumbFailed.value, [url]: true }
}

function onWorkPosterError(url: string) {
  if (!url || posterFailed.value[url]) return
  posterFailed.value = { ...posterFailed.value, [url]: true }
}

let alive = true
let dispose: (() => void) | undefined

async function loadWorks() {
  const material = def.value
  if (!material || material.view !== 'works') return
  worksLoading.value = true
  try {
    const limit = Math.min(24, Math.max(1, propNumber(props.block, 'limit', 8)))
    // 应用容器里的作品列表展示当前用户自己的作品（我的作品），不是公开作品。
    const res = await clientAiApi.assets({ page: 1, pageSize: limit, kind: assetKindOf(material) })
    works.value = res.list || []
  } catch {
    works.value = []
  } finally {
    worksLoading.value = false
  }
}

// 物料作品类型映射到「我的作品」的资产类型：音乐作品用 music，语音合成用 tts。
function assetKindOf(material: { kind?: string }): string | undefined {
  if (material.kind === 'audio') return 'music'
  return material.kind || undefined
}

// 作品点击：统一进入作品详情页，与 WAP 端一致。
function openWork(item: AIAsset) {
  setAssetDetail(item, true)
  void router.push({ path: '/asset-detail', query: assetDetailQuery(item, true) })
}

// 下载放大查看的原图：拉取 blob 后触发下载，失败时退回新窗口打开。
async function downloadViewerImage() {
  const item = viewerAsset.value
  const url = item?.url || viewerImages.value[0]
  if (!url) return
  const name = item?.fileId || url.split('?')[0].split('/').pop() || 'image'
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

function voiceLabel(item: AIAsset): string {
  const value = item.meta?.voice
  if (typeof value === 'string' && value) return value
  return kind.value === 'tts' ? t('speech.tts') : t('appMaterial.audioWorks')
}

function workDate(item: AIAsset): string {
  return item.createdAt ? new Date(item.createdAt).toLocaleString(dateLocale(), { hour12: false }) : ''
}

async function mountPlugin() {
  if (def.value) return
  const parsed = parseAppMaterialType(props.block.type)
  // 优先使用当前应用页编码，其次才是物料类型里声明的命名空间。
  const code = props.appCode || props.app?.code || parsed?.code || ''
  if (!host.value || !code) {
    unsupported.value = true
    return
  }
  const cleanup = await renderPluginMaterial(code, host.value, {
    type: props.block.type,
    props: props.block.props || {},
    block: props.block,
  })
  if (!cleanup) {
    unsupported.value = true
    return
  }
  if (alive) dispose = cleanup
  else cleanup()
}

onMounted(() => {
  void loadWorks()
  void mountPlugin()
})

onBeforeUnmount(() => {
  alive = false
  try {
    dispose?.()
  } catch {
    // 物料清理失败不影响页面其他区块
  }
})
</script>

<template>
  <div class="app-material" :class="{ 'app-material--inset': inset }">
    <template v-if="def && def.view === 'works'">
      <div class="app-material__head">
        <h3 v-if="title" class="app-material__title">{{ title }}</h3>
        <button type="button" class="app-material__more" @click="goAssets">
          {{ t('works.more') }}<el-icon><ArrowRight /></el-icon>
        </button>
      </div>
      <div
        v-if="works.length"
        class="app-material__works"
        :class="{ 'app-material__works--audio': isAudio }"
      >
        <!-- 音频作品：展示封面，点击弹窗用自定义播放器播支 -->
        <template v-if="isAudio">
          <button
            v-for="item in works"
            :key="item.id"
            type="button"
            class="app-material__work app-material__work--audio"
            @click="openWork(item)"
          >
            <span class="app-material__cover">
              <img :src="item.thumbUrl || musicCover" :alt="t('appMaterial.audioCover')" />
              <span class="app-material__play"><el-icon><VideoPlay /></el-icon></span>
            </span>
            <span class="app-material__work-meta">
              <span>{{ voiceLabel(item) }}</span>
              <small>{{ workDate(item) }}</small>
            </span>
          </button>
        </template>
        <!-- 图片作品：点击打开放大查看器；视频作品：点击弹窗用自定义播放器 -->
        <template v-else>
          <button
            v-for="item in works"
            :key="item.id"
            type="button"
            class="app-material__work"
            @click="openWork(item)"
          >
            <img
              v-if="item.thumbUrl"
              :src="workImageSrc(item.thumbUrl)"
              alt=""
              loading="lazy"
              decoding="async"
              @error="onWorkImageError(item.thumbUrl)"
            />
            <!-- 视频没有封面图时由服务端抽取第 2 秒画面作为封面 -->
            <img
              v-else-if="isVideo && item.url && !posterFailed[item.url]"
              :src="workPosterSrc(item.url)"
              alt=""
              loading="lazy"
              decoding="async"
              @error="onWorkPosterError(item.url)"
            />
            <video
              v-else-if="isVideo"
              class="app-material__frame"
              :src="`${item.url}#t=0.1`"
              preload="metadata"
              muted
              playsinline
            />
            <img
              v-else
              :src="workImageSrc(item.url)"
              alt=""
              loading="lazy"
              decoding="async"
              @error="onWorkImageError(item.url)"
            />
            <span v-if="isVideo" class="app-material__play app-material__play--static">
              <el-icon><VideoPlay /></el-icon>
            </span>
          </button>
        </template>
      </div>
      <p v-else-if="worksLoading" class="app-material__muted">{{ t('appMaterial.loadingWorks') }}</p>
      <p v-else class="app-material__muted">{{ t('appMaterial.noWorks') }}</p>

      <el-dialog
        v-model="previewVisible"
        :title="preview ? (isVideo ? t('appMaterial.videoWork') : voiceLabel(preview)) : t('appMaterial.work')"
        width="720px"
        destroy-on-close
      >
        <template v-if="preview">
          <MediaPlayer :src="preview.url" :kind="isVideo ? 'video' : 'audio'" />
          <div class="app-material__dialog-meta">
            <span>{{ workDate(preview) }}</span>
            <a :href="preview.url" target="_blank" rel="noreferrer">{{ t(isVideo ? 'video.downloadVideo' : 'speech.downloadAudio') }}</a>
          </div>
        </template>
      </el-dialog>

      <!-- 图片使用框架自带查看器放大预览，工具栏最右侧提供下载 -->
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
          <el-icon class="app-material__viewer-download" @click="downloadViewerImage"><Download /></el-icon>
        </template>
      </el-image-viewer>
    </template>

    <div v-else ref="host" class="app-material__plugin" />
    <p v-if="unsupported" class="app-material__muted">{{ t('appMaterial.unsupported', { type: block.type }) }}</p>
  </div>
</template>

<style scoped>
.app-material {
  width: 100%;
  padding: 20px 32px;
  box-sizing: border-box;
}
.app-material--inset {
  padding: 0;
}
.app-material__title {
  margin: 0 0 12px;
  font-size: 17px;
  font-weight: 650;
}
/* 作品区标题行：标题在左，「更多」在右跳转我的资产。 */
.app-material__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
}
.app-material__head .app-material__title {
  margin: 0;
}
.app-material__more {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--el-text-color-secondary);
  font-size: 13px;
  cursor: pointer;
}
.app-material__more:hover {
  color: var(--el-color-primary);
}
.app-material__works {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}
.app-material__work {
  position: relative;
  display: block;
  width: 100%;
  padding: 0;
  border: 0;
  aspect-ratio: 1 / 1;
  overflow: hidden;
  border-radius: 10px;
  background: var(--el-fill-color-light);
  cursor: pointer;
}
.app-material__work img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.app-material__work video {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}
/* 音频作品卡片：方形封面
+ 音色/时间信息，点击弹窗播支 */
.app-material__work--audio {
  display: flex;
  flex-direction: column;
  gap: 8px;
  aspect-ratio: auto;
  overflow: visible;
  padding: 0;
  border: 0;
  background: transparent;
  color: inherit;
  text-align: left;
  cursor: pointer;
}
.app-material__cover {
  position: relative;
  display: block;
  aspect-ratio: 1 / 1;
  overflow: hidden;
  border-radius: 10px;
  background: var(--el-fill-color-light);
}
.app-material__play {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 22px;
  color: #fff;
  background: rgba(13, 22, 36, 0.32);
  opacity: 0;
  transition: opacity 0.15s;
}
.app-material__work--audio:hover .app-material__play {
  opacity: 1;
}
.app-material__play--static {
  opacity: 1;
  font-size: 26px;
}
.app-material__viewer-download {
  cursor: pointer;
}
.app-material__work-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 12px;
}
.app-material__work-meta small {
  color: var(--el-text-color-secondary);
}
.app-material__dialog-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 12px;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.app-material__muted {
  margin: 8px 0;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
.app-material__plugin {
  width: 100%;
}
@media (max-width: 768px) {
  .app-material {
    padding: 16px;
  }
  .app-material__works {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
