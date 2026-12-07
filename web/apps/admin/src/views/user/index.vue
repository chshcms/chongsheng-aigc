<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  aiApi,
  billingApi,
  endUserApi,
  type AIUsageLog,
  type AIUsageLogStats,
  type AIAsset,
  type ClientLedger,
  type ClientPlan,
  type EndUserStats,
  type EndUserView,
} from '@cs/api-sdk'
import RowActions from '@/components/RowActions.vue'
import { useIsNarrow } from '@/composables/useIsNarrow'

const { isNarrow } = useIsNarrow()

const loading = ref(false)
const rows = ref<EndUserView[]>([])
const total = ref(0)
const stats = ref<EndUserStats>({ total: 0, today: 0, disabled: 0 })
const filters = reactive({
  page: 1,
  pageSize: 10,
  keyword: '',
  status: '',
  planCode: '',
  dateRange: [] as string[],
})
const plans = ref<ClientPlan[]>([])

const editVisible = ref(false)
const editing = ref<EndUserView | null>(null)
const form = reactive({ nickname: '', status: 'active' })
const resetVisible = ref(false)
const resetForm = reactive({ id: '', nickname: '', password: '' })

const ledgerTypes: Record<string, string> = {
  recharge: '充值',
  consume: '消费',
  refund: '退款',
  grant: '赠送',
  adjust: '调整',
}

// 详情抽屉：资料 / 统计 / 交易 / AI 日志。
const detailVisible = ref(false)
const detailUser = ref<EndUserView | null>(null)
const detailTab = ref('profile')
const aiStats = ref<AIUsageLogStats | null>(null)
const ledger = reactive({ rows: [] as ClientLedger[], total: 0, page: 1, pageSize: 10, loading: false })
const logs = reactive({ rows: [] as AIUsageLog[], total: 0, page: 1, pageSize: 10, loading: false })
const assetPage = reactive({ rows: [] as AIAsset[], total: 0, page: 1, pageSize: 10, loading: false })

const assetKindLabels: Record<string, string> = {
  image: '图片',
  video: '视频',
  audio: '音频',
  music: '音乐',
  tts: '语音',
}

function assetKindLabel(kind: string) {
  return assetKindLabels[kind] || kind || '文件'
}

