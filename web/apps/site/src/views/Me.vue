<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { clearAuth } from '@cs/shared'
import DecoPageGate from '../components/DecoPageGate.vue'
import { locale, t } from '../utils/i18n'
import {
  clientAiApi,
  clientAuthApi,
  clientBillingApi,
  clientUserApi,
  type AITask,
  type BillingUsage,
  type ClientBillingConfig,
  type ClientBillingSummary,
  type ClientLedger,
  type ClientOrder,
  type ClientPlan,
  type EndUserView,
  type UserFavorite,
  type UserFeedback,
} from '@cs/api-sdk'

const router = useRouter()
const route = useRoute()
const profile = ref<EndUserView | null>(null)
const billing = ref<ClientBillingSummary | null>(null)
const clientConfig = ref<ClientBillingConfig | null>(null)
const clientPlans = ref<ClientPlan[]>([])
const ledger = ref<ClientLedger[]>([])
const tasks = ref<AITask[]>([])
const usages = ref<BillingUsage[]>([])
const loading = ref(false)
const buying = ref(false)
// 资产已拆到独立页面（/assets），个人中心不再内嵌资产页签。
const tab = ref<'tasks' | 'usage' | 'billing' | 'favorites' | 'feedback'>('tasks')
const pager = reactive({ page: 1, pageSize: 12, total: 0 })
const ledgerPager = reactive({ page: 1, pageSize: 10, total: 0 })
const favorites = ref<UserFavorite[]>([])
const feedbacks = ref<UserFeedback[]>([])
const feedbackVisible = ref(false)
const feedbackForm = reactive({ content: '', contact: '' })

const ledgerTypeKeys: Record<string, string> = {
  recharge: 'me.ledger.recharge',
  consume: 'me.ledger.consume',
  refund: 'me.ledger.refund',
  grant: 'me.ledger.grant',
}

const isIndependent = computed(() => billing.value?.mode === 'independent')

const capabilityKeys: Record<string, string> = {
  chat: 'me.cap.chat',
  image: 'me.cap.image',
  video: 'me.cap.video',
  tts: 'me.cap.tts',
  asr: 'me.cap.asr',
  music: 'me.cap.music',
  embedding: 'me.cap.embedding',
  rerank: 'me.cap.rerank',
}

function capabilityLabel(capability: string) {
  const key = capabilityKeys[capability]
  return key ? t(key) : capability
}

function ledgerTypeLabel(type: string) {
  const key = ledgerTypeKeys[type]
  return key ? t(key) : type
}

/** 日期/时间按当前语言格式化。 */
function dateLocale() {
  return locale.value === 'en' ? 'en-US' : 'zh-CN'
}

function quotaPercent(used: number, limit: number) {
  if (!limit) return 0
  return Math.min(100, Math.round((used / limit) * 100))
}

async function loadProfile() {
  try {
    profile.value = await clientAuthApi.profile()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('me.msgLoadProfileFail'))
  }
}

async function loadBilling() {
  try {
    billing.value = await clientBillingApi.summary()
  } catch {
    billing.value = null
  }
}

async function loadClientBilling() {
  try {
    const [cfg, plans] = await Promise.all([clientBillingApi.config(), clientBillingApi.plans()])
    clientConfig.value = cfg
    clientPlans.value = plans
  } catch {
    clientConfig.value = null
    clientPlans.value = []
  }
}

async function loadLedger() {
  if (!isIndependent.value) return
  const res = await clientBillingApi.ledger({ page: ledgerPager.page, pageSize: ledgerPager.pageSize })
  ledger.value = res.list
  ledgerPager.total = res.total
}

async function refreshBilling() {
  await loadBilling()
  await loadLedger()
}

async function buyPlan(plan: ClientPlan) {
  buying.value = true
  try {
    const order: ClientOrder = await clientBillingApi.createOrder({ kind: 'subscription', planCode: plan.code })
    if (order.status === 'paid') ElMessage.success(t('me.msgMemberActivated'))
    else ElMessage.success(t('me.msgOrderSubmitted'))
    await refreshBilling()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('me.msgOrderFail'))
  } finally {
    buying.value = false
  }
}

async function loadTasks() {
  loading.value = true
  try {
    const res = await clientAiApi.tasks({ page: pager.page, pageSize: pager.pageSize })
    tasks.value = res.list
    pager.total = res.total
  } finally {
    loading.value = false
  }
}

