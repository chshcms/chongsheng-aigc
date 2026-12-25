<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  billingApi,
  type ClientBillingConfig,
  type ClientOverview,
  type ClientPlan,
} from '@cs/api-sdk'
import { useUserStore } from '@/stores/user'
import RowActions from '@/components/RowActions.vue'
import { useIsNarrow } from '@/composables/useIsNarrow'

const userStore = useUserStore()
const { isNarrow } = useIsNarrow()
// BYOK 租户无平台进件套餐，C 端只能选择独立会员钱包或免费使用。
const isByok = computed(() => userStore.tenant?.aiMode === 'byok')

const loading = ref(false)
const saving = ref(false)
const config = ref<ClientBillingConfig | null>(null)
const configForm = reactive({ mode: 'shared', allowRecharge: true, fallbackShared: false })
const overview = ref<ClientOverview | null>(null)

const plans = ref<ClientPlan[]>([])
const planVisible = ref(false)
const planForm = reactive({
  id: '',
  code: '',
  name: '',
  description: '',
  price: 0,
  periodDays: 30,
  status: 'active',
  sort: 0,
  featuresText: '',
})

// 套餐可包含的能力额度，额度在每个自然月重置。
const CAPABILITY_ITEMS = [
  { key: 'chat', label: '对话', unit: '千 tokens' },
  { key: 'image', label: '生图', unit: '张' },
  { key: 'video', label: '视频', unit: '秒' },
  { key: 'tts', label: '语音合成', unit: '千字符' },
  { key: 'asr', label: '语音识别', unit: '分钟' },
  { key: 'audio', label: '音频生成', unit: '秒' },
  { key: 'music', label: '音乐', unit: '首' },
  { key: 'digital_human', label: '数字人', unit: '秒' },
  { key: 'realtime_digital_human', label: '实时数字人', unit: '秒' },
  { key: 'embedding', label: '向量', unit: '千 tokens' },
  { key: 'rerank', label: '重排', unit: '千 tokens' },
  { key: 'moderation', label: '内容审核', unit: '次' },
]

interface QuotaDraft {
  enabled: boolean
  amount: number
}

const quotaDraft = reactive<Record<string, QuotaDraft>>({})

function resetQuotaDraft(quota: Record<string, number> = {}) {
  for (const item of CAPABILITY_ITEMS) {
    const amount = Number(quota[item.key] || 0)
    quotaDraft[item.key] = { enabled: amount > 0, amount }
  }
}

const modeLabels: Record<string, string> = {
  shared: '跟随租户套餐',
  independent: '独立会员与钱包',
  free: '用户免费使用',
}

function quotaToText(quota: Record<string, number>) {
  return Object.entries(quota || {})
    .map(([key, value]) => `${key}:${value}`)
    .join('\n')
}

function parseFeatures(text: string) {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)
}

async function loadConfig() {
  config.value = await billingApi.clientConfig()
  configForm.mode = config.value.mode || 'shared'
  if (isByok.value && configForm.mode === 'shared') {
    configForm.mode = 'independent'
  }
  configForm.allowRecharge = config.value.allowRecharge
  configForm.fallbackShared = isByok.value ? false : config.value.fallbackShared
}

async function loadOverview() {
  overview.value = await billingApi.clientOverview()
}

async function loadPlans() {
  plans.value = await billingApi.clientPlans()
}

