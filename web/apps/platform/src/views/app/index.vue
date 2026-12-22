<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { appApi, aiApi, marketClient, type AITask, type AppPayload, type AppStats, type AppVersion, type AppView } from '@cs/api-sdk'
import { useIsMobile } from '@/composables/useResponsive'
import MediaPicker from '@/components/MediaPicker.vue'
import IconPicker from '@/components/IconPicker.vue'
import TableActions from '@/components/TableActions.vue'

const isMobile = useIsMobile()
const loading = ref(false)
const apps = ref<AppView[]>([])
const stats = ref<Record<string, AppStats>>({})
// 列表筛选与分页：服务端分页，筛选条件变化后回到第 1 页。
const filters = reactive({ keyword: '', category: '', status: '', page: 1, pageSize: 10 })
const total = ref(0)
const categories = ref<string[]>([])

// 应用图标既支持 Element 图标名，也支持图片地址（如市场下载到本地的图标）。
function isImageIcon(icon?: string): boolean {
  return !!icon && /^(https?:|\/|data:|\.\/|\.\.\/)/.test(icon)
}

// 零售价配置：应用信息只读，仅允许调整售卖给站点的价格。
const priceDialog = ref(false)
const priceTarget = ref<AppView | null>(null)
const priceValue = ref(0)
const submitting = ref(false)

