<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { billingApi, type BillingOverview, type ReconcileResult } from '@cs/api-sdk'

const loading = ref(false)
const data = ref<BillingOverview | null>(null)

const cards = computed(() => {
  const item = data.value
  return [
    { label: '租户总数', value: item?.tenantCount ?? 0, suffix: '个', hint: `有效订阅 ${item?.activeSubscriptions ?? 0} 个` },
    { label: '租户钱包余额', value: `¥${(item?.walletBalance ?? 0).toFixed(2)}`, suffix: '', hint: '全部租户余额合计' },
    { label: '本月充值收入', value: `¥${(item?.monthRecharge ?? 0).toFixed(2)}`, suffix: '', hint: '已确认到账金额' },
    { label: '本月进件收入', value: `¥${(item?.month.inboundAmount ?? 0).toFixed(2)}`, suffix: '', hint: `成本 ¥${(item?.month.costAmount ?? 0).toFixed(2)}` },
    { label: '待确认订单', value: item?.pendingOrders ?? 0, suffix: '笔', hint: '需平台确认到账' },
    { label: '本月 AI 调用', value: item?.month.requests ?? 0, suffix: '次', hint: `用量 ${(item?.month.quantity ?? 0).toFixed(2)}` },
  ]
})

async function load() {
  loading.value = true
  try {
    data.value = await billingApi.overview()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

const reconcileVisible = ref(false)
const reconcileLoading = ref(false)
const reconcile = ref<ReconcileResult | null>(null)

async function runReconcile() {
  reconcileLoading.value = true
  reconcileVisible.value = true
  try {
    reconcile.value = await billingApi.reconcile()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '对账失败')
  } finally {
    reconcileLoading.value = false
  }
}

async function closeAlert(id: string) {
  await billingApi.closeAlert(id)
  ElMessage.success('已关闭告警')
  if (reconcile.value) {
    reconcile.value.alerts = reconcile.value.alerts.filter((item) => item.id !== id)
  }
}

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="page-container">
    <section class="page-head">
      <div>
        <h2>经营看板</h2>
        <p>平台侧收入、成本与用量概览。进件收入按租户实际扣减金额统计，成本按三层价格快照复算。</p>
      </div>
      <div class="head-actions">
        <el-tooltip content="平台毛利 = 进件收入 + 本月订阅收入 − 成本" placement="bottom">
          <el-tag type="success" effect="plain">平台毛利 ¥{{ (data?.platformMargin ?? 0).toFixed(2) }}</el-tag>
        </el-tooltip>
        <el-button :loading="reconcileLoading" @click="runReconcile">对账检查</el-button>
      </div>
    </section>

    <div class="stat-grid">
      <div v-for="card in cards" :key="card.label" class="stat-card">
        <span class="stat-card__label">{{ card.label }}</span>
        <strong class="stat-card__value">{{ card.value }}<small v-if="card.suffix">{{ card.suffix }}</small></strong>
        <span class="stat-card__hint">{{ card.hint }}</span>
      </div>
    </div>

    <div class="content-grid">
      <section class="cs-card panel">
        <header class="panel-head">
          <h3>本月能力用量</h3>
        </header>
        <el-table :data="data?.month.byCapability || []">
          <el-table-column prop="capability" label="能力" min-width="120" />
          <el-table-column prop="requests" label="调用次数" min-width="110" />
          <el-table-column label="用量" min-width="110">
            <template #default="{ row }">{{ row.quantity }}</template>
          </el-table-column>
          <el-table-column label="进件金额" min-width="130">
            <template #default="{ row }">¥{{ row.inboundAmount }}</template>
          </el-table-column>
          <el-table-column label="零售金额" min-width="130">
            <template #default="{ row }">¥{{ row.retailAmount }}</template>
          </el-table-column>
        </el-table>
      </section>

      <section class="cs-card panel">
        <header class="panel-head">
          <h3>用量 TOP 租户</h3>
        </header>
        <el-table :data="data?.topTenants || []">
          <el-table-column label="租户" min-width="160">
            <template #default="{ row }">{{ row.tenantName || row.tenantId }}</template>
          </el-table-column>
          <el-table-column prop="requests" label="调用" min-width="100" />
          <el-table-column label="进件金额" min-width="120">
            <template #default="{ row }">¥{{ row.inbound }}</template>
          </el-table-column>
        </el-table>
        <p v-if="!data?.topTenants?.length" class="empty">本月暂无用量数据</p>
      </section>
    </div>

    <el-dialog v-model="reconcileVisible" title="对账检查" width="720px">
      <div v-loading="reconcileLoading">
        <template v-if="reconcile">
          <el-alert
            :type="reconcile.healthy ? 'success' : 'warning'"
            :closable="false"
            show-icon
            :title="reconcile.healthy ? '双账本一致，未发现差异' : '发现账务差异，请核对下方明细'"
          />
          <div class="reconcile-summary">
            <span>平台用量金额 ¥{{ reconcile.platformUsage.toFixed(4) }}</span>
            <span>平台账本净额 ¥{{ reconcile.platformLedger.toFixed(4) }}</span>
            <span>差异 ¥{{ reconcile.platformDiff.toFixed(4) }}</span>
            <span>钱包异常 {{ reconcile.walletIssues }} 个</span>
          </div>
          <el-table :data="reconcile.walletRows" size="small" empty-text="租户钱包余额与流水一致">
            <el-table-column label="租户" min-width="150">
              <template #default="{ row }">{{ row.tenantName || row.tenantId }}</template>
            </el-table-column>
            <el-table-column label="钱包余额" width="120">
              <template #default="{ row }">¥{{ row.walletBalance.toFixed(4) }}</template>
            </el-table-column>
            <el-table-column label="流水净额" width="120">
              <template #default="{ row }">¥{{ row.ledgerNet.toFixed(4) }}</template>
            </el-table-column>
            <el-table-column label="差异" width="110">
              <template #default="{ row }">
                <span class="diff">¥{{ row.diff.toFixed(4) }}</span>
              </template>
            </el-table-column>
          </el-table>
          <div v-if="reconcile.alerts.length" class="alert-list">
            <div v-for="alert in reconcile.alerts" :key="alert.id" class="alert-row">
              <el-tag :type="alert.level === 'error' ? 'danger' : 'warning'" size="small">{{ alert.kind }}</el-tag>
              <span class="alert-msg">{{ alert.message }}</span>
              <el-button link type="primary" @click="closeAlert(alert.id)">关闭</el-button>
            </div>
          </div>
          <p v-else class="empty">暂无未处理告警</p>
        </template>
      </div>
      <template #footer>
        <el-button @click="reconcileVisible = false">关闭</el-button>
        <el-button type="primary" :loading="reconcileLoading" @click="runReconcile">重新检查</el-button>
      </template>
    </el-dialog>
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
  align-items: center;
  gap: 10px;
}

.reconcile-summary {
  display: flex;
  flex-wrap: wrap;
  gap: 18px;
  margin: 14px 0;
  font-size: 13px;
}

.diff {
  color: #d93025;
  font-weight: 600;
}

.alert-list {
  margin-top: 14px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.alert-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.alert-msg {
  flex: 1;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.stat-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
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

.stat-card__label {
  font-size: 12px;
  color: var(--cs-muted);
}

.stat-card__value {
  font-size: 24px;
  font-weight: 650;
}

.stat-card__value small {
  margin-left: 2px;
  font-size: 12px;
  color: var(--cs-muted);
}

.stat-card__hint {
  font-size: 11.5px;
  color: #98a3b2;
}

.content-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}

.panel {
  padding: 16px;
}

.panel :deep(.el-table) {
  width: 100%;
  font-size: 14px;
}

.panel :deep(.el-table th.el-table__cell) {
  font-size: 13.5px;
}

.panel-head {
  margin-bottom: 10px;
}

.panel-head h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
}

.empty {
  margin: 12px 0 0;
  font-size: 12px;
  color: var(--cs-muted);
}

@media (max-width: 1100px) {
  .stat-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .content-grid {
    grid-template-columns: 1fr;
  }
}
</style>
