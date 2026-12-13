<script setup lang="ts">
import { computed } from 'vue'
import type { AIModelPrice } from '@cs/api-sdk'

const props = defineProps<{
  price: AIModelPrice
  hideRetail?: boolean
  // BYOK 租户不展示平台进件价与建议零售价。
  hidePlatformPrice?: boolean
  capability: string
  inputTypes?: string[]
}>()

type Field = 'inputText' | 'inputImage' | 'inputVideo' | 'inputAudio'

// 文本类能力（含多模态对话）厂商统一把图片/视频输入折算为输入 token，按 token 价计费；
// 生成类能力图片按张、视频/音频按秒计费。
const TOKEN_CAPS = ['chat', 'embedding', 'rerank']
const MEDIA_FIELDS: { type: string; field: Field; label: string; unit: string }[] = [
  { type: 'image', field: 'inputImage', label: '图片', unit: '张' },
  { type: 'video', field: 'inputVideo', label: '视频', unit: '秒' },
  { type: 'audio', field: 'inputAudio', label: '音频', unit: '秒' },
]

const TYPES: { field: Field; label: string; unit: string }[] = [
  { field: 'inputText', label: '文本/多模态', unit: '1K tokens' },
  ...MEDIA_FIELDS.map((m) => ({ field: m.field, label: m.label, unit: m.unit })),
]

const accepted = computed(() => new Set(props.inputTypes || []))

const visibleTypes = computed(() => {
  if (TOKEN_CAPS.includes(props.capability)) {
    // 文本类模型：只要接受了任一种输入（文本/图片/视频/音频），就按输入 token 合并计费。
    const anyInput = ['text', 'image', 'video', 'audio'].some((t) => accepted.value.has(t))
    return anyInput ? TYPES.filter((t) => t.field === 'inputText') : []
  }
  if (props.capability === 'image') {
    return accepted.value.has('image') ? TYPES.filter((t) => t.field === 'inputImage') : []
  }
  if (props.capability === 'video') {
    return MEDIA_FIELDS.filter((m) => accepted.value.has(m.type)).map((m) => ({
      field: m.field,
      label: m.label,
      unit: m.unit,
    }))
  }
  return []
})

const hint = computed(() => {
  if (TOKEN_CAPS.includes(props.capability)) {
    return '已选输入由厂商折算为输入 token，统一按此单价计费'
  }
  return '按输入用量计费：图片按张，视频/音频按时长秒数；未勾选不计费'
})

function visible(field: Field) {
  return visibleTypes.value.some((t) => t.field === field)
}

// 价目对象由父组件持有并直接编辑。这里必须实时读取 props.price：
// 新增/编辑模型或切换能力时父组件会把价目整体换成新对象，缓存旧引用会导致勾选后输入框不出现。
const pricing = computed(() => props.price)

function enabled(field: Field) {
  return Boolean(pricing.value[field])
}

function toggle(field: Field) {
  const current = pricing.value
  current[field] = current[field]
    ? undefined
    : { costPrice: 0, inboundPrice: 0, retailPrice: 0, suggestPrice: 0 }
}
</script>

<template>
  <div v-if="visibleTypes.length" class="mip">
    <div class="mip-head">
      <span class="mip-title">输入计价</span>
      <el-checkbox
        v-for="t in visibleTypes"
        :key="t.field"
        :model-value="enabled(t.field)"
        @change="toggle(t.field)"
      >
        {{ t.label }}
      </el-checkbox>
      <span class="mip-hint">{{ hint }}</span>
    </div>
    <div v-if="visible('inputText') && price.inputText" class="mip-row">
      <span class="mip-label">文本/多模态（1K tokens）</span>
      <el-input-number v-model="price.inputText!.costPrice" :min="0" :precision="4" :controls="false" placeholder="成本价" class="mip-num" />
      <el-input-number v-if="!hidePlatformPrice" v-model="price.inputText!.inboundPrice" :min="0" :precision="4" :controls="false" placeholder="进件价" class="mip-num" />
      <el-input-number v-if="!hideRetail" v-model="price.inputText!.retailPrice" :min="0" :precision="4" :controls="false" placeholder="零售价" class="mip-num" />
      <el-input-number v-if="!hidePlatformPrice" v-model="price.inputText!.suggestPrice" :min="0" :precision="4" :controls="false" placeholder="建议零售价" class="mip-num" />
    </div>
    <div v-if="visible('inputImage') && price.inputImage" class="mip-row">
      <span class="mip-label">图片（张）</span>
      <el-input-number v-model="price.inputImage!.costPrice" :min="0" :precision="4" :controls="false" placeholder="成本价" class="mip-num" />
      <el-input-number v-if="!hidePlatformPrice" v-model="price.inputImage!.inboundPrice" :min="0" :precision="4" :controls="false" placeholder="进件价" class="mip-num" />
      <el-input-number v-if="!hideRetail" v-model="price.inputImage!.retailPrice" :min="0" :precision="4" :controls="false" placeholder="零售价" class="mip-num" />
      <el-input-number v-if="!hidePlatformPrice" v-model="price.inputImage!.suggestPrice" :min="0" :precision="4" :controls="false" placeholder="建议零售价" class="mip-num" />
    </div>
    <div v-if="visible('inputVideo') && price.inputVideo" class="mip-row">
      <span class="mip-label">视频（秒）</span>
      <el-input-number v-model="price.inputVideo!.costPrice" :min="0" :precision="4" :controls="false" placeholder="成本价" class="mip-num" />
      <el-input-number v-if="!hidePlatformPrice" v-model="price.inputVideo!.inboundPrice" :min="0" :precision="4" :controls="false" placeholder="进件价" class="mip-num" />
      <el-input-number v-if="!hideRetail" v-model="price.inputVideo!.retailPrice" :min="0" :precision="4" :controls="false" placeholder="零售价" class="mip-num" />
      <el-input-number v-if="!hidePlatformPrice" v-model="price.inputVideo!.suggestPrice" :min="0" :precision="4" :controls="false" placeholder="建议零售价" class="mip-num" />
    </div>
    <div v-if="visible('inputAudio') && price.inputAudio" class="mip-row">
      <span class="mip-label">音频（秒）</span>
      <el-input-number v-model="price.inputAudio!.costPrice" :min="0" :precision="4" :controls="false" placeholder="成本价" class="mip-num" />
      <el-input-number v-if="!hidePlatformPrice" v-model="price.inputAudio!.inboundPrice" :min="0" :precision="4" :controls="false" placeholder="进件价" class="mip-num" />
      <el-input-number v-if="!hideRetail" v-model="price.inputAudio!.retailPrice" :min="0" :precision="4" :controls="false" placeholder="零售价" class="mip-num" />
      <el-input-number v-if="!hidePlatformPrice" v-model="price.inputAudio!.suggestPrice" :min="0" :precision="4" :controls="false" placeholder="建议零售价" class="mip-num" />
    </div>
  </div>
</template>

<style scoped>
.mip {
  margin-top: 8px;
  padding: 8px 10px;
  border: 1px dashed var(--cs-border, #e2e8f0);
  border-radius: 6px;
}

.mip-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
}

.mip-title {
  font-size: 13px;
  font-weight: 600;
}

.mip-hint {
  font-size: 12px;
  color: var(--cs-muted, #94a3b8);
}

.mip-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: 6px;
}

.mip-label {
  width: 110px;
  flex: none;
  font-size: 12px;
  color: var(--cs-muted, #64748b);
}

.mip-num {
  width: 110px;
}
</style>
