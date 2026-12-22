<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import QRCode from 'qrcode'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import {
  appApi,
  marketClient,
  type AppView,
  type MarketApp,
  type MarketCategory,
  type MarketEdition,
  type MarketLegalDoc,
  type MarketLegalDocKey,
  type MarketOrder,
  type MarketPay,
  type MarketVersion,
  type MarketUser,
  getCachedMarketUser,
} from '@cs/api-sdk'
import { iconOf } from '../../components/icons'

const loading = ref(false)
const apps = ref<MarketApp[]>([])
const categories = ref<MarketCategory[]>([])
const activeCategory = ref('')
const keyword = ref('')
// 默认按最新排序：新上架的应用优先展示。
const sort = ref('new')
const page = ref(1)
const total = ref(0)
const shelfCount = ref(0)
const pageSize = 20

// 市场侧用户登录态（独立于本系统账号）
const marketUser = ref<MarketUser | null>(getCachedMarketUser())
const marketName = computed(() => marketUser.value?.nickname || marketUser.value?.email || '市场用户')
const marketInitial = computed(() => (marketName.value || 'M').slice(0, 1).toUpperCase())

const sortOptions = [
  { value: 'hot', label: '热门' },
  { value: 'new', label: '最新' },
  { value: 'rating', label: '评分' },
  { value: 'installs', label: '安装量' },
]

const channelLabels: Record<string, string> = {
  alipay: '支付宝',
  wechat: '微信支付',
  mock: '模拟支付',
}

/* ─── 登录 / 注册 ─────────────────────────────────────────────── */

const authDialog = reactive({
  visible: false,
  mode: 'login' as 'login' | 'register',
  loading: false,
  // 登录支持手机号或邮箱；注册通过 channel 选择其一。
  account: '',
  channel: 'email' as 'email' | 'phone',
  password: '',
  confirmPassword: '',
  code: '',
  agree: false,
  sending: false,
  debugCode: '',
  cooldown: 0,
})
let cooldownTimer: ReturnType<typeof setInterval> | undefined

function openAuth() {
  authDialog.mode = 'login'
  authDialog.account = ''
  authDialog.channel = 'email'
  authDialog.password = ''
  authDialog.confirmPassword = ''
  authDialog.code = ''
  authDialog.agree = false
  authDialog.debugCode = ''
  authDialog.visible = true
}

function switchAuth(mode: 'login' | 'register') {
  authDialog.mode = mode
  authDialog.code = ''
  authDialog.confirmPassword = ''
  authDialog.debugCode = ''
  if (mode === 'login') authDialog.agree = false
}

// 协议弹窗：正文来自官方应用市场 /api/legal/docs，首次打开按需加载并缓存。
const termsDialog = reactive({
  visible: false,
  kind: 'terms' as 'terms' | 'privacy' | 'purchase',
  title: '用户服务协议',
  loading: false,
  error: '',
  doc: null as MarketLegalDoc | null,
})

const termsTitles: Record<'terms' | 'privacy' | 'purchase', string> = {
  terms: '用户服务协议',
  privacy: '隐私政策',
  purchase: '应用购买协议',
}

const termsDocKeys: Record<'terms' | 'privacy' | 'purchase', MarketLegalDocKey> = {
  terms: 'user-agreement',
  privacy: 'privacy-policy',
  purchase: 'purchase-agreement',
}

// 官方协议内容按文档键缓存，避免重复请求。
const legalDocsCache = new Map<MarketLegalDocKey, MarketLegalDoc>()
// 一次请求返回全部协议，并发打开不同协议时复用同一个请求。
let legalDocsRequest: Promise<void> | null = null

async function loadLegalDoc(key: MarketLegalDocKey): Promise<MarketLegalDoc | null> {
  const cached = legalDocsCache.get(key)
  if (cached) return cached
  if (!legalDocsRequest) {
    legalDocsRequest = marketClient
      .legalDocs()
      .then((res) => {
        for (const [docKey, value] of Object.entries(res.docs || {})) {
          const doc = value?.zh || value?.en
          if (doc) legalDocsCache.set(docKey as MarketLegalDocKey, doc)
        }
      })
      .finally(() => {
        legalDocsRequest = null
      })
  }
  await legalDocsRequest
  return legalDocsCache.get(key) || null
}

async function openTerms(kind: 'terms' | 'privacy' | 'purchase') {
  const key = termsDocKeys[kind]
  termsDialog.kind = kind
  termsDialog.title = termsTitles[kind]
  termsDialog.doc = legalDocsCache.get(key) || null
  termsDialog.error = ''
  termsDialog.visible = true
  if (termsDialog.doc) return
  termsDialog.loading = true
  try {
    const doc = await loadLegalDoc(key)
    if (termsDialog.kind !== kind) return
    if (doc) termsDialog.doc = doc
    else termsDialog.error = '官方应用市场暂未提供该协议内容'
  } catch (err) {
    if (termsDialog.kind !== kind) return
    termsDialog.error = (err as Error)?.message || '协议加载失败，请稍后重试'
  } finally {
    if (termsDialog.kind === kind) termsDialog.loading = false
  }
}

function acceptTerms() {
  // 购买协议确认后直接勾选同意，减少用户重复操作。
  if (termsDialog.kind === 'purchase') {
    orderDialog.agree = true
  } else {
    authDialog.agree = true
  }
  termsDialog.visible = false
}

async function sendCode() {
  const isEmail = authDialog.channel === 'email'
  if (!authDialog.account) {
    ElMessage.warning(isEmail ? '请先填写邮箱' : '请先填写手机号')
    return
  }
  authDialog.sending = true
  try {
    const res = await marketClient.sendCode({
      channel: authDialog.channel,
      target: authDialog.account,
      purpose: 'register',
    })
    authDialog.debugCode = res.debug_code || ''
    if (res.delivered) ElMessage.success(isEmail ? '验证码已发送至邮箱' : '验证码已发送至手机')
    else if (res.debug_code) ElMessage.info(`验证码服务未配置，联调验证码：${res.debug_code}`)
    else ElMessage.warning('验证码已生成，但发送服务未配置')
    // 60 秒重发冷却
    authDialog.cooldown = 60
    if (cooldownTimer) clearInterval(cooldownTimer)
    cooldownTimer = setInterval(() => {
      authDialog.cooldown -= 1
      if (authDialog.cooldown <= 0) {
        clearInterval(cooldownTimer)
        cooldownTimer = undefined
      }
    }, 1000)
  } catch (err: any) {
    ElMessage.error(err?.message || '验证码发送失败')
  } finally {
    authDialog.sending = false
  }
}

async function submitAuth() {
  const isEmail = authDialog.channel === 'email'
  if (!authDialog.account || !authDialog.password) {
    ElMessage.warning(`请填写${authDialog.mode === 'login' ? '账号' : isEmail ? '邮箱' : '手机号'}与密码`)
    return
  }
  if (authDialog.mode === 'register') {
    if (authDialog.password.length < 6) {
      ElMessage.warning('密码至少 6 位')
      return
    }
    if (!authDialog.code) {
      ElMessage.warning(isEmail ? '请填写邮箱验证码' : '请填写短信验证码')
      return
    }
    if (authDialog.password !== authDialog.confirmPassword) {
      ElMessage.warning('两次输入的密码不一致')
      return
    }
    if (!authDialog.agree) {
      ElMessage.warning('请先阅读并同意用户服务协议与隐私政策')
      return
    }
  }
  authDialog.loading = true
  try {
    const res =
      authDialog.mode === 'register'
        ? await marketClient.register({
            ...(isEmail ? { email: authDialog.account } : { phone: authDialog.account }),
            code: authDialog.code,
            password: authDialog.password,
            agree_terms: authDialog.agree,
          })
        : await marketClient.login({ account: authDialog.account, password: authDialog.password })
    marketUser.value = res.user
    authDialog.visible = false
    ElMessage.success(authDialog.mode === 'register' ? '注册成功，已登录' : '登录成功')
  } catch (err: any) {
    ElMessage.error(err?.message || (authDialog.mode === 'register' ? '注册失败' : '登录失败'))
  } finally {
    authDialog.loading = false
  }
}

/* ─── 找回密码 ────────────────────────────────────────────────── */