function formatSize(bytes: number) {
  if (!bytes) return '—'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(2)} MB`
}

function assetSpec(row: AIAsset) {
  if (row.width && row.height) return `${row.width} × ${row.height}`
  if (row.durationMs) return `${Math.round(row.durationMs / 1000)} 秒`
  return row.mime || '—'
}

function formatDate(value?: string | null) {
  if (!value) return '—'
  return new Date(value).toLocaleDateString('zh-CN')
}

function formatTime(value?: string | null) {
  if (!value) return '—'
  return new Date(value).toLocaleString('zh-CN', { hour12: false })
}

function planLabel(row: EndUserView) {
  return row.planName || '未开通'
}

function formatMoney(value?: number | null) {
  const n = Number(value || 0)
  // 小额消费（按 token/字计费）保留 4 位小数，避免显示成 0.00。
  if (n > 0 && n < 0.01) return `¥${n.toFixed(4)}`
  return `¥${n.toFixed(2)}`
}

async function load() {
  loading.value = true
  try {
    const [res, summary] = await Promise.all([
      endUserApi.list({
        page: filters.page,
        pageSize: filters.pageSize,
        keyword: filters.keyword.trim() || undefined,
        status: filters.status || undefined,
        planCode: filters.planCode || undefined,
        createdFrom: filters.dateRange?.[0] || undefined,
        createdTo: filters.dateRange?.[1] || undefined,
      }),
      endUserApi.summary(),
    ])
    rows.value = res.list
    total.value = res.total
    stats.value = summary
  } finally {
    loading.value = false
  }
}

async function loadPlans() {
  try {
    plans.value = await billingApi.clientPlans()
  } catch {
    plans.value = []
  }
}

function openEdit(row: EndUserView) {
  editing.value = row
  Object.assign(form, { nickname: row.nickname, status: row.status })
  editVisible.value = true
}

async function submitEdit() {
  if (!editing.value) return
  try {
    await endUserApi.update(editing.value.id, { ...form })
    ElMessage.success('已保存')
    editVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  }
}

function openReset(row: EndUserView) {
  editing.value = row
  resetForm.id = row.id
  resetForm.nickname = row.nickname
  resetForm.password = ''
  resetVisible.value = true
}

async function submitReset() {
  try {
    await endUserApi.resetPassword(resetForm.id, resetForm.password)
    ElMessage.success('密码已重置，该用户需重新登录')
    resetVisible.value = false
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '重置失败')
  }
}

async function remove(row: EndUserView) {
  try {
    await ElMessageBox.confirm(`删除后「${row.nickname}」将无法登录本站点，确定删除？`, '删除用户', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await endUserApi.remove(row.id)
    ElMessage.success('已删除')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '删除失败')
  }
}

async function openDetail(row: EndUserView) {
  detailUser.value = row
  detailTab.value = 'profile'
  detailVisible.value = true
  aiStats.value = null
  ledger.page = 1
  ledger.rows = []
  ledger.total = 0
  logs.page = 1
  logs.rows = []
  logs.total = 0
  assetPage.page = 1
  assetPage.rows = []
  assetPage.total = 0
  await Promise.all([loadAiStats(), loadLedger(), loadLogs(), loadAssets()])
}

async function loadAiStats() {
  if (!detailUser.value) return
  try {
    aiStats.value = await aiApi.usageLogStats({ userType: 'end_user', userId: detailUser.value.id })
  } catch {
    aiStats.value = null
  }
}

async function loadLedger() {
  if (!detailUser.value) return
  ledger.loading = true
  try {
    const res = await billingApi.clientLedger({
      page: ledger.page,
      pageSize: ledger.pageSize,
      userType: 'end_user',
      userId: detailUser.value.id,
    })
    ledger.rows = res.list
    ledger.total = res.total
  } catch {
    ledger.rows = []
    ledger.total = 0
  } finally {
    ledger.loading = false
  }
}

async function loadLogs() {
  if (!detailUser.value) return
  logs.loading = true
  try {
    const res = await aiApi.usageLogs({
      page: logs.page,
      pageSize: logs.pageSize,
      userType: 'end_user',
      userId: detailUser.value.id,
    })
    logs.rows = res.list
    logs.total = res.total
  } catch {
    logs.rows = []
    logs.total = 0
  } finally {
    logs.loading = false
  }
}

async function loadAssets() {
  if (!detailUser.value) return
  assetPage.loading = true
  try {
    const res = await aiApi.assets({
      page: assetPage.page,
      pageSize: assetPage.pageSize,
      userType: 'end_user',
      userId: detailUser.value.id,
    })
    assetPage.rows = res.list
    assetPage.total = res.total
  } catch {
    assetPage.rows = []
    assetPage.total = 0
  } finally {
    assetPage.loading = false
  }
}

onMounted(() => {
  load()
  loadPlans()
})
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>用户列表</h2>
        <p>这些是本站点面向访客的终端用户，与「团队成员」相互独立。</p>
      </div>
    </section>

    <section class="stat-grid">
      <div class="cs-card stat">
        <span>总用户</span>
        <strong>{{ stats.total }}</strong>
      </div>
      <div class="cs-card stat">
        <span>今日新增</span>
        <strong>{{ stats.today }}</strong>
      </div>
      <div class="cs-card stat">
        <span>已停用</span>
        <strong>{{ stats.disabled }}</strong>
      </div>
    </section>

    <section class="cs-card toolbar">
      <el-input
        v-model="filters.keyword"
        placeholder="搜索昵称 / 手机号 / 邮箱"
        clearable
        style="width: 220px"
        @keyup.enter="filters.page = 1; load()"
        @clear="filters.page = 1; load()"
      />
      <el-select v-model="filters.status" placeholder="全部状态" clearable style="width: 120px" @change="filters.page = 1; load()">
        <el-option label="正常" value="active" />
        <el-option label="已停用" value="disabled" />
      </el-select>
      <el-select v-model="filters.planCode" placeholder="全部会员套餐" clearable style="width: 160px" @change="filters.page = 1; load()">
        <el-option v-for="plan in plans" :key="plan.code" :label="plan.name" :value="plan.code" />
        <el-option label="未开通会员" value="none" />
      </el-select>
      <el-date-picker
        v-model="filters.dateRange"
        type="daterange"
        value-format="YYYY-MM-DD"
        start-placeholder="注册开始"
        end-placeholder="注册结束"
        style="max-width: 240px"
        @change="filters.page = 1; load()"
      />
      <el-button type="primary" @click="load">查询</el-button>
      <el-button
        style="margin-left: 0"
        @click="filters.keyword = ''; filters.status = ''; filters.planCode = ''; filters.dateRange = []; filters.page = 1; load()"
      >
        重置
      </el-button>
    </section>

    <section class="cs-card table-card">
      <el-table v-loading="loading" :data="rows" row-key="id">
        <el-table-column label="用户" min-width="200">
          <template #default="{ row }">
            <div class="user-cell">
              <el-avatar :size="34" :src="row.avatar">{{ row.nickname.slice(0, 1) }}</el-avatar>
              <div>
                <strong>{{ row.nickname }}</strong>
                <small>{{ row.phone || row.email || '—' }}</small>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="会员套餐" width="150">
          <template #default="{ row }">
            <template v-if="row.planName">
              <el-tag size="small" type="warning" effect="plain">{{ planLabel(row) }}</el-tag>
              <div class="plan-expire">
                {{ row.planExpireAt ? `至 ${formatDate(row.planExpireAt)}` : '永久有效' }}
              </div>
            </template>
            <span v-else class="plan-none">未开通</span>
          </template>
        </el-table-column>
        <el-table-column label="钱包余额" width="120">
          <template #default="{ row }">
            <span class="balance">{{ formatMoney(row.walletBalance) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 'active' ? 'success' : 'danger'">
              {{ row.status === 'active' ? '正常' : '已停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="最近登录" width="180">
          <template #default="{ row }">{{ formatTime(row.lastLoginAt) }}</template>
        </el-table-column>
        <el-table-column label="注册时间" width="180">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" :width="isNarrow ? 70 : 230" fixed="right">
          <template #default="{ row }">
            <RowActions
              :actions="[
                { label: '详情', perm: 'admin:enduser:list', onClick: () => openDetail(row) },
                { label: '编辑', perm: 'admin:enduser:update', onClick: () => openEdit(row) },
                { label: '重置密码', perm: 'admin:enduser:update', onClick: () => openReset(row) },
                {
                  label: '删除',
                  perm: 'admin:enduser:delete',
                  danger: true,
                  onClick: () => remove(row),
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

    <el-drawer v-model="detailVisible" title="用户详情" :size="isNarrow ? '100%' : '60%'" destroy-on-close>
      <template #header>
        <div v-if="detailUser" class="drawer-head">
          <el-avatar :size="42" :src="detailUser.avatar">{{ detailUser.nickname.slice(0, 1) }}</el-avatar>
          <div>
            <strong>{{ detailUser.nickname }}</strong>
            <small>{{ detailUser.phone || detailUser.email || detailUser.id }}</small>
          </div>
        </div>
      </template>

      <el-tabs v-if="detailUser" v-model="detailTab">
        <el-tab-pane label="资料详情" name="profile">
          <el-descriptions :column="isNarrow ? 1 : 2" border>
            <el-descriptions-item label="用户 ID">{{ detailUser.id }}</el-descriptions-item>
            <el-descriptions-item label="昵称">{{ detailUser.nickname || '—' }}</el-descriptions-item>
            <el-descriptions-item label="手机号">{{ detailUser.phone || '—' }}</el-descriptions-item>
            <el-descriptions-item label="邮箱">{{ detailUser.email || '—' }}</el-descriptions-item>
            <el-descriptions-item label="会员套餐">
              <el-tag v-if="detailUser.planName" size="small" type="warning" effect="plain">{{ planLabel(detailUser) }}</el-tag>
              <span v-else>未开通</span>
            </el-descriptions-item>
            <el-descriptions-item label="会员到期">
              {{ detailUser.planName ? (detailUser.planExpireAt ? formatTime(detailUser.planExpireAt) : '永久有效') : '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="账号状态">
              <el-tag size="small" :type="detailUser.status === 'active' ? 'success' : 'danger'">
                {{ detailUser.status === 'active' ? '正常' : '已停用' }}
              </el-tag>
            </el-descriptions-item>
            <el-descriptions-item label="注册时间">{{ formatTime(detailUser.createdAt) }}</el-descriptions-item>
            <el-descriptions-item label="最近登录">{{ formatTime(detailUser.lastLoginAt) }}</el-descriptions-item>
            <el-descriptions-item label="交易笔数">{{ ledger.total }}</el-descriptions-item>
          </el-descriptions>

          <h4 class="detail-section">统计概括</h4>
          <div class="detail-stat-grid">
            <div class="detail-stat">
              <span>AI 请求次数</span>
              <strong>{{ aiStats?.count ?? 0 }}</strong>
            </div>
            <div class="detail-stat">
              <span>输入 Tokens</span>
              <strong>{{ (aiStats?.tokensIn ?? 0).toLocaleString('zh-CN') }}</strong>
            </div>
            <div class="detail-stat">
              <span>输出 Tokens</span>
              <strong>{{ (aiStats?.tokensOut ?? 0).toLocaleString('zh-CN') }}</strong>
            </div>
            <div class="detail-stat">
              <span>AI 消费金额</span>
              <strong>{{ formatMoney(aiStats?.retailAmount) }}</strong>
            </div>
            <div class="detail-stat">
              <span>钱包余额</span>
              <strong>{{ formatMoney(detailUser.walletBalance) }}</strong>
            </div>
            <div class="detail-stat">
              <span>累计充值</span>
              <strong>{{ formatMoney(detailUser.totalRecharge) }}</strong>
            </div>
            <div class="detail-stat">
              <span>累计消费</span>
              <strong>{{ formatMoney(detailUser.totalSpend) }}</strong>
            </div>
            <div class="detail-stat">
              <span>最近调用</span>
              <strong class="small">{{ formatTime(aiStats?.lastAt) }}</strong>
            </div>
          </div>
        </el-tab-pane>

        <el-tab-pane label="资产列表" name="assets">
          <el-table v-loading="assetPage.loading" :data="assetPage.rows" row-key="id">
            <el-table-column label="预览" min-width="100">
              <template #default="{ row }">
                <el-image
                  v-if="row.kind === 'image' && (row.thumbUrl || row.url)"
                  :src="row.thumbUrl || row.url"
                  fit="cover"
                  class="asset-thumb"
                  :preview-src-list="[row.url]"
                  preview-teleported
                />
                <div v-else class="asset-icon" :class="`kind-${row.kind || 'file'}`">
                  <el-icon v-if="row.kind === 'video'"><VideoPlay /></el-icon>
                  <el-icon v-else-if="row.kind === 'music'"><Headset /></el-icon>
                  <el-icon v-else-if="row.kind === 'audio' || row.kind === 'tts'"><Microphone /></el-icon>
                  <el-icon v-else><Document /></el-icon>
                </div>
              </template>
            </el-table-column>
            <el-table-column label="类型" width="80">
              <template #default="{ row }">
                <el-tag size="small" effect="plain">{{ assetKindLabel(row.kind) }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="规格" width="130">
              <template #default="{ row }">{{ assetSpec(row) }}</template>
            </el-table-column>
            <el-table-column label="大小" width="100">
              <template #default="{ row }">{{ formatSize(row.sizeBytes) }}</template>
            </el-table-column>
            <el-table-column label="创建时间" width="170">
              <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
            </el-table-column>
            <el-table-column label="操作" width="90">
              <template #default="{ row }">
                <a v-if="row.url" class="asset-link" :href="row.url" target="_blank" rel="noreferrer">打开</a>
              </template>
            </el-table-column>
          </el-table>
          <div class="drawer-pager">
            <el-pagination
              v-model:current-page="assetPage.page"
              v-model:page-size="assetPage.pageSize"
              :total="assetPage.total"
              layout="total, prev, pager, next"
              @change="loadAssets"
            />
          </div>
        </el-tab-pane>

        <el-tab-pane label="交易记录" name="ledger">
          <el-table v-loading="ledger.loading" :data="ledger.rows" row-key="id">
            <el-table-column label="时间" width="170">
              <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
            </el-table-column>
            <el-table-column label="类型" width="90">
              <template #default="{ row }">{{ ledgerTypes[row.type] || row.type || '—' }}</template>
            </el-table-column>
            <el-table-column label="金额" width="110">
              <template #default="{ row }">
                <span :class="row.amount >= 0 ? 'income' : 'outcome'">
                  {{ row.amount >= 0 ? '+' : '-' }}{{ formatMoney(Math.abs(row.amount)) }}
                </span>
              </template>
            </el-table-column>
            <el-table-column label="余额" width="110">
              <template #default="{ row }">{{ formatMoney(row.balanceAfter) }}</template>
            </el-table-column>
            <el-table-column label="说明" min-width="180">
              <template #default="{ row }">{{ row.remark || '—' }}</template>
            </el-table-column>
          </el-table>
          <div class="drawer-pager">
            <el-pagination
              v-model:current-page="ledger.page"
              v-model:page-size="ledger.pageSize"
              :total="ledger.total"
              layout="total, prev, pager, next"
              @change="loadLedger"
            />
          </div>
        </el-tab-pane>

        <el-tab-pane label="AI 日志" name="logs">
          <el-table v-loading="logs.loading" :data="logs.rows" row-key="id">
            <el-table-column label="时间" width="170">
              <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
            </el-table-column>
            <el-table-column label="能力" width="90">
              <template #default="{ row }">{{ row.capability || '—' }}</template>
            </el-table-column>
            <el-table-column label="模型" min-width="150">
              <template #default="{ row }">
                <div class="model-cell">
                  <strong>{{ row.model || '—' }}</strong>
                  <small>{{ row.provider || '—' }}</small>
                </div>
              </template>
            </el-table-column>
            <el-table-column label="Tokens" width="130">
              <template #default="{ row }">入 {{ row.tokensIn }} / 出 {{ row.tokensOut }}</template>
            </el-table-column>
            <el-table-column label="金额" width="100">
              <template #default="{ row }">{{ formatMoney(row.retailAmount) }}</template>
            </el-table-column>
            <el-table-column label="耗时" width="90">
              <template #default="{ row }">{{ row.latencyMs ? `${row.latencyMs} ms` : '—' }}</template>
            </el-table-column>
            <el-table-column label="请求 ID" min-width="180">
              <template #default="{ row }">
                <el-tooltip :content="row.requestId || '—'" placement="top">
                  <span class="ellipsis">{{ row.requestId || '—' }}</span>
                </el-tooltip>
              </template>
            </el-table-column>
          </el-table>
          <div class="drawer-pager">
            <el-pagination
              v-model:current-page="logs.page"
              v-model:page-size="logs.pageSize"
              :total="logs.total"
              layout="total, prev, pager, next"
              @change="loadLogs"
            />
          </div>
        </el-tab-pane>
      </el-tabs>
    </el-drawer>

    <el-dialog v-model="editVisible" title="编辑用户" width="440px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="昵称">
          <el-input v-model="form.nickname" maxlength="64" />
        </el-form-item>
        <el-form-item label="状态">
          <el-radio-group v-model="form.status">
            <el-radio value="active">正常</el-radio>
            <el-radio value="disabled">停用</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">取消</el-button>
        <el-button type="primary" @click="submitEdit">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="resetVisible" title="重置密码" width="440px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="用户">{{ resetForm.nickname || resetForm.id }}</el-form-item>
        <el-form-item label="新密码">
          <el-input v-model="resetForm.password" show-password maxlength="64" placeholder="请输入新密码" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="resetVisible = false">取消</el-button>
        <el-button type="primary" @click="submitReset">确认重置</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.page-head {
  margin-bottom: 16px;
}

.page-head h2 {
  margin: 0;
  font-size: 20px;
  font-weight: 650;
}

.page-head p {
  margin: 6px 0 0;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.stat-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
  margin-bottom: 14px;
}

.stat {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 18px 20px;
}

.stat span {
  font-size: 12.5px;
  color: var(--cs-muted);
}

.stat strong {
  font-size: 26px;
  font-weight: 700;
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

.user-cell {
  display: flex;
  align-items: center;
  gap: 10px;
}

.user-cell strong {
  display: block;
  font-size: 13px;
}

.user-cell small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.balance {
  font-weight: 600;
  color: #d97706;
}

.plan-expire {
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--cs-muted);
}

.plan-none {
  color: var(--cs-muted);
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 12px;
}

.drawer-head {
  display: flex;
  align-items: center;
  gap: 12px;
}

.drawer-head strong {
  display: block;
  font-size: 15px;
}

.drawer-head small {
  font-size: 12px;
  color: var(--cs-muted);
}

.detail-section {
  margin: 20px 0 12px;
  font-size: 14px;
  font-weight: 600;
}

.detail-stat-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.detail-stat {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 14px 16px;
  border: 1px solid #e9edf3;
  border-radius: 10px;
  background: #fbfcfe;
}

.detail-stat span {
  font-size: 12px;
  color: var(--cs-muted);
}

.detail-stat strong {
  font-size: 20px;
  font-weight: 700;
}

.detail-stat strong.small {
  font-size: 13px;
  font-weight: 500;
}

.income {
  color: #16a34a;
}

.outcome {
  color: #dc2626;
}

.model-cell strong {
  display: block;
  font-size: 12.5px;
}

.model-cell small {
  color: var(--cs-muted);
  font-size: 11.5px;
}

.ellipsis {
  display: inline-block;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.drawer-pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 12px;
}

.asset-thumb {
  width: 52px;
  height: 52px;
  border-radius: 6px;
  overflow: hidden;
}

.asset-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 52px;
  height: 52px;
  border-radius: 6px;
  background: #f2f5fa;
  color: #8a95a5;
  font-size: 20px;
}

.asset-icon.kind-video {
  background: #f3edff;
  color: #7c3aed;
}

.asset-icon.kind-audio,
.asset-icon.kind-tts {
  background: #e9f8ef;
  color: #16a34a;
}

.asset-icon.kind-music {
  background: #fff5e6;
  color: #d97706;
}

.asset-icon.kind-text {
  background: #f2f4f7;
  color: #475569;
}

.asset-link {
  color: var(--cs-brand, #2f6bff);
  text-decoration: none;
}
</style>
