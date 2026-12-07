<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import {
  appApi,
  billingApi,
  endUserApi,
  siteApi,
  type BillingTrendPoint,
  type ClientRechargeStats,
  type SiteSupportInfo,
} from '@cs/api-sdk'
import { useUserStore } from '@/stores/user'
import { TopCard } from '@cs/ui'
import TrendChart from '@/components/TrendChart.vue'

const userStore = useUserStore()

const loading = ref(true)
const monthRequests = ref(0)
const monthRetail = ref(0)
const monthInbound = ref(0)
const walletBalance = ref(0)
const support = ref<SiteSupportInfo | null>(null)
const supportVisible = ref(false)
const supportLoading = ref(false)
const endUserTotal = ref(0)
const endUserToday = ref(0)
const appCount = ref(0)

const trend = ref<BillingTrendPoint[]>([])
const trendDays = ref(7)
const trendLoading = ref(false)

const recharge = ref<ClientRechargeStats | null>(null)
const rechargeTrend = ref<ClientRechargeStats['trend']>([])
const rechargeDays = ref(7)
const rechargeLoading = ref(false)

const greeting = computed(() => {
  const hour = new Date().getHours()
  if (hour < 6) return '夜深了'
  if (hour < 12) return '早上好'
  if (hour < 14) return '中午好'
  if (hour < 18) return '下午好'
  return '晚上好'
})

const today = computed(() =>
  new Intl.DateTimeFormat('zh-CN', {
    month: 'long',
    day: 'numeric',
    weekday: 'long',
  }).format(new Date()),
)

const aiModeLabel = computed(() => (userStore.tenant?.aiMode === 'byok' ? 'BYOK 自建模型' : '平台托管模型'))

// ---------- 站点到期提醒 ----------

const DAY_MS = 24 * 60 * 60 * 1000

const expiryReminder = computed(() => {
  const expireAt = support.value?.expireAt
  if (!expireAt) return null
  const expire = new Date(expireAt).getTime()
  if (Number.isNaN(expire)) return null
  const diff = expire - Date.now()
  // 仅提醒剩余 30 天内或已到期 / 宽限期的站点。
  if (diff > 30 * DAY_MS) return null
  return {
    expireAt: new Date(expire),
    daysLeft: Math.ceil(diff / DAY_MS),
    expired: diff < 0,
  }
})

const expiryTitle = computed(() => {
  const item = expiryReminder.value
  if (!item) return ''
  if (support.value?.expireState === 'expired') return '站点已过期'
  if (support.value?.expireState === 'grace') return '站点已到期，宽限期内仍可使用'
  if (item.daysLeft <= 0) return '站点今天到期'
  return `站点将在 ${item.daysLeft} 天后到期`
})

function money(value: number) {
  return `¥${value.toFixed(2)}`
}

function countFormat(value: number) {
  return String(Math.round(value))
}

// ---------- 用量趋势 ----------

const usagePoints = computed(() =>
  trend.value.map((item) => ({ date: item.date, a: item.requests, b: item.retailAmount })),
)

const trendTotals = computed(() =>
  trend.value.reduce(
    (acc, item) => ({
      requests: acc.requests + item.requests,
      amount: acc.amount + item.retailAmount,
      tokens: acc.tokens + item.tokensIn + item.tokensOut,
    }),
    { requests: 0, amount: 0, tokens: 0 },
  ),
)

async function loadTrend() {
  trendLoading.value = true
  try {
    trend.value = await billingApi.trend(trendDays.value)
  } catch {
    trend.value = []
  } finally {
    trendLoading.value = false
  }
}

watch(trendDays, loadTrend)

// ---------- 用户充值 ----------

const rechargePoints = computed(() =>
  rechargeTrend.value.map((item) => ({ date: item.date, a: item.amount, b: item.count })),
)

const rechargeTotals = computed(() =>
  rechargeTrend.value.reduce(
    (acc, item) => ({ amount: acc.amount + item.amount, count: acc.count + item.count }),
    { amount: 0, count: 0 },
  ),
)

async function loadRecharge() {
  rechargeLoading.value = true
  try {
    const data = await billingApi.clientRechargeStats(rechargeDays.value)
    recharge.value = data
    rechargeTrend.value = data.trend || []
  } catch {
    recharge.value = null
    rechargeTrend.value = []
  } finally {
    rechargeLoading.value = false
  }
}

