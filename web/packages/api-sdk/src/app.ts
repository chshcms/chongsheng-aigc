import { request } from './http'

export interface AppSettingField {
  key: string
  label: string
  type: string
  placeholder?: string
  required?: boolean
  default?: string
}

export interface AppInstallInfo {
  id: string
  appId: string
  appCode: string
  version: string
  status: string
  /** 租户自定义应用封面，为空时使用平台目录封面。 */
  cover: string
  settings: Record<string, unknown>
  installedAt: string
  updatedAt: string
}

export interface AppLicense {
  status: string
  source: string
  acquiredAt?: string
  expireAt?: string
  /** 应用市场侧应用 ID，用于与市场应用匹配已安装版本。 */
  marketAppId?: string
}

export interface AppView {
  id: string
  code: string
  name: string
  icon: string
  /** 应用封面图地址，用于应用市场与卡片展示。 */
  cover: string
  category: string
  source: string
  summary: string
  description: string
  author: string
  version: string
  status: string
  /** 官方目录采购价（平台从官方市场购买一次性买断）。 */
  wholesalePrice: number
  /** 平台设置给站点的零售价。 */
  price: number
  entryPath: string
  manifest?: Record<string, unknown>
  entitled?: boolean
  entitleReason?: string
  entitleSource?: 'grant' | 'purchase'
  /** 平台是否已从官方市场获得该应用授权。 */
  licensed: boolean
  license?: AppLicense
  /** 是否来自框架内置目录（随版本同步，不可删除）。 */
  builtin?: boolean
  /** 是否允许完整编辑；官方应用只能修改售价与配置项。 */
  editable?: boolean
  /** 官方目录中的最新版本号；仅官方来源应用提供。 */
  latestVersion?: string
  /** 当前版本是否低于官方最新版本。 */
  upgradable: boolean
  settingsSchema: AppSettingField[]
  installed: boolean
  install?: AppInstallInfo
  createdAt: string
  updatedAt: string
}

export interface PlatformPurchaseResult {
  app: AppView
  license: AppLicense
  acquired: boolean
}

/** 应用版本快照（仅含可回滚的展示与运行配置）。 */
export interface AppVersion {
  id: string
  appId: string
  appCode: string
  version: string
  entryPath: string
  createdAt: string
  manifest: Record<string, unknown>
}

// 平台视角的站点应用授权状态。
export interface TenantAppView extends AppView {
  licensed: boolean
  granted: boolean
  installed: boolean
  entitleSource?: 'grant' | 'purchase'
}

export interface AppOrder {
  id: string
  orderNo: string
  tenantId?: string
  appId: string
  appCode: string
  appName: string
  amount: number
  channel: string
  status: 'pending' | 'paid' | 'canceled'
  remark?: string
  paidAt?: string | null
  createdAt: string
  updatedAt: string
}

export interface AppOrderView extends AppOrder {
  tenantName: string
}

export interface AppPaymentResult {
  provider?: string
  payUrl?: string
  qrCode?: string
  qrContent?: string
  channel?: string
  remark?: string
  enabled: boolean
}

export interface AppPurchaseResult {
  order: AppOrder
  granted: boolean
  payment?: AppPaymentResult
}

export interface RegistryStatus {
  configured: boolean
  activation: string
  configSource?: string
  url: string
  siteId: string
  license?: string
  cacheFile: string
  lastAttemptAt?: string
  lastSyncAt?: string
  source?: string
  version?: string
  cursor?: string
  apps: number
  deleted: number
  cachedAt?: string
  lastError?: string
  lastWarning?: string
  lastDurationMs: number
}

export interface RegistrySyncResult {
  synced: number
  deleted: number
  total: number
  source: string
  version?: string
  cursor?: string
  activation?: string
  incremental: boolean
  warning?: string
}

export interface RegistryConfigView {
  url: string
  siteId: string
  license: string
  hasSecret: boolean
  configured: boolean
  configSource: string
}

export interface RegistryConfigPayload {
  url: string
  siteId: string
  license?: string
  secret?: string
}

