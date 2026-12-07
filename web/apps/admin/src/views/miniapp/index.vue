<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import {
  miniappApi,
  type MiniAppConfigView,
  type MiniAppPackage,
  type MiniAppQuota,
  type MiniAppQuotaPrice,
  type MiniAppTemplate,
  type MiniAppVersionView,
} from '@cs/api-sdk'
import { useUserStore } from '@/stores/user'
import RowActions from '@/components/RowActions.vue'

const userStore = useUserStore()
// 进件价 / 建议零售价仅平台托管模式展示，BYOK 租户按自有模型成本核算。
const isPlatformMode = computed(() => userStore.tenant?.aiMode === 'platform')

// 小屏自适应：版本信息描述列表与版本记录表格减少列数。
const narrowMedia = window.matchMedia('(max-width: 900px)')
const compactMedia = window.matchMedia('(max-width: 600px)')
const isNarrow = ref(narrowMedia.matches)
const isCompact = ref(compactMedia.matches)
const descColumns = computed(() => (isCompact.value ? 1 : isNarrow.value ? 2 : 4))
const syncResponsive = () => {
  isNarrow.value = narrowMedia.matches
  isCompact.value = compactMedia.matches
}

const loading = ref(false)
const saving = ref(false)
const publishing = ref(false)
const versionLoading = ref(false)
const meta = ref<MiniAppConfigView | null>(null)
const version = ref<MiniAppVersionView | null>(null)

const form = reactive({
  appId: '',
  appSecret: '',
  templates: [] as MiniAppTemplate[],
  virtualPay: { enabled: false, offerId: '', env: 'prod', appKey: '' },
  packages: [] as MiniAppPackage[],
})
const uploadKeyName = ref('')
const uploadKeyContent = ref('')
const uploadKeyInput = ref<HTMLInputElement | null>(null)
const certName = ref('')
const certContent = ref('')
const certInput = ref<HTMLInputElement | null>(null)
const clearUploadKey = ref(false)
const clearCert = ref(false)

const publishDialog = ref(false)
const publishForm = reactive({ version: '', description: '' })

function formatTime(value?: string | null) {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString('zh-CN', { hour12: false })
}

async function loadConfig() {
  loading.value = true
  try {
    const view = await miniappApi.config()
    meta.value = view
    form.appId = view.appId
    form.appSecret = ''
    form.templates = view.templates.map((item) => ({ ...item }))
    form.virtualPay = {
      enabled: view.virtualPay.enabled,
      offerId: view.virtualPay.offerId,
      env: view.virtualPay.env || 'prod',
      appKey: '',
    }
    form.packages = view.packages.map((item) => ({
      ...item,
      quotas: item.quotas || [],
      balance: item.balance || 0,
      days: item.days || 0,
    }))
    quotaPrices.value = view.quotaPrices || []
    uploadKeyName.value = view.uploadKeyName
    certName.value = view.certName
    uploadKeyContent.value = ''
    certContent.value = ''
    clearUploadKey.value = false
    clearCert.value = false
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '小程序配置加载失败')
  } finally {
    loading.value = false
  }
}

async function loadVersion() {
  versionLoading.value = true
  try {
    version.value = await miniappApi.version()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '小程序版本加载失败')
  } finally {
    versionLoading.value = false
  }
}

function readTextFile(file: File, maxSize: number) {
  return new Promise<string>((resolve, reject) => {
    if (file.size > maxSize) {
      reject(new Error('文件不能超过 64KB'))
      return
    }
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error('文件读取失败'))
    reader.readAsText(file)
  })
}

async function onUploadKeyChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  try {
    uploadKeyContent.value = await readTextFile(file, 64 << 10)
    uploadKeyName.value = file.name
    clearUploadKey.value = false
    ElMessage.success('代码上传密钥已读取，保存配置后生效')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '密钥读取失败')
  }
}

async function onCertChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  try {
    certContent.value = await readTextFile(file, 64 << 10)
    certName.value = file.name
    clearCert.value = false
    ElMessage.success('公钥证书已读取，保存配置后生效')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '证书读取失败')
  }
}

