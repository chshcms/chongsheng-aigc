import { request } from './http'
import type { PaymentConfig, PaymentConfigView } from './billing'
import type { PageResult } from './types'

export interface SiteDomainInfo {
  domain: string
  primary: boolean
  verified: boolean
}

export interface SiteAgreement {
  key: string
  title: string
  content: string
}

/** 站点常见问题条目 */
export interface SiteFaq {
  question: string
  answer: string
}

/** 站点客服信息，C 端「联系我们」与帮助中心展示 */
export interface SiteSupport {
  phone: string
  email: string
  wechat: string
  /** 客服微信二维码图片地址 */
  wechatQr: string
  qq: string
  workTime: string
}

/** 邀请有礼配置 */
export interface SiteInviteConfig {
  enabled: boolean
  /** 邀请人奖励（元） */
  inviterReward: number
  /** 被邀请人奖励（元） */
  inviteeReward: number
  /** 邀请规则说明 */
  rule: string
}

export interface SiteView {
  id: string
  code: string
  name: string
  title: string
  logo: string
  description: string
  themeColor: string
  icpFiling: string
  policeFiling: string
  announcement: string
  aiMode: string
  status: string
  allowRegister: boolean
  registerType: 'phone' | 'email' | string
  /** 顶部导航消息是否展示未读数，默认 true */
  showUnreadBadge: boolean
  /** 站点协议列表，C 端登录注册页展示并勾选同意 */
  agreements: SiteAgreement[]
  /** 站点常见问题，C 端常见问题页展示 */
  faqs: SiteFaq[]
  /** 站点客服信息，C 端「联系我们」页展示 */
  support: SiteSupport
  /** 邀请有礼配置，C 端邀请页展示奖励规则 */
  invite: SiteInviteConfig
  /** 注册是否需要短信/邮箱验证码（对应通道已启用） */
  verifyCodeRequired: boolean
  /** 验证码通道：sms / email，未开启为空 */
  verifyCodeChannel: '' | 'sms' | 'email' | string
  domains: SiteDomainInfo[]
}

export interface SiteDomain {
  id: string
  tenantId: string
  domain: string
  type: string
  primary: boolean
  verified: boolean
  remark: string
  createdAt: string
  updatedAt: string
}

export interface UpdateSitePayload {
  name?: string
  title?: string
  logo?: string
  description?: string
  themeColor?: string
  icpFiling?: string
  policeFiling?: string
  announcement?: string
  allowRegister?: boolean
  allowGuest?: boolean
  /** 顶部导航消息是否展示未读数 */
  showUnreadBadge?: boolean
  agreements?: SiteAgreement[]
  faqs?: SiteFaq[]
  support?: SiteSupport
}

export interface DomainPayload {
  domain?: string
  type?: string
  primary?: boolean
  remark?: string
  verified?: boolean
}

export interface SiteSupportInfo {
  tenantName?: string
  expireAt: string | null
  expireState: string
  graceUntil: string | null
  supportWechatQr: string
  supportPhone: string
}

export interface SMSConfigView {
  enabled: boolean
  provider: string
  accessKeyId: string
  region: string
  signName: string
  templateCode: string
  hasAccessKeySecret: boolean
}

export interface MailConfigView {
  enabled: boolean
  host: string
  port: number
  encryption: string
  username: string
  fromName: string
  fromAddress: string
  hasPassword: boolean
}

export interface RegistrationConfigView {
  registerType: 'phone' | 'email' | string
  allowRegister: boolean
  sms: SMSConfigView
  mail: MailConfigView
}

export interface RegistrationConfigPayload {
  registerType: string
  allowRegister?: boolean
  sms: {
    enabled: boolean
    provider: string
    accessKeyId: string
    accessKeySecret?: string
    region: string
    signName: string
    templateCode: string
  }
  mail: {
    enabled: boolean
    host: string
    port: number
    encryption: string
    username: string
    password?: string
    fromName: string
    fromAddress: string
  }
}

/** 站点附件存储驱动 */
export type SiteStorageDriver = 'local' | 'minio' | 'oss' | 'cos' | 'qiniu' | 'ftp'

/** 附件存储配置视图：密钥只回显是否已配置，不返回明文 */
export interface SiteStorageConfig {
  driver: SiteStorageDriver
  endpoint: string
  region: string
  bucket: string
  accessKey: string
  hasSecret: boolean
  useSSL: boolean
  publicBaseURL: string
  ftpHost: string
  ftpPort: number
  ftpUser: string
  hasFtpPass: boolean
  ftpPrefix: string
}

/** 附件存储配置保存入参：密钥留空表示保留已保存的值 */
export interface SiteStorageConfigPayload {
  driver: SiteStorageDriver
  endpoint?: string
  region?: string
  bucket?: string
  accessKey?: string
  secretKey?: string
  useSSL?: boolean
  publicBaseURL?: string
  ftpHost?: string
  ftpPort?: number
  ftpUser?: string
  ftpPass?: string
  ftpPrefix?: string
}

