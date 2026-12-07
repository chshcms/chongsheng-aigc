<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  clientBillingApi,
  type ClientBillingConfig,
  type ClientBillingSummary,
  type ClientOrder,
  type ClientPlan,
  type PaymentIntent,
} from '@cs/api-sdk'
import { siteState } from '../utils/site'
import { t } from '../utils/i18n'

// 充值中心：积分充值、会员套餐与卡密兑换集中在本页。
const route = useRoute()
const router = useRouter()
const loading = ref(false)
const config = ref<ClientBillingConfig | null>(null)
const plans = ref<ClientPlan[]>([])
const selectedPlan = ref<ClientPlan | null>(null)
const summary = ref<ClientBillingSummary | null>(null)
const tab = ref<'recharge' | 'plans' | 'redeem'>('recharge')
const amount = ref(100)
const presets = [50, 100, 200, 500, 1000]
const channel = ref<PayChannel>('wechat')
const paying = ref(false)
const result = ref<ClientOrder | null>(null)
// 在线支付：支付宝跳转收银台，微信展示扫码二维码。
const payIntent = ref<PaymentIntent | null>(null)
const payDialog = ref(false)
const checking = ref(false)
const redeemCode = ref('')
const redeeming = ref(false)
// 付款前需勾选同意付款/充值协议。
const agreed = ref(false)
// 优先使用站点配置的付款/充值协议（如「付费协议」），没有时回退到内置充值协议。
const paymentAgreement = computed(() => {
  const list = siteState.profile?.agreements || []
  return (
    list.find((item) => /付费协议|付款协议|充值协议/.test(item.title)) ||
    list.find((item) => item.key === 'payment') || { key: 'payment', title: t('recharge.paymentAgreement') }
  )
})
const paymentAgreementHref = computed(() => router.resolve(`/agreements/${paymentAgreement.value.key}`).href)
const paymentAgreementTitle = computed(() => paymentAgreement.value.title || t('recharge.paymentAgreement'))

const walletBalance = computed(() => summary.value?.wallet?.balance ?? 0)
const currentPlan = computed(() => summary.value?.subscription)
const allowRecharge = computed(() => config.value?.allowRecharge !== false)

type PayChannel = 'wechat' | 'alipay' | 'wallet'

const channels = computed<{ value: PayChannel; label: string }[]>(() => {
  const list: { value: PayChannel; label: string }[] = [
    { value: 'wechat', label: t('recharge.channelWechat') },
    { value: 'alipay', label: t('recharge.channelAlipay') },
  ]
  // 会员支持余额支付；充值是把钱换成余额，不能用余额支付。
  if (tab.value === 'plans') {
    list.push({
      value: 'wallet',
      label: t('recharge.channelWalletWithBalance').replace('{balance}', walletBalance.value.toFixed(2)),
    })
  }
  return list
})

const payLabel = computed(() => {
  if (channel.value === 'wechat') return t('recharge.channelWechat')
  if (channel.value === 'alipay') return t('recharge.channelAlipay')
  return t('recharge.channelWallet')
})

async function load() {
  loading.value = true
  try {
    const [cfg, planList, bill] = await Promise.all([
      clientBillingApi.config(),
      clientBillingApi.plans(),
      clientBillingApi.summary(),
    ])
    config.value = cfg
    plans.value = planList
    summary.value = bill
    // 默认选中当前套餐，没有则选第一个。
    selectedPlan.value = planList.find((item) => item.code === bill.subscription?.planCode) || planList[0] || null
  } catch {
    // 失败时保留空态，页面仍可展示提示。
  } finally {
    loading.value = false
  }
}

function applyRouteTab() {
  const target = String(route.query.tab || '')
  if (target === 'redeem') tab.value = 'redeem'
  else if (target === 'plans') tab.value = 'plans'
}

watch(
  () => route.query.tab,
  () => applyRouteTab(),
)

watch(tab, (next) => {
  if (next !== 'plans') channel.value = 'wechat'
  // 切换页签后清空上一笔订单的展示与支付弹窗，避免订单信息残留到其他页签。
  result.value = null
  payIntent.value = null
  payDialog.value = false
})

