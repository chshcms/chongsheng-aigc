<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, useId } from 'vue'

interface TrendPoint {
  date: string
  a: number
  b: number
}

const props = withDefaults(
  defineProps<{
    points: TrendPoint[]
    aLabel?: string
    bLabel?: string
    aColor?: string
    bColor?: string
    aFormat?: (value: number) => string
    bFormat?: (value: number) => string
  }>(),
  {
    aLabel: '',
    bLabel: '',
    aColor: '#2f6bff',
    bColor: '#e39b18',
    aFormat: (value: number) => String(Math.round(value)),
    bFormat: (value: number) => value.toFixed(2),
  },
)

const gradientId = `trend-grad-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`

// 小屏使用更窄的画布，避免 720 宽视图被压缩后字号过小。
const compact = ref(false)
const media = typeof window !== 'undefined' ? window.matchMedia('(max-width: 640px)') : null

function syncCompact(event: MediaQueryList | MediaQueryListEvent) {
  compact.value = event.matches
}

onMounted(() => {
  if (!media) return
  compact.value = media.matches
  media.addEventListener('change', syncCompact)
})

onUnmounted(() => {
  media?.removeEventListener('change', syncCompact)
})

const box = computed(() =>
  compact.value
    ? { w: 420, h: 250, left: 34, right: 44, top: 16, bottom: 30 }
    : { w: 720, h: 260, left: 46, right: 54, top: 18, bottom: 30 },
)

function niceMax(value: number) {
  if (value <= 0) return 1
  const exp = Math.floor(Math.log10(value))
  const base = 10 ** exp
  const n = value / base
  const nice = n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10
  return nice * base
}

const chart = computed(() => {
  const points = props.points
  const CHART = box.value
  const innerW = CHART.w - CHART.left - CHART.right
  const innerH = CHART.h - CHART.top - CHART.bottom
  const aMax = niceMax(Math.max(0.01, ...points.map((item) => item.a)))
  const bMax = niceMax(Math.max(0.01, ...points.map((item) => item.b)))
  const stepX = points.length > 1 ? innerW / (points.length - 1) : 0
  const x = (index: number) => CHART.left + stepX * index
  const yA = (value: number) => CHART.top + innerH - (value / aMax) * innerH
  const yB = (value: number) => CHART.top + innerH - (value / bMax) * innerH
  // 折线转平滑曲线：控制点取相邻两点的水平中点，转折柔和且不会过冲。
  const linePath = (values: number[], y: (value: number) => number) => {
    if (!values.length) return ''
    let d = `M${x(0).toFixed(1)} ${y(values[0]).toFixed(1)}`
    for (let index = 1; index < values.length; index += 1) {
      const fromX = x(index - 1)
      const toX = x(index)
      const fromY = y(values[index - 1])
      const toY = y(values[index])
      const dx = (toX - fromX) / 2
      d += ` C${(fromX + dx).toFixed(1)} ${fromY.toFixed(1)}, ${(toX - dx).toFixed(1)} ${toY.toFixed(1)}, ${toX.toFixed(1)} ${toY.toFixed(1)}`
    }
    return d
  }

  const aPath = linePath(points.map((item) => item.a), yA)
  const bPath = linePath(points.map((item) => item.b), yB)
  const bArea = points.length
    ? `${bPath} L${x(points.length - 1).toFixed(1)} ${CHART.top + innerH} L${x(0).toFixed(1)} ${CHART.top + innerH} Z`
    : ''
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((ratio) => ({
    y: CHART.top + innerH - ratio * innerH,
    a: props.aFormat(ratio * aMax),
    b: props.bFormat(ratio * bMax),
  }))
  const labelStep = Math.max(1, Math.ceil(points.length / (compact.value ? 5 : 7)))
  const xLabels = points.map((item, index) => ({
    x: x(index),
    label: item.date.slice(5),
    show: index % labelStep === 0 || index === points.length - 1,
  }))
  const aPoints = points.map((item, index) => ({ x: x(index), y: yA(item.a), data: item }))
  const bPoints = points.map((item, index) => ({ x: x(index), y: yB(item.b), data: item }))
  return { innerW, innerH, aPath, bPath, bArea, ticks, xLabels, aPoints, bPoints }
})

const hoverIndex = ref<number | null>(null)

function onMove(event: MouseEvent) {
  if (!props.points.length) return
  const rect = (event.currentTarget as SVGGraphicsElement).getBoundingClientRect()
  if (!rect.width) return
  const ratio = (event.clientX - rect.left) / rect.width
  const index = Math.round(ratio * (props.points.length - 1))
  hoverIndex.value = Math.min(props.points.length - 1, Math.max(0, index))
}

function onLeave() {
  hoverIndex.value = null
}

const hover = computed(() => {
  if (hoverIndex.value === null) return null
  const a = chart.value.aPoints[hoverIndex.value]
  const b = chart.value.bPoints[hoverIndex.value]
  if (!a || !b) return null
  return {
    x: a.x,
    top: Math.min(a.y, b.y),
    data: a.data,
    a,
    b,
    left: Math.min(Math.max((a.x / box.value.w) * 100, 12), 88),
  }
})
</script>

