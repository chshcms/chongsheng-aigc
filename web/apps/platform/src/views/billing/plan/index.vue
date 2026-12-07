<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { billingApi, type BillingPlan, type SavePlanPayload } from '@cs/api-sdk'
import { useIsMobile } from '@/composables/useResponsive'
import TableActions from '@/components/TableActions.vue'

const isMobile = useIsMobile()
const loading = ref(false)
const submitting = ref(false)
const plans = ref<BillingPlan[]>([])
const visible = ref(false)
const editingId = ref('')
const form = reactive({
  code: '',
  name: '',
  description: '',
  price: 0,
  periodDays: 30,
  status: 'active',
  sort: 0,
  quota: {} as Record<string, number>,
  enabled: {} as Record<string, boolean>,
  featuresText: '',
})

// 包含额度按能力逐项填写，避免用户手写文本格式。
const quotaCapabilities = [
  { value: 'chat', label: '对话', unit: '千 tokens' },
  { value: 'image', label: '生图', unit: '张' },
  { value: 'video', label: '视频', unit: '秒' },
  { value: 'tts', label: '语音合成', unit: '千字符' },
  { value: 'asr', label: '语音识别', unit: '分钟' },
  { value: 'audio', label: '音频生成', unit: '秒' },
  { value: 'embedding', label: '向量', unit: '千 tokens' },
  { value: 'rerank', label: '重排', unit: '千 tokens' },
  { value: 'music', label: '音乐', unit: '首' },
]

// 已知能力固定展示；历史套餐里出现的其他能力同样保留可编辑。
const quotaRows = computed(() => {
  const known = new Set(quotaCapabilities.map((item) => item.value))
  const extras = Object.keys(form.quota)
    .filter((key) => !known.has(key))
    .map((key) => ({ value: key, label: key, unit: '' }))
  return [...quotaCapabilities, ...extras]
})

const title = computed(() => (editingId.value ? '编辑套餐' : '新建套餐'))

async function load() {
  loading.value = true
  try {
    plans.value = await billingApi.platformPlans()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editingId.value = ''
  const quota: Record<string, number> = {}
  const enabled: Record<string, boolean> = {}
  for (const cap of quotaCapabilities) {
    quota[cap.value] = 0
    enabled[cap.value] = false
  }
  quota.chat = 1000
  quota.image = 100
  enabled.chat = true
  enabled.image = true
  Object.assign(form, {
    code: '',
    name: '',
    description: '',
    price: 0,
    periodDays: 30,
    status: 'active',
    sort: plans.value.length + 1,
    quota,
    enabled,
    featuresText: '',
  })
  visible.value = true
}

function openEdit(plan: BillingPlan) {
  editingId.value = plan.id
  const quota: Record<string, number> = {}
  const enabled: Record<string, boolean> = {}
  for (const cap of quotaCapabilities) {
    quota[cap.value] = 0
    enabled[cap.value] = false
  }
  for (const [key, value] of Object.entries(plan.quota || {})) {
    quota[key] = Number(value) || 0
    enabled[key] = true
  }
  Object.assign(form, {
    code: plan.code,
    name: plan.name,
    description: plan.description,
    price: plan.price,
    periodDays: plan.periodDays,
    status: plan.status,
    sort: plan.sort,
    quota,
    enabled,
    featuresText: (plan.features || []).join('\n'),
  })
  visible.value = true
}

// 只有勾选“支持”的能力才写入套餐额度。
function buildQuota(): Record<string, number> {
  const quota: Record<string, number> = {}
  for (const [key, value] of Object.entries(form.quota)) {
    if (!form.enabled[key]) continue
    quota[key] = Number(value) || 0
  }
  return quota
}

async function submit() {
  if (!form.code || !form.name) {
    ElMessage.warning('请填写套餐编码与名称')
    return
  }
  submitting.value = true
  const payload: SavePlanPayload = {
    code: form.code,
    name: form.name,
    description: form.description,
    price: Number(form.price),
    periodDays: Number(form.periodDays) || 30,
    quota: buildQuota(),
    features: form.featuresText
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean),
    status: form.status,
    sort: Number(form.sort) || 0,
  }
  try {
    await billingApi.savePlan(payload, editingId.value || undefined)
    ElMessage.success('套餐已保存')
    visible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    submitting.value = false
  }
}

