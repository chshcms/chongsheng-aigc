<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { billingApi, type BillingPlan, type BillingSummary, type PaymentIntent } from '@cs/api-sdk'
import PaymentDialog from '../../../components/PaymentDialog.vue'

const loading = ref(false)
const submitting = ref(false)
const summary = ref<BillingSummary | null>(null)
const plans = ref<BillingPlan[]>([])
const payVisible = ref(false)
const pendingPlan = ref<BillingPlan | null>(null)
const payChannel = ref('wallet')
const paymentVisible = ref(false)
const paymentIntent = ref<PaymentIntent | null>(null)
const channels = ref({ alipay: false, wechat: false })

const balance = computed(() => summary.value?.wallet.balance ?? 0)

const currentCode = computed(() =>
  summary.value?.subscription?.active ? summary.value.subscription.planCode : '',
)

const quotaUnit: Record<string, string> = {
  chat: '千 tokens',
  image: '张',
  video: '秒',
  tts: '千字符',
  embedding: '千 tokens',
}

function quotaLabel(cap: string) {
  return { chat: '对话', image: '图片', video: '视频', tts: '语音', embedding: '向量' }[cap] || cap
}

function percent(used: number, limit: number) {
  if (!limit) return 0
  return Math.min(100, Math.round((used / limit) * 100))
}

async function loadChannels() {
  try {
    channels.value = await billingApi.payChannels()
  } catch {
    channels.value = { alipay: false, wechat: false }
  }
}

