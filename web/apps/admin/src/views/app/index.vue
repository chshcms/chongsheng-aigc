<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowDown } from '@element-plus/icons-vue'
import { appApi, billingApi, decorationApi, type AppOrder, type AppView } from '@cs/api-sdk'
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

// 购买应用。
const purchaseVisible = ref(false)
const purchaseApp = ref<AppView | null>(null)
const purchaseChannel = ref<'wallet' | 'alipay' | 'wechat'>('wallet')
const purchasing = ref(false)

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

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  if (!kw) return market.value
  return market.value.filter(
    (item) =>
      item.name.toLowerCase().includes(kw) ||
      item.summary.toLowerCase().includes(kw) ||
      item.category.toLowerCase().includes(kw),
  )
})

/** 应用清单是否声明了租户后台管理页（menus 中 admin: true）。 */
function hasAdminPage(item: AppView): boolean {
  return appAdminMenus(item).length > 0
}

function openManage(item: AppView) {
  router.push({ name: 'TenantAppManage', params: { code: item.code } })
}

async function load() {
  loading.value = true
  try {
    const [marketList, orderList, summary] = await Promise.all([
      appApi.market(),
      appApi.myOrders(),
      billingApi.summary().catch(() => null),
    ])
    market.value = marketList
    orders.value = orderList
    walletBalance.value = summary?.wallet?.balance || 0
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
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
      <el-input v-if="activeTab === 'market'" v-model="keyword" placeholder="搜索应用" clearable class="search" />
    </div>

    <el-tabs v-model="activeTab">
      <el-tab-pane label="全部应用" name="market">
        <el-skeleton v-if="loading" :rows="4" animated />
        <template v-else>
          <div v-if="!filtered.length" class="empty">暂无上架应用。</div>
          <div class="grid">
            <article v-for="item in filtered" :key="item.id" class="card">
              <div class="card-head">
                <div
                  class="icon"
                  :class="{ 'icon--editable': item.installed }"
                  :title="item.installed ? '点击设置封面图' : ''"
                  @click="item.installed && openCover(item)"
                >
                  <img v-if="item.cover" :src="item.cover" :alt="item.name" />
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
        </template>
      </el-tab-pane>

      <el-tab-pane :label="`购买订单（${orders.length}）`" name="orders">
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
            <el-radio value="alipay">支付宝</el-radio>
            <el-radio value="wechat">微信支付</el-radio>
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
      <p class="dialog-desc">支持 JPG、PNG、WebP、GIF，点击图片可放大查看；留空保存则恢复平台默认封面。</p>
      <p v-if="coverInherited && coverValue === (coverApp?.cover || '')" class="dialog-desc">当前展示的是平台默认封面，替换后将以本租户封面优先展示。</p>
      <MediaPicker v-model="coverValue" kind="image" :show-fit="false" preview-width="100%" preview-aspect="1 / 1" />
      <template #footer>
        <el-button @click="coverVisible = false">取消</el-button>
        <el-button type="primary" :loading="coverSaving" @click="saveCover">保存</el-button>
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
