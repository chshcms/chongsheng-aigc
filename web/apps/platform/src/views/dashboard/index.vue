<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { appApi, billingApi, type BillingTrendPoint } from '@cs/api-sdk'
import { brandName } from '@cs/shared'
import { TopCard } from '@cs/ui'

const loading = ref(false)
const total = ref(0)
const appEnabled = ref(0)
const monthRequests = ref(0)
const monthRevenue = ref(0)

const FRAMEWORK_VERSION = '0.1.0'
const RANGE_OPTIONS = [
  { label: '最近 7 天', value: 7 },
  { label: '最近 15 天', value: 15 },
  { label: '最近 30 天', value: 30 },
]
const rangeDays = ref(15)

const today = computed(() =>
  new Intl.DateTimeFormat('zh-CN', {
    year: 'numeric',
    month: 'long',
    day: 'numeric',
    weekday: 'long',
  }).format(new Date()),
)

const trend = ref<BillingTrendPoint[]>([])
const trendTotals = computed(() => ({
  requests: trend.value.reduce((sum, item) => sum + item.requests, 0),
  revenue: trend.value.reduce((sum, item) => sum + item.retailAmount, 0),
}))
const CHART_MIN_H = 230
const PAD = { top: 20, right: 52, bottom: 30, left: 46 }

// 折线转平滑曲线：控制点取相邻两点的水平中点，转折柔和且不会过冲。
function smoothLinePath(points: Array<{ x: number; y: number }>): string {
  if (!points.length) return ''
  let path = `M ${points[0].x} ${points[0].y}`
  for (let i = 1; i < points.length; i += 1) {
    const from = points[i - 1]
    const to = points[i]
    const dx = (to.x - from.x) / 2
    path += ` C ${from.x + dx} ${from.y}, ${to.x - dx} ${to.y}, ${to.x} ${to.y}`
  }
  return path
}

// 面积填充路径：沿折线走完后闭合到基线。
function smoothAreaPath(points: Array<{ x: number; y: number }>, baseline: number): string {
  if (!points.length) return ''
  const first = points[0]
  const last = points[points.length - 1]
  return `${smoothLinePath(points)} L ${last.x} ${baseline} L ${first.x} ${baseline} Z`
}

// 让 SVG 的 viewBox 尺寸等于实际渲染尺寸，避免字号随容器放缩。
const chartBody = ref<HTMLElement | null>(null)
const chartWidth = ref(760)
const chartHeight = ref(CHART_MIN_H)
let chartObserver: ResizeObserver | null = null

const chart = computed(() => {
  const points = trend.value
  if (!points.length) return null
  const innerW = chartWidth.value - PAD.left - PAD.right
  const innerH = chartHeight.value - PAD.top - PAD.bottom
  const maxRequests = Math.max(1, ...points.map((point) => point.requests))
  const maxRevenue = Math.max(1, ...points.map((point) => point.retailAmount))
  const stepX = innerW / points.length
  const labelStep = Math.max(1, Math.ceil(36 / stepX))
  const baseline = PAD.top + innerH
  const coords = points.map((point, index) => ({
    ...point,
    x: PAD.left + stepX * (index + 0.5),
    // 收入对应右轴，调用次数对应左轴，两条折线各自按自己的最大值缩放。
    y: baseline - (point.retailAmount / maxRevenue) * innerH,
    requestsY: baseline - (point.requests / maxRequests) * innerH,
    label: point.date.slice(5),
    showLabel: index % labelStep === 0 || index === points.length - 1,
  }))
  const line = smoothLinePath(coords.map((point) => ({ x: point.x, y: point.y })))
  const requestsLine = smoothLinePath(coords.map((point) => ({ x: point.x, y: point.requestsY })))
  const revenueArea = smoothAreaPath(
    coords.map((point) => ({ x: point.x, y: point.y })),
    baseline,
  )
  const requestsArea = smoothAreaPath(
    coords.map((point) => ({ x: point.x, y: point.requestsY })),
    baseline,
  )
  const grid = [0, 0.25, 0.5, 0.75, 1].map((ratio) => ({
    y: PAD.top + innerH * ratio,
    requests: Math.round(maxRequests * (1 - ratio)),
    revenue: (maxRevenue * (1 - ratio)).toFixed(1),
  }))
  return {
    coords,
    line,
    requestsLine,
    revenueArea,
    requestsArea,
    grid,
    baseline,
    stepX,
    innerH,
  }
})

