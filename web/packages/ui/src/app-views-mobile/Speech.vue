<script setup lang="ts">
// 语音工坊移动端界面（Web 复刻）：与 WAP 真机页面同一套结构、配色与字号，
// 供装修后台的手机版画布做样式浏览，不发起任何业务请求。
import { computed } from 'vue'

const props = defineProps<{
  title?: string
  subtitle?: string
  hideWorks?: boolean
  /** 作品展示数量：跟随应用容器配置，画布修改后即时更新。 */
  worksLimit?: number
  worksColumns?: number
}>()

// 未配置时与容器默认值保持一致（12 个配音作品）。
const workCount = computed(() => {
  const value = Math.round(Number(props.worksLimit) || 0)
  return value > 0 ? Math.min(value, 24) : 12
})
const MOCK_WORKS = [
  { title: 'AI 配音作品', meta: '通用音色 · 12-01 10:24' },
  { title: 'AI 配音作品', meta: '磁性男声 · 11-30 20:16' },
  { title: 'AI 配音作品', meta: '活力女声 · 11-30 18:03' },
]
const works = computed(() =>
  Array.from({ length: workCount.value }, (_, index) => ({ index, ...MOCK_WORKS[index % MOCK_WORKS.length] })),
)
</script>

<template>
  <div class="m-app">
    <div class="m-page">
      <div class="m-head">
        <div class="m-title">{{ title || 'AI 语音' }}</div>
        <div class="m-sub">{{ subtitle || '语音合成与音频转写，一次搞定' }}</div>
      </div>

      <div class="m-switch">
        <div class="m-switch-item is-active"><span class="m-switch-text is-active">语音合成</span></div>
        <div class="m-switch-item"><span class="m-switch-text">语音转写</span></div>
      </div>

      <div class="m-card">
        <div class="m-row-between">
          <span class="m-label">合成文本</span>
          <span class="m-sample">插入示例</span>
        </div>
        <div class="m-textarea">
          <span class="m-placeholder">请输入要合成的文字，最多 2000 字</span>
        </div>
        <div class="m-counter">0/2000</div>

        <div class="m-label">模型</div>
        <div class="m-picker">暂无可用模型</div>

        <div class="m-label">音色</div>
        <div class="m-chips">
          <span class="m-chip is-active"><span class="m-chip-text is-active">通用音色</span></span>
        </div>

        <div class="m-label">格式</div>
        <div class="m-chips">
          <span class="m-chip"><span class="m-chip-text">MP3</span></span>
          <span class="m-chip"><span class="m-chip-text">WAV</span></span>
        </div>

        <div class="m-submit">开始合成</div>

        <div class="m-empty">
          <div class="m-empty-text">生成后可在这里试听与下载</div>
          <div class="m-empty-sub">演示环境会返回一段提示音。</div>
        </div>
      </div>

      <div v-if="!hideWorks" class="m-card">
        <div class="m-row-between">
          <span class="m-section-title">我的作品</span>
          <span class="m-more">更多</span>
        </div>
        <div v-for="item in works" :key="item.index" class="m-work-row">
          <div class="m-work-cover"><span class="m-work-glyph">♪</span></div>
          <div class="m-work-info">
            <span class="m-work-title">{{ item.title }}</span>
            <span class="m-work-meta">{{ item.meta }}</span>
          </div>
          <span class="m-work-arrow">›</span>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* 取值与 WAP 端 speech-view 一致：背景 #f6f8fc、卡片 16px 圆角、正文 12~14px。 */
.m-app {
  overflow: hidden;
  background: #f6f8fc;
}
.m-page {
  /* 页面内间距由应用容器下发（默认上 14、右 16、下 32、左 16），与 WAP 真机一致。 */
  padding: var(--app-pad-top, 14px) var(--app-pad-right, 16px) var(--app-pad-bottom, 32px) var(--app-pad-left, 16px);
  background: #f6f8fc;
  color: #1c2837;
  font-size: 13px;
}
.m-head {
  padding: 4px 2px 14px;
}
.m-title {
  font-size: 22px;
  font-weight: bold;
  color: #1c2837;
}
.m-sub {
  margin-top: 6px;
  font-size: 11px;
  color: #7a8796;
}
.m-switch {
  display: flex;
  padding: 4px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.m-switch-item {
  display: flex;
  flex: 1;
  align-items: center;
  justify-content: center;
  height: 36px;
  border-radius: 10px;
}
.m-switch-item.is-active {
  border: 1px solid #e7ebf2;
  background: #ffffff;
}
.m-switch-text {
  font-size: 12px;
  color: #7a8796;
}
.m-switch-text.is-active {
  font-weight: bold;
  color: #2f6bff;
}
.m-card {
  margin-top: 12px;
  padding: 16px;
  border: 1px solid #e7ebf2;
  border-radius: 16px;
  background: #ffffff;
}
.m-row-between {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.m-label {
  display: block;
  margin-top: 12px;
  margin-bottom: 7px;
  font-size: 12px;
  color: #7a8796;
}
.m-sample {
  font-size: 11px;
  color: #2f6bff;
}
.m-textarea {
  display: flex;
  min-height: 112px;
  padding: 10px 12px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.m-placeholder {
  font-size: 13px;
  line-height: 20px;
  color: #9aa7b6;
}
.m-counter {
  margin-top: 4px;
  font-size: 10px;
  color: #7a8796;
  text-align: right;
}
.m-picker {
  display: flex;
  align-items: center;
  height: 36px;
  padding: 0 12px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
  font-size: 12px;
  color: #9aa7b6;
}
.m-chips {
  display: flex;
  flex-wrap: wrap;
}
.m-chip {
  display: inline-flex;
  margin-right: 8px;
  margin-bottom: 8px;
  padding: 7px 13px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.m-chip.is-active {
  border-color: #2f6bff;
  background: #2f6bff;
}
.m-chip-text {
  font-size: 11px;
  color: #7a8796;
}
.m-chip-text.is-active {
  font-weight: bold;
  color: #ffffff;
}
.m-submit {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 44px;
  margin-top: 16px;
  border-radius: 10px;
  background: #2f6bff;
  font-size: 14px;
  font-weight: bold;
  color: #ffffff;
}
.m-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  margin-top: 14px;
  padding: 26px 0;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.m-empty-text {
  font-size: 11px;
  color: #7a8796;
}
.m-empty-sub {
  margin-top: 6px;
  font-size: 10px;
  color: #7a8796;
}
.m-section-title {
  font-size: 14px;
  font-weight: bold;
  color: #1c2837;
}
.m-more {
  font-size: 10px;
  color: #7a8796;
}
.m-work-row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 10px;
}
.m-work-cover {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  flex: none;
  border-radius: 9px;
  background: linear-gradient(135deg, #dbe7ff 0%, #8fb2ff 100%);
}
.m-work-glyph {
  font-size: 18px;
  color: #ffffff;
}
.m-work-info {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: column;
  gap: 3px;
}
.m-work-title {
  overflow: hidden;
  font-size: 12px;
  color: #1c2837;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.m-work-meta {
  font-size: 10px;
  color: #7a8796;
}
.m-work-arrow {
  font-size: 16px;
  color: #9aa7b6;
}
</style>
