<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { billingApi, type BillingRedeemCode } from '@cs/api-sdk'
import { useIsMobile } from '@/composables/useResponsive'
import TableActions from '@/components/TableActions.vue'

const isMobile = useIsMobile()
const loading = ref(false)
const submitting = ref(false)
const rows = ref<BillingRedeemCode[]>([])
const total = ref(0)
const filters = reactive({ page: 1, pageSize: 10, status: '', batchNo: '', keyword: '' })

const visible = ref(false)
const form = reactive({ count: 10, amount: 100, remark: '', expireAt: '' })

const resultVisible = ref(false)
const generatedCodes = ref<string[]>([])

const statusOptions = [
  { label: '未使用', value: 'unused' },
  { label: '已使用', value: 'used' },
  { label: '已停用', value: 'disabled' },
]

function statusMeta(status: string) {
  if (status === 'used') return { label: '已使用', tag: 'success' as const }
  if (status === 'disabled') return { label: '已停用', tag: 'info' as const }
  return { label: '未使用', tag: 'warning' as const }
}

async function load() {
  loading.value = true
  try {
    const res = await billingApi.platformRedeemCodes(filters)
    rows.value = res.list
    total.value = res.total
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function openGenerate() {
  Object.assign(form, { count: 10, amount: 100, remark: '', expireAt: '' })
  visible.value = true
}

async function submit() {
  if (!form.count || !form.amount) {
    ElMessage.warning('请填写生成数量与面额')
    return
  }
  submitting.value = true
  try {
    const list = await billingApi.generateRedeemCodes({
      count: Number(form.count),
      amount: Number(form.amount),
      remark: form.remark,
      expireAt: form.expireAt ? new Date(form.expireAt).toISOString() : undefined,
    })
    generatedCodes.value = list.map((item) => item.code)
    visible.value = false
    resultVisible.value = true
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '生成失败')
  } finally {
    submitting.value = false
  }
}

async function copyCodes() {
  try {
    await navigator.clipboard.writeText(generatedCodes.value.join('\n'))
    ElMessage.success('卡密已复制')
  } catch {
    ElMessage.warning('复制失败，请手动选择复制')
  }
}

async function disable(row: BillingRedeemCode) {
  try {
    await ElMessageBox.confirm(`确认停用卡密 ${row.code}？停用后不可再兑换。`, '停用卡密', {
      type: 'warning',
      confirmButtonText: '停用',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await billingApi.disableRedeemCode(row.id)
    ElMessage.success('已停用')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '操作失败')
  }
}

function formatTime(value?: string | null) {
  if (!value) return '—'
  return new Date(value).toLocaleString('zh-CN', { hour12: false })
}

onMounted(load)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>卡密管理</h2>
        <p>批量生成充值卡密，租户在「钱包与账单」中兑换后，面额将直接充值进租户钱包余额。</p>
      </div>
      <el-button v-perm="'platform:billing:redeem:manage'" type="primary" @click="openGenerate">生成卡密</el-button>
    </section>

    <section class="cs-card toolbar">
      <el-input
        v-model="filters.keyword"
        placeholder="搜索卡密 / 租户"
        clearable
        style="width: 220px"
        @keyup.enter="filters.page = 1; load()"
        @clear="filters.page = 1; load()"
      />
      <el-input
        v-model="filters.batchNo"
        placeholder="批次号"
        clearable
        style="width: 180px"
        @keyup.enter="filters.page = 1; load()"
        @clear="filters.page = 1; load()"
      />
      <el-select v-model="filters.status" placeholder="全部状态" clearable style="width: 130px" @change="filters.page = 1; load()">
        <el-option v-for="item in statusOptions" :key="item.value" :label="item.label" :value="item.value" />
      </el-select>
      <el-button @click="load">查询</el-button>
    </section>

    <section class="cs-card table-card">
      <el-table v-loading="loading" :data="rows" row-key="id">
        <el-table-column label="卡密" min-width="190">
          <template #default="{ row }">
            <strong class="code">{{ row.code }}</strong>
            <small class="muted">{{ row.remark || '—' }}</small>
          </template>
        </el-table-column>
        <el-table-column label="面额" width="100">
          <template #default="{ row }"><span class="amount">¥{{ row.amount }}</span></template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="statusMeta(row.status).tag">{{ statusMeta(row.status).label }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="批次" width="170">
          <template #default="{ row }"><span class="muted">{{ row.batchNo || '—' }}</span></template>
        </el-table-column>
        <el-table-column label="兑换租户" min-width="150">
          <template #default="{ row }">
            <span>{{ row.tenantName || '—' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="兑换时间" width="170">
          <template #default="{ row }">{{ formatTime(row.usedAt) }}</template>
        </el-table-column>
        <el-table-column label="过期时间" width="170">
          <template #default="{ row }">{{ formatTime(row.expireAt) }}</template>
        </el-table-column>
        <el-table-column label="生成时间" width="170">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" :width="isMobile ? 84 : 100" fixed="right">
          <template #default="{ row }">
            <TableActions
              :actions="[
                {
                  key: 'disable',
                  label: '停用',
                  type: 'danger',
                  perm: 'platform:billing:redeem:manage',
                  hidden: row.status !== 'unused',
                  onClick: () => disable(row),
                },
              ]"
            />
          </template>
        </el-table-column>
      </el-table>

      <div class="pager">
        <el-pagination
          v-model:current-page="filters.page"
          v-model:page-size="filters.pageSize"
          :total="total"
          layout="total, prev, pager, next, sizes"
          :page-sizes="[10, 20, 50]"
          @change="load"
        />
      </div>
    </section>

    <el-dialog v-model="visible" title="生成卡密" width="480px" destroy-on-close>
      <el-form label-position="top">
        <div class="form-grid">
          <el-form-item label="生成数量">
            <el-input-number v-model="form.count" :min="1" :max="200" controls-position="right" />
          </el-form-item>
          <el-form-item label="单张面额（元）">
            <el-input-number v-model="form.amount" :min="0.01" :precision="2" :step="50" controls-position="right" />
          </el-form-item>
        </div>
        <el-form-item label="备注">
          <el-input v-model="form.remark" placeholder="如 双十一活动赠额" maxlength="120" show-word-limit />
        </el-form-item>
        <el-form-item label="过期时间（可选）">
          <el-date-picker
            v-model="form.expireAt"
            type="datetime"
            placeholder="不填则长期有效"
            value-format="YYYY-MM-DDTHH:mm:ssZ"
            style="width: 100%"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="visible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submit">生成</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="resultVisible" title="生成成功" width="460px">
      <p class="result-tip">本次共生成 {{ generatedCodes.length }} 张卡密，请及时保存。</p>
      <el-input :model-value="generatedCodes.join('\n')" type="textarea" :rows="10" readonly />
      <template #footer>
        <el-button @click="resultVisible = false">关闭</el-button>
        <el-button type="primary" @click="copyCodes">复制全部</el-button>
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

.toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 14px 18px;
  margin-bottom: 14px;
}

.table-card {
  padding: 8px 14px 14px;
}

.code {
  display: block;
  font-family: 'JetBrains Mono', Consolas, monospace;
  font-size: 12.5px;
  letter-spacing: 0.4px;
}

.muted {
  color: var(--cs-muted);
  font-size: 11.5px;
}

.amount {
  font-weight: 600;
  color: #2563eb;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

@media (max-width: 720px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 12px;
}

.result-tip {
  margin: 0 0 10px;
  font-size: 12.5px;
  color: var(--cs-muted);
}
</style>
