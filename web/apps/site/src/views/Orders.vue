<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { clientBillingApi, type ClientOrder } from '@cs/api-sdk'
import { dateLocale, t } from '../utils/i18n'

// 我的订单：充值、会员开通记录，待支付订单由站点确认到账。
const loading = ref(false)
const list = ref<ClientOrder[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 10
const status = ref('')

const STATUS: Record<string, { key: string; type: 'warning' | 'success' | 'info' }> = {
  pending: { key: 'orders.statusPending', type: 'warning' },
  paid: { key: 'orders.statusPaid', type: 'success' },
  cancelled: { key: 'orders.statusCancelled', type: 'info' },
  refunded: { key: 'orders.statusRefunded', type: 'info' },
}

const KIND: Record<string, string> = { recharge: 'orders.kindRecharge', subscription: 'orders.kindSubscription' }

const CHANNEL: Record<string, string> = {
  wechat: 'orders.channelWechat',
  alipay: 'orders.channelAlipay',
  wallet: 'orders.channelWallet',
  manual: 'orders.channelManual',
}

function statusOf(value: string) {
  const item = STATUS[value]
  return item ? { label: t(item.key), type: item.type } : { label: value || t('orders.statusUnknown'), type: 'info' as const }
}

function kindLabel(value: string) {
  const key = KIND[value]
  return key ? t(key) : value
}

function channelLabel(value: string) {
  const key = CHANNEL[value]
  return key ? t(key) : value
}

function formatTime(value: string) {
  if (!value) return '-'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString(dateLocale(), { hour12: false })
}

async function load() {
  loading.value = true
  try {
    const res = await clientBillingApi.orders({ page: page.value, pageSize, status: status.value || undefined })
    list.value = res.list
    total.value = res.total
  } finally {
    loading.value = false
  }
}

function changeStatus(next: string) {
  status.value = next
  page.value = 1
  void load()
}

onMounted(load)
</script>

<template>
  <div class="orders-page">
    <header class="page-head">
      <h1>{{ t('orders.title') }}</h1>
      <p>{{ t('orders.subtitle') }}</p>
    </header>

    <div class="filters">
      <span :class="{ active: status === '' }" @click="changeStatus('')">{{ t('orders.filterAll') }}</span>
      <span :class="{ active: status === 'pending' }" @click="changeStatus('pending')">{{ t('orders.filterPending') }}</span>
      <span :class="{ active: status === 'paid' }" @click="changeStatus('paid')">{{ t('orders.filterPaid') }}</span>
    </div>

    <div class="card">
      <el-table v-loading="loading" :data="list" :empty-text="t('orders.empty')">
        <el-table-column prop="orderNo" :label="t('orders.colOrderNo')" min-width="180" />
        <el-table-column :label="t('orders.colKind')" width="110">
          <template #default="{ row }">{{ kindLabel(row.kind) }}</template>
        </el-table-column>
        <el-table-column :label="t('orders.colAmount')" width="110">
          <template #default="{ row }">¥{{ row.amount.toFixed(2) }}</template>
        </el-table-column>
        <el-table-column :label="t('orders.colChannel')" width="110">
          <template #default="{ row }">{{ channelLabel(row.channel) || '-' }}</template>
        </el-table-column>
        <el-table-column :label="t('orders.colStatus')" width="100">
          <template #default="{ row }">
            <el-tag :type="statusOf(row.status).type" size="small">{{ statusOf(row.status).label }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="t('orders.colRemark')" min-width="140" show-overflow-tooltip>
          <template #default="{ row }">{{ row.remark || row.planName || '-' }}</template>
        </el-table-column>
        <el-table-column :label="t('orders.colCreatedAt')" min-width="170">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
      </el-table>

      <div v-if="total > pageSize" class="pager">
        <el-pagination
          v-model:current-page="page"
          :page-size="pageSize"
          :total="total"
          layout="prev, pager, next"
          @current-change="load"
        />
      </div>
    </div>
  </div>
</template>

<style scoped>
.orders-page {
  width: 100%;
  max-width: 1100px;
}

.page-head h1 {
  margin: 0;
  font-size: 24px;
  color: var(--site-ink, #0f172a);
}

.page-head p {
  margin: 8px 0 18px;
  font-size: 13px;
  color: var(--site-muted, #536174);
}

.filters {
  display: flex;
  gap: 8px;
  margin-bottom: 14px;
}

.filters span {
  padding: 7px 16px;
  border-radius: 999px;
  font-size: 13px;
  cursor: pointer;
  color: var(--site-muted, #536174);
  border: 1px solid var(--site-line, #e5e9f2);
  background: var(--site-surface, #fff);
}

.filters span.active {
  color: #fff;
  border-color: transparent;
  background: var(--site-brand, #2f6bff);
}

.card {
  padding: 16px 18px;
  border-radius: 16px;
  background: var(--site-surface, #fff);
  border: 1px solid var(--site-line, #e5e9f2);
}

.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}
</style>
