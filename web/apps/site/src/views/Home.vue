<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { getToken } from '@cs/shared'
import { Loading } from '@element-plus/icons-vue'
import { clientAiApi, clientNoticeApi, type AIAsset, type ClientNoticeView, type PublicPage } from '@cs/api-sdk'
import { fetchDecoratedPage, siteState, syncImmersive } from '../utils/site'
import { t } from '../utils/i18n'
import { siteTerminal } from '../utils/terminal'
import BlockRenderer from '../components/BlockRenderer.vue'
import PluginSlot from '../components/PluginSlot.vue'

const recent = ref<AIAsset[]>([])
const loggedIn = computed(() => Boolean(getToken()))
const page = ref<PublicPage | null>(null)
// 装修数据返回前只显示加载态，不渲染任何默认组件。
const loaded = ref(false)

// 首页弹窗公告：关闭后记录该通知 ID，避免同一访客重复弹出。
const POPUP_DISMISSED_KEY = 'cs-notice-popup-dismissed'
const popupNotice = ref<ClientNoticeView | null>(null)
const popupVisible = ref(false)

function dismissedPopupIds(): string[] {
  try {
    const raw = localStorage.getItem(POPUP_DISMISSED_KEY)
    const parsed = raw ? (JSON.parse(raw) as unknown) : []
    return Array.isArray(parsed) ? parsed.map((item) => String(item)) : []
  } catch {
    return []
  }
}

async function loadPopupNotice() {
  try {
    const notice = await clientNoticeApi.popup()
    if (!notice || notice.read || dismissedPopupIds().includes(notice.id)) return
    popupNotice.value = notice
    popupVisible.value = true
  } catch {
    // 无弹窗通知或接口异常时静默忽略，不影响首页。
  }
}

function closePopupNotice() {
  popupVisible.value = false
  const notice = popupNotice.value
  if (!notice) return
  try {
    const ids = dismissedPopupIds()
    if (!ids.includes(notice.id)) {
      ids.push(notice.id)
      localStorage.setItem(POPUP_DISMISSED_KEY, JSON.stringify(ids.slice(-50)))
    }
  } catch {
    // 隐私模式下无法记录，本次仍会正常关闭。
  }
  if (loggedIn.value) {
    clientNoticeApi.read(notice.id).catch(() => {
      // 已读回执失败不影响关闭。
    })
  }
}

// 按当前终端读取装修首页（含全局组件）；PC 未单独发布时回退到移动端版本。
async function loadPage() {
  page.value = await fetchDecoratedPage('home', siteTerminal.value)
  syncImmersive(page.value?.blocks)
  siteState.decoPending = false
  loaded.value = true
  // 没有装修内容时才获取最近作品资产
  if (!page.value) {
    try {
      const res = await clientAiApi.assets({ page: 1, pageSize: 6, kind: 'image' })
      recent.value = res.list
    } catch {
      recent.value = []
    }
  }
}

const features = computed(() => [
  { title: t('home.feature1Title'), desc: t('home.feature1Desc'), to: '/chat', action: t('home.feature1Action') },
  { title: t('home.feature2Title'), desc: t('home.feature2Desc'), to: '/image', action: t('home.feature2Action') },
  { title: t('home.feature3Title'), desc: t('home.feature3Desc'), to: '/me', action: t('home.feature3Action') },
])

watch(siteTerminal, loadPage)

onMounted(async () => {
  await loadPage()
  loadPopupNotice()
})
</script>

