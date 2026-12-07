<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { clientAuthApi, type ClientInviteSummary } from '@cs/api-sdk'
import { siteState } from '../utils/site'
import { t } from '../utils/i18n'

// 邀请有礼：专属邀请链接带邀请码，好友通过链接注册后双方获得钱包奖励。
const router = useRouter()
const summary = ref<ClientInviteSummary | null>(null)
const loading = ref(false)

const profileInvite = computed(() => siteState.profile?.invite)
const enabled = computed(() => summary.value?.enabled ?? profileInvite.value?.enabled ?? false)
const inviterReward = computed(() => summary.value?.inviterReward ?? profileInvite.value?.inviterReward ?? 0)
const inviteeReward = computed(() => summary.value?.inviteeReward ?? profileInvite.value?.inviteeReward ?? 0)
const rule = computed(() => summary.value?.rule || profileInvite.value?.rule || '')
const inviteCode = computed(() => summary.value?.code || '')
const siteName = computed(() => siteState.profile?.title || siteState.profile?.name || t('login.siteBadge'))
const inviteLink = computed(() =>
  inviteCode.value
    ? `${window.location.origin}/?invite=${encodeURIComponent(inviteCode.value)}`
    : '',
)

async function loadSummary() {
  if (!siteState.user) return
  loading.value = true
  try {
    summary.value = await clientAuthApi.inviteSummary()
  } catch {
    summary.value = null
  } finally {
    loading.value = false
  }
}

onMounted(loadSummary)

function money(value: number): string {
  return `¥${(Number(value) || 0).toFixed(2)}`
}

async function copyText(text: string) {
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success(t('invite.msgCopied'))
    return
  } catch {
    // 面 HTTPS 环境下浏览器不提例 Clipboard API，降级到临时文本框复制。
  }
  if (legacyCopy(text)) {
    ElMessage.success(t('invite.msgCopied'))
    return
  }
  ElMessage.info(t('invite.msgManualCopy').replace('{link}', text))
}

// 兜底复制：部列 http 域名或旧浏览器不支持 navigator.clipboard。
function legacyCopy(text: string): boolean {
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.top = '-1000px'
  area.style.opacity = '0'
  document.body.appendChild(area)
  try {
    area.select()
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    area.remove()
  }
}

function copyLink() {
  if (inviteLink.value) copyText(inviteLink.value)
}

function copyCode() {
  if (inviteCode.value) copyText(inviteCode.value)
}

function goLogin() {
  router.push({ path: '/login', query: { mode: 'register', redirect: '/invite' } })
}
</script>

<template>
  <div v-loading="loading" class="invite-page">
    <header class="page-head">
      <h1>{{ t('invite.title') }}</h1>
      <p>{{ t('invite.subtitle').replace('{site}', siteName) }}</p>
    </header>

    <el-alert v-if="!enabled" type="info" :closable="false" show-icon :title="t('invite.disabled')" />

    <section v-if="!siteState.user" class="card">
      <p class="login-tip">{{ t('invite.needLogin') }}</p>
      <el-button type="primary" @click="goLogin">{{ t('invite.goLogin') }}</el-button>
    </section>

    <template v-else>
      <section class="card">
        <h2>{{ t('invite.myLink') }}</h2>
        <div class="link-row">
          <el-input :model-value="inviteLink" readonly />
          <el-button type="primary" :disabled="!inviteLink" @click="copyLink">{{ t('invite.copyLink') }}</el-button>
        </div>
        <div class="code-row">
          <span class="code-label">{{ t('invite.codeLabel') }}</span>
          <span class="code-value">{{ inviteCode || '-' }}</span>
          <el-button link type="primary" :disabled="!inviteCode" @click="copyCode">{{ t('invite.copyLink') }}</el-button>
        </div>
        <p class="tip">{{ t('invite.tip') }}</p>
      </section>

      <section class="stats">
        <div class="stat-card">
          <span class="stat-label">{{ t('invite.invited') }}</span>
          <strong>{{ summary?.invitedCount ?? 0 }}{{ t('invite.invitedUnit') }}</strong>
        </div>
        <div class="stat-card">
          <span class="stat-label">{{ t('invite.earned') }}</span>
          <strong>{{ money(summary?.totalReward ?? 0) }}</strong>
        </div>
      </section>

      <section class="card">
        <h2>{{ t('invite.rewardTitle') }}</h2>
        <div class="reward-row">
          <div class="reward-item">
            <span>{{ t('invite.inviterReward') }}</span>
            <strong>{{ money(inviterReward) }}</strong>
          </div>
          <div class="reward-item">
            <span>{{ t('invite.inviteeReward') }}</span>
            <strong>{{ money(inviteeReward) }}</strong>
          </div>
        </div>
        <p class="tip">{{ t('invite.rewardAfterRegister') }}</p>
        <template v-if="rule">
          <h3>{{ t('invite.ruleTitle') }}</h3>
          <p class="rule">{{ rule }}</p>
        </template>
      </section>
    </template>

    <section class="card">
      <h2>{{ t('invite.howTitle') }}</h2>
      <ol class="steps">
        <li>{{ t('invite.step1') }}</li>
        <li>{{ t('invite.step2') }}</li>
        <li>{{ t('invite.step3') }}</li>
      </ol>
    </section>
  </div>
</template>

<style scoped>
.invite-page {
  width: 100%;
  max-width: 760px;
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
  padding: 22px;
  margin-bottom: 16px;
  border-radius: 16px;
  background: var(--site-surface, #ffffff);
  border: 1px solid var(--site-line, #e5e9f2);
}

.card h2 {
  margin: 0 0 14px;
  font-size: 16px;
  color: var(--site-ink, #0f172a);
}

.card h3 {
  margin: 18px 0 8px;
  font-size: 14px;
  color: var(--site-ink, #0f172a);
}

.link-row {
  display: flex;
  gap: 10px;
}

.code-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 12px;
  font-size: 13px;
  color: var(--site-muted, #536174);
}

.code-label {
  font-size: 12px;
}

.code-value {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-weight: 600;
  letter-spacing: 0.08em;
  color: var(--site-ink, #0f172a);
}

.tip {
  margin: 10px 0 0;
  font-size: 12px;
  color: var(--site-muted, #536174);
}

.login-tip {
  margin: 0 0 14px;
  font-size: 13.5px;
  color: var(--site-muted, #536174);
}

.stats {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
  margin-bottom: 16px;
}

.stat-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 18px 22px;
  border-radius: 16px;
  background: var(--site-surface, #ffffff);
  border: 1px solid var(--site-line, #e5e9f2);
}

.stat-label {
  font-size: 12.5px;
  color: var(--site-muted, #536174);
}

.stat-card strong {
  font-size: 22px;
  color: var(--site-ink, #0f172a);
}

.reward-row {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
}

.reward-item {
  flex: 1 1 200px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 16px;
  border-radius: 12px;
  background: var(--site-bg, #f6f8fc);
  font-size: 13px;
  color: var(--site-muted, #536174);
}

.reward-item strong {
  font-size: 18px;
  color: var(--site-ink, #0f172a);
}

.rule {
  margin: 0;
  font-size: 13px;
  line-height: 1.8;
  white-space: pre-wrap;
  color: var(--site-muted, #536174);
}

.steps {
  margin: 0;
  padding-left: 18px;
  font-size: 13px;
  line-height: 2;
  color: var(--site-muted, #536174);
}
</style>