async function submitRecharge() {
  if (!amount.value || amount.value <= 0) {
    ElMessage.warning(t('recharge.msgAmountRequired'))
    return
  }
  if (!agreed.value) {
    ElMessage.warning(t('recharge.msgAgreeRequired').replace('{title}', paymentAgreementTitle.value))
    return
  }
  paying.value = true
  result.value = null
  try {
    const order = await clientBillingApi.createOrder({
      kind: 'recharge',
      amount: amount.value,
      channel: channel.value === 'wallet' ? 'wechat' : channel.value,
    })
    await startPayment(order)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('recharge.msgOrderFail'))
  } finally {
    paying.value = false
  }
}

// 生成在线支付参数：微信展示扫码弹窗，支付宝打开收银台。
async function startPayment(order: ClientOrder) {
  result.value = order
  try {
    const intent = await clientBillingApi.payIntent(order.id)
    if (!intent.enabled) {
      ElMessage.warning(intent.remark || t('recharge.msgPayDisabled'))
      return
    }
    if (intent.qrCode) {
      payIntent.value = intent
      payDialog.value = true
      return
    }
    if (intent.payUrl) {
      window.open(intent.payUrl, '_blank', 'noopener')
      ElMessage.success(t('recharge.msgPayOpened'))
      return
    }
    ElMessage.warning(intent.remark || t('recharge.msgPayMissing'))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('recharge.msgPayFail'))
  }
}

// 主动查询订单状态，支付完成后刷新余额与会员信息。
async function checkPaid() {
  const target = payIntent.value
  if (!target) return
  checking.value = true
  try {
    const page = await clientBillingApi.orders({ page: 1, pageSize: 20 })
    const hit = page.list.find((item) => item.id === target.orderId)
    if (hit && hit.status === 'paid') {
      result.value = hit
      payDialog.value = false
      payIntent.value = null
      ElMessage.success(t('recharge.msgPaid'))
      summary.value = await clientBillingApi.summary()
    } else {
      ElMessage.warning(t('recharge.msgNotPaid'))
    }
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('recharge.msgQueryFail'))
  } finally {
    checking.value = false
  }
}

async function copyPayOrderNo() {
  const no = payIntent.value?.orderNo || result.value?.orderNo
  if (!no) return
  try {
    await navigator.clipboard.writeText(no)
    ElMessage.success(t('recharge.msgOrderNoCopied'))
  } catch {
    ElMessage.warning(t('recharge.msgOrderNo').replace('{no}', no))
  }
}

async function buySelectedPlan() {
  const plan = selectedPlan.value
  if (!plan) {
    ElMessage.warning(t('recharge.msgPlanRequired'))
    return
  }
  if (!agreed.value) {
    ElMessage.warning(t('recharge.msgAgreeRequired').replace('{title}', paymentAgreementTitle.value))
    return
  }
  paying.value = true
  result.value = null
  try {
    const order = await clientBillingApi.createOrder({ kind: 'subscription', planCode: plan.code, channel: channel.value })
    if (order.status === 'paid') {
      ElMessage.success(t('recharge.msgMemberActivated'))
      summary.value = await clientBillingApi.summary()
    } else {
      await startPayment(order)
    }
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('recharge.msgActivateFail'))
  } finally {
    paying.value = false
  }
}

async function submitRedeem() {
  const code = redeemCode.value.trim()
  if (!code) {
    ElMessage.warning(t('recharge.msgCodeRequired'))
    return
  }
  redeeming.value = true
  try {
    const res = await clientBillingApi.redeem(code)
    redeemCode.value = ''
    if (res.kind === 'member') {
      ElMessage.success(
        t('recharge.msgRedeemMember')
          .replace('{plan}', res.planName || t('recharge.memberPlan'))
          .replace('{days}', String(res.days || 0)),
      )
    } else {
      ElMessage.success(t('recharge.msgRedeemBalance').replace('{balance}', res.balance.toFixed(2)))
    }
    summary.value = await clientBillingApi.summary()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('recharge.msgRedeemFail'))
  } finally {
    redeeming.value = false
  }
}

async function copyOrderNo() {
  const no = result.value?.orderNo
  if (!no) return
  try {
    await navigator.clipboard.writeText(no)
    ElMessage.success(t('recharge.msgOrderNoCopied'))
  } catch {
    ElMessage.warning(t('recharge.msgOrderNo').replace('{no}', no))
  }
}

onMounted(async () => {
  applyRouteTab()
  await load()
})
</script>

