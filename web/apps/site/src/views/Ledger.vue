<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { clientBillingApi, type ClientLedger } from '@cs/api-sdk'
import { dateLocale, t } from '../utils/i18n'

// 余额记录：充值入账、创作消费等流水明细。
const loading = ref(false)
const list = ref<ClientLedger[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 15

const TYPE: Record<string, string> = {
  recharge: 'ledger.typeRecharge',
  consume: 'ledger.typeConsume',
  grant: 'ledger.typeGrant',
  refund: 'ledger.typeRefund',
  adjust: 'ledger.typeAdjust',
}

const CAPABILITY: Record<string, string> = {
  chat: 'ledger.capChat',
  image: 'ledger.capImage',
  video: 'ledger.capVideo',
  music: 'ledger.capMusic',
  speech: 'ledger.capSpeech',
  membership: 'ledger.capMembership',
  recharge: 'ledger.capRecharge',
}

function typeLabel(value: string) {
  const key = TYPE[value]
  return key ? t(key) : ''
}

function label(row: ClientLedger) {
  const capKey = CAPABILITY[row.capability]
  return (capKey ? t(capKey) : '') || typeLabel(row.type) || row.type
}

function formatTime(value: string) {
  if (!value) return '-'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString(dateLocale(), { hour12: false })
}

// 计费精度4 位小数（token/字计费金额很小），统一展示 4 位，
// 避免四舍五入后与 AI 日志金额、相邻流水的余额对不上
function formatAmount(value: number) {
  return Math.abs(Number(value) || 0).toFixed(4)
}

async function load() {
  loading.value = true
  try {
    const res = await clientBillingApi.ledger({ page: page.value, pageSize })
    list.value = res.list
    total.value = res.total
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="ledger-page">
    <header class="page-head">
      <h1>{{ t('ledger.title') }}</h1>
      <p>{{ t('ledger.subtitle') }}</p>
    </header>

    <div class="card">
      <el-table v-loading="loading" :data="list" :empty-text="t('ledger.empty')">
        <el-table-column :label="t('ledger.colType')" width="120">
          <template #default="{ row }">{{ label(row) }}</template>
        </el-table-column>
        <el-table-column :label="t('ledger.colAmount')" width="120">
          <template #default="{ row }">
            <span :class="row.amount >= 0 ? 'plus' : 'minus'">
              {{ row.amount >= 0 ? '+' : '-' }}{{ formatAmount(row.amount) }}
            </span>
          </template>
        </el-table-column>
        <el-table-column :label="t('ledger.colBalanceAfter')" width="130">
          <template #default="{ row }">¥{{ formatAmount(row.balanceAfter) }}</template>
        </el-table-column>
        <el-table-column :label="t('ledger.colDirection')" width="100">
          <template #default="{ row }">{{ typeLabel(row.type) || row.type }}</template>
        </el-table-column>
        <el-table-column :label="t('ledger.colRemark')" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">{{ row.remark || '-' }}</template>
        </el-table-column>
        <el-table-column :label="t('ledger.colTime')" min-width="170">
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
.ledger-page {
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

.card {
  padding: 16px 18px;
  border-radius: 16px;
  background: var(--site-surface, #fff);
  border: 1px solid var(--site-line, #e5e9f2);
}

.plus {
  color: #16a34a;
  font-weight: 600;
}

.minus {
  color: #dc2626;
  font-weight: 600;
}

.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}
</style>
