<script setup lang="ts">
import { computed } from 'vue'
import type { CSSProperties } from 'vue'
import type { AIAsset, DecoBlock } from '@cs/api-sdk'
import { AppUIRenderer, builtinAppViewByKey, mobileAppViewByKey } from '@cs/ui'
import { getTenantCode } from '@cs/shared'
import {
  appBlockSpacing,
  appDisplayName,
  appMaterialDefinition,
  builtinAppCodeOf,
  materialLabel,
  normalizeAppUI,
  propString,
} from '@cs/page-schema'

// 应用区域预览：直接渲染用户端同一份应用组件，只做样式浏览（禁用交互），
// 因此画布与用户端的结构、配色、间距完全一致，也不依赖 iframe 或登录态。
const props = defineProps<{
  block: DecoBlock
  editing?: boolean
  terminal?: 'pc' | 'wap'
  /** 应用容器的默认应用编码：区块未显式配置时使用当前装修页面的应用。 */
  appCode?: string
  /** 应用清单声明的默认界面（插件应用），作为装修覆盖缺失时的回退。 */
  appUiFallback?: unknown
}>()

const isAppView = computed(() => props.block.type === 'appView')
const def = computed(() => appMaterialDefinition(props.block.type))
const label = computed(() => def.value?.label || materialLabel(props.block.type))
const view = computed(() => def.value?.view || '')
const appCode = computed(() => propString(props.block, 'code').trim() || (props.appCode || '').trim())

// 应用容器预览：应用名称与输入区都来自应用物料定义（内置应用通过编码识别）。
// 新增应用只要配置了物料即可预览，无需先在前台安装运行。
const builtinCode = computed(() => builtinAppCodeOf(appCode.value))
const appName = computed(() => appDisplayName(appCode.value))
const appInitial = computed(() => appName.value.slice(0, 1))

const PLACEHOLDERS: Record<string, string> = {
  chat: '发消息，Enter 发送',
  image: '描述你想要的画面…',
  video: '描述视频内容…',
  music: '描述想要的音乐…',
  speech: '输入要合成的文字…',
  digital: '选择数字人形象…',
}
const ACTIONS: Record<string, string> = {
  chat: '发送',
  image: '生成图片',
  video: '生成视频',
  music: '生成音乐',
  speech: '开始合成',
  digital: '生成',
}
const OPTIONS: Record<string, string[]> = {
  image: ['模型', '风格', '比例 1:1'],
  video: ['模型', '时长', '比例 16:9'],
  music: ['模型', '风格', '时长'],
  speech: ['语言', '音色', '格式 MP3'],
  digital: ['形象', '背景'],
  chat: ['模型'],
}

const placeholder = computed(() => PLACEHOLDERS[builtinCode.value] || '输入内容…')
const actionText = computed(() => ACTIONS[builtinCode.value] || '提交')
const options = computed(() => OPTIONS[builtinCode.value] || [])
const terminalLabel = computed(() => (props.terminal === 'wap' ? '移动端界面' : 'PC 端界面'))

// 前台站点地址：与页面列表「访问」使用同一套优先级（环境变量 > 当前域名）。
const siteBase = (() => {
  const configured = (import.meta.env.VITE_SITE_BASE_URL || '').trim()
  return (configured || window.location.origin).replace(/\/+$/, '')
})()
const wapBase = ((import.meta.env.VITE_WAP_BASE_URL as string) || '').trim().replace(/\/+$/, '')

// 辅助入口：应用已在站点可用时，可在新窗口核对真实界面；应用未安装也不影响画布预览。
const realUrl = computed(() => {
  if (!appCode.value) return ''
  const tenant = getTenantCode()
  if (props.terminal === 'wap' && wapBase) {
    const params = new URLSearchParams({ code: appCode.value })
    if (tenant) params.set('site', tenant)
    return `${wapBase}/#/pages/apps/detail?${params.toString()}`
  }
  const params = tenant ? `?site=${encodeURIComponent(tenant)}` : ''
  return `${siteBase}/app/${encodeURIComponent(appCode.value)}${params}`
})

// UI JSON：装修覆盖 > 应用清单默认；都没有时退回历史结构预览。
const appUI = computed(() => {
  if (!isAppView.value) return null
  return normalizeAppUI(props.block.props?.ui) || normalizeAppUI(props.appUiFallback)
})

// 应用区域使用与用户端完全相同的内置应用组件（共享包内同一份代码）。
const appViewComponent = computed(() => (appCode.value ? builtinAppViewByKey(appCode.value) : null))