const resetDialog = reactive({
  visible: false,
  channel: 'email' as 'email' | 'phone',
  account: '',
  code: '',
  password: '',
  confirmPassword: '',
  sending: false,
  loading: false,
  debugCode: '',
  cooldown: 0,
})
let resetCooldownTimer: ReturnType<typeof setInterval> | undefined

function openReset() {
  resetDialog.channel = authDialog.channel
  resetDialog.account = authDialog.account
  resetDialog.code = ''
  resetDialog.password = ''
  resetDialog.confirmPassword = ''
  resetDialog.debugCode = ''
  resetDialog.visible = true
  // 关闭登录弹窗，避免两个弹窗叠加。
  authDialog.visible = false
}

function backToLogin() {
  resetDialog.visible = false
  authDialog.mode = 'login'
  authDialog.account = resetDialog.account
  authDialog.password = ''
  authDialog.confirmPassword = ''
  authDialog.code = ''
  authDialog.debugCode = ''
  authDialog.visible = true
}

async function sendResetCode() {
  const isEmail = resetDialog.channel === 'email'
  if (!resetDialog.account) {
    ElMessage.warning(isEmail ? '请先填写邮箱' : '请先填写手机号')
    return
  }
  resetDialog.sending = true
  try {
    const res = await marketClient.sendCode({
      channel: resetDialog.channel,
      target: resetDialog.account,
      purpose: 'reset',
    })
    resetDialog.debugCode = res.debug_code || ''
    if (res.delivered) ElMessage.success(isEmail ? '验证码已发送至邮箱' : '验证码已发送至手机')
    else if (res.debug_code) ElMessage.info(`验证码服务未配置，联调验证码：${res.debug_code}`)
    else ElMessage.warning('验证码已生成，但发送服务未配置')
    resetDialog.cooldown = 60
    if (resetCooldownTimer) clearInterval(resetCooldownTimer)
    resetCooldownTimer = setInterval(() => {
      resetDialog.cooldown -= 1
      if (resetDialog.cooldown <= 0) {
        clearInterval(resetCooldownTimer)
        resetCooldownTimer = undefined
      }
    }, 1000)
  } catch (err: any) {
    ElMessage.error(err?.message || '验证码发送失败')
  } finally {
    resetDialog.sending = false
  }
}

async function submitReset() {
  if (!resetDialog.account || !resetDialog.code || !resetDialog.password) {
    ElMessage.warning('请填写账号、验证码与新密码')
    return
  }
  if (resetDialog.password.length < 6) {
    ElMessage.warning('新密码至少 6 位')
    return
  }
  if (resetDialog.password !== resetDialog.confirmPassword) {
    ElMessage.warning('两次输入的新密码不一致')
    return
  }
  resetDialog.loading = true
  try {
    await marketClient.resetPassword({
      channel: resetDialog.channel,
      account: resetDialog.account,
      code: resetDialog.code,
      password: resetDialog.password,
    })
    ElMessage.success('密码已重置，请使用新密码登录')
    backToLogin()
  } catch (err: any) {
    ElMessage.error(err?.message || '重置密码失败')
  } finally {
    resetDialog.loading = false
  }
}

function logoutMarket() {
  marketClient.logout()
  marketUser.value = null
  ElMessage.success('已退出应用市场')
}

/* ─── 列表 / 详情 ─────────────────────────────────────────────── */

const detailDialog = reactive({
  visible: false,
  app: null as MarketApp | null,
  versions: [] as MarketVersion[],
  loading: false,
})

// 安装需要下载并解压版本包，耗时较长，按钮需展示 loading 并防止重复点击。
const installing = ref(false)

// 本框架已安装的应用列表，用于判断市场应用是否已安装及是否需要更新。
const localApps = ref<AppView[]>([])

function compareVersion(a?: string, b?: string): number {
  const parse = (v?: string) =>
    String(v || '')
      .replace(/^v/i, '')
      .split(/[._-]/)
      .map((item) => parseInt(item, 10) || 0)
  const left = parse(a)
  const right = parse(b)
  const len = Math.max(left.length, right.length)
  for (let i = 0; i < len; i++) {
    const diff = (left[i] || 0) - (right[i] || 0)
    if (diff !== 0) return diff > 0 ? 1 : -1
  }
  return 0
}

function findLocalApp(app: MarketApp): AppView | undefined {
  const byLicense = localApps.value.find((item) => item.license?.marketAppId === app.id)
  if (byLicense) return byLicense
  const marketCode = String((app as any).code || (app as any).app_code || '').trim()
  const marketApps = localApps.value.filter((item) => item.source === 'market')
  if (marketCode) {
    const byCode = marketApps.find((item) => item.code === marketCode)
    if (byCode) return byCode
  }
  return marketApps.find((item) => item.name === app.name || item.name === (app as any).name_en)
}

function hasUpdate(app: MarketApp | null | undefined): boolean {
  if (!app) return false
  const local = findLocalApp(app)
  return !!local && compareVersion(app.version, local.version) > 0
}

function isInstalled(app: MarketApp | null | undefined): boolean {
  if (!app) return false
  return !!findLocalApp(app)
}

// 详情页展示已安装版本；市场有更高版本时附带可更新提示。
function installedSummary(app: MarketApp | null | undefined): string {
  if (!app) return ''
  const local = findLocalApp(app)
  if (!local) return ''
  return hasUpdate(app)
    ? `已安装 v${local.version}，可更新到 v${app.version}`
    : `已安装 v${local.version}`
}

async function loadLocalApps() {
  try {
    localApps.value = await appApi.list()
  } catch {
    // 本地应用列表加载失败不影响市场浏览，仅不显示更新状态。
  }
}

function rememberLocalApp(app?: AppView) {
  if (!app) return
  const idx = localApps.value.findIndex((item) => item.id === app.id)
  if (idx >= 0) localApps.value.splice(idx, 1, app)
  else localApps.value.push(app)
}

// 应用介绍为 Markdown：解析后统一消毒，避免开发者提交的文案注入脚本。
const detailIntroHtml = computed(() => {
  const raw = (detailDialog.app?.long_desc || detailDialog.app?.description || '').trim()
  if (!raw) return '<p>开发者暂未填写详细介绍。</p>'
  const html = marked.parse(raw, { async: false, gfm: true, breaks: true }) as string
  return DOMPurify.sanitize(html)
})

async function loadCategories() {
  try {
    const res = await marketClient.categories()
    categories.value = res.categories
  } catch {
    categories.value = []
  }
}

async function loadApps() {
  loading.value = true
  try {
    const res = await marketClient.apps({
      category: activeCategory.value || undefined,
      keyword: keyword.value.trim() || undefined,
      sort: sort.value,
      page: page.value,
      limit: pageSize,
    })
    apps.value = res.apps
    total.value = res.total
    if (!activeCategory.value && !keyword.value.trim()) shelfCount.value = res.total
  } catch (err: any) {
    ElMessage.error(err?.message || '加载应用市场失败')
  } finally {
    loading.value = false
  }
}

function onSearch() {
  page.value = 1
  void loadApps()
}

function pickCategory(key: string) {
  activeCategory.value = key
  page.value = 1
  void loadApps()
}

function pickSort(value: string) {
  sort.value = value
  onSearch()
}

// 应用图标既支持图片地址，也支持 emoji / 文本图标。
function isImageIcon(icon?: string): boolean {
  return !!icon && /^(https?:|\/|data:|\.\/|\.\.\/)/.test(icon)
}

// 开发者中心可选择内置图标，格式为 builtin:Star，由平台图标库渲染。
function builtinIcon(icon?: string) {
  if (!icon || !icon.startsWith('builtin:')) return null
  return iconOf(icon.slice(8))
}

function openDetail(app: MarketApp) {
  detailDialog.app = app
  detailDialog.versions = []
  detailDialog.visible = true
  detailDialog.loading = true
  void marketClient
    .versions(app.id)
    .then((r) => {
      detailDialog.versions = r.versions
    })
    .catch((err: any) => ElMessage.warning(err?.message || '版本列表加载失败'))
    .finally(() => (detailDialog.loading = false))
}

function money(value?: number | string | null): string {
  return `¥${Number(value || 0).toFixed(2)}`
}

