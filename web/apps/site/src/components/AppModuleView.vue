<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import type { AppView } from '@cs/api-sdk'
import { loadPluginModule, parsePluginManifest } from '@cs/plugin-contract'
import { contextOf } from '../utils/plugins'
import { t } from '../utils/i18n'

// 应用模块宿主：统一入口与装修「应用容器」共用，按清单中的 entry 挂载外部应用前端模块。
const props = defineProps<{ app: AppView }>()

const host = ref<HTMLElement>()
const loading = ref(true)
const error = ref('')
const noEntry = ref(false)

let alive = true
let dispose: (() => void) | undefined

onMounted(async () => {
  try {
    const { manifest } = parsePluginManifest(props.app.manifest || {})
    // 兼容只配置了 entryPath 且指向脚本文件的历史应用。
    const entry = manifest.entry || (/\.m?js(\?|$)/.test(props.app.entryPath || '') ? props.app.entryPath : '')
    if (!entry) {
      noEntry.value = true
      return
    }
    const settings = (props.app.install?.settings || {}) as Record<string, unknown>
    const ctx = contextOf(props.app.code, props.app.version, settings, manifest.baseUrl)
    // 开发态给入口追加时间戳，避免浏览器缓存插件旧构建导致改动刷新后不生效。
    const entryUrl = new URL(entry, window.location.origin)
    if (import.meta.env.DEV) entryUrl.searchParams.set('v', String(Date.now()))
    const { module } = await loadPluginModule(entryUrl.href, ctx)
    if (!module.mount) throw new Error(t('plugin.msgNoMount'))
    if (!alive || !host.value) return
    const result = await module.mount(host.value, ctx)
    const cleanup = typeof result === 'function' ? result : () => module.unmount?.()
    if (alive) dispose = cleanup
    else cleanup()
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('plugin.msgLoadFail')
  } finally {
    loading.value = false
  }
})

onBeforeUnmount(() => {
  alive = false
  try {
    dispose?.()
  } catch {
    // 应用清理失败不影响宿与
  }
})
</script>

<template>
  <div class="app-module">
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
    <el-empty v-else-if="noEntry" :description="t('plugin.noEntry')" />
    <div
      v-show="!error && !noEntry"
      ref="host"
      v-loading="loading"
      :element-loading-text="t('plugin.loading')"
      class="app-module__host"
    />
  </div>
</template>

<style scoped>
.app-module {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.app-module__host {
  width: 100%;
  min-height: 60vh;
}
</style>
