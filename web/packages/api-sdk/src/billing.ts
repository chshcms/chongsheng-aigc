import { request } from './http'
import type { PageResult } from './types'

export interface BillingPlan {
  id: string
  code: string
  name: string
  description: string
  price: number
  periodDays: number
  quota: Record<string, number>
  features: string[]
  status: string
  sort: number
  createdAt: string
  updatedAt: string
}

export interface BillingPrice {
  id: string
  capability: string
  model: string
  variant: string
  unit: string
  costPrice: number
  inboundPrice: number
  retailPrice: number
  suggestPrice: number
  version: string
  status: string
  createdAt: string
  updatedAt: string
}

export interface BillingWallet {
  id: string
  balance: number
  totalRecharge: number
  totalSpend: number
  currency: string
}

export interface BillingQuota {
  capability: string
  unit: string
  limit: number
  used: number
  remaining: number
}

export interface BillingSubscription {
  id: string
  planCode: string
  planName: string
  status: string
  active: boolean
  startedAt: string
  expireAt: string | null
  planPrice: number
  quota: BillingQuota[]
}

export interface CapabilityCost {
  capability: string
  requests: number
  quantity: number
  inboundAmount: number
  retailAmount: number
}

export interface BillingUsageStats {
  requests: number
  quantity: number
  costAmount: number
  inboundAmount: number
  retailAmount: number
  byCapability: CapabilityCost[]
}

export interface BillingTrendPoint {
  date: string
  requests: number
  quantity: number
  retailAmount: number
  tokensIn: number
  tokensOut: number
}

export interface BillingSummary {
  wallet: BillingWallet
  subscription: BillingSubscription | null
  month: BillingUsageStats
}

export interface BillingLedger {
  id: string
  accountScope: string
  type: string
  amount: number
  balanceAfter: number
  capability: string
  refType: string
  refId: string
  remark: string
  createdAt: string
}

export interface BillingOrder {
  id: string
  orderNo: string
  kind: string
  planCode: string
  planName?: string
  amount: number
  status: string
  channel: string
  remark: string
  paidAt: string | null
  createdAt: string
  tenantId?: string
  tenantName?: string
}

export interface BillingUsage {
  id: string
  requestId: string
  capability: string
  scene: string
  provider: string
  model: string
  quantity: number
  unit: string
  quotaUsed: number
  tokensIn: number
  tokensOut: number
  priceVersion: string
  unitInbound: number
  unitRetail: number
  costAmount: number
  inboundAmount: number
  retailAmount: number
  walletAmount?: number
  walletQuantity?: number
  status: string
  createdAt: string
  source?: string
  clientQuotaUsed?: number
  clientCharge?: number
  tenantName?: string
}

export interface TenantUsageRow {
  tenantId: string
  tenantName: string
  requests: number
  inbound: number
  retail: number
}

export interface BillingOverview {
  tenantCount: number
  activeSubscriptions: number
  walletBalance: number
  monthRecharge: number
  pendingOrders: number
  paidOrders: number
  month: BillingUsageStats
  topTenants: TenantUsageRow[]
  platformMargin: number
}

export interface QuotePayload {
  capability: string
  model?: string
  variant?: string
  unit?: string
  quantity?: number
}

export interface QuoteResult {
  capability: string
  model: string
  variant: string
  unit: string
  quantity: number
  priceItemId: string
  priceVersion: string
  unitCost: number
  unitInbound: number
  unitRetail: number
  costAmount: number
  inboundAmount: number
  retailAmount: number
  grossMargin: number
}

export interface ReconcileRow {
  tenantId: string
  tenantName: string
  walletBalance: number
  ledgerNet: number
  diff: number
}

export interface PaymentChannelConfig {
  enabled: boolean
  // 支付宝下单接口：auto 自动适应（默认，电脑用电脑网站、手机用手机网站）/ face 当面付 / page 电脑网站 / wap 手机网站。
  method?: string
  appId: string
  mchId: string
  privateKey?: string
  publicKey?: string
  apiKey?: string
  certSerialNo?: string
}

export interface PaymentChannelView {
  enabled: boolean
  method: string
  appId: string
  mchId: string
  publicKey: string
  certSerialNo: string
  hasPrivateKey: boolean
  hasApiKey: boolean
}