/** 从市场安装到本框架的结果：市场授权信息 + 已安装应用。 */
export interface MarketLocalInstallResult {
  license: {
    app_name?: string
    license_key?: string
    trial?: boolean
    trial_expires_at?: string
    expires_at?: string
    activated?: boolean
    message?: string
    license?: { is_trial?: boolean; expires_at?: string; device_id?: string }
    [key: string]: unknown
  }
  app?: AppView
  action?: string
}

/** 检查市场应用最新版本结果：refreshed=false 表示命中缓存未请求市场。 */
export interface MarketUpdateCheckResult {
  checkedAt: string
  count: number
  refreshed: boolean
}

export interface AppStats {
  appId: string
  appName: string
  installs: number
  enabled: number
}

export interface AppPayload {
  code?: string
  name: string
  icon?: string
  cover?: string
  category?: string
  source?: string
  summary?: string
  description?: string
  author?: string
  version?: string
  status?: string
  wholesalePrice?: number
  price?: number
  entryPath?: string
  manifest?: Record<string, unknown>
  entitled?: boolean
  entitleReason?: string
  settingsSchema?: AppSettingField[]
}

export interface AppPackage {
  format: string
  code: string
  name: string
  icon: string
  category: string
  summary: string
  description: string
  author: string
  version: string
  entryPath: string
  settings: AppSettingField[]
  exportedAt: string
  signature: string
}