<template>
  <div>
    <el-dialog
      v-model="popupVisible"
      :title="popupNotice?.title"
      width="520px"
      align-center
      append-to-body
      class="notice-popup"
      @closed="closePopupNotice"
    >
      <p class="notice-popup__body">{{ popupNotice?.content }}</p>
      <template #footer>
        <el-button type="primary" @click="popupVisible = false">{{ t('notices.popupConfirm') }}</el-button>
      </template>
    </el-dialog>
    <div v-if="!loaded" class="deco-loading">
      <el-icon class="is-loading" :size="26"><Loading /></el-icon>
    </div>
    <template v-else>
      <PluginSlot name="home.top" />
      <BlockRenderer v-if="page" :blocks="page.blocks" :page-style="page.style" />
      <template v-else>
        <section class="hero">
          <div>
            <el-tag v-if="siteState.profile?.announcement" type="warning" effect="light" round>
              {{ siteState.profile.announcement }}
            </el-tag>
            <h1>{{ siteState.profile?.title || t('home.defaultTitle') }}</h1>
            <p>{{ siteState.profile?.description || t('home.defaultDesc') }}</p>
            <div class="hero-actions">
              <el-button type="primary" size="large" @click="$router.push(loggedIn ? '/chat' : '/login')">
                {{ loggedIn ? t('home.continueCreate') : t('home.freeStart') }}
              </el-button>
              <el-button size="large" @click="$router.push('/image')">{{ t('home.tryImage') }}</el-button>
            </div>
          </div>
          <div class="hero-art">
            <div class="orb orb-1" />
            <div class="orb orb-2" />
            <div class="hero-card">
              <span>AI CREATIVE SPACE</span>
              <strong>{{ siteState.profile?.name || t('home.brandFallback') }}</strong>
              <small>{{ t('home.brandTagline') }}</small>
            </div>
          </div>
        </section>

        <section class="features">
          <article v-for="item in features" :key="item.title" class="feature card">
            <h3>{{ item.title }}</h3>
            <p>{{ item.desc }}</p>
            <el-button link type="primary" @click="$router.push(loggedIn ? item.to : '/login')">
              {{ item.action }} →             
            </el-button>
          </article>
        </section>

        <section v-if="recent.length" class="recent">
          <div class="recent-head">
            <h3>{{ t('home.latestWorks') }}</h3>
            <el-button link type="primary" @click="$router.push('/me')">{{ t('home.viewAll') }}</el-button>
          </div>
          <div class="gallery">
            <div v-for="asset in recent" :key="asset.id" class="thumb">
              <img :src="asset.thumbUrl || asset.url" :alt="t('me.workAlt')" />
            </div>
          </div>
        </section>
      </template>
    </template>
  </div>
</template>

<style scoped>
.notice-popup__body {
  margin: 0;
  max-height: 56vh;
  overflow-y: auto;
  font-size: 13.5px;
  line-height: 1.8;
  white-space: pre-wrap;
  word-break: break-word;
  color: var(--el-text-color-regular);
}

.hero {
  display: grid;
  grid-template-columns: minmax(0, 1.2fr) minmax(280px, 0.8fr);
  gap: 32px;
  align-items: center;
  padding: 44px 42px;
  border-radius: 24px;
  background: linear-gradient(135deg, #0d1624 0%, #16253c 55%, #1f3b6b 100%);
  color: #fff;
  overflow: hidden;
}

.hero h1 {
  margin: 18px 0 12px;
  font-size: 42px;
  line-height: 1.15;
  letter-spacing: -0.02em;
}

.hero p {
  max-width: 520px;
  margin: 0 0 26px;
  color: var(--site-muted);
  line-height: 1.7;
}

.hero-actions {
  display: flex;
  gap: 12px;
}

.hero-art {
  position: relative;
  min-height: 240px;
}

.orb {
  position: absolute;
  border-radius: 999px;
  filter: blur(2px);
  opacity: 0.75;
}

.orb-1 {
  width: 190px;
  height: 190px;
  right: 0;
  top: 0;
  background: radial-gradient(circle at 30% 30%, var(--site-brand), transparent 65%);
}

.orb-2 {
  width: 140px;
  height: 140px;
  left: 12px;
  bottom: 0;
  background: radial-gradient(circle at 50% 50%, #8b5cf6, transparent 65%);
}

.hero-card {
  position: relative;
  z-index: 2;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 22px;
  border-radius: 18px;
  background: rgba(255, 255, 255, 0.08);
  border: 1px solid rgba(255, 255, 255, 0.16);
  backdrop-filter: blur(10px);
}

.hero-card span {
  font-size: 11px;
  letter-spacing: 0.14em;
  color: var(--site-muted);
}

.hero-card strong {
  font-size: 22px;
}

.hero-card small {
  color: var(--site-muted);
  line-height: 1.6;
}

.features {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
  margin-top: 20px;
}

.feature h3 {
  margin: 0 0 8px;
  font-size: 16px;
}

.feature p {
  margin: 0 0 12px;
  color: var(--site-muted);
  font-size: 13px;
  line-height: 1.6;
}

.recent {
  margin-top: 28px;
}

.recent-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.recent-head h3 {
  margin: 0;
}

.gallery {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 10px;
}

.thumb {
  aspect-ratio: 1;
  border-radius: 12px;
  overflow: hidden;
  background: #e9eef7;
}

.thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

@media (max-width: 900px) {
  .hero,
  .features {
    grid-template-columns: 1fr;
  }

  .hero h1 {
    font-size: 32px;
  }

  .gallery {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}
</style>