export interface PaymentConfig {
  alipay: PaymentChannelConfig
  wechat: PaymentChannelConfig
}

export interface PaymentConfigView {
  alipay: PaymentChannelView
  wechat: PaymentChannelView
}

export interface BillingAlert {
  id: string
  tenantId: string
  kind: string
  level: string
  message: string
  refId: string
  status: string
  createdAt: string
}

export interface ReconcileResult {
  checkedAt: string
  walletRows: ReconcileRow[]
  walletIssues: number
  platformLedger: number
  platformUsage: number
  platformDiff: number
  healthy: boolean
  alerts: BillingAlert[]
}

export interface PaymentIntent {
  provider: string
  orderId: string
  orderNo: string
  amount: number
  payUrl: string
  qrCode: string
  qrContent: string
  tradeNo: string
  channel: string
  enabled: boolean
  remark: string
  expiresAt?: string
}

export interface SavePlanPayload {
  code: string
  name: string
  description?: string
  price: number
  periodDays: number
  quota: Record<string, number>
  features: string[]
  status?: string
  sort?: number
}

export interface SavePricePayload {
  capability: string
  model?: string
  variant?: string
  unit?: string
  costPrice: number
  inboundPrice: number
  retailPrice?: number
  suggestPrice?: number
  status?: string
}

// 输入类型价格：文本/图片/视频/音频，租户可覆盖对应零售价。
export interface TenantModelInputPrice {
  type: string
  label: string
  unit: string
  costPrice: number
  inboundPrice: number
  suggestPrice: number
  retailPrice: number
  customized: boolean
}

// 租户模型价目：平台维护成本价/进件价/建议零售价，租户维护输出与输入零售价。
export interface TenantModelPrice {
  provider: string
  providerName: string
  capability: string
  model: string
  modelName: string
  variant: string
  unit: string
  costPrice: number
  inboundPrice: number
  suggestPrice: number
  retailPrice: number
  inputs: TenantModelInputPrice[]
  customized: boolean
}

export interface SaveTenantModelPricePayload {
  provider: string
  capability: string
  model: string
  variant: string
  retailPrice: number
  // 按输入类型覆盖的零售价，仅提交平台已配置的输入档位。
  inputRetailPrices?: Record<string, number>
}

export interface ClientBillingSummary {
  mode: string
  subscription: ClientSubscriptionSummary | null
  wallet: BillingWallet | null
  month: BillingUsageStats
  recent: BillingUsage[]
}

// ---------- 租户 C 端计费 ----------

export interface ClientBillingConfig {
  mode: string
  allowRecharge: boolean
  fallbackShared: boolean
  aiMode: string
}

export interface SaveClientConfigPayload {
  mode: string
  allowRecharge: boolean
  fallbackShared: boolean
}

export interface ClientPlan {
  id: string
  code: string
  name: string
  description: string
  price: number
  periodDays: number
  quota: Record<string, number>
  features: string[]
  status: string
  sort: number
  createdAt: string
  updatedAt: string
}

export interface SaveClientPlanPayload {
  code: string
  name: string
  description?: string
  price: number
  periodDays: number
  quota: Record<string, number>
  features: string[]
  status?: string
  sort?: number
}

export interface ClientSubscriptionSummary {
  id: string
  planCode: string
  planName: string
  status: string
  active: boolean
  startedAt: string
  expireAt: string | null
  planPrice: number
  quota: BillingQuota[]
}

export interface ClientWallet {
  id: string
  balance: number
  totalRecharge: number
  totalSpend: number
  currency: string
}

export interface ClientLedger {
  id: string
  userType: string
  userId: string
  nickname?: string
  phone?: string
  email?: string
  type: string
  amount: number
  balanceAfter: number
  capability: string
  refType: string
  refId: string
  remark: string
  createdAt: string
}

export interface ClientOrder {
  id: string
  orderNo: string
  userType: string
  userId: string
  nickname?: string
  phone?: string
  email?: string
  kind: string
  planCode: string
  planName?: string
  amount: number
  status: string
  channel: string
  remark: string
  paidAt: string | null
  createdAt: string
  updatedAt: string
}

