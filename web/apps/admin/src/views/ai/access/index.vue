<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { aiApi, type AIAccess, type AICatalogItem, type AIModelSpec, type AIProvider } from '@cs/api-sdk'
import { ModelManageDialog } from '@cs/ui'
import { Plus } from '@element-plus/icons-vue'

interface KeyForm {
  id: string
  name: string
  apiKey: string
  masked: string
  hasKey: boolean
  capabilities: string[]
  weight: number
  enabled: boolean
}

const loading = ref(false)
const submitting = ref(false)
const access = ref<AIAccess | null>(null)
const catalog = ref<AICatalogItem[]>([])
const visible = ref(false)
const form = reactive({ providerKey: '', baseUrl: '', enabled: true, keys: [] as KeyForm[] })
const modelVisible = ref(false)
const modelTarget = ref<AIProvider | null>(null)

const modeText = computed(() => (access.value?.aiMode === 'byok' ? 'BYOK 自有密钥' : '平台托管'))
const modeDesc = computed(() =>
  access.value?.aiMode === 'byok'
    ? '本租户自行配置厂商密钥，用量与费用独立核算；接入模式开户后不可变更。'
    : '使用平台统一配置的厂商密钥，租户侧只读；如需自有密钥请联系平台开通 BYOK。',
)
const byokCatalog = computed(() => catalog.value.filter((c) => c.byokSupported))
const currentCatalog = computed(() => catalog.value.find((item) => item.providerKey === form.providerKey) || null)

function newKey(capabilities: string[]): KeyForm {
  return {
    id: '',
    name: '',
    apiKey: '',
    masked: '',
    hasKey: false,
    capabilities: [...capabilities],
    weight: 100,
    enabled: true,
  }
}

function addKey() {
  form.keys.push(newKey(currentCatalog.value?.capabilities || []))
}

function removeKey(index: number) {
  form.keys.splice(index, 1)
}

// 切换厂商时按新厂商的能力重建密钥条目，避免沿用旧厂商能力。
function onProviderChange() {
  const cat = currentCatalog.value
  Object.assign(form, {
    baseUrl: cat?.defaultBaseUrl || '',
    keys: [newKey(cat?.capabilities || [])],
  })
}