const activeIndex = ref<number | null>(null)
const activePoint = computed(() => {
  if (activeIndex.value === null) return null
  return chart.value?.coords[activeIndex.value] ?? null
})
const tipStyle = computed(() => {
  const point = activePoint.value
  if (!point) return {}
  const left = Math.min(90, Math.max(10, (point.x / chartWidth.value) * 100))
  return { left: `${left}%` }
})

interface UpdateItem {
  title: string
  time: string
}

const updates: UpdateItem[] = [
  { title: 'v0.1.0 正式发布：多租户 AI 应用框架上线', time: '2026-11-18 10:00:00' },
  { title: '应用市场支持平台采购与站点分发', time: '2026-11-12 14:30:00' },
  { title: '计费中心支持平台 / 站点双账本与毛利统计', time: '2026-11-05 09:20:00' },
  { title: '新增应用授权门槛：未采购应用对站点不可见', time: '2026-10-28 16:40:00' },
]

async function load() {
  loading.value = true
  const [overview, trendRes, appStats] = await Promise.allSettled([
    billingApi.overview(),
    billingApi.platformTrend(rangeDays.value),
    appApi.stats(),
  ])
  if (overview.status === 'fulfilled') {
    total.value = overview.value.tenantCount
    monthRequests.value = overview.value.month.requests
    monthRevenue.value = overview.value.month.retailAmount
  } else {
    ElMessage.error(overview.reason instanceof Error ? overview.reason.message : '经营数据加载失败')
  }
  if (trendRes.status === 'fulfilled') {
    trend.value = trendRes.value
  }
  if (appStats.status === 'fulfilled') {
    appEnabled.value = appStats.value.reduce((sum, item) => sum + item.enabled, 0)
  }
  loading.value = false
}

onMounted(() => {
  if (chartBody.value) {
    chartObserver = new ResizeObserver((entries) => {
      const rect = entries[0]?.contentRect
      if (!rect) return
      if (rect.width > 0) chartWidth.value = Math.max(480, Math.round(rect.width))
      if (rect.height > 0) chartHeight.value = Math.max(CHART_MIN_H, Math.round(rect.height))
    })
    chartObserver.observe(chartBody.value)
  }
  load()
})

onBeforeUnmount(() => chartObserver?.disconnect())
</script>

