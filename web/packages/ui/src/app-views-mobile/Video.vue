<script setup lang="ts">
// AI 视频移动端界面（Web 复刻）：与 WAP 真机 video-view 同一套结构、配色与字号，
// 供装修后台的手机版画布做样式浏览，不发起任何业务请求。
import { computed } from 'vue'

const props = defineProps<{
  title?: string
  subtitle?: string
  hideWorks?: boolean
  /** 作品展示数量：跟随应用容器配置，画布修改后即时更新。 */
  worksLimit?: number
  /** 作品每行显示列数：跟随应用容器配置。 */
  worksColumns?: number
}>()

// 未配置时与容器默认值保持一致（8 个作品、4 列）。
const worksColumnCount = computed(() => {
  const value = Math.round(Number(props.worksColumns) || 0)
  return value >= 2 && value <= 6 ? value : 4
})
const workCount = computed(() => {
  const value = Math.round(Number(props.worksLimit) || 0)
  return value > 0 ? Math.min(value, 24) : 8
})
const MOCK_TIMES = ['12-01 10:24', '12-01 09:52', '11-30 20:16', '11-30 18:03']
const works = computed(() =>
  Array.from({ length: workCount.value }, (_, index) => ({ index, time: MOCK_TIMES[index % MOCK_TIMES.length] })),
)
</script>

<template>
  <div class="page">
    <div class="head">
      <div class="head-main">
        <span class="title">{{ title || 'AI 视频' }}</span>
        <span class="sub">{{ subtitle || '描述画面即可生成短视频，结果自动入库' }}</span>
      </div>
      <span class="refresh">刷新作品</span>
    </div>

    <div class="card">
      <span class="label">画面描述</span>
      <div class="textarea">
        <span class="input-placeholder">例如：清晨海边的延时摄影，海浪拍打礁石，金色阳光，镜头缓慢推进</span>
      </div>
      <span class="counter">0/500</span>

      <span class="label">模型</span>
      <div class="picker">暂无可用模型</div>

      <span class="label">画面比例</span>
      <div class="chips">
        <div class="chip chip-active"><span class="chip-text chip-text-active">横屏 16:9</span></div>
        <div class="chip"><span class="chip-text">竖屏 9:16</span></div>
        <div class="chip"><span class="chip-text">方形 1:1</span></div>
      </div>

      <span class="label">时长</span>
      <div class="chips">
        <div class="chip"><span class="chip-text">自动</span></div>
        <div class="chip"><span class="chip-text">3 秒</span></div>
        <div class="chip chip-active"><span class="chip-text chip-text-active">5 秒</span></div>
        <div class="chip"><span class="chip-text">10 秒</span></div>
      </div>

      <div class="submit"><span class="submit-text">开始生成</span></div>
    </div>

    <div class="card">
      <span class="section-title">本次结果</span>
      <div class="placeholder">
        <span class="placeholder-text">生成结果会显示在这里</span>
      </div>
    </div>

    <div v-if="!hideWorks" class="card">
      <div class="section-head">
        <span class="section-title">我的视频</span>
        <span class="more-text">更多</span>
      </div>
      <div class="grid" :style="{ gridTemplateColumns: `repeat(${worksColumnCount}, minmax(0, 1fr))` }">
        <div v-for="item in works" :key="item.index" class="cell">
          <div class="cell-img"></div>
          <span class="cell-time">{{ item.time }}</span>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* 取值与 WAP 端 video-view 一致：背景 #f6f8fc、卡片 16px 圆角、正文 10~14px。 */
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
.label {
  display: block;
  margin-top: 12px;
  margin-bottom: 7px;
  color: #7a8796;
  font-size: 12px;
}
.textarea {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 104px;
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
  padding: 7px 12px;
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
.section-head {
  display: flex;
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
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
.placeholder {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  margin-top: 10px;
  height: 180px;
  border: 1px solid #e7ebf2;
  border-radius: 10px;
  background: #f7f9fc;
}
.placeholder-text {
  color: #7a8796;
  font-size: 12px;
}
.grid {
  display: grid;
  gap: 6px;
  margin-top: 10px;
}
.cell {
  display: flex;
  flex-direction: column;
}
.cell-img {
  height: 120px;
  border-radius: 10px;
  background: linear-gradient(135deg, #d5e3ff 0%, #7ea6ff 100%);
}
.cell:nth-child(4n + 2) .cell-img {
  background: linear-gradient(135deg, #e5ddfa 0%, #a98ce9 100%);
}
.cell:nth-child(4n + 3) .cell-img {
  background: linear-gradient(135deg, #ffe3d4 0%, #ffa785 100%);
}
.cell:nth-child(4n) .cell-img {
  background: linear-gradient(135deg, #d6f2e2 0%, #7fd2a6 100%);
}
.cell-time {
  margin-top: 4px;
  color: #7a8796;
  font-size: 10px;
}
</style>
