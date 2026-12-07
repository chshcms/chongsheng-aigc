<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { mountAdminPlugin } from '@/plugins'

// 插件页面通用容器：按 route.meta.pluginCode 挂载对应应用的前端管理模块。

const route = useRoute()
const container = ref<HTMLElement | null>(null)
const loading = ref(true)
const error = ref('')
const missing = ref(false)

const pluginCode = computed(() => (route.meta.pluginCode as string | undefined) || '')
const title = computed(() => (route.meta.title as string | undefined) || '应用页面')

let cleanup: (() => void) | undefined

function destroy() {
  if (!cleanup) return
  try {
    cleanup()
  } catch (err) {
    console.warn('[plugin] 卸载插件页面失败', err)
  }
  cleanup = undefined
}

async function setup() {
  destroy()
  loading.value = true
  error.value = ''
  missing.value = false
  await nextTick()

  const code = pluginCode.value
  const el = container.value
  // 路由缺少编码或容器未就绪时，落到「未提供前端模块」状态。
  if (!code || !el) {
    loading.value = false
    missing.value = true
    return
  }

  try {
    // mount 内部会等待前端模块加载完成；未声明 entry 或未导出 mount 时返回 undefined。
    const result = await mountAdminPlugin(code, el)
    if (result) cleanup = result
    else missing.value = true
  } catch (err) {
    error.value = err instanceof Error ? err.message : '插件页面加载失败'
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void setup()
})

// 同一容器会在不同插件路由之间复用组件，编码变化时先卸载再挂载。
watch(pluginCode, () => {
  void setup()
})

onBeforeUnmount(destroy)
</script>

<template>
  <div class="plugin-page">
    <header class="plugin-head">
      <strong>{{ title }}</strong>
      <span v-if="pluginCode" class="plugin-code">{{ pluginCode }}</span>
    </header>

    <div v-if="loading" class="plugin-state">
      <el-skeleton :rows="4" animated />
    </div>
    <el-alert v-else-if="error" :title="error" type="error" show-icon :closable="false" />
    <el-empty v-else-if="missing" description="该应用未提供后台管理页面" />

    <div
      ref="container"
      v-show="!loading && !error && !missing"
      class="plugin-container"
    />
  </div>
</template>

<style scoped>
.plugin-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.plugin-head {
  display: flex;
  align-items: baseline;
  gap: 10px;
}

.plugin-head strong {
  font-size: 15px;
  color: #1f2733;
}

.plugin-code {
  font-size: 11.5px;
  color: #9aa5b4;
}

.plugin-state {
  padding: 20px;
  border-radius: 10px;
  background: #fff;
  border: 1px solid #e9edf3;
}

.plugin-container {
  min-height: 320px;
}
</style>
