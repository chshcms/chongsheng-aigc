<script setup lang="ts">
import { Handle, Position } from '@vue-flow/core'

interface NodeData {
  nodeType: string
  name: string
  config: Record<string, unknown>
  meta: { label: string; color: string }
}

const props = defineProps<{ id: string; data: NodeData }>()
</script>

<template>
  <div class="wf-node" :style="{ '--wf-color': props.data.meta?.color || '#94a3b8' }">
    <Handle v-if="props.data.nodeType !== 'start'" type="target" :position="Position.Left" />
    <div class="wf-node-head">
      <span class="dot" />
      <span class="title">{{ props.data.name || props.data.meta?.label }}</span>
    </div>
    <div class="type">{{ props.data.meta?.label }}</div>

    <template v-if="props.data.nodeType === 'condition'">
      <Handle id="true" type="source" :position="Position.Right" class="branch-true" />
      <Handle id="false" type="source" :position="Position.Right" class="branch-false" />
      <span class="branch-label true">是</span>
      <span class="branch-label false">否</span>
    </template>
    <Handle v-else-if="props.data.nodeType !== 'end'" type="source" :position="Position.Right" />
  </div>
</template>

<style scoped>
.wf-node {
  position: relative;
  min-width: 150px;
  padding: 8px 12px;
  border: 1.5px solid var(--wf-color);
  border-radius: 10px;
  background: #fff;
  box-shadow: 0 1px 3px rgb(15 23 42 / 8%);
}

.wf-node-head {
  display: flex;
  align-items: center;
  gap: 6px;
}

.dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--wf-color);
  flex: none;
}

.title {
  font-size: 13px;
  font-weight: 600;
  color: #0f172a;
  max-width: 150px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.type {
  margin-top: 2px;
  font-size: 11px;
  color: #94a3b8;
}

.branch-true {
  top: 38%;
}

.branch-false {
  top: 72%;
}

.branch-label {
  position: absolute;
  right: -30px;
  font-size: 11px;
  color: #64748b;
  pointer-events: none;
}

.branch-label.true {
  top: calc(38% - 7px);
}

.branch-label.false {
  top: calc(72% - 7px);
}
</style>
