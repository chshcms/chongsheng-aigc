<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { billingApi, type BillingLedger, type BillingOrder, type BillingSummary, type PaymentIntent } from '@cs/api-sdk'
import PaymentDialog from '../../../components/PaymentDialog.vue'

const loading = ref(false)
const submitting = ref(false)
const summary = ref<BillingSummary | null>(null)
const orders = ref<BillingOrder[]>([])
const orderTotal = ref(0)
const ledger = ref<BillingLedger[]>([])
const ledgerTotal = ref(0)
const tab = ref('orders')
const orderQuery = reactive({ page: 1, pageSize: 8, status: '' })
const ledgerQuery = reactive({ page: 1, pageSize: 10, type: '' })
const rechargeVisible = ref(false)
const rechargeForm = reactive({ amount: 100, remark: '', channel: 'alipay' })
const paymentVisible = ref(false)
const paymentIntent = ref<PaymentIntent | null>(null)
const channels = ref({ alipay: false, wechat: false })
const redeemVisible = ref(false)
const redeemSubmitting = ref(false)
const redeemForm = reactive({ code: '' })

const statusMap: Record<string, { label: string; type: 'success' | 'warning' | 'info' }> = {
  pending: { label: '待确认', type: 'warning' },
  paid: { label: '已完成', type: 'success' },
  canceled: { label: '已取消', type: 'info' },
}

const ledgerTypeMap: Record<string, string> = {
  recharge: '充值',
  consume: '消费',
  refund: '退款',
  subscription: '订阅',
}

const channelLabel: Record<string, string> = {
  wallet: '余额',
  alipay: '支付宝',
  wechat: '微信',
  manual: '线下转账',
  free: '免费',
}

async function loadSummary() {
  summary.value = await billingApi.summary()
}

async function loadOrders() {
  const res = await billingApi.orders({
    page: orderQuery.page,
    pageSize: orderQuery.pageSize,
    status: orderQuery.status || undefined,
  })
  orders.value = res.list
  orderTotal.value = res.total
}

async function loadLedger() {
  const res = await billingApi.ledger({
    page: ledgerQuery.page,
    pageSize: ledgerQuery.pageSize,
    type: ledgerQuery.type || undefined,
  })
  ledger.value = res.list.filter((row) => row.accountScope === 'tenant')
  ledgerTotal.value = res.total
}