// 交互区当前端的真实应用组件。
const liveViewComponent = computed(() =>
  props.terminal === 'wap' ? mobileViewComponent.value : appViewComponent.value,
)

// 容器内容顺序分段：交互区挂真实应用组件，作品物料只作为配置不单独渲染。
const uiSegments = computed<Array<{ live: boolean; blocks: DecoBlock[] }>>(() => {
  const list = (appUI.value?.blocks || []).filter(
    (item) => item.props?.show !== false && appMaterialDefinition(item.type)?.view !== 'works',
  )
  const segments: Array<{ live: boolean; blocks: DecoBlock[] }> = []
  var current: DecoBlock[] = []
  for (const item of list) {
    if (appMaterialDefinition(item.type)?.view === 'composer') {
      if (current.length) {
        segments.push({ live: false, blocks: current })
        current = []
      }
      segments.push({ live: true, blocks: [item] })
    } else {
      current.push(item)
    }
  }
  if (current.length) segments.push({ live: false, blocks: current })
  // 容器内容缺少交互区时补一段，保证应用界面始终可见。
  if (!segments.some((seg) => seg.live)) segments.unshift({ live: true, blocks: [] })
  return segments
})

// 容器属性控制应用界面是否显示自带的「我的作品」区。
const showWorks = computed(() => props.block.props?.showWorks !== false)
// 作品展示数量与每行列数：直接传给真实/预览组件，修改后画布即时更新。
const worksLimit = computed(() => {
  const value = Math.round(Number(props.block.props?.worksLimit) || 0)
  return value > 0 ? Math.min(24, value) : undefined
})
const worksColumns = computed(() => {
  const value = Math.round(Number(props.block.props?.worksColumns) || 0)
  return value >= 2 && value <= 6 ? value : undefined
})

// 画布预览用示例作品：后台无法调用客户作品接口，用占位图模拟列表，
// 便于实时查看作品开关、展示数量与每行列数的效果。
const PREVIEW_WORKS_APPS = new Set(['image', 'video', 'music', 'speech', 'digital'])
function previewWork(index: number, kind: string): AIAsset {
  const hue = (index * 47) % 360
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" width="480" height="360">` +
    `<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">` +
    `<stop offset="0" stop-color="hsl(${hue},70%,74%)"/>` +
    `<stop offset="1" stop-color="hsl(${(hue + 40) % 360},70%,56%)"/>` +
    `</linearGradient></defs><rect width="480" height="360" fill="url(#g)"/>` +
    `<text x="50%" y="50%" fill="rgba(255,255,255,.9)" font-family="sans-serif" font-size="26" ` +
    `text-anchor="middle" dominant-baseline="middle">作品 ${index + 1}</text></svg>`
  const url = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
  return {
    id: `preview-${index}`,
    kind,
    fileId: '',
    url,
    thumbUrl: url,
    width: 480,
    height: 360,
    durationMs: 0,
    sizeBytes: 0,
    mime: 'image/svg+xml',
    source: 'preview',
    taskId: '',
    moderationStatus: 'approved',
    public: false,
    meta: {},
    createdAt: new Date().toISOString(),
  }
}
const worksPreview = computed<AIAsset[]>(() => {
  if (!PREVIEW_WORKS_APPS.has(builtinCode.value)) return []
  const kind =
    builtinCode.value === 'music' || builtinCode.value === 'speech'
      ? 'audio'
      : builtinCode.value === 'video' || builtinCode.value === 'digital'
        ? 'video'
        : 'image'
  // 与容器属性的上限保持一致（最多 24 个），避免设置较大数量时画布不再变化。
  const total = Math.min(worksLimit.value ?? 8, 24)
  return Array.from({ length: total }, (_, index) => previewWork(index, kind))
})

// 交互区段的上下间距：与容器内其他内容块使用同一份配置。
function gapStyleOf(target: DecoBlock): CSSProperties {
  const spacing = appBlockSpacing(target)
  return { marginTop: `${spacing.top}px`, marginBottom: `${spacing.bottom}px` }
}

// 容器内容的外层内边距：内边距移到外层后，移动端复刻组件自身不再叠加。
const uiPadStyle = computed<CSSProperties>(() => {
  if (props.terminal !== 'wap') return {}
  const pad = appPad.value
  return {
    paddingTop: `${pad.top}px`,
    paddingRight: `${pad.right}px`,
    paddingBottom: `${pad.bottom}px`,
    paddingLeft: `${pad.left}px`,
    '--app-pad-top': '0px',
    '--app-pad-right': '0px',
    '--app-pad-bottom': '0px',
    '--app-pad-left': '0px',
  } as CSSProperties
})

