<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowDown } from '@element-plus/icons-vue'
import { appApi, aiApi, billingApi, decorationApi, type AITask, type AppOrder, type AppView } from '@cs/api-sdk'
import { defaultAppPageBlocks } from '@cs/page-schema'
import { appAdminMenus } from '@/plugins'
import MediaPicker from '@/components/MediaPicker.vue'

const router = useRouter()
const loading = ref(false)
const market = ref<AppView[]>([])
const orders = ref<AppOrder[]>([])
const activeTab = ref('market')
const keyword = ref('')
const walletBalance = ref(0)
// 应用列表筛选与分页：全部 / 已安装 / 未安装，前端分页避免影响其他调用方。
const installFilter = ref<'all' | 'installed' | 'uninstalled'>('all')
const appPage = ref(1)
const appPageSize = ref(15)
// 购买订单分页：由后端分页，按创建时间倒序。
const orderPage = ref(1)
const orderPageSize = ref(12)
const orderTotal = ref(0)

// 购买应用。
const purchaseVisible = ref(false)
const purchaseApp = ref<AppView | null>(null)
const purchaseChannel = ref<'wallet' | 'alipay' | 'wechat'>('wallet')
const purchasing = ref(false)
// 在线支付渠道能力以计费配置为准，未开启的渠道不展示为可选。
const payChannels = ref({ alipay: false, wechat: false })
// 微信支付返回二维码时展示扫码弹窗。
const payQrVisible = ref(false)
const payQr = ref<{ qrCode?: string; qrContent?: string; remark?: string; amount?: number } | null>(null)

const orderStatusMeta: Record<string, { text: string; type: 'success' | 'warning' | 'info' }> = {
  pending: { text: '待平台确认', type: 'warning' },
  paid: { text: '已开通', type: 'success' },
  canceled: { text: '已取消', type: 'info' },
}

const channelLabel: Record<string, string> = {
  free: '免费',
  wallet: '余额',
  alipay: '支付宝',
  wechat: '微信',
  manual: '线下',
}

const dialog = ref(false)
const submitting = ref(false)
const current = ref<AppView | null>(null)
const settings = reactive<Record<string, string>>({})

// 应用封面：租户自定义站点应用列表中的展示图，留空回退平台封面。
const coverVisible = ref(false)
const coverApp = ref<AppView | null>(null)
const coverValue = ref('')
const coverSaving = ref(false)
// 弹窗展示的是平台默认封面（租户尚未自定义）时给出说明。
const coverInherited = ref(false)

// 应用图标既支持 Element 图标名，也支持图片地址（如市场下载到本地的图标）。
function isImageIcon(icon?: string): boolean {
  return !!icon && /^(https?:|\/|data:|\.\/|\.\.\/)/.test(icon)
}

function openCover(row: AppView) {
  if (!row.install?.id) return
  coverApp.value = row
  const own = row.install.cover || ''
  // 未自定义时先带出当前生效的平台封面，便于预览与放大查看。
  coverValue.value = own || row.cover || ''
  coverInherited.value = !own && !!row.cover
  coverVisible.value = true
}

async function saveCover() {
  if (!coverApp.value?.install?.id) return
  coverSaving.value = true
  try {
    await appApi.updateCover(coverApp.value.install.id, coverValue.value.trim())
    ElMessage.success('封面已更新')
    coverVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    coverSaving.value = false
  }
}

// AI 生成封面：填写画面描述后调用生图接口，轮询到结果即可一键填入封面。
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
  const name = coverApp.value?.name || '应用'
  const theme = coverApp.value?.summary || coverApp.value?.category || ''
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
  coverValue.value = aiPreview.value
  aiDialog.value = false
  ElMessage.success('已使用 AI 生成的封面')
}

// 平台托管模式下余额不足会被后端拦截，这里给出直达充值页的入口。
const aiNeedRecharge = computed(() => /余额不足|额度不足/.test(aiError.value))

function goRecharge() {
  aiDialog.value = false
  coverVisible.value = false
  router.push('/billing/package')
}

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  const list = market.value.filter((item) => {
    if (installFilter.value === 'installed' && !item.installed) return false
    if (installFilter.value === 'uninstalled' && item.installed) return false
    if (!kw) return true
    return (
      item.name.toLowerCase().includes(kw) ||
      item.summary.toLowerCase().includes(kw) ||
      item.category.toLowerCase().includes(kw)
    )
  })
  return list
})

