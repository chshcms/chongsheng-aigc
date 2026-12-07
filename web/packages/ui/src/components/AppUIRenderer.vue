<script setup lang="ts">
import { computed } from 'vue'
import type { DecoBlock } from '@cs/api-sdk'
import { appBlockSpacing, appMaterialDefinition, propNumber, propString } from '@cs/page-schema'
import DecoBlockView from './DecoBlockView.vue'

// 应用界面 UI JSON 的静态渲染：后台画布使用，零网络请求。
// 系统物料复用 DecoBlockView；应用物料按声明渲染静态结构，不做真实提交。
const props = defineProps<{
  ui: { version: number; blocks: DecoBlock[] }
  appCode?: string
  terminal?: 'pc' | 'wap'
}>()

interface ComposerView {
  kind: 'composer'
  block: DecoBlock
  title: string
  placeholder: string
  action: string
  options: string[]
}

const items = computed(() => {
  return props.ui.blocks.filter((block) => block.props?.show !== false).map((block) => {
    const def = appMaterialDefinition(block.type)
    if (def?.view === 'composer') {
      const raw = block.props?.options
      return {
        kind: 'composer' as const,
        block,
        title: propString(block, 'title'),
        placeholder: propString(block, 'placeholder') || '输入内容…',
        action: propString(block, 'action') || '提交',
        options: Array.isArray(raw) ? raw.map((item) => String(item)).filter(Boolean) : [],
      } satisfies ComposerView
    }
    if (def?.view === 'works') {
      const limit = Math.min(24, Math.max(1, propNumber(block, 'limit', 8)))
      return { kind: 'works' as const, block, title: propString(block, 'title'), count: limit }
    }
    return { kind: 'system' as const, block }
  })
})

// 区块上下间距由容器内容配置决定，逐块生效。
function gapStyle(block: DecoBlock): Record<string, string> {
  const spacing = appBlockSpacing(block)
  return { marginTop: `${spacing.top}px`, marginBottom: `${spacing.bottom}px` }
}
</script>

<template>
  <div class="app-ui-renderer">
    <template v-for="item in items" :key="item.block.id">
      <div v-if="item.kind === 'composer'" class="app-ui-renderer__composer" :style="gapStyle(item.block)">
        <div v-if="item.title" class="app-ui-renderer__title">{{ item.title }}</div>
        <div v-if="item.options.length" class="app-ui-renderer__options">
          <span v-for="option in item.options" :key="option" class="app-ui-renderer__option">{{ option }}</span>
        </div>
        <div class="app-ui-renderer__composer-box">
          <span class="app-ui-renderer__placeholder">{{ item.placeholder }}</span>
          <span class="app-ui-renderer__action">{{ item.action }}</span>
        </div>
      </div>
      <div v-else-if="item.kind === 'works'" class="app-ui-renderer__block" :style="gapStyle(item.block)">
        <div class="app-ui-renderer__head">
          <div v-if="item.title" class="app-ui-renderer__title">{{ item.title }}</div>
          <span class="app-ui-renderer__more">更多 ›</span>
        </div>
        <div class="app-ui-renderer__grid">
          <div v-for="n in item.count" :key="n" class="app-ui-renderer__thumb"></div>
        </div>
      </div>
      <div v-else class="app-ui-renderer__block" :style="gapStyle(item.block)">
        <DecoBlockView :block="item.block" />
      </div>
    </template>
  </div>
</template>

<style scoped>
.app-ui-renderer {
  display: flex;
  flex-direction: column;
}
.app-ui-renderer__composer {
  padding: 16px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 12px;
  background: var(--el-bg-color);
}
.app-ui-renderer__title {
  margin-bottom: 10px;
  font-size: 15px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
/* 作品区标题行：标题在左，「更多」在右（画布内仅示意样式）。 */
.app-ui-renderer__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
}
.app-ui-renderer__head .app-ui-renderer__title {
  margin-bottom: 0;
}
.app-ui-renderer__more {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.app-ui-renderer__options {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}
.app-ui-renderer__option {
  padding: 4px 10px;
  border-radius: 6px;
  background: var(--el-fill-color-light);
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.app-ui-renderer__composer-box {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
  border: 1px solid var(--el-border-color);
  border-radius: 10px;
  background: var(--el-fill-color-blank);
}
.app-ui-renderer__placeholder {
  flex: 1;
  color: var(--el-text-color-placeholder);
  font-size: 13px;
}
.app-ui-renderer__action {
  padding: 6px 14px;
  border-radius: 8px;
  background: var(--el-color-primary);
  color: #fff;
  font-size: 12px;
}
.app-ui-renderer__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(84px, 1fr));
  gap: 8px;
}
.app-ui-renderer__thumb {
  aspect-ratio: 1 / 1;
  border-radius: 8px;
  background: linear-gradient(135deg, var(--el-color-primary-light-9), var(--el-fill-color-light));
}
</style>