async function loadAll() {
  loading.value = true
  try {
    await Promise.all([loadConfig(), loadOverview(), loadPlans()])
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

async function saveConfig() {
  saving.value = true
  try {
    config.value = await billingApi.saveClientConfig({ ...configForm })
    ElMessage.success('用户计费配置已保存')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

function openPlan(plan?: ClientPlan) {
  planForm.id = plan?.id || ''
  planForm.code = plan?.code || ''
  planForm.name = plan?.name || ''
  planForm.description = plan?.description || ''
  planForm.price = plan?.price ?? 0
  planForm.periodDays = plan?.periodDays ?? 30
  planForm.status = plan?.status || 'active'
  planForm.sort = plan?.sort ?? 0
  resetQuotaDraft(plan?.quota || { chat: 1000, image: 100 })
  planForm.featuresText = plan ? (plan.features || []).join('\n') : ''
  planVisible.value = true
}

function collectQuota() {
  const quota: Record<string, number> = {}
  for (const item of CAPABILITY_ITEMS) {
    const draft = quotaDraft[item.key]
    if (draft?.enabled && draft.amount > 0) quota[item.key] = Number(draft.amount)
  }
  return quota
}

async function submitPlan() {
  if (!planForm.code.trim() || !planForm.name.trim()) {
    ElMessage.warning('请填写套餐编码与名称')
    return
  }
  saving.value = true
  try {
    await billingApi.saveClientPlan(
      {
        code: planForm.code.trim(),
        name: planForm.name.trim(),
        description: planForm.description,
        price: Number(planForm.price),
        periodDays: Number(planForm.periodDays),
        quota: collectQuota(),
        features: parseFeatures(planForm.featuresText),
        status: planForm.status,
        sort: Number(planForm.sort),
      },
      planForm.id || undefined,
    )
    ElMessage.success('套餐已保存')
    planVisible.value = false
    await Promise.all([loadPlans(), loadOverview()])
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

async function removePlan(plan: ClientPlan) {
  try {
    await ElMessageBox.confirm(`确认删除套餐「${plan.name}」？`, '删除套餐', { type: 'warning' })
    await billingApi.deleteClientPlan(plan.id)
    ElMessage.success('已删除')
    await loadPlans()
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
        <h2>用户计费</h2>
        <p>
          C 端计费独立于平台结算：租户如何向自己的 C 端用户收费。
        </p>
      </div>
      <div class="head-actions">
        <el-button v-perm="'admin:billing:client:manage'" type="primary" @click="openPlan()">新建会员套餐</el-button>
      </div>
    </section>

    <div class="stat-grid">
      <div class="stat-card">
        <span>当前模式</span>
        <strong>{{ modeLabels[config?.mode || 'shared'] }}</strong>
        <small>AI 接入：{{ config?.aiMode === 'byok' ? '自备密钥（平台不计费）' : '平台上游' }}</small>
      </div>
      <div class="stat-card">
        <span>用户钱包余额</span>
        <strong>¥{{ (overview?.walletBalance ?? 0).toFixed(2) }}</strong>
        <small>{{ overview?.walletCount ?? 0 }} 个钱包</small>
      </div>
      <div class="stat-card">
        <span>生效会员</span>
        <strong>{{ overview?.activeMembers ?? 0 }}</strong>
        <small>{{ overview?.planCount ?? 0 }} 个在售套餐</small>
      </div>
      <div class="stat-card">
        <span>本月充值 / 消费</span>
        <strong>¥{{ (overview?.monthRecharge ?? 0).toFixed(2) }}</strong>
        <small>消费 ¥{{ (overview?.monthConsume ?? 0).toFixed(2) }} · 待确认 {{ overview?.pendingOrders ?? 0 }}</small>
      </div>
    </div>

    <section class="cs-card config-card">
      <div class="config-head">
        <h3>计费策略</h3>
      </div>
      <el-form label-position="top" class="config-form">
        <el-form-item label="C 端用户计费模式">
          <el-radio-group v-model="configForm.mode">
            <el-radio-button value="independent">独立会员与钱包</el-radio-button>
            <el-radio-button v-if="!isByok" value="shared">跟随租户套餐</el-radio-button>
            <el-radio-button value="free">用户免费使用</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <template v-if="configForm.mode === 'independent'">
          <div v-if="!isByok" class="switch-row">
            <el-switch v-model="configForm.fallbackShared" :disabled="configForm.mode !== 'independent'" />
            <span>个人余额不足时允许回落租户额度/钱包</span>
          </div>
          <p class="hint">
            {{ isByok
              ? '独立模式下扣费顺序：个人会员额度 → 个人钱包（按零售价）→ 拒绝。'
              : '独立模式下扣费顺序：个人会员额度 → 个人钱包（按零售价）→ 回落租户（如开启）→ 拒绝。' }}
          </p>
        </template>
        <div class="config-actions">
          <el-button v-perm="'admin:billing:client:manage'" type="primary" :loading="saving" @click="saveConfig">保存配置</el-button>
        </div>
      </el-form>
    </section>

    <section class="cs-card">
      <div class="card-head">
        <h3>会员套餐</h3>
      </div>

      <el-table :data="plans">
        <el-table-column prop="code" label="编码" width="140" />
        <el-table-column prop="name" label="名称" min-width="140" />
        <el-table-column label="价格" width="100">
          <template #default="{ row }">¥{{ row.price }}</template>
        </el-table-column>
        <el-table-column label="周期" width="90">
          <template #default="{ row }">{{ row.periodDays }} 天</template>
        </el-table-column>
        <el-table-column label="额度" min-width="200">
          <template #default="{ row }">
            <span class="quota-text">{{ quotaToText(row.quota).replace(/\n/g, '、') || '—' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 'active' ? 'success' : 'info'">
              {{ row.status === 'active' ? '在售' : '下架' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" :width="isNarrow ? 70 : 120" align="center" fixed="right">
          <template #default="{ row }">
            <RowActions
              :actions="[
                {
                  label: '编辑',
                  perm: 'admin:billing:client:manage',
                  onClick: () => openPlan(row),
                },
                {
                  label: '删除',
                  perm: 'admin:billing:client:manage',
                  danger: true,
                  onClick: () => removePlan(row),
                },
              ]"
            />
          </template>
        </el-table-column>
      </el-table>
    </section>

    <el-dialog v-model="planVisible" :title="planForm.id ? '编辑会员套餐' : '新建会员套餐'" width="680px" destroy-on-close>
      <el-form label-position="top">
        <div class="form-grid">
          <el-form-item label="套餐编码">
            <el-input v-model="planForm.code" placeholder="如 member-month" :disabled="!!planForm.id" />
          </el-form-item>
          <el-form-item label="套餐名称">
            <el-input v-model="planForm.name" placeholder="如 月度会员" />
          </el-form-item>
          <el-form-item label="价格（元）">
            <el-input-number v-model="planForm.price" :min="0" :precision="2" controls-position="right" />
          </el-form-item>
          <el-form-item label="有效期（天）">
            <el-input-number v-model="planForm.periodDays" :min="1" controls-position="right" />
          </el-form-item>
        </div>
        <el-form-item label="套餐说明">
          <el-input v-model="planForm.description" placeholder="一句话介绍该会员" />
        </el-form-item>
        <div class="quota-head">
          <span class="quota-title">包含额度</span>
          <span class="quota-sub">勾选后填写额度，额度在每个自然月重置。</span>
        </div>
        <div class="quota-list">
          <div v-for="item in CAPABILITY_ITEMS" :key="item.key" class="quota-row">
            <el-checkbox v-model="quotaDraft[item.key].enabled" class="quota-label">{{ item.label }}</el-checkbox>
            <el-input-number
              v-model="quotaDraft[item.key].amount"
              :min="0"
              :disabled="!quotaDraft[item.key].enabled"
              size="small"
              controls-position="right"
              class="quota-amount"
            />
            <span class="quota-unit">{{ item.unit }}</span>
          </div>
        </div>
        <p class="quota-hint">未勾选表示套餐不包含该能力；勾选后请填写每月可用额度。</p>
        <el-form-item label="权益说明">
          <el-input v-model="planForm.featuresText" type="textarea" :rows="3" placeholder="每行一条权益" />
        </el-form-item>
        <div class="form-grid">
          <el-form-item label="状态">
            <el-select v-model="planForm.status">
              <el-option label="在售" value="active" />
              <el-option label="下架" value="disabled" />
            </el-select>
          </el-form-item>
          <el-form-item label="排序">
            <el-input-number v-model="planForm.sort" :min="0" controls-position="right" />
          </el-form-item>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="planVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitPlan">保存</el-button>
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
  font-size: 20px;
  font-weight: 650;
}

.stat-card small {
  font-size: 11.5px;
  color: #98a3b2;
}

.config-card {
  padding: 16px;
  margin-bottom: 16px;
}

.config-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}

.config-head h3 {
  margin: 0;
  font-size: 15px;
}

.config-form {
  max-width: 760px;
}

.config-actions {
  margin-top: 8px;
}

.switch-row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 10px;
  font-size: 13px;
  color: #4a5b70;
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

.quota-text {
  font-size: 12px;
  color: var(--cs-muted);
}

.hint {
  margin: 0;
  font-size: 11.5px;
  color: #98a3b2;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 14px;
}

.quota-head {
  display: flex;
  align-items: baseline;
  gap: 10px;
  margin: 4px 0 10px;
}

.quota-title {
  font-size: 13px;
  font-weight: 600;
}

.quota-sub {
  font-size: 12px;
  color: var(--cs-muted);
}

.quota-list {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px 16px;
  padding: 12px 14px;
  border: 1px solid var(--cs-border, #e6eaf2);
  border-radius: 10px;
}

.quota-row {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.quota-label {
  width: 84px;
  margin-right: 0;
  flex-shrink: 0;
}

.quota-amount {
  width: 104px;
  flex-shrink: 0;
}

.quota-unit {
  font-size: 12px;
  color: var(--cs-muted);
  white-space: nowrap;
}

.quota-hint {
  margin: 8px 0 16px;
  font-size: 12px;
  color: var(--cs-muted);
  line-height: 1.6;
}

@media (max-width: 760px) {
  .quota-list {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 1100px) {
  .stat-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