<template>
  <div class="trend-chart-wrap">
    <svg class="trend-chart" :class="{ compact }" :viewBox="`0 0 ${box.w} ${box.h}`" role="img">
      <defs>
        <linearGradient :id="gradientId" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" :stop-color="bColor" stop-opacity="0.26" />
          <stop offset="100%" :stop-color="bColor" stop-opacity="0" />
        </linearGradient>
      </defs>

      <g class="grid">
        <template v-for="tick in chart.ticks" :key="tick.y">
          <line :x1="box.left" :x2="box.w - box.right" :y1="tick.y" :y2="tick.y" />
          <text :x="box.left - 10" :y="tick.y + 4" text-anchor="end">{{ tick.a }}</text>
          <text :x="box.w - box.right + 10" :y="tick.y + 4">{{ tick.b }}</text>
        </template>
      </g>

      <path v-if="chart.bArea" :d="chart.bArea" :fill="`url(#${gradientId})`" />
      <path v-if="chart.aPath" :d="chart.aPath" class="line" :stroke="aColor" />
      <path v-if="chart.bPath" :d="chart.bPath" class="line" :stroke="bColor" />

      <line
        v-if="hover"
        class="hover-line"
        :x1="hover.x"
        :x2="hover.x"
        :y1="box.top"
        :y2="box.top + chart.innerH"
      />
      <circle
        v-for="(point, index) in chart.aPoints"
        :key="`a-${index}`"
        :cx="point.x"
        :cy="point.y"
        r="3"
        class="dot"
        :fill="aColor"
      />
      <circle
        v-for="(point, index) in chart.bPoints"
        :key="`b-${index}`"
        :cx="point.x"
        :cy="point.y"
        r="3"
        class="dot"
        :fill="bColor"
      />
      <template v-if="hover">
        <circle :cx="hover.a.x" :cy="hover.a.y" r="5" class="dot dot--hover" :fill="aColor" />
        <circle :cx="hover.b.x" :cy="hover.b.y" r="5" class="dot dot--hover" :fill="bColor" />
      </template>

      <g class="axis-x">
        <text
          v-for="(label, index) in chart.xLabels"
          v-show="label.show"
          :key="`x-${index}`"
          :x="label.x"
          :y="box.h - 8"
          text-anchor="middle"
        >
          {{ label.label }}
        </text>
      </g>

      <rect
        v-if="points.length"
        :x="box.left"
        :y="box.top"
        :width="chart.innerW"
        :height="chart.innerH"
        fill="transparent"
        @mousemove="onMove"
        @mouseleave="onLeave"
      />
    </svg>

    <div
      v-if="hover"
      class="chart-tip"
      :style="{ left: `${hover.left}%`, top: `${(hover.top / box.h) * 100}%` }"
    >
      <strong>{{ hover.data.date }}</strong>
      <span class="chart-tip__row">
        <i :style="{ background: aColor }" />{{ aLabel }} {{ aFormat(hover.data.a) }}
      </span>
      <span class="chart-tip__row">
        <i :style="{ background: bColor }" />{{ bLabel }} {{ bFormat(hover.data.b) }}
      </span>
    </div>

    <p v-if="!points.length" class="chart-empty">暂无数据</p>
  </div>
</template>

<style scoped>
.trend-chart-wrap {
  position: relative;
  min-height: 240px;
}

.trend-chart {
  display: block;
  width: 100%;
  height: auto;
}

.trend-chart .grid line {
  stroke: #eef1f7;
  stroke-width: 1;
}

.trend-chart .grid text,
.trend-chart .axis-x text {
  fill: #9aa5b4;
  font-size: 10.5px;
}

.trend-chart.compact .grid text,
.trend-chart.compact .axis-x text {
  font-size: 12.5px;
}

.trend-chart .line {
  fill: none;
  stroke-width: 2;
  stroke-linejoin: round;
  stroke-linecap: round;
}

.trend-chart .dot {
  stroke: #fff;
  stroke-width: 1.5;
  pointer-events: none;
}

.trend-chart .dot--hover {
  stroke-width: 2;
}

.trend-chart .hover-line {
  stroke: #c9d3e3;
  stroke-width: 1;
  stroke-dasharray: 4 3;
}

.chart-tip {
  position: absolute;
  z-index: 2;
  min-width: 132px;
  padding: 9px 11px;
  border-radius: 9px;
  background: rgb(24 33 50 / 92%);
  color: #fff;
  font-size: 11.5px;
  line-height: 1.7;
  pointer-events: none;
  transform: translate(-50%, calc(-100% - 12px));
  box-shadow: 0 8px 20px rgb(16 24 40 / 22%);
}

.chart-tip strong {
  display: block;
  font-size: 11.5px;
  font-weight: 600;
  opacity: 0.78;
  margin-bottom: 3px;
}

.chart-tip__row {
  display: flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
}

.chart-tip__row i {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
}

.chart-empty {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  margin: 0;
  font-size: 12.5px;
  color: #97a1ad;
  pointer-events: none;
}
</style>
