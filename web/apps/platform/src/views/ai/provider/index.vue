<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox, type UploadRequestOptions } from 'element-plus'
import { aiApi, decorationApi, type AICatalogItem, type AIModelSpec, type AIProvider } from '@cs/api-sdk'
import { Plus } from '@element-plus/icons-vue'
import { ModelManageDialog } from '@cs/ui'
import { useIsMobile } from '@/composables/useResponsive'
import TableActions from '@/components/TableActions.vue'

const isMobile = useIsMobile()

const CAP_OPTIONS = [
  { value: 'chat', label: '文本对话' },
  { value: 'image', label: '图片生成' },
  { value: 'video', label: '视频生成' },
  { value: 'tts', label: '语音合成' },
  { value: 'asr', label: '语音识别' },
  { value: 'music', label: '音乐生成' },
  { value: 'digital_human', label: '数字人' },
  { value: 'realtime_digital_human', label: '实时数字人' },
  { value: 'voice_clone', label: '声音复刻' },
  { value: 'audio', label: '音频生成' },
  { value: 'embedding', label: '向量' },
  { value: 'rerank', label: '重排' },
  { value: 'moderation', label: '内容审核' },
]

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
const catalog = ref<AICatalogItem[]>([])
const providers = ref<AIProvider[]>([])
const visible = ref(false)
const current = ref<AICatalogItem | null>(null)
const form = reactive({ providerKey: '', baseUrl: '', keys: [] as KeyForm[] })

const catalogEditorVisible = ref(false)
const editorSubmitting = ref(false)
const logoUploading = ref(false)
const modelVisible = ref(false)
const modelTarget = ref<AICatalogItem | null>(null)
const editor = reactive({
  mode: 'create' as 'create' | 'edit',
  providerKey: '',
  name: '',
  defaultBaseUrl: '',
  logo: '',
  notes: '',
  capabilities: [] as string[],
  models: [] as AIModelSpec[],
  enabled: true,
})

const providerMap = computed(() => {
  const map = new Map<string, AIProvider>()
  providers.value.forEach((p) => map.set(p.providerKey, p))
  return map
})

const rows = computed(() =>
  catalog.value.map((item) => ({ catalog: item, instance: providerMap.value.get(item.providerKey) })),
)

// 列表筛选：厂商名称/标识关键词、能力、接入状态。
const filters = reactive({ keyword: '', capability: '', status: '' })
const filteredRows = computed(() =>
  rows.value.filter(({ catalog: item, instance }) => {
    const keyword = filters.keyword.trim().toLowerCase()
    if (keyword && !`${item.name} ${item.providerKey}`.toLowerCase().includes(keyword)) return false
    if (filters.capability && !item.capabilities.includes(filters.capability)) return false
    if (filters.status === 'configured' && !instance) return false
    if (filters.status === 'unconfigured' && instance) return false
    if (filters.status === 'enabled' && !instance?.enabled) return false
    if (filters.status === 'disabled' && (!instance || instance.enabled)) return false
    return true
  }),
)
const hasFilter = computed(
  () => Boolean(filters.keyword.trim() || filters.capability || filters.status),
)

function resetFilters() {
  filters.keyword = ''
  filters.capability = ''
  filters.status = ''
}

