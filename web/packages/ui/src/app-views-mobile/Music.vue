<script setup lang="ts">
// AI 音乐移动端界面（Web 复刻）：与 WAP 真机 music-view 同一套结构、配色与字号，
// 供装修后台的手机版画布做样式浏览，不发起任何业务请求。
import { computed } from 'vue'

const props = defineProps<{
  title?: string
  subtitle?: string
  hideWorks?: boolean
  /** 作品展示数量：跟随应用容器配置，画布修改后即时更新。 */
  worksLimit?: number
  /** 作品每行显示列数：音乐作品为列表布局，此处仅接收以保持组件接口一致。 */
  worksColumns?: number
}>()

// 未配置时与容器默认值保持一致（8 个作品）。
const workCount = computed(() => {
  const value = Math.round(Number(props.worksLimit) || 0)
  return value > 0 ? Math.min(value, 24) : 8
})
const MOCK_TRACKS = [
  { title: '夏日海边', meta: '流行 · 12-01 10:24' },
  { title: '夜色钢琴', meta: '钢琴 · 11-30 20:16' },
  { title: '城市脉搏', meta: '电子 · 11-30 18:03' },
  { title: '清晨微风', meta: '轻音乐 · 11-29 09:41' },
]
const works = computed(() =>
  Array.from({ length: workCount.value }, (_, index) => ({ index, ...MOCK_TRACKS[index % MOCK_TRACKS.length] })),
)
</script>

<template>
  <div class="page">
    <div class="head">
      <div class="head-main">
        <span class="title">{{ title || 'AI 音乐' }}</span>
        <span class="sub">{{ subtitle || '描述你想要的歌曲主题，默认按提示词生成歌曲，也可切换为纯音乐' }}</span>
      </div>
      <span class="refresh">刷新作品</span>
    </div>

    <div class="card">
      <div class="row-between">
        <span class="label">创作描述</span>
        <span class="sample-btn">插入示例</span>
      </div>
      <div class="textarea">
        <span class="input-placeholder">例如：写一首关于夏天海边的流行歌曲，轻快女声</span>
      </div>
      <span class="counter">0/300</span>

      <span class="label">模型</span>
      <div class="picker">暂无可用模型</div>

      <span class="label">风格</span>
      <div class="chips">
        <div class="chip chip-active"><span class="chip-text chip-text-active">流行歌曲</span></div>
        <div class="chip"><span class="chip-text">轻音乐</span></div>
        <div class="chip"><span class="chip-text">钢琴独奏</span></div>
        <div class="chip"><span class="chip-text">电子舞曲</span></div>
        <div class="chip"><span class="chip-text">国风民乐</span></div>
        <div class="chip"><span class="chip-text">氛围配乐</span></div>
        <div class="chip"><span class="chip-text">摇滚</span></div>
      </div>

      <span class="label">类型</span>
      <div class="chips">
        <div class="chip chip-active"><span class="chip-text chip-text-active">歌曲</span></div>
        <div class="chip"><span class="chip-text">纯音乐</span></div>
      </div>

      <span class="label">时长</span>
      <div class="chips">
        <div class="chip chip-active"><span class="chip-text chip-text-active">自动</span></div>
        <div class="chip"><span class="chip-text">10 秒</span></div>
        <div class="chip"><span class="chip-text">20 秒</span></div>
        <div class="chip"><span class="chip-text">30 秒</span></div>
      </div>

      <div class="submit"><span class="submit-text">开始生成</span></div>
    </div>

    <div class="card">
      <span class="section-title">生成结果</span>
      <div class="empty-result">
        <span class="empty-text">生成后可在这里试听与下载</span>
        <span class="empty-sub">演示环境会返回一段示例旋律。</span>
      </div>
    </div>

    <div v-if="!hideWorks" class="card">
      <div class="row-between">
        <span class="section-title">我的音乐</span>
        <span class="more-text">更多</span>
      </div>
      <div v-for="item in works" :key="item.index" class="work-row">
        <div class="mini-play"></div>
        <div class="work-info">
          <span class="work-title">{{ item.title }}</span>
          <span class="work-meta">{{ item.meta }}</span>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* 取值与 WAP 端 music-view 一致：背景 #f6f8fc、卡片 16px 圆角、正文 10~14px。 */