export interface ClientRedeemCode {
  id: string
  code: string
  kind: 'balance' | 'member'
  amount: number
  planCode: string
  planName: string
  status: string
  batchNo: string
  userType: string
  userId: string
  nickname?: string
  phone?: string
  email?: string
  usedAt: string | null
  expireAt: string | null
  remark: string
  createdAt: string
  updatedAt: string
}

export interface RechargeTrendPoint {
  date: string
  amount: number
  count: number
}

export interface ClientRechargeStats {
  todayAmount: number
  todayCount: number
  monthAmount: number
  monthCount: number
  monthUsers: number
  totalAmount: number
  totalCount: number
  trend: RechargeTrendPoint[]
}

export interface ClientOverview {
  mode: string
  planCount: number
  walletCount: number
  walletBalance: number
  activeMembers: number
  pendingOrders: number
  monthRecharge: number
  monthConsume: number
}

export interface BillingRedeemCode {
  id: string
  code: string
  amount: number
  status: string
  batchNo: string
  tenantId: string
  tenantName: string
  usedAt: string | null
  expireAt: string | null
  remark: string
  createdAt: string
  updatedAt: string
}

export interface RedeemResult {
  code: string
  kind?: 'balance' | 'member'
  amount: number
  balance: number
  planName?: string
  days?: number
  expireAt?: string
}

