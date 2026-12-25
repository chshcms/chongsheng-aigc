<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { ArrowRight } from '@element-plus/icons-vue'
import { aiApi, billingApi, type TenantModelInputPrice, type TenantModelPrice } from '@cs/api-sdk'

const capabilities = [
  { value: 'chat', label: '对话 chat' },
  { value: 'image', label: '生图 image' },
  { value: 'video', label: '视频 video' },
  { value: 'audio', label: '音频 audio' },
  { value: 'tts', label: '语音合成 tts' },
  { value: 'asr', label: '语音识别 asr' },
  { value: 'embedding', label: '向量 embedding' },
  { value: 'rerank', label: '重排 rerank' },
  { value: 'music', label: '音乐 music' },
  { value: 'digital_human', label: '数字人 digital_human' },
  { value: 'realtime_digital_human', label: '实时数字人 realtime_digital_human' },
  { value: 'voice_clone', label: '声音复刻 voice_clone' },
]

const variantKeys: Record<string, string> = {
  resolution: '分辨率',
  size: '尺寸',
  ratio: '比例',
  duration: '时长',
  quality: '清晰度',
  voice: '音色',
  style: '风格',
  quantity: '数量',
}

const loading = ref(false)
const submitting = ref(false)
const rows = ref<TenantModelPrice[]>([])
const capability = ref('')
const keyword = ref('')
const dialogVisible = ref(false)
const editing = ref<TenantModelPrice | null>(null)
const retailPrice = ref(0)
// 输入类型零售价（text/image/video/audio），仅平台已配置的输入档位可调。
const inputRetail = ref<Record<string, number>>({})
// 平台托管模式不展示上游成本价；BYOK 模式不展示进件价与建议零售价。
const aiMode = ref('')
const tableRef = ref()

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  if (!kw) return rows.value
  return rows.value.filter((row) =>
    [row.provider, row.providerName, row.model, row.modelName]
      .some((item) => item.toLowerCase().includes(kw)),
  )
})

interface PriceGroup {
  key: string
  provider: string
  providerName: string
  children: TenantModelPrice[]
}

// 按厂商分组，el-table 树形数据支持点击展开/收起。
const groups = computed<PriceGroup[]>(() => {
  const map = new Map<string, PriceGroup>()
  for (const row of filtered.value) {
    const group = map.get(row.provider) || {
      key: row.provider,
      provider: row.provider,
      providerName: row.providerName || row.provider,
      children: [],
    }
    group.children.push(row)
    map.set(row.provider, group)
  }
  return [...map.values()]
})

function rowKey(row: PriceGroup | TenantModelPrice) {
  if ('children' in row) return `group:${row.provider}`
  return [row.provider, row.capability, row.model, row.variant].join('|')
}

function priceRowClass({ row }: { row: PriceGroup | TenantModelPrice }) {
  return 'children' in row ? 'is-provider-row' : ''
}

// 整行点击都可展开/收起，点击箭头时交给表格自身处理避免重复切换。
function handleRowClick(row: PriceGroup | TenantModelPrice, _column: unknown, event: Event) {
  if (!('children' in row)) return
  const target = event?.target as HTMLElement | null
  if (target?.closest('.el-table__expand-icon')) return
  tableRef.value?.toggleRowExpansion(row)
}

// 分组展开状态：默认展开按钮移到操作列后，需要自行记录以控制箭头方向。
const expandedKeys = ref<string[]>([])

function isExpanded(row: PriceGroup) {
  return expandedKeys.value.includes(rowKey(row))
}

function handleExpandChange(row: PriceGroup | TenantModelPrice, expanded: boolean) {
  const key = rowKey(row)
  expandedKeys.value = expanded
    ? [...expandedKeys.value.filter((item) => item !== key), key]
    : expandedKeys.value.filter((item) => item !== key)
}

function toggleGroup(row: PriceGroup) {
  tableRef.value?.toggleRowExpansion(row)
}

function capabilityLabel(value: string) {
  return capabilities.find((item) => item.value === value)?.label || value
}

function variantLabel(variant: string) {
  if (!variant) return '默认'
  return variant
    .split(';')
    .map((part) => {
      const [key, value] = part.split('=')
      return `${variantKeys[key] || key} ${value ?? ''}`.trim()
    })
    .join(' · ')
}