// 当前页的应用卡片：筛选后数量变少时自动收敛到最后一页，避免出现空白页。
const pagedApps = computed(() => {
  const size = appPageSize.value
  const maxPage = Math.max(1, Math.ceil(filtered.value.length / size))
  const page = Math.min(appPage.value, maxPage)
  return filtered.value.slice((page - 1) * size, page * size)
})

/** 应用清单是否声明了租户后台管理页（menus 中 admin: true）。 */
function hasAdminPage(item: AppView): boolean {
  return appAdminMenus(item).length > 0
}

function openManage(item: AppView) {
  router.push({ name: 'TenantAppManage', params: { code: item.code } })
}

// 订单结果兼容两种返回：分页对象（新接口）或纯数组（旧服务端）。
function applyOrders(res: { list: AppOrder[]; total: number } | AppOrder[]) {
  if (Array.isArray(res)) {
    orders.value = res
    orderTotal.value = res.length
    return
  }
  orders.value = res.list || []
  orderTotal.value = res.total || 0
}

async function load() {
  loading.value = true
  try {
    const [marketList, orderPageData, summary, channels] = await Promise.all([
      appApi.market(),
      appApi.myOrdersPage({ page: orderPage.value, pageSize: orderPageSize.value }),
      billingApi.summary().catch(() => null),
      billingApi.payChannels().catch(() => ({ alipay: false, wechat: false })),
    ])
    market.value = marketList
    applyOrders(orderPageData)
    walletBalance.value = summary?.wallet?.balance || 0
    payChannels.value = channels
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

// 只刷新订单页，避免翻页时重新拉整个应用市场。
async function reloadOrders() {
  try {
    applyOrders(await appApi.myOrdersPage({ page: orderPage.value, pageSize: orderPageSize.value }))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '订单加载失败')
  }
}

function changeOrderPageSize() {
  orderPage.value = 1
  void reloadOrders()
}

function openConfig(row: AppView) {
  current.value = row
  Object.keys(settings).forEach((key) => delete settings[key])
  const values = (row.install?.settings || {}) as Record<string, unknown>
  for (const field of row.settingsSchema || []) {
    const value = values[field.key]
    settings[field.key] = value === undefined || value === null ? field.default || '' : String(value)
  }
  dialog.value = true
}

async function submit() {
  if (!current.value) return
  const payload: Record<string, unknown> = {}
  for (const field of current.value.settingsSchema || []) {
    const value = settings[field.key] ?? ''
    if (field.required && !String(value).trim()) {
      ElMessage.warning(`请填写：${field.label}`)
      return
    }
    payload[field.key] = value
  }
  submitting.value = true
  try {
    if (current.value.install?.id) {
      await appApi.updateSettings(current.value.install.id, payload)
      ElMessage.success('配置已更新')
    } else {
      await appApi.install(current.value.id, payload)
      ElMessage.success('安装成功')
    }
    dialog.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '操作失败')
  } finally {
    submitting.value = false
  }
}

async function toggle(row: AppView, enable: boolean) {
  if (!row.install?.id) return
  try {
    await appApi.setStatus(row.install.id, enable ? 'enabled' : 'disabled')
    ElMessage.success(enable ? '已启用' : '已停用')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '操作失败')
  }
}

async function uninstall(row: AppView) {
  if (!row.install?.id) return
  try {
    await ElMessageBox.confirm(`确认卸载「${row.name}」？可随时重新安装。`, '卸载应用', { type: 'warning' })
    await appApi.uninstall(row.install.id)
    ElMessage.success('已卸载')
    await load()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

function fieldType(type: string) {
  if (type === 'number') return 'number'
  return 'text'
}

function openPurchase(row: AppView) {
  purchaseApp.value = row
  purchaseChannel.value = 'wallet'
  purchaseVisible.value = true
}

// 装修应用页面：优先复用已创建的 app-<code> 页面，没有则自动创建并跳转。
async function decorateApp(row: AppView, terminal: 'pc' | 'wap') {
  const key = `app-${row.code || row.id}`
  try {
    const list = await decorationApi.pageAccess({ terminal })
    const existing = list.find((p) => p.key === key && p.decoratable && p.id)
    if (existing?.id) {
      router.push({ name: 'TenantPageEditor', params: { id: existing.id } })
      return
    }
    const title = `${row.name}（${terminal.toUpperCase()}）`
    const created = await decorationApi.create({
      key,
      title,
      terminal,
      // 默认模板：应用容器 + 该应用推荐物料，新建后即可看到应用界面。
      blocks: defaultAppPageBlocks(row.code || row.id, terminal),
    })
    ElMessage.success(`已创建「${title}」页面，进入装修`)
    router.push({ name: 'TenantPageEditor', params: { id: created.id } })
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '进入装修失败')
  }
}

async function submitPurchase() {
  if (!purchaseApp.value) return
  purchasing.value = true
  try {
    const result = await appApi.purchase(purchaseApp.value.id, purchaseChannel.value)
    if (result.granted) {
      ElMessage.success('支付成功，应用已开通')
    } else if (result.payment?.enabled && result.payment.payUrl) {
      window.open(result.payment.payUrl, '_blank', 'noopener')
      ElMessage.success('已创建支付订单，请在新窗口完成支付')
    } else if (result.payment?.enabled && result.payment.qrCode) {
      payQr.value = {
        qrCode: result.payment.qrCode,
        qrContent: result.payment.qrContent,
        remark: result.payment.remark,
        amount: result.order?.amount,
      }
      payQrVisible.value = true
    } else {
      ElMessage.info(result.payment?.remark || '订单已提交，等待平台确认到账后自动开通')
    }
    purchaseVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '购买失败')
  } finally {
    purchasing.value = false
  }
}

