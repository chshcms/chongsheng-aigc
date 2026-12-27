<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { appApi, billingApi, type AppOrderView, type BillingOrder } from '@cs/api-sdk'
import { useIsMobile } from '@/composables/useResponsive'
import TableActions from '@/components/TableActions.vue'

const isMobile = useIsMobile()

const activeTab = ref<'billing' | 'app'>('billing')

const loading = ref(false)
const orders = ref<BillingOrder[]>([])
const total = ref(0)
const query = reactive({ page: 1, pageSize: 10, status: '', kind: '' })

const statusMap: Record<string, { label: string; type: 'success' | 'warning' | 'info' | 'danger' }> = {
  pending: { label: '待确认', type: 'warning' },
  paid: { label: '已完成', type: 'success' },
  canceled: { label: '已取消', type: 'info' },
}

const appLoading = ref(false)
const appOrders = ref<AppOrderView[]>([])
const appStatus = ref('')

const appStatusMap: Record<string, { label: string; type: 'success' | 'warning' | 'info' }> = {
  pending: { label: '待确认', type: 'warning' },
  paid: { label: '已开通', type: 'success' },
  canceled: { label: '已取消', type: 'info' },
}

const channelLabel: Record<string, string> = {
  free: '免费',
  wallet: '余额',
  alipay: '支付宝',
  wechat: '微信',
  manual: '线下',
}

function kindLabel(kind: string) {
  return kind === 'subscription' ? '套餐订阅' : '钱包充值'
}