async function load() {
  loading.value = true
  try {
    rows.value = await billingApi.tenantModelPrices(capability.value || undefined)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
  await nextTick()
  // 默认展开第一个厂商分组。
  const first = groups.value[0]
  if (first) tableRef.value?.toggleRowExpansion(first, true)
}

function openAdjust(row: TenantModelPrice) {
  editing.value = row
  retailPrice.value = row.retailPrice
  inputRetail.value = Object.fromEntries((row.inputs || []).map((item) => [item.type, item.retailPrice]))
  dialogVisible.value = true
}

// 列表价格：未配置（0）显示 -，避免误读为免费。
function priceText(value: number) {
  return value > 0 ? `¥${value}` : '-'
}

// 弹窗内平台价按实际数值展示，0 不显示为 -。
function platformInputPrice(item: TenantModelInputPrice) {
  if (aiMode.value === 'byok') return `成本价 ¥${item.costPrice}`
  if (aiMode.value === 'platform') return `进件价 ¥${item.inboundPrice} · 建议 ¥${item.suggestPrice}`
  return `成本 ¥${item.costPrice} · 进件 ¥${item.inboundPrice} · 建议 ¥${item.suggestPrice}`
}

// 输出价格的平台价：按当前算力模式展示成本/进件/建议价。
const platformOutputPrice = computed(() => {
  const row = editing.value
  if (!row) return ''
  if (aiMode.value === 'byok') return `成本价 ¥${row.costPrice}`
  if (aiMode.value === 'platform') return `进件价 ¥${row.inboundPrice} · 建议 ¥${row.suggestPrice}`
  return `成本 ¥${row.costPrice} · 进件 ¥${row.inboundPrice} · 建议 ¥${row.suggestPrice}`
})

async function submit() {
  const row = editing.value
  if (!row) return
  if (retailPrice.value < 0) {
    ElMessage.warning('零售价不能为负')
    return
  }
  for (const item of row.inputs || []) {
    const value = inputRetail.value[item.type]
    if (value === undefined || value === null) continue
    if (value < 0) {
      ElMessage.warning(`${item.label}输入零售价不能为负`)
      return
    }
    if (item.inboundPrice > 0 && value < item.inboundPrice) {
      ElMessage.warning(`${item.label}输入零售价不能低于进件价`)
      return
    }
  }
  submitting.value = true
  try {
    await billingApi.saveTenantModelPrice({
      provider: row.provider,
      capability: row.capability,
      model: row.model,
      variant: row.variant,
      retailPrice: Number(retailPrice.value),
      inputRetailPrices: row.inputs?.length ? { ...inputRetail.value } : undefined,
    })
    ElMessage.success('零售价已保存，新请求按新价格计费')
    dialogVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    submitting.value = false
  }
}

async function loadAIMode() {
  try {
    const access = await aiApi.access()
    aiMode.value = access.aiMode
  } catch {
    aiMode.value = ''
  }
}

onMounted(() => {
  void loadAIMode()
  void load()
})
</script>

<template>
  <div v-loading="loading" class="page-container">
    <section class="page-head">
      <div>
        <h2>价目配置</h2>
        <p>
          租户可按模型维护自己的零售价，用于 C 端计费。
          平台调价后会自动同步，租户零售价保持不变；历史用量按快照结算。
        </p>
      </div>
      <div class="head-actions">
        <el-select v-model="capability" placeholder="全部能力" clearable style="width: 160px" @change="load">
          <el-option v-for="item in capabilities" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-input v-model="keyword" placeholder="搜索厂商 / 模型" clearable style="width: 200px" />
      </div>
    </section>

    <section class="cs-card table-card">
      <el-empty v-if="!filtered.length && !loading" description="平台暂未在模型管理中配置模型价目" />
      <el-table
        v-else
        ref="tableRef"
        :data="groups"
        :row-key="rowKey"
        :tree-props="{ children: 'children' }"
        :row-class-name="priceRowClass"
        :default-expand-all="false"
        stripe
        @row-click="handleRowClick"
        @expand-change="handleExpandChange"
      >
        <el-table-column label="厂商" min-width="180">
          <template #default="{ row }">
            <div class="provider-cell">
              <span class="provider-name">{{ row.providerName || row.provider }}</span>
              <el-tag v-if="row.children" size="small" type="info" class="custom-tag">
                {{ row.children.length }} 项
              </el-tag>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="能力" min-width="130">
          <template #default="{ row }">{{ row.children ? '' : capabilityLabel(row.capability) }}</template>
        </el-table-column>
        <el-table-column label="模型" min-width="200">
          <template #default="{ row }">
            <div v-if="!row.children" class="model-cell">
              <strong>{{ row.modelName || row.model }}</strong>
              <small>{{ row.model }}</small>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="规格" min-width="170">
          <template #default="{ row }">{{ row.children ? '' : variantLabel(row.variant) }}</template>
        </el-table-column>
        <el-table-column label="计量单位" min-width="110">
          <template #default="{ row }">{{ row.children ? '' : row.unit }}</template>
        </el-table-column>
        <el-table-column v-if="aiMode !== 'platform'" label="成本价" min-width="110">
          <template #default="{ row }">{{ row.children ? '' : priceText(row.costPrice) }}</template>
        </el-table-column>
        <el-table-column v-if="aiMode !== 'byok'" label="进件价" min-width="160">
          <template #default="{ row }">
            <template v-if="!row.children">
              <template v-if="row.inputs?.length">
                <div v-for="item in row.inputs" :key="item.type" class="input-retail-line">
                  <span class="retail-label">{{ item.label }}</span>
                  <span>{{ priceText(item.inboundPrice) }}</span>
                </div>
                <div v-if="row.inboundPrice > 0" class="input-retail-line">
                  <span class="retail-label">输出</span>
                  <span>{{ priceText(row.inboundPrice) }}</span>
                </div>
              </template>
              <span v-else>{{ priceText(row.inboundPrice) }}</span>
            </template>
          </template>
        </el-table-column>
        <el-table-column v-if="aiMode !== 'byok'" label="建议零售价" min-width="170">
          <template #default="{ row }">
            <template v-if="!row.children">
              <template v-if="row.inputs?.length">
                <div v-for="item in row.inputs" :key="item.type" class="input-retail-line">
                  <span class="retail-label">{{ item.label }}</span>
                  <span>{{ priceText(item.suggestPrice) }}</span>
                </div>
                <div v-if="row.suggestPrice > 0" class="input-retail-line">
                  <span class="retail-label">输出</span>
                  <span>{{ priceText(row.suggestPrice) }}</span>
                </div>
              </template>
              <span v-else>{{ priceText(row.suggestPrice) }}</span>
            </template>
          </template>
        </el-table-column>
        <el-table-column label="零售价" min-width="220">
          <template #default="{ row }">
            <template v-if="!row.children">
              <div v-for="item in row.inputs || []" :key="item.type" class="input-retail-line">
                <span class="retail-label">{{ item.label }}</span>
                <span class="retail">{{ priceText(item.retailPrice) }}</span>
                <el-tag v-if="item.customized" size="small" type="success" class="custom-tag">自定义</el-tag>
              </div>
              <div class="input-retail-line">
                <span class="retail-label">输出</span>
                <span class="retail">{{ priceText(row.retailPrice) }}</span>
                <el-tag v-if="row.customized" size="small" type="success" class="custom-tag">自定义</el-tag>
              </div>
            </template>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="120" fixed="right" align="right">
          <template #default="{ row }">
            <div class="op-cell">
              <el-button
                v-if="!row.children"
                v-perm="'admin:billing:price:save'"
                link
                type="primary"
                @click="openAdjust(row)"
              >
                调价
              </el-button>
              <el-icon
                v-else
                class="group-arrow"
                :class="{ 'is-expanded': isExpanded(row) }"
                title="展开/收起"
                @click.stop="toggleGroup(row)"
              >
                <ArrowRight />
              </el-icon>
            </div>
          </template>
        </el-table-column>
      </el-table>
    </section>

    <el-dialog v-model="dialogVisible" title="调整零售价" width="520px" destroy-on-close>
      <el-form v-if="editing" label-position="top">
        <div class="form-grid">
          <el-form-item label="厂商">
            <el-input :model-value="editing.providerName || editing.provider" disabled />
          </el-form-item>
          <el-form-item label="能力">
            <el-input :model-value="capabilityLabel(editing.capability)" disabled />
          </el-form-item>
        </div>
        <div class="form-grid">
          <el-form-item label="模型">
            <el-input :model-value="editing.model" disabled />
          </el-form-item>
          <el-form-item label="规格">
            <el-input :model-value="variantLabel(editing.variant)" disabled />
          </el-form-item>
        </div>
        <div class="form-grid">
          <el-form-item label="计量单位">
            <el-input :model-value="editing.unit" disabled />
          </el-form-item>
          <el-form-item label="计费方式">
            <el-input :model-value="editing.inputs?.length ? '输入 + 输出' : '仅输出'" disabled />
          </el-form-item>
        </div>
        <div v-if="editing.inputs?.length" class="price-section">
          <div class="price-section-title">输入价格</div>
          <div v-for="item in editing.inputs" :key="item.type" class="form-grid input-price-row">
            <el-form-item :label="`${item.label}（${item.unit}）`">
              <el-input :model-value="platformInputPrice(item)" disabled />
            </el-form-item>
            <el-form-item label="零售价（元）">
              <el-input-number
                v-model="inputRetail[item.type]"
                :min="0"
                :precision="4"
                :step="0.001"
                controls-position="right"
              />
            </el-form-item>
          </div>
        </div>
        <div class="price-section">
          <div class="price-section-title">
            输出价格
            <span class="price-section-unit">（元/{{ editing.unit || '-' }}）</span>
          </div>
          <div class="form-grid">
            <el-form-item label="平台价">
              <el-input :model-value="platformOutputPrice" disabled />
            </el-form-item>
            <el-form-item label="零售价（元）">
              <el-input-number v-model="retailPrice" :min="0" :precision="4" :step="0.001" controls-position="right" />
            </el-form-item>
          </div>
        </div>
        <p class="hint">
          零售价用于 C 端计费与用量统计；平台模式下租户自身仍按进件价与平台结算，请确保零售价不低于进件价。
          输入零售价按输入类型（文本/图片/视频/音频）分别计费，平台未配置的输入类型不可调。
        </p>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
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
  max-width: 720px;
  margin: 6px 0 0;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--cs-muted);
}

