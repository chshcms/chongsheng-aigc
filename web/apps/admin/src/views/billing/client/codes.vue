<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { billingApi, type ClientPlan, type ClientRedeemCode } from '@cs/api-sdk'

const loading = ref(false)
const saving = ref(false)
const codes = ref<ClientRedeemCode[]>([])
const total = ref(0)
const plans = ref<ClientPlan[]>([])
const query = reactive({ page: 1, pageSize: 12, status: '' })
const activePlans = computed(() => plans.value.filter((item) => item.status === 'active'))

const codeVisible = ref(false)
const codeForm = reactive({ count: 10, kind: 'balance' as 'balance' | 'member', amount: 50, planCode: '', remark: '', expireAt: '' })

const codeStatusMap: Record<string, string> = {
  unused: '未使用',
  used: '已使用',
  disabled: '已停用',
}

async function loadCodes() {
  const res = await billingApi.clientRedeemCodes({
    page: query.page,
    pageSize: query.pageSize,
    status: query.status || undefined,
  })
  codes.value = res.list
  total.value = res.total
}

async function loadPlans() {
  plans.value = await billingApi.clientPlans()
}

async function loadAll() {
  loading.value = true
  try {
    await Promise.all([loadCodes(), loadPlans()])
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function openCodes() {
  codeForm.count = 10
  codeForm.kind = 'balance'
  codeForm.amount = 50
  codeForm.planCode = ''
  codeForm.remark = ''
  codeForm.expireAt = ''
  codeVisible.value = true
}

async function generateCodes() {
  if (codeForm.kind === 'member' && !codeForm.planCode) {
    ElMessage.warning('请选择会员套餐')
    return
  }
  saving.value = true
  try {
    const res = await billingApi.generateClientRedeemCodes({
      count: Number(codeForm.count),
      kind: codeForm.kind,
      amount: codeForm.kind === 'balance' ? Number(codeForm.amount) : undefined,
      planCode: codeForm.kind === 'member' ? codeForm.planCode : undefined,
      remark: codeForm.remark,
      expireAt: codeForm.expireAt ? new Date(codeForm.expireAt).toISOString() : undefined,
    })
    ElMessage.success(`已生成 ${res.length} 张卡密`)
    codeVisible.value = false
    await loadCodes()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '生成失败')
  } finally {
    saving.value = false
  }
}

async function disableCode(code: ClientRedeemCode) {
  try {
    await ElMessageBox.confirm(`确认停用卡密 ${code.code}？`, '停用卡密', { type: 'warning' })
    await billingApi.disableClientRedeemCode(code.id)
    ElMessage.success('已停用')
    await loadCodes()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

// 重新启用已停用的卡密
async function enableCode(code: ClientRedeemCode) {
  try {
    await ElMessageBox.confirm(`确认启用卡密 ${code.code}？`, '启用卡密', { type: 'warning' })
    await billingApi.enableClientRedeemCode(code.id)
    ElMessage.success('已启用')
    await loadCodes()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

onMounted(loadAll)
</script>

<template>
  <div v-loading="loading" class="page-container">
    <section class="page-head">
      <div>
        <h2>会员卡密</h2>
        <p>余额卡兑换后直接进入个人钱包；会员卡兑换后按所选套餐开通会员并写入额度。</p>
      </div>
      <div class="head-actions">
        <el-button v-perm="'admin:billing:client:manage'" type="primary" @click="openCodes">发行卡密</el-button>
      </div>
    </section>

    <section class="cs-card">
      <div class="card-head">
        <h3>卡密列表</h3>
        <el-select v-model="query.status" placeholder="全部状态" clearable style="width: 140px" @change="loadCodes">
          <el-option label="未使用" value="unused" />
          <el-option label="已使用" value="used" />
          <el-option label="已停用" value="disabled" />
        </el-select>
      </div>

      <el-table :data="codes">
        <el-table-column prop="code" label="卡密" min-width="200" />
        <el-table-column label="类型" width="90">
          <template #default="{ row }">{{ row.kind === 'member' ? '会员卡' : '余额卡' }}</template>
        </el-table-column>
        <el-table-column label="面额 / 套餐" min-width="140">
          <template #default="{ row }">
            <span v-if="row.kind === 'member'">{{ row.planName || row.planCode }}</span>
            <span v-else>¥{{ row.amount }}</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">{{ codeStatusMap[row.status] || row.status }}</template>
        </el-table-column>
        <el-table-column prop="batchNo" label="批次" width="160" />
        <el-table-column label="使用人" min-width="180">
          <template #default="{ row }">
            <template v-if="row.userId">
              <div>{{ row.nickname || row.userId }}</div>
              <div class="muted">{{ row.phone || row.email || '—' }}</div>
            </template>
            <span v-else class="muted">—</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="70" align="center" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="row.status === 'unused'"
              v-perm="'admin:billing:client:manage'"
              link
              type="danger"
              @click="disableCode(row)"
            >
              停用
            </el-button>
            <el-button
              v-else-if="row.status === 'disabled'"
              v-perm="'admin:billing:client:manage'"
              link
              type="primary"
              @click="enableCode(row)"
            >
              启用
            </el-button>
            <span v-else class="muted">—</span>
          </template>
        </el-table-column>
      </el-table>
      <div class="pager">
        <el-pagination
          v-model:current-page="query.page"
          :page-size="query.pageSize"
          layout="total, prev, pager, next"
          :total="total"
          @current-change="loadCodes"
        />
      </div>
    </section>

    <el-dialog v-model="codeVisible" title="发行卡密" width="480px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="卡密类型">
          <el-radio-group v-model="codeForm.kind">
            <el-radio-button value="balance">余额卡</el-radio-button>
            <el-radio-button value="member">会员卡</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <div class="form-grid">
          <el-form-item label="生成数量">
            <el-input-number v-model="codeForm.count" :min="1" :max="200" controls-position="right" />
          </el-form-item>
          <el-form-item v-if="codeForm.kind === 'balance'" label="单张面额（元）">
            <el-input-number v-model="codeForm.amount" :min="1" :precision="2" controls-position="right" />
          </el-form-item>
          <el-form-item v-else label="会员套餐">
            <el-select v-model="codeForm.planCode" placeholder="请选择套餐" style="width: 100%">
              <el-option v-for="item in activePlans" :key="item.code" :label="`${item.name}（${item.periodDays} 天）`" :value="item.code" />
            </el-select>
          </el-form-item>
        </div>
        <el-form-item label="过期时间（可选）">
          <el-date-picker v-model="codeForm.expireAt" type="datetime" value-format="YYYY-MM-DDTHH:mm:ssZ" placeholder="不填则长期有效" style="width: 100%" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="codeForm.remark" placeholder="如：双十一活动" />
        </el-form-item>
        <p class="hint">卡密由租户发行，平台不参与分成。</p>
      </el-form>
      <template #footer>
        <el-button @click="codeVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="generateCodes">生成</el-button>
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
  padding: 12px 0;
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

.muted {
  color: var(--cs-muted);
  font-size: 12px;
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 10px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 14px;
}

.hint {
  margin: 0;
  font-size: 11.5px;
  color: #98a3b2;
}
</style>