async function changeTab(value: 'tasks' | 'usage' | 'billing' | 'favorites' | 'feedback') {
  tab.value = value
  pager.page = 1
  pager.total = 0
  clientUserApi.track('me_tab', 'me', { tab: value })
  await reload()
}

async function loadUsage() {
  loading.value = true
  try {
    const res = await clientBillingApi.usage({ page: pager.page, pageSize: pager.pageSize })
    usages.value = res.list
    pager.total = res.total
  } finally {
    loading.value = false
  }
}

async function loadFavorites() {
  loading.value = true
  try {
    favorites.value = await clientUserApi.favorites()
  } finally {
    loading.value = false
  }
}

async function loadFeedbacks() {
  loading.value = true
  try {
    feedbacks.value = await clientUserApi.feedbacks()
  } finally {
    loading.value = false
  }
}

async function removeFavorite(item: UserFavorite) {
  try {
    await clientUserApi.removeFavorite(item.id)
    favorites.value = favorites.value.filter((row) => row.id !== item.id)
    ElMessage.success(t('me.msgUnfavorited'))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('me.msgUnfavoriteFail'))
  }
}

function metaValue(item: UserFavorite, key: string): string {
  const value = item.meta?.[key]
  return value === undefined || value === null ? '' : String(value)
}

function openFavorite(item: UserFavorite) {
  const url = metaValue(item, 'url')
  if (url) window.open(url, '_blank', 'noopener')
}

async function submitFeedback() {
  if (!feedbackForm.content.trim()) {
    ElMessage.warning(t('me.msgFeedbackRequired'))
    return
  }
  try {
    await clientUserApi.createFeedback({
      content: feedbackForm.content.trim(),
      contact: feedbackForm.contact.trim(),
      page: 'me',
    })
    feedbackForm.content = ''
    feedbackVisible.value = false
    ElMessage.success(t('me.msgFeedbackSubmitted'))
    await loadFeedbacks()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('me.msgSubmitFail'))
  }
}

async function reload() {
  if (tab.value === 'tasks') await loadTasks()
  else if (tab.value === 'billing') await loadLedger()
  else if (tab.value === 'favorites') await loadFavorites()
  else if (tab.value === 'feedback') await loadFeedbacks()
  else await loadUsage()
}

function logout() {
  clientAuthApi
    .logout()
    .catch(() => undefined)
    .finally(() => {
      clearAuth()
      router.push('/login')
    })
}

// 支持通过 ?tab=billing 直达页签（会员、订单入口复用本页）。
// 用户信息组件就在本页时，跳转只是 query 变化，组件不会重新挂载，需要监听路由。
const TABS = ['tasks', 'usage', 'billing', 'favorites', 'feedback'] as const

function applyRouteQuery() {
  const target = String(route.query.tab || '')
  // 资产已拆为独立页面：兼容旧链接/me?tab=assets，直接跳到资产页。
  if (target === 'assets') {
    router.replace('/assets')
    return
  }
  if ((TABS as readonly string[]).includes(target)) tab.value = target as typeof tab.value
}

watch(
  () => route.fullPath,
  () => {
    if (route.path === '/me') applyRouteQuery()
  },
)

// 有装修内容时默认个人中心不渲染，也就不再请求原页面数据接口，避免无意义的请求。
async function onDecoLoaded(hasDecoration: boolean) {
  if (hasDecoration) return
  await loadProfile()
  await loadBilling()
  await loadClientBilling()
  await loadLedger()
  await loadTasks()
}

onMounted(() => {
  applyRouteQuery()
})
</script>