export const appApi = {
  list() {
    return request<AppView[]>({ url: '/platform/apps' })
  },
  /** 分页查询平台应用：应用列表页使用，keyword 匹配名称/标识/简介。 */
  page(params: { page?: number; pageSize?: number; keyword?: string; category?: string; status?: string } = {}) {
    return request<{ list: AppView[]; total: number; page: number; pageSize: number; categories: string[] }>({
      url: '/platform/apps',
      params,
    })
  },
  exportPackage(id: string) {
    return request<AppPackage>({ url: `/platform/apps/${id}/package` })
  },
  importPackage(payload: AppPackage) {
    return request<{ action: string; app: AppView }>({
      url: '/platform/apps/import',
      method: 'POST',
      data: payload,
    })
  },
  /** 导入插件 zip 包：包内 manifest.json 声明目录元数据，其余文件解压到存储目录。 */
  importZip(file: File) {
    const form = new FormData()
    form.append('file', file)
    return request<{ action: string; app: AppView }>({
      url: '/platform/apps/import/zip',
      method: 'POST',
      data: form,
      timeout: 300_000,
    })
  },
  get(id: string) {
    return request<AppView>({ url: `/platform/apps/${id}` })
  },
  save(payload: AppPayload, id?: string) {
    return request<AppView>({
      url: id ? `/platform/apps/${id}` : '/platform/apps',
      method: id ? 'PUT' : 'POST',
      data: payload,
    })
  },
  remove(id: string) {
    return request<null>({ url: `/platform/apps/${id}`, method: 'DELETE' })
  },
  purge(id: string) {
    return request<null>({ url: `/platform/apps/${id}/purge`, method: 'DELETE' })
  },
  sync() {
    return request<RegistrySyncResult>({ url: '/platform/apps/sync', method: 'POST' })
  },
  registryStatus() {
    return request<RegistryStatus>({ url: '/platform/apps/registry/status' })
  },
  registrySync() {
    return request<RegistrySyncResult>({ url: '/platform/apps/registry/sync', method: 'POST' })
  },
  registryConfig() {
    return request<RegistryConfigView>({ url: '/platform/apps/registry/config' })
  },
  saveRegistryConfig(payload: RegistryConfigPayload) {
    return request<RegistryConfigView>({
      url: '/platform/apps/registry/config',
      method: 'PUT',
      data: payload,
    })
  },
  /** 从应用市场安装到本框架：市场签发授权码后由服务端下载并解压安装。 */
  installFromMarket(payload: { appId: string; orderId?: string }, userToken: string) {
    return request<MarketLocalInstallResult>({
      url: '/platform/apps/market/install',
      method: 'POST',
      data: payload,
      headers: { 'X-User-Token': userToken },
      timeout: 180_000,
    })
  },
  /** 检查应用市场已安装应用的最新版本；默认 1 小时内复用后端缓存，force 强制刷新。 */
  checkMarketUpdates(force = false) {
    return request<MarketUpdateCheckResult>({
      url: '/platform/apps/market/check-updates',
      method: 'POST',
      params: force ? { force: 1 } : undefined,
      timeout: 60_000,
    })
  },
  stats() {
    return request<AppStats[]>({ url: '/platform/apps/stats' })
  },
  platformMarket() {
    return request<AppView[]>({ url: '/platform/apps/market' })
  },
  platformPurchase(id: string) {
    return request<PlatformPurchaseResult>({
      url: `/platform/apps/${id}/purchase`,
      method: 'POST',
    })
  },
  upgrade(id: string) {
    return request<AppView>({ url: `/platform/apps/${id}/upgrade`, method: 'POST' })
  },
  versions(id: string) {
    return request<AppVersion[]>({ url: `/platform/apps/${id}/versions` })
  },
  rollbackVersion(id: string, versionId: string) {
    return request<AppView>({
      url: `/platform/apps/${id}/versions/${versionId}/rollback`,
      method: 'POST',
    })
  },
  tenantApps(tenantId: string) {
    return request<TenantAppView[]>({ url: `/platform/tenants/${tenantId}/apps` })
  },
  setTenantApps(tenantId: string, appIds: string[]) {
    return request<null>({
      url: `/platform/tenants/${tenantId}/apps`,
      method: 'PUT',
      data: { appIds },
    })
  },
  market() {
    return request<AppView[]>({ url: '/admin/apps/market' })
  },
  installed() {
    return request<AppView[]>({ url: '/admin/apps/installed' })
  },
  install(id: string, settings: Record<string, unknown>) {
    return request<AppView>({ url: `/admin/apps/${id}/install`, method: 'POST', data: { settings } })
  },
  updateSettings(installId: string, settings: Record<string, unknown>) {
    return request<AppInstallInfo>({
      url: `/admin/app-installs/${installId}/settings`,
      method: 'PUT',
      data: { settings },
    })
  },
  updateCover(installId: string, cover: string) {
    return request<AppInstallInfo>({
      url: `/admin/app-installs/${installId}/cover`,
      method: 'PUT',
      data: { cover },
    })
  },
  setStatus(installId: string, status: 'enabled' | 'disabled') {
    return request<AppInstallInfo>({
      url: `/admin/app-installs/${installId}/status`,
      method: 'POST',
      data: { status },
    })
  },
  uninstall(installId: string) {
    return request<null>({ url: `/admin/app-installs/${installId}`, method: 'DELETE' })
  },
  purchase(id: string, channel: 'wallet' | 'alipay' | 'wechat' | '') {
    return request<AppPurchaseResult>({
      url: `/admin/apps/${id}/purchase`,
      method: 'POST',
      data: { channel },
    })
  },
  myOrders() {
    return request<AppOrder[]>({ url: '/admin/app-orders' })
  },
  // 租户订单分页：订单列表页使用，按创建时间倒序。
  myOrdersPage(params: { page?: number; pageSize?: number } = {}) {
    return request<{ list: AppOrder[]; total: number; page: number; pageSize: number }>({
      url: '/admin/app-orders',
      params,
    })
  },
  orders(params: { status?: string; keyword?: string } = {}) {
    return request<AppOrderView[]>({ url: '/platform/app-orders', params })
  },
  confirmOrder(id: string) {
    return request<AppOrder>({ url: `/platform/app-orders/${id}/confirm`, method: 'POST' })
  },
  cancelOrder(id: string) {
    return request<null>({ url: `/platform/app-orders/${id}/cancel`, method: 'POST' })
  },
  publicEnabled() {
    return request<AppView[]>({ url: '/client/site/apps' })
  },
}