/** AI 合规水印配置：显示水印绘制在图片/视频/音频上，隐式水印写入文件元数据。 */
export interface SiteWatermarkConfig {
  explicitEnabled: boolean
  explicitText: string
  implicitEnabled: boolean
  /** 会员是否默认显示水印 */
  memberShow: boolean
  /** C 端可关闭显示水印的范围：all 所有用户，member 仅会员 */
  closeScope: 'all' | 'member'
}

export const siteApi = {
  // 当前站点（运营端）
  get() {
    return request<SiteView>({ url: '/admin/site' })
  },
  update(payload: UpdateSitePayload) {
    return request<SiteView>({ url: '/admin/site', method: 'PUT', data: payload })
  },
  domains() {
    // 站点侧域名仅可查看，绑定/解绑/验证由平台统一处理。
    return request<SiteDomain[]>({ url: '/admin/site/domains' })
  },
  // 用户注册方式与短信/邮箱发送配置。
  registrationConfig() {
    return request<RegistrationConfigView>({ url: '/admin/site/registration' })
  },
  saveRegistrationConfig(payload: RegistrationConfigPayload) {
    return request<RegistrationConfigView>({ url: '/admin/site/registration', method: 'PUT', data: payload })
  },
  // 邀请有礼：好友注册后双方获得钱包余额奖励。
  inviteConfig() {
    return request<SiteInviteConfig>({ url: '/admin/site/invite' })
  },
  saveInviteConfig(payload: SiteInviteConfig) {
    return request<SiteInviteConfig>({ url: '/admin/site/invite', method: 'PUT', data: payload })
  },
  // 附件存储方式：本机 / 阿里 OSS / 腾讯云 / 七牛云 / FTP，切换即时生效。
  storageConfig() {
    return request<SiteStorageConfig>({ url: '/admin/site/storage' })
  },
  saveStorageConfig(payload: SiteStorageConfigPayload) {
    return request<SiteStorageConfig>({ url: '/admin/site/storage', method: 'PUT', data: payload })
  },
  // AI 合规水印：显示水印、隐式水印与会员策略。
  watermarkConfig() {
    return request<SiteWatermarkConfig>({ url: '/admin/site/watermark' })
  },
  saveWatermarkConfig(payload: SiteWatermarkConfig) {
    return request<SiteWatermarkConfig>({ url: '/admin/site/watermark', method: 'PUT', data: payload })
  },
  // 站点续期：租户到期状态与平台客服联系方式。
  support() {
    return request<SiteSupportInfo>({ url: '/admin/support' })
  },
  // 过期页公开信息：租户过期后后台接口会被拦截，按站点编码读取到期状态与客服联系方式。
  publicSupport(code: string) {
    return request<SiteSupportInfo>({
      url: '/client/site/support',
      params: { code },
      headers: { 'X-No-Tenant': '1' },
    })
  },
  // 站点品牌图片上传（Logo 等）。
  uploadAsset(file: File) {
    const data = new FormData()
    data.append('file', file)
    return request<{ url: string }>({ url: '/admin/site/assets', method: 'POST', data })
  },
  // 站点收款配置：与平台系统设置中的收款接口一致，按租户独立保存。
  paymentConfig() {
    return request<PaymentConfigView>({ url: '/admin/billing/payment/config' })
  },
  savePaymentConfig(payload: PaymentConfig) {
    return request<PaymentConfigView>({ url: '/admin/billing/payment/config', method: 'PUT', data: payload })
  },
  // 平台侧
  platformGet(tenantId: string) {
    return request<SiteView>({ url: `/platform/tenants/${tenantId}/site` })
  },
  platformUpdate(tenantId: string, payload: UpdateSitePayload) {
    return request<SiteView>({ url: `/platform/tenants/${tenantId}/site`, method: 'PUT', data: payload })
  },
  platformDomains(tenantId: string) {
    return request<SiteDomain[]>({ url: `/platform/tenants/${tenantId}/domains` })
  },
  platformAddDomain(tenantId: string, payload: DomainPayload) {
    return request<SiteDomain>({ url: `/platform/tenants/${tenantId}/domains`, method: 'POST', data: payload })
  },
  platformUpdateDomain(id: string, payload: DomainPayload) {
    return request<SiteDomain>({ url: `/platform/domains/${id}`, method: 'PUT', data: payload })
  },
  platformDeleteDomain(id: string) {
    return request<null>({ url: `/platform/domains/${id}`, method: 'DELETE' })
  },
  // 站点前台（公开）：按访问域名解析站点，不携带本地缓存的站点编码。
  publicSite() {
    return request<SiteView>({ url: '/client/site', headers: { 'X-No-Tenant': '1' } })
  },
}