// 手机端：使用按 WAP 真机样式复刻的移动端组件，避免画布显示 PC 布局。
const mobileViewComponent = computed(() =>
  props.terminal === 'wap' && appCode.value ? mobileAppViewByKey(appCode.value) : null,
)

// 应用容器的内间距：未设置时使用真机页面的默认值（上 14、右 16、下 32、左 16），
// 与检查器回显一致；通过 CSS 变量下发给移动端复刻组件，背景仍铺满整屏。
const appPad = computed(() => {
  const raw = props.block.props?.style
  const data = raw && typeof raw === 'object' && !Array.isArray(raw) ? (raw as Record<string, unknown>) : {}
  const has = (key: string) => data[key] !== undefined && data[key] !== null && data[key] !== ''
  const num = (key: string) => {
    const value = Number(data[key])
    return Number.isFinite(value) ? value : 0
  }
  const pairY = has('paddingY') ? num('paddingY') : null
  const pairX = has('paddingX') ? num('paddingX') : null
  return {
    top: has('paddingTop') ? num('paddingTop') : pairY ?? 14,
    right: has('paddingRight') ? num('paddingRight') : pairX ?? 16,
    bottom: has('paddingBottom') ? num('paddingBottom') : pairY ?? 32,
    left: has('paddingLeft') ? num('paddingLeft') : pairX ?? 16,
  }
})

// 复刻组件根节点保留自身背景，内间距用变量注入，避免外边留白露出画布底色。
const padVars = computed<CSSProperties>(() => {
  if (props.terminal !== 'wap') return {}
  const pad = appPad.value
  return {
    '--app-pad-top': `${pad.top}px`,
    '--app-pad-right': `${pad.right}px`,
    '--app-pad-bottom': `${pad.bottom}px`,
    '--app-pad-left': `${pad.left}px`,
  } as CSSProperties
})

</script>

<template>
  <div class="app-preview" :class="{ 'app-preview--bare': isAppView, 'is-editing': editing, 'is-mobile': terminal === 'wap' }">
    <!-- 应用容器：直接渲染用户端同一份应用组件，只做样式浏览 -->
    <template v-if="isAppView">
      <!-- 容器内容：按顺序渲染，交互区挂真实应用组件，其余内容静态预览 -->
      <div v-if="appUI" class="app-preview__ui" :style="uiPadStyle">
        <template v-for="(seg, index) in uiSegments" :key="index">
          <div v-if="seg.live && liveViewComponent" :style="gapStyleOf(seg.blocks[0] || block)">
            <component
              :is="liveViewComponent"
              :title="propString(block, 'title')"
              :subtitle="propString(block, 'subtitle')"
              :hide-works="!showWorks"
              :works-limit="worksLimit"
              :works-columns="worksColumns"
              :preview-works="terminal === 'wap' ? undefined : worksPreview"
              :class="terminal === 'wap' ? 'app-preview__mobile' : 'app-preview__live'"
            />
          </div>
          <AppUIRenderer
            v-else
            :ui="{ version: 1, blocks: seg.blocks }"
            :app-code="appCode"
            :terminal="props.terminal"
          />
        </template>
      </div>
      <component
        :is="mobileViewComponent"
        v-else-if="mobileViewComponent"
        :title="propString(block, 'title')"
        :subtitle="propString(block, 'subtitle')"
        :hide-works="!showWorks"
        :works-limit="worksLimit"
        :works-columns="worksColumns"
        :style="padVars"
        class="app-preview__mobile"
      />
      <component
        :is="appViewComponent"
        v-else-if="appViewComponent"
        :title="propString(block, 'title')"
        :subtitle="propString(block, 'subtitle')"
        :hide-works="!showWorks"
        :works-limit="worksLimit"
        :works-columns="worksColumns"
        :preview-works="worksPreview"
        class="app-preview__live"
      />
      <div v-else class="app-shell">
        <div class="app-shell__head">
          <span class="app-shell__icon">{{ appInitial }}</span>
          <span class="app-shell__name">{{ appName }}</span>
          <span class="app-shell__terminal">{{ terminalLabel }}</span>
          <a
            v-if="realUrl"
            class="app-shell__open"
            :href="realUrl"
            target="_blank"
            rel="noreferrer"
            @click.stop
          >
            打开应用
          </a>
        </div>

        <div v-if="options.length" class="app-shell__opts">
          <span v-for="item in options" :key="item" class="app-shell__opt">{{ item }}</span>
        </div>

        <div class="app-shell__composer">
          <span class="app-shell__placeholder">{{ placeholder }}</span>
          <span class="app-shell__action">{{ actionText }}</span>
        </div>
      </div>
    </template>

    <!-- 应用交互区：同样渲染用户端应用组件，只做样式浏览 -->
    <template v-else-if="view === 'composer'">
      <component
        :is="mobileViewComponent"
        v-if="mobileViewComponent"
        :title="propString(block, 'title')"
        :subtitle="propString(block, 'subtitle')"
        class="app-preview__mobile"
      />
      <component
        :is="appViewComponent"
        v-else-if="appViewComponent"
        :title="propString(block, 'title')"
        :subtitle="propString(block, 'subtitle')"
        class="app-preview__live"
      />
      <AppUIRenderer v-else :ui="{ version: 1, blocks: [block] }" :app-code="appCode" :terminal="props.terminal" />
    </template>

    <!-- 插件声明的自定义物料：后台无法执行插件 ESM，给出物料来源说明 -->
    <template v-else>
      <div class="app-preview__title">{{ label }}</div>
      <div class="app-preview__hint">该组件由应用提供，保存后在前台按插件渲染</div>
    </template>
  </div>
