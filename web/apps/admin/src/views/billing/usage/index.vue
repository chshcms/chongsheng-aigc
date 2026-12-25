<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { billingApi, type BillingSummary, type BillingUsage } from '@cs/api-sdk'

const loading = ref(false)
const summary = ref<BillingSummary | null>(null)
const rows = ref<BillingUsage[]>([])
const total = ref(0)
const query = reactive({ page: 1, pageSize: 10, capability: '' })

const capabilityOptions = [
  { value: 'chat', label: '对话' },
  { value: 'image', label: '生图' },
  { value: 'video', label: '视频' },
  { value: 'audio', label: '音频生成' },
  { value: 'tts', label: '语音合成' },
  { value: 'asr', label: '语音识别' },
  { value: 'music', label: '音乐生成' },
  { value: 'digital_human', label: '数字人' },
  { value: 'realtime_digital_human', label: '实时数字人' },
  { value: 'voice_clone', label: '声音复刻' },
  { value: 'embedding', label: '向量' },
  { value: 'rerank', label: '重排' },
  { value: 'moderation', label: '内容审核' },
]

// 能力用量分布：展示全部能力，本月无用量时显示为 0，避免遗漏。
const capabilityBars = computed(() => {
  const used = new Map((summary.value?.month.byCapability || []).map((item) => [item.capability, item]))
  return capabilityOptions.map((opt) => used.get(opt.value) || {
    capability: opt.value,
    requests: 0,
    quantity: 0,
    inboundAmount: 0,
    retailAmount: 0,
  })
})

const maxCapabilityRequests = computed(() => {
  return Math.max(1, ...capabilityBars.value.map((item) => item.requests))
})

function capLabel(cap: string) {
  return capabilityOptions.find((item) => item.value === cap)?.label || cap
}

async function loadSummary() {
  summary.value = await billingApi.summary()
}

async function loadUsage() {
  const res = await billingApi.usage({
    page: query.page,
    pageSize: query.pageSize,
    capability: query.capability || undefined,
  })
  rows.value = res.list
  total.value = res.total
}