onMounted(load)
</script>

<template>
  <div>
    <div class="toolbar">
      <div>
        <h2>应用市场</h2>
        <p class="sub">安装官方应用并配置参数；已安装应用点击图标即可设置封面，启用后可在站点前台使用。</p>
      </div>
    </div>

    <el-tabs v-model="activeTab">
      <el-tab-pane label="全部应用" name="market">
        <div class="filter-row">
          <el-radio-group v-model="installFilter" size="small" @change="appPage = 1">
            <el-radio-button value="all">全部</el-radio-button>
            <el-radio-button value="installed">已安装</el-radio-button>
            <el-radio-button value="uninstalled">未安装</el-radio-button>
          </el-radio-group>
          <el-input
            v-model="keyword"
            placeholder="搜索应用"
            clearable
            class="search"
            @input="appPage = 1"
          />
        </div>
        <el-skeleton v-if="loading" :rows="4" animated />
        <template v-else>
          <div v-if="!filtered.length" class="empty">暂无符合条件的应用。</div>
          <div class="grid">
            <article v-for="item in pagedApps" :key="item.id" class="card">
              <div class="card-head">
                <div
                  class="icon"
                  :class="{ 'icon--editable': item.installed }"
                  :title="item.installed ? '点击设置封面图' : ''"
                  @click="item.installed && openCover(item)"
                >
                  <img v-if="item.cover" :src="item.cover" :alt="item.name" />
                  <img v-else-if="isImageIcon(item.icon)" :src="item.icon" :alt="item.name" />
                  <el-icon v-else><component :is="item.icon || 'Grid'" /></el-icon>
                  <span v-if="item.installed" class="icon-edit">
                    <el-icon><camera /></el-icon>
                  </span>
                </div>
                <div class="title">
                  <strong>{{ item.name }}</strong>
                  <span class="muted">{{ item.category || '应用' }} · v{{ item.version }}</span>
                </div>
                <el-tag v-if="item.entitled === false" type="warning" size="small" effect="plain">未开通</el-tag>
                <el-tag v-else-if="item.installed" :type="item.install?.status === 'enabled' ? 'success' : 'info'" size="small">
                  {{ item.install?.status === 'enabled' ? '已启用' : '已停用' }}
                </el-tag>
                <el-tag v-else size="small" effect="plain">未安装</el-tag>
              </div>
              <p class="summary">{{ item.summary || item.description }}</p>
              <p v-if="item.entitled === false" class="summary unauthorized">
                未开通：{{ item.price > 0 ? `售价 ¥${item.price}，购买后可安装使用` : '可免费开通使用' }}
              </p>
              <div class="meta">
                <span>{{ item.author || '官方' }}</span>
                <span>{{ item.price > 0 ? `¥${item.price}` : '免费' }}</span>
              </div>
              <div class="card-actions">
                <template v-if="item.entitled === false">
                  <el-button
                    v-perm="'admin:app:purchase'"
                    type="primary"
                    size="small"
                    @click="openPurchase(item)"
                  >
                    {{ item.price > 0 ? `购买 ¥${item.price}` : '免费开通' }}
                  </el-button>
                </template>
                <template v-else-if="!item.installed">
                  <el-button type="primary" size="small" @click="openConfig(item)">安装</el-button>
                </template>
                <template v-else>
                  <el-button type="primary" size="small" plain @click="openConfig(item)">配置</el-button>
                  <el-button style="margin-left: 0px;" v-if="hasAdminPage(item)" type="primary" size="small" @click="openManage(item)">管理</el-button>
                  <el-dropdown trigger="click" @command="(cmd: string) => decorateApp(item, cmd as 'pc' | 'wap')">
                    <el-button size="small">
                      装修
                      <el-icon class="el-icon--right"><arrow-down /></el-icon>
                    </el-button>
                    <template #dropdown>
                      <el-dropdown-menu>
                        <el-dropdown-item command="pc">PC 端装修</el-dropdown-item>
                        <el-dropdown-item command="wap">WAP 端装修</el-dropdown-item>
                      </el-dropdown-menu>
                    </template>
                  </el-dropdown>
                  <el-button
                    v-if="item.install?.status === 'enabled'"
                    size="small"
                    @click="toggle(item, false)"
                  >
                    停用
                  </el-button>
                  <el-button style="margin-left: 0px;" v-else size="small" @click="toggle(item, true)">启用</el-button>
                  <el-button style="margin-left: 0px;" link type="danger" @click="uninstall(item)">卸载</el-button>
                </template>
              </div>
            </article>
          </div>
          <div v-if="filtered.length > appPageSize" class="pager">
            <el-pagination
              v-model:current-page="appPage"
              v-model:page-size="appPageSize"
              :total="filtered.length"
              :page-sizes="[15, 30, 45, 60]"
              layout="total, sizes, prev, pager, next"
              background
            />
          </div>
        </template>
      </el-tab-pane>

      <el-tab-pane :label="`购买订单（${orderTotal}）`" name="orders">
        <el-table :data="orders" size="small" empty-text="暂无应用订单">
          <el-table-column prop="orderNo" label="订单号" min-width="190" />
          <el-table-column prop="appName" label="应用" width="140" />
          <el-table-column label="金额" width="100">
            <template #default="{ row }">{{ row.amount > 0 ? `¥${row.amount}` : '免费' }}</template>
          </el-table-column>
          <el-table-column label="支付方式" width="100">
            <template #default="{ row }">{{ channelLabel[row.channel] || row.channel }}</template>
          </el-table-column>
          <el-table-column label="状态" width="120">
            <template #default="{ row }">
              <el-tag size="small" :type="orderStatusMeta[row.status]?.type || 'info'">
                {{ orderStatusMeta[row.status]?.text || row.status }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="createdAt" label="下单时间" width="180" />
        </el-table>
        <div v-if="orderTotal > orderPageSize" class="pager">
          <el-pagination
            v-model:current-page="orderPage"
            v-model:page-size="orderPageSize"
            :total="orderTotal"
            :page-sizes="[12, 24, 48, 96]"
            layout="total, sizes, prev, pager, next"
            background
            @current-change="reloadOrders"
            @size-change="changeOrderPageSize"
          />
        </div>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="purchaseVisible" :title="`开通应用：${purchaseApp?.name || ''}`" width="460px">
      <div class="purchase-summary">
        <span>{{ purchaseApp?.summary || purchaseApp?.description }}</span>
        <strong>{{ (purchaseApp?.price || 0) > 0 ? `¥${purchaseApp?.price}` : '免费' }}</strong>
      </div>
      <el-form v-if="(purchaseApp?.price || 0) > 0" label-position="top">
        <el-form-item label="支付方式">
          <el-radio-group v-model="purchaseChannel" class="channels">
            <el-radio value="wallet">余额支付（可用 ¥{{ walletBalance }}）</el-radio>
            <el-radio v-if="payChannels.alipay" value="alipay">支付宝</el-radio>
            <el-radio v-if="payChannels.wechat" value="wechat">微信支付</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <p v-else class="orders-hint">该应用免费，确认后将立即开通。</p>
      <template #footer>
        <el-button @click="purchaseVisible = false">取消</el-button>
        <el-button type="primary" :loading="purchasing" @click="submitPurchase">
          {{ (purchaseApp?.price || 0) > 0 ? '确认支付' : '立即开通' }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="payQrVisible" title="扫码支付" width="380px">
      <div class="pay-qr">
        <img v-if="payQr?.qrCode" :src="payQr.qrCode" alt="支付二维码" />
        <p v-if="payQr?.amount">应付金额：¥{{ payQr.amount }}</p>
        <p>{{ payQr?.remark || '请使用微信扫码支付，支付完成后自动开通' }}</p>
      </div>
    </el-dialog>

    <el-dialog v-model="dialog" :title="`配置：${current?.name || ''}`" width="520px">
      <p v-if="current?.description" class="dialog-desc">{{ current.description }}</p>
      <el-form v-if="current?.settingsSchema?.length" label-width="130px">
        <el-form-item v-for="field in current.settingsSchema" :key="field.key" :label="field.label" :required="field.required">
          <el-select v-if="field.type === 'select' && field.key === 'unit'" v-model="settings[field.key]" class="full">
            <el-option label="摄氏度" value="c" />
            <el-option label="华氏度" value="f" />
          </el-select>
          <el-select v-else-if="field.type === 'select' && field.key === 'ratio'" v-model="settings[field.key]" class="full">
            <el-option label="竖屏 9:16" value="9:16" />
            <el-option label="横屏 16:9" value="16:9" />
            <el-option label="方形 1:1" value="1:1" />
          </el-select>
          <el-select v-else-if="field.type === 'select' && field.key === 'language'" v-model="settings[field.key]" class="full">
            <el-option label="中文" value="zh" />
            <el-option label="英文" value="en" />
          </el-select>
          <el-input v-else v-model="settings[field.key]" :type="fieldType(field.type)" :placeholder="field.placeholder" />
        </el-form-item>
      </el-form>
      <el-empty v-else description="该应用无需额外配置" :image-size="80" />
      <template #footer>
        <el-button @click="dialog = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submit">
          {{ current?.installed ? '保存配置' : '确认安装' }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="coverVisible" :title="`应用封面：${coverApp?.name || ''}`" width="560px">
      <p class="dialog-desc">支持 JPG、PNG、WebP、GIF，点击图片可放大查看；AI 生成优先输出 GIF 动图，留空保存则恢复平台默认封面。</p>
      <p v-if="coverInherited && coverValue === (coverApp?.cover || '')" class="dialog-desc">当前展示的是平台默认封面，替换后将以本租户封面优先展示。</p>
      <MediaPicker v-model="coverValue" kind="image" :show-fit="false" preview-width="100%" preview-aspect="1 / 1" />
      <div class="cover-ai">
        <el-button size="small" @click="openAiCover">AI 生成</el-button>
      </div>
      <template #footer>
        <el-button @click="coverVisible = false">取消</el-button>
        <el-button type="primary" :loading="coverSaving" @click="saveCover">保存</el-button>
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
        <el-button v-if="aiNeedRecharge" type="warning" plain @click="goRecharge">去充值</el-button>
        <el-button @click="aiDialog = false">取消</el-button>
        <el-button :disabled="!aiPreview" @click="applyAiCover">使用这张</el-button>
        <el-button type="primary" :loading="aiRunning" @click="generateCover">
          {{ aiPreview ? '重新生成' : '开始生成' }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.toolbar {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  margin-bottom: 12px;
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
.search {
  width: 240px;
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 14px;
}
.card {
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 12px;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  background: var(--el-bg-color);
}
.card-head {
  display: flex;
  align-items: center;
  gap: 10px;
}
.icon {
  position: relative;
  width: 40px;
  height: 40px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  background: var(--el-fill-color-light);
  font-size: 20px;
  overflow: hidden;
  flex-shrink: 0;
}
.icon img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.icon--editable {
  cursor: pointer;
}
.icon-edit {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  color: #fff;
  background: rgb(0 0 0 / 45%);
  opacity: 0;
  transition: opacity 0.15s;
}
.icon--editable:hover .icon-edit {
  opacity: 1;
}
.title {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.summary {
  margin: 0;
  color: var(--el-text-color-regular);
  font-size: 13px;
  line-height: 1.6;
  min-height: 44px;
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  line-clamp: 2;
  overflow: hidden;
  text-overflow: ellipsis;
  word-break: break-word;
}
.summary.unauthorized {
  min-height: 0;
  color: var(--el-color-danger);
  font-size: 12px;
}
.meta {
  display: flex;
  gap: 12px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.card-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
.cats {
  margin-top: 12px;
}
.empty {
  padding: 40px;
  text-align: center;
  color: var(--el-text-color-secondary);
}
.filter-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}
.cover-ai {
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
.dialog-desc {
  margin: 0 0 12px;
  color: var(--el-text-color-secondary);
  font-size: 13px;
  line-height: 1.6;
}
.full {
  width: 100%;
}
.muted {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.orders-hint {
  margin: 10px 0 0;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.purchase-summary {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 14px;
  margin-bottom: 14px;
  border-radius: 10px;
  background: var(--el-fill-color-light);
  font-size: 13px;
  line-height: 1.6;
}
.pay-qr {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  text-align: center;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.pay-qr img {
  width: 220px;
  height: 220px;
}
.purchase-summary strong {
  font-size: 18px;
  color: var(--el-color-primary);
  white-space: nowrap;
}
.channels {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 6px;
}
</style>