watch(rechargeDays, loadRecharge)

async function loadStats() {
  const [billing, users, apps] = await Promise.allSettled([
    billingApi.summary(),
    endUserApi.summary(),
    appApi.installed(),
  ])
  if (billing.status === 'fulfilled') {
    monthRequests.value = billing.value.month.requests
    monthRetail.value = billing.value.month.retailAmount
    monthInbound.value = billing.value.month.inboundAmount
    walletBalance.value = billing.value.wallet.balance
  }
  if (users.status === 'fulfilled') {
    endUserTotal.value = users.value.total
    endUserToday.value = users.value.today
  }
  if (apps.status === 'fulfilled') {
    appCount.value = apps.value.filter((item) => item.install?.status === 'enabled').length
  }
  loading.value = false
}

async function loadSupport() {
  supportLoading.value = true
  try {
    support.value = await siteApi.support()
  } catch {
    support.value = null
  } finally {
    supportLoading.value = false
  }
}

onMounted(() => {
  void loadStats()
  void loadTrend()
  void loadRecharge()
  void loadSupport()
})
</script>

<template>
  <div class="page-container">
    <section class="hero">
      <div class="hero__main">
        <span class="hero__eyebrow">{{ today }} · {{ aiModeLabel }}</span>
        <h2>{{ greeting }}，{{ userStore.displayName }}</h2>
        <p>
          欢迎回到
          <strong>{{ userStore.tenant?.name || '崇胜AIGC 租户工作台' }}</strong>
          ，这里汇总了站点运营、用户与 AI 用量的关键指标。
        </p>
        <div class="hero__tags">
          <span class="tag">本月调用 {{ monthRequests }} 次</span>
          <span class="tag">本月消费 {{ money(monthRetail) }}</span>
          <span class="tag">钱包余额 {{ money(walletBalance) }}</span>
          <span class="tag">已开通应用 {{ appCount }} 个</span>
        </div>
      </div>
      <div class="hero__art">
        <div class="ring ring--1" />
        <div class="ring ring--2" />
        <div class="spark">AI</div>
      </div>
    </section>

    <section
      v-if="expiryReminder"
      class="expiry-alert"
      :class="{ 'expiry-alert--danger': expiryReminder.expired }"
    >
      <span class="expiry-alert__badge">!</span>
      <div class="expiry-alert__text">
        <strong>{{ expiryTitle }}</strong>
        <span>
          到期日 {{ expiryReminder.expireAt.toLocaleDateString('zh-CN') }}，请联系平台客服完成续期。
        </span>
      </div>
      <el-button
        size="small"
        :type="expiryReminder.expired ? 'danger' : 'warning'"
        @click="supportVisible = true"
      >
        去续期
      </el-button>
    </section>

    <div class="stat-grid">
      <TopCard
        title="本月 AI 调用"
        :value="monthRequests"
        unit="次"
        :hint="`本月消费 ${money(monthRetail)}`"
        icon="DataLine"
        tone="brand"
        :loading="loading"
      />
      <TopCard
        title="本月消费金额"
        :value="monthRetail.toFixed(2)"
        unit="元"
        :hint="`进件成本 ${money(monthInbound)}`"
        icon="Wallet"
        tone="amber"
        :loading="loading"
      />
      <TopCard
        title="钱包余额"
        :value="walletBalance.toFixed(2)"
        unit="元"
        :hint="aiModeLabel"
        icon="Coin"
        tone="green"
        :loading="loading"
      />
      <TopCard
        title="用户统计"
        :value="endUserTotal"
        unit="人"
        :hint="`今日新增 ${endUserToday} 人`"
        icon="Avatar"
        tone="violet"
        :loading="loading"
      />
      <TopCard
        title="今日充值"
        :value="(recharge?.todayAmount ?? 0).toFixed(2)"
        unit="元"
        :hint="`今日 ${recharge?.todayCount ?? 0} 笔`"
        icon="Money"
        tone="brand"
        :loading="rechargeLoading"
      />
      <TopCard
        title="本月充值"
        :value="(recharge?.monthAmount ?? 0).toFixed(2)"
        unit="元"
        :hint="`本月 ${recharge?.monthCount ?? 0} 笔`"
        icon="Wallet"
        tone="violet"
        :loading="rechargeLoading"
      />
      <TopCard
        title="本月充值用户"
        :value="recharge?.monthUsers ?? 0"
        unit="人"
        hint="按月去重"
        icon="Avatar"
        tone="green"
        :loading="rechargeLoading"
      />
      <TopCard
        title="累计充值"
        :value="(recharge?.totalAmount ?? 0).toFixed(2)"
        unit="元"
        :hint="`累计 ${recharge?.totalCount ?? 0} 笔`"
        icon="Coin"
        tone="amber"
        :loading="rechargeLoading"
      />
    </div>

    <div class="analytics-grid">
      <section class="cs-card panel trend-panel">
        <header class="panel-head">
          <div>
            <h3>用量趋势</h3>
            <p>近 {{ trendDays }} 天 AI 调用次数与消费金额</p>
          </div>
          <div class="trend-head">
            <div class="legend">
              <span class="legend__item"><i class="legend__dot legend__dot--req" />调用次数</span>
              <span class="legend__item"><i class="legend__dot legend__dot--amt" />消费金额</span>
            </div>
            <el-radio-group v-model="trendDays" size="small">
              <el-radio-button :value="7">近 7 天</el-radio-button>
              <el-radio-button :value="30">近 30 天</el-radio-button>
            </el-radio-group>
          </div>
        </header>

        <div v-loading="trendLoading">
          <TrendChart
            :points="usagePoints"
            a-label="调用次数"
            b-label="消费金额"
            :b-format="money"
          />
        </div>

        <footer class="trend-foot">
          合计调用 <strong>{{ trendTotals.requests }}</strong> 次 · 合计消费
          <strong>{{ money(trendTotals.amount) }}</strong> · Tokens
          <strong>{{ trendTotals.tokens }}</strong>
        </footer>
      </section>

      <section class="cs-card panel trend-panel recharge-panel">
        <header class="panel-head">
          <div>
            <h3>充值趋势</h3>
            <p>近 {{ rechargeDays }} 天用户充值金额与笔数</p>
          </div>
          <div class="trend-head">
            <div class="legend">
              <span class="legend__item"><i class="legend__dot legend__dot--recharge" />充值金额</span>
              <span class="legend__item"><i class="legend__dot legend__dot--count" />充值笔数</span>
            </div>
            <el-radio-group v-model="rechargeDays" size="small">
              <el-radio-button :value="7">近 7 天</el-radio-button>
              <el-radio-button :value="30">近 30 天</el-radio-button>
            </el-radio-group>
          </div>
        </header>

        <div v-loading="rechargeLoading">
          <TrendChart
            :points="rechargePoints"
            a-label="充值金额"
            b-label="充值笔数"
            a-color="#12a37a"
            b-color="#2f6bff"
            :a-format="money"
            :b-format="countFormat"
          />
        </div>

        <footer class="trend-foot">
          合计充值 <strong>{{ money(rechargeTotals.amount) }}</strong> ·
          合计 <strong>{{ rechargeTotals.count }}</strong> 笔
        </footer>
      </section>
    </div>

    <el-dialog v-model="supportVisible" title="站点续期" width="360px" align-center>
      <div v-loading="supportLoading" class="support-dialog">
        <p class="support-dialog__hint">请联系平台客服完成站点续期</p>
        <img
          v-if="support?.supportWechatQr"
          :src="support.supportWechatQr"
          class="support-dialog__qr"
          alt="客服微信二维码"
        />
        <p v-else class="support-dialog__empty">平台暂未配置客服二维码</p>
        <a
          v-if="support?.supportPhone"
          class="support-dialog__phone"
          :href="`tel:${support.supportPhone}`"
        >
          客服电话：{{ support.supportPhone }}
        </a>
        <p v-else class="support-dialog__empty">平台暂未配置客服电话</p>
      </div>
    </el-dialog>
  </div>
