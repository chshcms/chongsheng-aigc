<script setup lang="ts">
import { computed, onUnmounted } from 'vue'
import { mountSlotPlugin, slotPlugins } from '../utils/plugins'

const props = defineProps<{ name: string }>()

const codes = computed(() => slotPlugins(props.name))
const cleanups: Array<() => void> = []

function setContainer(code: string, el: Element | null) {
  if (!(el instanceof HTMLElement)) return
  void mountSlotPlugin(code, el).then((cleanup) => {
    if (cleanup) cleanups.push(cleanup)
  })
}

onUnmounted(() => {
  while (cleanups.length) {
    try {
      cleanups.pop()?.()
    } catch {
      // 插件清理失败不影响宿与
    }
  }
})
</script>

<template>
  <div v-if="codes.length" class="plugin-slots">
    <div v-for="code in codes" :key="code" :ref="(el) => setContainer(code, el as Element | null)" />
  </div>
</template>

<style scoped>
.plugin-slots {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
</style>
