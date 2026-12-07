<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { clientBillingApi, type ClientPlan } from '@cs/api-sdk'
import { getToken } from '@cs/shared'
import { t } from '../utils/i18n'

// 价格套餐：展示站点配置的 C 端套餐，开通入口复用「我的 - 订阅与账单」。 
const router = useRouter()
const plans = ref<ClientPlan[]>([])
const loading = ref(false)

// 与后端计费单位保持一致（billing.defaultUnit）：对话按千 tokens 计，视频按秒计。
const quotaMeta: Record<string, { labelKey: string; unitKey: string }> = {
  chat: { labelKey: 'pricing.quotaChat', unitKey: 'pricing.unitKTokens' },
  embedding: { labelKey: 'pricing.quotaEmbedding', unitKey: 'pricing.unitKTokens' },
  rerank: { labelKey: 'pricing.quotaRerank', unitKey: 'pricing.unitKTokens' },
  image: { labelKey: 'pricing.quotaImage', unitKey: 'pricing.unitImage' },
  video: { labelKey: 'pricing.quotaVideo', unitKey: 'pricing.unitSecond' },
  audio: { labelKey: 'pricing.quotaAudio', unitKey: 'pricing.unitSecond' },
  tts: { labelKey: 'pricing.quotaTts', unitKey: 'pricing.unitKChar' },
  asr: { labelKey: 'pricing.quotaAsr', unitKey: 'pricing.unitMinute' },
  music: { labelKey: 'pricing.quotaMusic', unitKey: 'pricing.unitSong' },
  moderation: { labelKey: 'pricing.quotaModeration', unitKey: 'pricing.unitTimes' },
  credit: { labelKey: 'pricing.quotaCredit', unitKey: '' },
}

async function load() {
  loading.value = true
  try {
    plans.value = (await clientBillingApi.plans()).filter((plan) => plan.status !== 'disabled')
  } catch {
    plans.value = []
  } finally {
    loading.value = false
  }
}

function quotaText(quota: Record<string, number>): string[] {
  return Object.entries(quota || {})
    .filter(([, value]) => Number(value) > 0)
    .map(([key, value]) => {
      const meta = quotaMeta[key]
      const label = meta ? t(meta.labelKey) : key
      const unit = meta && meta.unitKey ? t(meta.unitKey) : ''
      const amount = Number.isInteger(value) ? String(value) : String(Number(value.toFixed(2)))
      return `${label} ${amount} ${unit}`.trim()
    })
}

function choose() {
  if (!getToken()) {
    router.push({ path: '/login', query: { redirect: '/recharge?tab=plans' } })
    return
  }
  router.push('/recharge?tab=plans')
}

onMounted(load)
</script>

<template>
  <div class="pricing-page">
    <header class="page-head">
      <h1>{{ t('pricing.title') }}</h1>
      <p>{{ t('pricing.subtitle') }}</p>
    </header>

    <div v-loading="loading" class="plans">
      <article v-for="plan in plans" :key="plan.code" class="plan">
        <h2>{{ plan.name }}</h2>
        <p class="desc">{{ plan.description || t('pricing.planFallbackDesc') }}</p>
        <div class="price">
          <span class="symbol">¥</span>
          <strong>{{ plan.price }}</strong>
          <span class="period">{{ t('pricing.period').replace('{days}', String(plan.periodDays)) }}</span>
        </div>
        <ul v-if="quotaText(plan.quota).length" class="quota">
          <li v-for="item in quotaText(plan.quota)" :key="item">{{ item }}</li>
        </ul>
        <ul v-if="plan.features?.length" class="features">
          <li v-for="feature in plan.features" :key="feature">{{ feature }}</li>
        </ul>
        <el-button type="primary" class="choose" @click="choose">{{ t('pricing.choose') }}</el-button>
      </article>

      <el-empty v-if="!loading && !plans.length" :description="t('pricing.empty')" :image-size="88" class="plans-empty" />
    </div>
  </div>
</template>

<style scoped>
.pricing-page {
  width: 100%;
}

.page-head {
  margin-bottom: 24px;
}

.page-head h1 {
  margin: 0;
  font-size: 26px;
  color: var(--site-ink, #0f172a);
}

.page-head p {
  margin: 8px 0 0;
  font-size: 13.5px;
  color: var(--site-muted, #536174);
}

.plans {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 16px;
}

.plans-empty {
  grid-column: 1 / -1;
}

.plan {
  display: flex;
  flex-direction: column;
  padding: 22px;
  border-radius: 16px;
  background: var(--site-surface, #ffffff);
  border: 1px solid var(--site-line, #e5e9f2);
}

.plan h2 {
  margin: 0;
  font-size: 17px;
  color: var(--site-ink, #0f172a);
}

.desc {
  margin: 6px 0 14px;
  font-size: 12.5px;
  color: var(--site-muted, #536174);
  min-height: 20px;
}

.price {
  display: flex;
  align-items: baseline;
  gap: 4px;
  margin-bottom: 16px;
  color: var(--site-brand, #2f6bff);
}

.price strong {
  font-size: 30px;
  line-height: 1;
}

.price .symbol {
  font-size: 16px;
}

.price .period {
  font-size: 12px;
  color: var(--site-muted, #536174);
}

.quota,
.features {
  margin: 0 0 14px;
  padding: 0;
  list-style: none;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.quota li {
  padding: 4px 10px;
  border-radius: 999px;
  font-size: 12px;
  background: color-mix(in srgb, var(--site-brand, #2f6bff) 12%, transparent);
  color: var(--site-brand, #2f6bff);
}

.features {
  flex-direction: column;
  gap: 6px;
  font-size: 12.5px;
  color: var(--site-muted, #536174);
}

.features li::before {
  content: '·';
  margin-right: 6px;
  color: var(--site-brand, #2f6bff);
}

.choose {
  margin-top: auto;
  width: 100%;
}
</style>