// 统一价格文案：0 元显示“免费”，避免出现 ¥0.00。
function priceText(value?: number | string | null): string {
  return Number(value || 0) > 0 ? money(value) : '免费'
}

function installText(value?: number): string {
  return value ? value.toLocaleString() : '0'
}

/* ─── 下单 / 支付 ─────────────────────────────────────────────── */

const orderDialog = reactive({
  visible: false,
  app: null as MarketApp | null,
  edition: 'license' as MarketEdition,
  channel: '',
  agree: false,
  loading: false,
  methods: [] as string[],
  mock: false,
  order: null as MarketOrder | null,
  pay: null as MarketPay | null,
  payQr: '',
  polling: false,
})
let pollTimer: ReturnType<typeof setInterval> | undefined

function editionPrice(app: MarketApp | null, edition: MarketEdition): number {
  if (!app) return 0
  return edition === 'source' ? Number(app.source_price || 0) : Number(app.price || 0)
}

function editionOriginalPrice(app: MarketApp | null, edition: MarketEdition): number {
  if (!app) return 0
  return edition === 'source'
    ? Number(app.source_original_price || 0)
    : Number(app.original_price || 0)
}

// 免费版本不走下单流程：直接安装授权版 / 下载源码包，确认订单里也不展示免费版本。
function isPaidEdition(app: MarketApp | null, edition: MarketEdition): boolean {
  return editionPrice(app, edition) > 0
}

function hasPaidEdition(app: MarketApp | null): boolean {
  if (!app) return false
  return Number(app.price || 0) > 0 || (Boolean(app.source_enabled) && Number(app.source_price || 0) > 0)
}

// 判断接口报错是否属于「未购买 / 未获取」：命中后直接弹出购买窗口，而不是展示错误提示。
function isPurchaseRequiredError(err: any): boolean {
  const status = Number(err?.status || 0)
  if (status === 402) return true
  const body = (err?.body || {}) as Record<string, unknown>
  const code = String(body.code || body.error_code || '').toLowerCase()
  if (/purchase|not[_-]?purchased|not[_-]?owned|payment[_-]?required|unpaid/.test(code)) return true
  return isPurchaseRequiredMessage(String(err?.message || ''))
}

function isPurchaseRequiredMessage(message: string): boolean {
  const text = message.trim()
  if (!text) return false
  if (/not\s*purchased|purchase\s*required|not\s*owned/i.test(text)) return true
  return /购买|未购|未拥有|未获得|未获取|未开通|需先下单|请先下单/.test(text)
}

function ensureLogin(): boolean {
  if (!marketUser.value) {
    openAuth()
    ElMessage.info('请先登录应用市场')
    return false
  }
  return true
}

async function openOrder(app: MarketApp | null, edition: MarketEdition = 'license') {
  if (!app) return
  if (!ensureLogin()) return
  // 免费版本无需下单：自动切到付费版本，两个版本都免费时不弹确认订单。
  if (!isPaidEdition(app, edition)) {
    edition = isPaidEdition(app, 'license') ? 'license' : 'source'
    if (!isPaidEdition(app, edition)) return
  }
  orderDialog.app = app
  orderDialog.edition = edition
  orderDialog.agree = false
  orderDialog.order = null
  orderDialog.pay = null
  orderDialog.payQr = ''
  orderDialog.channel = ''
  orderDialog.visible = true
  try {
    const res = await marketClient.paymentMethods()
    orderDialog.methods = res.methods
    orderDialog.mock = res.mock
    orderDialog.channel = res.methods.includes('alipay') ? 'alipay' : res.methods[0] || ''
  } catch {
    orderDialog.methods = ['alipay', 'wechat']
    orderDialog.mock = false
    orderDialog.channel = 'alipay'
  }
}

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = undefined
  }
  orderDialog.polling = false
}

// 市场返回的 qr_code 是支付串（如 weixin://...），支付宝则只返回收银台链接。
// 优先用支付串生成二维码，没有时用短链/收银台链接生成，用户可直接扫码打开支付页。
async function renderPayQr(pay: MarketPay | null) {
  const content = String(pay?.qr_code || pay?.short_url || pay?.pay_url || '').trim()
  orderDialog.payQr = ''
  if (!content) return
  if (/^data:image\//i.test(content)) {
    orderDialog.payQr = content
    return
  }
  try {
    orderDialog.payQr = await QRCode.toDataURL(content, { width: 240, margin: 1, errorCorrectionLevel: 'M' })
  } catch {
    orderDialog.payQr = ''
  }
}

async function submitOrder() {
  const app = orderDialog.app
  if (!app) return
  const edition = orderDialog.edition
  const amount = editionPrice(app, edition)
  if (amount > 0 && !orderDialog.agree) {
    ElMessage.warning('请先阅读并同意《应用购买协议》')
    return
  }
  orderDialog.loading = true
  try {
    const res = await marketClient.order({
      app_id: app.id,
      edition,
      channel: amount > 0 ? orderDialog.channel || undefined : undefined,
      agree_terms: amount > 0 ? orderDialog.agree : undefined,
    })
    orderDialog.order = res
    if (res.status === 'success') {
      // 免费 / 已购 / 模拟支付直接成功
      orderDialog.visible = false
      if (edition === 'source') {
        // 源码版不签发授权码，获取后到详情页下载源码包。
        ElMessage.success('源码版已获取，可在详情页下载源码包')
      } else {
        ElMessage.success(res.message || (res.already_owned ? '已拥有该版本' : '订单已完成'))
        await installNow(app, res.order_id)
      }
      return
    }
    if (res.pay) {
      orderDialog.pay = res.pay
      void renderPayQr(res.pay)
      startPolling(res.order_id, edition)
      ElMessage.info(res.pay.message || '请完成支付')
      return
    }
    ElMessage.warning(res.message || '订单状态未知，请稍后在订单中查看')
  } catch (err: any) {
    ElMessage.error(err?.message || '下单失败')
  } finally {
    orderDialog.loading = false
  }
}

function startPolling(orderId: string, edition: MarketEdition) {
  stopPolling()
  orderDialog.polling = true
  pollTimer = setInterval(async () => {
    try {
      const res = await marketClient.getOrder(orderId)
      orderDialog.order = res
      if (res.status === 'success') {
        stopPolling()
        orderDialog.visible = false
        if (edition === 'source') {
          ElMessage.success('支付成功，可在详情页下载源码包')
        } else {
          ElMessage.success('支付成功')
          if (orderDialog.app) await installNow(orderDialog.app, res.order_id)
        }
      } else if (res.status === 'closed' || res.status === 'failed') {
        stopPolling()
        ElMessage.warning(res.status === 'closed' ? '订单已关闭' : '支付发起失败')
      }
    } catch {
      // 轮询失败静默，下次继续
    }
  }, 3000)
}

function closeOrder() {
  stopPolling()
  orderDialog.visible = false
}

/* ─── 授权码 ──────────────────────────────────────────────────── */

const licenseDialog = reactive({
  visible: false,
  appName: '',
  licenseKey: '',
  trial: false,
  expiresAt: '',
  activated: false,
  deviceId: '',
  message: '',
})

async function installNow(app: MarketApp | null, orderId?: string, fromTrial = false) {
  if (!app || installing.value) return
  if (!ensureLogin()) return
  const userToken = marketClient.getUserToken()
  if (!userToken) {
    ElMessage.warning('请先登录应用市场')
    return
  }
  // 付费授权版未安装且非试用、非下单回调时，视为未购买，直接弹出购买窗口。
  if (!orderId && !fromTrial && Number(app.price || 0) > 0 && !isInstalled(app)) {
    void openOrder(app, 'license')
    return
  }
  const updating = hasUpdate(app)
  installing.value = true
  try {
    // 市场签发授权码后，由本框架后端下载版本包并解压安装到应用列表。
    const res = await appApi.installFromMarket({ appId: app.id, orderId: orderId || undefined }, userToken)
    const lic = res.license || {}
    licenseDialog.appName = lic.app_name || app.name
    licenseDialog.licenseKey = lic.license_key || ''
    licenseDialog.trial = Boolean(lic.trial ?? lic.license?.is_trial)
    licenseDialog.expiresAt = lic.trial_expires_at || lic.license?.expires_at || ''
    licenseDialog.activated = Boolean(lic.activated)
    licenseDialog.deviceId = lic.license?.device_id || ''
    licenseDialog.message = lic.message || ''
    licenseDialog.visible = true
    detailDialog.visible = false
    rememberLocalApp(res.app)
    const updated = updating || res.action === 'updated' || res.action === 'upgraded'
    ElMessage.success(
      updated
        ? `更新成功，已更新到 v${res.app?.version || app.version}`
        : '安装成功，应用已添加到应用列表',
    )
  } catch (err: any) {
    // 未购买付费应用时直接弹出购买窗口，不再停留在安装失败提示。
    if (isPurchaseRequiredError(err)) {
      void openOrder(app, 'license')
      return
    }
    ElMessage.error(err?.message || '安装失败')
  } finally {
    installing.value = false
  }
}