export const billingApi = {
  // 平台
  overview() {
    return request<BillingOverview>({ url: '/platform/billing/overview' })
  },
  platformTrend(days = 14) {
    return request<BillingTrendPoint[]>({ url: '/platform/billing/trend', params: { days } })
  },
  platformPlans() {
    return request<BillingPlan[]>({ url: '/platform/billing/plans' })
  },
  savePlan(payload: SavePlanPayload, id?: string) {
    return request<BillingPlan>({
      url: id ? `/platform/billing/plans/${id}` : '/platform/billing/plans',
      method: id ? 'PUT' : 'POST',
      data: payload,
    })
  },
  deletePlan(id: string) {
    return request<null>({ url: `/platform/billing/plans/${id}`, method: 'DELETE' })
  },
  platformPrices(capability?: string) {
    return request<BillingPrice[]>({ url: '/platform/billing/prices', params: { capability } })
  },
  savePrice(payload: SavePricePayload, id?: string) {
    return request<BillingPrice>({
      url: id ? `/platform/billing/prices/${id}` : '/platform/billing/prices',
      method: id ? 'PUT' : 'POST',
      data: payload,
    })
  },
  platformOrders(params: { page?: number; pageSize?: number; status?: string; kind?: string } = {}) {
    return request<PageResult<BillingOrder>>({ url: '/platform/billing/orders', params })
  },
  quote(payload: QuotePayload) {
    return request<QuoteResult>({ url: '/platform/billing/quote', method: 'POST', data: payload })
  },
  reconcile() {
    return request<ReconcileResult>({ url: '/platform/billing/reconcile' })
  },
  alerts(status?: string) {
    return request<BillingAlert[]>({ url: '/platform/billing/alerts', params: { status } })
  },
  closeAlert(id: string) {
    return request<null>({ url: `/platform/billing/alerts/${id}/close`, method: 'POST' })
  },
  platformPaymentIntent(orderId: string) {
    return request<PaymentIntent>({ url: `/platform/billing/orders/${orderId}/pay-intent`, method: 'POST' })
  },
  paymentConfig() {
    return request<PaymentConfigView>({ url: '/platform/billing/payment/config' })
  },
  savePaymentConfig(payload: PaymentConfig) {
    return request<PaymentConfigView>({ url: '/platform/billing/payment/config', method: 'PUT', data: payload })
  },
  payOrder(id: string, remark?: string) {
    return request<BillingOrder>({ url: `/platform/billing/orders/${id}/pay`, method: 'POST', data: { remark } })
  },
  cancelOrder(id: string) {
    return request<null>({ url: `/platform/billing/orders/${id}/cancel`, method: 'POST' })
  },
  platformUsage(params: { page?: number; pageSize?: number; capability?: string } = {}) {
    return request<PageResult<BillingUsage>>({ url: '/platform/billing/usage', params })
  },
  platformRedeemCodes(
    params: { page?: number; pageSize?: number; status?: string; batchNo?: string; keyword?: string } = {},
  ) {
    return request<PageResult<BillingRedeemCode>>({ url: '/platform/billing/redeem-codes', params })
  },
  generateRedeemCodes(payload: { count: number; amount: number; remark?: string; expireAt?: string }) {
    return request<BillingRedeemCode[]>({ url: '/platform/billing/redeem-codes', method: 'POST', data: payload })
  },
  disableRedeemCode(id: string) {
    return request<null>({ url: `/platform/billing/redeem-codes/${id}/disable`, method: 'POST' })
  },

  // 租户
  summary() {
    return request<BillingSummary>({ url: '/admin/billing/summary' })
  },
  trend(days = 7) {
    return request<BillingTrendPoint[]>({ url: '/admin/billing/trend', params: { days } })
  },
  plans() {
    return request<BillingPlan[]>({ url: '/admin/billing/plans' })
  },
  subscribe(planCode: string, channel?: string) {
    return request<BillingOrder>({ url: '/admin/billing/subscribe', method: 'POST', data: { planCode, channel } })
  },
  recharge(amount: number, remark?: string, channel?: string) {
    return request<BillingOrder>({ url: '/admin/billing/recharge', method: 'POST', data: { amount, remark, channel } })
  },
  redeem(code: string) {
    return request<RedeemResult>({ url: '/admin/billing/redeem', method: 'POST', data: { code } })
  },
  orders(params: { page?: number; pageSize?: number; status?: string; kind?: string } = {}) {
    return request<PageResult<BillingOrder>>({ url: '/admin/billing/orders', params })
  },
  orderDetail(id: string) {
    return request<BillingOrder>({ url: `/admin/billing/orders/${id}` })
  },
  cancelOwnOrder(id: string) {
    return request<null>({ url: `/admin/billing/orders/${id}/cancel`, method: 'POST' })
  },
  confirmOrder(id: string, remark: string) {
    return request<BillingOrder>({ url: `/admin/billing/orders/${id}/confirm`, method: 'POST', data: { remark } })
  },
  ledger(params: { page?: number; pageSize?: number; type?: string } = {}) {
    return request<PageResult<BillingLedger>>({ url: '/admin/billing/ledger', params })
  },
  usage(params: { page?: number; pageSize?: number; capability?: string } = {}) {
    return request<PageResult<BillingUsage>>({ url: '/admin/billing/usage', params })
  },
  tenantQuote(payload: QuotePayload) {
    return request<QuoteResult>({ url: '/admin/billing/quote', method: 'POST', data: payload })
  },
  tenantPrices(capability?: string) {
    return request<BillingPrice[]>({ url: '/admin/billing/prices', params: { capability } })
  },
  saveTenantPrice(payload: SavePricePayload, id?: string) {
    return request<BillingPrice>({
      url: id ? `/admin/billing/prices/${id}` : '/admin/billing/prices',
      method: id ? 'PUT' : 'POST',
      data: payload,
    })
  },
  tenantModelPrices(capability?: string) {
    return request<TenantModelPrice[]>({ url: '/admin/billing/model-prices', params: { capability } })
  },
  saveTenantModelPrice(payload: SaveTenantModelPricePayload) {
    return request<TenantModelPrice>({ url: '/admin/billing/model-prices', method: 'PUT', data: payload })
  },
  tenantPaymentIntent(orderId: string) {
    return request<PaymentIntent>({ url: `/admin/billing/orders/${orderId}/pay-intent`, method: 'POST' })
  },
  payChannels() {
    return request<{ alipay: boolean; wechat: boolean }>({ url: '/admin/billing/pay-channels' })
  },

  // 租户：C 端计费
  clientConfig() {
    return request<ClientBillingConfig>({ url: '/admin/billing/client/config' })
  },
  saveClientConfig(payload: SaveClientConfigPayload) {
    return request<ClientBillingConfig>({ url: '/admin/billing/client/config', method: 'PUT', data: payload })
  },
  clientPlans() {
    return request<ClientPlan[]>({ url: '/admin/billing/client/plans' })
  },
  saveClientPlan(payload: SaveClientPlanPayload, id?: string) {
    return request<ClientPlan>({
      url: id ? `/admin/billing/client/plans/${id}` : '/admin/billing/client/plans',
      method: id ? 'PUT' : 'POST',
      data: payload,
    })
  },
  deleteClientPlan(id: string) {
    return request<null>({ url: `/admin/billing/client/plans/${id}`, method: 'DELETE' })
  },
  clientOrders(
    params: { page?: number; pageSize?: number; status?: string; userType?: string; keyword?: string } = {},
  ) {
    return request<PageResult<ClientOrder>>({ url: '/admin/billing/client/orders', params })
  },
  payClientOrder(id: string) {
    return request<ClientOrder>({ url: `/admin/billing/client/orders/${id}/pay`, method: 'POST' })
  },
  clientRedeemCodes(params: { page?: number; pageSize?: number; status?: string; keyword?: string } = {}) {
    return request<PageResult<ClientRedeemCode>>({ url: '/admin/billing/client/redeem-codes', params })
  },
  generateClientRedeemCodes(payload: { count: number; kind?: 'balance' | 'member'; amount?: number; planCode?: string; remark?: string; expireAt?: string }) {
    return request<ClientRedeemCode[]>({ url: '/admin/billing/client/redeem-codes', method: 'POST', data: payload })
  },
  disableClientRedeemCode(id: string) {
    return request<null>({ url: `/admin/billing/client/redeem-codes/${id}/disable`, method: 'POST' })
  },
  // 重新启用已停用的卡密
  enableClientRedeemCode(id: string) {
    return request<null>({ url: `/admin/billing/client/redeem-codes/${id}/enable`, method: 'POST' })
  },
  grantClientWallet(payload: { userType?: string; userId: string; amount: number; remark?: string }) {
    return request<ClientWallet>({ url: '/admin/billing/client/wallet/grant', method: 'POST', data: payload })
  },
  clientLedger(params: { page?: number; pageSize?: number; userType?: string; userId?: string; keyword?: string } = {}) {
    return request<PageResult<ClientLedger>>({ url: '/admin/billing/client/ledger', params })
  },
  // 赠送余额时按昵称、手机号、邮箱搜索 C 端用户。
  searchClientUsers(keyword?: string) {
    return request<{ id: string; nickname: string; phone: string; email: string }[]>({
      url: '/admin/billing/client/users',
      params: { keyword },
    })
  },
  clientOverview() {
    return request<ClientOverview>({ url: '/admin/billing/client/overview' })
  },
  clientRechargeStats(days = 7) {
    return request<ClientRechargeStats>({ url: '/admin/billing/client/recharge-stats', params: { days } })
  },
}

