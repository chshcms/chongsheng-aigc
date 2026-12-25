<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { tenantApi, type CreateTenantPayload, type TenantSummary } from '@cs/api-sdk'
import { siteApi, type SiteDomain, type SiteView } from '@cs/api-sdk'
import { appApi, type AppView, type TenantAppView } from '@cs/api-sdk'
import { aiApi, type AIUsageLog } from '@cs/api-sdk'
import { useIsMobile } from '@/composables/useResponsive'
import TableActions from '@/components/TableActions.vue'

const isMobile = useIsMobile()
const loading = ref(false)
const creating = ref(false)
const rows = ref<TenantSummary[]>([])
const total = ref(0)
const filters = reactive({ keyword: '', status: '', page: 1, pageSize: 10 })

const createVisible = ref(false)
const detailVisible = ref(false)
const detail = ref<TenantSummary | null>(null)
const detailSite = ref<SiteView | null>(null)

const domainVisible = ref(false)
const domainTenant = ref<TenantSummary | null>(null)
const domainLoading = ref(false)
const domainRows = ref<SiteDomain[]>([])
const domainForm = reactive({ domain: '', primary: false })

// 应用授权弹窗。
const appAuthVisible = ref(false)
const appAuthTenant = ref<TenantSummary | null>(null)
const appAuthLoading = ref(false)
const appAuthSaving = ref(false)
const appAuthRows = ref<TenantAppView[]>([])
const appAuthChecked = reactive<Record<string, boolean>>({})

// 站点 AI 请求日志。
const aiLogVisible = ref(false)
const aiLogTenant = ref<TenantSummary | null>(null)
const aiLogLoading = ref(false)
const aiLogRows = ref<AIUsageLog[]>([])
const aiLogTotal = ref(0)
const aiLogQuery = reactive({ page: 1, pageSize: 20, capability: '', provider: '', keyword: '' })
// 单条 AI 日志详情：展示完整请求参数与返回结果。
const aiLogDetailVisible = ref(false)
const aiLogDetail = ref<AIUsageLog | null>(null)

// 租户区分方式为「域名」时，列表增加站点域名列。
const resolveMode = ref<'code' | 'domain'>('code')

const form = reactive<CreateTenantPayload>({
  code: '',
  name: '',
  isolationMode: 'shared',
  aiMode: 'platform',
  contactName: '',
  contactPhone: '',
  adminPhone: '',
  adminPassword: 'Admin@123456',
})

// 开通时的有效期与应用范围。
const expireDate = ref<Date | null>(defaultExpire())
const selectedAppIds = ref<string[]>([])
const appCatalog = ref<AppView[]>([])

// 续期弹窗。
const renewVisible = ref(false)
const renewing = ref(false)
const renewTarget = ref<TenantSummary | null>(null)
const renewDate = ref<Date | null>(null)

function defaultExpire() {
  return new Date(Date.now() + 30 * 24 * 60 * 60 * 1000)
}

const expireMeta: Record<string, { text: string; type: 'success' | 'warning' | 'danger' }> = {
  normal: { text: '正常', type: 'success' },
  expiring: { text: '即将到期', type: 'warning' },
  grace: { text: '宽限期', type: 'warning' },
  expired: { text: '已过期', type: 'danger' },
}

const statusMeta: Record<string, { text: string; type: 'success' | 'warning' | 'danger' | 'info' }> = {
  active: { text: '正常', type: 'success' },
  provisioning: { text: '开通中', type: 'warning' },
  suspended: { text: '已停用', type: 'danger' },
  failed: { text: '开通失败', type: 'danger' },
  archived: { text: '已归档', type: 'info' },
}

const isolationLabel: Record<string, string> = {
  shared: '共享库',
  schema: '独立 Schema',
  database: '独立数据库',
}

async function load() {
  loading.value = true
  try {
    const res = await tenantApi.list(filters)
    rows.value = res.list
    total.value = res.total
  } finally {
    loading.value = false
  }
}

function resetForm() {
  Object.assign(form, {
    code: '',
    name: '',
    isolationMode: 'shared',
    aiMode: 'platform',
    contactName: '',
    contactPhone: '',
    adminPhone: '',
    adminPassword: 'Admin@123456',
  })
  expireDate.value = defaultExpire()
  selectedAppIds.value = []
}

async function loadApps() {
  try {
    appCatalog.value = await appApi.list()
  } catch {
    appCatalog.value = []
  }
}