async function viewLicense(app: MarketApp | null) {
  if (!app) return
  if (!ensureLogin()) return
  try {
    const res = await marketClient.license(app.id)
    licenseDialog.appName = res.license?.app_name || app.name
    licenseDialog.licenseKey = res.license?.license_key || ''
    licenseDialog.trial = Boolean(res.trial ?? res.license?.is_trial)
    licenseDialog.expiresAt = res.trial_expires_at || res.license?.expires_at || ''
    licenseDialog.activated = Boolean(res.license?.device_id)
    licenseDialog.deviceId = res.license?.device_id || ''
    licenseDialog.message = res.license?.is_trial ? '当前为试用授权' : '当前为正式授权'
    licenseDialog.visible = true
  } catch (err: any) {
    ElMessage.error(err?.message || '授权码读取失败')
  }
}

async function copyLicense() {
  try {
    await navigator.clipboard.writeText(licenseDialog.licenseKey)
    ElMessage.success('授权码已复制')
  } catch {
    ElMessage.warning('复制失败，请手动选择复制')
  }
}

/* ─── 试用 / 下载 ─────────────────────────────────────────────── */

async function startTrial(app: MarketApp | null) {
  if (!app) return
  if (!ensureLogin()) return
  try {
    const res = await marketClient.trial(app.id)
    ElMessage.success(res.message || `试用已开启，到期时间 ${res.expires_at}`)
    try {
      await ElMessageBox.confirm(`试用已开启至 ${res.expires_at}（剩余 ${res.remaining_days} 天），是否立即安装并获取试用授权码？`, '试用已开启', {
        confirmButtonText: '立即安装',
        cancelButtonText: '稍后',
        type: 'success',
      })
      await installNow(app, undefined, true)
    } catch {
      // 用户取消安装
    }
  } catch (err: any) {
    ElMessage.error(err?.message || '领取试用失败')
  }
}

async function downloadSource(app: MarketApp | null) {
  if (!app) return
  if (!ensureLogin()) return
  try {
    const res = await marketClient.sourceDownload(app.id, 'source')
    if (!res.download_url) {
      if (isPurchaseRequiredMessage(String(res.message || ''))) {
        void openOrder(app, 'source')
        return
      }
      ElMessage.info(res.message || '开发者暂未上传源码包')
      return
    }
    const url = new URL(res.download_url, window.location.origin)
    // 市场受控下载链接与签发用户绑定，需经平台代理携带市场登录态获取，直接打开会被拒绝。
    if (url.pathname.startsWith('/api/download/')) {
      const blob = await marketClient.downloadBlob(url.pathname + url.search)
      const href = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = href
      link.download = res.file_name || `${app.name}-源码包.zip`
      document.body.appendChild(link)
      link.click()
      link.remove()
      // 延迟释放，避免部分浏览器在开始下载前就回收链接
      setTimeout(() => URL.revokeObjectURL(href), 10_000)
    } else {
      window.open(res.download_url, '_blank')
    }
    ElMessage.success('已开始下载源码包')
  } catch (err: any) {
    // 未购买源码版时直接弹出购买窗口。
    if (isPurchaseRequiredError(err)) {
      void openOrder(app, 'source')
      return
    }
    ElMessage.error(err?.message || '下载失败')
  }
}

onMounted(async () => {
  // 预取官方协议，避免首次点击协议链接时等待加载。
  void loadLegalDoc('user-agreement').catch(() => {})
  if (marketUser.value) {
    try {
      marketUser.value = await marketClient.me()
    } catch (err: any) {
      // 仅在登录态失效时清除缓存，网络抖动不应把用户踢下线。
      if (err?.status === 401) {
        marketClient.logout()
        marketUser.value = null
      }
    }
  }
  await Promise.all([loadCategories(), loadApps(), loadLocalApps()])
})