function clearUploadKeyFile() {
  uploadKeyContent.value = ''
  uploadKeyName.value = ''
  clearUploadKey.value = true
}

function clearCertFile() {
  certContent.value = ''
  certName.value = ''
  clearCert.value = true
}

function addTemplate() {
  form.templates.push({ name: '', templateId: '', enabled: true })
}

function removeTemplate(index: number) {
  form.templates.splice(index, 1)
}

// 套餐可包含的能力额度，额度在每个自然月重置。
const QUOTA_ITEMS = [
  { key: 'chat', label: '对话', unit: '千 tokens' },
  { key: 'image', label: '生图', unit: '张' },
  { key: 'video', label: '视频', unit: '秒' },
  { key: 'tts', label: '语音合成', unit: '千字符' },
  { key: 'asr', label: '语音识别', unit: '分钟' },
  { key: 'audio', label: '音频生成', unit: '秒' },
  { key: 'embedding', label: '向量', unit: '千 tokens' },
  { key: 'rerank', label: '重排', unit: '千 tokens' },
  { key: 'music', label: '音乐', unit: '首' },
]

interface QuotaDraft {
  enabled: boolean
  amount: number
}

// 平台统一维护的能力价目，租户只读。
const quotaPrices = ref<MiniAppQuotaPrice[]>([])
const quotaDraft = reactive<Record<string, QuotaDraft>>({})

function priceOf(key: string) {
  return quotaPrices.value.find((item) => item.key === key) ?? { key, inbound: 0, retail: 0 }
}

function resetQuotaDraft(quotas: MiniAppQuota[]) {
  for (const item of QUOTA_ITEMS) {
    const found = quotas.find((quota) => quota.key === item.key)
    quotaDraft[item.key] = {
      enabled: found?.enabled ?? false,
      amount: found?.amount ?? 0,
    }
  }
}

const previewEmpty = computed(
  () =>
    packageForm.days <= 0 &&
    packageForm.balance <= 0 &&
    !QUOTA_ITEMS.some((item) => quotaDraft[item.key]?.enabled && quotaDraft[item.key].amount > 0),
)

const packageDialog = ref(false)
const packageEditing = ref(-1)
const packageForm = reactive<MiniAppPackage>(emptyPackage())
resetQuotaDraft([])
// 金额以分存储，弹窗按元展示与录入。
const priceYuan = computed({
  get: () => packageForm.price / 100,
  set: (value: number) => {
    packageForm.price = Math.round((value || 0) * 100)
  },
})
const balanceYuan = computed({
  get: () => packageForm.balance / 100,
  set: (value: number) => {
    packageForm.balance = Math.round((value || 0) * 100)
  },
})

function emptyPackage(): MiniAppPackage {
  return { name: '', productId: '', price: 0, quotas: [], balance: 0, days: 0, description: '', enabled: true }
}

function openPackageDialog(index = -1) {
  packageEditing.value = index
  Object.assign(packageForm, index >= 0 ? form.packages[index] : emptyPackage())
  resetQuotaDraft(packageForm.quotas)
  packageDialog.value = true
}

function submitPackage() {
  if (!packageForm.name.trim()) {
    ElMessage.warning('请填写套餐名称')
    return
  }
  const quotas: MiniAppQuota[] = QUOTA_ITEMS.map((item) => ({
    key: item.key,
    ...quotaDraft[item.key],
  }))
  const hasQuota = quotas.some((quota) => quota.enabled && quota.amount > 0)
  if (packageForm.days <= 0 && packageForm.balance <= 0 && !hasQuota) {
    ElMessage.warning('请填写会员天数、余额或额度')
    return
  }
  const payload: MiniAppPackage = {
    ...packageForm,
    name: packageForm.name.trim(),
    productId: packageForm.productId.trim(),
    description: packageForm.description.trim(),
    quotas,
  }
  if (packageEditing.value >= 0) {
    form.packages[packageEditing.value] = payload
  } else {
    form.packages.push(payload)
  }
  packageDialog.value = false
}

