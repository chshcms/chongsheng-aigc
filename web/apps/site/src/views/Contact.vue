<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { siteState } from '../utils/site'
import { t } from '../utils/i18n'

// 联系我们：展示后台配置的客服信息，未配置时提示联系平台。
const router = useRouter()
const siteName = computed(() => siteState.profile?.title || siteState.profile?.name || t('login.siteBadge'))

// 仅展示已配置的联系方式，空值不占位。
const items = computed(() => {
  const support = siteState.profile?.support
  if (!support) return []
  const list = [
    { label: t('contact.phone'), value: support.phone },
    { label: t('contact.email'), value: support.email },
    { label: t('contact.wechat'), value: support.wechat },
    { label: t('contact.qq'), value: support.qq },
    { label: t('contact.workTime'), value: support.workTime },
  ]
  return list.filter((item) => (item.value || '').trim() !== '')
})

// 客服微信二维码图片（可选）。
const qrCode = computed(() => (siteState.profile?.support?.wechatQr || '').trim())
</script>

<template>
  <div class="contact-page">
    <header class="page-head">
      <h1>{{ t('contact.title') }}</h1>
      <p>{{ t('contact.subtitle').replace('{site}', siteName) }}</p>
    </header>

    <section class="card">
      <h2>{{ t('contact.supportInfo') }}</h2>
      <ul v-if="items.length" class="contact-list">
        <li v-for="item in items" :key="item.label">
          <span class="label">{{ item.label }}</span>
          <span class="value">{{ item.value }}</span>
        </li>
      </ul>
      <div v-if="qrCode" class="qr-block">
        <img :src="qrCode" :alt="t('contact.qrAlt')" class="qr-image" />
        <span class="qr-tip">{{ t('contact.qrTip') }}</span>
      </div>
      <el-empty v-if="!items.length && !qrCode" :description="t('contact.empty')" :image-size="80" />
    </section>

    <section class="card">
      <h2>{{ t('contact.feedbackTitle') }}</h2>
      <p>{{ t('contact.feedbackDesc') }}</p>
      <el-button type="primary" @click="router.push('/feedback')">{{ t('contact.feedbackButton') }}</el-button>
    </section>
  </div>
</template>

<style scoped>
.contact-page {
  width: 100%;
  max-width: 780px;
}

.page-head {
  margin-bottom: 22px;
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

.card {
  padding: 20px 22px;
  margin-bottom: 14px;
  border-radius: 16px;
  background: var(--site-surface, #ffffff);
  border: 1px solid var(--site-line, #e5e9f2);
}

.card h2 {
  margin: 0 0 12px;
  font-size: 15.5px;
  color: var(--site-ink, #0f172a);
}

.card p {
  margin: 0 0 14px;
  font-size: 13.5px;
  line-height: 1.9;
  color: var(--site-muted, #536174);
}

.contact-list {
  margin: 0;
  padding: 0;
  list-style: none;
}

.contact-list li {
  display: flex;
  align-items: baseline;
  gap: 12px;
  padding: 10px 0;
  border-bottom: 1px dashed var(--site-line, #e5e9f2);
  font-size: 13.5px;
}

.contact-list li:last-child {
  border-bottom: none;
}

.contact-list .label {
  flex: 0 0 80px;
  color: var(--site-muted, #536174);
}

.contact-list .value {
  flex: 1;
  word-break: break-all;
  color: var(--site-ink, #0f172a);
}

.qr-block {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  margin-top: 16px;
}

.qr-image {
  width: 160px;
  height: 160px;
  padding: 6px;
  object-fit: contain;
  border-radius: 12px;
  border: 1px solid var(--site-line, #e5e9f2);
  background: #fff;
}

.qr-tip {
  font-size: 12.5px;
  color: var(--site-muted, #536174);
}
</style>