async function load() {
  loading.value = true
  try {
    await Promise.all([loadSummary(), loadOrders(), loadLedger()])
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

async function loadChannels() {
  try {
    channels.value = await billingApi.payChannels()
  } catch {
    channels.value = { alipay: false, wechat: false }
  }
}

function defaultChannel() {
  if (channels.value.alipay) return 'alipay'
  if (channels.value.wechat) return 'wechat'
  return 'manual'
}

function openRecharge() {
  rechargeForm.amount = 100
  rechargeForm.remark = ''
  rechargeForm.channel = defaultChannel()
  rechargeVisible.value = true
}

async function submitRecharge() {
  if (!rechargeForm.amount || rechargeForm.amount <= 0) {
    ElMessage.warning('请输入正确的充值金额')
    return
  }
  if (rechargeForm.channel === 'alipay' && !channels.value.alipay) {
    ElMessage.warning('平台未开启支付宝收款')
    return
  }
  if (rechargeForm.channel === 'wechat' && !channels.value.wechat) {
    ElMessage.warning('平台未开启微信收款')
    return
  }
  submitting.value = true
  try {
    const order = await billingApi.recharge(Number(rechargeForm.amount), rechargeForm.remark, rechargeForm.channel)
    rechargeVisible.value = false
    tab.value = 'orders'
    if (rechargeForm.channel === 'alipay' || rechargeForm.channel === 'wechat') {
      const intent = await billingApi.tenantPaymentIntent(order.id)
      if (intent.enabled) {
        paymentIntent.value = intent
        paymentVisible.value = true
        return
      }
      ElMessage.warning(intent.remark || `已生成充值订单 ${order.orderNo}，请等待平台确认到账`)
    } else {
      ElMessage.success(`已生成充值订单 ${order.orderNo}，请等待平台确认到账`)
    }
    await loadOrders()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '提交失败')
  } finally {
    submitting.value = false
  }
}

async function onPaid() {
  paymentIntent.value = null
  await load()
}

async function cancelOrder(order: BillingOrder) {
  try {
    await ElMessageBox.confirm('确认取消该订单？', '取消订单', { type: 'warning' })
    await billingApi.cancelOwnOrder(order.id)
    ElMessage.success('已取消')
    await loadOrders()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

function openRedeem() {
  redeemForm.code = ''
  redeemVisible.value = true
}

async function submitRedeem() {
  if (!redeemForm.code.trim()) {
    ElMessage.warning('请输入兑换码')
    return
  }
  redeemSubmitting.value = true
  try {
    const res = await billingApi.redeem(redeemForm.code.trim())
    ElMessage.success(`兑换成功，已充值 ¥${res.amount}，当前余额 ¥${res.balance.toFixed(2)}`)
    redeemVisible.value = false
    await Promise.all([loadSummary(), loadLedger()])
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '兑换失败')
  } finally {
    redeemSubmitting.value = false
  }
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
        <h2>钱包与账单</h2>
        <p>钱包用于支付套餐额度外的用量。充值与订阅均生成待确认订单，由平台线下确认到账后自动入账。</p>
      </div>
      <div class="head-actions">
        <el-button v-perm="'admin:billing:order:create'" @click="openRedeem">兑换码</el-button>
        <el-button v-perm="'admin:billing:order:create'" type="primary" @click="openRecharge">充值</el-button>
      </div>
    </section>

    <div class="stat-grid">
      <div class="stat-card">
        <span>可用余额</span>
        <strong>¥{{ (summary?.wallet.balance ?? 0).toFixed(2) }}</strong>
        <small>币种 {{ summary?.wallet.currency || 'CNY' }}</small>
      </div>
      <div class="stat-card">
        <span>累计充值</span>
        <strong>¥{{ (summary?.wallet.totalRecharge ?? 0).toFixed(2) }}</strong>
        <small>含平台赠送</small>
      </div>
      <div class="stat-card">
        <span>累计消费</span>
        <strong>¥{{ (summary?.wallet.totalSpend ?? 0).toFixed(2) }}</strong>
        <small>按进件价结算</small>
      </div>
      <div class="stat-card">
        <span>本月消费</span>
        <strong>¥{{ (summary?.month.inboundAmount ?? 0).toFixed(2) }}</strong>
        <small>本月已结算用量</small>
      </div>
    </div>

    <section class="cs-card">
      <div class="table-head">
        <div class="tabs">
          <span class="tab-item" :class="{ active: tab === 'orders' }" @click="tab = 'orders'">订单</span>
          <span class="tab-item" :class="{ active: tab === 'ledger' }" @click="tab = 'ledger'">账单流水</span>
        </div>
        <div class="filter">
          <el-select v-if="tab === 'orders'" v-model="orderQuery.status" placeholder="全部状态" clearable style="width: 140px" @change="loadOrders">
            <el-option label="待确认" value="pending" />
            <el-option label="已完成" value="paid" />
            <el-option label="已取消" value="canceled" />
          </el-select>
          <el-select v-else v-model="ledgerQuery.type" placeholder="全部类型" clearable style="width: 140px" @change="loadLedger">
            <el-option label="充值" value="recharge" />
            <el-option label="消费" value="consume" />
            <el-option label="退款" value="refund" />
          </el-select>
        </div>
      </div>

      <div v-show="tab === 'orders'">
        <el-table :data="orders" size="small">
          <el-table-column prop="orderNo" label="订单号" min-width="190" />
          <el-table-column label="类型" width="110">
            <template #default="{ row }">{{ row.kind === 'subscription' ? '套餐订阅' : '钱包充值' }}</template>
          </el-table-column>
          <el-table-column label="金额" width="110">
            <template #default="{ row }">¥{{ row.amount }}</template>
          </el-table-column>
          <el-table-column label="支付方式" width="110">
            <template #default="{ row }">{{ channelLabel[row.channel] || row.channel }}</template>
          </el-table-column>
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <el-tag :type="statusMap[row.status]?.type || 'info'" size="small">
                {{ statusMap[row.status]?.label || row.status }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="创建时间" min-width="170">
            <template #default="{ row }">{{ new Date(row.createdAt).toLocaleString('zh-CN') }}</template>
          </el-table-column>
          <el-table-column label="操作" width="90">
            <template #default="{ row }">
              <el-button
                v-if="row.status === 'pending'"
                v-perm="'admin:billing:order:create'"
                link
                type="danger"
                @click="cancelOrder(row)"
              >
                取消
              </el-button>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
        </el-table>
        <div class="pager">
          <el-pagination
            v-model:current-page="orderQuery.page"
            :page-size="orderQuery.pageSize"
            layout="total, prev, pager, next"
            :total="orderTotal"
            @current-change="loadOrders"
          />
        </div>
      </div>

      <div v-show="tab === 'ledger'">
        <el-table :data="ledger" size="small">
          <el-table-column label="时间" min-width="170">
            <template #default="{ row }">{{ new Date(row.createdAt).toLocaleString('zh-CN') }}</template>
          </el-table-column>
          <el-table-column label="类型" width="90">
            <template #default="{ row }">{{ ledgerTypeMap[row.type] || row.type }}</template>
          </el-table-column>
          <el-table-column label="金额" width="120">
            <template #default="{ row }">
              <span :class="row.amount >= 0 ? 'income' : 'expense'">
                {{ row.amount >= 0 ? '+' : '' }}{{ row.amount.toFixed(4) }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="余额" width="120">
            <template #default="{ row }">¥{{ row.balanceAfter.toFixed(4) }}</template>
          </el-table-column>
          <el-table-column label="能力" width="130">
            <template #default="{ row }">{{ row.capability || '-' }}</template>
          </el-table-column>
          <el-table-column prop="remark" label="备注" min-width="180" show-overflow-tooltip />
        </el-table>
        <div class="pager">
          <el-pagination
            v-model:current-page="ledgerQuery.page"
            :page-size="ledgerQuery.pageSize"
            layout="total, prev, pager, next"
            :total="ledgerTotal"
            @current-change="loadLedger"
          />
        </div>
      </div>
    </section>

    <el-dialog v-model="rechargeVisible" title="钱包充值" width="480px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="充值金额（元）">
          <el-input-number v-model="rechargeForm.amount" :min="1" :step="100" :precision="2" controls-position="right" />
        </el-form-item>
        <el-form-item label="支付方式">
          <el-radio-group v-model="rechargeForm.channel">
            <el-radio value="alipay" :disabled="!channels.alipay">
              支付宝{{ channels.alipay ? '' : '（未开启）' }}
            </el-radio>
            <el-radio value="wechat" :disabled="!channels.wechat">
              微信支付{{ channels.wechat ? '' : '（未开启）' }}
            </el-radio>
            <el-radio value="manual">线下转账</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="rechargeForm.remark" placeholder="如：对公转账单号" />
        </el-form-item>
        <p class="hint">支付宝/微信将调起在线收银台，支付完成后余额自动到账；线下转账需等待平台确认。</p>
      </el-form>
      <template #footer>
        <el-button @click="rechargeVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitRecharge">提交充值</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="redeemVisible" title="兑换卡密" width="440px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="兑换码">
          <el-input v-model="redeemForm.code" placeholder="请输入卡密，如 ABCD-EFGH-IJKL-MNOP" />
        </el-form-item>
        <p class="hint">兑换成功后，卡密面额将直接充值进当前租户钱包余额。</p>
      </el-form>
      <template #footer>
        <el-button @click="redeemVisible = false">取消</el-button>
        <el-button type="primary" :loading="redeemSubmitting" @click="submitRedeem">立即兑换</el-button>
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
  max-width: 880px;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.head-actions {
  display: flex;
  gap: 10px;
  flex-shrink: 0;
}

.stat-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
  margin-bottom: 16px;
}

.stat-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 18px;
  border-radius: 14px;
  background: #fff;
  border: 1px solid var(--cs-border, #e8edf3);
}

.stat-card span {
  font-size: 12px;
  color: var(--cs-muted);
}

.stat-card strong {
  font-size: 22px;
  font-weight: 650;
}

.stat-card small {
  font-size: 11.5px;
  color: #98a3b2;
}

.cs-card {
  padding: 0 16px 16px;
}

/* 标签栏与筛选同在标题行，筛选靠右对齐。 */
.table-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 12px;
  border-bottom: 1px solid var(--el-border-color-light);
}

.tabs {
  display: flex;
  gap: 32px;
}

.tab-item {
  position: relative;
  height: 56px;
  line-height: 56px;
  font-size: 14px;
  color: var(--el-text-color-regular);
  cursor: pointer;
  user-select: none;
  transition: color 0.2s;
}

.tab-item:hover {
  color: var(--el-color-primary);
}

.tab-item.active {
  color: var(--el-color-primary);
  font-weight: 600;
}

.tab-item.active::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  bottom: -1px;
  height: 2px;
  border-radius: 2px;
  background: var(--el-color-primary);
}

.filter {
  display: flex;
  align-items: center;
  flex-shrink: 0;
}

.cs-card :deep(.el-table__cell) {
  padding: 10px 0;
}

.income {
  color: #059669;
  font-weight: 600;
}

.expense {
  color: #dc2626;
  font-weight: 600;
}

.muted {
  color: var(--cs-muted);
  font-size: 12px;
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 10px;
}

.hint {
  margin: 0;
  font-size: 11.5px;
  color: #98a3b2;
}

@media (max-width: 1100px) {
  .stat-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 760px) {
  .table-head {
    flex-wrap: wrap;
    gap: 8px;
  }

  .filter {
    width: 100%;
    padding-bottom: 8px;
  }
}
</style>