async function load() {
  loading.value = true
  try {
    const [view, list] = await Promise.all([billingApi.summary(), billingApi.plans()])
    summary.value = view
    plans.value = list
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

async function subscribe(plan: BillingPlan) {
  if (plan.price <= 0) {
    await submitSubscribe(plan, '')
    return
  }
  pendingPlan.value = plan
  if (balance.value >= plan.price) {
    payChannel.value = 'wallet'
  } else if (channels.value.alipay) {
    payChannel.value = 'alipay'
  } else if (channels.value.wechat) {
    payChannel.value = 'wechat'
  } else {
    payChannel.value = 'wallet'
  }
  payVisible.value = true
}

async function submitSubscribe(plan: BillingPlan, channel: string) {
  submitting.value = true
  try {
    const order = await billingApi.subscribe(plan.code, channel || undefined)
    payVisible.value = false
    if (order.status === 'paid') {
      ElMessage.success('套餐已生效')
      await load()
      return
    }
    if (channel === 'alipay' || channel === 'wechat') {
      const intent = await billingApi.tenantPaymentIntent(order.id)
      if (intent.enabled) {
        paymentIntent.value = intent
        paymentVisible.value = true
        return
      }
      ElMessage.warning(intent.remark || `已提交订单 ${order.orderNo}，等待平台确认到账`)
      await load()
      return
    }
    ElMessage.success(`已提交订单 ${order.orderNo}，等待平台确认到账`)
    await load()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  } finally {
    submitting.value = false
  }
}

async function onPaid() {
  paymentIntent.value = null
  await load()
}

async function confirmSubscribe() {
  if (!pendingPlan.value) return
  if (payChannel.value === 'alipay' && !channels.value.alipay) {
    ElMessage.warning('平台未开启支付宝收款')
    return
  }
  if (payChannel.value === 'wechat' && !channels.value.wechat) {
    ElMessage.warning('平台未开启微信收款')
    return
  }
  await submitSubscribe(pendingPlan.value, payChannel.value)
}

onMounted(() => {
  void loadChannels()
  void load()
})
</script>

<template>
  <div v-loading="loading" class="page-container">
    <section class="page-head">
      <div>
        <h2>套餐订阅</h2>
        <p>套餐额度按自然月重置。额度用尽后，超出部分从钱包余额按进件价扣减。</p>
      </div>
      <div class="wallet-chip">
        <span>钱包余额</span>
        <strong>¥{{ (summary?.wallet.balance ?? 0).toFixed(2) }}</strong>
      </div>
    </section>

    <section class="cs-card current">
      <div class="current__main">
        <div>
          <span class="eyebrow">当前套餐</span>
          <h3>
            {{ summary?.subscription?.planName || '未订阅' }}
            <el-tag v-if="summary?.subscription" :type="summary.subscription.active ? 'success' : 'info'" size="small">
              {{ summary.subscription.active ? '生效中' : '已过期' }}
            </el-tag>
          </h3>
          <p v-if="summary?.subscription">
            生效时间 {{ new Date(summary.subscription.startedAt).toLocaleDateString('zh-CN') }}
            <template v-if="summary.subscription.expireAt">
              · 到期 {{ new Date(summary.subscription.expireAt).toLocaleDateString('zh-CN') }}
            </template>
          </p>
          <p v-else>选择一个套餐开始使用</p>
        </div>
        <div class="current__usage">
          <div v-for="quota in summary?.subscription?.quota || []" :key="quota.capability" class="quota">
            <div class="quota__head">
              <span>{{ quotaLabel(quota.capability) }}</span>
              <small>{{ quota.used }} / {{ quota.limit }} {{ quota.unit }}</small>
            </div>
            <el-progress :percentage="percent(quota.used, quota.limit)" :stroke-width="6" :show-text="false" />
          </div>
          <p v-if="!summary?.subscription?.quota?.length" class="muted">当前套餐未包含能力额度</p>
        </div>
      </div>
    </section>

    <section v-if="!plans.length" class="cs-card">
      <el-empty description="平台暂未上架套餐，请联系平台管理员配置" />
    </section>

    <section v-else class="plan-grid">
      <article v-for="plan in plans" :key="plan.id" class="plan-card" :class="{ 'plan-card--current': plan.code === currentCode }">
        <header>
          <div>
            <h3>{{ plan.name }}</h3>
            <p>{{ plan.description || '灵活满足不同阶段需求' }}</p>
          </div>
          <el-tag v-if="plan.code === currentCode" type="success" size="small">当前</el-tag>
        </header>
        <div class="price">
          <strong>¥{{ plan.price }}</strong>
          <span>/ {{ plan.periodDays }} 天</span>
        </div>
        <ul>
          <li v-for="feature in plan.features" :key="feature">{{ feature }}</li>
          <li v-for="(value, key) in plan.quota" :key="key">
            {{ quotaLabel(String(key)) }}额度 {{ value }} {{ quotaUnit[String(key)] || '' }}
          </li>
        </ul>
        <el-button
          type="primary"
          :plain="plan.code === currentCode"
          :disabled="plan.code === currentCode || submitting"
          @click="subscribe(plan)"
        >
          {{ plan.code === currentCode ? '当前套餐' : plan.price > 0 ? '订阅该套餐' : '切换套餐' }}
        </el-button>
      </article>
    </section>

    <el-dialog v-model="payVisible" title="订阅套餐" width="480px" destroy-on-close>
      <div v-if="pendingPlan" class="pay-box">
        <div class="pay-row">
          <span>套餐</span>
          <strong>{{ pendingPlan.name }}</strong>
        </div>
        <div class="pay-row">
          <span>应付金额</span>
          <strong class="pay-amount">¥{{ pendingPlan.price }} / {{ pendingPlan.periodDays }} 天</strong>
        </div>
        <div class="pay-row">
          <span>钱包余额</span>
          <strong>¥{{ balance.toFixed(2) }}</strong>
        </div>
        <el-form-item label="支付方式" label-position="top">
          <el-radio-group v-model="payChannel">
            <el-radio value="wallet" :disabled="balance < pendingPlan.price">余额支付</el-radio>
            <el-radio value="alipay" :disabled="!channels.alipay">
              支付宝{{ channels.alipay ? '' : '（未开启）' }}
            </el-radio>
            <el-radio value="wechat" :disabled="!channels.wechat">
              微信支付{{ channels.wechat ? '' : '（未开启）' }}
            </el-radio>
          </el-radio-group>
        </el-form-item>
        <p class="pay-hint">余额支付立即扣款生效；支付宝/微信将调起在线收银台，支付完成后套餐自动生效。</p>
      </div>
      <template #footer>
        <el-button @click="payVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="confirmSubscribe">确认支付</el-button>
      </template>
    </el-dialog>

    <PaymentDialog v-model="paymentVisible" :intent="paymentIntent" @paid="onPaid" />
  </div>
</template>

<style scoped>
.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}

.page-head h2 {
  margin: 0;
  font-size: 20px;
  font-weight: 650;
}

.page-head p {
  margin: 6px 0 0;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.wallet-chip {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 4px;
  padding: 10px 16px;
  border-radius: 12px;
  background: #fff;
  border: 1px solid var(--cs-border, #e8edf3);
}

.wallet-chip span {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.wallet-chip strong {
  font-size: 18px;
  color: #2563eb;
}

.pay-box {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.pay-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
}

.pay-row span {
  color: var(--cs-muted);
}

.pay-amount {
  color: #2563eb;
}

.pay-hint {
  margin: 0;
  font-size: 12px;
  color: var(--cs-muted);
}

.current {
  padding: 18px 20px;
  margin-bottom: 16px;
}

.current__main {
  display: grid;
  grid-template-columns: minmax(220px, 1fr) minmax(280px, 1.2fr);
  gap: 24px;
}

.eyebrow {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.current h3 {
  margin: 6px 0;
  font-size: 18px;
  display: flex;
  align-items: center;
  gap: 8px;
}

.current p {
  margin: 0;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.current__usage {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.quota__head {
  display: flex;
  justify-content: space-between;
  margin-bottom: 4px;
  font-size: 12.5px;
}

.quota__head small {
  color: var(--cs-muted);
}

.plan-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

.plan-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 18px;
  border-radius: 14px;
  background: #fff;
  border: 1px solid var(--cs-border, #e8edf3);
}

.plan-card--current {
  border-color: #2563eb;
  box-shadow: 0 8px 24px rgba(37, 99, 235, 0.08);
}

.plan-card header {
  display: flex;
  justify-content: space-between;
  gap: 8px;
}

.plan-card h3 {
  margin: 0;
  font-size: 16px;
}

.plan-card header p {
  margin: 4px 0 0;
  font-size: 12px;
  color: var(--cs-muted);
}

.plan-card .price strong {
  font-size: 24px;
  color: #111827;
}

.plan-card .price span {
  margin-left: 4px;
  font-size: 12px;
  color: var(--cs-muted);
}

.plan-card ul {
  flex: 1;
  margin: 0;
  padding-left: 16px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12.5px;
  color: #4b5563;
}

.muted {
  font-size: 12px;
  color: var(--cs-muted);
}

@media (max-width: 1200px) {
  .plan-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 760px) {
  .plan-grid,
  .current__main {
    grid-template-columns: 1fr;
  }
}
</style>
