<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { SiteAgreement } from '@cs/api-sdk'
import { t } from '../utils/i18n'
import { siteState } from '../utils/site'

// 协议阅读页：登录注册页的协议在新标签页打开，顶部可切换查看全部协议
const route = useRoute()
const router = useRouter()

// 充值协议默认正文：后台未填写时展示，保证充值页的协议链接可直接阅读
const PAYMENT_DEFAULT = computed(() => t('legal.paymentBody'))

// 站点后台配置的协议列表优先；未配置或缺少内置协议时补充，保证固定链接可访问
const agreements = computed<SiteAgreement[]>(() => {
  const list = (siteState.profile?.agreements || []).map((item) => ({ ...item }))
  if (!list.some((item) => item.key === 'terms' || /用户协议|服务协议|terms/i.test(item.title))) {
    list.push({ key: 'terms', title: t('legal.termsTitle'), content: t('legal.termsBody') })
  }
  if (!list.some((item) => item.key === 'privacy' || /隐私政策|privacy/i.test(item.title))) {
    list.push({ key: 'privacy', title: t('legal.privacyTitle'), content: t('legal.privacyBody') })
  }
  // 内置充值协议：后台未填写正文时展示默认条款，保证充值页协议链接可读
  const payment = list.find((item) => item.key === 'payment')
  if (!payment) {
    list.push({ key: 'payment', title: t('legal.paymentTitle'), content: PAYMENT_DEFAULT.value })
  } else if (!payment.content.trim()) {
    payment.content = PAYMENT_DEFAULT.value
  }
  return list
})

const activeKey = computed(() => String(route.params.key || ''))

const agreement = computed<SiteAgreement | null>(
  () => agreements.value.find((item) => item.key === activeKey.value) || null,
)

const lines = computed(() =>
  (agreement.value?.content || '')
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean),
)

function select(item: SiteAgreement) {
  if (item.key === activeKey.value) return
  router.replace({ name: 'agreement', params: { key: item.key } })
}

function back() {
  if (window.history.length > 1) router.back()
  else router.push('/')
}
</script>

<template>
  <div class="agreement-page">
    <div class="card">
      <div class="head">
        <h1>{{ agreement ? agreement.title : t('login.agreementEmpty') }}</h1>
        <el-button text @click="back">{{ t('login.back') }}</el-button>
      </div>

      <div v-if="agreements.length" class="tabs">
        <button
          v-for="item in agreements"
          :key="item.key"
          class="tab"
          :class="{ active: item.key === activeKey }"
          type="button"
          @click="select(item)"
        >
          {{ item.title }}
        </button>
      </div>

      <div v-if="lines.length" class="body">
        <p v-for="(line, index) in lines" :key="index">{{ line }}</p>
      </div>
      <el-empty v-else :description="t('login.agreementEmpty')" :image-size="80" />
    </div>
  </div>
</template>

<style scoped>
.agreement-page {
  width: 100%;
  margin: 0 auto;
  padding: 24px 0;
  display: flex;
  flex-direction: column;
  /* 卡片高度跟随视口：内容少时也保持大画布，内容多时在卡片内滚*/
  min-height: calc(100vh - 170px);
}

.card {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-height: 0;
  padding: 28px 36px 32px;
  border-radius: 16px;
  background: var(--site-surface, #ffffff);
  border: 1px solid var(--site-line, #e5e9f2);
}

.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 16px;
}

.head h1 {
  margin: 0;
  font-size: 22px;
  color: var(--site-ink, #0f172a);
}

.tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding-bottom: 14px;
  margin-bottom: 18px;
  border-bottom: 1px solid var(--site-line, #e5e9f2);
}

.tab {
  padding: 7px 16px;
  border-radius: 999px;
  border: 1px solid var(--site-line, #e5e9f2);
  background: transparent;
  color: var(--site-muted, #536174);
  font-size: 13px;
  cursor: pointer;
  transition: all 0.18s ease;
}

.tab:hover {
  color: var(--site-brand, #2f6bff);
  border-color: var(--site-brand, #2f6bff);
}

.tab.active {
  color: #ffffff;
  background: var(--site-brand, #2f6bff);
  border-color: var(--site-brand, #2f6bff);
}

.body {
  flex: 1;
  min-height: 320px;
  overflow-y: auto;
  padding-right: 6px;
  font-size: 14px;
  line-height: 1.9;
  color: var(--site-muted, #536174);
}

.body p {
  margin: 0 0 12px;
  white-space: pre-wrap;
}
</style>
