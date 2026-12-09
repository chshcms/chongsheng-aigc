<script setup lang="ts">
import { ref } from 'vue'
import type { Component } from 'vue'
import { useRouter } from 'vue-router'
import { Headset, Microphone, PictureFilled, Sunny, VideoCamera } from '@element-plus/icons-vue'
import { getToken } from '@cs/shared'
import type { AppView } from '@cs/api-sdk'
import DecoPageGate from '../components/DecoPageGate.vue'
import { sitePluginApps } from '../utils/plugins'
import { t } from '../utils/i18n'

const iconMap: Record<string, Component> = { Sunny, PictureFilled, VideoCamera, Microphone, Headset }

const router = useRouter()
const apps = ref<AppView[]>([])
const loading = ref(false)

function iconOf(icon: string): Component | undefined {
  return iconMap[icon]
}

function isImageIcon(icon: string): boolean {
  return /^(https?:)?\/\//.test(icon) || icon.startsWith('/')
}

/** 应用封面优先级：租户自定义封面 → 平台总后台封面 → 空（回退默认图标）。 */
function coverOf(app: AppView): string {
  return app.install?.cover || app.cover || ''
}

// 统一应用入口：所有应用都进入 /app/<code>，由应用页按专属装修或内置界面承载。
function openApp(app: AppView) {
  const target = `/app/${app.code}`
  if (!getToken()) {
    router.push({ path: '/login', query: { redirect: target } })
    return
  }
  router.push(target)
}

async function loadApps() {
  loading.value = true
  try {
    // 每次进入应用列表都重新拉取，避免安装新应用后仍展示缓存里的旧列表。
    apps.value = await sitePluginApps(true)
  } catch {
    apps.value = []
  } finally {
    loading.value = false
  }
}

// 有装修内容时应用列表由装修渲染器负责加载，默认列表不渲染，避免重复请求。
async function onDecoLoaded(hasDecoration: boolean) {
  if (hasDecoration) return
  await loadApps()
}
</script>

<template>
  <DecoPageGate page-key="apps" @loaded="onDecoLoaded">
    <div>
      <section class="head">
        <div>
          <h2 class="page-title">{{ t('apps.title') }}</h2>
          <p class="page-sub">{{ t('apps.subtitle') }}</p>
        </div>
        <el-tag effect="plain">{{ t('apps.count').replace('{n}', String(apps.length)) }}</el-tag>
      </section>

      <section v-loading="loading" class="grid">
        <article v-for="app in apps" :key="app.id" class="card app-card">
          <div class="app-media">
            <img v-if="coverOf(app)" :src="coverOf(app)" :alt="app.name" />
            <template v-else>
              <img v-if="isImageIcon(app.icon)" class="app-media__icon" :src="app.icon" :alt="app.name" />
              <el-icon v-else-if="iconOf(app.icon)" class="app-icon__glyph">
                <component :is="iconOf(app.icon)" />
              </el-icon>
              <span v-else class="app-icon__letter">{{ app.name.slice(0, 1) }}</span>
            </template>
          </div>
          <div class="app-body">
            <h3>{{ app.name }}</h3>
            <p>{{ app.summary || app.description || t('apps.noIntro') }}</p>
            <div class="app-foot">
              <span class="app-category">{{ app.category || t('apps.categoryFallback') }}</span>
              <el-button type="primary" link @click="openApp(app)">{{ t('apps.use') }}</el-button>
            </div>
          </div>
        </article>
        <p v-if="!loading && !apps.length" class="empty">{{ t('apps.empty') }}</p>
      </section>
    </div>
  </DecoPageGate>
</template>

<style scoped>
.head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: 16px;
}

.grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
  min-height: 180px;
}

.app-card {
  display: flex;
  flex-direction: column;
  padding: 0;
  overflow: hidden;
}

/* 封面区：有封面图时铺满 16:9，无封面时居中展示默认图标。 */
.app-media {
  display: flex;
  align-items: center;
  justify-content: center;
  aspect-ratio: 16 / 9;
  background: linear-gradient(135deg, #eef3ff, #e3ecff);
  color: var(--site-brand);
  overflow: hidden;
}

.app-media > img:not(.app-media__icon) {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.app-media__icon {
  width: 46px;
  height: 46px;
  border-radius: 12px;
  object-fit: cover;
}

.app-icon__glyph {
  font-size: 26px;
}

.app-icon__letter {
  font-size: 22px;
  font-weight: 700;
}

.app-body {
  flex: 1;
  min-width: 0;
  padding: 14px 16px 16px;
}

.app-body h3 {
  margin: 0 0 6px;
  font-size: 15px;
}

.app-body p {
  margin: 0 0 12px;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--site-muted);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.app-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.app-category {
  font-size: 11.5px;
  color: var(--site-muted);
}

.empty {
  grid-column: 1 / -1;
  text-align: center;
  color: var(--site-muted);
  font-size: 12.5px;
  padding: 60px 0;
}

@media (max-width: 900px) {
  .grid {
    grid-template-columns: 1fr;
  }
}
</style>