onBeforeUnmount(() => {
  stopPolling()
  if (cooldownTimer) clearInterval(cooldownTimer)
  if (resetCooldownTimer) clearInterval(resetCooldownTimer)
})
</script>
<template>
  <div class="market-page">
    <div class="toolbar">
      <div>
        <h2>应用市场</h2>
        <p class="sub">浏览、试用与购买官方应用，购买后一键安装到当前平台。</p>
      </div>
      <div class="toolbar-actions">
        <el-input
          v-model="keyword"
          class="search"
          placeholder="搜索应用、能力或开发者"
          clearable
          @keyup.enter="onSearch"
          @clear="onSearch"
        >
          <template #prefix>
            <el-icon><Search /></el-icon>
          </template>
        </el-input>
        <el-button @click="onSearch">搜索</el-button>
        <div v-if="marketUser" class="market-user">
          <el-avatar :size="28">{{ marketInitial }}</el-avatar>
          <span class="market-user-name">{{ marketName }}</span>
          <el-button link type="primary" @click="logoutMarket">退出</el-button>
        </div>
        <el-button v-else type="primary" @click="openAuth">登录</el-button>
      </div>
    </div>

    <div class="filter-bar">
      <div class="cat-tabs">
        <button
          type="button"
          class="cat-tab"
          :class="{ active: !activeCategory }"
          @click="pickCategory('')"
        >
          全部
        </button>
        <button
          v-for="c in categories"
          :key="c.key"
          type="button"
          class="cat-tab"
          :class="{ active: activeCategory === c.key }"
          @click="pickCategory(c.key)"
        >
          {{ c.name }}
        </button>
      </div>
      <div class="filter-right">
        <span class="filter-count">共 {{ total }} 个应用</span>
        <el-select v-model="sort" size="small" class="sort-select" @change="pickSort">
          <el-option v-for="s in sortOptions" :key="s.value" :label="s.label" :value="s.value" />
        </el-select>
      </div>
    </div>

    <div v-loading="loading" class="app-grid">
      <div v-for="app in apps" :key="app.id" class="app-card" @click="openDetail(app)">
        <div class="app-head">
          <div class="app-icon">
            <img v-if="isImageIcon(app.icon)" :src="app.icon" :alt="app.name" />
            <el-icon v-else-if="builtinIcon(app.icon)" :size="20"><component :is="builtinIcon(app.icon)" /></el-icon>
            <span v-else-if="app.icon" class="emoji">{{ app.icon }}</span>
            <el-icon v-else :size="20"><Grid /></el-icon>
          </div>
          <div class="app-title">
            <div class="app-name-row">
              <span class="app-name">{{ app.name }}</span>
              <el-tag v-if="app.is_hot" size="small" type="danger" effect="plain">热门</el-tag>
              <el-tag v-else-if="app.is_new" size="small" type="success" effect="plain">新品</el-tag>
              <el-tag v-if="hasUpdate(app)" size="small" type="warning" effect="plain">可更新</el-tag>
              <el-tag v-else-if="isInstalled(app)" size="small" type="success" effect="plain">已安装</el-tag>
            </div>
            <div class="app-dev">{{ app.developer || app.developer_name || '未知开发者' }}</div>
          </div>
        </div>

        <p class="app-summary">{{ app.description || '暂无简介' }}</p>

        <div class="app-tags">
          <el-tag v-for="t in (app.tags || []).slice(0, 3)" :key="t" size="small" type="info" effect="plain">
            {{ t }}
          </el-tag>
          <el-tag v-if="app.trial_enabled" size="small" type="warning" effect="plain">
            试用 {{ app.trial_days }} 天
          </el-tag>
        </div>

        <div class="app-foot">
          <div class="app-meta">
            <span>v{{ app.version }}</span>
            <span v-if="app.rating">★ {{ app.rating }}</span>
            <span v-if="app.installs">{{ installText(app.installs) }} 次安装</span>
          </div>
          <span class="app-price" :class="{ free: !app.price }">
            {{ app.price > 0 ? money(app.price) : '免费' }}
          </span>
        </div>
      </div>

      <el-empty v-if="!loading && !apps.length" class="empty" description="没有找到符合条件的应用">
        <el-button @click="activeCategory = ''; keyword = ''; onSearch()">清除筛选</el-button>
      </el-empty>
    </div>

    <div v-if="total > pageSize" class="pager">
      <el-pagination
        background
        layout="prev, pager, next"
        :total="total"
        :page-size="pageSize"
        :current-page="page"
        @current-change="page = $event; loadApps()"
      />
    </div>

    <!-- 登录 / 注册 -->
    <el-dialog
      v-model="authDialog.visible"
      class="market-auth-dialog"
      :title="authDialog.mode === 'login' ? '登录应用市场' : '注册市场账号'"
      width="420px"
      align-center
      append-to-body
    >
      <div class="auth-body">
        <template v-if="authDialog.mode === 'login'">
          <el-input
            v-model="authDialog.account"
            size="large"
            placeholder="手机号 / 邮箱"
            autocomplete="username"
          />
        </template>
        <template v-else>
          <div class="field-head">
            <span class="field-label">注册账号</span>
            <el-radio-group v-model="authDialog.channel" size="small">
              <el-radio-button value="email">邮箱</el-radio-button>
              <el-radio-button value="phone">手机号</el-radio-button>
            </el-radio-group>
          </div>
          <el-input
            v-model="authDialog.account"
            size="large"
            :placeholder="authDialog.channel === 'email' ? '请输入邮箱' : '请输入手机号'"
            :autocomplete="authDialog.channel === 'email' ? 'email' : 'tel'"
          />
          <div class="code-row">
            <el-input
              v-model="authDialog.code"
              size="large"
              :placeholder="authDialog.channel === 'email' ? '邮箱验证码' : '短信验证码'"
            />
            <el-button
              size="large"
              :disabled="authDialog.sending || authDialog.cooldown > 0"
              @click="sendCode"
            >
              {{ authDialog.cooldown > 0 ? `${authDialog.cooldown}s` : '发送验证码' }}
            </el-button>
          </div>
        </template>
        <el-input
          v-model="authDialog.password"
          size="large"
          type="password"
          show-password
          :placeholder="authDialog.mode === 'login' ? '密码' : '密码（至少 6 位）'"
          :autocomplete="authDialog.mode === 'login' ? 'current-password' : 'new-password'"
        />
        <el-input
          v-if="authDialog.mode === 'register'"
          v-model="authDialog.confirmPassword"
          size="large"
          type="password"
          show-password
          placeholder="请再次输入密码"
          autocomplete="new-password"
        />

        <p v-if="authDialog.debugCode" class="debug-code">联调验证码：{{ authDialog.debugCode }}</p>

        <div v-if="authDialog.mode === 'register'" class="agree-line">
          <el-checkbox v-model="authDialog.agree">我已阅读并同意</el-checkbox>
          <div class="agree-links">
            <el-link type="primary" :underline="false" @click="openTerms('terms')">《用户服务协议》</el-link>
            <span>与</span>
            <el-link type="primary" :underline="false" @click="openTerms('privacy')">《隐私政策》</el-link>
          </div>
        </div>

        <div v-if="authDialog.mode === 'login'" class="forgot-row">
          <el-link type="primary" :underline="false" @click="openReset">忘记密码？</el-link>
        </div>

        <el-button type="primary" size="large" class="submit-btn" :loading="authDialog.loading" @click="submitAuth">
          {{ authDialog.mode === 'login' ? '登录' : '注册并登录' }}
        </el-button>

        <div class="auth-switch">
          <template v-if="authDialog.mode === 'login'">
            还没有市场账号？
            <el-link type="primary" :underline="false" @click="switchAuth('register')">立即注册</el-link>
          </template>
          <template v-else>
            已有市场账号？
            <el-link type="primary" :underline="false" @click="switchAuth('login')">返回登录</el-link>
          </template>
        </div>
      </div>
    </el-dialog>

    <!-- 找回密码 -->
    <el-dialog v-model="resetDialog.visible" title="找回密码" width="420px" align-center append-to-body>
      <div class="auth-body">
        <div class="field-head">
          <span class="field-label">账号</span>
          <el-radio-group v-model="resetDialog.channel" size="small">
            <el-radio-button value="email">邮箱</el-radio-button>
            <el-radio-button value="phone">手机号</el-radio-button>
          </el-radio-group>
        </div>
        <el-input
          v-model="resetDialog.account"
          size="large"
          :placeholder="resetDialog.channel === 'email' ? '请输入邮箱' : '请输入手机号'"
          :autocomplete="resetDialog.channel === 'email' ? 'email' : 'tel'"
        />
        <div class="code-row">
          <el-input
            v-model="resetDialog.code"
            size="large"
            :placeholder="resetDialog.channel === 'email' ? '邮箱验证码' : '短信验证码'"
          />
          <el-button
            size="large"
            :disabled="resetDialog.sending || resetDialog.cooldown > 0"
            @click="sendResetCode"
          >
            {{ resetDialog.cooldown > 0 ? `${resetDialog.cooldown}s` : '发送验证码' }}
          </el-button>
        </div>
        <el-input
          v-model="resetDialog.password"
          size="large"
          type="password"
          show-password
          placeholder="新密码（至少 6 位）"
          autocomplete="new-password"
        />
        <el-input
          v-model="resetDialog.confirmPassword"
          size="large"
          type="password"
          show-password
          placeholder="请再次输入新密码"
          autocomplete="new-password"
        />

        <p v-if="resetDialog.debugCode" class="debug-code">联调验证码：{{ resetDialog.debugCode }}</p>

        <el-button type="primary" size="large" class="submit-btn" :loading="resetDialog.loading" @click="submitReset">
          重置密码
        </el-button>

        <div class="auth-switch">
          想起密码了？
          <el-link type="primary" :underline="false" @click="backToLogin">返回登录</el-link>
        </div>
      </div>
    </el-dialog>

    <!-- 协议 / 隐私政策 -->
    <el-dialog
      v-model="termsDialog.visible"
      :title="termsDialog.title"
      width="640px"
      align-center
      append-to-body
    >
      <div v-loading="termsDialog.loading" class="terms-body" :class="{ 'is-loading': termsDialog.loading }">
        <template v-if="termsDialog.doc">
          <p v-if="termsDialog.doc.updated" class="terms-updated">{{ termsDialog.doc.updated }}</p>
          <p v-if="termsDialog.doc.intro" class="terms-intro">{{ termsDialog.doc.intro }}</p>
          <section v-for="(item, idx) in termsDialog.doc.sections" :key="idx">
            <h4>{{ item.h }}</h4>
            <p v-for="(text, pIdx) in item.ps" :key="pIdx">{{ text }}</p>
          </section>
        </template>
        <p v-else-if="!termsDialog.loading" class="terms-error">
          {{ termsDialog.error || '协议加载失败，请稍后重试' }}
        </p>
      </div>
      <template #footer>
        <el-button @click="termsDialog.visible = false">关闭</el-button>
        <el-button type="primary" @click="acceptTerms">同意并继续</el-button>
      </template>
    </el-dialog>

    <!-- 应用详情 -->
    <el-dialog
      v-model="detailDialog.visible"
      class="market-detail-dialog"
      title="应用详情"
      width="760px"
      destroy-on-close
      align-center
      append-to-body
    >
      <div v-if="detailDialog.app" class="detail">
        <div class="detail-head">
          <div class="detail-icon">
            <img
              v-if="isImageIcon(detailDialog.app.icon)"
              :src="detailDialog.app.icon"
              :alt="detailDialog.app.name"
            />
            <el-icon v-else-if="builtinIcon(detailDialog.app.icon)" :size="28"><component :is="builtinIcon(detailDialog.app.icon)" /></el-icon>
            <span v-else-if="detailDialog.app.icon" class="emoji">{{ detailDialog.app.icon }}</span>
            <el-icon v-else :size="28"><Grid /></el-icon>
          </div>
          <div class="detail-head-copy">
            <div class="detail-name-row">
              <span class="detail-name">{{ detailDialog.app.name }}</span>
              <el-tag v-if="detailDialog.app.is_hot" size="small" type="danger" effect="plain">热门</el-tag>
              <el-tag v-else-if="detailDialog.app.is_new" size="small" type="success" effect="plain">新品</el-tag>
              <el-tag v-if="hasUpdate(detailDialog.app)" size="small" type="warning" effect="plain">可更新</el-tag>
              <el-tag v-else-if="isInstalled(detailDialog.app)" size="small" type="success" effect="plain">已安装</el-tag>
            </div>
            <div v-if="isInstalled(detailDialog.app)" class="installed-hint">
              <el-icon><CircleCheck /></el-icon>
              <span>{{ installedSummary(detailDialog.app) }}</span>
            </div>
            <div class="detail-meta">
              <span>{{ detailDialog.app.developer || detailDialog.app.developer_name || '未知开发者' }}</span>
              <span>v{{ detailDialog.app.version }}</span>
              <span v-if="detailDialog.app.rating">★ {{ detailDialog.app.rating }}</span>
              <span>{{ installText(detailDialog.app.installs) }} 次安装</span>
            </div>
            <div class="app-tags">
              <el-tag
                v-for="t in detailDialog.app.tags || []"
                :key="t"
                size="small"
                type="info"
                effect="plain"
              >
                {{ t }}
              </el-tag>
            </div>
          </div>
        </div>

        <div class="price-row">
          <div class="price-item">
            <span class="price-label">授权版</span>
            <span class="price-value" :class="{ free: !detailDialog.app.price }">
              {{ detailDialog.app.price > 0 ? money(detailDialog.app.price) : '免费' }}
            </span>
            <span v-if="detailDialog.app.original_price" class="price-origin">
              {{ money(detailDialog.app.original_price) }}
            </span>
          </div>
          <div v-if="detailDialog.app.source_enabled" class="price-item">
            <span class="price-label">源码版</span>
            <span class="price-value" :class="{ free: !detailDialog.app.source_price }">
              {{ priceText(detailDialog.app.source_price) }}
            </span>
            <span v-if="detailDialog.app.source_original_price" class="price-origin">
              {{ money(detailDialog.app.source_original_price) }}
            </span>
          </div>
          <div v-if="detailDialog.app.trial_enabled" class="price-item trial">
            <span class="price-label">试用</span>
            <span class="price-value">{{ detailDialog.app.trial_days }} 天</span>
          </div>
        </div>

        <h4 class="detail-title">应用介绍</h4>
        <div class="detail-desc md-body" v-html="detailIntroHtml"></div>

        <h4 class="detail-title">版本记录</h4>
        <div v-loading="detailDialog.loading" class="ver-list">
          <div v-for="v in detailDialog.versions" :key="v.id" class="ver-item">
            <div class="ver-head">
              <strong>v{{ v.version }}</strong>
              <el-tag :type="v.status === 'published' ? 'success' : 'info'" size="small" effect="plain">
                {{ v.status }}
              </el-tag>
              <span v-if="v.size" class="ver-meta">{{ v.size }}</span>
              <span v-if="v.downloads" class="ver-meta">{{ v.downloads }} 次下载</span>
              <span v-if="v.created_at" class="ver-meta">{{ v.created_at }}</span>
            </div>
            <p v-if="v.release_note" class="ver-note">{{ v.release_note }}</p>
          </div>
          <p v-if="!detailDialog.loading && !detailDialog.versions.length" class="ver-empty">暂无发布版本</p>
        </div>

        <div class="detail-actions">
          <el-button v-if="detailDialog.app.trial_enabled" :disabled="installing" @click="startTrial(detailDialog.app)">
            领取试用
          </el-button>
          <el-button :disabled="installing" @click="viewLicense(detailDialog.app)">查看授权码</el-button>
          <el-button type="primary" :loading="installing" :disabled="installing" @click="installNow(detailDialog.app)">
            {{
              installing
                ? hasUpdate(detailDialog.app)
                  ? '更新中…'
                  : '安装中…'
                : hasUpdate(detailDialog.app)
                  ? '更新授权版'
                  : '安装授权版'
            }}
          </el-button>
          <el-button
            v-if="detailDialog.app.source_enabled"
            type="primary"
            :disabled="installing"
            @click="downloadSource(detailDialog.app)"
          >
            下载源码包
          </el-button>
        </div>

        <div v-if="hasPaidEdition(detailDialog.app)" class="detail-footer">
          <div class="buy-actions">
            <el-button
              v-if="detailDialog.app.source_enabled && Number(detailDialog.app.source_price || 0) > 0"
              @click="openOrder(detailDialog.app, 'source')"
            >
              购买源码版 {{ money(detailDialog.app.source_price) }}
            </el-button>
            <el-button v-if="Number(detailDialog.app.price || 0) > 0" type="primary" @click="openOrder(detailDialog.app, 'license')">
              购买授权版 {{ money(detailDialog.app.price) }}
            </el-button>
          </div>
        </div>
      </div>
    </el-dialog>

    <!-- 下单 / 支付 -->
    <el-dialog
      v-model="orderDialog.visible"
      title="确认订单"
      width="440px"
      align-center
      append-to-body
      @close="stopPolling"
    >
      <div v-if="orderDialog.app" class="order-body">
        <div class="order-app">
          <div class="order-icon">
            <img v-if="isImageIcon(orderDialog.app.icon)" :src="orderDialog.app.icon" :alt="orderDialog.app.name" />
            <el-icon v-else-if="builtinIcon(orderDialog.app.icon)" :size="20"><component :is="builtinIcon(orderDialog.app.icon)" /></el-icon>
            <span v-else-if="orderDialog.app.icon" class="emoji">{{ orderDialog.app.icon }}</span>
            <el-icon v-else :size="20"><Grid /></el-icon>
          </div>
          <div class="order-app-copy">
            <strong>{{ orderDialog.app.name }}</strong>
            <span>v{{ orderDialog.app.version }}</span>
          </div>
        </div>

        <el-radio-group
          v-if="orderDialog.app.source_enabled && isPaidEdition(orderDialog.app, 'license') && isPaidEdition(orderDialog.app, 'source')"
          v-model="orderDialog.edition"
          class="edition-group"
          :disabled="Boolean(orderDialog.pay)"
        >
          <el-radio-button value="license">
            授权版 {{ priceText(orderDialog.app.price) }}
          </el-radio-button>
          <el-radio-button value="source">
            源码版 {{ priceText(orderDialog.app.source_price) }}
          </el-radio-button>
        </el-radio-group>

        <div class="order-amount">
          <span>应付金额</span>
          <strong :class="{ free: editionPrice(orderDialog.app, orderDialog.edition) === 0 }">
            {{
              editionPrice(orderDialog.app, orderDialog.edition) > 0
                ? money(editionPrice(orderDialog.app, orderDialog.edition))
                : '免费'
            }}
          </strong>
          <s v-if="editionOriginalPrice(orderDialog.app, orderDialog.edition)">
            {{ money(editionOriginalPrice(orderDialog.app, orderDialog.edition)) }}
          </s>
        </div>

        <template v-if="editionPrice(orderDialog.app, orderDialog.edition) > 0 && !orderDialog.pay">
          <div class="order-field">
            <span>支付方式</span>
            <el-radio-group v-model="orderDialog.channel" class="pay-method-group">
              <el-radio-button v-for="m in orderDialog.methods" :key="m" :value="m">
                {{ channelLabels[m] || m }}
              </el-radio-button>
            </el-radio-group>
          </div>
          <div class="agree-line">
            <el-checkbox v-model="orderDialog.agree">我已阅读并同意</el-checkbox>
            <el-link type="primary" :underline="false" @click="openTerms('purchase')">《应用购买协议》</el-link>
          </div>
        </template>

        <div v-if="orderDialog.pay" class="pay-box">
          <p class="pay-tip">{{ orderDialog.pay.message || '请使用手机扫码或打开支付链接完成支付' }}</p>
          <div v-if="orderDialog.pay.short_url" class="pay-link">
            <el-link type="primary" :href="orderDialog.pay.short_url" target="_blank">打开支付链接</el-link>
          </div>
          <div v-if="orderDialog.payQr || orderDialog.pay.qr_code" class="qr-box">
            <img v-if="orderDialog.payQr" :src="orderDialog.payQr" class="qr-image" alt="支付二维码" />
            <template v-else>
              <span class="qr-label">扫码支付内容</span>
              <code>{{ orderDialog.pay.qr_code }}</code>
            </template>
            <p class="qr-tip">
              请使用{{ channelLabels[orderDialog.pay.provider] || '手机' }}扫码完成支付
            </p>
          </div>
          <div class="polling-tip">
            <el-icon v-if="orderDialog.polling" class="is-loading"><Loading /></el-icon>
            {{ orderDialog.polling ? '正在等待支付结果，成功后会自动安装…' : '支付完成后将自动安装' }}
          </div>
        </div>
      </div>
      <template #footer>
        <el-button @click="closeOrder">取消</el-button>
        <el-button
          v-if="!orderDialog.pay"
          type="primary"
          :loading="orderDialog.loading"
          @click="submitOrder"
        >
          {{
            editionPrice(orderDialog.app, orderDialog.edition) > 0 ? '去支付' : '立即领取'
          }}
        </el-button>
      </template>
    </el-dialog>

    <!-- 授权码 -->
    <el-dialog v-model="licenseDialog.visible" title="应用授权" width="440px" align-center append-to-body>
      <div class="license-body">
        <div class="license-head">
          <span class="license-app">{{ licenseDialog.appName }}</span>
          <el-tag :type="licenseDialog.trial ? 'warning' : 'success'" size="small">
            {{ licenseDialog.trial ? '试用授权' : '正式授权' }}
          </el-tag>
        </div>

        <div class="license-key">
          <code>{{ licenseDialog.licenseKey || '—' }}</code>
          <el-button size="small" :disabled="!licenseDialog.licenseKey" @click="copyLicense">复制</el-button>
        </div>

        <div class="license-grid">
          <div>
            <span>到期时间</span>
            <b>{{ licenseDialog.expiresAt || '长期有效' }}</b>
          </div>
          <div>
            <span>设备绑定</span>
            <b>
              {{
                licenseDialog.activated
                  ? `已绑定 ${licenseDialog.deviceId || '当前设备'}`
                  : '未绑定（首次运行时自动激活）'
              }}
            </b>
          </div>
        </div>

        <p v-if="licenseDialog.message" class="license-note">{{ licenseDialog.message }}</p>
        <p class="license-tip">授权码请妥善保存；更换设备需在联系开发者解绑。</p>
      </div>
      <template #footer>
        <el-button type="primary" @click="licenseDialog.visible = false">知道了</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.market-page {
  min-height: 100%;
}

