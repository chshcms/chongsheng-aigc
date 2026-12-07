<script setup lang="ts">
import { computed } from 'vue'
import type { DecoBlock } from '@cs/api-sdk'
import { DecoBlockView } from '@cs/ui'
import AppBlockPreview from './AppBlockPreview.vue'

// 物料渲染统一由 @cs/ui 提供，前台与后台装修预览保持同一套结构与样式；
// 应用容器与应用专属物料由 AppBlockPreview 实时绘制。
const props = defineProps<{
  block: DecoBlock
  editing?: boolean
  appMaterial?: boolean
  terminal?: 'pc' | 'wap'
  /** 应用清单声明的默认界面 JSON，供应用容器在缺少装修覆盖时回退。 */
  appUiFallback?: unknown
  /** 应用容器的默认应用编码（当前装修页面的应用）。 */
  appCode?: string
}>()
const emit = defineEmits<{ 'update:collapsed': [value: boolean] }>()

const isAppBlock = computed(
  () =>
    props.block.type === 'appView' ||
    props.block.type.startsWith('app:') ||
    Boolean(props.appMaterial),
)
</script>

<template>
  <AppBlockPreview
    v-if="isAppBlock"
    :block="block"
    :editing="editing"
    :terminal="terminal"
    :app-ui-fallback="appUiFallback"
    :app-code="appCode"
  />
  <DecoBlockView
    v-else
    :block="block"
    :editing="editing"
    @update:collapsed="emit('update:collapsed', $event)"
  />
</template>