.page {
  display: flex;
  flex-direction: column;
  min-height: auto;
  /* 页面内间距由应用容器下发（默认上 14、右 16、下 32、左 16），与 WAP 真机一致。 */
  padding: var(--app-pad-top, 14px) var(--app-pad-right, 16px) var(--app-pad-bottom, 32px) var(--app-pad-left, 16px);
  background: #f6f8fc;
}
.head {
  display: flex;
  flex-direction: row;
  align-items: flex-end;
  justify-content: space-between;
  padding: 4px 2px 14px;
}
.head-main {
  display: flex;
  flex-direction: column;
}
.title {
  color: #1c2837;
  font-size: 22px;
  font-weight: bold;
}
.sub {
  margin-top: 6px;
  color: #7a8796;
  font-size: 11px;
  width: 250px;
}
.refresh {
  color: #2f6bff;
  font-size: 12px;
}
.card {
  display: flex;
  flex-direction: column;
  margin-bottom: 12px;
  padding: 16px;
  border: 1px solid #e7ebf2;
  border-radius: 16px;
  background: #ffffff;
}
.row-between {
  display: flex;
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
}
.label {
  display: block;
  margin-top: 12px;
  margin-bottom: 7px;
  color: #7a8796;
  font-size: 12px;
}
.sample-btn {
  color: #2f6bff;
  font-size: 11px;
}
.textarea {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 96px;
  padding: 10px 12px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.input-placeholder {
  color: #9aa7b6;
  font-size: 13px;
  line-height: 20px;
}
.counter {
  display: block;
  margin-top: 4px;
  align-self: flex-end;
  color: #7a8796;
  font-size: 10px;
}
.picker {
  display: flex;
  align-items: center;
  height: 36px;
  padding: 0 12px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
  color: #9aa7b6;
  font-size: 12px;
}
.chips {
  display: flex;
  flex-direction: row;
  flex-wrap: wrap;
}
.chip {
  display: flex;
  align-items: center;
  margin-right: 8px;
  margin-bottom: 8px;
  padding: 7px 13px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.chip-active {
  border-color: #2f6bff;
  background: #2f6bff;
}
.chip-text {
  color: #7a8796;
  font-size: 11px;
}
.chip-text-active {
  color: #ffffff;
  font-weight: bold;
}
.submit {
  display: flex;
  align-items: center;
  justify-content: center;
  margin-top: 16px;
  height: 44px;
  border-radius: 10px;
  background: #2f6bff;
}
.submit-text {
  color: #ffffff;
  font-size: 14px;
  font-weight: bold;
}
.section-title {
  color: #1c2837;
  font-size: 14px;
  font-weight: bold;
}
.more-text {
  color: #7a8796;
  font-size: 10px;
}
.empty-result {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  margin-top: 12px;
  padding: 26px 0;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.empty-text {
  color: #7a8796;
  font-size: 11px;
}
.empty-sub {
  margin-top: 6px;
  color: #7a8796;
  font-size: 10px;
}
.work-row {
  display: flex;
  flex-direction: row;
  align-items: center;
  margin-top: 10px;
  padding: 10px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.mini-play {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  background: linear-gradient(135deg, #d5e3ff 0%, #7ea6ff 100%);
}
.work-row:nth-child(4n + 3) .mini-play {
  background: linear-gradient(135deg, #e5ddfa 0%, #a98ce9 100%);
}
.work-row:nth-child(4n + 4) .mini-play {
  background: linear-gradient(135deg, #ffe3d4 0%, #ffa785 100%);
}
.work-info {
  display: flex;
  flex-direction: column;
  flex: 1;
  margin-left: 10px;
}
.work-title {
  color: #1c2837;
  font-size: 12px;
}
.work-meta {
  margin-top: 3px;
  color: #7a8796;
  font-size: 10px;
}
</style>