<template>
  <div v-loading="loading" class="recharge-page">
    <header class="page-head">
      <div>
        <h1>{{ t('recharge.title') }}</h1>
        <p>{{ t('recharge.subtitle') }}</p>
      </div>
      <div class="balance-box">
        <span>{{ t('recharge.balance') }}</span>
        <strong>¥{{ walletBalance.toFixed(2) }}</strong>
        <em v-if="currentPlan">{{ currentPlan.planName }}</em>
      </div>
    </header>

    <nav class="tabs">
      <span :class="{ active: tab === 'recharge' }" @click="tab = 'recharge'">{{ t('recharge.tabRecharge') }}</span>
      <span :class="{ active: tab === 'plans' }" @click="tab = 'plans'">{{ t('recharge.tabPlans') }}</span>
      <span :class="{ active: tab === 'redeem' }" @click="tab = 'redeem'">{{ t('recharge.tabRedeem') }}</span>
    </nav>

    <!-- 积分充值 -->
    <section v-if="tab === 'recharge'" class="card">
      <template v-if="allowRecharge">
        <h2>{{ t('recharge.chooseAmount') }}</h2>
        <div class="amounts">
          <span
            v-for="item in presets"
            :key="item"
            class="amount"
            :class="{ active: amount === item }"
            @click="amount = item"
          >
            ¥{{ item }}
          </span>
        </div>
        <div class="custom-amount">
          <span>{{ t('recharge.customAmount') }}</span>
          <el-input-number v-model="amount" :min="1" :max="1000000" :precision="2" controls-position="right" />
        </div>

        <h2>{{ t('recharge.chooseChannel') }}</h2>
        <div class="channels">
          <span
            v-for="item in channels"
            :key="item.value"
            class="channel"
            :class="{ active: channel === item.value }"
            @click="channel = item.value"
          >
            {{ item.label }}
          </span>
        </div>

        <div class="summary-line">
          <span>{{ t('recharge.payable') }}</span>
          <strong>¥{{ (amount || 0).toFixed(2) }}</strong>
        </div>
        <el-checkbox v-model="agreed" class="agreement-check">
          {{ t('login.agree') }}
          <a class="agreement-link" :href="paymentAgreementHref" target="_blank" rel="noopener" @click.stop>《{{ paymentAgreementTitle }}。</a>
        </el-checkbox>
        <el-button type="primary" size="large" :loading="paying" class="submit" @click="submitRecharge">
          {{ t('recharge.payNow') }}
        </el-button>
      </template>
      <el-empty v-else :description="t('recharge.rechargeDisabled')" />
    </section>

    <!-- 会员套餐 -->
    <section v-else-if="tab === 'plans'" class="plans">
      <div v-if="!plans.length" class="card"><el-empty :description="t('recharge.noPlans')" /></div>
      <template v-else>
        <div class="plan-grid">
          <article
            v-for="plan in plans"
            :key="plan.code"
            class="plan"
            :class="{ selected: selectedPlan?.code === plan.code }"
            @click="selectedPlan = plan"
          >
            <span v-if="currentPlan?.planCode === plan.code" class="current-tag">{{ t('recharge.currentPlan') }}</span>
            <h3>{{ plan.name }}</h3>
            <div class="price">
              <strong>¥{{ plan.price.toFixed(2) }}</strong>
              <span>{{ t('recharge.period').replace('{days}', String(plan.periodDays)) }}</span>
            </div>
            <p class="desc">{{ plan.description || t('recharge.planFallbackDesc') }}</p>
            <ul v-if="plan.features?.length">
              <li v-for="(feature, index) in plan.features" :key="index">{{ feature }}</li>
            </ul>
          </article>
        </div>

        <div class="card">
          <h2>{{ t('recharge.chooseChannel') }}</h2>
          <div class="channels">
            <span
              v-for="item in channels"
              :key="item.value"
              class="channel"
              :class="{ active: channel === item.value }"
              @click="channel = item.value"
            >
              {{ item.label }}
            </span>
          </div>
          <div class="summary-line">
            <span>{{ t('recharge.payable') }}{{ selectedPlan ? `， {selectedPlan.name}）` : '' }}</span>
            <strong>¥{{ (selectedPlan?.price ?? 0).toFixed(2) }}</strong>
          </div>
          <el-checkbox v-model="agreed" class="agreement-check">
            {{ t('login.agree') }}
            <a class="agreement-link" :href="paymentAgreementHref" target="_blank" rel="noopener" @click.stop>《{{ paymentAgreementTitle }}。</a>
          </el-checkbox>
          <el-button
            type="primary"
            size="large"
            :loading="paying"
            :disabled="!selectedPlan"
            class="submit"
            @click="buySelectedPlan"
          >
            {{ t('recharge.payAndActivate') }}
          </el-button>
        </div>
      </template>
    </section>

    <!-- 兑换卡密 -->
    <section v-else class="card">
      <h2>{{ t('recharge.tabRedeem') }}</h2>
      <p class="hint">{{ t('recharge.redeemHint') }}</p>
      <div class="redeem-row">
        <el-input v-model="redeemCode" maxlength="64" :placeholder="t('recharge.redeemPlaceholder')" />
        <el-button type="primary" :loading="redeeming" @click="submitRedeem">{{ t('recharge.redeemNow') }}</el-button>
      </div>
    </section>

    <!-- 下单结果：展示订单号与付款指式 -->
    <section v-if="result" class="card result">
      <h2>{{ t('recharge.orderSubmitted') }}</h2>
      <div class="rows">
        <div class="row"><span>{{ t('recharge.orderNo') }}</span><a @click="copyOrderNo">{{ result.orderNo }}{{ t('recharge.clickToCopy') }}</a></div>
        <div class="row"><span>{{ t('recharge.orderAmount') }}</span><strong>¥{{ result.amount.toFixed(2) }}</strong></div>
        <div class="row"><span>{{ t('recharge.payMethod') }}</span><span>{{ payLabel }}</span></div>
      </div>
      <p class="hint">
        {{ t('recharge.resultHint').replace('{channel}', payLabel) }}
      </p>
      <el-button v-if="result.status === 'pending'" type="primary" @click="startPayment(result)">{{ t('recharge.continuePay') }}</el-button>
    </section>

    <!-- 在线支付：微信扫码/支付宝跳转的扫码结果 -->
    <el-dialog v-model="payDialog" :title="t('recharge.scanPay')" width="340px" append-to-body>
      <div v-if="payIntent" class="pay-panel">
        <img v-if="payIntent.qrCode" :src="payIntent.qrCode" :alt="t('recharge.qrAlt')" class="pay-qr" />
        <p class="pay-amount">¥{{ payIntent.amount.toFixed(2) }}</p>
        <p class="pay-tip">
          {{ payIntent.channel === 'alipay' ? t('recharge.qrTipAlipay') : t('recharge.qrTipWechat') }}
        </p>
        <p class="pay-order">{{ t('recharge.orderNoLabel') }}{{ payIntent.orderNo }}</p>
        <p v-if="payIntent.remark" class="pay-remark">{{ payIntent.remark }}</p>
      </div>
      <template #footer>
        <el-button text @click="copyPayOrderNo">{{ t('recharge.copyOrderNo') }}</el-button>
        <el-button type="primary" :loading="checking" @click="checkPaid">{{ t('recharge.paidConfirm') }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.recharge-page {
  width: 100%;
  max-width: 960px;
}

.page-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 20px;
  margin-bottom: 20px;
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

.balance-box {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 2px;
  font-size: 12px;
  color: var(--site-muted, #536174);
}

.balance-box strong {
  font-size: 22px;
  color: var(--site-brand, #2f6bff);
}

.balance-box em {
  font-style: normal;
  font-size: 11.5px;
  color: var(--site-brand, #2f6bff);
}

.tabs {
  display: flex;
  gap: 8px;
  margin-bottom: 16px;
}

.tabs span {
  padding: 8px 18px;
  border-radius: 999px;
  font-size: 13.5px;
  cursor: pointer;
  color: var(--site-muted, #536174);
  border: 1px solid var(--site-line, #e5e9f2);
  background: var(--site-surface, #fff);
}

.tabs span.active {
  color: #fff;
  border-color: transparent;
  background: var(--site-brand, #2f6bff);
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
  font-size: 15px;
  color: var(--site-ink, #0f172a);
}

.card h2 ~ h2 {
  margin-top: 22px;
}

.amounts {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}

.amount {
  min-width: 96px;
  padding: 14px 10px;
  text-align: center;
  border-radius: 12px;
  font-size: 16px;
  font-weight: 600;
  cursor: pointer;
  color: var(--site-ink, #0f172a);
  border: 1px solid var(--site-line, #e5e9f2);
}

.amount.active {
  color: var(--site-brand, #2f6bff);
  border-color: var(--site-brand, #2f6bff);
  background: color-mix(in srgb, var(--site-brand, #2f6bff) 8%, transparent);
}

.custom-amount {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 14px;
  font-size: 13px;
  color: var(--site-muted, #536174);
}

.channels {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}

.channel {
  padding: 10px 18px;
  border-radius: 10px;
  font-size: 13px;
  cursor: pointer;
  color: var(--site-ink, #0f172a);
  border: 1px solid var(--site-line, #e5e9f2);
}

.channel.active {
  color: var(--site-brand, #2f6bff);
  border-color: var(--site-brand, #2f6bff);
  background: color-mix(in srgb, var(--site-brand, #2f6bff) 8%, transparent);
}

.summary-line {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  margin: 20px 0 12px;
  font-size: 13px;
  color: var(--site-muted, #536174);
}

.summary-line strong {
  font-size: 24px;
  color: var(--site-brand, #2f6bff);
}

.submit {
  width: 100%;
}

.agreement-check {
  margin: 0 0 12px;
  font-size: 13px;
  color: var(--site-muted, #536174);
}

.agreement-link {
  color: var(--site-brand, #2f6bff);
  text-decoration: none;
}

.agreement-link:hover {
  text-decoration: underline;
}

.plans {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.plan-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
  gap: 14px;
}

.plan {
  position: relative;
  padding: 20px;
  border-radius: 16px;
  border: 1px solid var(--site-line, #e5e9f2);
  background: var(--site-surface, #fff);
  cursor: pointer;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}

.plan.selected {
  border-color: var(--site-brand, #2f6bff);
  background: color-mix(in srgb, var(--site-brand, #2f6bff) 5%, var(--site-surface, #fff));
}

.plan h3 {
  margin: 0;
  font-size: 16px;
  color: var(--site-ink, #0f172a);
}

.plan .price {
  margin: 10px 0 6px;
}

.plan .price strong {
  font-size: 26px;
  color: var(--site-brand, #2f6bff);
}

.plan .price span {
  font-size: 12px;
  color: var(--site-muted, #536174);
}

.plan .desc {
  margin: 0 0 10px;
  font-size: 12.5px;
  color: var(--site-muted, #536174);
}

.plan ul {
  margin: 0;
  padding-left: 16px;
  font-size: 12.5px;
  color: var(--site-ink, #0f172a);
  line-height: 1.9;
}

.current-tag {
  position: absolute;
  top: 14px;
  right: 14px;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  color: #fff;
  background: var(--site-brand, #2f6bff);
}

.hint {
  margin: 0 0 12px;
  font-size: 12.5px;
  color: var(--site-muted, #536174);
}

.redeem-row {
  display: flex;
  gap: 10px;
}

.rows .row {
  display: flex;
  justify-content: space-between;
  gap: 16px;
  padding: 7px 0;
  font-size: 13px;
  color: var(--site-ink, #0f172a);
}

.rows .row > span:first-child {
  color: var(--site-muted, #536174);
}

.rows a {
  cursor: pointer;
  color: var(--site-brand, #2f6bff);
}

.result .hint {
  margin-top: 10px;
}

.pay-panel {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
}

.pay-qr {
  width: 200px;
  height: 200px;
  padding: 6px;
  border-radius: 12px;
  border: 1px solid var(--site-line, #e5e9f2);
  background: #fff;
}

.pay-amount {
  margin: 0;
  font-size: 22px;
  font-weight: 600;
  color: var(--site-brand, #2f6bff);
}

.pay-tip {
  margin: 0;
  font-size: 13px;
  color: var(--site-ink, #0f172a);
}

.pay-order,
.pay-remark {
  margin: 0;
  font-size: 12.5px;
  color: var(--site-muted, #536174);
  word-break: break-all;
  text-align: center;
}

@media (max-width: 720px) {
  .page-head {
    flex-direction: column;
    align-items: flex-start;
  }

  .balance-box {
    align-items: flex-start;
  }
}
</style>
