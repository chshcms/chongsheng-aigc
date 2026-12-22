<script setup lang="ts">
import type { AppView, DecoBlock } from '@cs/api-sdk'
import {
  APP_BLOCK_GAP,
  appBlockSpacing,
  appMaterialDefinition,
  appMaterialsOf,
  builtinAppCodeOf,
  parseAppMaterialType,
} from '@cs/page-schema'
import { computed } from 'vue'
import AppModuleView from './AppModuleView.vue'
import { builtinViewByKey, builtinViewOf } from '../utils/appViews'
import { t } from '../utils/i18n'

// 应用界面 UI JSON 渲染：按应用自带的区块列表渲染，后台画布与用户端共用同一份数据。
// composer 区块挂载该应用的真实交互视图，其余区块（系统物料 / 应用物料）交由父级插槽渲染。
const props = defineProps<{
  blocks: DecoBlock[]
  app?: AppView
  appCode?: string
  /** 应用容器设置的标题/副标题，覆盖应用界面自带文案。 */
  title?: string
  subtitle?: string
  /** 应用容器属性：是否显示「我的作品」。 */
  worksShow?: boolean
  /** 应用容器属性：「我的作品」展示数量。 */
  worksLimit?: number
  /** 应用容器属性：「我的作品」每行显示列数。 */
  worksColumns?: number
}>()

// 自带作品区的内置应用：作品列表由应用视图组件内部渲染，容器内的作品物料
// 只提供「显示开关」与「展示数量」。对话等没有自带作品区的应用仍渲染作品物料。
const BUILTIN_WORKS_APPS = new Set(['image', 'video', 'music', 'digital', 'speech'])
const builtinCode = computed(() => builtinAppCodeOf(props.appCode || props.app?.code || ''))
const useBuiltinWorks = computed(() => BUILTIN_WORKS_APPS.has(builtinCode.value))
const isBuiltinApp = computed(() => appMaterialsOf(builtinCode.value).length > 0)

// 容器内容支持开关：关闭的区块不参与渲染；已下线的物料（如旧版推荐文案）直接忽略，
// 自带作品区的应用也不再单独渲染作品物料。
const visibleBlocks = computed(() =>
  props.blocks.filter((block) => {
    if (block.props?.show === false) return false
    if (isBuiltinApp.value && parseAppMaterialType(block.type) && !appMaterialDefinition(block.type)) return false
    return !(useBuiltinWorks.value && appMaterialDefinition(block.type)?.view === 'works')
  }),
)

// 作品显示开关与数量：优先使用容器属性，兼容旧数据里作品物料的配置。
const worksBlock = computed(() =>
  props.blocks.find((block) => appMaterialDefinition(block.type)?.view === 'works'),
)
const hideWorks = computed(() =>
  props.worksShow === undefined ? worksBlock.value?.props?.show === false : props.worksShow === false,
)
const worksLimit = computed(() => {
  const value = Number(props.worksLimit ?? worksBlock.value?.props?.limit)
  return Number.isFinite(value) && value > 0 ? Math.min(24, Math.max(1, Math.round(value))) : undefined
})

// 容器内容缺少交互区时，兜底渲染应用界面，避免只剩推荐文案。
const fallbackView = computed(() => builtinViewByKey(props.appCode || props.app?.code || ''))
const hasComposer = computed(() => visibleBlocks.value.some((block) => isComposer(block)))

function isComposer(block: DecoBlock): boolean {
  return appMaterialDefinition(block.type)?.view === 'composer'
}

// composer 对应的应用视图：物料编码 > 页面应用；未知应用回退到模块入口或占位。
function composerView(block: DecoBlock) {
  const code = parseAppMaterialType(block.type)?.code || props.appCode || ''
  const byCode = builtinViewByKey(code)
  if (byCode) return byCode
  if (props.app) {
    const same =
      !code ||
      builtinAppCodeOf(code) === builtinAppCodeOf(props.app.code) ||
      builtinAppCodeOf(code) === builtinAppCodeOf(props.appCode || '')
    if (same) return builtinViewOf(props.app)
  }
  return null
}

function showModule(block: DecoBlock): boolean {
  if (!props.app) return false
  const code = parseAppMaterialType(block.type)?.code || props.appCode || ''
  return !code || builtinAppCodeOf(code) === builtinAppCodeOf(props.app.code)
}

// 区块上下间距：由容器内容配置决定，三端读取同一份数值。
function spacingStyle(block: DecoBlock): Record<string, string> {
  const spacing = appBlockSpacing(block)
  return { marginTop: `${spacing.top}px`, marginBottom: `${spacing.bottom}px` }
}
</script>

<template>
  <div class="app-ui">
    <div v-if="!hasComposer" class="app-ui__composer" :style="{ marginBottom: APP_BLOCK_GAP + 'px' }">
      <component
        :is="fallbackView"
        v-if="fallbackView"
        :title="props.title || ''"
        :subtitle="props.subtitle || ''"
        :hide-works="hideWorks"
        :works-limit="worksLimit"
        :works-columns="worksColumns"
      />
      <AppModuleView v-else-if="props.app" :app="props.app" />
      <div v-else class="app-ui__placeholder">{{ t('deco.appUI') }}</div>
    </div>
    <template v-for="block in visibleBlocks" :key="block.id">
      <div v-if="isComposer(block)" class="app-ui__composer" :style="spacingStyle(block)">
        <component
          :is="composerView(block)"
          v-if="composerView(block)"
          :title="props.title || String(block.props?.title || '')"
          :subtitle="props.subtitle || String(block.props?.subtitle || '')"
          :hide-works="hideWorks"
          :works-limit="worksLimit"
          :works-columns="worksColumns"
        />
        <AppModuleView v-else-if="showModule(block)" :app="app!" />
        <div v-else class="app-ui__placeholder">
          {{ appMaterialDefinition(block.type)?.label || t('deco.appUI') }}
        </div>
      </div>
      <div v-else class="app-ui__item" :style="spacingStyle(block)">
        <slot name="block" :block="block" />
      </div>
    </template>
  </div>
</template>

<style scoped>
.app-ui {
  display: flex;
  flex-direction: column;
  width: 100%;
}
.app-ui__composer {
  width: 100%;
}
.app-ui__placeholder {
  margin: 16px 32px;
  padding: 24px;
  border: 1px dashed var(--el-border-color);
  border-radius: 10px;
  color: var(--el-text-color-secondary);
  font-size: 13px;
  text-align: center;
}
</style>