function openCreate() {
  resetForm()
  createVisible.value = true
}

async function submitCreate() {
  if (!form.code || !form.name) {
    ElMessage.warning('请填写租户编码与名称')
    return
  }
  if (!(form.adminPhone || '').trim()) {
    ElMessage.warning('请填写管理员账号')
    return
  }
  const adminPassword = form.adminPassword || ''
  if (adminPassword.length < 6) {
    ElMessage.warning('初始密码至少 6 位')
    return
  }
  creating.value = true
  try {
    await tenantApi.create({
      ...form,
      expireAt: expireDate.value ? expireDate.value.toISOString() : undefined,
      appIds: selectedAppIds.value,
    })
    ElMessage.success('开户成功，管理员账号已初始化')
    createVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '开户失败')
  } finally {
    creating.value = false
  }
}

async function toggleStatus(row: TenantSummary) {
  const suspend = row.status === 'active'
  try {
    await ElMessageBox.confirm(
      suspend ? `停用后该租户将无法登录，确定停用「${row.name}」？` : `确定恢复「${row.name}」？`,
      suspend ? '停用租户' : '恢复租户',
      { type: 'warning', confirmButtonText: '确定', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  if (suspend) {
    await tenantApi.suspend(row.id)
  } else {
    await tenantApi.resume(row.id)
  }
  ElMessage.success(suspend ? '已停用' : '已恢复')
  await load()
}

async function openAppAuth(row: TenantSummary) {
  appAuthTenant.value = row
  appAuthVisible.value = true
  appAuthLoading.value = true
  try {
    const list = await appApi.tenantApps(row.id)
    appAuthRows.value = list
    Object.keys(appAuthChecked).forEach((key) => delete appAuthChecked[key])
    list.forEach((item) => {
      appAuthChecked[item.id] = item.granted
    })
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载应用授权失败')
  } finally {
    appAuthLoading.value = false
  }
}

function toggleAppAuth(item: TenantAppView) {
  if (!item.licensed || item.entitleSource === 'purchase') return
  appAuthChecked[item.id] = !appAuthChecked[item.id]
}

async function submitAppAuth() {
  if (!appAuthTenant.value) return
  const appIds = appAuthRows.value
    .filter((item) => item.entitleSource === 'purchase' || appAuthChecked[item.id])
    .map((item) => item.id)
  appAuthSaving.value = true
  try {
    await appApi.setTenantApps(appAuthTenant.value.id, appIds)
    ElMessage.success('应用授权已更新')
    appAuthVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    appAuthSaving.value = false
  }
}

async function removeTenant(row: TenantSummary) {
  try {
    await ElMessageBox.confirm(
      `删除后该站点及其域名绑定将被移除，且不可恢复。确定删除「${row.name}」？`,
      '删除站点',
      { type: 'error', confirmButtonText: '删除', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  try {
    await tenantApi.remove(row.id)
    ElMessage.success('已删除')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '删除失败')
  }
}

function openDetail(row: TenantSummary) {
  detail.value = row
  detailSite.value = null
  detailVisible.value = true
  siteApi
    .platformGet(row.id)
    .then((res) => (detailSite.value = res))
    .catch(() => undefined)
}

async function openAiLogs(row: TenantSummary) {
  aiLogTenant.value = row
  aiLogQuery.page = 1
  aiLogQuery.capability = ''
  aiLogQuery.provider = ''
  aiLogQuery.keyword = ''
  aiLogVisible.value = true
  await loadAiLogs()
}

async function loadAiLogs() {
  if (!aiLogTenant.value) return
  aiLogLoading.value = true
  try {
    const res = await aiApi.platformUsageLogs({
      tenantId: aiLogTenant.value.id,
      page: aiLogQuery.page,
      pageSize: aiLogQuery.pageSize,
      capability: aiLogQuery.capability || undefined,
      provider: aiLogQuery.provider || undefined,
      keyword: aiLogQuery.keyword || undefined,
    })
    aiLogRows.value = res.list
    aiLogTotal.value = res.total
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载 AI 请求日志失败')
  } finally {
    aiLogLoading.value = false
  }
}

function searchAiLogs() {
  aiLogQuery.page = 1
  void loadAiLogs()
}

function openAiLogDetail(row: AIUsageLog) {
  aiLogDetail.value = row
  aiLogDetailVisible.value = true
}

async function openDomains(row: TenantSummary) {
  domainTenant.value = row
  domainForm.domain = ''
  domainForm.primary = false
  domainVisible.value = true
  await loadDomains()
}

async function loadDomains() {
  if (!domainTenant.value) return
  domainLoading.value = true
  try {
    domainRows.value = await siteApi.platformDomains(domainTenant.value.id)
  } finally {
    domainLoading.value = false
  }
}

async function submitDomain() {
  if (!domainTenant.value || !domainForm.domain.trim()) {
    ElMessage.warning('请填写域名')
    return
  }
  try {
    await siteApi.platformAddDomain(domainTenant.value.id, { ...domainForm, type: 'custom' })
    ElMessage.success('域名已绑定')
    domainForm.domain = ''
    domainForm.primary = false
    await loadDomains()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '绑定失败')
  }
}

async function removeDomain(row: SiteDomain) {
  try {
    await ElMessageBox.confirm(`确定解绑「${row.domain}」？`, '解绑域名', {
      type: 'warning',
      confirmButtonText: '解绑',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await siteApi.platformDeleteDomain(row.id)
    ElMessage.success('已解绑')
    await loadDomains()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '解绑失败')
  }
}

async function impersonate(row: TenantSummary) {
  try {
    await ElMessageBox.confirm(`以站点管理员身份进入「${row.name}」运营后台？`, '代管登录', {
      type: 'warning',
      confirmButtonText: '进入后台',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  const result = await tenantApi.impersonate(row.id)
  window.open(
    `${tenantAdminBase()}/login?token=${encodeURIComponent(result.accessToken)}&tenant=${encodeURIComponent(row.code)}`,
    '_blank',
    'noopener',
  )
  ElMessage.success('已生成代管令牌（30 分钟有效）')
}

// 租户后台地址：生产环境与平台同域部署在 /tenant，开发环境为 5173 端口。
function tenantAdminBase(): string {
  const configured = (import.meta.env.VITE_TENANT_ORIGIN as string | undefined)?.trim()
  if (configured) return configured.replace(/\/$/, '')
  if (import.meta.env.DEV) return `http://${window.location.hostname || 'localhost'}:5173`
  return `${window.location.origin}/tenant`
}

function openRenew(row: TenantSummary) {
  renewTarget.value = row
  renewDate.value = row.expireAt ? new Date(row.expireAt) : defaultExpire()
  renewVisible.value = true
}

async function submitRenew() {
  if (!renewTarget.value || !renewDate.value) {
    ElMessage.warning('请选择新的到期时间')
    return
  }
  renewing.value = true
  try {
    await tenantApi.renew(renewTarget.value.id, renewDate.value.toISOString())
    ElMessage.success('续期成功')
    renewVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '续期失败')
  } finally {
    renewing.value = false
  }
}

function formatTime(value?: string | null) {
  if (!value) return '—'
  return new Date(value).toLocaleString('zh-CN', { hour12: false })
}

function formatMoney(value: number, currency: string) {
  return `${(value || 0).toFixed(4)} ${currency || 'CNY'}`
}

function formatJsonPayload(raw?: string) {
  if (!raw) return '—'
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

const aiCapabilityOptions = [
  { value: '', label: '全部能力' },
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

async function loadResolveMode() {
  try {
    const settings = await tenantApi.getSettings()
    resolveMode.value = settings.resolveMode
  } catch {
    // 设置读取失败时按编码模式展示，不影响租户列表。
  }
}

onMounted(() => {
  void load()
  void loadApps()
  void loadResolveMode()
})
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>站点管理</h2>
        <p>每个站点是一套独立品牌与域名的 SaaS 门户，拥有自己的运营后台与 C 端用户。</p>
      </div>
      <el-button v-perm="'tenant:tenant:create'" type="primary" @click="openCreate">
        <el-icon><Plus /></el-icon>
        开通站点
      </el-button>
    </section>

    <section class="cs-card toolbar">
      <el-input
        v-model="filters.keyword"
        class="toolbar__input"
        placeholder="搜索站点名称或编码"
        clearable
        @keyup.enter="load"
        @clear="load"
      />
      <el-select v-model="filters.status" class="toolbar__select" placeholder="全部状态" clearable @change="load">
        <el-option label="正常" value="active" />
        <el-option label="已停用" value="suspended" />
        <el-option label="开通失败" value="failed" />
      </el-select>
      <el-button @click="load">查询</el-button>
      <span class="toolbar__count">共 {{ total }} 个站点</span>
    </section>

    <section class="cs-card table-card">
      <el-table v-loading="loading" :data="rows" row-key="id">
        <el-table-column label="站点" min-width="200">
          <template #default="{ row }">
            <div class="tenant-cell">
              <span class="tenant-cell__logo">{{ row.name.slice(0, 1) }}</span>
              <div>
                <strong>{{ row.name }}</strong>
                <small>{{ row.code }}</small>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column v-if="resolveMode === 'domain'" label="站点域名" min-width="190">
          <template #default="{ row }">
            <span class="domain-cell">{{ row.primaryDomain || '—' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="隔离模式" width="130">
          <template #default="{ row }">{{ isolationLabel[row.isolationMode] || row.isolationMode }}</template>
        </el-table-column>
        <el-table-column label="AI 接入" width="120">
          <template #default="{ row }">
            <el-tag size="small" effect="plain" :type="row.aiMode === 'byok' ? 'warning' : 'success'">
              {{ row.aiMode === 'byok' ? 'BYOK' : '平台托管' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="套餐" width="110">
          <template #default="{ row }">
            <span>{{ row.aiMode === 'platform' ? row.planName || '—' : '—' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="余额" width="120">
          <template #default="{ row }">
            <span v-if="row.aiMode === 'platform' && typeof row.balance === 'number'" class="balance-cell">
              ¥{{ row.balance.toFixed(2) }}
            </span>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="110">
          <template #default="{ row }">
            <el-tag size="small" :type="statusMeta[row.status]?.type || 'info'">
              {{ statusMeta[row.status]?.text || row.status }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="到期时间" width="210">
          <template #default="{ row }">
            <div class="expire-cell">
              <span>{{ formatTime(row.expireAt) }}</span>
              <el-tag
                v-if="row.expireState && row.expireState !== 'normal'"
                size="small"
                :type="expireMeta[row.expireState]?.type || 'info'"
              >
                {{ expireMeta[row.expireState]?.text }}
              </el-tag>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="联系人" min-width="150">
          <template #default="{ row }">
            <div class="contact-cell">
              <span>{{ row.contactName || '—' }}</span>
              <small v-if="row.contactPhone">{{ row.contactPhone }}</small>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="创建时间" width="170">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" :width="isMobile ? 84 : 420" fixed="right">
          <template #default="{ row }">
            <TableActions
              :actions="[
                { key: 'detail', label: '详情', onClick: () => openDetail(row) },
                { key: 'domain', label: '域名', perm: 'tenant:site:manage', onClick: () => openDomains(row) },
                { key: 'app', label: '应用授权', perm: 'platform:app:manage', onClick: () => openAppAuth(row) },
                { key: 'ai-log', label: 'AI 日志', perm: 'platform:ai:logs:view', onClick: () => openAiLogs(row) },
                { key: 'renew', label: '续期', perm: 'tenant:tenant:update', onClick: () => openRenew(row) },
                {
                  key: 'toggle',
                  label: row.status === 'active' ? '停用' : '恢复',
                  type: row.status === 'active' ? 'danger' : 'success',
                  perm: 'tenant:tenant:update',
                  hidden: row.status !== 'active' && row.status !== 'suspended',
                  onClick: () => toggleStatus(row),
                },
                {
                  key: 'impersonate',
                  label: '代管登录',
                  perm: 'tenant:tenant:impersonate',
                  hidden: row.status !== 'active',
                  onClick: () => impersonate(row),
                },
                {
                  key: 'remove',
                  label: '删除',
                  type: 'danger',
                  perm: 'tenant:tenant:update',
                  hidden: row.status !== 'suspended',
                  onClick: () => removeTenant(row),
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

    <el-dialog v-model="createVisible" title="开通站点" width="640px" destroy-on-close>
      <el-form label-position="top" :model="form">
        <div class="form-section">
          <h4>站点信息</h4>
          <div class="form-grid">
            <el-form-item label="站点编码" required>
              <el-input v-model="form.code" placeholder="小写字母开头，如 acme-ai" maxlength="32" />
            </el-form-item>
            <el-form-item label="站点名称" required>
              <el-input v-model="form.name" placeholder="面向用户的站点品牌名" maxlength="64" />
            </el-form-item>
          </div>
        </div>

        <div class="form-section">
          <h4>隔离与模型接入</h4>
          <div class="form-grid">
            <el-form-item label="数据隔离模式">
              <el-select v-model="form.isolationMode">
                <el-option label="共享库（默认）" value="shared" />
                <el-option label="独立 Schema" value="schema" />
                <el-option label="独立数据库" value="database" />
              </el-select>
            </el-form-item>
            <el-form-item label="AI 接入模式">
              <el-select v-model="form.aiMode">
                <el-option label="平台托管" value="platform" />
                <el-option label="BYOK 自有密钥" value="byok" />
              </el-select>
              <small class="form-hint">创建后不可修改</small>
            </el-form-item>
          </div>
        </div>

        <div class="form-section">
          <h4>有效期与应用开通</h4>
          <div class="form-grid">
            <el-form-item label="到期时间" required>
              <el-date-picker v-model="expireDate" type="date" placeholder="选择到期日期" style="width: 100%" />
              <small class="form-hint">到期后进入宽限期，超过系统设置的天数将无法登录与访问</small>
            </el-form-item>
          </div>
          <el-form-item label="开通应用">
            <el-checkbox-group v-model="selectedAppIds" class="app-checks">
              <el-checkbox v-for="item in appCatalog" :key="item.id" :value="item.id">
                {{ item.name }}
                <span class="app-price">{{ item.price > 0 ? `¥${item.price}` : '免费' }}</span>
              </el-checkbox>
            </el-checkbox-group>
            <small class="form-hint">未勾选的应用，租户可在应用市场自行购买开通</small>
          </el-form-item>
        </div>

        <div class="form-section">
          <h4>站点运营团队</h4>
          <div class="form-grid">
            <el-form-item label="管理员账号" required>
              <el-input v-model="form.adminPhone" placeholder="手机号或者邮箱账号" maxlength="32" />
            </el-form-item>
            <el-form-item label="初始密码" required>
              <el-input v-model="form.adminPassword" type="text" maxlength="64" placeholder="至少 6 位" />
            </el-form-item>
            <el-form-item label="联系人">
              <el-input v-model="form.contactName" maxlength="32" />
            </el-form-item>
            <el-form-item label="联系电话">
              <el-input v-model="form.contactPhone" maxlength="32" />
            </el-form-item>
          </div>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">取消</el-button>
        <el-button type="primary" :loading="creating" @click="submitCreate">确认开通</el-button>
      </template>
    </el-dialog>

    <el-drawer v-model="detailVisible" title="站点详情" :size="isMobile ? '100%' : '440px'">
      <el-descriptions v-if="detail" :column="1" border class="detail-desc">
        <el-descriptions-item label="站点名称">{{ detail.name }}</el-descriptions-item>
        <el-descriptions-item label="站点编码">{{ detail.code }}</el-descriptions-item>
        <el-descriptions-item label="站点标题">{{ detailSite?.title || '—' }}</el-descriptions-item>
        <el-descriptions-item label="站点简介">{{ detailSite?.description || '—' }}</el-descriptions-item>
        <el-descriptions-item label="绑定域名">
          <div v-if="detailSite?.domains?.length" class="domain-list">
            <el-tag v-for="d in detailSite.domains" :key="d.domain" size="small" effect="plain">
              {{ d.domain }}{{ d.primary ? '（主）' : '' }}
            </el-tag>
          </div>
          <span v-else>—</span>
        </el-descriptions-item>
        <el-descriptions-item label="C 端注册">
          {{ detailSite?.allowRegister ? '开放' : '关闭' }}
        </el-descriptions-item>
        <el-descriptions-item label="隔离模式">
          {{ isolationLabel[detail.isolationMode] || detail.isolationMode }}
        </el-descriptions-item>
        <el-descriptions-item label="Schema">{{ detail.schemaName || '—' }}</el-descriptions-item>
        <el-descriptions-item label="AI 接入">{{ detail.aiMode === 'byok' ? 'BYOK' : '平台托管' }}</el-descriptions-item>
        <el-descriptions-item label="套餐">
          {{ detail.aiMode === 'platform' ? detail.planName || '—' : '—' }}
        </el-descriptions-item>
        <el-descriptions-item label="余额">
          <span v-if="detail.aiMode === 'platform' && typeof detail.balance === 'number'" class="balance-cell">
            ¥{{ detail.balance.toFixed(2) }}
          </span>
          <span v-else>—</span>
        </el-descriptions-item>
        <el-descriptions-item label="状态">
          {{ statusMeta[detail.status]?.text || detail.status }}
        </el-descriptions-item>
        <el-descriptions-item label="到期时间">
          {{ formatTime(detail.expireAt) }}
          <el-tag
            v-if="detail.expireState && detail.expireState !== 'normal'"
            size="small"
            :type="expireMeta[detail.expireState]?.type || 'info'"
          >
            {{ expireMeta[detail.expireState]?.text }}
          </el-tag>
        </el-descriptions-item>
        <el-descriptions-item v-if="detail.graceUntil" label="宽限期至">
          {{ formatTime(detail.graceUntil) }}
        </el-descriptions-item>
        <el-descriptions-item label="联系人">{{ detail.contactName || '—' }}</el-descriptions-item>
        <el-descriptions-item label="联系电话">{{ detail.contactPhone || '—' }}</el-descriptions-item>
        <el-descriptions-item label="创建时间">{{ formatTime(detail.createdAt) }}</el-descriptions-item>
      </el-descriptions>
    </el-drawer>

    <el-drawer
      v-model="aiLogVisible"
      :title="`AI 请求日志 · ${aiLogTenant?.name || ''}`"
      :size="isMobile ? '100%' : '90%'"
    >
      <div class="ai-log-toolbar">
        <el-select v-model="aiLogQuery.capability" style="width: 130px" @change="searchAiLogs">
          <el-option v-for="item in aiCapabilityOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-input v-model="aiLogQuery.provider" placeholder="厂商" clearable style="width: 130px" @keyup.enter="searchAiLogs" />
        <el-input v-model="aiLogQuery.keyword" placeholder="昵称 / 手机号 / 邮箱" clearable style="width: 180px" @keyup.enter="searchAiLogs" />
        <el-button type="primary" @click="searchAiLogs">查询</el-button>
        <el-button @click="loadAiLogs">刷新</el-button>
      </div>

      <el-table v-loading="aiLogLoading" :data="aiLogRows" stripe>
        <el-table-column type="expand" width="42">
          <template #default="{ row }">
            <div class="ai-log-payload">
              <div class="ai-log-payload__item">
                <div class="ai-log-payload__label">请求参数</div>
                <pre>{{ formatJsonPayload(row.requestJson) }}</pre>
              </div>
              <div class="ai-log-payload__item">
                <div class="ai-log-payload__label">返回结果</div>
                <pre>{{ formatJsonPayload(row.responseJson) }}</pre>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="时间" width="165">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="能力" width="100">
          <template #default="{ row }">{{ row.capability || '—' }}</template>
        </el-table-column>
        <el-table-column prop="scene" label="场景" min-width="120" show-overflow-tooltip />
        <el-table-column label="模型" width="140">
          <template #default="{ row }">
            <div>{{ row.provider || '—' }}</div>
            <div class="muted">{{ row.model || '—' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="用户" min-width="180">
          <template #default="{ row }">
            <div>{{ row.nickname || row.userId || '—' }}</div>
            <div class="muted">{{ row.phone || row.email || row.userType || '—' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="用量" width="140">
          <template #default="{ row }">
            <div>{{ row.quantity }} {{ row.unit }}</div>
            <div class="muted">in {{ row.tokensIn }} / out {{ row.tokensOut }}</div>
          </template>
        </el-table-column>
        <el-table-column label="金额" width="140">
          <template #default="{ row }">
            <div>{{ formatMoney(row.retailAmount, row.currency) }}</div>
            <div class="muted">成本 {{ formatMoney(row.costAmount, row.currency) }}</div>
          </template>
        </el-table-column>
        <el-table-column label="耗时" width="90">
          <template #default="{ row }">{{ row.latencyMs ? `${row.latencyMs} ms` : '—' }}</template>
        </el-table-column>
        <el-table-column prop="requestId" label="请求 ID" min-width="150" show-overflow-tooltip />
        <el-table-column label="操作" width="100" fixed="right">
          <template #default="{ row }">
            <el-button type="primary" link @click="openAiLogDetail(row)">查看详情</el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pager" v-if="aiLogTotal > 0">
        <el-pagination
          v-model:current-page="aiLogQuery.page"
          v-model:page-size="aiLogQuery.pageSize"
          :total="aiLogTotal"
          :page-sizes="[20, 50, 100]"
          layout="total, sizes, prev, pager, next"
          @current-change="loadAiLogs"
          @size-change="searchAiLogs"
        />
      </div>
    </el-drawer>

    <el-dialog
      v-model="aiLogDetailVisible"
      title="AI 日志详情"
      :width="isMobile ? '94%' : '760px'"
      destroy-on-close
    >
      <template v-if="aiLogDetail">
        <el-descriptions :column="2" border size="small">
          <el-descriptions-item label="时间">{{ formatTime(aiLogDetail.createdAt) }}</el-descriptions-item>
          <el-descriptions-item label="能力">{{ aiLogDetail.capability || '—' }}</el-descriptions-item>
          <el-descriptions-item label="场景">{{ aiLogDetail.scene || '—' }}</el-descriptions-item>
          <el-descriptions-item label="厂商 / 模型">
            {{ aiLogDetail.provider || '—' }} / {{ aiLogDetail.model || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="用户">
            {{ aiLogDetail.nickname || aiLogDetail.userId || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="联系方式">
            {{ aiLogDetail.phone || aiLogDetail.email || aiLogDetail.userType || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="用量">
            {{ aiLogDetail.quantity }} {{ aiLogDetail.unit }}（in {{ aiLogDetail.tokensIn }} / out {{ aiLogDetail.tokensOut }}）
          </el-descriptions-item>
          <el-descriptions-item label="金额">
            {{ formatMoney(aiLogDetail.retailAmount, aiLogDetail.currency) }}（成本 {{ formatMoney(aiLogDetail.costAmount, aiLogDetail.currency) }}）
          </el-descriptions-item>
          <el-descriptions-item label="耗时">
            {{ aiLogDetail.latencyMs ? `${aiLogDetail.latencyMs} ms` : '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="请求 ID">{{ aiLogDetail.requestId || '—' }}</el-descriptions-item>
        </el-descriptions>
        <div class="ai-log-detail__block">
          <div class="ai-log-payload__label">请求参数</div>
          <pre>{{ formatJsonPayload(aiLogDetail.requestJson) }}</pre>
        </div>
        <div class="ai-log-detail__block">
          <div class="ai-log-payload__label">返回结果</div>
          <pre>{{ formatJsonPayload(aiLogDetail.responseJson) }}</pre>
        </div>
      </template>
    </el-dialog>

    <el-dialog v-model="renewVisible" :title="`站点续期 · ${renewTarget?.name || ''}`" width="420px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="新的到期时间" required>
          <el-date-picker v-model="renewDate" type="date" placeholder="选择到期日期" style="width: 100%" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="renewVisible = false">取消</el-button>
        <el-button type="primary" :loading="renewing" @click="submitRenew">确认续期</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="domainVisible" :title="`域名管理 · ${domainTenant?.name || ''}`" width="620px" destroy-on-close>
      <div class="domain-add">
        <el-input v-model="domainForm.domain" placeholder="ai.example.com" style="flex: 1" />
        <el-checkbox v-model="domainForm.primary">主域名</el-checkbox>
        <el-button type="primary" @click="submitDomain">绑定</el-button>
      </div>
      <el-table v-loading="domainLoading" :data="domainRows" row-key="id" size="small">
        <el-table-column label="域名" prop="domain" min-width="200" />
        <el-table-column label="来源" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="row.type === 'sub' ? 'info' : 'success'" effect="plain">
              {{ row.type === 'sub' ? '自动生成' : '独立域名' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="主域名" width="90">
          <template #default="{ row }">{{ row.primary ? '是' : '—' }}</template>
        </el-table-column>
        <el-table-column label="操作" width="90" fixed="right">
          <template #default="{ row }">
            <el-tooltip v-if="row.type === 'sub'" content="系统自动分配的域名不可解绑" placement="top">
              <span><el-button link type="danger" disabled>解绑</el-button></span>
            </el-tooltip>
            <el-button v-else link type="danger" @click="removeDomain(row)">解绑</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-dialog>

    <el-dialog v-model="appAuthVisible" :title="`应用授权 · ${appAuthTenant?.name || ''}`" width="640px" destroy-on-close>
      <p class="app-auth-tip">
        勾选即向该站点开通应用；取消勾选会收回平台赠送的授权并同步卸载。站点自行购买的应用不受影响。
      </p>
      <el-table v-loading="appAuthLoading" :data="appAuthRows" row-key="id" size="small" max-height="420">
        <el-table-column width="52">
          <template #default="{ row }">
            <el-checkbox
              :model-value="!!appAuthChecked[row.id]"
              :disabled="!row.licensed || row.entitleSource === 'purchase'"
              @change="toggleAppAuth(row)"
            />
          </template>
        </el-table-column>
        <el-table-column label="应用" min-width="180">
          <template #default="{ row }">
            <div class="app-auth-cell">
              <strong>{{ row.name }}</strong>
              <small>{{ row.code }}</small>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="240">
          <template #default="{ row }">
            <el-tag v-if="!row.licensed" size="small" type="info" effect="plain">未获得平台授权</el-tag>
            <el-tag v-else-if="row.entitleSource === 'purchase'" size="small" type="warning" effect="plain">
              站点已购买
            </el-tag>
            <el-tag v-else size="small" :type="row.granted ? 'success' : 'info'" effect="plain">
              {{ row.granted ? '平台已授权' : '未开通' }}
            </el-tag>
            <el-tag v-if="row.installed" size="small" effect="plain" class="app-auth-installed">已安装</el-tag>
          </template>
        </el-table-column>
      </el-table>
      <template #footer>
        <el-button @click="appAuthVisible = false">取消</el-button>
        <el-button type="primary" :loading="appAuthSaving" @click="submitAppAuth">保存</el-button>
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

.toolbar__input {
  width: 240px;
}

.toolbar__select {
  width: 140px;
}

.toolbar__count {
  margin-left: auto;
  font-size: 12px;
  color: var(--cs-muted);
}

@media (max-width: 720px) {
  .toolbar {
    flex-wrap: wrap;
    padding: 12px;
  }

  .toolbar__input {
    width: 100%;
  }

  .toolbar__select {
    flex: 1;
    width: auto;
    min-width: 120px;
  }

  .toolbar__count {
    width: 100%;
    margin-left: 0;
  }
}

.detail-desc :deep(.el-descriptions__label) {
  width: 110px;
}

.contact-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.contact-cell small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

/* 小屏：详情抽屉占满屏宽，标签列收窄并允许内容换行 */
@media (max-width: 720px) {
  .detail-desc :deep(.el-descriptions__label) {
    width: 84px;
  }

  .detail-desc :deep(.el-descriptions__content) {
    word-break: break-word;
  }
}

.table-card {
  padding: 8px 14px 14px;
}

.tenant-cell {
  display: flex;
  align-items: center;
  gap: 10px;
}

.tenant-cell__logo {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border-radius: 10px;
  background: linear-gradient(135deg, #2f6bff, #7aa0ff);
  color: #fff;
  font-weight: 600;
}

.tenant-cell strong {
  display: block;
  font-size: 13px;
}

.tenant-cell small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.balance-cell {
  font-weight: 600;
  color: #2f6bff;
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 12px;
}

.ai-log-toolbar {
  display: flex;
  gap: 8px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}

.ai-log-payload {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
  padding: 8px 16px;
}

.ai-log-payload__label {
  margin-bottom: 6px;
  font-size: 12px;
  color: var(--cs-muted);
}

.ai-log-payload pre {
  margin: 0;
  max-height: 260px;
  padding: 10px 12px;
  overflow: auto;
  font-size: 12px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-all;
  background: #f7f8fa;
  border-radius: 6px;
}

.ai-log-detail__block {
  margin-top: 14px;
}

.ai-log-detail__block pre {
  margin: 0;
  max-height: 320px;
  padding: 10px 12px;
  overflow: auto;
  font-size: 12px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-all;
  background: #f7f8fa;
  border-radius: 6px;
}

.muted {
  color: var(--cs-muted);
  font-size: 11.5px;
}

.form-section + .form-section {
  margin-top: 6px;
  padding-top: 10px;
  border-top: 1px dashed var(--cs-line);
}

.form-section h4 {
  margin: 4px 0 10px;
  font-size: 13px;
  color: #3c4b5f;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.form-hint {
  font-size: 11px;
  color: #98a3b2;
}

.domain-list {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.domain-add {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
}

.expire-cell {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.app-checks {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 18px;
}

.app-price {
  margin-left: 4px;
  font-size: 11px;
  color: var(--cs-muted);
}

.app-auth-tip {
  margin: 0 0 10px;
  font-size: 12px;
  color: var(--cs-muted);
}

.app-auth-cell strong {
  display: block;
  font-size: 13px;
}

.app-auth-cell small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.app-auth-installed {
  margin-left: 6px;
}

@media (max-width: 720px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
