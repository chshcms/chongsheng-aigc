<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { billingApi, type ClientLedger } from '@cs/api-sdk'

const loading = ref(false)
const granting = ref(false)
const ledger = ref<ClientLedger[]>([])
const total = ref(0)
const query = reactive({ page: 1, pageSize: 10, keyword: '' })
const grantVisible = ref(false)
const grantForm = reactive({ userId: '', amount: 100, remark: '' })
const userOptions = ref<{ id: string; nickname: string; phone: string; email: string }[]>([])
const userLoading = ref(false)

function userLabel(user: { id: string; nickname: string; phone: string; email: string }) {
  const name = user.nickname || user.id
  const contact = user.phone || user.email
  return contact ? `${name}（${contact}）` : name
}

async function searchUsers(keyword: string) {
  userLoading.value = true
  try {
    userOptions.value = await billingApi.searchClientUsers(keyword.trim() || undefined)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '搜索用户失败')
  } finally {
    userLoading.value = false
  }
}

const ledgerTypeMap: Record<string, string> = {
  recharge: '充值',
  consume: '消费',
  refund: '退款',
  grant: '赠送',
}

async function loadLedger() {
  const res = await billingApi.clientLedger({
    page: query.page,
    pageSize: query.pageSize,
    keyword: query.keyword || undefined,
  })
  ledger.value = res.list
  total.value = res.total
}

async function loadAll() {
  loading.value = true
  try {
    await loadLedger()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function openGrant() {
  grantForm.userId = ''
  grantForm.amount = 100
  grantForm.remark = ''
  grantVisible.value = true
  void searchUsers('')
}

async function submitGrant() {
  if (!grantForm.userId) {
    ElMessage.warning('请选择用户')
    return
  }
  granting.value = true
  try {
    const wallet = await billingApi.grantClientWallet({
      userType: 'end_user',
      userId: grantForm.userId,
      amount: Number(grantForm.amount),
      remark: grantForm.remark,
    })
    ElMessage.success(`已赠送，当前余额 ¥${wallet.balance.toFixed(2)}`)
    grantVisible.value = false
    const selected = userOptions.value.find((item) => item.id === grantForm.userId)
    query.keyword = selected?.nickname || selected?.phone || selected?.email || ''
    await loadLedger()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '赠送失败')
  } finally {
    granting.value = false
  }
}

onMounted(loadAll)
</script>

<template>
  <div v-loading="loading" class="page-container">
    <section class="page-head">
      <div>
        <h2>钱包流水</h2>
        <p>C 端会员个人钱包的充值、消费、退款与赠送记录，可直接为用户赠送余额。</p>
      </div>
      <div class="head-actions">
        <el-button type="primary" v-perm="'admin:billing:client:manage'" @click="openGrant">赠送余额</el-button>
      </div>
    </section>

    <section class="cs-card">
      <div class="card-head">
        <h3>钱包流水</h3>
        <el-input v-model="query.keyword" placeholder="昵称 / 手机号 / 邮箱" clearable style="width: 200px" @change="loadLedger" />
      </div>

      <el-table :data="ledger">
        <el-table-column label="时间" min-width="170">
          <template #default="{ row }">{{ new Date(row.createdAt).toLocaleString('zh-CN') }}</template>
        </el-table-column>
        <el-table-column label="用户" min-width="180">
          <template #default="{ row }">
            <div>{{ row.nickname || row.userId }}</div>
            <div class="muted">{{ row.phone || row.email || '—' }}</div>
          </template>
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
        <el-table-column prop="remark" label="备注" min-width="180" show-overflow-tooltip />
      </el-table>
      <div class="pager">
        <el-pagination
          v-model:current-page="query.page"
          :page-size="query.pageSize"
          layout="total, prev, pager, next"
          :total="total"
          @current-change="loadLedger"
        />
      </div>
    </section>

    <el-dialog v-model="grantVisible" title="赠送用户余额" width="460px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="用户">
          <el-select
            v-model="grantForm.userId"
            filterable
            remote
            reserve-keyword
            clearable
            :remote-method="searchUsers"
            :loading="userLoading"
            placeholder="输入昵称 / 手机号 / 邮箱搜索"
            style="width: 100%"
          >
            <el-option v-for="item in userOptions" :key="item.id" :label="userLabel(item)" :value="item.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="赠送金额（元）">
          <el-input-number v-model="grantForm.amount" :min="0.01" :precision="2" controls-position="right" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="grantForm.remark" placeholder="如：活动赠送" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="grantVisible = false">取消</el-button>
        <el-button type="primary" :loading="granting" @click="submitGrant">确认赠送</el-button>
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
  gap: 10px;
  flex-shrink: 0;
}

.mode-alert {
  margin-bottom: 16px;
}

.cs-card {
  padding: 8px 16px 16px;
}

.cs-card :deep(.el-table__cell) {
  padding: 10px 0;
}

.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding-bottom: 10px;
  margin-bottom: 12px;
  border-bottom: 1px solid var(--el-border-color-light);
}

.card-head h3 {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
}

.income {
  color: #059669;
  font-weight: 600;
}

.expense {
  color: #dc2626;
  font-weight: 600;
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 10px;
}
</style>