export interface EndUserView {
  id: string
  phone: string
  email: string
  nickname: string
  avatar: string
  level: string
  status: string
  lastLoginAt?: string | null
  createdAt: string
  walletBalance: number
  totalRecharge: number
  totalSpend: number
  planCode: string
  planName: string
  planExpireAt?: string | null
}

export interface EndUserStats {
  total: number
  today: number
  disabled: number
}

export const endUserApi = {
  list(
    params: {
      page?: number
      pageSize?: number
      keyword?: string
      status?: string
      planCode?: string
      createdFrom?: string
      createdTo?: string
    } = {},
  ) {
    return request<PageResult<EndUserView>>({ url: '/admin/end-users', params })
  },
  summary() {
    return request<EndUserStats>({ url: '/admin/end-users/summary' })
  },
  update(id: string, payload: { nickname?: string; avatar?: string; status?: string }) {
    return request<EndUserView>({ url: `/admin/end-users/${id}`, method: 'PUT', data: payload })
  },
  resetPassword(id: string, password: string) {
    return request<null>({ url: `/admin/end-users/${id}/reset-password`, method: 'POST', data: { password } })
  },
  remove(id: string) {
    return request<null>({ url: `/admin/end-users/${id}`, method: 'DELETE' })
  },
}

export interface ClientAuthResult {
  accessToken: string
  refreshToken?: string
  expiresIn: number
  user: { id: string; name: string; avatar: string; permissions: string[] }
  tenant?: { id: string; code: string; name: string; aiMode: string }
}

export interface ClientRegisterPayload {
  phone?: string
  email?: string
  password: string
  nickname?: string
  /** 站点开启验证码注册时必填 */
  code?: string
  /** 邀请码，通过邀请链接注册时携带 */
  inviteCode?: string
}

/** 邀请有礼概览 */
export interface ClientInviteSummary {
  enabled: boolean
  /** 当前用户专属邀请码 */
  code: string
  inviterReward: number
  inviteeReward: number
  rule: string
  /** 已成功邀请人数 */
  invitedCount: number
  /** 累计获得的邀请奖励（元） */
  totalReward: number
}

/** C 端用户显示水印偏好：非会员强制显示，会员可按站点策略关闭。 */
export interface ClientWatermarkPref {
  isMember: boolean
  canClose: boolean
  enabled: boolean
}

export const clientAuthApi = {
  register(payload: ClientRegisterPayload) {
    return request<ClientAuthResult>({ url: '/client/auth/register', method: 'POST', data: payload })
  },
  // 发送注册验证码（短信 / 邮箱），返回实际使用的通道与有效期。
  sendVerifyCode(payload: { account?: string; phone?: string; email?: string }) {
    return request<{ channel: string; expireIn: number }>({
      url: '/client/auth/verify-code',
      method: 'POST',
      data: payload,
    })
  },
  // 发送找回密码验证码，通道按账号类型自动选择。
  sendResetCode(payload: { account?: string; phone?: string; email?: string }) {
    return request<{ channel: string; expireIn: number }>({
      url: '/client/auth/reset-code',
      method: 'POST',
      data: payload,
    })
  },
  // 校验验证码并重置登录密码。
  resetPassword(payload: { account: string; code: string; password: string }) {
    return request<{ ok: boolean }>({ url: '/client/auth/reset-password', method: 'POST', data: payload })
  },
  login(payload: { identifier: string; password: string }) {
    return request<ClientAuthResult>({ url: '/client/auth/login', method: 'POST', data: payload })
  },
  refresh(refreshToken: string) {
    return request<ClientAuthResult>({ url: '/client/auth/refresh', method: 'POST', data: { refreshToken } })
  },
  profile() {
    return request<EndUserView>({ url: '/client/auth/profile' })
  },
  // 邀请有礼：当前用户的邀请码、邀请人数与累计奖励。
  inviteSummary() {
    return request<ClientInviteSummary>({ url: '/client/invite/summary' })
  },
  // 修改当前 C 端用户昵称 / 头像。
  updateProfile(payload: { nickname?: string; avatar?: string }) {
    return request<EndUserView>({ url: '/client/auth/profile', method: 'PUT', data: payload })
  },
  // 修改登录密码。
  changePassword(payload: { oldPassword: string; newPassword: string }) {
    return request<{ ok: boolean }>({ url: '/client/auth/password', method: 'POST', data: payload })
  },
  // AI 合规显示水印偏好：会员可手动开启/关闭。
  watermark() {
    return request<ClientWatermarkPref>({ url: '/client/auth/watermark' })
  },
  updateWatermark(enabled: boolean) {
    return request<ClientWatermarkPref>({ url: '/client/auth/watermark', method: 'PUT', data: { enabled } })
  },
  // 上传头像，返回可访问地址。
  uploadAvatar(file: File) {
    const data = new FormData()
    data.append('file', file)
    return request<{ url: string }>({ url: '/client/site/avatar', method: 'POST', data })
  },
  logout() {
    return request<null>({ url: '/client/auth/logout', method: 'POST' })
  },
}
