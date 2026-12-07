<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import type { SiteAgreement } from '@cs/api-sdk'
import { t } from '../utils/i18n'
import { siteState } from '../utils/site'

// 用户协议与隐私政策同意：登录、注册、弹窗共用，点击协议名称在新标签页查看全文。
const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const router = useRouter()

// 登录注册页固定只展示内置的两份协议，路由固定 /agreements/terms。 agreements/privacy，
// 标题取站点配置（未配置时用内置文案）。其他自定义协议只在协议阅读页通过标签查看。
const items = computed<SiteAgreement[]>(() => {
  const list = siteState.profile?.agreements || []
  const find = (key: string) => list.find((item) => item.key === key)
  return [
    find('terms') || { key: 'terms', title: t('legal.termsTitle'), content: t('legal.termsBody') },
    find('privacy') || { key: 'privacy', title: t('legal.privacyTitle'), content: t('legal.privacyBody') },
  ]
})

function agreementHref(item: SiteAgreement): string {
  return router.resolve({ name: 'agreement', params: { key: item.key || 'terms' } }).href
}

function toggle(value: unknown) {
  emit('update:modelValue', Boolean(value))
}
</script>

<template>
  <div class="agree">
    <el-checkbox :model-value="props.modelValue" @update:model-value="toggle">
      {{ t('login.agree') }}
    </el-checkbox>
    <span class="agree-links">
      <template v-for="(item, index) in items" :key="item.key || index">
        <span v-if="index > 0" class="sep">
          {{ index === items.length - 1 ? t('login.and') : t('login.sep') }}
        </span>
        <a :href="agreementHref(item)" target="_blank" rel="noopener">《{{ item.title }}》</a>
      </template>
    </span>
  </div>
</template>

<style scoped>
.agree {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 6px;
  margin: 6px 0 12px;
  font-size: 12.5px;
  color: var(--site-muted, #64748b);
}

.agree-links {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 2px;
}

.agree-links .sep {
  color: var(--site-muted, #64748b);
}

.agree-links a {
  color: var(--site-brand, #2f6bff);
  cursor: pointer;
}

.agree-links a:hover {
  text-decoration: underline;
}
</style>