.toolbar {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}

.toolbar h2 {
  margin: 0 0 4px;
  font-size: 18px;
}

.sub {
  margin: 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.toolbar-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.search {
  width: 260px;
}

.market-user {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-left: 4px;
}

.market-user-name {
  max-width: 140px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  color: var(--el-text-color-regular);
}

.filter-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 14px;
  padding: 0 2px;
  border-bottom: 1px solid var(--el-border-color-lighter);
  flex-wrap: wrap;
}

.cat-tabs {
  display: flex;
  gap: 22px;
  overflow-x: auto;
  scrollbar-width: none;
}

.cat-tabs::-webkit-scrollbar {
  display: none;
}

.cat-tab {
  position: relative;
  padding: 8px 2px 11px;
  border: 0;
  background: transparent;
  font-size: 13.5px;
  color: var(--el-text-color-secondary);
  white-space: nowrap;
  cursor: pointer;
}

.cat-tab:hover {
  color: var(--el-color-primary);
}

.cat-tab.active {
  color: var(--el-color-primary);
  font-weight: 600;
}

.cat-tab.active::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  bottom: -1px;
  height: 2px;
  border-radius: 2px;
  background: var(--el-color-primary);
}

.filter-right {
  display: flex;
  align-items: center;
  gap: 12px;
}

