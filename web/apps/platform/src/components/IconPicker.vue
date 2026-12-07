<script setup lang="ts">
import { computed, ref } from 'vue'
import { BUILTIN_ICONS } from './icons'

const props = defineProps<{ modelValue: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const visible = ref(false)
const keyword = ref('')

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  const names = Object.keys(BUILTIN_ICONS)
  return kw ? names.filter((name) => name.toLowerCase().includes(kw)) : names
})

function open() {
  keyword.value = ''
  visible.value = true
}

function choose(name: string) {
  emit('update:modelValue', name)
  visible.value = false
}

function clear() {
  emit('update:modelValue', '')
  visible.value = false
}
</script>

<template>
  <div class="icon-picker" @click="open">
    <el-icon v-if="props.modelValue && BUILTIN_ICONS[props.modelValue]" class="icon-picker__preview">
      <component :is="BUILTIN_ICONS[props.modelValue]" />
    </el-icon>
    <span v-if="props.modelValue" class="icon-picker__name">{{ props.modelValue }}</span>
    <span v-else class="icon-picker__placeholder">选择内置图标</span>
    <span class="icon-picker__arrow">⌄</span>
  </div>

  <el-dialog v-model="visible" title="选择图标" width="560px" append-to-body>
    <el-input v-model="keyword" placeholder="搜索图标名称" clearable />
    <div class="icon-grid">
      <button
        v-for="name in filtered"
        :key="name"
        type="button"
        class="icon-grid__item"
        :class="{ 'is-active': name === props.modelValue }"
        :title="name"
        @click="choose(name)"
      >
        <el-icon><component :is="BUILTIN_ICONS[name]" /></el-icon>
      </button>
    </div>
    <template #footer>
      <div class="icon-picker__footer">
        <el-button link type="danger" size="small" @click="clear">清除图标</el-button>
        <el-button size="small" @click="visible = false">取消</el-button>
      </div>
    </template>
  </el-dialog>
</template>

<style scoped>
.icon-picker {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 5px 11px;
  border: 1px solid var(--el-border-color);
  border-radius: 6px;
  font-size: 13px;
  cursor: pointer;
  transition: border-color 0.15s;
}

.icon-picker:hover {
  border-color: var(--cs-brand);
}

.icon-picker__preview {
  font-size: 16px;
  color: var(--cs-brand);
}

.icon-picker__name {
  flex: 1;
  color: var(--cs-ink);
}

.icon-picker__placeholder {
  flex: 1;
  color: var(--el-text-color-placeholder);
}

.icon-picker__arrow {
  color: var(--cs-muted);
}

.icon-grid {
  display: grid;
  grid-template-columns: repeat(10, minmax(0, 1fr));
  gap: 6px;
  max-height: 46vh;
  margin-top: 12px;
  overflow-y: auto;
}

.icon-grid__item {
  display: grid;
  place-items: center;
  aspect-ratio: 1;
  padding: 0;
  color: var(--cs-ink);
  font-size: 17px;
  cursor: pointer;
  background: #ffffff;
  border: 1px solid var(--cs-line);
  border-radius: 8px;
  transition: all 0.15s;
}

.icon-grid__item:hover,
.icon-grid__item.is-active {
  color: var(--cs-brand);
  border-color: var(--cs-brand);
  background: rgb(47 107 255 / 6%);
}

.icon-picker__footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
</style>