</template>

<style scoped>
.app-preview {
  /* 与用户端应用物料一致的内边距，保证画布预览与前台观感相同。 */
  padding: 20px 32px;
  border: 0;
  border-radius: 0;
  background: transparent;
  box-sizing: border-box;
}
/* 应用容器：背景、内边距由外层画布块绘制，这里不再叠加装饰，避免与前台观感不一致。 */
.app-preview--bare {
  padding: 0;
  border: 0;
  border-radius: 0;
  background: transparent;
}
/* 容器内容纵向排列：间距由每个内容块的上下间距配置决定。 */
.app-preview__ui {
  display: flex;
  flex-direction: column;
}
/* 手机版画布：去掉 PC 间距，按 390px 手机宽度居中，只做样式浏览。 */
.app-preview.is-mobile {
  padding: 0;
  border: 0;
  background: transparent;
}
.app-preview__mobile {
  max-width: 390px;
  margin: 0 auto;
  overflow: hidden;
  border-radius: 16px;
  pointer-events: none;
  user-select: none;
}
/* 应用组件预览：沿用站点默认主题变量与字体，画布内禁用交互，仅浏览样式。 */
.app-preview__live {
  --site-brand: #2f6bff;
  --site-ink: #1c2837;
  --site-muted: #7a8796;
  --site-line: #e7ebf2;
  --site-bg: #f6f8fc;
  --site-surface: #ffffff;
  --site-surface-soft: #f7f9fc;
  --el-color-primary: var(--site-brand);
  --el-border-radius-base: 10px;
  font-family: 'Inter', 'PingFang SC', 'HarmonyOS Sans SC', 'Microsoft YaHei', system-ui, sans-serif;
  color: var(--site-ink);
  pointer-events: none;
  user-select: none;
}
/* 应用界面结构预览：白底卡片，模拟真实应用的头部、推荐入口、参数与输入区。 */
.app-shell {
  padding: 16px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 12px;
  background: var(--el-bg-color);
}
.app-shell__head {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 14px;
}
.app-shell__icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border-radius: 10px;
  background: linear-gradient(135deg, var(--el-color-primary), var(--el-color-primary-light-3));
  color: #fff;
  font-size: 15px;
  font-weight: 600;
}
.app-shell__name {
  font-size: 15px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.app-shell__terminal {
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--el-fill-color-light);
  color: var(--el-text-color-secondary);
  font-size: 11px;
}
.app-shell__open {
  margin-left: auto;
  font-size: 12px;
  color: var(--el-color-primary);
  text-decoration: none;
}
.app-preview.is-editing .app-shell__open {
  pointer-events: none;
  opacity: 0.6;
}
.app-shell__opts {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}
.app-shell__opt {
  padding: 4px 10px;
  border-radius: 6px;
  background: var(--el-fill-color-light);
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.app-shell__composer {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
  border: 1px solid var(--el-border-color);
  border-radius: 10px;
  background: var(--el-fill-color-blank);
}
.app-shell__placeholder {
  flex: 1;
  color: var(--el-text-color-placeholder);
  font-size: 13px;
}
.app-shell__action {
  padding: 6px 14px;
  border-radius: 8px;
  background: var(--el-color-primary);
  color: #fff;
  font-size: 12px;
}
.app-preview__title {
  margin: 0 0 12px;
  font-size: 17px;
  font-weight: 650;
  color: inherit;
}
.app-preview__hint {
  margin: 8px 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.app-preview__muted {
  margin: 8px 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
</style>
