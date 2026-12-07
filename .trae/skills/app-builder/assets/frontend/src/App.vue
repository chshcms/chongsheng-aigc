<script setup lang="ts">
import { ref } from 'vue'
import type { PluginContext } from '@cs/plugin-contract'
import { request } from './api'

defineProps<{ context: PluginContext }>()

const status = ref('检测后端连接…')
const busy = ref(false)

async function ping() {
  busy.value = true
  try {
    const data = await request<{ pong: boolean }>('/ping')
    status.value = data?.pong ? '后端已连通' : '后端返回异常'
  } catch (err) {
    status.value = err instanceof Error ? err.message : '请求失败'
  } finally {
    busy.value = false
  }
}

ping()
</script>

<template>
  <div class="app-root">
    <header class="app-head">
      <h2>__APP_TITLE__</h2>
      <button :disabled="busy" @click="ping">重新检测</button>
    </header>
    <p class="app-status">{{ status }}</p>
    <p class="app-hint">把这里替换成实际业务界面。</p>
  </div>
</template>

<style scoped>
.app-root {
  padding: 20px;
  color: #1f2329;
}
.app-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.app-head h2 {
  margin: 0;
  font-size: 18px;
}
.app-head button {
  border: 0;
  border-radius: 6px;
  padding: 8px 14px;
  background: #2f6bff;
  color: #fff;
  cursor: pointer;
}
.app-head button:disabled {
  opacity: 0.6;
  cursor: default;
}
.app-status {
  margin: 12px 0 4px;
  font-size: 14px;
}
.app-hint {
  margin: 0;
  color: #8a919f;
  font-size: 13px;
}
</style>