</template>

<style scoped>
.hero {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  padding: 30px 34px;
  border-radius: 16px;
  overflow: hidden;
  color: #fff;
  background:
    radial-gradient(100% 160% at 100% 0%, rgb(122 90 248 / 45%) 0%, transparent 55%),
    linear-gradient(120deg, #17306b 0%, #2f6bff 100%);
  box-shadow: 0 18px 40px rgb(47 107 255 / 22%);
}

.hero__main {
  position: relative;
  z-index: 1;
  max-width: 620px;
}

.hero__eyebrow {
  font-size: 11px;
  letter-spacing: 1.6px;
  opacity: 0.72;
}

.hero h2 {
  margin: 12px 0 0;
  font-size: 26px;
  font-weight: 650;
  letter-spacing: -0.4px;
}

.hero p {
  margin: 12px 0 0;
  font-size: 13.5px;
  line-height: 1.8;
  color: rgb(255 255 255 / 76%);
}

.hero p strong {
  color: #fff;
}

.hero__tags {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 18px;
}

.tag {
  padding: 5px 11px;
  border-radius: 999px;
  font-size: 11.5px;
  background: rgb(255 255 255 / 14%);
  border: 1px solid rgb(255 255 255 / 18%);
}

.hero__art {
  position: relative;
  width: 180px;
  height: 140px;
  flex-shrink: 0;
}

.ring {
  position: absolute;
  border-radius: 50%;
  border: 1px solid rgb(255 255 255 / 22%);
}

.ring--1 {
  width: 140px;
  height: 140px;
  right: 10px;
  top: 0;
}

.ring--2 {
  width: 92px;
  height: 92px;
  right: 34px;
  top: 24px;
  border-style: dashed;
}

.spark {
  position: absolute;
  right: 54px;
  top: 52px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 52px;
  height: 52px;
  border-radius: 16px;
  font-weight: 700;
  font-size: 15px;
  letter-spacing: 1px;
  color: #fff;
  background: rgb(255 255 255 / 18%);
  border: 1px solid rgb(255 255 255 / 28%);
  backdrop-filter: blur(8px);
}

.stat-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  margin-top: 16px;
}

