<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Loading } from '@element-plus/icons-vue'
import { type DecoBlock, type PublicPage } from '@cs/api-sdk'
import { siteTerminal } from '../utils/terminal'
import { fetchDecoratedPage, siteState, syncImmersive } from '../utils/site'
import BlockRenderer from './BlockRenderer.vue'

// 内置页面（应用中台 / 资产 / 我的）如果配置了对应 key 的装修页面，优先展示装修内容，
// 没有装修数据时回退到页面自带的默认内容。
const props = defineProps<{ pageKey: string }>()
// 装修数据就绪后通知页面：有装修内容时页面无需再请求默认数据接口。
// blocks 一并下发，内置页面可沿用装修里同名区块的配置（如应用列表的每页数量）。
const emit = defineEmits<{ loaded: [hasDecoration: boolean, blocks: DecoBlock[]] }>()

const page = ref<PublicPage | null>(null)
// 装修数据返回前只显示加载态，避免默认内容先闪一下。
const loaded = ref(false)

async function load() {
  page.value = await fetchDecoratedPage(props.pageKey, siteTerminal.value)
  const blocks = page.value?.blocks || []
  syncImmersive(blocks.length ? blocks : null)
  siteState.decoPending = false
  loaded.value = true
  emit('loaded', blocks.length > 0, blocks)
}

onMounted(load)
</script>

<template>
  <div v-if="!loaded" class="deco-loading">
    <el-icon class="is-loading" :size="26"><Loading /></el-icon>
  </div>
  <BlockRenderer
    v-else-if="page && page.blocks?.length"
    :blocks="page.blocks"
    :page-style="page.style"
  />
  <slot v-else />
</template>
