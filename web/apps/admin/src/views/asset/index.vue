<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { aiApi, type AIAsset } from '@cs/api-sdk'
// 与用户端一致的音频封面图（语音/音频与音乐区分）。
import audioCover from '../../assets/audio-cover.png'
import musicCover from '../../assets/music-cover.png'

const loading = ref(false)
const rows = ref<AIAsset[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(18)
const kind = ref('')
const keyword = ref('')
// 公开状态筛选：空为全部，public 公开，hidden 隐藏。
const visibility = ref('')

const visibilityOptions = [
  { value: '', label: '全部状态' },
  { value: 'public', label: '公开' },
  { value: 'hidden', label: '隐藏' },
]

const kinds = [
  { value: '', label: '全部类型' },
  { value: 'image', label: '图片' },
  { value: 'video', label: '视频' },
  { value: 'audio', label: '音频' },
  { value: 'music', label: '音乐' },
  { value: 'tts', label: '语音' },
  { value: 'text', label: '文本' },
]

async function load() {
  loading.value = true
  try {
    const res = await aiApi.assets({
      page: page.value,
      pageSize: pageSize.value,
      kind: kind.value || undefined,
      keyword: keyword.value.trim() || undefined,
      public: visibility.value || undefined,
    })
    rows.value = res.list
    total.value = res.total
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function reset() {
  page.value = 1
  void load()
}

function formatSize(bytes: number) {
  if (!bytes) return '—'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(2)} MB`
}

function formatTime(value: string) {
  return value ? new Date(value).toLocaleString('zh-CN') : '—'
}

const mediaVisible = ref(false)
const mediaRow = ref<AIAsset | null>(null)

const kindLabels: Record<string, string> = {
  image: '图片',
  video: '视频',
  digital: '数字人',
  audio: '音频',
  music: '音乐',
  tts: '语音',
  text: '文本',
}

function kindLabel(kind: string) {
  return kindLabels[kind] || kind || '文件'
}

function openMedia(row: AIAsset) {
  // 图片使用 el-image 自带的大图浏览，不使用弹窗。
  if (row.kind === 'image' || !row.url) return
  mediaRow.value = row
  mediaVisible.value = true
}

// 切换公开/隐藏：隐藏后站点作品列表不再展示该资产。
async function togglePublic(row: AIAsset) {
  const next = !row.public
  try {
    await aiApi.setAssetPublic(row.id, next)
    row.public = next
    ElMessage.success(next ? '已设为公开' : '已隐藏')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '操作失败')
  }
}

async function removeAsset(row: AIAsset) {
  try {
    await ElMessageBox.confirm('删除后该资产不再出现在列表中（文件与原记录保留），确认删除？', '删除资产', {
      type: 'warning',
      confirmButtonText: '删除',
    })
  } catch {
    return
  }
  try {
    await aiApi.deleteAsset(row.id)
    ElMessage.success('已删除')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '删除失败')
  }
}

onMounted(load)
</script>

<template>
  <div>
    <div class="toolbar">
      <div>
        <h2>资产列表</h2>
        <p class="sub">AI 生成的图片、视频、音频与音乐资产，按租户隔离。</p>
      </div>
      <div class="actions">
        <el-input
          v-model="keyword"
          placeholder="搜索所属用户"
          clearable
          style="width: 180px"
          @keyup.enter="reset"
          @clear="reset"
        />
        <el-select v-model="kind" style="width: 140px" @change="reset">
          <el-option v-for="item in kinds" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-select v-model="visibility" style="width: 120px" @change="reset">
          <el-option v-for="item in visibilityOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-button @click="load">刷新</el-button>
      </div>
    </div>

    <div v-loading="loading" class="asset-grid">
      <el-empty v-if="!loading && !rows.length" description="暂无资产" />
      <div v-for="row in rows" :key="row.id" class="asset-card">
        <div class="preview" :class="[`kind-${row.kind || 'file'}`, { clickable: !!row.url && row.kind !== 'image' }]" @click="openMedia(row)">
          <el-image
            v-if="row.kind === 'image' && (row.thumbUrl || row.url)"
            class="preview-image"
            :src="row.thumbUrl || row.url"
            :alt="row.id"
            fit="cover"
            :preview-src-list="row.url ? [row.url] : []"
            preview-teleported
            hide-on-click-modal
          />
          <img
            v-else-if="row.kind === 'music'"
            class="preview-cover"
            :src="musicCover"
            alt=""
          />
          <img
            v-else-if="row.kind === 'audio' || row.kind === 'tts'"
            class="preview-cover"
            :src="audioCover"
            alt=""
          />
          <video
            v-else-if="(row.kind === 'video' || row.kind === 'digital') && row.url"
            class="preview-video"
            :src="`${row.url}#t=0.1`"
            muted
            playsinline
            preload="metadata"
          />
          <div v-else class="placeholder">
            <el-icon v-if="row.kind === 'video' || row.kind === 'digital'"><VideoPlay /></el-icon>
            <el-icon v-else-if="row.kind === 'music'"><Headset /></el-icon>
            <el-icon v-else-if="row.kind === 'audio' || row.kind === 'tts'"><Microphone /></el-icon>
            <el-icon v-else><Document /></el-icon>
            <span>{{ kindLabel(row.kind) }}</span>
            <small v-if="row.url">点击查看</small>
          </div>
        </div>
        <div class="meta">
          <div class="line">
            <el-tag size="small" effect="plain">{{ row.kind || 'file' }}</el-tag>
            <el-tag size="small" :type="row.public ? 'success' : 'info'" effect="plain">{{ row.public ? '公开' : '隐藏' }}</el-tag>
            <span class="muted">{{ formatSize(row.sizeBytes) }}</span>
          </div>
          <div class="line muted">
            <span>所属用户</span>
            <span class="owner">{{ row.userName || row.userId || '—' }}</span>
          </div>
          <div class="line muted">
            {{ row.width && row.height ? `${row.width} × ${row.height}` : row.mime || '—' }}
          </div>
          <div class="line muted">{{ formatTime(row.createdAt) }}</div>
          <div class="ops">
            <a v-if="row.url" class="link" :href="row.url" target="_blank" rel="noreferrer">打开原文件</a>
            <span v-else />
            <div class="ops-right">
              <el-button
                v-perm="'admin:ai:assets:manage'"
                link
                type="primary"
                size="small"
                @click="togglePublic(row)"
              >
                {{ row.public ? '隐藏' : '公开' }}
              </el-button>
              <el-button
                v-perm="'admin:ai:assets:manage'"
                link
                type="danger"
                size="small"
                @click="removeAsset(row)"
              >
                删除
              </el-button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <el-dialog v-model="mediaVisible" :title="kindLabel(mediaRow?.kind || '')" width="760px" class="media-dialog" destroy-on-close>
      <div v-if="mediaRow" class="media-body">
        <video v-if="mediaRow.kind === 'video' || mediaRow.kind === 'digital'" :src="mediaRow.url" controls autoplay />
        <audio v-else-if="mediaRow.kind === 'audio' || mediaRow.kind === 'music' || mediaRow.kind === 'tts'" :src="mediaRow.url" controls autoplay />
        <div v-else class="placeholder">
          <el-icon><Document /></el-icon>
          <span>{{ kindLabel(mediaRow.kind) }}</span>
        </div>
      </div>
      <template #footer>
        <a v-if="mediaRow?.url" class="link" :href="mediaRow.url" target="_blank" rel="noreferrer">在新窗口打开原文件</a>
      </template>
    </el-dialog>

    <div class="pager">
      <el-pagination
        v-model:current-page="page"
        v-model:page-size="pageSize"
        :total="total"
        :page-sizes="[18, 36, 54]"
        layout="total, sizes, prev, pager, next"
        @current-change="load"
        @size-change="reset"
      />
    </div>
  </div>
</template>

<style scoped>
.toolbar {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}
.toolbar h2 {
  margin: 0;
  font-size: 18px;
}
.toolbar .sub {
  margin: 4px 0 0;
  color: #8a95a5;
  font-size: 12.5px;
}
.actions {
  display: flex;
  gap: 8px;
}
.asset-grid {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 14px;
  min-height: 160px;
}
/* 每页数量为 18/36/54，列数取 6/3/2 均可被整除，保证每行铺满。 */
@media (max-width: 1700px) {
  .asset-grid {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
}
@media (max-width: 1250px) {
  .asset-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}
@media (max-width: 900px) {
  .asset-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 680px) {
  .asset-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
.asset-grid .el-empty {
  grid-column: 1 / -1;
  width: 100%;
}
.asset-card {
  overflow: hidden;
  border: 1px solid #e9edf3;
  border-radius: 12px;
  background: #fff;
}
.preview {
  display: flex;
  align-items: center;
  justify-content: center;
  aspect-ratio: 4 / 3;
  background: #f6f8fb;
  overflow: hidden;
}
.preview-image {
  display: block;
  width: 100%;
  height: 100%;
}
.preview-image :deep(.el-image__inner) {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
/* 音频统一使用与用户端一致的封面图。 */
.preview-cover {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}
/* 视频直接渲染第一帧作为缩略图。 */
.preview-video {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  background: #000;
}
.preview.clickable {
  cursor: zoom-in;
}
.preview.kind-image {
  background: #eef4ff;
}
.preview.kind-video {
  background: #f3edff;
}
.preview.kind-video .placeholder {
  color: #7c3aed;
}
.preview.kind-audio,
.preview.kind-tts {
  background: #e9f8ef;
}
.preview.kind-audio .placeholder,
.preview.kind-tts .placeholder {
  color: #16a34a;
}
.preview.kind-music {
  background: #fff5e6;
}
.preview.kind-music .placeholder {
  color: #d97706;
}
.preview.kind-text {
  background: #f2f4f7;
}
.preview.kind-text .placeholder {
  color: #475569;
}
.placeholder {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  color: #9aa5b4;
  font-size: 12px;
}
.placeholder .el-icon {
  font-size: 26px;
}
.placeholder small {
  font-size: 11px;
  color: #a9b3c1;
}
.owner {
  max-width: 130px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.media-dialog :deep(.el-dialog__body) {
  overflow: hidden;
}
.media-body {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 160px;
  overflow: hidden;
}
.media-body video {
  width: 100%;
  max-height: 60vh;
}
.media-body audio {
  width: 100%;
}
.meta {
  padding: 10px 12px 12px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
}
.line {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.muted {
  color: #8a95a5;
}
.ops {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.ops-right {
  display: flex;
  align-items: center;
  gap: 4px;
}
.link {
  color: var(--cs-brand, #2f6bff);
  text-decoration: none;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