.filter-count {
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}

.sort-select {
  width: 110px;
}

.app-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 16px;
  min-height: 200px;
}

.app-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 18px;
  background: #fff;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 12px;
  cursor: pointer;
  transition: border-color 0.2s ease, box-shadow 0.2s ease;
}

.app-card:hover {
  border-color: var(--el-color-primary-light-5);
  box-shadow: 0 6px 18px rgb(47 107 255 / 8%);
}

.app-head {
  display: flex;
  align-items: center;
  gap: 12px;
}

.app-icon {
  flex: none;
  display: grid;
  place-items: center;
  width: 44px;
  height: 44px;
  border-radius: 10px;
  background: var(--el-fill-color-light);
  overflow: hidden;
  color: var(--el-color-primary);
}

.app-icon img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.app-icon .emoji,
.order-icon .emoji,
.detail-icon .emoji {
  line-height: 1;
}

.app-icon .emoji {
  font-size: 22px;
}

.app-title {
  flex: 1;
  min-width: 0;
}

.app-name-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 8px;
  min-width: 0;
}

.app-name {
  font-size: 15px;
  font-weight: 600;
  color: var(--el-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.app-dev {
  margin-top: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.app-summary {
  margin: 0;
  min-height: 40px;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--el-text-color-regular);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.app-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  min-height: 24px;
}

.app-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding-top: 12px;
  border-top: 1px solid var(--el-border-color-lighter);
}

.app-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.app-price {
  font-size: 15px;
  font-weight: 600;
  color: var(--el-color-primary);
  white-space: nowrap;
}

.app-price.free {
  color: var(--el-color-success);
}

.empty {
  grid-column: 1 / -1;
}

.pager {
  display: flex;
  justify-content: center;
  margin-top: 20px;
}

/* ─── 登录 / 注册 ─────────────────────────────────────────── */

.auth-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding-top: 4px;
}

/* 注册/找回密码：输入框标题行右侧放邮箱、手机号切换 */
.field-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: -4px;
}

.field-label {
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}

.forgot-row {
  display: flex;
  justify-content: flex-end;
  margin: -4px 0 -2px;
  font-size: 12.5px;
}

.code-row {
  display: flex;
  gap: 8px;
}

.code-row .el-button {
  flex: none;
}

.debug-code {
  margin: 0;
  font-size: 12px;
  color: var(--el-color-primary);
}

.agree-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  row-gap: 2px;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

.agree-line :deep(.el-checkbox) {
  height: auto;
  margin-right: 0;
}

.agree-line :deep(.el-checkbox__label) {
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}

.agree-links {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding-left: 0;
  font-size: 12.5px;
  white-space: nowrap;
}

.submit-btn {
  width: 100%;
}

.auth-switch {
  text-align: center;
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}

/* ─── 协议 / 隐私 ─────────────────────────────────────────── */

.terms-body {
  max-height: 56vh;
  overflow-y: auto;
  padding-right: 6px;
}

/* 首次加载时内容为空，撑开高度让 loading 指示器可见。 */
.terms-body.is-loading {
  min-height: 160px;
}