async function load() {
  loading.value = true
  try {
    const res = await billingApi.platformOrders({
      page: query.page,
      pageSize: query.pageSize,
      status: query.status || undefined,
      kind: query.kind || undefined,
    })
    orders.value = res.list
    total.value = res.total
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

async function loadAppOrders() {
  appLoading.value = true
  try {
    appOrders.value = await appApi.orders({ status: appStatus.value || undefined })
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '应用订单加载失败')
  } finally {
    appLoading.value = false
  }
}

function onTabChange(name: string | number) {
  if (name === 'app') {
    void loadAppOrders()
  }
}

function onFilter() {
  query.page = 1
  load()
}

async function pay(order: BillingOrder) {
  try {
    const { value } = await ElMessageBox.prompt(
      `确认已收到「${order.tenantName || order.tenantId}」的 ${kindLabel(order.kind)} 款项 ¥${order.amount}？请填写到账依据。`,
      '确认到账',
      {
        type: 'warning',
        inputPlaceholder: '例如：银行回单 / 流水号',
        inputValidator: (v: string) => (v && v.trim() ? true : '请填写到账依据'),
      },
    )
    await billingApi.payOrder(order.id, value.trim())
    ElMessage.success('已确认到账')
    await load()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

async function cancel(order: BillingOrder) {
  try {
    await ElMessageBox.confirm('确认取消该订单？', '取消订单', { type: 'warning' })
    await billingApi.cancelOrder(order.id)
    ElMessage.success('已取消')
    await load()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

async function confirmAppOrder(order: AppOrderView) {
  try {
    await appApi.confirmOrder(order.id)
    ElMessage.success('已确认到账并开通应用')
    await loadAppOrders()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '确认失败')
  }
}

async function cancelAppOrder(order: AppOrderView) {
  try {
    await ElMessageBox.confirm(`确定取消「${order.appName}」订单 ${order.orderNo}？`, '取消订单', { type: 'warning' })
    await appApi.cancelOrder(order.id)
    ElMessage.success('订单已取消')
    await loadAppOrders()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

onMounted(load)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>订单管理</h2>
        <p>租户发起的充值、套餐订阅与应用购买订单统一在此处理；确认到账后自动入账、开通套餐或应用。</p>
      </div>
    </section>

    <section class="cs-card table-card">
      <div class="order-head">
        <el-tabs v-model="activeTab" class="order-tabs" @tab-change="onTabChange">
          <el-tab-pane label="充值 / 套餐" name="billing" />
          <el-tab-pane label="应用开通" name="app" />
        </el-tabs>
        <div class="order-filters">
          <template v-if="activeTab === 'billing'">
            <el-select v-model="query.kind" placeholder="全部类型" clearable style="width: 130px" @change="onFilter">
              <el-option label="钱包充值" value="recharge" />
              <el-option label="套餐订阅" value="subscription" />
            </el-select>
            <el-select v-model="query.status" placeholder="全部状态" clearable style="width: 130px" @change="onFilter">
              <el-option label="待确认" value="pending" />
              <el-option label="已完成" value="paid" />
              <el-option label="已取消" value="canceled" />
            </el-select>
          </template>
          <template v-else>
            <el-select v-model="appStatus" placeholder="全部状态" clearable style="width: 130px" @change="loadAppOrders">
              <el-option label="待确认" value="pending" />
              <el-option label="已开通" value="paid" />
              <el-option label="已取消" value="canceled" />
            </el-select>
            <el-button @click="loadAppOrders">刷新</el-button>
          </template>
        </div>
      </div>

      <template v-if="activeTab === 'billing'">
        <el-table v-loading="loading" :data="orders" row-key="id">
          <el-table-column prop="orderNo" label="订单号" min-width="200" />
          <el-table-column label="站点/租户" min-width="160">
            <template #default="{ row }">{{ row.tenantName || row.tenantId }}</template>
          </el-table-column>
          <el-table-column label="类型" width="120">
            <template #default="{ row }">{{ kindLabel(row.kind) }}</template>
          </el-table-column>
          <el-table-column label="内容" min-width="160">
            <template #default="{ row }">
              <span>{{ row.kind === 'subscription' ? `套餐 ${row.planCode}` : '钱包充值' }}</span>
              <small v-if="row.remark" class="muted"> · {{ row.remark }}</small>
            </template>
          </el-table-column>
          <el-table-column label="金额" width="120">
            <template #default="{ row }">
              <span class="amount">¥{{ row.amount }}</span>
            </template>
          </el-table-column>
          <el-table-column label="支付方式" width="110">
            <template #default="{ row }">{{ channelLabel[row.channel] || row.channel }}</template>
          </el-table-column>
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <el-tag :type="statusMap[row.status]?.type || 'info'" size="small">
                {{ statusMap[row.status]?.label || row.status }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="创建时间" min-width="170">
            <template #default="{ row }">{{ new Date(row.createdAt).toLocaleString('zh-CN') }}</template>
          </el-table-column>
          <el-table-column label="操作" :width="isMobile ? 84 : 110" fixed="right">
            <template #default="{ row }">
              <TableActions
                v-if="row.status === 'pending'"
                :actions="[
                  {
                    key: 'pay',
                    label: '补单',
                    perm: 'platform:billing:order:review',
                    onClick: () => pay(row),
                  },
                  {
                    key: 'cancel',
                    label: '取消',
                    type: 'danger',
                    perm: 'platform:billing:order:review',
                    onClick: () => cancel(row),
                  },
                ]"
              />
              <span v-else class="muted">已处理</span>
            </template>
          </el-table-column>
        </el-table>
        <div class="pager">
          <el-pagination
            v-model:current-page="query.page"
            v-model:page-size="query.pageSize"
            layout="total, prev, pager, next"
            :total="total"
            @current-change="load"
          />
        </div>
      </template>

      <template v-else>
        <el-table v-loading="appLoading" :data="appOrders" row-key="id">
          <el-table-column prop="orderNo" label="订单号" min-width="200" />
          <el-table-column label="站点/租户" min-width="150">
            <template #default="{ row }">{{ row.tenantName || row.tenantId }}</template>
          </el-table-column>
          <el-table-column prop="appName" label="应用" min-width="140" />
          <el-table-column label="金额" width="110">
            <template #default="{ row }">
              <span :class="{ amount: row.amount > 0 }">{{ row.amount > 0 ? `¥${row.amount}` : '免费' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="支付方式" width="110">
            <template #default="{ row }">{{ channelLabel[row.channel] || row.channel }}</template>
          </el-table-column>
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <el-tag :type="appStatusMap[row.status]?.type || 'info'" size="small">
                {{ appStatusMap[row.status]?.label || row.status }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="下单时间" min-width="170">
            <template #default="{ row }">{{ new Date(row.createdAt).toLocaleString('zh-CN') }}</template>
          </el-table-column>
          <el-table-column label="操作" :width="isMobile ? 84 : 100" fixed="right">
            <template #default="{ row }">
              <TableActions
                v-if="row.status === 'pending'"
                :actions="[
                  {
                    key: 'confirm',
                    label: '补单',
                    perm: 'platform:app:order:manage',
                    onClick: () => confirmAppOrder(row),
                  },
                  {
                    key: 'cancel',
                    label: '取消',
                    type: 'danger',
                    perm: 'platform:app:order:manage',
                    onClick: () => cancelAppOrder(row),
                  },
                ]"
              />
              <span v-else class="muted">已处理</span>
            </template>
          </el-table-column>
        </el-table>
      </template>
    </section>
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

.table-card {
  padding: 8px 14px 14px;
}

.order-head {
  position: relative;
}

.order-tabs :deep(.el-tabs__header) {
  margin-bottom: 8px;
}

.order-filters {
  position: absolute;
  top: 0;
  right: 0;
  height: 40px;
  display: flex;
  align-items: center;
  gap: 10px;
}

@media (max-width: 768px) {
  .order-filters {
    position: static;
    height: auto;
    width: 100%;
    flex-wrap: wrap;
    padding-bottom: 8px;
  }

  .order-filters :deep(.el-select) {
    flex: 1 1 120px;
    width: auto !important;
  }
}

.amount {
  font-weight: 600;
  color: #2563eb;
}

.muted {
  color: var(--cs-muted);
  font-size: 12px;
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 12px;
}
</style>