export const clientBillingApi = {
  summary() {
    return request<ClientBillingSummary>({ url: '/client/billing/summary' })
  },
  usage(params: { page?: number; pageSize?: number; capability?: string } = {}) {
    return request<PageResult<BillingUsage>>({ url: '/client/billing/usage', params })
  },
  config() {
    return request<ClientBillingConfig>({ url: '/client/billing/client/config' })
  },
  plans() {
    return request<ClientPlan[]>({ url: '/client/billing/client/plans' })
  },
  createOrder(payload: { kind: string; planCode?: string; amount?: number; channel?: string }) {
    return request<ClientOrder>({ url: '/client/billing/client/orders', method: 'POST', data: payload })
  },
  // 发起在线支付：支付宝返回收银台地址，微信返回二维码；未开启时 enabled=false。
  payIntent(orderId: string) {
    return request<PaymentIntent>({
      url: `/client/billing/client/orders/${orderId}/pay-intent`,
      method: 'POST',
    })
  },
  orders(params: { page?: number; pageSize?: number; status?: string } = {}) {
    return request<PageResult<ClientOrder>>({ url: '/client/billing/client/orders', params })
  },
  wallet() {
    return request<ClientWallet>({ url: '/client/billing/client/wallet' })
  },
  ledger(params: { page?: number; pageSize?: number } = {}) {
    return request<PageResult<ClientLedger>>({ url: '/client/billing/client/ledger', params })
  },
  redeem(code: string) {
    return request<RedeemResult>({ url: '/client/billing/client/redeem', method: 'POST', data: { code } })
  },
}