<template>
  <div class="page-container">
    <div class="page-head">
      <div>
        <h2 class="page-title">平台总览</h2>
        <p class="page-subtitle">{{ today }} · 掌握所有租户的运行状态与接入进度</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="load">刷新数据</el-button>
    </div>

    <div class="stat-grid">
      <TopCard
        title="租户站点"
        :value="total"
        unit="家"
        hint="平台已开通的全部租户站点"
        icon="OfficeBuilding"
        tone="brand"
        :loading="loading"
      />
      <TopCard
        title="运行中应用"
        :value="appEnabled"
        unit="个"
        hint="所有租户已启用的应用实例"
        icon="Grid"
        tone="green"
        :loading="loading"
      />
      <TopCard
        title="本月 AI 调用"
        :value="monthRequests"
        unit="次"
        hint="全平台租户合计"
        icon="Cpu"
        tone="violet"
        :loading="loading"
      />
      <TopCard
        title="本月收入"
        :value="monthRevenue.toFixed(2)"
        unit="元"
        hint="按零售价计费口径"
        icon="Coin"
        tone="amber"
        :loading="loading"
      />
    </div>

    <div class="main-grid">
      <section class="cs-card panel">
        <header class="panel-head">
          <div>
            <h3>AI 调用与收入趋势</h3>
            <p>
              近 {{ rangeDays }} 天调用 {{ trendTotals.requests.toLocaleString() }} 次 · 收入
              ¥{{ trendTotals.revenue.toFixed(2) }}
            </p>
          </div>
          <div class="panel-tools">
            <el-radio-group v-model="rangeDays" size="small" @change="load">
              <el-radio-button
                v-for="option in RANGE_OPTIONS"
                :key="option.value"
                :value="option.value"
              >
                {{ option.label }}
              </el-radio-button>
            </el-radio-group>
            <div class="legend">
              <span><i class="dot requests" />调用次数</span>
              <span><i class="dot line" />收入（元）</span>
            </div>
          </div>
        </header>
        <div v-loading="loading" class="chart-wrap">
          <div ref="chartBody" class="chart-body" @mouseleave="activeIndex = null">
            <svg
              v-if="chart"
              class="trend-chart"
              :viewBox="`0 0 ${chartWidth} ${chartHeight}`"
              role="img"
              aria-label="AI 调用与收入趋势"
            >
              <defs>
                <linearGradient id="trend-requests-fill" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stop-color="#5b7cfa" stop-opacity="0.2" />
                  <stop offset="100%" stop-color="#5b7cfa" stop-opacity="0" />
                </linearGradient>
                <linearGradient id="trend-revenue-fill" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stop-color="#f59e0b" stop-opacity="0.16" />
                  <stop offset="100%" stop-color="#f59e0b" stop-opacity="0" />
                </linearGradient>
              </defs>
              <g v-for="(item, index) in chart.grid" :key="index">
                <line
                  class="grid-line"
                  :x1="PAD.left"
                  :x2="chartWidth - PAD.right"
                  :y1="item.y"
                  :y2="item.y"
                />
                <text class="axis-label" x="8" :y="item.y + 3">{{ item.requests }}</text>
                <text class="axis-label right" :x="chartWidth - PAD.right + 8" :y="item.y + 3">
                  {{ item.revenue }}
                </text>
              </g>
              <g v-for="point in chart.coords" :key="`label-${point.date}`">
                <text
                  v-if="point.showLabel"
                  class="axis-label"
                  :x="point.x"
                  :y="chartHeight - 8"
                  text-anchor="middle"
                >
                  {{ point.label }}
                </text>
              </g>
              <!-- 调用次数折线 + 面积（左轴） -->
              <path class="trend-area" :d="chart.requestsArea" fill="url(#trend-requests-fill)" />
              <path class="trend-line is-requests" :d="chart.requestsLine" />
              <!-- 收入折线 + 面积（右轴） -->
              <path class="trend-area" :d="chart.revenueArea" fill="url(#trend-revenue-fill)" />
              <path class="trend-line" :d="chart.line" />
              <g v-for="(point, index) in chart.coords" :key="`hover-${point.date}`">
                <rect
                  class="hover-col"
                  :x="point.x - chart.stepX / 2"
                  :y="PAD.top"
                  :width="chart.stepX"
                  :height="chart.innerH"
                  @mouseenter="activeIndex = index"
                />
              </g>
              <template v-if="activePoint">
                <line
                  class="hover-line"
                  :x1="activePoint.x"
                  :x2="activePoint.x"
                  :y1="PAD.top"
                  :y2="chart.baseline"
                />
                <circle class="hover-dot" :cx="activePoint.x" :cy="activePoint.y" r="4.5" />
                <circle
                  class="hover-dot is-requests"
                  :cx="activePoint.x"
                  :cy="activePoint.requestsY"
                  r="4.5"
                />
              </template>
            </svg>
            <div v-if="activePoint" class="chart-tip" :style="tipStyle">
              <span class="tip-date">{{ activePoint.date }}</span>
              <span>调用 {{ activePoint.requests.toLocaleString() }} 次</span>
              <span>收入 ¥{{ activePoint.retailAmount.toFixed(2) }}</span>
            </div>
            <el-empty v-if="!chart" description="暂无调用数据" :image-size="80" />
          </div>
        </div>
      </section>

      <section class="cs-card panel">
        <header class="panel-head">
          <div>
            <h3>产品信息</h3>
          </div>
          <el-tag size="small" effect="plain" type="success">官方发布</el-tag>
        </header>

        <div class="product-card">
          <div class="product-row">
            <span>产品名称</span>
            <b>{{ brandName }} 多租户应用框架</b>
          </div>
          <div class="product-row">
            <span>当前版本</span>
            <b>v{{ FRAMEWORK_VERSION }}</b>
          </div>
          <div class="product-row">
            <span>开发团队</span>
            <b>桂林崇胜网络科技有限公司</b>
          </div>
          <div class="product-row">
            <span>官网地址</span>
            <a href="https://www.chshsaas.com" target="_blank" rel="noreferrer">
              https://www.chshsaas.com
            </a>
          </div>
          <div class="product-row">
            <span>开发文档</span>
            <a href="https://www.chshsaas.com/docs" target="_blank" rel="noreferrer">
              https://www.chshsaas.com/docs
            </a>
          </div>
          <div class="product-row">
            <span>商业授权</span>
            <b class="license-badge">已授权</b>
          </div>
        </div>

        <div class="updates-head">
          <strong>产品动态</strong>
          <span>官方更新记录</span>
        </div>
        <ul class="update-list">
          <li v-for="item in updates" :key="item.title">
            <p>{{ item.title }}</p>
            <time>{{ item.time }}</time>
          </li>
        </ul>
      </section>
    </div>
  </div>
</template>

<style scoped>
.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.stat-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  margin-top: 22px;
}

.main-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  margin-top: 16px;
}

.main-grid > .panel:first-child {
  display: flex;
  flex-direction: column;
  grid-column: span 3;
}