async function load() {
  loading.value = true
  try {
    const [page, statList] = await Promise.all([
      appApi.page({
        page: filters.page,
        pageSize: filters.pageSize,
        keyword: filters.keyword.trim() || undefined,
        category: filters.category || undefined,
        status: filters.status || undefined,
      }),
      appApi.stats(),
    ])
    apps.value = page.list
    total.value = page.total
    categories.value = page.categories || []
    stats.value = Object.fromEntries(statList.map((item) => [item.appId, item]))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

// 筛选条件变化：回到第 1 页再查，避免停留在超出范围的页码。
function search() {
  filters.page = 1
  void load()
}

function changePageSize() {
  filters.page = 1
  void load()
}

// 来源展示文案与配色：接口返回 official/private/builtin/market。
const SOURCE_LABELS: Record<string, string> = {
  official: '官方',
  private: '自建',
  builtin: '内置',
  market: '应用市场',
}
const SOURCE_TYPES: Record<string, 'primary' | 'success' | 'info' | 'warning' | 'danger'> = {
  official: 'primary',
  private: 'success',
  builtin: 'info',
  market: 'warning',
}
function sourceLabel(source: string) {
  return SOURCE_LABELS[source] || source || '-'
}
function sourceType(source: string) {
  return SOURCE_TYPES[source] || 'info'
}

function openPrice(row: AppView) {
  priceTarget.value = row
  priceValue.value = row.price || 0
  priceDialog.value = true
}

// 新增/编辑应用弹窗：平台自建应用可完整编辑，官方与内置应用只允许改售价。
const editorVisible = ref(false)
const editorSaving = ref(false)
const editorTarget = ref<AppView | null>(null)
const editorForm = reactive({
  code: '',
  name: '',
  icon: '',
  cover: '',
  category: '',
  summary: '',
  description: '',
  author: '',
  version: '1.0.0',
  entryPath: '',
})

// AI 生成应用封面：填写画面描述后调用生图接口，轮询到结果即可一键用作封面。
const aiDialog = ref(false)
const aiPrompt = ref('')
const aiSize = ref('1024x1024')
// 生成方式：动图（GIF）优先用封面专用模型，静态图走默认图像模型。
const aiAnimated = ref(true)
const aiRunning = ref(false)
const aiPreview = ref('')
const aiError = ref('')
// 每次生成递增序号，避免上一轮轮询结果覆盖新一轮。
let aiSeq = 0
// 应用封面优先用该模型生成 GIF 动图；未配置该模型时由后端自动回退到默认生图模型。
const AI_COVER_MODEL = 'gpt-image-2.6-flare'
// 记录自动生成的描述，切换生成方式时只在用户没改过的情况下刷新。
let aiAutoPrompt = ''

function buildAiPrompt() {
  const name = editorForm.name || '应用'
  const theme = editorForm.summary || editorForm.category || ''
  const motion = aiAnimated.value ? '画面带缓慢、平滑的循环动效，' : ''
  return `应用「${name}」的封面插画${theme ? `，主题：${theme}` : ''}。简洁现代的扁平插画风格，主体居中，留白充足，适合应用卡片展示，${motion}画面中不要出现文字。`
}

watch(aiAnimated, () => {
  if (!aiPrompt.value || aiPrompt.value === aiAutoPrompt) {
    aiPrompt.value = buildAiPrompt()
    aiAutoPrompt = aiPrompt.value
  }
})

function openAiCover() {
  aiError.value = ''
  aiPreview.value = ''
  // 默认描述带上应用名称与简介，用户可直接改。
  aiPrompt.value = buildAiPrompt()
  aiAutoPrompt = aiPrompt.value
  aiDialog.value = true
}

// 轮询生图任务，最多等 4 分钟；失败或取消直接抛出可读错误。
async function waitImageTask(id: string): Promise<AITask> {
  for (let i = 0; i < 120; i++) {
    const task = await aiApi.getTask(id)
    if (task.status === 'succeeded') return task
    if (task.status === 'failed' || task.status === 'cancelled') {
      throw new Error(task.errorMsg || '生成失败')
    }
    await new Promise((resolve) => window.setTimeout(resolve, 2000))
  }
  throw new Error('生成超时，请稍后在 AI 任务记录里查看结果')
}

async function generateCover() {
  const prompt = aiPrompt.value.trim()
  if (!prompt) {
    ElMessage.warning('请先填写画面描述')
    return
  }
  const seq = ++aiSeq
  aiRunning.value = true
  aiError.value = ''
  aiPreview.value = ''
  try {
    const task = await aiApi.generateImage(
      aiAnimated.value
        ? { prompt, scene: 'app-cover', model: AI_COVER_MODEL, outputFormat: 'gif' }
        : { prompt, scene: 'app-cover', size: aiSize.value },
    )
    const done = await waitImageTask(task.id)
    if (seq !== aiSeq) return
    const asset = done.assets?.[0]
    const url = asset?.url || ''
    if (!url) throw new Error('生成结果里没有图片')
    aiPreview.value = url
    // 上游偶尔静默回退成静态图，明确提示便于再生成一次。
    if (aiAnimated.value && !/gif/i.test(asset?.mime || '') && !/\.gif(\?|$)/i.test(url)) {
      ElMessage.warning('本次上游返回的是静态图，可再点一次生成动图')
    }
  } catch (err) {
    if (seq === aiSeq) aiError.value = err instanceof Error ? err.message : '生成失败'
  } finally {
    if (seq === aiSeq) aiRunning.value = false
  }
}

function applyAiCover() {
  if (!aiPreview.value) return
  editorForm.cover = aiPreview.value
  aiDialog.value = false
  ElMessage.success('已使用 AI 生成的封面')
}

interface ManifestMenuRow {
  key: string
  title: string
  path: string
  icon: string
  permission: string
}
interface ManifestMaterialRow {
  type: string
  label: string
  group: string
}

// 插件清单可视化表单：非技术用户按字段填写，未知字段保存在 extra 中原样带回。
const manifestForm = reactive({
  runtime: 'none',
  baseUrl: '',
  entry: '',
  healthPath: '/healthz',
  timeoutSeconds: 5,
  dailyQuota: 0,
  command: '',
  argsText: '',
  slotsText: '',
  permissionsText: '',
  menus: [] as ManifestMenuRow[],
  materials: [] as ManifestMaterialRow[],
  extra: {} as Record<string, unknown>,
})
const manifestError = ref('')

function resetManifestForm() {
  Object.assign(manifestForm, {
    runtime: 'none',
    baseUrl: '',
    entry: '',
    healthPath: '/healthz',
    timeoutSeconds: 5,
    dailyQuota: 0,
    command: '',
    argsText: '',
    slotsText: '',
    permissionsText: '',
    menus: [],
    materials: [],
    extra: {},
  })
}

function splitLines(text: string) {
  return text
    .split(/[\n,，]/)
    .map((item) => item.trim())
    .filter(Boolean)
}

function fillManifestForm(manifest?: Record<string, unknown> | null) {
  resetManifestForm()
  if (!manifest) return
  const {
    runtime,
    baseUrl,
    entry,
    healthPath,
    timeoutSeconds,
    dailyQuota,
    command,
    args,
    slots,
    permissions,
    menus,
    materials,
    ...rest
  } = manifest as Record<string, unknown>
  // 已废弃字段不再回填，避免保存时又写回清单。
  delete rest.workDir
  delete rest.routePrefix
  delete rest.entryPath
  manifestForm.runtime = typeof runtime === 'string' && runtime ? runtime : 'none'
  manifestForm.baseUrl = typeof baseUrl === 'string' ? baseUrl : ''
  manifestForm.entry = typeof entry === 'string' ? entry : ''
  manifestForm.healthPath = typeof healthPath === 'string' && healthPath ? healthPath : '/healthz'
  manifestForm.timeoutSeconds = Number(timeoutSeconds) > 0 ? Number(timeoutSeconds) : 5
  manifestForm.dailyQuota = Number(dailyQuota) > 0 ? Number(dailyQuota) : 0
  manifestForm.command = typeof command === 'string' ? command : ''
  manifestForm.argsText = Array.isArray(args) ? args.join('\n') : ''
  manifestForm.slotsText = Array.isArray(slots) ? slots.join('\n') : ''
  manifestForm.permissionsText = Array.isArray(permissions) ? permissions.join('\n') : ''
  manifestForm.menus = Array.isArray(menus)
    ? menus.map((item) => {
        const menu = (item || {}) as Record<string, unknown>
        return {
          key: String(menu.key ?? ''),
          title: String(menu.title ?? ''),
          path: String(menu.path ?? ''),
          icon: String(menu.icon ?? ''),
          permission: String(menu.permission ?? ''),
        }
      })
    : []
  manifestForm.materials = Array.isArray(materials)
    ? materials.map((item) => {
        const material = (item || {}) as Record<string, unknown>
        return {
          type: String(material.type ?? ''),
          label: String(material.label ?? ''),
          group: String(material.group ?? ''),
        }
      })
    : []
  // 保留表单未覆盖的扩展字段，避免编辑时丢失。
  manifestForm.extra = rest
}

function addMenuRow() {
  manifestForm.menus.push({ key: '', title: '', path: '', icon: '', permission: '' })
}
function removeMenuRow(index: number) {
  manifestForm.menus.splice(index, 1)
}
function addMaterialRow() {
  manifestForm.materials.push({ type: '', label: '', group: '' })
}
function removeMaterialRow(index: number) {
  manifestForm.materials.splice(index, 1)
}

// 将表单组装为 manifest；空值不写入，避免产生无意义字段。
function buildManifest(): Record<string, unknown> {
  const manifest: Record<string, unknown> = { ...manifestForm.extra }
  // 废弃字段一律不写入。
  delete manifest.workDir
  delete manifest.routePrefix
  delete manifest.entryPath
  const runtime = manifestForm.runtime || 'none'
  manifest.runtime = runtime

  const entry = manifestForm.entry.trim()
  if (entry) manifest.entry = entry
  else delete manifest.entry

  if (runtime === 'none') {
    delete manifest.baseUrl
    delete manifest.healthPath
    delete manifest.timeoutSeconds
    delete manifest.command
    delete manifest.args
  } else if (runtime === 'process') {
    // 子进程由平台托管：端口自动分配，无需 baseUrl；启动目录由宿主按存储根推导。
    delete manifest.baseUrl
    manifest.healthPath = manifestForm.healthPath.trim() || '/healthz'
    manifest.timeoutSeconds = Number(manifestForm.timeoutSeconds) || 5
    manifest.command = manifestForm.command.trim()
    const args = splitLines(manifestForm.argsText)
    if (args.length) manifest.args = args
    else delete manifest.args
  } else {
    manifest.baseUrl = manifestForm.baseUrl.trim()
    manifest.healthPath = manifestForm.healthPath.trim() || '/healthz'
    manifest.timeoutSeconds = Number(manifestForm.timeoutSeconds) || 5
    delete manifest.command
    delete manifest.args
  }

  const menus = manifestForm.menus
    .map((item) => ({
      key: item.key.trim(),
      title: item.title.trim(),
      path: item.path.trim(),
      icon: item.icon.trim(),
      permission: item.permission.trim(),
    }))
    .filter((item) => item.key || item.title || item.path)
  if (menus.length) manifest.menus = menus
  else delete manifest.menus

  const materials = manifestForm.materials
    .map((item) => ({ type: item.type.trim(), label: item.label.trim(), group: item.group.trim() }))
    .filter((item) => item.type || item.label)
  if (materials.length) manifest.materials = materials
  else delete manifest.materials

  const slots = splitLines(manifestForm.slotsText)
  if (slots.length) manifest.slots = slots
  else delete manifest.slots

  const permissions = splitLines(manifestForm.permissionsText)
  if (permissions.length) manifest.permissions = permissions
  else delete manifest.permissions

  if (Number(manifestForm.dailyQuota) > 0) manifest.dailyQuota = Number(manifestForm.dailyQuota)
  else delete manifest.dailyQuota

  return manifest
}

// 校验可视化表单；返回错误文案，空串表示通过。
function validateManifestForm(): string {
  if (!['none', 'internal', 'http', 'process'].includes(manifestForm.runtime)) {
    return '请选择运行方式'
  }
  if (manifestForm.runtime === 'internal' || manifestForm.runtime === 'http') {
    const baseUrl = manifestForm.baseUrl.trim()
    if (!baseUrl) return '内部服务、外部服务必须填写服务地址（baseUrl）'
    if (!/^https?:\/\//i.test(baseUrl)) return '服务地址需以 http:// 或 https:// 开头'
  }
  if (manifestForm.runtime === 'process' && !manifestForm.command.trim()) {
    return '宿主子进程应用必须填写启动命令（command）'
  }
  const entry = manifestForm.entry.trim()
  if (entry && !/^https?:\/\//i.test(entry) && !entry.startsWith('/')) {
    return '前端模块入口需为 http(s) 地址或以 / 开头的路径'
  }
  const keys = new Set<string>()
  for (const menu of manifestForm.menus) {
    if (!menu.key.trim() && !menu.title.trim() && !menu.path.trim()) continue
    if (!menu.key.trim() || !menu.title.trim() || !menu.path.trim()) {
      return '菜单需要同时填写标识、标题与路径'
    }
    if (!menu.path.trim().startsWith('/')) return `菜单「${menu.title.trim()}」的路径需以 / 开头`
    if (keys.has(menu.key.trim())) return `菜单标识重复：${menu.key.trim()}`
    keys.add(menu.key.trim())
  }
  for (const material of manifestForm.materials) {
    if (!material.type.trim() && !material.label.trim()) continue
    if (!material.type.trim() || !material.label.trim()) {
      return '装修物料需要同时填写类型（type）与名称（label）'
    }
  }
  for (const code of splitLines(manifestForm.permissionsText)) {
    if (/\s/.test(code)) return `权限码不能包含空格：${code}`
  }
  return ''
}

// 只读预览：便于核对最终写入的清单内容。
const manifestPreview = computed(() => JSON.stringify(buildManifest(), null, 2))

// 完整编辑：自建应用可改标识、入口路径与插件清单；
// 内置、官方与应用市场应用只开放基础信息，入口路径由应用包决定。
const canEditFull = computed(() => {
  const target = editorTarget.value
  if (!target) return true
  return target.editable === true
})

// 插件清单仅对自建应用开放；新建应用默认按自建应用创建。
const showManifest = computed(() => canEditFull.value)

// 内置应用与应用市场应用的版本号、作者由应用包维护，不允许在总后台修改。
const authorLocked = computed(() => {
  const target = editorTarget.value
  if (!target) return false
  return target.source === 'market' || target.source === 'builtin' || target.builtin === true
})

const versionLockHint = computed(() =>
  editorTarget.value?.source === 'market'
    ? '版本由应用市场安装包维护，不可修改。'
    : '版本由内置应用包维护，不可修改。',
)

const authorLockHint = computed(() =>
  editorTarget.value?.source === 'market'
    ? '作者由应用市场开发者信息维护，不可修改。'
    : '作者由内置应用包维护，不可修改。',
)

function openEditor(row?: AppView) {
  editorTarget.value = row || null
  Object.assign(editorForm, {
    code: row?.code || '',
    name: row?.name || '',
    icon: row?.icon || '',
    cover: row?.cover || '',
    category: row?.category || '',
    summary: row?.summary || '',
    description: row?.description || '',
    author: row?.author || '',
    version: row?.version || '1.0.0',
    entryPath: row?.entryPath || '',
  })
  // 编辑时回显已有清单到可视化表单。
  fillManifestForm(row?.manifest)
  manifestError.value = ''
  editorVisible.value = true
}

async function submitEditor() {
  if (editorSaving.value) return
  if (!editorForm.code.trim() || !editorForm.name.trim()) {
    ElMessage.warning('请填写应用标识与应用名称')
    return
  }
  const target = editorTarget.value
  let manifest: Record<string, unknown> = {}
  if (showManifest.value) {
    const message = validateManifestForm()
    if (message) {
      manifestError.value = message
      ElMessage.warning(message)
      return
    }
    manifestError.value = ''
    manifest = buildManifest()
  } else if (target?.manifest) {
    // 非可编辑应用不会展示清单区域，保存时原样带回避免覆盖。
    manifest = target.manifest
  }
  const payload: AppPayload = {
    ...editorForm,
    source: target?.source || 'private',
    status: target?.status || 'offline',
    wholesalePrice: target?.wholesalePrice ?? 0,
    price: target?.price ?? 0,
    settingsSchema: target?.settingsSchema || [],
    manifest,
  }
  editorSaving.value = true
  try {
    await appApi.save(payload, target?.id)
    ElMessage.success(target ? '应用已更新' : '应用已创建')
    editorVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    editorSaving.value = false
  }
}

const importVisible = ref(false)
const importFile = ref<File | null>(null)
const importing = ref(false)

function openImport() {
  importFile.value = null
  importVisible.value = true
}

function onPackageFile(file: { raw?: File }) {
  importFile.value = file.raw ?? null
}

async function submitImport() {
  if (!importFile.value) {
    ElMessage.warning('请选择 zip 应用包')
    return
  }
  importing.value = true
  try {
    const res = await appApi.importZip(importFile.value)
    ElMessage.success(res.action === 'created' ? '应用已导入' : '应用已升级')
    importVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '导入失败')
  } finally {
    importing.value = false
  }
}

async function savePrice() {
  const row = priceTarget.value
  if (!row) return
  submitting.value = true
  try {
    await appApi.save(
      {
        code: row.code,
        name: row.name,
        icon: row.icon,
        category: row.category,
        source: row.source,
        summary: row.summary,
        description: row.description,
        author: row.author,
        version: row.version,
        status: row.status,
        wholesalePrice: row.wholesalePrice,
        price: Number(priceValue.value) || 0,
        entryPath: row.entryPath,
        entitled: row.entitled,
        entitleReason: row.entitleReason,
        settingsSchema: row.settingsSchema,
        manifest: row.manifest,
      },
      row.id,
    )
    ElMessage.success('零售价已保存')
    priceDialog.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    submitting.value = false
  }
}

async function toggleStatus(row: AppView) {
  const next = row.status === 'published' ? 'offline' : 'published'
  if (next === 'published' && !row.licensed) {
    ElMessage.warning('平台尚未获得该应用授权，请先在应用商城购买')
    return
  }
  try {
    await ElMessageBox.confirm(
      next === 'published'
        ? `确认上架应用「${row.name}」？上架后站点可安装并使用该应用。`
        : `确认下架应用「${row.name}」？下架后站点将无法安装或启用该应用。`,
      next === 'published' ? '上架应用' : '下架应用',
      { type: 'warning' },
    )
    await appApi.save(
      {
        name: row.name,
        code: row.code,
        icon: row.icon,
        category: row.category,
        source: row.source,
        summary: row.summary,
        description: row.description,
        author: row.author,
        version: row.version,
        status: next,
        wholesalePrice: row.wholesalePrice,
        price: row.price,
        entryPath: row.entryPath,
        settingsSchema: row.settingsSchema,
        manifest: row.manifest,
      },
      row.id,
    )
    ElMessage.success(next === 'published' ? '已上架' : '已下架')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '操作失败')
  }
}

// 正在升级的应用 ID：升级涉及下载安装包，按钮需展示 loading 并避免重复提交。
const upgradingId = ref('')

// 升级应用：官方应用走目录升级，市场应用重新向市场拉取授权版安装包覆盖升级。
async function upgradeApp(row: AppView) {
  if (upgradingId.value) return
  const isMarket = row.source === 'market'
  const marketAppId = row.license?.marketAppId || ''
  if (isMarket && !marketAppId) {
    ElMessage.warning('缺少市场应用标识，请到应用市场重新安装授权版')
    return
  }
  try {
    await ElMessageBox.confirm(
      `确认将「${row.name}」从 ${row.version} 升级到 ${row.latestVersion}？`,
      '升级应用',
      { type: 'info' },
    )
    if (isMarket && !marketClient.getUserToken()) {
      ElMessage.warning('请先在应用市场登录市场账号后再升级')
      return
    }
    upgradingId.value = row.id
    if (isMarket) {
      const res = await appApi.installFromMarket({ appId: marketAppId }, marketClient.getUserToken())
      ElMessage.success(`已升级到 v${res.app?.version || row.latestVersion}`)
    } else {
      await appApi.upgrade(row.id)
      ElMessage.success('已升级到最新版本')
    }
    await load()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  } finally {
    upgradingId.value = ''
  }
}

// 检查市场应用最新版本：后端缓存 1 小时，页面打开只读缓存，手动检查强制刷新。
const checkingUpdates = ref(false)
async function checkUpdates(manual = false) {
  if (checkingUpdates.value) return
  checkingUpdates.value = true
  try {
    const res = await appApi.checkMarketUpdates(manual)
    if (res.refreshed) {
      await load()
      if (manual) ElMessage.success(`已检查更新，共 ${res.count} 个市场应用版本`)
    } else if (manual) {
      ElMessage.success('已是最新检查结果，无需重复获取')
    }
  } catch (err) {
    if (manual) ElMessage.error(err instanceof Error ? err.message : '检查更新失败')
  } finally {
    checkingUpdates.value = false
  }
}

// 删除 / 彻底卸载合并入口：点击后由弹窗选择处理方式。
const deleteDialog = reactive({
  visible: false,
  app: null as AppView | null,
  mode: 'remove' as 'remove' | 'purge',
  loading: false,
})

function openDelete(row: AppView) {
  deleteDialog.app = row
  deleteDialog.mode = 'remove'
  deleteDialog.visible = true
}

async function confirmDelete() {
  const row = deleteDialog.app
  if (!row) return
  deleteDialog.loading = true
  try {
    if (deleteDialog.mode === 'purge') {
      await appApi.purge(row.id)
      ElMessage.success('已彻底卸载')
    } else {
      await appApi.remove(row.id)
      ElMessage.success('已删除')
    }
    deleteDialog.visible = false
    await load()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  } finally {
    deleteDialog.loading = false
  }
}

// 版本历史：展示后端保存的版本快照，支持回滚到指定版本。
const versionVisible = ref(false)
const versionLoading = ref(false)
const versionTarget = ref<AppView | null>(null)
const versions = ref<AppVersion[]>([])
const expandedVersions = ref<string[]>([])
const rollbackingId = ref('')

function formatTime(value?: string) {
  if (!value) return '—'
  return new Date(value).toLocaleString('zh-CN', { hour12: false })
}

// 版本快照中的 manifest 以缩进 JSON 展示，便于核对运行配置。
function formatManifest(manifest?: Record<string, unknown>) {
  return JSON.stringify(manifest ?? {}, null, 2)
}

function openVersions(row: AppView) {
  versionTarget.value = row
  versions.value = []
  expandedVersions.value = []
  versionVisible.value = true
  void loadVersions(row.id)
}

async function loadVersions(appId: string) {
  versionLoading.value = true
  try {
    versions.value = await appApi.versions(appId)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '版本加载失败')
  } finally {
    versionLoading.value = false
  }
}