<template>
  <div>
    <DecoPageGate page-key="me" @loaded="onDecoLoaded">
      <section class="profile card">
        <el-avatar :size="64" :src="profile?.avatar">
          {{ profile?.nickname?.slice(0, 1) || 'U' }}
        </el-avatar>
        <div class="meta">
          <h2>{{ profile?.nickname || t('me.user') }}</h2>
          <p>{{ profile?.phone || profile?.email || t('me.unboundAccount') }}</p>
          <el-tag size="small" effect="plain">{{ t('me.memberLevel').replace('{level}', String(profile?.level || 'member')) }}</el-tag>
        </div>
        <el-button @click="router.push('/assets')">{{ t('me.assets') }}</el-button>
        <el-button @click="logout">{{ t('me.logout') }}</el-button>
      </section>

      <section v-if="billing" class="quota card">
        <div class="quota-head">
          <div>
            <h3>{{ billing.subscription?.planName || t('me.freePlan') }}</h3>
            <p v-if="billing.subscription?.expireAt">
              {{
                t('me.validUntil').replace(
                  '{date}',
                  new Date(billing.subscription.expireAt).toLocaleDateString(dateLocale()),
                )
              }}
            </p>
            <p v-else>{{ t('me.longTermValid') }}</p>
          </div>
          <div class="month">
            <strong>{{ billing.month.requests }}</strong>
            <span>{{ t('me.monthCalls') }}</span>
          </div>
        </div>
        <div v-if="billing.subscription?.quota.length" class="quota-list">
          <div v-for="item in billing.subscription.quota" :key="item.capability" class="quota-item">
            <div class="quota-row">
              <span>{{ capabilityLabel(item.capability) }}</span>
              <span>{{ item.used }} / {{ item.limit }} {{ item.unit }}</span>
            </div>
            <el-progress
              :percentage="quotaPercent(item.used, item.limit)"
              :stroke-width="6"
              :show-text="false"
            />
            <small>{{ t('me.quotaRemaining').replace('{n}', String(item.remaining)).replace('{unit}', item.unit) }}</small>
          </div>
        </div>
        <p v-else class="quota-empty">{{ t('me.noQuota') }}</p>
      </section>

      <section v-if="isIndependent" class="wallet card">
        <div class="wallet-main">
          <span>{{ t('me.walletBalance') }}</span>
          <strong>¥{{ (billing?.wallet?.balance ?? 0).toFixed(2) }}</strong>
          <small>
            {{ t('me.totalRecharge') }} ¥{{ (billing?.wallet?.totalRecharge ?? 0).toFixed(2) }} ·
            {{ t('me.totalSpend') }} ¥{{ (billing?.wallet?.totalSpend ?? 0).toFixed(2) }}
          </small>
        </div>
        <div class="wallet-actions">
          <el-button v-if="clientConfig?.allowRecharge !== false" type="primary" @click="router.push('/recharge')">
            {{ t('me.recharge') }}
          </el-button>
          <el-button @click="router.push('/recharge?tab=redeem')">{{ t('me.redeemCode') }}</el-button>
        </div>
      </section>

      <section v-if="isIndependent && clientPlans.length" class="plans card">
        <div class="plans-head">
          <h3>{{ t('me.plans') }}</h3>
          <p>{{ t('me.plansHint') }}</p>
        </div>
        <div class="plan-grid">
          <div
            v-for="plan in clientPlans"
            :key="plan.id"
            class="plan-item"
            :class="{ current: billing?.subscription?.planCode === plan.code }"
          >
            <div class="plan-top">
              <strong>{{ plan.name }}</strong>
              <span v-if="billing?.subscription?.planCode === plan.code" class="current-tag">{{ t('me.current') }}</span>
            </div>
            <div class="plan-price">
              <b>¥{{ plan.price }}</b>
              <small>/ {{ plan.periodDays }} {{ t('me.days') }}</small>
            </div>
            <p class="plan-desc">{{ plan.description || t('me.planFallbackDesc') }}</p>
            <ul v-if="plan.features.length" class="plan-features">
              <li v-for="(feature, idx) in plan.features" :key="idx">{{ feature }}</li>
            </ul>
            <el-button type="primary" plain :loading="buying" @click="buyPlan(plan)">
              {{ plan.price > 0 ? t('me.buyNow') : t('me.freeActivate') }}
            </el-button>
          </div>
        </div>
      </section>

      <section class="tabs">
        <button :class="{ active: tab === 'tasks' }" @click="changeTab('tasks')">{{ t('me.tasksTab') }}</button>
        <button :class="{ active: tab === 'usage' }" @click="changeTab('usage')">{{ t('me.usageTab') }}</button>
        <button :class="{ active: tab === 'favorites' }" @click="changeTab('favorites')">{{ t('me.favoritesTab') }}</button>
        <button :class="{ active: tab === 'feedback' }" @click="changeTab('feedback')">{{ t('me.feedbackTab') }}</button>
        <button v-if="isIndependent" :class="{ active: tab === 'billing' }" @click="changeTab('billing')">
          {{ t('me.billingTab') }}
        </button>
      </section>

      <section v-if="tab === 'favorites'" v-loading="loading" class="card content">
        <div v-if="favorites.length" class="fav-list">
          <div v-for="item in favorites" :key="item.id" class="fav-item">
            <div class="fav-main">
              <img
                v-if="metaValue(item, 'kind') === 'image'"
                :src="metaValue(item, 'url')"
                :alt="t('me.favoriteAlt')"
              />
              <div v-else class="fav-icon">{{ item.targetType.slice(0, 1).toUpperCase() }}</div>
              <div>
                <strong>{{ item.title || item.targetId }}</strong>
                <small>{{ new Date(item.createdAt).toLocaleString(dateLocale(), { hour12: false }) }}</small>
              </div>
            </div>
            <div class="fav-actions">
              <el-button
                v-if="metaValue(item, 'url')"
                link
                type="primary"
                @click="openFavorite(item)"
              >
                {{ t('me.open') }}
              </el-button>
              <el-button link type="danger" @click="removeFavorite(item)">{{ t('me.unfavorite') }}</el-button>
            </div>
          </div>
        </div>
        <p v-else class="empty">{{ t('me.noFavorites') }}</p>
      </section>

      <section v-else-if="tab === 'feedback'" class="card content">
        <div class="feedback-head">
          <div>
            <h3>{{ t('me.feedbackTab') }}</h3>
            <p>{{ t('me.feedbackHint') }}</p>
          </div>
          <el-button type="primary" @click="feedbackVisible = true">{{ t('me.submitFeedback') }}</el-button>
        </div>
        <div v-if="feedbacks.length" class="feedback-list">
          <div v-for="item in feedbacks" :key="item.id" class="feedback-item">
            <div class="feedback-top">
              <el-tag size="small" :type="item.status === 'resolved' ? 'success' : 'warning'">
                {{ item.status === 'resolved' ? t('me.resolved') : t('me.pending') }}
              </el-tag>
              <small>{{ new Date(item.createdAt).toLocaleString(dateLocale(), { hour12: false }) }}</small>
            </div>
            <p>{{ item.content }}</p>
            <div v-if="item.reply" class="feedback-reply">{{ t('me.officialReply').replace('{reply}', item.reply) }}</div>
          </div>
        </div>
        <p v-else class="empty">{{ t('me.noFeedback') }}</p>
      </section>

      <section v-else-if="tab === 'tasks'" v-loading="loading" class="card content">
        <el-table v-if="tasks.length" :data="tasks" row-key="id">
          <el-table-column :label="t('me.task')" min-width="200">
            <template #default="{ row }">
              <strong class="task-id">{{ row.id }}</strong>
              <small class="task-scene">{{ row.scene }} · {{ row.model }}</small>
            </template>
          </el-table-column>
          <el-table-column :label="t('me.status')" width="110">
            <template #default="{ row }">
              <el-tag size="small" :type="row.status === 'succeeded' ? 'success' : row.status === 'failed' ? 'danger' : 'warning'">
                {{ row.status }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column :label="t('me.createdAt')" width="180">
            <template #default="{ row }">
              {{ new Date(row.createdAt).toLocaleString(dateLocale(), { hour12: false }) }}
            </template>
          </el-table-column>
        </el-table>
        <p v-else class="empty">{{ t('me.noTasks') }}</p>
      </section>

      <section v-else-if="tab === 'usage'" v-loading="loading" class="card content">
        <el-table v-if="usages.length" :data="usages" row-key="id">
          <el-table-column :label="t('me.capability')" width="120">
            <template #default="{ row }">{{ capabilityLabel(row.capability) }}</template>
          </el-table-column>
          <el-table-column :label="t('me.model')" min-width="160">
            <template #default="{ row }">
              <span class="usage-model">{{ row.model || row.provider || '-' }}</span>
            </template>
          </el-table-column>
          <el-table-column :label="t('me.usage')" width="160">
            <template #default="{ row }">{{ row.quantity }} {{ row.unit }}</template>
          </el-table-column>
          <el-table-column :label="t('me.quotaDeduct')" width="120">
            <template #default="{ row }">{{ row.clientQuotaUsed || row.quotaUsed }}</template>
          </el-table-column>
          <el-table-column v-if="isIndependent" :label="t('me.walletCharge')" width="120">
            <template #default="{ row }">¥{{ (row.clientCharge ?? 0).toFixed(4) }}</template>
          </el-table-column>
          <el-table-column :label="t('me.time')" width="180">
            <template #default="{ row }">
              {{ new Date(row.createdAt).toLocaleString(dateLocale(), { hour12: false }) }}
            </template>
          </el-table-column>
        </el-table>
        <p v-else class="empty">{{ t('me.noUsage') }}</p>
      </section>

      <section v-else v-loading="loading" class="card content">
        <el-table v-if="ledger.length" :data="ledger" row-key="id">
          <el-table-column :label="t('me.time')" width="180">
            <template #default="{ row }">
              {{ new Date(row.createdAt).toLocaleString(dateLocale(), { hour12: false }) }}
            </template>
          </el-table-column>
          <el-table-column :label="t('me.type')" width="100">
            <template #default="{ row }">{{ ledgerTypeLabel(row.type) }}</template>
          </el-table-column>
          <el-table-column :label="t('me.amount')" width="120">
            <template #default="{ row }">
              <span :class="row.amount >= 0 ? 'income' : 'expense'">
                {{ row.amount >= 0 ? '+' : '' }}{{ row.amount.toFixed(4) }}
              </span>
            </template>
          </el-table-column>
          <el-table-column :label="t('me.balance')" width="120">
            <template #default="{ row }">¥{{ row.balanceAfter.toFixed(4) }}</template>
          </el-table-column>
          <el-table-column prop="remark" :label="t('me.remark')" min-width="200" show-overflow-tooltip />
        </el-table>
        <p v-else class="empty">{{ t('me.noLedger') }}</p>
        <div v-if="ledgerPager.total > ledgerPager.pageSize" class="pager">
          <el-pagination
            v-model:current-page="ledgerPager.page"
            :page-size="ledgerPager.pageSize"
            :total="ledgerPager.total"
            layout="prev, pager, next"
            @change="loadLedger"
          />
        </div>
      </section>

      <div v-if="pager.total > pager.pageSize" class="pager">
        <el-pagination
          v-model:current-page="pager.page"
          :page-size="pager.pageSize"
          :total="pager.total"
          layout="prev, pager, next"
          @change="reload"
        />
      </div>
    </DecoPageGate>

    <!-- 弹窗放在装修页插槽之外：/me 有装修页时默认内容不渲染，但意见反馈弹窗仍需可用。 -->
    <el-dialog v-model="feedbackVisible" :title="t('me.feedbackTab')" width="420px">
      <el-input
        v-model="feedbackForm.content"
        type="textarea"
        :rows="5"
        maxlength="1000"
        show-word-limit
        :placeholder="t('me.feedbackPlaceholder')"
      />
      <el-input v-model="feedbackForm.contact" class="feedback-contact" :placeholder="t('me.contactPlaceholder')" />
      <template #footer>
        <el-button @click="feedbackVisible = false">{{ t('me.cancel') }}</el-button>
        <el-button type="primary" @click="submitFeedback">{{ t('me.submit') }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.profile {
  display: flex;
  align-items: center;
  gap: 16px;
}

.meta {
  flex: 1;
}

.meta h2 {
  margin: 0;
  font-size: 20px;
}

.meta p {
  margin: 4px 0 8px;
  color: var(--site-muted);
  font-size: 12.5px;
}

.quota {
  margin-top: 14px;
}

.quota-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding-bottom: 12px;
  border-bottom: 1px solid #eef2f8;
}

.quota-head h3 {
  margin: 0;
  font-size: 16px;
}

.quota-head p {
  margin: 4px 0 0;
  color: var(--site-muted);
  font-size: 12px;
}

.month {
  text-align: right;
}

.month strong {
  display: block;
  font-size: 22px;
  line-height: 1.2;
  color: var(--site-ink);
}

.month span {
  font-size: 11.5px;
  color: var(--site-muted);
}

.quota-list {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px 20px;
  margin-top: 14px;
}

.quota-row {
  display: flex;
  justify-content: space-between;
  font-size: 12.5px;
  color: #4a5b70;
  margin-bottom: 6px;
}

.quota-item small {
  display: block;
  margin-top: 4px;
  font-size: 11.5px;
  color: var(--site-muted);
}

.quota-empty {
  margin: 14px 0 0;
  font-size: 12.5px;
  color: var(--site-muted);
}

.wallet {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin-top: 14px;
}

.wallet-main {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.wallet-main span {
  font-size: 12px;
  color: var(--site-muted);
}

.wallet-main strong {
  font-size: 24px;
  line-height: 1.1;
  color: var(--site-ink);
}

.wallet-main small {
  font-size: 11.5px;
  color: var(--site-muted);
}

.wallet-actions {
  display: flex;
  gap: 10px;
}

.plans {
  margin-top: 14px;
}

.plans-head {
  display: flex;
  align-items: baseline;
  gap: 12px;
  margin-bottom: 12px;
}

.plans-head h3 {
  margin: 0;
  font-size: 15px;
}

.plans-head p {
  margin: 0;
  font-size: 12px;
  color: var(--site-muted);
}

.plan-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}

.plan-item {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
  border-radius: 14px;
  border: 1px solid #e8edf5;
  background: linear-gradient(180deg, #fbfcff 0%, #ffffff 60%);
}

.plan-item.current {
  border-color: var(--site-line);
  box-shadow: 0 8px 20px rgba(45, 92, 234, 0.08);
}

.plan-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.plan-top strong {
  font-size: 15px;
  color: var(--site-ink);
}

.current-tag {
  padding: 2px 8px;
  border-radius: 999px;
  background: #eaf1ff;
  color: #2d5cea;
  font-size: 11px;
}

.plan-price {
  display: flex;
  align-items: baseline;
  gap: 6px;
}

.plan-price b {
  font-size: 22px;
  color: var(--site-ink);
}

.plan-price small {
  font-size: 12px;
  color: var(--site-muted);
}

.plan-desc {
  margin: 0;
  font-size: 12px;
  color: var(--site-muted);
}

.plan-features {
  margin: 0;
  padding-left: 16px;
  font-size: 12px;
  color: #4a5b70;
  line-height: 1.7;
}

.plan-item .el-button {
  margin-top: auto;
}

.income {
  color: #059669;
  font-weight: 600;
}

.expense {
  color: #dc2626;
  font-weight: 600;
}

.dialog-hint {
  margin: 0 0 12px;
  font-size: 12px;
  color: var(--site-muted);
}

@media (max-width: 900px) {
  .plan-grid {
    grid-template-columns: 1fr;
  }
}

.usage-model {
  font-size: 12.5px;
  color: #4a5b70;
}

@media (max-width: 900px) {
  .quota-list {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.tabs {
  display: flex;
  gap: 6px;
  margin: 20px 0 12px;
}

.tabs button {
  border: 0;
  background: transparent;
  padding: 8px 14px;
  border-radius: 9px;
  font-size: 13.5px;
  color: var(--site-muted);
  cursor: pointer;
}

.tabs button.active {
  background: var(--site-surface);
  color: var(--site-ink);
  font-weight: 600;
  box-shadow: 0 1px 4px rgba(19, 36, 63, 0.08);
}

.content {
  min-height: 220px;
}

.fav-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.fav-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 12px;
  border: 1px solid #eef2f8;
  border-radius: 12px;
}

.fav-main {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}

.fav-main img {
  width: 52px;
  height: 52px;
  border-radius: 10px;
  object-fit: cover;
  background: #e9eef7;
}

.fav-main strong {
  display: block;
  font-size: 13.5px;
  color: var(--site-ink);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.fav-main small {
  font-size: 11.5px;
  color: var(--site-muted);
}

.fav-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 52px;
  height: 52px;
  border-radius: 10px;
  background: #eef3ff;
  color: #2d5cea;
  font-weight: 600;
}

.fav-actions {
  display: flex;
  gap: 4px;
  flex-shrink: 0;
}

.feedback-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding-bottom: 12px;
  border-bottom: 1px solid #eef2f8;
}

.feedback-head h3 {
  margin: 0;
  font-size: 15px;
}

.feedback-head p {
  margin: 4px 0 0;
  font-size: 12px;
  color: var(--site-muted);
}

.feedback-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-top: 14px;
}

.feedback-item {
  padding: 12px 14px;
  border-radius: 12px;
  background: var(--site-surface-soft);
}

.feedback-item p {
  margin: 8px 0 0;
  font-size: 13px;
  color: #33465e;
  white-space: pre-wrap;
}

.feedback-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.feedback-top small {
  font-size: 11.5px;
  color: var(--site-muted);
}

.feedback-reply {
  margin-top: 8px;
  padding: 8px 10px;
  border-radius: 8px;
  background: #eef3ff;
  font-size: 12.5px;
  color: #2d5cea;
}

.feedback-contact {
  margin-top: 12px;
}

.task-id {
  display: block;
  font-size: 12px;
}

.task-scene {
  font-size: 11.5px;
  color: var(--site-muted);
}

.empty {
  text-align: center;
  color: var(--site-muted);
  font-size: 12.5px;
  padding: 40px 0;
}

.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
}
</style>
