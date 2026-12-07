<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { siteState } from '../utils/site'
import { t } from '../utils/i18n'

// 帮助中心：使用指式 + 后台配置的常见问题。 
const router = useRouter()
const faqs = computed(() => siteState.profile?.faqs || [])

const guides = computed(() => [
  { title: t('help.guide1Title'), text: t('help.guide1Text'), path: '/image', action: t('help.guide1Action') },
  { title: t('help.guide2Title'), text: t('help.guide2Text'), path: '/recharge', action: t('help.guide2Action') },
  { title: t('help.guide3Title'), text: t('help.guide3Text'), path: '/assets', action: t('help.guide3Action') },
  { title: t('help.guide4Title'), text: t('help.guide4Text'), path: '/pricing', action: t('help.guide4Action') },
  { title: t('help.guide5Title'), text: t('help.guide5Text'), path: '/feedback', action: t('help.guide5Action') },
  { title: t('help.guide6Title'), text: t('help.guide6Text'), path: '/contact', action: t('help.guide6Action') },
])
</script>

<template>
  <div class="help-page">
    <header class="page-head">
      <h1>{{ t('help.title') }}</h1>
      <p>{{ t('help.subtitle') }}</p>
    </header>

    <section class="card">
      <h2>{{ t('help.guidesTitle') }}</h2>
      <div class="guide-grid">
        <article v-for="item in guides" :key="item.title" class="guide">
          <h3>{{ item.title }}</h3>
          <p>{{ item.text }}</p>
          <el-button text type="primary" @click="router.push(item.path)">{{ item.action }}</el-button>
        </article>
      </div>
    </section>

    <section class="card">
      <h2>{{ t('help.faqTitle') }}</h2>
      <el-collapse v-if="faqs.length" class="faq-collapse">
        <el-collapse-item v-for="(item, index) in faqs" :key="index" :title="item.question" :name="String(index)">
          <p class="answer">{{ item.answer || t('help.answerFallback') }}</p>
        </el-collapse-item>
      </el-collapse>
      <el-empty v-else :description="t('help.faqEmpty')" :image-size="80">
        <el-button type="primary" @click="router.push('/contact')">{{ t('contact.title') }}</el-button>
      </el-empty>
    </section>
  </div>
</template>

<style scoped>
.help-page {
  width: 100%;
  max-width: 960px;
}

.page-head h1 {
  margin: 0;
  font-size: 26px;
  color: var(--site-ink, #0f172a);
}

.page-head p {
  margin: 8px 0 18px;
  font-size: 13.5px;
  color: var(--site-muted, #536174);
}

.card {
  padding: 20px 22px;
  margin-bottom: 14px;
  border-radius: 16px;
  background: var(--site-surface, #fff);
  border: 1px solid var(--site-line, #e5e9f2);
}

.card h2 {
  margin: 0 0 14px;
  font-size: 16px;
  color: var(--site-ink, #0f172a);
}

.guide-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 12px;
}

.guide {
  padding: 14px 16px;
  border-radius: 12px;
  border: 1px solid var(--site-line, #e5e9f2);
  background: var(--site-surface-soft, #f6f8fc);
}

.guide h3 {
  margin: 0 0 6px;
  font-size: 14px;
  color: var(--site-ink, #0f172a);
}

.guide p {
  margin: 0 0 8px;
  font-size: 12.5px;
  line-height: 1.7;
  color: var(--site-muted, #536174);
}

.faq-collapse {
  border: none;
  --el-collapse-border-color: var(--site-line, #e5e9f2);
}

.faq-collapse:last-child {
  --el-collapse-border-color: transparent;
}

.answer {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.9;
  white-space: pre-wrap;
  color: var(--site-ink, #0f172a);
}
</style>
