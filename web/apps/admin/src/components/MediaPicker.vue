<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Loading } from '@element-plus/icons-vue'
import { decorationApi } from '@cs/api-sdk'

const props = withDefaults(
  defineProps<{
    modelValue: string
    kind?: 'image' | 'video'
    fit?: string
    showFit?: boolean
    /** 预览区最大宽度，默认 220px；弹窗场景可传 100% 展示大图。 */
    previewWidth?: string
    /** 图片预览宽高比，默认 16/9，方形封面可传 1/1。 */
    previewAspect?: string
  }>(),
  {
    kind: 'image',
    fit: '',
    showFit: true,
    previewWidth: '220px',
    previewAspect: '16 / 9',
  },
)
const emit = defineEmits<{ 'update:modelValue': [value: string]; 'update:fit': [value: string] }>()

const uploading = ref(false)

async function onChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  uploading.value = true
  try {
    const res = await decorationApi.uploadTenantTemplateAsset(file, props.kind)
    emit('update:modelValue', res.url)
    ElMessage.success(props.kind === 'video' ? '视频已上传' : '图片已上传')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '上传失败')
  } finally {
    uploading.value = false
  }
}
</script>

<template>
  <div class="media-picker">
    <div
      v-if="modelValue"
      class="media-picker__preview"
      :class="`is-${kind}`"
      :style="{ maxWidth: previewWidth, aspectRatio: kind === 'image' ? previewAspect : undefined }"
    >
      <video v-if="kind === 'video'" :src="modelValue" muted playsinline />
      <!-- 图片支持点击放大浏览，弹窗内也能查看完整大图。 -->
      <el-image
        v-else
        class="media-picker__image"
        :src="modelValue"
        fit="cover"
        :preview-src-list="[modelValue]"
        :initial-index="0"
        preview-teleported
        hide-on-click-modal
      />
      <div v-if="uploading" class="media-picker__mask">
        <el-icon class="is-loading"><Loading /></el-icon>
        <span>上传中…</span>
      </div>
    </div>
    <div v-if="showFit && kind === 'image' && modelValue" class="media-picker__fit">
      <span class="media-picker__fit-label">显示方式</span>
      <el-select
        :model-value="fit || 'cover'"
        size="small"
        style="width: 120px"
        @update:model-value="(v: string) => emit('update:fit', v)"
      >
        <el-option label="裁剪填充" value="cover" />
        <el-option label="完整显示" value="contain" />
        <el-option label="拉伸填充" value="fill" />
        <el-option label="原始尺寸" value="none" />
      </el-select>
    </div>
    <div class="media-picker__actions">
      <label class="media-picker__upload" :class="{ 'is-loading': uploading }">
        <input
          type="file"
          :accept="kind === 'video' ? 'video/mp4,video/webm,video/quicktime,video/ogg' : 'image/jpeg,image/png,image/webp,image/gif'"
          hidden
          @change="onChange"
        />
        <el-icon v-if="uploading" class="is-loading media-picker__spinner"><Loading /></el-icon>
        {{ uploading ? '上传中…' : modelValue ? '更换' : kind === 'video' ? '上传视频' : '上传图片' }}
      </label>
      <button v-if="modelValue && !uploading" type="button" class="media-picker__clear" @click="emit('update:modelValue', '')">
        移除
      </button>
      <span v-if="modelValue" class="media-picker__path">{{ modelValue }}</span>
    </div>
  </div>
</template>

<style scoped>
.media-picker {
  width: 100%;
}

.media-picker__preview {
  position: relative;
  width: 100%;
  max-width: 220px;
  margin-bottom: 6px;
  border: 1px solid var(--cs-line);
  border-radius: 8px;
  overflow: hidden;
  background: #f1f5f9;
}

.media-picker__fit {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 6px;
}

.media-picker__fit-label {
  font-size: 12px;
  color: var(--cs-muted, #94a3b8);
}

.media-picker__mask {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  background: rgb(15 23 42 / 45%);
  color: #fff;
  font-size: 12px;
}

.media-picker__preview.is-image {
  aspect-ratio: 16 / 9;
}

.media-picker__preview img,
.media-picker__preview video {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.media-picker__image {
  display: block;
  width: 100%;
  height: 100%;
  cursor: zoom-in;
}

.media-picker__actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
}

.media-picker__upload {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 12px;
  border: 1px solid var(--cs-line);
  border-radius: 6px;
  font-size: 12px;
  color: var(--cs-ink-2, #475569);
  cursor: pointer;
  transition: all 0.15s;
}

.media-picker__upload:hover {
  border-color: var(--cs-brand);
  color: var(--cs-brand);
}

.media-picker__upload.is-loading {
  opacity: 0.6;
  pointer-events: none;
}

.media-picker__clear {
  padding: 0;
  border: none;
  background: none;
  font-size: 12px;
  color: #dc2626;
  cursor: pointer;
}

.media-picker__path {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11px;
  color: var(--cs-muted);
}
</style>