async function remove(plan: BillingPlan) {
  try {
    await ElMessageBox.confirm(`确认删除套餐「${plan.name}」？`, '删除套餐', { type: 'warning' })
    await billingApi.deletePlan(plan.id)
    ElMessage.success('已删除')
    await load()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

function quotaLabel(cap: string) {
  const map: Record<string, string> = {
    chat: '对话(千 tokens)',
    image: '图片(张)',
    video: '视频(秒)',
    tts: '语音(千字符)',
    asr: '识别(分钟)',
    audio: '音频(秒)',
    embedding: '向量(千 tokens)',
    rerank: '重排(千 tokens)',
    music: '音乐(首)',
  }
  return map[cap] || cap
}

onMounted(load)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>套餐管理</h2>
        <p>套餐价格按周期一次性收取，超出套餐额度的部分按价目表从租户钱包扣减。</p>
      </div>
      <el-button type="primary" @click="openCreate">新建套餐</el-button>
    </section>

    <section class="cs-card table-card">
      <el-table v-loading="loading" :data="plans" row-key="id">
        <el-table-column label="套餐" min-width="200">
          <template #default="{ row }">
            <div class="plan-cell">
              <strong>{{ row.name }}</strong>
              <small>{{ row.code }} · {{ row.description || '暂无描述' }}</small>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="套餐价格" width="120">
          <template #default="{ row }">
            <span class="price">¥{{ row.price }}</span>
            <small class="muted"> / {{ row.periodDays }} 天</small>
          </template>
        </el-table-column>
        <el-table-column label="包含额度（每月）" min-width="260">
          <template #default="{ row }">
            <el-tag v-for="(value, key) in row.quota" :key="key" size="small" class="cap-tag">
              {{ quotaLabel(String(key)) }} {{ value }}
            </el-tag>
            <span v-if="!Object.keys(row.quota || {}).length" class="muted">未配置</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.status === 'active' ? 'success' : 'info'" size="small">
              {{ row.status === 'active' ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="sort" label="排序" width="80" />
        <el-table-column label="操作" :width="isMobile ? 84 : 140" fixed="right">
          <template #default="{ row }">
            <TableActions
              :actions="[
                { key: 'edit', label: '编辑', perm: 'platform:billing:plan:save', onClick: () => openEdit(row) },
                {
                  key: 'remove',
                  label: '删除',
                  type: 'danger',
                  perm: 'platform:billing:plan:save',
                  onClick: () => remove(row),
                },
              ]"
            />
          </template>
        </el-table-column>
      </el-table>
    </section>

    <el-dialog v-model="visible" :title="title" width="560px" destroy-on-close>
      <el-form label-position="top">
        <div class="form-grid">
          <el-form-item label="套餐编码">
            <el-input v-model="form.code" placeholder="如 starter" :disabled="!!editingId" />
          </el-form-item>
          <el-form-item label="套餐名称">
            <el-input v-model="form.name" placeholder="如 基础版" />
          </el-form-item>
          <el-form-item label="套餐价格（元）">
            <el-input-number v-model="form.price" :min="0" :precision="2" :step="10" controls-position="right" />
          </el-form-item>
          <el-form-item label="周期（天）">
            <el-input-number v-model="form.periodDays" :min="1" controls-position="right" />
          </el-form-item>
          <el-form-item label="排序">
            <el-input-number v-model="form.sort" :min="0" controls-position="right" />
          </el-form-item>
          <el-form-item label="状态">
            <el-select v-model="form.status">
              <el-option label="启用" value="active" />
              <el-option label="停用" value="disabled" />
            </el-select>
          </el-form-item>
        </div>
        <el-form-item label="套餐描述">
          <el-input v-model="form.description" placeholder="一句话说明适用场景" />
        </el-form-item>
        <el-form-item>
          <template #label>
            <span class="form-label">每月包含额度<small>额度在每个自然月重置</small></span>
          </template>
          <div class="quota-list">
            <div v-for="cap in quotaRows" :key="cap.value" class="quota-row">
              <el-checkbox v-model="form.enabled[cap.value]" class="quota-check" />
              <span class="quota-label">{{ cap.label }}</span>
              <el-input-number
                v-model="form.quota[cap.value]"
                :min="0"
                :precision="0"
                :step="1"
                :disabled="!form.enabled[cap.value]"
                controls-position="right"
                class="quota-input"
              />
              <span class="quota-unit">{{ cap.unit || '—' }}</span>
            </div>
          </div>
          <small class="hint">勾选「支持」后填写包含额度；未勾选表示套餐不包含该能力。</small>
        </el-form-item>
        <el-form-item label="卖点（每行一条）">
          <el-input v-model="form.featuresText" type="textarea" :rows="6" placeholder="每月 500 万 tokens 对话额度" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="visible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submit">保存</el-button>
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

.table-card {
  padding: 8px 14px 14px;
}

.plan-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.plan-cell small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.price {
  font-weight: 600;
  color: #2563eb;
}

.muted {
  color: var(--cs-muted);
  font-size: 12px;
}

.cap-tag {
  margin: 2px 4px 2px 0;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 0 16px;
}

.quota-list {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.form-label {
  display: inline-flex;
  align-items: baseline;
  gap: 8px;
}

.form-label small {
  font-size: 11.5px;
  font-weight: 400;
  color: var(--cs-muted);
}

.quota-row {
  display: flex;
  align-items: center;
  gap: 12px;
}

.quota-check {
  flex: none;
  margin-right: -4px;
}

.quota-label {
  flex: none;
  width: 96px;
  font-size: 13px;
}

.quota-input {
  flex: 1;
  width: auto;
  min-width: 0;
}

.quota-unit {
  flex: none;
  width: 88px;
  font-size: 12px;
  color: var(--cs-muted);
}

@media (max-width: 720px) {
  .form-grid {
    grid-template-columns: 1fr;
  }

  .quota-label {
    width: 76px;
  }

  .quota-unit {
    width: 64px;
    font-size: 11px;
  }
}

.hint {
  display: block;
  margin-top: 4px;
  font-size: 11px;
  color: #98a3b2;
}
</style>
