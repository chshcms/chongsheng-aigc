<script setup lang="ts">
import { computed, ref, watch } from 'vue'

const props = defineProps<{ modelValue: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const mode = ref<'solid' | 'gradient'>('solid')
const solid = ref('')
const start = ref('#2f6bff')
const end = ref('#7ad9ff')
const angle = ref(90)

const hexPattern = /#[0-9a-fA-F]{3,8}/g

function isGradient(value: string) {
  return /gradient/i.test(value)
}

function parse(value: string) {
  if (isGradient(value)) {
    mode.value = 'gradient'
    const colors = value.match(hexPattern) || []
    if (colors[0]) start.value = colors[0]
    if (colors[1]) end.value = colors[1]
    const deg = value.match(/(\d+)\s*deg/)
    angle.value = deg ? Number(deg[1]) : 90
  } else {
    mode.value = 'solid'
    solid.value = value || ''
  }
}

watch(
  () => props.modelValue,
  (value) => parse(value || ''),
  { immediate: true },
)

const previewValue = computed(() =>
  mode.value === 'gradient' ? gradientValue() : solid.value,
)

function gradientValue() {
  return `linear-gradient(${angle.value}deg, ${start.value}, ${end.value})`
}

function emitValue() {
  emit('update:modelValue', mode.value === 'gradient' ? gradientValue() : solid.value)
}

function setMode(value: string | number | boolean | undefined) {
  mode.value = value === 'gradient' ? 'gradient' : 'solid'
  emitValue()
}

function onSolid(value: string | null) {
  solid.value = value || ''
  emitValue()
}

function onStart(value: string | null) {
  start.value = value || '#2f6bff'
  emitValue()
}

function onEnd(value: string | null) {
  end.value = value || '#7ad9ff'
  emitValue()
}

function onAngle(value: number | undefined) {
  angle.value = value ?? 90
  emitValue()
}
</script>

<template>
  <div class="color-field">
    <el-radio-group :model-value="mode" size="small" @update:model-value="setMode">
      <el-radio-button value="solid">纯色</el-radio-button>
      <el-radio-button value="gradient">渐变</el-radio-button>
    </el-radio-group>
    <div v-if="mode === 'solid'" class="color-field__solid">
      <el-color-picker :model-value="solid" show-alpha @update:model-value="onSolid" />
      <span class="color-field__text">{{ solid || '透明' }}</span>
    </div>
    <div v-else class="color-field__gradient">
      <el-color-picker :model-value="start" @update:model-value="onStart" />
      <span class="color-field__arrow">→</span>
      <el-color-picker :model-value="end" @update:model-value="onEnd" />
      <el-input-number
        :model-value="angle"
        :min="0"
        :max="360"
        size="small"
        controls-position="right"
        style="width: 82px"
        @update:model-value="onAngle"
      />
      <span class="color-field__unit">°</span>
    </div>
    <div v-if="mode === 'gradient'" class="color-field__preview" :style="{ background: previewValue }" />
  </div>
</template>

<style scoped>
.color-field {
  width: 100%;
}

.color-field__solid,
.color-field__gradient {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 6px;
}

.color-field__text {
  font-size: 12px;
  color: var(--cs-muted);
}

.color-field__arrow {
  font-size: 12px;
  color: var(--cs-muted);
}

.color-field__unit {
  font-size: 12px;
  color: var(--cs-muted);
}

.color-field__preview {
  height: 18px;
  margin-top: 6px;
  border: 1px solid var(--cs-line);
  border-radius: 6px;
}
</style>