.terms-updated {
  margin: 0 0 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.terms-intro {
  margin: 0 0 4px;
  padding-bottom: 8px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.terms-error {
  margin: 24px 0;
  text-align: center;
  color: var(--el-text-color-secondary);
}

.terms-body section {
  margin-top: 14px;
}

.terms-body h4 {
  margin: 0 0 6px;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.terms-body p {
  margin: 0;
  font-size: 13px;
  line-height: 1.85;
  color: var(--el-text-color-regular);
}

/* ─── 详情 ───────────────────────────────────────────────── */

.detail {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.detail-head {
  display: flex;
  gap: 16px;
  padding-right: 20px;
}

.detail-icon {
  flex: none;
  display: grid;
  place-items: center;
  width: 72px;
  height: 72px;
  border-radius: 14px;
  background: var(--el-fill-color-light);
  overflow: hidden;
  color: var(--el-color-primary);
}

.detail-icon img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.detail-icon .emoji {
  font-size: 34px;
}

.detail-head-copy {
  flex: 1;
  min-width: 0;
}

.detail-name-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.detail-name {
  font-size: 20px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.detail-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 14px;
  margin-top: 6px;
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}

.installed-hint {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: 6px;
  font-size: 12px;
  color: var(--el-color-success);
}

.detail-head .app-tags {
  margin-top: 10px;
}

.price-row {
  display: flex;
  gap: 12px;
  flex-wrap: wrap;
}

.price-item {
  flex: 1;
  min-width: 140px;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--el-fill-color-light);
}

.price-item.trial {
  background: var(--el-color-warning-light-9);
}

.price-label {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.price-value {
  font-size: 20px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.price-value.free {
  color: var(--el-color-success);
}

.price-origin {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
  text-decoration: line-through;
}

.detail-title {
  margin: 4px 0 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.detail-desc {
  margin: 0;
  max-height: 150px;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding-right: 6px;
  font-size: 13px;
  line-height: 1.85;
  color: var(--el-text-color-regular);
}

/* Markdown 正文样式（v-html 内容需深度选择器） */
.detail-desc :deep(p) {
  margin: 0 0 8px;
}

.detail-desc :deep(p:last-child) {
  margin-bottom: 0;
}

.detail-desc :deep(h1),
.detail-desc :deep(h2),
.detail-desc :deep(h3),
.detail-desc :deep(h4) {
  margin: 12px 0 6px;
  font-size: 14px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.detail-desc :deep(h1:first-child),
.detail-desc :deep(h2:first-child),
.detail-desc :deep(h3:first-child),
.detail-desc :deep(h4:first-child) {
  margin-top: 0;
}

.detail-desc :deep(ul),
.detail-desc :deep(ol) {
  margin: 0 0 8px;
  padding-left: 20px;
}

.detail-desc :deep(li) {
  margin: 2px 0;
}

.detail-desc :deep(a) {
  color: var(--el-color-primary);
  text-decoration: none;
}

.detail-desc :deep(img) {
  max-width: 100%;
  border-radius: 6px;
}

.detail-desc :deep(code) {
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--el-fill-color-light);
  font-size: 12px;
}

.detail-desc :deep(pre) {
  margin: 0 0 8px;
  padding: 10px 12px;
  border-radius: 6px;
  background: var(--el-fill-color-light);
  overflow-x: auto;
}

.detail-desc :deep(pre code) {
  padding: 0;
  background: none;
}

.detail-desc :deep(blockquote) {
  margin: 0 0 8px;
  padding: 4px 12px;
  border-left: 3px solid var(--el-border-color);
  color: var(--el-text-color-secondary);
}

.detail-desc :deep(table) {
  width: 100%;
  border-collapse: collapse;
  margin: 0 0 8px;
}

.detail-desc :deep(th),
.detail-desc :deep(td) {
  padding: 4px 8px;
  border: 1px solid var(--el-border-color-lighter);
  text-align: left;
}

.ver-list {
  min-height: 40px;
  max-height: 180px;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding-right: 6px;
}

.ver-item {
  padding: 10px 0;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.ver-item:last-child {
  border-bottom: 0;
}

.ver-head {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  font-size: 12.5px;
}

.ver-head strong {
  font-size: 13px;
}

.ver-meta {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.ver-note {
  margin: 4px 0 0;
  white-space: pre-wrap;
  font-size: 12.5px;
  line-height: 1.7;
  color: var(--el-text-color-regular);
}

.ver-empty {
  margin: 4px 0;
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}

.detail-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding-top: 12px;
  border-top: 1px solid var(--el-border-color-lighter);
}

.detail-footer {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 12px;
  flex-wrap: wrap;
}

.buy-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

/* ─── 订单 ───────────────────────────────────────────────── */

.order-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.order-app {
  display: flex;
  align-items: center;
  gap: 10px;
}

.order-icon {
  flex: none;
  display: grid;
  place-items: center;
  width: 44px;
  height: 44px;
  border-radius: 10px;
  background: var(--el-fill-color-light);
  overflow: hidden;
  color: var(--el-color-primary);
}

.order-icon img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.order-icon .emoji {
  font-size: 22px;
}

.order-app-copy {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.order-app-copy strong {
  font-size: 14px;
}

.order-app-copy span {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.edition-group {
  display: flex;
  width: 100%;
}

.edition-group :deep(.el-radio-button) {
  flex: 1;
}

.edition-group :deep(.el-radio-button__inner) {
  width: 100%;
}

.order-amount {
  display: flex;
  align-items: baseline;
  gap: 10px;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--el-fill-color-light);
}

.order-amount span {
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}

.order-amount strong {
  font-size: 22px;
  color: var(--el-color-primary);
}

.order-amount strong.free {
  color: var(--el-color-success);
}

.order-amount s {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}

.order-field {
  display: flex;
  align-items: center;
  gap: 12px;
}

.order-field > span {
  flex: none;
  font-size: 13px;
  color: var(--el-text-color-regular);
}

.pay-method-group {
  flex: 1;
  flex-wrap: wrap;
}

.pay-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--el-color-primary-light-9);
}

.pay-tip {
  margin: 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--el-color-primary);
}

.pay-amount {
  margin: 0;
  font-size: 12.5px;
  color: var(--el-text-color-regular);
}

.pay-tip, .pay-link {
  text-align: center;
}

.pay-link a {
  font-size: 12.5px;
}

.qr-box {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
}

.qr-image {
  width: 208px;
  height: 208px;
  padding: 8px;
  border-radius: 8px;
  background: #fff;
}

.qr-tip {
  margin: 0;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.qr-label {
  display: block;
  margin-bottom: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.qr-box code {
  display: block;
  padding: 8px 10px;
  border-radius: 8px;
  background: #fff;
  font-size: 11.5px;
  word-break: break-all;
  color: var(--el-text-color-primary);
}

.polling-tip {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

/* ─── 授权码 ─────────────────────────────────────────────── */

.license-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.license-head {
  display: flex;
  align-items: center;
  gap: 10px;
}

.license-app {
  font-size: 16px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.license-key {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 12px 14px;
  border: 1px dashed var(--el-border-color);
  border-radius: 10px;
  background: var(--el-fill-color-light);
}

.license-key code {
  font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
  font-size: 15px;
  font-weight: 600;
  letter-spacing: 1px;
  color: var(--el-text-color-primary);
  word-break: break-all;
}

.license-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.license-grid div {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.license-grid span {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.license-grid b {
  font-size: 12.5px;
  font-weight: 500;
  line-height: 1.6;
  color: var(--el-text-color-regular);
}

.license-note {
  margin: 0;
  font-size: 12.5px;
  color: var(--el-text-color-regular);
}

.license-tip {
  margin: 0;
  font-size: 12px;
  line-height: 1.7;
  color: var(--el-text-color-secondary);
}

/* 屏幕较矮时进一步收紧详情弹窗内容高度，保证弹窗自身不出滚动条 */
@media (max-height: 820px) {
  .detail-desc {
    max-height: 110px;
  }

  .ver-list {
    max-height: 130px;
  }
}

@media (max-height: 640px) {
  .detail-desc {
    max-height: 70px;
  }

  .ver-list {
    max-height: 80px;
  }
}

@media (max-width: 900px) {
  .search {
    width: 200px;
  }

  .app-grid {
    grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
  }

  .detail-head {
    flex-direction: column;
  }
}

@media (max-width: 640px) {
  .toolbar-actions {
    width: 100%;
  }

  .search {
    flex: 1;
    width: auto;
  }

  .app-grid {
    grid-template-columns: 1fr;
  }

  .license-grid {
    grid-template-columns: 1fr;
  }

  .detail-footer,
  .buy-actions {
    width: 100%;
  }

  .buy-actions {
    margin-left: 0;
  }
}
</style>

<style>
/* 详情弹窗内容较多：放大可用高度，正文区不整体滚动，改由应用介绍与版本记录各自限高滚动 */
.el-overlay-dialog .market-detail-dialog {
  margin: auto !important;
  max-height: calc(100vh - 32px) !important;
}
</style>
