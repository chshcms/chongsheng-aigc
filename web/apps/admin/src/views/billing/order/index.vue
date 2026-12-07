<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { billingApi, type ClientOrder } from '@cs/api-sdk'

const loading = ref(false)
const rows = ref<ClientOrder[]>([])
const total = ref(0)
const query = reactive({ page: 1, pageSize: 12, status: '', keyword: '' })

const statusOptions = [
  { value: '', label: '全部状态' },
  { value: 'pending', label: '待支付' },
  { value: 'paid', label: '已支付' },
  { value: 'canceled', label: '已取消' },
]

const kindMap: Record<string, string> = {
  subscription: '购买会员',
  recharge: '钱包充值',
}

const statusMap: Record<string, { label: string; type: 'success' | 'warning' | 'info' }> = {
  pending: { label: '待支付', type: 'warning' },
  paid: { label: '已支付', type: 'success' },
  canceled: { label: '已取消', type: 'info' },
}

const channelMap: Record<string, string> = {
  wallet: '余额支付',
  alipay: '支付宝',
  wechat: '微信支付',
  miniapp: '小程序支付',
  virtual: '虚拟支付',
  manual: '线下转账',
  free: '免费',
}

async function load() {
  loading.value = true
  try {
    const res = await billingApi.clientOrders({
      page: query.page,
      pageSize: query.pageSize,
      status: query.status || undefined,
      keyword: query.keyword || undefined,
    })
    rows.value = res.list
    total.value = res.total
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function search() {
  query.page = 1
  void load()
}

async function confirmPaid(row: ClientOrder) {
  try {
    await ElMessageBox.confirm(`确认订单「${row.orderNo}」已到账并完成补单？`, '补单确认', { type: 'warning' })
    await billingApi.payClientOrder(row.id)
    ElMessage.success('补单成功，已入账')
    await load()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

function statusType(status: string): 'success' | 'warning' | 'info' {
  return statusMap[status]?.type || 'info'
}

function formatTime(value: string) {
  return value ? new Date(value).toLocaleString('zh-CN') : '—'
}

onMounted(load)
</script>

<template>
  <div>
    <div class="toolbar">
      <div>
        <h2>用户订单</h2>
        <p class="sub">C 端会员购买与钱包充值订单，待支付订单可人工补单。</p>
      </div>
      <div class="actions">
        <el-input v-model="query.keyword" placeholder="昵称 / 手机号 / 邮箱" clearable style="width: 180px" @change="search" />
        <el-select v-model="query.status" style="width: 130px" @change="search">
          <el-option v-for="item in statusOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-button @click="load">刷新</el-button>
      </div>
    </div>

    <el-table v-loading="loading" :data="rows" stripe>
      <el-table-column prop="orderNo" label="订单号" min-width="190" show-overflow-tooltip />
      <el-table-column label="用户" min-width="180">
        <template #default="{ row }">
          <div>{{ row.nickname || row.userId }}</div>
          <div class="muted">{{ row.phone || row.email || '—' }}</div>
        </template>
      </el-table-column>
      <el-table-column label="类型" width="110">
        <template #default="{ row }">{{ kindMap[row.kind] || row.kind }}</template>
      </el-table-column>
      <el-table-column label="套餐/商品" min-width="200">
        <template #default="{ row }">
          <div>{{ row.kind === 'subscription' ? row.planName || row.planCode || '—' : '钱包余额' }}</div>
          <div v-if="row.remark" class="muted">{{ row.remark }}</div>
        </template>
      </el-table-column>
      <el-table-column label="金额" width="120">
        <template #default="{ row }">¥{{ row.amount.toFixed(2) }}</template>
      </el-table-column>
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag :type="statusType(row.status)" size="small">{{ statusMap[row.status]?.label || row.status }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="支付方式" width="110">
        <template #default="{ row }">{{ channelMap[row.channel] || row.channel || '—' }}</template>
      </el-table-column>
      <el-table-column label="创建时间" width="165">
        <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
      </el-table-column>
      <el-table-column label="支付时间" width="165">
        <template #default="{ row }">{{ formatTime(row.paidAt || '') }}</template>
      </el-table-column>
      <el-table-column label="操作" width="70" fixed="right">
        <template #default="{ row }">
          <el-button
            v-if="row.status === 'pending'"
            v-perm="'admin:billing:client:manage'"
            link
            type="primary"
            @click="confirmPaid(row)"
          >
            补单
          </el-button>
          <span v-else class="muted">—</span>
        </template>
      </el-table-column>
    </el-table>

    <div class="pager">
      <el-pagination
        v-model:current-page="query.page"
        v-model:page-size="query.pageSize"
        :total="total"
        :page-sizes="[12, 20, 50, 100]"
        layout="total, sizes, prev, pager, next"
        @current-change="load"
        @size-change="search"
      />
    </div>
  </div>
</template>

<style scoped>
.toolbar {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}
.toolbar h2 {
  margin: 0;
  font-size: 18px;
}
.toolbar .sub {
  margin: 4px 0 0;
  color: #8a95a5;
  font-size: 12.5px;
}
.actions {
  display: flex;
  gap: 8px;
}
.muted {
  color: #9aa5b4;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