.main-grid > .panel:last-child {
  display: flex;
  flex-direction: column;
}

.panel {
  padding: 20px 22px;
}

.panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
}

.panel-head h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 650;
}

.panel-head p {
  margin: 5px 0 0;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.legend {
  display: flex;
  align-items: center;
  gap: 14px;
  font-size: 12px;
  color: #8290a3;
  white-space: nowrap;
}

.legend span {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.legend .dot {
  width: 8px;
  height: 8px;
  border-radius: 2px;
}

.legend .dot.requests {
  background: #5b7cfa;
  border-radius: 50%;
}

.legend .dot.line {
  background: #f59e0b;
  border-radius: 50%;
}

.panel-tools {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 10px;
}

.chart-wrap {
  flex: 1;
  min-height: 250px;
}

.chart-body {
  position: relative;
  height: 100%;
}

.hover-col {
  fill: transparent;
  cursor: default;
}

.hover-line {
  stroke: #c5d2e8;
  stroke-width: 1;
  stroke-dasharray: 3 4;
  pointer-events: none;
}

.hover-dot {
  fill: #fff;
  stroke: #f59e0b;
  stroke-width: 2.5;
  pointer-events: none;
}

.hover-dot.is-requests {
  stroke: #5b7cfa;
}

.chart-tip {
  position: absolute;
  top: 2px;
  z-index: 2;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px 12px;
  border-radius: 10px;
  background: rgba(31, 42, 68, 0.94);
  color: #fff;
  font-size: 12px;
  line-height: 1.6;
  white-space: nowrap;
  pointer-events: none;
  transform: translateX(-50%);
  box-shadow: 0 6px 18px rgba(31, 42, 68, 0.22);
}

.chart-tip .tip-date {
  color: rgba(255, 255, 255, 0.72);
}

.trend-chart {
  display: block;
  width: 100%;
  height: 100%;
}

.grid-line {
  stroke: #eef1f7;
  stroke-width: 1;
}

.axis-label {
  font-size: 11px;
  fill: #9aa7b8;
}

.axis-label.right {
  fill: #c79a3c;
}

.trend-area {
  stroke: none;
  pointer-events: none;
}

.trend-line {
  fill: none;
  stroke: #f59e0b;
  stroke-width: 2.2;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.trend-line.is-requests {
  stroke: #5b7cfa;
}

.product-card {
  font-size: 13px;
}

.product-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 9px 0;
  border-bottom: 1px dashed #eef1f6;
}

.product-row:last-child {
  border-bottom: none;
  padding-bottom: 0;
}

.product-row:first-child {
  padding-top: 0;
}

.product-row span {
  color: #8c99a9;
  white-space: nowrap;
}

.product-row b {
  font-weight: 600;
  color: #36507a;
  text-align: right;
}

.product-row a {
  color: var(--cs-brand);
  text-decoration: none;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.product-row a:hover {
  text-decoration: underline;
}

.license-badge {
  padding: 2px 10px;
  border-radius: 999px;
  background: #eff8f4;
  border: 1px solid #d5ecdf;
  color: #12a37a;
  font-size: 12px;
}

.updates-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  margin: 18px 0 10px;
}

.updates-head strong {
  font-size: 13.5px;
  color: #22304a;
}

.updates-head span {
  font-size: 12px;
  color: var(--cs-muted);
}

.update-list {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 8px;
  min-height: 0;
  margin: 0;
  padding: 0;
  overflow-y: auto;
  list-style: none;
}

.update-list li {
  padding: 9px 12px;
  border-radius: 10px;
  background: #f6f8fc;
}

.update-list p {
  margin: 0;
  font-size: 13px;
  color: #36507a;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.update-list time {
  display: block;
  margin-top: 3px;
  font-size: 11.5px;
  color: #9aa7b8;
}

@media (max-width: 1280px) {
  .stat-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .main-grid {
    grid-template-columns: 1fr;
  }

  .main-grid > .panel:first-child {
    grid-column: auto;
  }
}

@media (max-width: 720px) {
  .stat-grid {
    grid-template-columns: 1fr;
  }

  /* 小屏：趋势图标题与筛选/图例改为上下排列，避免错位 */
  .panel-head {
    flex-direction: column;
    align-items: stretch;
    gap: 10px;
  }

  .panel-tools {
    align-items: flex-start;
    gap: 8px;
  }

  .panel-tools .el-radio-group {
    max-width: 100%;
    overflow-x: auto;
  }

  .legend {
    flex-wrap: wrap;
    gap: 10px;
  }
}
</style>
