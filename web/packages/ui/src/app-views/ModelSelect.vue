<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { clientAiApi, type AIModelSpec } from '@cs/api-sdk'
import { t } from '../i18n'

// 应用页的模型选择：按后端能力读取模型目录，值为 providerKey::model。
const props = defineProps<{ capability: string; modelValue: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

interface OptionItem {
  value: string
  provider: string
  model: string
  logo: string
  isDefault: boolean
  price: string
}

const options = ref<OptionItem[]>([])
const loading = ref(false)
// 厂商 LOGO 加载失败时回退成首字母方块，避免出现空白破图。
const failedLogos = ref<Record<string, boolean>>({})
const placeholder = computed(() => (options.value.length ? t('ai.modelDefault') : t('ai.modelEmpty')))
const selected = computed(() => options.value.find((item) => item.value === props.modelValue) || null)

// 取模型最低价（优先零售价）用于列表展示。
function priceText(spec: AIModelSpec): string {
  let amount = 0
  let unit = ''
  for (const price of spec.prices || []) {
    const retail = Number(price.retailPrice)
    const suggest = Number(price.suggestPrice)
    const current = retail > 0 ? retail : suggest
    if (current > 0 && (!amount || current < amount)) {
      amount = current
      unit = String(price.unit || spec.unit || '')
    }
  }
  if (!amount) return ''
  return `¥${amount}${unit ? ` / ${unit}` : ''}`
}

function showLogo(item: OptionItem | null): boolean {
  return Boolean(item && item.logo && !failedLogos.value[item.value])
}

function markFailed(value: string) {
  failedLogos.value = { ...failedLogos.value, [value]: true }
}

async function load() {
  loading.value = true
  try {
    const catalog = await clientAiApi.catalog(props.capability)
    const list: OptionItem[] = []
    for (const provider of catalog) {
      for (const model of provider.models || []) {
        list.push({
          value: `${provider.providerKey}::${model.key}`,
          provider: provider.name,
          model: model.name || model.key,
          logo: provider.logo || '',
          isDefault: model.default === true,
          price: priceText(model),
        })
      }
    }
    options.value = list
    if (!list.some((item) => item.value === props.modelValue)) {
      const next = list.find((item) => item.isDefault)?.value || list[0]?.value || ''
      if (next) emit('update:modelValue', next)
    }
  } catch {
    options.value = []
  } finally {
    loading.value = false
  }
}

function update(value: string) {
  emit('update:modelValue', value)
}

onMounted(load)
</script>

<template>
  <el-select
    :model-value="modelValue"
    :loading="loading"
    :placeholder="placeholder"
    class="app-model"
    @update:model-value="update"
  >
    <template v-if="selected" #prefix>
      <img
        v-if="showLogo(selected)"
        class="app-model__logo"
        :src="selected.logo"
        alt=""
        @error="markFailed(selected.value)"
      />
      <span v-else class="app-model__logo app-model__logo--text">{{ selected.provider.slice(0, 1) }}</span>
    </template>
    <el-option
      v-for="item in options"
      :key="item.value"
      :label="`${item.provider} · ${item.model}`"
      :value="item.value"
    >
      <span class="app-model__row">
        <img
          v-if="showLogo(item)"
          class="app-model__logo"
          :src="item.logo"
          alt=""
          @error="markFailed(item.value)"
        />
        <span v-else class="app-model__logo app-model__logo--text">{{ item.provider.slice(0, 1) }}</span>
        <span class="app-model__name">{{ item.provider }} · {{ item.model }}</span>
        <span v-if="item.price" class="app-model__price">{{ item.price }}</span>
      </span>
    </el-option>
  </el-select>
</template>

<style scoped>
.app-model {
  width: 220px;
}

.app-model__row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.app-model__logo {
  flex: none;
  width: 18px;
  height: 18px;
  border-radius: 5px;
  object-fit: contain;
  background: var(--site-surface-soft, #f4f7fc);
}

.app-model__logo--text {
  display: inline-grid;
  place-items: center;
  font-size: 11px;
  font-weight: 600;
  color: var(--site-brand, #2f6bff);
  background: color-mix(in srgb, var(--site-brand, #2f6bff) 12%, var(--site-surface, #ffffff));
}

.app-model__name {
  margin-right: 12px;
}

.app-model__price {
  margin-left: auto;
  font-size: 12px;
  color: var(--site-muted);
}
</style>