// 回滚只覆盖版本内容、入口、清单与配置 schema，价格与授权保持不变。
async function rollbackVersion(version: AppVersion) {
  const target = versionTarget.value
  if (!target || rollbackingId.value) return
  try {
    await ElMessageBox.confirm(
      `确认将「${target.name}」回滚到版本 ${version.version}？回滚只覆盖版本内容、入口、清单与配置 schema，不影响价格与授权。`,
      '回滚版本',
      { type: 'warning' },
    )
  } catch {
    return
  }
  rollbackingId.value = version.id
  try {
    await appApi.rollbackVersion(target.id, version.id)
    ElMessage.success(`已回滚到版本 ${version.version}`)
    await Promise.all([loadVersions(target.id), load()])
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '回滚失败')
  } finally {
    rollbackingId.value = ''
  }
}

onMounted(() => {
  void load().then(() => {
    // 首屏先展示已有缓存，再按 1 小时缓存策略静默检查一次市场版本。
    void checkUpdates(false)
  })
})
</script>

<template>
  <div>
    <div class="toolbar">
      <div>
        <h2>应用列表</h2>
        <p class="sub">已开通与平台自建的应用；可设置站点零售价、上下架与导出，站点按授权自助安装。</p>
      </div>
      <div class="actions">
        <el-button :loading="checkingUpdates" @click="checkUpdates(true)">检查更新</el-button>
        <el-button @click="openImport">导入应用包</el-button>
        <el-button type="primary" @click="openEditor()">新增应用</el-button>
      </div>
    </div>

    <div class="filters">
      <el-input
        v-model="filters.keyword"
        placeholder="搜索名称 / 标识 / 简介"
        clearable
        style="width: 240px"
        @keyup.enter="search"
        @clear="search"
      />
      <el-select v-model="filters.category" placeholder="全部分类" clearable style="width: 150px" @change="search">
        <el-option v-for="item in categories" :key="item" :label="item" :value="item" />
      </el-select>
      <el-select v-model="filters.status" placeholder="全部状态" clearable style="width: 140px" @change="search">
        <el-option label="已上架" value="published" />
        <el-option label="已下架" value="offline" />
      </el-select>
      <el-button @click="search">查询</el-button>
      <span class="filters__count">共 {{ total }} 个应用</span>
    </div>

    <el-table v-loading="loading" :data="apps" stripe>
      <el-table-column label="应用" min-width="220">
        <template #default="{ row }">
          <div class="app-cell">
            <div class="icon">
              <img v-if="row.cover" :src="row.cover" class="icon__cover" alt="" />
              <img v-else-if="isImageIcon(row.icon)" :src="row.icon" class="icon__cover" alt="" />
              <el-icon v-else><component :is="row.icon || 'Grid'" /></el-icon>
            </div>
            <div>
              <div class="name">{{ row.name }}</div>
              <div class="muted">{{ row.code }}</div>
            </div>
          </div>
        </template>
      </el-table-column>
      <el-table-column prop="category" label="分类" width="100" />
      <el-table-column label="来源" width="100" align="center">
        <template #default="{ row }">
          <el-tag size="small" effect="plain" :type="sourceType(row.source)">{{ sourceLabel(row.source) }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="version" label="版本" width="90" align="center" />
      <el-table-column label="最新版本" width="150" align="center">
        <template #default="{ row }">
          <template v-if="row.latestVersion">
            <span class="latest-ver-wrap">
              <span :class="row.upgradable ? 'upgrade' : ''">{{ row.latestVersion }}</span>
              <el-tag v-if="row.upgradable" size="small" type="warning" effect="plain" class="upgrade-tag">
                可升级
              </el-tag>
            </span>
          </template>
          <span v-else class="muted">-</span>
        </template>
      </el-table-column>
      <el-table-column label="平台授权" width="110" align="center">
        <template #default="{ row }">
          <el-tag :type="row.licensed ? 'success' : 'info'" size="small" effect="plain">
            {{ row.licensed ? '已获得' : '未购买' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="采购价" width="100" align="center">
        <template #default="{ row }">
          <span class="muted">{{ row.wholesalePrice > 0 ? `¥${row.wholesalePrice}` : '免费' }}</span>
        </template>
      </el-table-column>
      <el-table-column label="零售价" width="110" align="center">
        <template #default="{ row }">
          <span>{{ row.price > 0 ? `¥${row.price}` : '免费' }}</span>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="100" align="center">
        <template #default="{ row }">
          <el-tag :type="row.status === 'published' ? 'success' : 'info'" size="small">
            {{ row.status === 'published' ? '已上架' : '已下架' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="安装" width="130" align="center">
        <template #default="{ row }">
          <span class="muted">
            {{ stats[row.id]?.installs || 0 }} 次 / 启用 {{ stats[row.id]?.enabled || 0 }}
          </span>
        </template>
      </el-table-column>
      <el-table-column prop="summary" label="简介" min-width="200" show-overflow-tooltip />
      <el-table-column label="操作" :width="isMobile ? 84 : 300" fixed="right" align="right">
        <template #default="{ row }">
          <TableActions
            :actions="[
              { key: 'edit', label: '编辑', onClick: () => openEditor(row) },
              { key: 'versions', label: '版本', onClick: () => openVersions(row) },
              {
                key: 'upgrade',
                label: upgradingId === row.id ? '升级中…' : '升级',
                type: 'primary',
                hidden: !row.upgradable,
                loading: upgradingId === row.id,
                disabled: !!upgradingId,
                onClick: () => upgradeApp(row),
              },
              { key: 'price', label: '设置零售价', onClick: () => openPrice(row) },
              { key: 'status', label: row.status === 'published' ? '下架' : '上架', onClick: () => toggleStatus(row) },
              {
                key: 'delete',
                label: '删除',
                type: 'danger',
                hidden:
                  row.status !== 'offline' ||
                  row.builtin ||
                  row.source === 'official',
                onClick: () => openDelete(row),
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
        :page-sizes="[10, 20, 50, 100]"
        layout="total, sizes, prev, pager, next"
        @current-change="load"
        @size-change="changePageSize"
      />
    </div>

    <el-dialog v-model="deleteDialog.visible" title="删除应用" width="460px">
      <p class="delete-target">应用「{{ deleteDialog.app?.name }}」请选择处理方式：</p>
      <el-radio-group v-model="deleteDialog.mode" class="delete-options">
        <div class="delete-option">
          <el-radio value="remove">仅删除</el-radio>
          <p>从当前平台移除应用展示记录，租户已安装的记录保留。</p>
        </div>
        <div class="delete-option">
          <el-radio value="purge">彻底卸载</el-radio>
          <p>停止插件进程，删除安装文件、平台授权与所有站点的安装/授权记录，不可恢复。</p>
        </div>
      </el-radio-group>
      <template #footer>
        <el-button @click="deleteDialog.visible = false">取消</el-button>
        <el-button type="danger" :loading="deleteDialog.loading" @click="confirmDelete">
          {{ deleteDialog.mode === 'purge' ? '彻底卸载' : '删除' }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="priceDialog" title="设置零售价" width="420px">
      <el-form label-width="110px">
        <el-form-item label="应用">
          <span>{{ priceTarget?.name }}</span>
        </el-form-item>
        <el-form-item label="零售价（元）">
          <el-input-number
            v-model="priceValue"
            :min="0"
            :precision="2"
            :step="10"
            style="width: 100%"
          />
        </el-form-item>
      </el-form>
      <p class="price-hint">零售价是站点向平台购买该应用的价格，0 表示免费。</p>
      <template #footer>
        <el-button @click="priceDialog = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="savePrice">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="editorVisible"
      :title="editorTarget ? `编辑应用 · ${editorTarget.name}` : '新增应用'"
      width="760px"
      destroy-on-close
    >
      <el-form label-position="top" @submit.prevent>
        <div class="form-section">
          <h4>基本信息</h4>
          <el-alert
            v-if="!canEditFull"
            type="info"
            :closable="false"
            show-icon
            class="manifest-tip"
          >
            内置 / 官方 / 应用市场应用由应用包维护，仅可编辑名称、图标、封面、分类、简介等基础信息，应用标识、入口路径、插件清单与配置项不可修改；内置应用与应用市场应用的版本号、作者由应用包维护，不可修改。
          </el-alert>
          <div class="form-grid">
            <el-form-item label="应用标识" required>
              <el-input
                v-model="editorForm.code"
                placeholder="小写字母开头，如 my-plugin"
                maxlength="64"
                :disabled="!canEditFull"
              />
            </el-form-item>
            <el-form-item label="应用名称" required>
              <el-input v-model="editorForm.name" maxlength="64" />
            </el-form-item>
            <el-form-item label="图标">
              <IconPicker v-model="editorForm.icon" />
            </el-form-item>
            <el-form-item label="分类">
              <el-input v-model="editorForm.category" maxlength="32" />
            </el-form-item>
            <el-form-item label="版本">
              <el-input v-model="editorForm.version" placeholder="1.0.0" :disabled="authorLocked" />
              <div v-if="authorLocked" class="form-hint">{{ versionLockHint }}</div>
            </el-form-item>
            <el-form-item label="入口路径">
              <el-input
                v-model="editorForm.entryPath"
                placeholder="前端路由或 ESM 入口地址"
                :disabled="!canEditFull"
              />
              <div v-if="!canEditFull" class="form-hint">入口路径由应用包决定，不可修改。</div>
            </el-form-item>
            <el-form-item label="作者">
              <el-input v-model="editorForm.author" maxlength="64" :disabled="authorLocked" />
              <div v-if="authorLocked" class="form-hint">{{ authorLockHint }}</div>
            </el-form-item>
            <el-form-item label="简介">
              <el-input v-model="editorForm.summary" maxlength="120" />
            </el-form-item>
          </div>
          <el-form-item label="描述">
            <el-input v-model="editorForm.description" type="textarea" :rows="3" />
          </el-form-item>
          <el-form-item label="应用封面">
            <div class="cover-field">
              <MediaPicker v-model="editorForm.cover" />
              <div class="cover-actions">
                <el-button size="small" @click="openAiCover">AI 生成</el-button>
              </div>
              <div class="cover-hint">建议 750×420，支持 JPG / PNG / WebP / GIF，5MB 以内；AI 生成优先输出 GIF 动图，用于应用市场与应用卡片展示。</div>
            </div>
          </el-form-item>
        </div>

        <div v-if="showManifest" class="form-section">
          <h4>插件清单</h4>
          <el-alert type="info" :closable="false" show-icon class="manifest-tip">
            按表单填写即可，无需手写 JSON。纯前端应用只需填写前端模块入口；内部服务可填本机/内网地址；外部服务需公网可访问；宿主子进程由平台分配端口并托管启动。
          </el-alert>

          <el-form-item label="运行方式" required>
            <el-radio-group v-model="manifestForm.runtime">
              <el-radio-button value="none">纯前端</el-radio-button>
              <el-radio-button value="internal">内部服务</el-radio-button>
              <el-radio-button value="http">外部服务</el-radio-button>
              <el-radio-button value="process">宿主子进程</el-radio-button>
            </el-radio-group>
          </el-form-item>

          <el-form-item label="前端模块入口（entry）">
            <el-input v-model="manifestForm.entry" placeholder="https://…/entry.js 或 /plugin.js" />
          </el-form-item>

          <template v-if="manifestForm.runtime !== 'none'">
            <el-form-item
              v-if="manifestForm.runtime !== 'process'"
              label="服务地址（baseUrl）"
              required
            >
              <el-input v-model="manifestForm.baseUrl" placeholder="https://drama.example.com" />
              <div v-if="manifestForm.runtime === 'internal'" class="form-hint">
                内部服务允许填写 127.0.0.1、内网 IP 或内网域名，需保证平台服务可直接访问。
              </div>
            </el-form-item>
            <el-alert
              v-else
              type="success"
              :closable="false"
              show-icon
              class="manifest-tip"
            >
              子进程由平台托管：端口自动分配并注入环境变量 PORT / CS_PLUGIN_PORT，无需填写服务地址。
            </el-alert>
            <div class="manifest-grid">
              <el-form-item label="健康检查路径">
                <el-input v-model="manifestForm.healthPath" placeholder="/healthz" />
              </el-form-item>
              <el-form-item label="请求超时（秒）">
                <el-input-number
                  v-model="manifestForm.timeoutSeconds"
                  :min="1"
                  :max="600"
                  controls-position="right"
                />
              </el-form-item>
            </div>
          </template>

          <template v-if="manifestForm.runtime === 'process'">
            <el-form-item label="启动命令（command）" required>
              <el-input v-model="manifestForm.command" placeholder="如 node server.js" />
            </el-form-item>
            <el-form-item label="启动参数（每行一个）">
              <el-input
                v-model="manifestForm.argsText"
                type="textarea"
                :rows="3"
                placeholder="--port&#10;8080"
              />
            </el-form-item>
          </template>

          <el-form-item label="菜单（menus）">
            <div class="manifest-table">
              <el-table :data="manifestForm.menus" size="small" border empty-text="暂未添加菜单">
                <el-table-column label="标识" min-width="110">
                  <template #default="{ row }">
                    <el-input v-model="row.key" size="small" placeholder="home" />
                  </template>
                </el-table-column>
                <el-table-column label="标题" min-width="110">
                  <template #default="{ row }">
                    <el-input v-model="row.title" size="small" placeholder="剧场" />
                  </template>
                </el-table-column>
                <el-table-column label="路径" min-width="130">
                  <template #default="{ row }">
                    <el-input v-model="row.path" size="small" placeholder="/drama" />
                  </template>
                </el-table-column>
                <el-table-column label="图标" min-width="100">
                  <template #default="{ row }">
                    <IconPicker v-model="row.icon" />
                  </template>
                </el-table-column>
                <el-table-column label="权限码" min-width="150">
                  <template #default="{ row }">
                    <el-input v-model="row.permission" size="small" placeholder="admin:drama:manage" />
                  </template>
                </el-table-column>
                <el-table-column label="操作" width="70" fixed="right">
                  <template #default="{ $index }">
                    <el-button link type="danger" size="small" @click="removeMenuRow($index)">删除</el-button>
                  </template>
                </el-table-column>
              </el-table>
              <el-button size="small" class="manifest-add" @click="addMenuRow">新增菜单</el-button>
            </div>
          </el-form-item>

          <div class="manifest-grid">
            <el-form-item label="页面插槽（每行一个）">
              <el-input
                v-model="manifestForm.slotsText"
                type="textarea"
                :rows="3"
                placeholder="site.home.bottom"
              />
            </el-form-item>
            <el-form-item label="权限码（每行一个）">
              <el-input
                v-model="manifestForm.permissionsText"
                type="textarea"
                :rows="3"
                placeholder="admin:drama:manage"
              />
            </el-form-item>
          </div>

          <el-form-item label="装修物料（materials）">
            <div class="manifest-table">
              <el-table :data="manifestForm.materials" size="small" border empty-text="暂未添加物料">
                <el-table-column label="类型" min-width="140">
                  <template #default="{ row }">
                    <el-input v-model="row.type" size="small" placeholder="drama-list" />
                  </template>
                </el-table-column>
                <el-table-column label="名称" min-width="140">
                  <template #default="{ row }">
                    <el-input v-model="row.label" size="small" placeholder="短剧列表" />
                  </template>
                </el-table-column>
                <el-table-column label="分组" min-width="120">
                  <template #default="{ row }">
                    <el-input v-model="row.group" size="small" placeholder="插件" />
                  </template>
                </el-table-column>
                <el-table-column label="操作" width="70" fixed="right">
                  <template #default="{ $index }">
                    <el-button link type="danger" size="small" @click="removeMaterialRow($index)">删除</el-button>
                  </template>
                </el-table-column>
              </el-table>
              <el-button size="small" class="manifest-add" @click="addMaterialRow">新增物料</el-button>
            </div>
          </el-form-item>

          <el-form-item label="每日调用额度（dailyQuota）">
            <el-input-number v-model="manifestForm.dailyQuota" :min="0" controls-position="right" />
            <span class="form-hint manifest-inline-hint">0 表示不限制</span>
          </el-form-item>

          <el-alert
            v-if="manifestError"
            type="error"
            :closable="false"
            show-icon
            class="manifest-error"
            :title="manifestError"
          />

          <el-collapse class="manifest-preview-toggle">
            <el-collapse-item title="查看生成的清单（只读）" name="preview">
              <pre class="manifest-json">{{ manifestPreview }}</pre>
            </el-collapse-item>
          </el-collapse>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="editorVisible = false">取消</el-button>
        <el-button type="primary" :loading="editorSaving" @click="submitEditor">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="importVisible" title="导入应用包" width="560px">
      <p class="import-hint">
        支持 zip 插件包：包内需包含 manifest.json（声明 code / name / version 与运行时），
        其余文件（子进程二进制、module.mjs、module.css）会解压到存储目录；同 code 应用将按包内版本升级。
      </p>
      <el-upload
        drag
        :auto-upload="false"
        :show-file-list="true"
        :limit="1"
        accept=".zip"
        :on-change="onPackageFile"
      >
        <div class="el-upload__text">将 zip 包拖到此处，或<em>点击选择</em></div>
      </el-upload>
      <template #footer>
        <el-button @click="importVisible = false">取消</el-button>
        <el-button type="primary" :loading="importing" @click="submitImport">导入</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="aiDialog" title="AI 生成应用封面" width="560px" append-to-body>
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="画面描述">
          <el-input
            v-model="aiPrompt"
            type="textarea"
            :rows="4"
            maxlength="500"
            show-word-limit
            placeholder="描述画面主体、风格与构图，例如：电商工具应用封面，蓝紫渐变背景，扁平插画风格"
          />
        </el-form-item>
        <el-form-item label="生成方式">
          <el-radio-group v-model="aiAnimated">
            <el-radio-button :value="true">动图 GIF</el-radio-button>
            <el-radio-button :value="false">静态图</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="!aiAnimated" label="画面比例">
          <el-radio-group v-model="aiSize">
            <el-radio-button value="1024x1024">1:1 方形</el-radio-button>
            <el-radio-button value="1536x864">16:9 横版</el-radio-button>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <div class="ai-cover-preview">
        <img v-if="aiPreview" :src="aiPreview" alt="" />
        <div v-else class="ai-cover-empty">
          {{ aiRunning ? '正在生成，通常需要几十秒…' : '生成结果会显示在这里' }}
        </div>
      </div>
      <p class="ai-cover-tip">
        {{ aiAnimated
          ? '动图使用 gpt-image-2.6-flare 生成，尺寸由模型决定；未配置该模型时自动改用其他模型生成静态图。'
          : '静态图使用默认图像模型，按所选比例生成。' }}
      </p>
      <p v-if="aiError" class="ai-cover-error">{{ aiError }}</p>
      <template #footer>
        <el-button @click="aiDialog = false">取消</el-button>
        <el-button :disabled="!aiPreview" @click="applyAiCover">使用这张</el-button>
        <el-button type="primary" :loading="aiRunning" @click="generateCover">
          {{ aiPreview ? '重新生成' : '开始生成' }}
        </el-button>
      </template>
    </el-dialog>

    <el-drawer
      v-model="versionVisible"
      :title="`版本历史 · ${versionTarget?.name || ''}`"
      :size="isMobile ? '100%' : '560px'"
    >
      <div v-loading="versionLoading" class="version-panel">
        <el-empty v-if="!versionLoading && !versions.length" description="暂无版本记录" />
        <div v-for="item in versions" :key="item.id" class="version-item">
          <div class="version-head">
            <div class="version-main">
              <el-tag size="small" effect="plain">{{ item.version }}</el-tag>
              <span class="muted">{{ formatTime(item.createdAt) }}</span>
            </div>
            <el-button
              link
              type="primary"
              :loading="rollbackingId === item.id"
              :disabled="!!rollbackingId && rollbackingId !== item.id"
              @click="rollbackVersion(item)"
            >
              回滚到此版本
            </el-button>
          </div>
          <div class="version-entry">
            <span class="muted">入口路径</span>
            <span class="entry">{{ item.entryPath || '—' }}</span>
          </div>
          <el-collapse v-model="expandedVersions">
            <el-collapse-item :name="item.id" :title="'插件清单（manifest）'">
              <pre class="manifest-json">{{ formatManifest(item.manifest) }}</pre>
            </el-collapse-item>
          </el-collapse>
        </div>
      </div>
    </el-drawer>
  </div>
</template>

<style scoped>
.toolbar {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  margin-bottom: 16px;
}
.toolbar h2 {
  margin: 0 0 4px;
  font-size: 18px;
}
.sub {
  margin: 0;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
.actions {
  display: flex;
  gap: 8px;
}
.filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  margin-bottom: 12px;
}
.filters__count {
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}
.import-hint {
  margin: 0 0 12px;
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}
.price-hint {
  margin: 0;
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}
.delete-target {
  margin: 0 0 12px;
  font-size: 13px;
}
.delete-options {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 12px;
}
.delete-option p {
  margin: 2px 0 0 24px;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}
.app-cell {
  display: flex;
  align-items: center;
  gap: 10px;
}
.icon {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  background: var(--el-fill-color-light);
  font-size: 18px;
  overflow: hidden;
}
.icon__cover {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.cover-field {
  width: 100%;
  max-width: 360px;
}
.cover-actions {
  margin-top: 8px;
}
.ai-cover-preview {
  display: flex;
  align-items: center;
  justify-content: center;
  aspect-ratio: 16 / 9;
  border: 1px dashed var(--el-border-color);
  border-radius: 8px;
  overflow: hidden;
  background: var(--el-fill-color-lighter);
}
.ai-cover-preview img {
  width: 100%;
  height: 100%;
  object-fit: contain;
}
.ai-cover-empty {
  padding: 24px;
  text-align: center;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.ai-cover-error {
  margin: 10px 0 0;
  font-size: 13px;
  color: var(--el-color-danger);
}
.ai-cover-tip {
  margin: 10px 0 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}
.cover-hint {
  margin-top: 6px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
  line-height: 1.5;
}
.name {
  font-weight: 600;
}
.muted {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.upgrade {
  color: var(--el-color-warning);
  font-weight: 600;
}
.latest-ver-wrap {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}
.upgrade-tag {
  position: absolute;
  top: 0;
  right: -40px;
  margin-left: 0;
  transform: scale(0.72);
  transform-origin: top right;
  white-space: nowrap;
  pointer-events: none;
}
.form-section + .form-section {
  margin-top: 6px;
  padding-top: 10px;
  border-top: 1px dashed var(--el-border-color);
}
.form-section h4 {
  margin: 4px 0 10px;
  font-size: 13px;
  color: var(--el-text-color-regular);
}
.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}
.form-hint {
  font-size: 11px;
  color: var(--el-text-color-secondary);
}
.manifest-tip {
  margin-bottom: 12px;
}
/* 插件清单可视化表单：两列布局，小屏自动单列。 */
.manifest-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}
.manifest-table {
  width: 100%;
  overflow-x: auto;
}
.manifest-add {
  margin-top: 8px;
}
.manifest-inline-hint {
  margin-left: 8px;
}
.manifest-error {
  margin-bottom: 12px;
}
.manifest-preview-toggle {
  margin-top: 4px;
}
.manifest-preview-toggle :deep(.el-collapse-item__content) {
  padding-bottom: 0;
}
.version-panel {
  min-height: 160px;
}
.version-item {
  padding: 12px 0;
  border-bottom: 1px dashed var(--el-border-color-lighter);
}
.version-item:last-child {
  border-bottom: none;
}
.version-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.version-main {
  display: flex;
  align-items: center;
  gap: 8px;
}
.version-entry {
  display: flex;
  gap: 8px;
  margin: 8px 0 4px;
  font-size: 12px;
}
.entry {
  word-break: break-all;
}
/* 版本清单同样使用等宽字体，保留原始换行。 */
.manifest-json {
  margin: 0;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--el-fill-color-light);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, 'Courier New', monospace;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
}
.version-item :deep(.el-collapse) {
  border-bottom: none;
}
@media (max-width: 720px) {
  .form-grid,
  .manifest-grid {
    grid-template-columns: 1fr;
  }
}
</style>