async function load() {
  loading.value = true
  try {
    await Promise.all([loadSummary(), loadUsage()])
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function onFilter() {
  query.page = 1
  loadUsage()
}

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="page-container">
    <section class="page-head">
      <div>
        <h2>用量报表</h2>
        <p>按自然月统计 AI 调用量、进件成本与零售金额。每条明细保存价格版本快照，可逐条核对。</p>
      </div>
      <el-tag type="info" effect="plain">本月调用 {{ summary?.month.requests ?? 0 }} 次</el-tag>
    </section>

    <div class="stat-grid">
      <div class="stat-card">
        <span>本月用量</span>
        <strong>{{ (summary?.month.quantity ?? 0).toFixed(2) }}</strong>
        <small>按各能力计量单位汇总</small>
      </div>
      <div class="stat-card">
        <span>进件成本</span>
        <strong>¥{{ (summary?.month.inboundAmount ?? 0).toFixed(2) }}</strong>
        <small>按进件价 × 用量折算</small>
      </div>
      <div class="stat-card">
        <span>零售金额</span>
        <strong>¥{{ (summary?.month.retailAmount ?? 0).toFixed(2) }}</strong>
        <small>按零售价 × 用量折算</small>
      </div>
      <div class="stat-card">
        <span>毛利</span>
        <strong>¥{{ ((summary?.month.retailAmount ?? 0) - (summary?.month.inboundAmount ?? 0)).toFixed(2) }}</strong>
        <small>零售 − 进件</small>
      </div>
    </div>

    <section class="cs-card panel">
      <header class="panel-head">
        <h3>能力用量分布</h3>
      </header>
      <div class="bar-grid">
        <div v-for="item in capabilityBars" :key="item.capability" class="bar-row">
          <div class="bar-row__head">
            <span>{{ capLabel(item.capability) }}</span>
            <small>{{ item.requests }} 次<template v-if="item.inboundAmount > 0"> · ¥{{ item.inboundAmount }}</template></small>
          </div>
          <div class="bar"><i :style="{ width: `${item.requests > 0 ? Math.max(4, (item.requests / maxCapabilityRequests) * 100) : 0}%` }" /></div>
        </div>
      </div>
      <p v-if="!summary?.month.requests" class="empty">本月暂无用量</p>
    </section>

    <section class="cs-card table-card">
      <header class="table-head">
        <h3>用量明细</h3>
        <div class="table-filter">
          <span class="filter-label">快捷筛选</span>
          <el-select v-model="query.capability" placeholder="全部能力" clearable style="width: 200px" @change="onFilter">
            <el-option v-for="cap in capabilityOptions" :key="cap.value" :label="cap.label" :value="cap.value" />
          </el-select>
        </div>
      </header>
      <p class="tip">
        用量明细最多保留至自然月结束后的对账周期；额度抵扣为套餐额度覆盖的用量，余额消耗为超出额度后从钱包实际扣费的用量，进件金额与零售金额按价目 × 用量折算。
      </p>
      <el-table :data="rows">
        <el-table-column label="时间" min-width="160">
          <template #default="{ row }">{{ new Date(row.createdAt).toLocaleString('zh-CN') }}</template>
        </el-table-column>
        <el-table-column label="能力" width="100">
          <template #default="{ row }">{{ capLabel(row.capability) }}</template>
        </el-table-column>
        <el-table-column prop="model" label="模型" min-width="150" show-overflow-tooltip />
        <el-table-column label="用量" width="130">
          <template #default="{ row }">{{ row.quantity }} {{ row.unit }}</template>
        </el-table-column>
        <el-table-column label="额度抵扣" width="120">
          <template #default="{ row }">{{ row.quotaUsed > 0 ? `${row.quotaUsed} ${row.unit}` : '—' }}</template>
        </el-table-column>
        <el-table-column label="余额消耗" width="150">
          <template #default="{ row }">
            <template v-if="row.walletAmount">
              <div>¥{{ row.walletAmount.toFixed(4) }}</div>
              <div class="muted">{{ row.walletQuantity }} {{ row.unit }}</div>
            </template>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column label="进件金额" width="120">
          <template #default="{ row }">¥{{ row.inboundAmount.toFixed(4) }}</template>
        </el-table-column>
        <el-table-column label="零售金额" width="120">
          <template #default="{ row }">¥{{ row.retailAmount.toFixed(4) }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.status === 'refunded' ? 'info' : 'success'" size="small">
              {{ row.status === 'refunded' ? '已退款' : '已结算' }}
            </el-tag>
          </template>
        </el-table-column>
      </el-table>
      <div class="pager">
        <el-pagination
          v-model:current-page="query.page"
          :page-size="query.pageSize"
          layout="total, prev, pager, next"
          :total="total"
          @current-change="loadUsage"
        />
      </div>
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

.bar-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px 24px;
}

.panel {
  padding: 16px;
  margin-bottom: 16px;
}

.panel-head {
  margin-bottom: 12px;
}

.panel-head h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
}

.bar-row__head {
  display: flex;
  justify-content: space-between;
  font-size: 12.5px;
  margin-bottom: 6px;
}

.bar-row__head small {
  color: var(--cs-muted);
}

.bar {
  height: 8px;
  border-radius: 999px;
  background: #eef2f7;
  overflow: hidden;
}

.bar i {
  display: block;
  height: 100%;
  border-radius: 999px;
  background: linear-gradient(90deg, #60a5fa, #2563eb);
}

.empty,
.tip {
  margin: 10px 0 0;
  font-size: 12px;
  color: var(--cs-muted);
}

.tip {
  margin-top: 14px;
  line-height: 1.6;
}

.muted {
  color: var(--cs-muted);
  font-size: 11.5px;
}

.table-card {
  padding: 8px 14px 14px;
}

.table-card :deep(.el-table__cell) {
  padding: 12px 0;
}

.table-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 0 4px;
}

.table-head h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
}

.table-filter {
  display: flex;
  align-items: center;
  gap: 8px;
}

.filter-label {
  font-size: 12.5px;
  color: var(--cs-muted);
  white-space: nowrap;
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 10px;
}

@media (max-width: 1100px) {
  .stat-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .bar-grid {
    grid-template-columns: 1fr;
  }

  .table-head {
    flex-wrap: wrap;
  }
}
</style>