async function load() {
  loading.value = true
  try {
    const [cats, list] = await Promise.all([aiApi.platformCatalog(), aiApi.platformProviders()])
    catalog.value = cats
    providers.value = list
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function openConfig(item: AICatalogItem, instance?: AIProvider) {
  current.value = item
  const keys: KeyForm[] = (instance?.keys || []).map((k) => ({
    id: k.id,
    name: k.name,
    apiKey: '',
    masked: k.apiKeyMasked,
    hasKey: k.hasApiKey,
    capabilities: [...k.capabilities],
    weight: k.weight,
    enabled: k.enabled,
  }))
  if (keys.length === 0) {
    keys.push(newKey(item.capabilities))
  }
  Object.assign(form, {
    providerKey: item.providerKey,
    // Base URL 不在弹窗中编辑，提交时带上已保存值，避免保存密钥时被重置为默认地址。
    baseUrl: instance?.baseUrl || item.defaultBaseUrl,
    keys,
  })
  visible.value = true
}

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
  const caps = current.value?.capabilities || []
  form.keys.push(newKey(caps))
}

function removeKey(index: number) {
  form.keys.splice(index, 1)
}

async function submit() {
  if (!current.value) return
  if (form.keys.some((k) => !k.hasKey && !k.apiKey.trim())) {
    ElMessage.warning('新增的密钥需要填写 API Key')
    return
  }
  submitting.value = true
  try {
    await aiApi.savePlatformProvider({
      providerKey: form.providerKey,
      baseUrl: form.baseUrl || undefined,
      keys: form.keys.map((k) => ({
        id: k.id || undefined,
        name: k.name.trim() || undefined,
        apiKey: k.apiKey.trim() || undefined,
        capabilities: k.capabilities,
        weight: k.weight,
        enabled: k.enabled,
      })),
    })
    ElMessage.success('API Key 配置已保存，租户托管模式下将按能力与权重调用')
    visible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    submitting.value = false
  }
}

function openModels(item: AICatalogItem) {
  modelTarget.value = item
  modelVisible.value = true
}

async function saveModels(models: AIModelSpec[]) {
  const target = modelTarget.value
  if (!target) return
  try {
    await aiApi.updatePlatformCatalog(target.providerKey, {
      providerKey: target.providerKey,
      name: target.name,
      defaultBaseUrl: target.defaultBaseUrl,
      logo: target.logo || undefined,
      capabilities: target.capabilities,
      notes: target.notes || '',
      models,
    })
    ElMessage.success('模型已保存')
    await load()
    // 同步最新的厂商目录，弹层可继续编辑其它模型。
    const fresh = catalog.value.find((item) => item.providerKey === target.providerKey)
    if (fresh) modelTarget.value = fresh
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  }
}

function capLabel(value: string) {
  return CAP_OPTIONS.find((c) => c.value === value)?.label || value
}

function keyCount(row: { instance?: AIProvider }) {
  const instance = row.instance
  if (!instance) return 0
  if (instance.keys?.length) return instance.keys.length
  return instance.hasApiKey ? 1 : 0
}

function openCreate() {
  Object.assign(editor, {
    mode: 'create',
    providerKey: '',
    name: '',
    defaultBaseUrl: 'https://',
    logo: '',
    notes: '',
    capabilities: ['chat'],
    models: [],
    enabled: true,
  })
  catalogEditorVisible.value = true
}

function openEdit(item: AICatalogItem) {
  Object.assign(editor, {
    mode: 'edit',
    providerKey: item.providerKey,
    name: item.name,
    defaultBaseUrl: item.defaultBaseUrl,
    logo: item.logo || '',
    notes: item.notes || '',
    capabilities: [...item.capabilities],
    models: item.models.map((m) => ({ ...m })),
    enabled: item.enabled,
  })
  catalogEditorVisible.value = true
}

// LOGO 上传到平台存储，成功后把地址写回表单。
async function uploadLogo(options: UploadRequestOptions) {
  logoUploading.value = true
  try {
    const res = await decorationApi.uploadTemplateAsset(options.file, 'image')
    editor.logo = res.url
    ElMessage.success('LOGO 已上传')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : 'LOGO 上传失败')
  } finally {
    logoUploading.value = false
  }
}

async function submitCatalog() {
  if (!editor.name.trim()) {
    ElMessage.warning('请填写厂商名称')
    return
  }
  if (editor.mode === 'create' && !/^[a-z][a-z0-9_-]{1,31}$/.test(editor.providerKey.trim())) {
    ElMessage.warning('厂商标识需以字母开头，仅含小写字母、数字、下划线或短横线，长度 2-32 位')
    return
  }
  if (!/^https?:\/\//.test(editor.defaultBaseUrl.trim())) {
    ElMessage.warning('Base URL 需以 http:// 或 https:// 开头')
    return
  }
  if (editor.capabilities.length === 0) {
    ElMessage.warning('请至少选择一种能力')
    return
  }
  const models: AIModelSpec[] = []
  for (const m of editor.models) {
    if (!m.key.trim() || !m.name.trim()) continue
    models.push({ ...m })
  }
  editorSubmitting.value = true
  try {
    const payload = {
      providerKey: editor.providerKey.trim(),
      name: editor.name.trim(),
      defaultBaseUrl: editor.defaultBaseUrl.trim(),
      logo: editor.logo.trim(),
      capabilities: editor.capabilities,
      notes: editor.notes.trim(),
      models,
      enabled: editor.enabled,
    }
    if (editor.mode === 'create') {
      await aiApi.createPlatformCatalog(payload)
      ElMessage.success('厂商已新增，可为它配置密钥')
    } else {
      await aiApi.updatePlatformCatalog(editor.providerKey, payload)
      ElMessage.success('厂商已更新')
    }
    catalogEditorVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    editorSubmitting.value = false
  }
}

