<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import {
  siteApi,
  type PaymentConfig,
  type PaymentConfigView,
  type RegistrationConfigPayload,
  type RegistrationConfigView,
  type SiteDomain,
  type SiteView,
} from '@cs/api-sdk'

const loading = ref(false)
const saving = ref(false)
const site = ref<SiteView | null>(null)
const domains = ref<SiteDomain[]>([])
const logoInput = ref<HTMLInputElement | null>(null)
const logoUploading = ref(false)

const form = reactive({
  name: '',
  title: '',
  logo: '',
  description: '',
  icpFiling: '',
  policeFiling: '',
  allowRegister: true,
  showUnreadBadge: true,
})

// 客服信息：C 端「联系我们」与帮助中心展示，独立保存。
const supportSaving = ref(false)
const qrInput = ref<HTMLInputElement | null>(null)
const qrUploading = ref(false)
const support = reactive({
  phone: '',
  email: '',
  wechat: '',
  wechatQr: '',
  qq: '',
  workTime: '',
})

// 收款配置：与总后台系统设置一致，按当前站点独立保存。
const payTab = ref('alipay')
const payLoading = ref(false)
const paySaving = ref(false)
const paymentMeta = ref<PaymentConfigView | null>(null)
const payment = reactive<PaymentConfig>({
  alipay: {
    enabled: false, method: 'auto', appId: '', mchId: '', privateKey: '', publicKey: '',
    apiKey: '', certSerialNo: '',
  },
  wechat: {
    enabled: false, appId: '', mchId: '', privateKey: '', publicKey: '',
    apiKey: '', certSerialNo: '',
  },
})

async function load() {
  loading.value = true
  try {
    const [profile, list] = await Promise.all([siteApi.get(), siteApi.domains()])
    site.value = profile
    domains.value = list
    Object.assign(form, {
      name: profile.name,
      title: profile.title,
      logo: profile.logo,
      description: profile.description,
      icpFiling: profile.icpFiling,
      policeFiling: profile.policeFiling || '',
      allowRegister: profile.allowRegister,
      showUnreadBadge: profile.showUnreadBadge !== false,
    })
    Object.assign(support, {
      phone: profile.support?.phone || '',
      email: profile.support?.email || '',
      wechat: profile.support?.wechat || '',
      wechatQr: profile.support?.wechatQr || '',
      qq: profile.support?.qq || '',
      workTime: profile.support?.workTime || '',
    })
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '站点信息加载失败')
  } finally {
    loading.value = false
  }
}

async function loadPayment() {
  payLoading.value = true
  try {
    const view = await siteApi.paymentConfig()
    paymentMeta.value = view
    payment.alipay.enabled = view.alipay.enabled
    payment.alipay.method = view.alipay.method || 'auto'
    payment.alipay.appId = view.alipay.appId
    payment.alipay.publicKey = view.alipay.publicKey
    payment.wechat.enabled = view.wechat.enabled
    payment.wechat.appId = view.wechat.appId
    payment.wechat.mchId = view.wechat.mchId
    payment.wechat.publicKey = view.wechat.publicKey
    payment.wechat.certSerialNo = view.wechat.certSerialNo
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '收款配置加载失败')
  } finally {
    payLoading.value = false
  }
}

// 注册方式与消息发送配置。
const msgTab = ref('sms')
const regLoading = ref(false)
const regSaving = ref(false)
const regMeta = ref<RegistrationConfigView | null>(null)
const registration = reactive<RegistrationConfigPayload>({
  registerType: 'phone',
  sms: {
    enabled: false, provider: 'aliyun', accessKeyId: '', accessKeySecret: '',
    region: '', signName: '', templateCode: '',
  },
  mail: {
    enabled: false, host: '', port: 465, encryption: 'ssl', username: '',
    password: '', fromName: '', fromAddress: '',
  },
})

const isSmsbao = computed(() => registration.sms.provider === 'smsbao')

// 注册方式切换时，下方消息配置标签随之切换。
watch(
  () => registration.registerType,
  (value) => {
    msgTab.value = value === 'email' ? 'mail' : 'sms'
  },
)

async function loadRegistration() {
  regLoading.value = true
  try {
    const view = await siteApi.registrationConfig()
    regMeta.value = view
    registration.registerType = view.registerType || 'phone'
    form.allowRegister = view.allowRegister
    msgTab.value = registration.registerType === 'email' ? 'mail' : 'sms'
    Object.assign(registration.sms, {
      enabled: view.sms.enabled,
      provider: view.sms.provider || 'aliyun',
      accessKeyId: view.sms.accessKeyId,
      accessKeySecret: '',
      region: view.sms.region,
      signName: view.sms.signName,
      templateCode: view.sms.templateCode,
    })
    Object.assign(registration.mail, {
      enabled: view.mail.enabled,
      host: view.mail.host,
      port: view.mail.port || 465,
      encryption: view.mail.encryption || 'ssl',
      username: view.mail.username,
      password: '',
      fromName: view.mail.fromName,
      fromAddress: view.mail.fromAddress,
    })
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '注册与消息配置加载失败')
  } finally {
    regLoading.value = false
  }
}