.expiry-alert {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 16px;
  padding: 14px 18px;
  border-radius: 12px;
  background: #fffbe6;
  border: 1px solid #ffe58f;
}

.expiry-alert--danger {
  background: #fff1f0;
  border-color: #ffa39e;
}

.expiry-alert__badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  flex-shrink: 0;
  border-radius: 50%;
  font-weight: 700;
  color: #fff;
  background: #fa8c16;
}

.expiry-alert--danger .expiry-alert__badge {
  background: #f5222d;
}

.expiry-alert__text {
  display: flex;
  flex-direction: column;
  gap: 3px;
  flex: 1;
  font-size: 12.5px;
  color: #8c6d1f;
}

.expiry-alert--danger .expiry-alert__text {
  color: #a8071a;
}

.expiry-alert__text strong {
  font-size: 13.5px;
  color: #ad6800;
}

.expiry-alert--danger .expiry-alert__text strong {
  color: #cf1322;
}

.support-dialog {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 4px 0 8px;
}

.support-dialog__hint {
  margin: 0;
  font-size: 13px;
  color: var(--cs-muted);
}

.support-dialog__qr {
  width: 200px;
  height: 200px;
  object-fit: contain;
  border-radius: 10px;
  border: 1px solid #eef1f7;
}

.support-dialog__phone {
  font-size: 14px;
  font-weight: 600;
  color: #2f6bff;
  text-decoration: none;
}

.support-dialog__empty {
  margin: 0;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.analytics-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
  margin-top: 16px;
}

.panel {
  padding: 20px 22px;
}

.panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}

.panel-head h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 650;
}

.panel-head p {
  margin: 5px 0 0;
  font-size: 12px;
  color: var(--cs-muted);
}

/* ---------- 趋势图 ---------- */

.trend-head {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.legend {
  display: flex;
  gap: 14px;
  font-size: 12px;
  color: #6b7785;
}

.legend__item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.legend__dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  display: inline-block;
}

.legend__dot--req {
  background: #2f6bff;
}

.legend__dot--amt {
  background: #e39b18;
}

.legend__dot--recharge {
  background: #12a37a;
}

.legend__dot--count {
  background: #2f6bff;
}

.trend-foot {
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px dashed #eef1f7;
  font-size: 12px;
  color: #8c99a9;
}

.trend-foot strong {
  color: #2b3a4d;
  font-weight: 650;
}

/* ---------- 趋势图 ---------- */

@media (max-width: 1280px) {
  .stat-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .analytics-grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 900px) {
  .panel-head {
    flex-direction: column;
    align-items: stretch;
  }

  .trend-head {
    width: 100%;
    flex-wrap: nowrap;
    justify-content: space-between;
  }
}

@media (max-width: 760px) {
  .stat-grid {
    grid-template-columns: 1fr;
  }

  .hero__art {
    display: none;
  }
}
</style>