async function removeCatalog(item: AICatalogItem) {
  try {
    await ElMessageBox.confirm(
      `删除「${item.name}」会同时移除已保存的密钥配置，确定继续？`,
      '删除厂商',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  try {
    await aiApi.deletePlatformCatalog(item.providerKey)
    ElMessage.success('已删除')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '删除失败')
  }
}

onMounted(load)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>AI 厂商</h2>
        <p>平台级厂商密钥用于「平台托管」租户；租户可在 BYOK 模式下覆盖为自己的密钥。内置目录随版本发布，也可在此新增 OpenAI 兼容厂商。</p>
      </div>
      <div class="head-actions">
        <el-tag type="info" effect="plain">已配置 {{ providers.length }} / {{ catalog.length }}</el-tag>
        <el-button v-perm="'platform:ai:catalog:save'" type="primary" @click="openCreate">新增厂商</el-button>
      </div>
    </section>

    <section class="cs-card table-card">
      <div class="filters">
        <el-input
          v-model="filters.keyword"
          class="filter-keyword"
          clearable
          placeholder="搜索厂商名称 / 标识"
        />
        <el-select v-model="filters.capability" class="filter-select" clearable placeholder="全部能力">
          <el-option v-for="cap in CAP_OPTIONS" :key="cap.value" :label="cap.label" :value="cap.value" />
        </el-select>
        <el-select v-model="filters.status" class="filter-select" clearable placeholder="全部状态">
          <el-option label="已配置密钥" value="configured" />
          <el-option label="未配置密钥" value="unconfigured" />
          <el-option label="已启用" value="enabled" />
          <el-option label="已停用" value="disabled" />
        </el-select>
        <el-button :disabled="!hasFilter" @click="resetFilters">重置</el-button>
        <span v-if="hasFilter" class="filter-count">筛选出 {{ filteredRows.length }} / {{ rows.length }} 个厂商</span>
      </div>
      <el-table v-loading="loading" :data="filteredRows" row-key="catalog.providerKey">
        <el-table-column label="厂商" min-width="220">
          <template #default="{ row }">
            <div class="provider-cell">
              <el-avatar :size="32" :src="row.catalog.logo" class="provider-logo">
                {{ row.catalog.name.slice(0, 1) }}
              </el-avatar>
              <div class="provider-info">
                <div class="provider-name">
                  <strong>{{ row.catalog.name }}</strong>
                  <el-tag v-if="row.catalog.catalogVersion === 'custom'" type="warning" size="small" effect="plain">自定义</el-tag>
                  <el-tag v-else-if="row.catalog.overridden" type="info" size="small" effect="plain">已修改</el-tag>
                </div>
                <small>{{ row.catalog.providerKey }} · {{ row.catalog.adapter }}</small>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="能力" min-width="260">
          <template #default="{ row }">
            <el-tag v-for="cap in row.catalog.capabilities" :key="cap" size="small" class="cap-tag">{{ capLabel(cap) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="模型数" width="90">
          <template #default="{ row }">{{ row.catalog.models.length }}</template>
        </el-table-column>
        <el-table-column label="API Key" width="140">
          <template #default="{ row }">
            <el-tag v-if="keyCount(row)" type="success" size="small">{{ keyCount(row) }} 个</el-tag>
            <el-tag v-else type="warning" size="small">未配置</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag v-if="row.instance" :type="row.instance.enabled ? 'success' : 'info'" size="small">
              {{ row.instance.enabled ? '启用' : '停用' }}
            </el-tag>
            <span v-else class="muted">未接入</span>
          </template>
        </el-table-column>
        <el-table-column label="Base URL" min-width="240" show-overflow-tooltip>
          <template #default="{ row }">{{ row.instance?.baseUrl || row.catalog.defaultBaseUrl }}</template>
        </el-table-column>
        <el-table-column label="操作" :width="isMobile ? 84 : 260" :align="isMobile ? 'center' : 'right'" fixed="right">
          <template #default="{ row }">
            <TableActions
              :actions="[
                {
                  key: 'config',
                  label: '配置',
                  perm: 'platform:ai:provider:save',
                  onClick: () => openConfig(row.catalog, row.instance),
                },
                {
                  key: 'models',
                  label: '模型管理',
                  perm: 'platform:ai:catalog:save',
                  onClick: () => openModels(row.catalog),
                },
                { key: 'edit', label: '编辑', perm: 'platform:ai:catalog:save', onClick: () => openEdit(row.catalog) },
                {
                  key: 'remove',
                  label: '删除',
                  type: 'danger',
                  perm: 'platform:ai:catalog:save',
                  hidden: row.catalog.catalogVersion !== 'custom',
                  onClick: () => removeCatalog(row.catalog),
                },
              ]"
            />
          </template>
        </el-table-column>
      </el-table>
    </section>

    <el-dialog v-model="visible" title="API Key 配置" width="760px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="厂商">
          <el-input :model-value="current?.name" disabled />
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
              <el-checkbox v-for="cap in current?.capabilities || []" :key="cap" :value="cap">
                {{ capLabel(cap) }}
              </el-checkbox>
            </el-checkbox-group>
          </div>
          <small class="hint">全选表示可用于厂商全部能力；权重越大越优先被调用。敏感信息仅加密保存，不会回显明文。</small>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="visible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submit">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="catalogEditorVisible"
      :title="editor.mode === 'create' ? '新增厂商' : '编辑厂商'"
      width="680px"
      destroy-on-close
    >
      <el-alert
        v-if="editor.mode === 'create'"
        class="editor-tip"
        type="info"
        :closable="false"
        show-icon
        title="仅支持 OpenAI 兼容厂商"
        description="新增时适配器固定为 openai-compat；内置厂商可调整名称、Base URL 与能力（适配器与厂商标识不可变更），模型请在列表的「模型管理」中维护。"
      />
      <el-form label-position="top">
        <el-form-item label="厂商 LOGO">
          <div class="logo-field">
            <el-upload
              class="logo-uploader"
              :show-file-list="false"
              accept="image/jpeg,image/png,image/webp,image/svg+xml"
              :http-request="uploadLogo"
              :disabled="logoUploading"
            >
              <div v-loading="logoUploading" class="logo-box">
                <el-image v-if="editor.logo" :src="editor.logo" fit="cover" class="logo-box__img" />
                <el-icon v-else><Plus /></el-icon>
              </div>
            </el-upload>
            <div class="logo-meta">
              <small class="hint">建议 1:1 正方形图片，支持 PNG / JPG / WebP / SVG，2MB 以内。</small>
              <el-button v-if="editor.logo" link type="danger" @click="editor.logo = ''">移除 LOGO</el-button>
            </div>
          </div>
        </el-form-item>
        <div class="form-grid">
          <el-form-item label="厂商标识">
            <el-input v-model="editor.providerKey" :disabled="editor.mode === 'edit'" placeholder="如 my-provider" />
          </el-form-item>
          <el-form-item label="厂商名称">
            <el-input v-model="editor.name" placeholder="如 某某云" />
          </el-form-item>
        </div>
        <el-form-item label="Base URL">
          <el-input v-model="editor.defaultBaseUrl" placeholder="https://api.example.com/v1" />
        </el-form-item>
        <el-form-item label="能力">
          <el-checkbox-group v-model="editor.capabilities" class="cap-group">
            <el-checkbox v-for="cap in CAP_OPTIONS" :key="cap.value" :value="cap.value">
              {{ cap.label }}
            </el-checkbox>
          </el-checkbox-group>
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="editor.notes" type="textarea" :rows="2" placeholder="接入说明（可选）" />
        </el-form-item>
        <el-form-item label="状态">
          <el-switch v-model="editor.enabled" active-text="启用" inactive-text="停用" />
          <small class="hint">停用后该厂商不再参与平台托管的模型调用，已保存的配置保留。</small>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="catalogEditorVisible = false">取消</el-button>
        <el-button type="primary" :loading="editorSubmitting" @click="submitCatalog">保存</el-button>
      </template>
    </el-dialog>

    <ModelManageDialog
      v-model="modelVisible"
      :title="`模型管理 · ${modelTarget?.name || ''}`"
      :capabilities="modelTarget?.capabilities || []"
      :models="modelTarget?.models || []"
      hide-retail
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
  max-width: 880px;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.table-card {
  padding: 8px 14px 14px;
}

.filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  padding: 8px 0 12px;
}

.filter-keyword {
  width: 240px;
}

.filter-select {
  width: 150px;
}

.filter-count {
  margin-left: auto;
  font-size: 12px;
  color: var(--cs-muted);
}

@media (max-width: 720px) {
  .filter-keyword,
  .filter-select {
    width: 100%;
  }

  .filter-count {
    margin-left: 0;
  }
}

.provider-cell {
  display: flex;
  align-items: center;
  gap: 10px;
}

.provider-info {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.provider-logo {
  flex: none;
  background: #eef2f7;
  color: #7c8798;
  font-size: 13px;
}

.provider-name {
  display: flex;
  align-items: center;
  gap: 6px;
}

.head-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.form-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0 16px;
}

.editor-tip {
  margin-bottom: 14px;
}

@media (max-width: 720px) {
  .page-head {
    flex-wrap: wrap;
  }

  .form-grid {
    grid-template-columns: 1fr;
  }
}

.cap-group {
  display: flex;
  flex-wrap: wrap;
  gap: 2px 20px;
}

.cap-group :deep(.el-checkbox) {
  margin-right: 0;
}

.model-list {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.model-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.model-field {
  display: flex;
  align-items: center;
  flex: 1;
  min-width: 0;
}

.model-field.field-cap,
.model-field.field-unit {
  flex: none;
  width: 110px;
}

.model-field.field-default,
.model-head .col-default {
  flex: none;
  width: 64px;
}

.model-field.field-op {
  flex: none;
  width: 40px;
  justify-content: flex-end;
}

.field-label {
  display: none;
}

.model-head {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  line-height: 20px;
  color: var(--cs-muted);
}

.model-head .col-name {
  flex: 1;
}

.model-head .col-cap,
.model-head .col-unit {
  width: 110px;
  flex: none;
}

.model-head .col-op {
  width: 40px;
  flex: none;
}

.model-row .el-input {
  flex: 1;
}

.cap-select {
  width: 100%;
}

.unit-input {
  width: 100%;
}

.provider-cell small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.cap-tag {
  margin: 2px 4px 2px 0;
}

.muted {
  color: var(--cs-muted);
  font-size: 12px;
}

.hint {
  display: block;
  margin-top: 4px;
  font-size: 11px;
  color: #98a3b2;
  line-height: 1.5;
}

.logo-field {
  display: flex;
  align-items: flex-start;
  gap: 14px;
}

.logo-box {
  width: 64px;
  height: 64px;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 1px dashed var(--cs-line);
  border-radius: 10px;
  color: var(--cs-muted);
  background: #fafbfc;
  overflow: hidden;
  cursor: pointer;
}

.logo-box__img {
  width: 100%;
  height: 100%;
}

.logo-meta {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  justify-content: center;
  gap: 2px;
  padding-top: 6px;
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

.key-name {
  flex: 1;
}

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

/* 小屏：模型列表改为「标题 + 控件」一行一个 */
@media (max-width: 720px) {
  .model-head {
    display: none;
  }

  .model-row {
    display: grid;
    grid-template-columns: 1fr;
    gap: 8px;
    padding: 10px;
    border: 1px solid var(--cs-line);
    border-radius: 8px;
  }

  .model-field,
  .model-field.field-cap,
  .model-field.field-unit {
    width: auto;
    flex: none;
    gap: 10px;
  }

  .field-label {
    display: block;
    flex: none;
    width: 64px;
    font-size: 12.5px;
    color: var(--cs-muted);
  }

  .model-field .el-input,
  .model-field .el-select {
    flex: 1;
    min-width: 0;
  }

  .model-field .cap-select,
  .model-field .unit-input {
    width: auto;
  }

  .model-field.field-op {
    width: auto;
    justify-content: flex-end;
  }
}
</style>
