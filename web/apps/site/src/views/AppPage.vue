<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import type { Component } from 'vue'
import { useRoute } from 'vue-router'
import { Loading } from '@element-plus/icons-vue'
import { type AppView, type DecoBlock, type PublicPage } from '@cs/api-sdk'
import { sitePluginApps } from '../utils/plugins'
import { mergeAppMaterialsIntoContainer } from '@cs/page-schema'
import { siteTerminal } from '../utils/terminal'
import { fetchDecoratedPage, siteState, syncImmersive } from '../utils/site'
import { t } from '../utils/i18n'
import { builtinViewByKey, builtinViewOf } from '../utils/appViews'
import BlockRenderer from '../components/BlockRenderer.vue'
import PluginSlot from '../components/PluginSlot.vue'
import AppModuleView from '../components/AppModuleView.vue'

// 统一应用入口：先加载该应用独立装修页（app-<code>），未装修时回退到应用自身界面，
// 新增应用只需提供入口模块与可选装修页，无需再改前端路由
const route = useRoute()
const code = computed(() => String(route.params.code || ''))
// embed=1：后台装修画布内嵌预览。只渲染应用容器（appView）本身，不渲染页面其他区块，
// 保证画布内的应用区域与用户端使用同一套组件与数据
const embed = computed(() => String(route.query.embed || '') === '1')
// apponly=1：画布内嵌应用交互区（composer 区块）时使用，只渲染应用真实界面
const appOnly = computed(() => String(route.query.apponly || '') === '1')
const app = ref<AppView | null>(null)
const page = ref<PublicPage | null>(null)
const loading = ref(false)
const loaded = ref(false)

// 内嵌预览只渲染第一个应用容器区块：与用户端 appView 分支同一套渲染逻辑
const embedBlocks = computed<DecoBlock[]>(() =>
  (page.value?.blocks || []).filter((block) => block.type === 'appView').slice(0, 1),
)

// 内置能力：装修页缺失时继续渲染原有页面组件，保证旧应用可用
// // 路由编码先匹配（兼容 /app/chat 等无对应应用记录的历史入口），再回退到应用自身配置
const fallbackView = computed<Component | null>(() => {
  const byRoute = builtinViewByKey(code.value)
  return byRoute || builtinViewOf(app.value)
})

// 是否由外部模块承载（清单声明
// entry 或入口是脚本文件）
const moduleDriven = computed(() => {
  const item = app.value
  if (!item) return false
  const manifest = (item.manifest || {}) as { entry?: unknown }
  return Boolean(String(manifest.entry || '').trim()) || /\.m?js(\?|$)/.test(item.entryPath || '')
})

async function load() {
  const key = code.value
  if (!key) return
  loading.value = true
  loaded.value = false
  page.value = null
  // 同步当前应用页标记，供外层布局按「是否应用 / 是否内置应用」做差异化处理。
  siteState.currentAppCode = key
  siteState.currentAppBuiltin = Boolean(builtinViewByKey(key))
  try {
    // 复用站点插件装载的应用清单缓存，避免重复调用 /client/site/apps。
    const list = await sitePluginApps()
    app.value = list.find((item) => item.code === key) || null
  } catch {
    app.value = null
  }
  if (app.value?.name) document.title = app.value.name
  try {
    const decorated = await fetchDecoratedPage(`app-${key}`, siteTerminal.value)
    // 旧装修页可能把作品列表放在容器外，渲染前统一并入应用容器；已下线的物料会被丢弃。
    page.value = decorated
      ? {
          ...decorated,
          blocks: mergeAppMaterialsIntoContainer(decorated.blocks, key, siteTerminal.value),
        }
      : null
  } catch {
    page.value = null
  }
  syncImmersive(page.value?.blocks || null)
  // 应用记录加载完成后按 code / entryPath 判定是否由内置界面承载。
  siteState.currentAppBuiltin = Boolean(fallbackView.value)
  loading.value = false
  loaded.value = true
  siteState.decoPending = false
}

onMounted(load)
watch(code, load)
watch(siteTerminal, load)

// 离开应用页后清空标记，避免其他页面误判为应用页。
onUnmounted(() => {
  siteState.currentAppCode = ''
  siteState.currentAppBuiltin = false
})
</script>

<template>
  <div v-loading="loading">
    <div v-if="!loaded" class="deco-loading">
      <el-icon class="is-loading" :size="26"><Loading /></el-icon>
    </div>
    <template v-else-if="page">
      <template v-if="embed">
        <BlockRenderer
          v-if="!appOnly && embedBlocks.length"
          :blocks="embedBlocks"
          :page-style="page.style"
          :app="app || undefined"
          :app-code="code"
        />
        <component :is="fallbackView" v-else-if="fallbackView" />
        <AppModuleView v-else-if="app && moduleDriven" :app="app" />
        <el-empty v-else :description="t('page.notFound')" />
      </template>
      <template v-else>
        <PluginSlot name="page.top" />
        <BlockRenderer :blocks="page.blocks" :page-style="page.style" :app="app || undefined" :app-code="code" />
      </template>
    </template>
    <component :is="fallbackView" v-else-if="fallbackView" />
    <AppModuleView v-else-if="app && moduleDriven" :app="app" />
    <el-empty v-else :description="t('page.notFound')" />
  </div>
</template>
