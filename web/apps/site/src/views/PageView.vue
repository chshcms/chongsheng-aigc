<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Loading } from '@element-plus/icons-vue'
import { type PublicPage } from '@cs/api-sdk'
import { siteTerminal } from '../utils/terminal'
import { fetchDecoratedPage, siteState, syncImmersive } from '../utils/site'
import { t } from '../utils/i18n'
import BlockRenderer from '../components/BlockRenderer.vue'
import PluginSlot from '../components/PluginSlot.vue'

const route = useRoute()
const page = ref<PublicPage | null>(null)
const loading = ref(false)
const failed = ref(false)
// 装修数据返回前只显示加载态，不渲染任何默认组件。
const loaded = ref(false)

// 按当前终端读取装修页面并合并全局组件；PC 未单独发布时回退到移动端版本。
async function fetchPage(key: string): Promise<PublicPage> {
  const page = await fetchDecoratedPage(key, siteTerminal.value)
  if (!page) throw new Error(t('page.notFound'))
  return page
}

async function load() {
  const key = String(route.params.key || '')
  if (!key) return
  loading.value = true
  loaded.value = false
  failed.value = false
  try {
    page.value = await fetchPage(key)
    syncImmersive(page.value?.blocks)
  } catch {
    page.value = null
    failed.value = true
    syncImmersive(null)
  } finally {
    loading.value = false
    loaded.value = true
    siteState.decoPending = false
  }
}

onMounted(load)
watch(() => route.params.key, load)
watch(siteTerminal, load)
</script>

<template>
  <div v-loading="loading">
    <div v-if="!loaded" class="deco-loading">
      <el-icon class="is-loading" :size="26"><Loading /></el-icon>
    </div>
    <template v-else-if="page">
      <PluginSlot name="page.top" />
      <BlockRenderer :blocks="page.blocks" :page-style="page.style" />
    </template>
    <el-empty v-else :description="t('page.notFound')" />
  </div>
</template>
