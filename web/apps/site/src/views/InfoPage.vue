<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { siteState } from '../utils/site'
import { t } from '../utils/i18n'

// 关于我们：静态内容页。
interface Section {
  heading?: string
  text?: string
  items?: string[]
}

interface InfoContent {
  title: string
  intro: string
  sections: Section[]
}

const route = useRoute()

const pages = computed<Record<string, InfoContent>>(() => ({
  '/about': {
    title: t('info.aboutTitle'),
    intro: '',
    sections: [
      { heading: t('info.whatWeDo'), text: t('info.whatWeDoText') },
      { heading: t('info.principles'), text: t('info.principlesText') },
    ],
  },
}))

const page = computed<InfoContent>(() => pages.value[String(route.path)] || pages.value['/about'])
const siteName = computed(() => siteState.profile?.title || siteState.profile?.name || t('login.siteBadge'))
const intro = computed(() =>
  String(route.path) === '/about' ? t('info.aboutIntro').replace('{site}', siteName.value) : page.value.intro,
)
</script>

<template>
  <div class="info-page">
    <header class="page-head">
      <h1>{{ page.title }}</h1>
      <p v-if="intro">{{ intro }}</p>
    </header>

    <section v-for="(section, index) in page.sections" :key="index" class="card">
      <h2 v-if="section.heading">{{ section.heading }}</h2>
      <p v-if="section.text">{{ section.text }}</p>
      <ul v-if="section.items?.length">
        <li v-for="item in section.items" :key="item">{{ item }}</li>
      </ul>
    </section>
  </div>
</template>

<style scoped>
.info-page {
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
  margin: 0 0 8px;
  font-size: 15.5px;
  color: var(--site-ink, #0f172a);
}

.card p {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.9;
  color: var(--site-muted, #536174);
}

.card ul {
  margin: 0;
  padding-left: 18px;
  font-size: 13.5px;
  line-height: 2;
  color: var(--site-muted, #536174);
}
</style>