async function load() {
  loading.value = true
  try {
    const [info, cats] = await Promise.all([aiApi.access(), aiApi.catalog()])
    access.value = info
    catalog.value = cats
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function openConfig(provider?: AIProvider) {
  const providerKey = provider?.providerKey || byokCatalog.value[0]?.providerKey || ''
  const cat = catalog.value.find((item) => item.providerKey === providerKey)
  const keys: KeyForm[] = (provider?.keys || []).map((key) => ({
    id: key.id,
    name: key.name,
    apiKey: '',
    masked: key.apiKeyMasked,
    hasKey: key.hasApiKey,
    capabilities: [...key.capabilities],
    weight: key.weight,
    enabled: key.enabled,
  }))
  if (keys.length === 0) {
    keys.push(newKey(cat?.capabilities || provider?.capabilities || []))
  }
  Object.assign(form, {
    providerKey,
    baseUrl: provider?.baseUrl || cat?.defaultBaseUrl || '',
    enabled: provider?.enabled ?? true,
    keys,
  })
  visible.value = true
}

async function submit() {
  if (!form.providerKey) {
    ElMessage.warning('请选择厂商')
    return
  }
  if (form.keys.some((key) => !key.hasKey && !key.apiKey.trim())) {
    ElMessage.warning('新增的密钥需要填写 API Key')
    return
  }
  submitting.value = true
  try {
    await aiApi.saveTenantProvider({
      providerKey: form.providerKey,
      baseUrl: form.baseUrl || undefined,
      enabled: form.enabled,
      keys: form.keys.map((key) => ({
        id: key.id || undefined,
        name: key.name.trim() || undefined,
        apiKey: key.apiKey.trim() || undefined,
        capabilities: key.capabilities,
        weight: key.weight,
        enabled: key.enabled,
      })),
    })
    ElMessage.success('API Key 已保存')
    visible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    submitting.value = false
  }
}

function keyCount(row: AIProvider) {
  if (row.keys?.length) return row.keys.length
  return row.hasApiKey ? 1 : 0
}

function openModels(provider: AIProvider) {
  const cat = catalog.value.find((c) => c.providerKey === provider.providerKey)
  modelTarget.value = {
    ...provider,
    models: provider.models?.length ? provider.models : cat?.models || [],
  }
  modelVisible.value = true
}

async function saveModels(models: AIModelSpec[]) {
  const target = modelTarget.value
  if (!target) return
  try {
    await aiApi.saveTenantProvider({
      providerKey: target.providerKey,
      baseUrl: target.baseUrl,
      enabled: target.enabled,
      models,
    })
    ElMessage.success('模型已保存')
    await load()
    // 保持弹层打开，便于继续维护其它模型。
    modelTarget.value = { ...target, models: models.map((m) => ({ ...m })) }
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  }
}

onMounted(load)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>模型接入</h2>
        <p>查看当前租户的接入模式与可用能力，配置自有厂商密钥（BYOK）。</p>
      </div>
      <el-button v-if="access?.byokEditable" v-perm="'admin:ai:provider:save'" type="primary" @click="openConfig()">
        配置密钥
      </el-button>
    </section>

    <section class="cs-card overview">
      <div class="overview-head">
        <div>
          <span class="label">接入模式</span>
          <strong>{{ modeText }}</strong>
        </div>
        <el-tag :type="access?.aiMode === 'byok' ? 'warning' : 'success'" effect="plain">{{ modeText }}</el-tag>
      </div>
      <p class="desc">{{ modeDesc }}</p>
      <div class="caps">
        <span class="label">可用能力</span>
        <el-tag v-for="cap in access?.capabilities ?? []" :key="cap" size="small" class="cap">{{ cap }}</el-tag>
        <span v-if="!access?.capabilities?.length" class="muted">暂无（可先使用 Mock 演示）</span>
      </div>
    </section>

    <section class="cs-card table-card">
      <div class="card-head">
        <strong>自有密钥</strong>
        <span class="muted">密钥使用 AES-GCM 加密存储，仅显示掩码</span>
      </div>
      <el-table v-loading="loading" :data="access?.tenantProviders ?? []">
        <el-table-column label="厂商" min-width="180">
          <template #default="{ row }">
            <div class="provider-cell">
              <strong>{{ row.name }}</strong>
              <small>{{ row.providerKey }} · {{ row.adapter }}</small>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="能力" min-width="220">
          <template #default="{ row }">
            <el-tag v-for="cap in row.capabilities" :key="cap" size="small" class="cap">{{ cap }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="API Key" width="140">
          <template #default="{ row }">
            <el-tag v-if="keyCount(row)" type="success" size="small">{{ keyCount(row) }} 个</el-tag>
            <el-tag v-else type="warning" size="small">未配置</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="190" fixed="right">
          <template #default="{ row }">
            <template v-if="access?.byokEditable">
              <el-button v-perm="'admin:ai:provider:save'" link type="primary" @click="openConfig(row)">编辑</el-button>
              <el-button v-perm="'admin:ai:provider:save'" link type="primary" @click="openModels(row)">模型管理</el-button>
            </template>
            <span v-else class="muted">只读</span>
          </template>
        </el-table-column>
      </el-table>
    </section>

    <el-dialog v-model="visible" title="API Key 配置" width="760px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="厂商" required>
          <el-select v-model="form.providerKey" filterable style="width: 100%" @change="onProviderChange">
            <el-option v-for="item in byokCatalog" :key="item.providerKey" :label="`${item.name} · ${item.providerKey}`" :value="item.providerKey" />
          </el-select>
        </el-form-item>
        <div class="key-head">
          <span>API Key 列表</span>
          <el-button size="small" :icon="Plus" @click="addKey">添加 Key</el-button>
        </div>
        <div v-if="form.keys.length === 0" class="key-empty">尚未配置 Key，保存后该厂商将保持未接入状态。</div>
        <div v-for="(key, index) in form.keys" :key="index" class="key-card">
          <div class="key-row">
            <el-input v-model="key.name" class="key-name" placeholder="密钥名称，如 主账号" />
            <el-switch v-model="key.enabled" active-text="启用" />
            <el-button link type="danger" @click="removeKey(index)">删除</el-button>
          </div>
          <div class="key-row">
            <el-input
              v-model="key.apiKey"
              type="password"
              show-password
              class="key-secret"
              :placeholder="key.hasKey ? `已保存（${key.masked}），留空保留` : '请输入 API Key'"
            />
            <el-input-number
              v-model="key.weight"
              :min="0"
              :max="1000"
              :step="10"
              controls-position="right"
              class="key-weight"
            />
          </div>
          <div class="key-caps">
            <span class="key-label">适用能力</span>
            <el-checkbox-group v-model="key.capabilities" class="cap-group">
              <el-checkbox v-for="cap in currentCatalog?.capabilities || []" :key="cap" :value="cap">
                {{ cap }}
              </el-checkbox>
            </el-checkbox-group>
          </div>
          <small class="hint">全选表示可用于厂商全部能力；权重越大越优先被调用。敏感信息仅加密保存，不会回显明文。</small>
        </div>
        <el-form-item label="厂商状态">
          <el-switch v-model="form.enabled" active-text="启用" inactive-text="停用" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="visible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submit">保存</el-button>
      </template>
    </el-dialog>

    <ModelManageDialog
      v-model="modelVisible"
      :title="`模型管理 · ${modelTarget?.name || ''}`"
      :capabilities="modelTarget?.capabilities || []"
      :models="modelTarget?.models || []"
      hide-platform-price
      @save="saveModels"
    />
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
  font-size: 12.5px;
  color: var(--cs-muted);
}

.overview {
  padding: 16px 18px;
  margin-bottom: 16px;
}

.overview-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.overview-head .label,
.caps .label {
  margin-right: 10px;
  font-size: 12px;
  color: var(--cs-muted);
}

.overview-head strong {
  font-size: 16px;
}

.desc {
  margin: 8px 0 12px;
  font-size: 12.5px;
  color: #5b6b82;
}

.caps {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}

.cap {
  margin-right: 4px;
}

.table-card {
  padding: 8px 14px 14px;
}

.card-head {
  display: flex;
  align-items: baseline;
  gap: 10px;
  padding: 8px 2px 10px;
}

.provider-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.provider-cell small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.muted {
  color: var(--cs-muted);
  font-size: 12px;
}

.key-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 4px 0 10px;
  font-size: 13.5px;
  font-weight: 600;
}

.key-empty {
  padding: 18px;
  margin-bottom: 10px;
  border: 1px dashed var(--cs-line);
  border-radius: 10px;
  text-align: center;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.key-card {
  padding: 12px 14px;
  margin-bottom: 10px;
  border: 1px solid var(--cs-line);
  border-radius: 10px;
  background: #fafbfc;
}

.key-row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 10px;
}

.key-row:last-child {
  margin-bottom: 0;
}

.key-name,
.key-secret {
  flex: 1;
}

.key-weight {
  flex: none;
  width: 130px;
}

.key-caps {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 14px;
}

.key-label {
  font-size: 12.5px;
  color: var(--cs-muted);
}

.cap-group {
  display: flex;
  flex-wrap: wrap;
  gap: 2px 20px;
}

.cap-group :deep(.el-checkbox) {
  margin-right: 0;
}

.hint {
  display: block;
  margin-top: 4px;
  font-size: 11px;
  color: #98a3b2;
  line-height: 1.5;
}
</style>