function removePackage(index: number) {
  form.packages.splice(index, 1)
}

function yuan(fen: number) {
  return `¥${(fen / 100).toFixed(2)}`
}

function quotaSummary(row: MiniAppPackage) {
  const list = (row.quotas || []).filter((quota) => quota.enabled && quota.amount > 0)
  if (!list.length) return '—'
  return list
    .map((quota) => {
      const meta = QUOTA_ITEMS.find((item) => item.key === quota.key)
      return meta ? `${meta.label} ${quota.amount} ${meta.unit}` : quota.key
    })
    .join('、')
}

function quotaTotal(row: MiniAppPackage, field: 'inbound' | 'retail') {
  return (row.quotas || []).reduce(
    (sum, quota) => (quota.enabled ? sum + quota.amount * priceOf(quota.key)[field] : sum),
    0,
  )
}

function quotaCost(row: MiniAppPackage) {
  const total = quotaTotal(row, 'inbound')
  return total > 0 ? `¥${total.toFixed(2)}` : '—'
}

function quotaRetail(row: MiniAppPackage) {
  const total = quotaTotal(row, 'retail')
  return total > 0 ? `¥${total.toFixed(2)}` : '—'
}

async function save() {
  saving.value = true
  try {
    const view = await miniappApi.saveConfig({
      appId: form.appId,
      appSecret: form.appSecret,
      uploadKeyName: uploadKeyName.value,
      uploadKeyContent: uploadKeyContent.value,
      certName: certName.value,
      certContent: certContent.value,
      templates: form.templates,
      virtualPay: form.virtualPay,
      packages: form.packages,
      clearUploadKey: clearUploadKey.value,
      clearCert: clearCert.value,
    })
    meta.value = view
    form.appSecret = ''
    form.virtualPay.appKey = ''
    uploadKeyContent.value = ''
    certContent.value = ''
    clearUploadKey.value = false
    clearCert.value = false
    ElMessage.success('小程序配置已保存')
    loadVersion()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '小程序配置保存失败')
  } finally {
    saving.value = false
  }
}

function openPublish() {
  const current = version.value
  publishForm.version = current?.latestVersion || current?.sourceVersion || current?.currentVersion || ''
  publishForm.description = ''
  publishDialog.value = true
}

async function doPublish() {
  if (!publishForm.version.trim()) {
    ElMessage.warning('请填写版本号')
    return
  }
  publishing.value = true
  try {
    await miniappApi.publish({ version: publishForm.version.trim(), description: publishForm.description.trim() })
    ElMessage.success('体验版已上传到微信')
    publishDialog.value = false
    loadVersion()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '上传失败')
    loadVersion()
  } finally {
    publishing.value = false
  }
}

async function refreshVersion() {
  await loadVersion()
  ElMessage.success('版本信息已刷新')
}

onMounted(() => {
  loadConfig()
  loadVersion()
  narrowMedia.addEventListener('change', syncResponsive)
  compactMedia.addEventListener('change', syncResponsive)
})

onUnmounted(() => {
  narrowMedia.removeEventListener('change', syncResponsive)
  compactMedia.removeEventListener('change', syncResponsive)
})
</script>