.head-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.table-card {
  padding: 12px 14px;
}

/* 多行价格单元格会让同行其他列上下错位，统一垂直居中。 */
.table-card :deep(.el-table__cell) {
  vertical-align: middle;
}

.model-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.model-cell small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.provider-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.provider-name {
  min-width: 0;
  overflow: hidden;
  font-weight: 600;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.retail {
  font-weight: 600;
  color: #2563eb;
}

.input-retail-line {
  display: flex;
  align-items: center;
  gap: 6px;
  line-height: 1.7;
}

.retail-label {
  min-width: 58px;
  color: var(--cs-text-secondary, #64748b);
}

.price-section {
  margin-top: 12px;
  padding: 10px 12px 2px;
  border-radius: 8px;
  background: var(--cs-surface-2, #f8fafc);
}

.price-section-title {
  margin-bottom: 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--cs-text, #0f172a);
}

.price-section-unit {
  font-weight: 400;
  color: var(--cs-muted, #94a3b8);
}

.input-price-row {
  padding-left: 10px;
}

.table-card :deep(.is-provider-row) {
  cursor: pointer;
}

/* 树形展开箭头已移到操作列，隐藏默认的首列箭头。 */
.table-card :deep(.el-table__expand-icon) {
  display: none;
}

.op-cell {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
}

.group-arrow {
  font-size: 14px;
  color: var(--cs-muted, #94a3b8);
  cursor: pointer;
  transition: transform 0.2s ease, color 0.2s ease;
}

.group-arrow:hover {
  color: var(--cs-primary, #2563eb);
}

.group-arrow.is-expanded {
  transform: rotate(90deg);
}

.table-card :deep(.is-provider-row) td {
  background: var(--cs-fill, #f6f8fb);
}

.custom-tag {
  flex: none;
  margin-left: 0;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.hint {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--cs-muted);
}
</style>