async function saveRegistration() {
  regSaving.value = true
  try {
    const view = await siteApi.saveRegistrationConfig({
      registerType: registration.registerType,
      allowRegister: form.allowRegister,
      sms: { ...registration.sms },
      mail: { ...registration.mail },
    })
    regMeta.value = view
    registration.sms.accessKeySecret = ''
    registration.mail.password = ''
    ElMessage.success('注册与消息配置已保存')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    regSaving.value = false
  }
}

async function onLogoChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  logoUploading.value = true
  try {
    const res = await siteApi.uploadAsset(file)
    form.logo = res.url
    ElMessage.success('Logo 已上传，记得保存基础信息')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : 'Logo 上传失败')
  } finally {
    logoUploading.value = false
  }
}

async function onQrChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  qrUploading.value = true
  try {
    const res = await siteApi.uploadAsset(file)
    support.wechatQr = res.url
    ElMessage.success('二维码已上传，记得保存客服信息')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '二维码上传失败')
  } finally {
    qrUploading.value = false
  }
}

async function save() {
  if (!form.name.trim()) {
    ElMessage.warning('站点名称不能为空')
    return
  }
  saving.value = true
  try {
    site.value = await siteApi.update({ ...form })
    ElMessage.success('站点设置已保存')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

async function saveSupport() {
  supportSaving.value = true
  try {
    site.value = await siteApi.update({ support: { ...support } })
    ElMessage.success('客服信息已保存')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    supportSaving.value = false
  }
}

async function savePayment() {
  paySaving.value = true
  try {
    const view = await siteApi.savePaymentConfig({
      alipay: { ...payment.alipay },
      wechat: { ...payment.wechat },
    })
    paymentMeta.value = view
    payment.alipay.privateKey = ''
    payment.wechat.privateKey = ''
    payment.wechat.apiKey = ''
    ElMessage.success('收款接口配置已保存')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    paySaving.value = false
  }
}

onMounted(() => {
  void load()
  void loadPayment()
  void loadRegistration()
})
</script>

<template>
  <div class="page-container" v-loading="loading">
    <section class="page-head">
      <div>
        <h2>站点设置</h2>
        <p>这里配置本站点对 C 端用户展示的品牌与注册策略，独立于平台与其他站点；域名由平台统一绑定。</p>
      </div>
    </section>

    <div class="grid">
      <section class="cs-card panel">
        <h3>基础信息</h3>
        <el-form label-position="top">
          <el-form-item label="站点名称" required>
            <el-input v-model="form.name" maxlength="64" />
          </el-form-item>
          <el-form-item label="站点标题">
            <el-input v-model="form.title" maxlength="128" placeholder="浏览器标题与首页主标题" />
          </el-form-item>
          <el-form-item label="站点 Logo">
            <div class="logo-field">
              <div class="logo-preview">
                <img v-if="form.logo" :src="form.logo" alt="站点 Logo" />
                <span v-else>未上传</span>
              </div>
              <div class="logo-actions">
                <el-button size="small" :loading="logoUploading" @click="logoInput?.click()">上传图片</el-button>
                <el-button v-if="form.logo" size="small" text type="danger" @click="form.logo = ''">移除</el-button>
                <span class="logo-tip">建议 1:1，支持 JPG / PNG / WebP，不超过 5MB</span>
              </div>
              <input ref="logoInput" class="logo-input" type="file" accept="image/*" @change="onLogoChange" />
            </div>
          </el-form-item>
          <el-form-item label="站点简介">
            <el-input v-model="form.description" type="textarea" :rows="3" maxlength="255" show-word-limit />
          </el-form-item>
          <el-form-item label="ICP 备案号">
            <el-input v-model="form.icpFiling" maxlength="64" placeholder="展示在页脚" />
          </el-form-item>
          <el-form-item label="公安备案号">
            <el-input v-model="form.policeFiling" maxlength="64" placeholder="如：京公网安备 11000002000001 号" />
          </el-form-item>
          <el-form-item label="顶部导航消息未读数">
            <el-switch v-model="form.showUnreadBadge" active-text="显示" inactive-text="隐藏" />
            <div class="form-hint">关闭后，用户端顶部导航的「消息」不再展示未读数角标。</div>
          </el-form-item>
        </el-form>
        <el-button v-perm="'admin:site:update'" type="primary" :loading="saving" @click="save">
          保存基础信息
        </el-button>
      </section>

      <section class="cs-card panel">
        <div class="panel-head">
          <div>
            <h3>客服信息</h3>
            <p>展示在用户端「联系我们」页面与帮助中心，方便用户联系站点客服。</p>
          </div>
        </div>
        <el-form label-position="top">
          <el-form-item label="客服电话">
            <el-input v-model="support.phone" maxlength="50" placeholder="如：400-000-0000" />
          </el-form-item>
          <el-form-item label="客服邮箱">
            <el-input v-model="support.email" maxlength="120" placeholder="如：support@example.com" />
          </el-form-item>
          <el-form-item label="客服微信">
            <el-input v-model="support.wechat" maxlength="80" placeholder="客服微信号" />
          </el-form-item>
          <el-form-item label="客服微信二维码">
            <div class="logo-field">
              <div class="logo-preview qr-preview">
                <img v-if="support.wechatQr" :src="support.wechatQr" alt="客服微信二维码" />
                <span v-else>未上传</span>
              </div>
              <div class="logo-actions">
                <el-button size="small" :loading="qrUploading" @click="qrInput?.click()">上传二维码</el-button>
                <el-button v-if="support.wechatQr" size="small" text type="danger" @click="support.wechatQr = ''">
                  移除
                </el-button>
                <span class="logo-tip">建议 1:1 正方形，支持 JPG / PNG，不超过 5MB</span>
              </div>
              <input ref="qrInput" class="logo-input" type="file" accept="image/*" @change="onQrChange" />
            </div>
          </el-form-item>
          <el-form-item label="客服 QQ">
            <el-input v-model="support.qq" maxlength="40" placeholder="客服 QQ 号" />
          </el-form-item>
          <el-form-item label="服务时间">
            <el-input v-model="support.workTime" maxlength="100" placeholder="如：工作日 9:00 - 18:00" />
          </el-form-item>
        </el-form>
        <el-button v-perm="'admin:site:update'" type="primary" :loading="supportSaving" @click="saveSupport">
          保存客服信息
        </el-button>
      </section>

      <section class="cs-card panel" v-loading="payLoading">
        <div class="panel-head">
          <div>
            <h3>收款配置</h3>
            <p>本站点用户充值与订阅的在线收款，密钥类字段保存后不回显，留空表示保持不变。</p>
          </div>
        </div>
        <el-tabs v-model="payTab" class="pay-tabs">
          <el-tab-pane label="支付宝" name="alipay">
            <div class="pay-channel__head">
              <span>启用支付宝收款</span>
              <el-switch v-model="payment.alipay.enabled" />
            </div>
            <el-form label-position="top" size="default">
              <el-form-item label="下单接口">
                <el-select v-model="payment.alipay.method">
                  <el-option label="自动适应（默认）" value="auto" />
                  <el-option label="手机网站支付" value="wap" />
                  <el-option label="电脑网站支付" value="page" />
                  <el-option label="当面付" value="face" />
                </el-select>
                <div class="form-hint">自动适应：电脑访问使用电脑网站支付，手机访问使用手机网站支付。</div>
              </el-form-item>
              <el-form-item label="AppID">
                <el-input v-model="payment.alipay.appId" placeholder="支付宝开放平台应用 AppID" />
              </el-form-item>
              <el-form-item label="应用私钥">
                <el-input
                  v-model="payment.alipay.privateKey"
                  type="textarea"
                  :rows="3"
                  :placeholder="paymentMeta?.alipay.hasPrivateKey ? '已配置，留空保持不变' : '应用私钥（PKCS8）'"
                />
              </el-form-item>
              <el-form-item label="支付宝公钥">
                <el-input v-model="payment.alipay.publicKey" type="textarea" :rows="3" placeholder="用于验签的支付宝公钥" />
              </el-form-item>
            </el-form>
          </el-tab-pane>

          <el-tab-pane label="微信支付" name="wechat">
            <div class="pay-channel__head">
              <span>启用微信收款</span>
              <el-switch v-model="payment.wechat.enabled" />
            </div>
            <el-form label-position="top" size="default">
              <el-form-item label="商户号">
                <el-input v-model="payment.wechat.mchId" placeholder="微信支付商户号" />
              </el-form-item>
              <el-form-item label="AppID">
                <el-input v-model="payment.wechat.appId" placeholder="公众号 / 小程序 AppID" />
              </el-form-item>
              <el-form-item label="证书序列号">
                <el-input v-model="payment.wechat.certSerialNo" placeholder="商户 API 证书序列号" />
              </el-form-item>
              <el-form-item label="APIv3 密钥">
                <el-input
                  v-model="payment.wechat.apiKey"
                  type="textarea"
                  :rows="3"
                  :placeholder="paymentMeta?.wechat.hasApiKey ? '已配置，留空保持不变' : 'APIv3 密钥'"
                />
              </el-form-item>
              <el-form-item label="商户私钥">
                <el-input
                  v-model="payment.wechat.privateKey"
                  type="textarea"
                  :rows="3"
                  :placeholder="paymentMeta?.wechat.hasPrivateKey ? '已配置，留空保持不变' : 'apiclient_key.pem 内容'"
                />
              </el-form-item>
              <el-form-item label="微信支付公钥（可选）">
                <el-input
                  v-model="payment.wechat.publicKey"
                  type="textarea"
                  :rows="3"
                  placeholder="用于支付回调验签；留空时依赖 APIv3 密钥解密校验"
                />
              </el-form-item>
            </el-form>
          </el-tab-pane>
        </el-tabs>
        <el-button v-perm="'admin:site:update'" type="primary" :loading="paySaving" @click="savePayment">
          保存收款配置
        </el-button>
      </section>

      <section class="cs-card panel registration" v-loading="regLoading">
        <div class="panel-head">
          <div>
            <h3>注册与消息发送</h3>
            <p>设置用户的注册方式，并配置验证码短信与系统邮件的发送通道；密钥类字段保存后不回显，留空表示保持不变。</p>
          </div>
        </div>
        <el-form label-position="top">
          <div class="reg-row">
            <el-form-item label="开放用户注册" class="reg-open">
              <el-switch v-model="form.allowRegister" active-text="允许" inactive-text="关闭" />
            </el-form-item>
            <el-form-item label="用户注册方式" class="reg-type">
              <el-radio-group v-model="registration.registerType">
                <el-radio-button value="phone">手机号</el-radio-button>
                <el-radio-button value="email">邮箱</el-radio-button>
              </el-radio-group>
            </el-form-item>
          </div>
        </el-form>
        <p class="reg-tip">启用短信（手机号注册）或邮箱（邮箱注册）通道后，C 端注册需先获取并填写验证码。</p>
        <el-tabs v-model="msgTab" class="pay-tabs">
          <el-tab-pane label="短信发送配置" name="sms">
            <div class="pay-channel__head">
              <span>启用短信发送</span>
              <el-switch v-model="registration.sms.enabled" />
            </div>
            <el-form label-position="top">
              <div class="msg-grid">
                <el-form-item label="服务商">
                  <el-select v-model="registration.sms.provider">
                    <el-option label="阿里云短信" value="aliyun" />
                    <el-option label="腾讯云短信" value="tencent" />
                    <el-option label="短信宝" value="smsbao" />
                  </el-select>
                </el-form-item>
                <el-form-item :label="isSmsbao ? '短信宝账号' : 'AccessKeyId'">
                  <el-input
                    v-model="registration.sms.accessKeyId"
                    :placeholder="isSmsbao ? '短信宝登录账号' : '短信服务 AccessKeyId'"
                  />
                </el-form-item>
                <el-form-item :label="isSmsbao ? '短信宝密码' : 'AccessKeySecret'">
                  <el-input
                    v-model="registration.sms.accessKeySecret"
                    type="password"
                    show-password
                    :placeholder="regMeta?.sms.hasAccessKeySecret ? '已配置，留空保持不变' : isSmsbao ? '短信宝登录密码' : '短信服务 AccessKeySecret'"
                  />
                </el-form-item>
                <el-form-item v-if="!isSmsbao" label="区域 / Region">
                  <el-input v-model="registration.sms.region" placeholder="如：cn-hangzhou" />
                </el-form-item>
                <el-form-item label="短信签名">
                  <el-input v-model="registration.sms.signName" placeholder="如：崇胜科技" />
                </el-form-item>
                <el-form-item :label="isSmsbao ? '短信内容模板' : '验证码模板编号'">
                  <el-input
                    v-model="registration.sms.templateCode"
                    :placeholder="isSmsbao ? '如：【签名】您的验证码是 {code}' : '如：SMS_123456789'"
                  />
                </el-form-item>
              </div>
            </el-form>
          </el-tab-pane>
          <el-tab-pane label="邮箱发送配置" name="mail">
            <div class="pay-channel__head">
              <span>启用邮箱发送</span>
              <el-switch v-model="registration.mail.enabled" />
            </div>
            <el-form label-position="top">
              <div class="msg-grid">
                <el-form-item label="SMTP 服务器">
                  <el-input v-model="registration.mail.host" placeholder="如：smtp.example.com" />
                </el-form-item>
                <el-form-item label="端口">
                  <el-input-number v-model="registration.mail.port" :min="1" :max="65535" controls-position="right" style="width: 100%" />
                </el-form-item>
                <el-form-item label="加密方式">
                  <el-select v-model="registration.mail.encryption">
                    <el-option label="SSL（465）" value="ssl" />
                    <el-option label="TLS（587）" value="tls" />
                    <el-option label="不加密" value="none" />
                  </el-select>
                </el-form-item>
                <el-form-item label="SMTP 账号">
                  <el-input v-model="registration.mail.username" placeholder="登录 SMTP 的账号" />
                </el-form-item>
                <el-form-item label="SMTP 密码">
                  <el-input
                    v-model="registration.mail.password"
                    type="password"
                    show-password
                    :placeholder="regMeta?.mail.hasPassword ? '已配置，留空保持不变' : '登录 SMTP 的密码或授权码'"
                  />
                </el-form-item>
                <el-form-item label="发件邮箱">
                  <el-input v-model="registration.mail.fromAddress" placeholder="如：no-reply@example.com" />
                </el-form-item>
                <el-form-item label="发件人名称">
                  <el-input v-model="registration.mail.fromName" placeholder="展示在邮件发件人处" />
                </el-form-item>
              </div>
            </el-form>
          </el-tab-pane>
        </el-tabs>
        <el-button v-perm="'admin:site:update'" type="primary" :loading="regSaving" @click="saveRegistration">
          保存注册与消息配置
        </el-button>
      </section>
    </div>

    <section class="cs-card panel domains">
      <div class="panel-head">
        <div>
          <h3>站点域名</h3>
          <p>域名绑定与解绑均由平台统一处理，站点侧仅可查看。</p>
        </div>
        <el-tag effect="plain" type="info">平台统一管理</el-tag>
      </div>
      <el-alert
        class="domain-tip"
        type="info"
        :closable="false"
        show-icon
        title="站点无服务器与解析权限，如需新增或更换域名，请联系平台管理员在总后台操作。"
      />
      <el-table :data="domains" row-key="id" empty-text="平台暂未为该站点绑定域名">
        <el-table-column label="域名" prop="domain" min-width="220" />
        <el-table-column label="主域名" width="100">
          <template #default="{ row }">
            <el-tag v-if="row.primary" size="small" type="success">主域名</el-tag>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column label="创建时间" width="180">
          <template #default="{ row }">{{ new Date(row.createdAt).toLocaleString('zh-CN', { hour12: false }) }}</template>
        </el-table-column>
      </el-table>
    </section>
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

.page-head p,
.panel-head p {
  margin: 6px 0 0;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
  margin-bottom: 16px;
}

@media (max-width: 900px) {
  .grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

.form-hint {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--cs-muted);
}

.panel {
  padding: 18px 20px;
}

.panel h3 {
  margin: 0 0 14px;
  font-size: 15px;
}

.panel-head {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
}

.panel-head > div:first-child {
  margin-right: auto;
}

.panel-head h3 {
  margin-bottom: 0;
}

.pay-channel__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
  font-size: 13px;
  color: var(--cs-muted);
}

.pay-tabs :deep(.el-tabs__content) {
  overflow: visible;
}

.logo-field {
  display: flex;
  align-items: flex-start;
  gap: 12px;
}

.logo-preview {
  width: 64px;
  height: 64px;
  border-radius: 12px;
  overflow: hidden;
  border: 1px dashed var(--cs-line);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  color: var(--cs-muted);
  flex: none;
}

.logo-preview img {
  width: 100%;
  height: 100%;
  object-fit: contain;
  background: #fff;
}

.logo-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.logo-tip {
  font-size: 12px;
  color: var(--cs-muted);
}

.logo-input {
  display: none;
}

.domains {
  padding-bottom: 14px;
}

.registration {
  margin-bottom: 0;
}

.qr-preview {
  width: 96px;
  height: 96px;
}

.reg-tip {
  margin: -4px 0 12px;
  font-size: 12px;
  color: var(--el-text-color-secondary, #909399);
}

.msg-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.reg-row {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
}

.reg-row .reg-open {
  margin-right: 100px;
}

.reg-row .reg-type {
  flex: 1;
  min-width: 260px;
}

.domain-tip {
  margin-bottom: 12px;
}

@media (max-width: 900px) {
  .grid {
    grid-template-columns: 1fr;
  }
}
</style>