<template>
  <div class="miniapp-page" v-loading="loading">
    <div class="page-head">
      <div>
        <h2>小程序</h2>
        <p class="sub">配置微信小程序参数，上传代码生成体验版。</p>
      </div>
      <div class="head-actions">
        <el-button :loading="versionLoading" @click="refreshVersion">刷新版本</el-button>
        <el-button type="primary" @click="openPublish">一键发布上传</el-button>
      </div>
    </div>

    <section class="cs-card panel" v-loading="versionLoading">
      <div class="panel-head">
        <div>
          <h3>版本信息</h3>
          <p>当前版本为最近一次成功上传到微信的体验版版本；构建产物由服务器部署配置。无法读取源码版本时，按构建时间与最近上传时间判断是否有更新。</p>
        </div>
        <el-tag v-if="version?.hasUpdate" type="warning" effect="light">有更新待发布</el-tag>
        <el-tag v-else type="success" effect="light">已是最新</el-tag>
      </div>
      <el-descriptions :column="descColumns" border size="small">
        <el-descriptions-item label="当前上传版本">{{ version?.currentVersion || '未上传' }}</el-descriptions-item>
        <el-descriptions-item label="最新版本">{{ version?.latestVersion || version?.sourceVersion || '未配置' }}</el-descriptions-item>
        <el-descriptions-item v-if="version?.sourceVersion" label="源码版本">{{ version.sourceVersion }}</el-descriptions-item>
        <el-descriptions-item label="构建产物">
          <el-tag :type="version?.projectReady ? 'success' : 'info'" effect="light" size="small">
            {{ version?.projectReady ? '已就绪' : '未构建' }}
          </el-tag>
          <span v-if="version?.latestBuildAt" class="meta">构建于 {{ formatTime(version.latestBuildAt) }}</span>
        </el-descriptions-item>
        <el-descriptions-item label="最近上传">
          {{ formatTime(version?.lastUploadAt) }}
          <el-tag
            v-if="version?.lastUploadStatus"
            :type="version.lastUploadStatus === 'success' ? 'success' : 'danger'"
            effect="light"
            size="small"
            class="ml"
          >
            {{ version.lastUploadStatus === 'success' ? '成功' : '失败' }}
          </el-tag>
        </el-descriptions-item>
      </el-descriptions>
      <el-alert
        v-if="version?.projectReady === false"
        type="warning"
        :closable="false"
        show-icon
        class="build-alert"
        title="服务器尚未检测到小程序构建产物，请管理员完成小程序构建后再上传。"
      />
      <el-alert
        v-if="version?.lastUploadStatus === 'failed' && version?.lastUploadError"
        type="error"
        :closable="false"
        show-icon
        class="upload-error"
        :title="`最近上传失败：${version.lastUploadError}`"
      />

      <el-table :data="version?.releases || []" size="small" class="releases">
        <el-table-column prop="version" label="版本" :width="isNarrow ? 88 : 120" />
        <el-table-column prop="description" label="描述" min-width="120" />
        <el-table-column label="结果" :width="isNarrow ? 72 : 90">
          <template #default="{ row }">
            <el-tag :type="row.status === 'success' ? 'success' : 'danger'" effect="light" size="small">
              {{ row.status === 'success' ? '成功' : '失败' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="时间" :min-width="isNarrow ? 120 : 170">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column v-if="!isNarrow" prop="error" label="失败原因" min-width="200" show-overflow-tooltip />
      </el-table>
    </section>

    <section class="cs-card panel">
      <div class="panel-head">
        <div>
          <h3>基础配置</h3>
          <p>AppID 与 AppSecret 用于小程序服务端接口，代码上传密钥用于小程序上传。</p>
        </div>
      </div>
      <el-form label-position="top" size="default">
        <div class="form-grid">
          <el-form-item label="小程序 AppID">
            <el-input v-model="form.appId" placeholder="wx 开头的小程序 AppID" />
          </el-form-item>
          <el-form-item label="AppSecret">
            <el-input
              v-model="form.appSecret"
              type="password"
              show-password
              :placeholder="meta?.hasAppSecret ? '已配置，留空保持不变' : '小程序 AppSecret'"
            />
          </el-form-item>
          <el-form-item label="代码上传密钥">
            <div class="file-row">
              <span class="file-name">{{ uploadKeyName || '未上传' }}</span>
              <input ref="uploadKeyInput" type="file" accept=".key,.pem,.txt" hidden @change="onUploadKeyChange" />
              <el-button size="small" @click="uploadKeyInput?.click()">选择文件</el-button>
              <el-button v-if="uploadKeyName" size="small" text type="danger" @click="clearUploadKeyFile">移除</el-button>
            </div>
            <div class="hint">在微信公众平台「开发管理 → 开发设置 → 小程序代码上传密钥」下载 private.{{ form.appId || '{appid}' }}.key，并配置服务器 IP 白名单。</div>
          </el-form-item>
          <el-form-item label="支付回调公钥证书（可选）">
            <div class="file-row">
              <span class="file-name">{{ certName || '未上传' }}</span>
              <input ref="certInput" type="file" accept=".pem,.crt,.cer,.txt" hidden @change="onCertChange" />
              <el-button size="small" @click="certInput?.click()">选择文件</el-button>
              <el-button v-if="certName" size="small" text type="danger" @click="clearCertFile">移除</el-button>
            </div>
            <div class="hint">微信支付/虚拟支付平台公钥证书（PEM/CRT），用于服务端验证支付回调签名；业务暂未接入支付回调时可留空。</div>
          </el-form-item>
        </div>
      </el-form>
    </section>

    <section class="cs-card panel">
      <div class="panel-head">
        <div>
          <h3>虚拟支付参数</h3>
          <p>微信小程序虚拟支付所需的支付应用参数，关闭后则使用传统微信收款功能。</p>
        </div>
        <el-switch v-model="form.virtualPay.enabled" active-text="启用" inactive-text="关闭" />
      </div>
      <el-form label-position="top" size="default">
        <div class="form-grid cols-3">
          <el-form-item label="支付应用 OfferID">
            <el-input v-model="form.virtualPay.offerId" placeholder="虚拟支付 offerId" />
          </el-form-item>
          <el-form-item label="虚拟支付 AppKey">
            <el-input
              v-model="form.virtualPay.appKey"
              type="password"
              show-password
              :placeholder="meta?.virtualPay.hasAppKey ? '已配置，留空保持不变' : '虚拟支付 AppKey'"
            />
          </el-form-item>
          <el-form-item label="环境">
            <el-select v-model="form.virtualPay.env">
              <el-option label="正式环境" value="prod" />
              <el-option label="沙箱环境" value="sandbox" />
            </el-select>
          </el-form-item>
        </div>
      </el-form>
    </section>

    <section class="cs-card panel">
      <div class="panel-head">
        <div>
          <h3>订阅消息模板</h3>
          <p>配置小程序订阅消息模板，供订单、任务等场景发送通知。</p>
        </div>
        <el-button size="small" @click="addTemplate">新增模板</el-button>
      </div>
      <el-table :data="form.templates" size="small" empty-text="暂未配置订阅消息模板">
        <el-table-column label="模板名称" min-width="160">
          <template #default="{ row }"><el-input v-model="row.name" placeholder="如：订单支付成功" /></template>
        </el-table-column>
        <el-table-column label="模板 ID" min-width="220">
          <template #default="{ row }"><el-input v-model="row.templateId" placeholder="订阅消息模板 ID" /></template>
        </el-table-column>
        <el-table-column label="启用" width="80" align="center">
          <template #default="{ row }"><el-switch v-model="row.enabled" /></template>
        </el-table-column>
        <el-table-column label="操作" width="80" align="center">
          <template #default="{ $index }"><el-button link type="danger" @click="removeTemplate($index)">删除</el-button></template>
        </el-table-column>
      </el-table>
    </section>

    <section class="cs-card panel">
      <div class="panel-head">
        <div>
          <h3>支付套餐</h3>
          <p>填写会员天数即为会员套餐（可同时包含额度与赠送余额）；不填会员天数则为余额充值套餐。</p>
        </div>
        <el-button size="small" @click="openPackageDialog()">新增套餐</el-button>
      </div>
      <el-table :data="form.packages" size="small" empty-text="暂未配置支付套餐">
        <el-table-column label="套餐名称" min-width="130">
          <template #default="{ row }">{{ row.name }}</template>
        </el-table-column>
        <el-table-column label="产品 ID" min-width="130">
          <template #default="{ row }">{{ row.productId || '—' }}</template>
        </el-table-column>
        <el-table-column label="售价" width="100">
          <template #default="{ row }">{{ yuan(row.price) }}</template>
        </el-table-column>
        <el-table-column label="包含能力" min-width="200">
          <template #default="{ row }">{{ quotaSummary(row) }}</template>
        </el-table-column>
        <el-table-column v-if="isPlatformMode" label="进件成本" width="100">
          <template #default="{ row }">{{ quotaCost(row) }}</template>
        </el-table-column>
        <el-table-column v-if="isPlatformMode" label="建议零售价" width="110">
          <template #default="{ row }">{{ quotaRetail(row) }}</template>
        </el-table-column>
        <el-table-column label="会员天数" width="100">
          <template #default="{ row }">{{ row.days > 0 ? `${row.days} 天` : '—' }}</template>
        </el-table-column>
        <el-table-column label="余额 / 赠送" width="110">
          <template #default="{ row }">{{ row.balance > 0 ? yuan(row.balance) : '—' }}</template>
        </el-table-column>
        <el-table-column label="说明" min-width="150">
          <template #default="{ row }">{{ row.description || '—' }}</template>
        </el-table-column>
        <el-table-column label="启用" width="80" align="center">
          <template #default="{ row }"><el-switch v-model="row.enabled" /></template>
        </el-table-column>
        <el-table-column label="操作" :width="isNarrow ? 70 : 120" align="center">
          <template #default="{ $index }">
            <RowActions
              :actions="[
                { label: '编辑', onClick: () => openPackageDialog($index) },
                { label: '删除', danger: true, onClick: () => removePackage($index) },
              ]"
            />
          </template>
        </el-table-column>
      </el-table>
    </section>

    <div class="save-bar">
      <span class="save-hint">修改后请点击保存；密钥类字段留空表示保持原值。</span>
      <el-button type="primary" :loading="saving" @click="save">保存配置</el-button>
    </div>

    <el-dialog v-model="publishDialog" title="一键发布上传" width="460px">
      <el-form label-position="top">
        <el-form-item label="版本号" required>
          <el-input v-model="publishForm.version" placeholder="如 1.0.1" />
        </el-form-item>
        <el-form-item label="版本描述">
          <el-input v-model="publishForm.description" type="textarea" :rows="3" placeholder="本次更新内容" />
        </el-form-item>
      </el-form>
      <el-alert
        type="info"
        :closable="false"
        show-icon
        title="上传体验版，上传成功后仍需在微信公众平台提交审核并发布才能生效。"
      />
      <template #footer>
        <el-button @click="publishDialog = false">取消</el-button>
        <el-button type="primary" :loading="publishing" @click="doPublish">开始上传</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="packageDialog" :title="packageEditing >= 0 ? '编辑支付套餐' : '新增支付套餐'" width="760px">
      <el-form label-position="top">
        <div class="form-grid">
          <el-form-item label="套餐名称" required>
            <el-input v-model="packageForm.name" placeholder="如：月卡 / 100 元余额充值" />
          </el-form-item>
          <el-form-item label="产品 ID">
            <el-input v-model="packageForm.productId" placeholder="虚拟支付产品 ID" />
          </el-form-item>
          <el-form-item label="售价金额（元）">
            <el-input-number v-model="priceYuan" :min="0" :step="1" :precision="2" controls-position="right" />
          </el-form-item>
          <el-form-item label="余额 / 赠送（元）">
            <el-input-number v-model="balanceYuan" :min="0" :step="1" :precision="2" controls-position="right" />
          </el-form-item>
          <el-form-item label="会员天数">
            <el-input-number v-model="packageForm.days" :min="0" controls-position="right" />
          </el-form-item>
          <el-form-item label="套餐说明">
            <el-input v-model="packageForm.description" placeholder="展示给用户的套餐说明" />
          </el-form-item>
        </div>

        <div class="quota-head">
          <span class="quota-title">每月包含额度</span>
          <span class="quota-sub">额度在每个自然月会重置。</span>
        </div>
        <div class="quota-list">
          <div v-for="item in QUOTA_ITEMS" :key="item.key" class="quota-row">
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
        <p class="quota-hint">勾选「支持」后填写包含额度；未勾选表示套餐不包含该能力。租户只需设置套餐销售价。</p>

        <el-form-item label="启用">
          <el-switch v-model="packageForm.enabled" />
        </el-form-item>
        <div class="package-preview">
          <div class="preview-price">套餐销售价 {{ yuan(packageForm.price) }}</div>
          <div class="preview-items">
            <span v-if="packageForm.days > 0" class="preview-item">会员 {{ packageForm.days }} 天</span>
            <span v-if="packageForm.balance > 0" class="preview-item">余额 {{ yuan(packageForm.balance) }}</span>
            <template v-for="item in QUOTA_ITEMS" :key="item.key">
              <span
                v-if="quotaDraft[item.key].enabled && quotaDraft[item.key].amount > 0"
                class="preview-item"
              >
                {{ item.label }} {{ quotaDraft[item.key].amount }} {{ item.unit }}
              </span>
            </template>
            <span v-if="previewEmpty" class="preview-empty">请至少填写会员天数、余额或额度</span>
          </div>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="packageDialog = false">取消</el-button>
        <el-button type="primary" @click="submitPackage">确定</el-button>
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
.sub {
  margin: 6px 0 0;
  font-size: 12.5px;
  color: var(--cs-muted);
}
.head-actions {
  display: flex;
  gap: 8px;
}
.panel {
  padding: 18px 20px;
  margin-bottom: 16px;
}
.panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
}
.panel-head h3 {
  margin: 0;
  font-size: 15px;
}
.panel-head p {
  margin: 6px 0 0;
  font-size: 12.5px;
  color: var(--cs-muted);
}
.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  column-gap: 20px;
}
.form-grid.cols-3 {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}
.build-alert {
  margin-top: 10px;
}
.meta {
  margin-left: 8px;
  font-size: 12px;
  color: var(--cs-muted);
}
.upload-error {
  margin-top: 10px;
}
.releases {
  margin-top: 12px;
}
.file-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.file-name {
  font-size: 13px;
  color: var(--cs-muted);
  min-width: 120px;
}
.hint {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--cs-muted);
}
.ml {
  margin-left: 6px;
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
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border: 1px solid var(--cs-border, #e6eaf2);
  border-radius: 10px;
}
.quota-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.quota-label {
  width: 92px;
  margin-right: 0;
}
.quota-amount {
  width: 116px;
}
.quota-unit {
  font-size: 12px;
  color: var(--cs-muted);
}
.quota-hint {
  margin: 8px 0 16px;
  font-size: 12px;
  color: var(--cs-muted);
  line-height: 1.6;
}
.package-preview {
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--cs-bg-soft, #f6f8fb);
  border: 1px dashed var(--cs-border, #dfe5ee);
}
.preview-price {
  font-size: 13px;
  font-weight: 600;
}
.preview-items {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 8px;
}
.preview-item {
  padding: 2px 10px;
  font-size: 12px;
  color: var(--cs-primary, #2f6bf3);
  background: var(--cs-primary-soft, #eaf0ff);
  border-radius: 999px;
}
.preview-empty {
  font-size: 12px;
  color: var(--cs-muted);
}
.save-bar {
  position: sticky;
  bottom: 0;
  z-index: 10;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin: 0 -4px;
  padding: 12px 16px;
  background: rgba(255, 255, 255, 0.94);
  backdrop-filter: blur(8px);
  border-top: 1px solid #e8ecf2;
  border-radius: 12px 12px 0 0;
  box-shadow: 0 -6px 18px rgba(15, 23, 42, 0.08);
}
.save-hint {
  font-size: 12.5px;
  color: var(--cs-muted);
}
@media (max-width: 960px) {
  .form-grid,
  .form-grid.cols-3 {
    grid-template-columns: minmax(0, 1fr);
  }
  .page-head {
    flex-direction: column;
  }
  .save-hint {
    display: none;
  }
}
</style>
