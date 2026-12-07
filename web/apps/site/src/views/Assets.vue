<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Loading } from '@element-plus/icons-vue'
import { type DecoBlock, type PublicPage } from '@cs/api-sdk'
import { siteTerminal } from '../utils/terminal'
import { fetchDecoratedPage, siteState, syncImmersive } from '../utils/site'
import { t } from '../utils/i18n'
import BlockRenderer from '../components/BlockRenderer.vue'
import PluginSlot from '../components/PluginSlot.vue'

const page = ref<PublicPage | null>(null)
const loading = ref(false)
const loaded = ref(false)

const blocks = computed<DecoBlock[]>(() => {
  const list = page.value?.blocks ?? []
  if (list.some((block) => block.type === 'assets')) return list
  return [
    ...list,
    { id: 'assets-default', type: 'assets', props: { title: t('me.assets') } },
  ]
})

async function load() {
  loading.value = true
  loaded.value = false
  try {
    page.value = await fetchDecoratedPage('assets', siteTerminal.value)
    if (!page.value) throw new Error(t('page.notFound'))
    syncImmersive(page.value?.blocks)
  } catch {
    page.value = null
    syncImmersive(null)
  } finally {
    loading.value = false
    loaded.value = true
    siteState.decoPending = false
  }
}

onMounted(load)
watch(siteTerminal, load)
</script>

<template>
  <div v-loading="loading">
    <div v-if="!loaded" class="deco-loading">
      <el-icon class="is-loading" :size="26"><Loading /></el-icon>
    </div>
    <template v-else-if="page">
      <PluginSlot name="page.top" />
      <BlockRenderer :blocks="blocks" :page-style="page.style" />
    </template>
    <el-empty v-else :description="t('page.notFound')" />
  </div>
</template>
