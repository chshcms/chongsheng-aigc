<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import {
  billingApi,
  decorationApi,
  platformMiniappApi,
  tenantApi,
  type MiniAppGlobalSettings,
  type PaymentConfig,
  type PaymentConfigView,
  type SiteStorageConfig,
  type SiteStorageDriver,
  type TenantResolveMode,
} from '@cs/api-sdk'

const loading = ref(false)
const saving = ref(false)
const graceDays = ref(7)
const resolveMode = ref<TenantResolveMode>('code')
const wildcardDomain = ref('')
const supportWechatQr = ref('')
const supportPhone = ref('')
const supportUploading = ref(false)
const supportInput = ref<HTMLInputElement>()

const activeTab = ref('basic')
const payLoading = ref(false)
const paySaving = ref(false)
const payTab = ref('alipay')
const miniappLoading = ref(false)
const miniappSaving = ref(false)
const miniappUploading = ref(false)
const packageInput = ref<HTMLInputElement>()
const miniapp = reactive<MiniAppGlobalSettings>({
  latestVersion: '',
  projectReady: false,
  latestBuildAt: null,
})
const paymentMeta = ref<PaymentConfigView | null>(null)
const storageLoading = ref(false)
const storageSaving = ref(false)
const storageSecret = ref('')
const storageFtpPass = ref('')
const storageForm = reactive<SiteStorageConfig>({
  driver: 'local',
  endpoint: '',
  region: '',
  bucket: '',
  accessKey: '',
  hasSecret: false,
  useSSL: true,
  publicBaseURL: '',
  ftpHost: '',
  ftpPort: 21,
  ftpUser: '',
  hasFtpPass: false,
  ftpPrefix: '',
})
const storageDriverOptions: { value: SiteStorageDriver; label: string }[] = [
  { value: 'local', label: '本机存储' },
  { value: 'oss', label: '阿里云 OSS' },
  { value: 'cos', label: '腾讯云 COS' },
  { value: 'qiniu', label: '七牛云' },
  { value: 'ftp', label: 'FTP 存储' },
]
const storageIsOSS = computed(() => storageForm.driver === 'oss')
const storageIsCloud = computed(() => ['cos', 'qiniu'].includes(storageForm.driver))
const storageIsFtp = computed(() => storageForm.driver === 'ftp')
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

const domainPreview = computed(() => {
  const suffix = wildcardDomain.value.trim().replace(/^\*\./, '').replace(/^\./, '')
  return suffix ? `site-code.${suffix}` : ''
})

async function load() {
  loading.value = true
  try {
    const settings = await tenantApi.getSettings()
    graceDays.value = settings.graceDays
    resolveMode.value = settings.resolveMode
    wildcardDomain.value = settings.wildcardDomain
    supportWechatQr.value = settings.supportWechatQr
    supportPhone.value = settings.supportPhone
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '设置加载失败')
  } finally {
    loading.value = false
  }
}

async function loadPayment() {
  payLoading.value = true
  try {
    const view = await billingApi.paymentConfig()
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

async function savePayment() {
  paySaving.value = true
  try {
    const view = await billingApi.savePaymentConfig({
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

async function loadMiniApp() {
  miniappLoading.value = true
  try {
    applyMiniApp(await platformMiniappApi.settings())
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '小程序配置加载失败')
  } finally {
    miniappLoading.value = false
  }
}

function applyMiniApp(settings: MiniAppGlobalSettings) {
  miniapp.latestVersion = settings.latestVersion
  miniapp.projectReady = settings.projectReady
  miniapp.latestBuildAt = settings.latestBuildAt
}

async function saveMiniApp() {
  miniappSaving.value = true
  try {
    applyMiniApp(await platformMiniappApi.saveSettings({ latestVersion: miniapp.latestVersion.trim() }))
    ElMessage.success('小程序配置已保存')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    miniappSaving.value = false
  }
}

async function onPackageChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (!file.name.toLowerCase().endsWith('.zip')) {
    ElMessage.error('请上传 zip 格式的构建产物')
    return
  }
  miniappUploading.value = true
  try {
    applyMiniApp(await platformMiniappApi.uploadPackage(file))
    ElMessage.success('构建产物已上传并解压')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '上传失败')
  } finally {
    miniappUploading.value = false
  }
}

function formatTime(value: string | null) {
  return value ? new Date(value).toLocaleString() : '—'
}

async function onSupportQrChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  supportUploading.value = true
  try {
    const res = await decorationApi.uploadTemplateAsset(file, 'image')
    supportWechatQr.value = res.url
    ElMessage.success('二维码已上传，点击保存设置后生效')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '上传失败')
  } finally {
    supportUploading.value = false
  }
}

async function save() {
  if (resolveMode.value === 'domain' && !wildcardDomain.value.trim()) {
    ElMessage.warning('请填写泛域名后缀')
    return
  }
  saving.value = true
  try {
    const settings = await tenantApi.saveSettings({
      graceDays: graceDays.value,
      resolveMode: resolveMode.value,
      wildcardDomain: wildcardDomain.value.trim(),
      supportWechatQr: supportWechatQr.value.trim(),
      supportPhone: supportPhone.value.trim(),
    })
    graceDays.value = settings.graceDays
    resolveMode.value = settings.resolveMode
    wildcardDomain.value = settings.wildcardDomain
    supportWechatQr.value = settings.supportWechatQr
    supportPhone.value = settings.supportPhone
    ElMessage.success('系统设置已保存')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

async function loadStorage() {
  storageLoading.value = true
  try {
    const cfg = await tenantApi.storageConfig()
    Object.assign(storageForm, cfg)
    storageSecret.value = ''
    storageFtpPass.value = ''
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '存储配置加载失败')
  } finally {
    storageLoading.value = false
  }
}

async function saveStorage() {
  storageSaving.value = true
  try {
    const cfg = await tenantApi.saveStorageConfig({
      driver: storageForm.driver,
      endpoint: storageForm.endpoint,
      region: storageForm.region,
      bucket: storageForm.bucket,
      accessKey: storageForm.accessKey,
      secretKey: storageSecret.value || undefined,
      // OSS 仅按访问域名接入，未带协议时默认走 HTTPS。
      useSSL: storageForm.driver === 'oss' ? true : storageForm.useSSL,
      publicBaseURL: storageForm.publicBaseURL,
      ftpHost: storageForm.ftpHost,
      ftpPort: storageForm.ftpPort,
      ftpUser: storageForm.ftpUser,
      ftpPass: storageFtpPass.value || undefined,
      ftpPrefix: storageForm.ftpPrefix,
    })
    Object.assign(storageForm, cfg)
    storageSecret.value = ''
    storageFtpPass.value = ''
    ElMessage.success('平台存储配置已保存，新上传立即生效')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    storageSaving.value = false
  }
}

onMounted(() => {
  void load()
  void loadPayment()
  void loadMiniApp()
  void loadStorage()
})
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>系统设置</h2>
        <p>平台级参数，保存后对所有站点生效。</p>
      </div>
    </section>

    <section v-loading="loading" class="cs-card settings-card">
      <el-tabs v-model="activeTab">
        <el-tab-pane label="基础设置" name="basic">
          <div class="section-head">
            <h3>站点到期策略</h3>
            <p>租户站点到期后先进入宽限期，超过宽限期仍未续期将无法登录后台与访问站点。</p>
          </div>
          <el-form label-position="top" class="settings-form">
            <el-form-item label="到期宽限天数">
              <el-input-number v-model="graceDays" :min="0" :max="365" :step="1" />
              <span class="unit">天</span>
            </el-form-item>
            <p class="hint">
              当前规则：到期后仍可使用 {{ graceDays }} 天；设为 0 表示到期立即停用。续期请在「站点管理」中操作。
            </p>

            <el-divider />
          </el-form>

          <div class="section-head">
            <h3>租户区分方式</h3>
            <p>编码区分通过站点编码识别站点；域名区分通过访问域名识别站点。</p>
          </div>
          <el-form label-position="top" class="settings-form">
            <el-form-item label="区分方式">
              <el-radio-group v-model="resolveMode">
                <el-radio-button value="code">编码区分</el-radio-button>
                <el-radio-button value="domain">域名区分</el-radio-button>
              </el-radio-group>
            </el-form-item>
            <template v-if="resolveMode === 'domain'">
              <el-form-item label="泛域名后缀">
                <el-input v-model="wildcardDomain" placeholder="example.com 或 *.example.com" />
              </el-form-item>
              <p class="hint">
                保存后会为每个站点自动生成「站点编码.后缀」的子域名{{ domainPreview ? `，如 ${domainPreview}` : '' }}；
                如需独立域名，可在「站点管理 → 域名」中另行绑定。
              </p>
            </template>
            <p v-else class="hint">编码区分模式下，请在租户登录页填写站点编码后登录。</p>

            <el-divider />

            <div class="section-head">
              <h3>平台客服信息</h3>
              <p>租户后台到期提醒中的「去续期」弹窗会展示客服微信二维码与电话。</p>
            </div>
            <el-form-item label="客服微信二维码">
              <div class="support-upload">
                <img v-if="supportWechatQr" :src="supportWechatQr" class="support-qr" alt="客服微信二维码" />
                <el-input v-model="supportWechatQr" placeholder="图片地址，或点击右侧上传" />
                <input ref="supportInput" type="file" accept="image/*" hidden @change="onSupportQrChange" />
                <el-button
                  v-perm="'platform:setting:update'"
                  :loading="supportUploading"
                  @click="supportInput?.click()"
                >
                  上传
                </el-button>
              </div>
            </el-form-item>
            <el-form-item label="客服电话">
              <el-input v-model="supportPhone" placeholder="如 400-888-8888 或手机号" />
            </el-form-item>

            <el-button v-perm="'platform:setting:update'" type="primary" :loading="saving" @click="save">
              保存设置
            </el-button>
          </el-form>
        </el-tab-pane>

        <el-tab-pane label="收款配置" name="payment">
          <div v-loading="payLoading">
            <div class="section-head">
              <h3>收款接口配置</h3>
              <p>用于租户充值、套餐订阅的在线收款。密钥类字段保存后不回显，留空表示保持不变。</p>
            </div>

            <el-tabs v-model="payTab" class="pay-tabs settings-form">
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
                    <div class="hint">自动适应：电脑访问使用电脑网站支付，手机访问使用手机网站支付。</div>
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

            <el-button v-perm="'platform:billing:payment:manage'" type="primary" :loading="paySaving" @click="savePayment">
              保存收款配置
            </el-button>
          </div>
        </el-tab-pane>

        <el-tab-pane label="附件存储" name="storage">
          <div v-loading="storageLoading">
            <div class="section-head">
              <h3>平台附件存储</h3>
              <p>
                总后台上传的模板素材、平台客服二维码与平台生成的资产使用此存储；未配置时使用服务器本机存储。
                租户站点存储请在租户后台「附件存储」中单独配置。
              </p>
            </div>
            <el-form label-position="top" class="settings-form">
              <el-form-item label="存储方式">
                <el-radio-group v-model="storageForm.driver">
                  <el-radio v-for="opt in storageDriverOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </el-radio>
                </el-radio-group>
              </el-form-item>

              <template v-if="storageIsOSS">
                <el-form-item label="OSS访问域名">
                  <el-input v-model="storageForm.endpoint" placeholder="如 https://oss-cn-hangzhou.aliyuncs.com" />
                  <div class="hint">阿里云 OSS 控制台 Bucket 概览中的「访问域名」，可带 https:// 前缀。</div>
                </el-form-item>
                <el-form-item label="Bucket">
                  <el-input v-model="storageForm.bucket" placeholder="存储桶名称" />
                </el-form-item>
                <el-form-item label="AccessKeyId">
                  <el-input v-model="storageForm.accessKey" placeholder="AccessKey ID" />
                </el-form-item>
                <el-form-item label="AccessKeySecret">
                  <el-input
                    v-model="storageSecret"
                    type="password"
                    show-password
                    :placeholder="storageForm.hasSecret ? '已配置，留空则不修改' : '请输入 AccessKeySecret'"
                  />
                </el-form-item>
              </template>

              <template v-else-if="storageIsCloud">
                <el-form-item label="Region">
                  <el-input v-model="storageForm.region" placeholder="如 cn-hangzhou / ap-guangzhou / cn-east-1" />
                </el-form-item>
                <el-form-item label="Bucket">
                  <el-input v-model="storageForm.bucket" placeholder="存储桶名称" />
                </el-form-item>
                <el-form-item label="AccessKey">
                  <el-input v-model="storageForm.accessKey" placeholder="AccessKey ID" />
                </el-form-item>
                <el-form-item label="SecretKey">
                  <el-input
                    v-model="storageSecret"
                    type="password"
                    show-password
                    :placeholder="storageForm.hasSecret ? '已配置，留空则不修改' : '请输入 SecretKey'"
                  />
                </el-form-item>
                <el-form-item label="Endpoint">
                  <el-input v-model="storageForm.endpoint" placeholder="可选，留空按 Region 自动推导访问地址" />
                </el-form-item>
                <el-form-item label="公网访问地址">
                  <el-input v-model="storageForm.publicBaseURL" placeholder="可选，如 https://cdn.example.com；留空则访问时实时生成临时链接" />
                </el-form-item>
                <el-form-item label="启用 HTTPS">
                  <el-switch v-model="storageForm.useSSL" />
                </el-form-item>
              </template>

              <template v-else-if="storageIsFtp">
                <el-form-item label="主机地址">
                  <el-input v-model="storageForm.ftpHost" placeholder="如 ftp.example.com" />
                </el-form-item>
                <el-form-item label="端口">
                  <el-input-number v-model="storageForm.ftpPort" :min="0" :max="65535" />
                </el-form-item>
                <el-form-item label="账号">
                  <el-input v-model="storageForm.ftpUser" placeholder="FTP 用户名" />
                </el-form-item>
                <el-form-item label="密码">
                  <el-input
                    v-model="storageFtpPass"
                    type="password"
                    show-password
                    :placeholder="storageForm.hasFtpPass ? '已配置，留空则不修改' : '请输入 FTP 密码'"
                  />
                </el-form-item>
                <el-form-item label="目录前缀">
                  <el-input v-model="storageForm.ftpPrefix" placeholder="可选，如 assets；文件将上传到该目录下" />
                </el-form-item>
                <el-form-item label="公网访问地址">
                  <el-input v-model="storageForm.publicBaseURL" placeholder="必填，指向该 FTP 目录的 Web 访问地址，如 https://files.example.com" />
                </el-form-item>
              </template>

              <template v-else>
                <el-form-item label="公网访问地址">
                  <el-input v-model="storageForm.publicBaseURL" placeholder="可选，如 https://cdn.example.com；留空使用 /storage/ 路径" />
                  <div class="hint">配置 CDN 或反向代理域名后，本机文件的访问链接会使用该地址拼接。</div>
                </el-form-item>
              </template>

              <el-button v-perm="'platform:setting:update'" type="primary" :loading="storageSaving" @click="saveStorage">
                保存存储配置
              </el-button>
            </el-form>
          </div>
        </el-tab-pane>

        <el-tab-pane label="小程序配置" name="miniapp">
          <div v-loading="miniappLoading">
            <div class="section-head">
              <h3>构建产物与版本</h3>
              <p>构建产物统一上传到服务器固定目录；租户端只填写 AppID、密钥等接入信息，不暴露服务器路径。</p>
            </div>
            <el-form label-position="top" class="settings-form">
              <el-form-item label="构建产物">
                <div class="build-row">
                  <el-tag :type="miniapp.projectReady ? 'success' : 'info'" effect="light">
                    {{ miniapp.projectReady ? '已就绪' : '未上传' }}
                  </el-tag>
                  <span class="build-time">构建时间：{{ formatTime(miniapp.latestBuildAt) }}</span>
                  <input ref="packageInput" type="file" accept=".zip" hidden @change="onPackageChange" />
                  <el-button
                    v-perm="'platform:setting:update'"
                    type="primary"
                    plain
                    :loading="miniappUploading"
                    @click="packageInput?.click()"
                  >
                    上传构建产物
                  </el-button>
                </div>
                <p class="hint">上传 HBuilderX 发行微信小程序生成的 zip 包，压缩包根目录需包含 app.json，上传后会覆盖现有构建产物（最大 300MB）。</p>
              </el-form-item>
              <p class="hint">租户端支付套餐的进件价与建议零售价取自「AI 厂商 → 模型管理」中按参数组合配置的价目，此处不再重复配置。</p>
              <el-form-item label="最新版本号">
                <el-input v-model="miniapp.latestVersion" placeholder="如 1.2.0" />
                <p class="hint">租户端据此判断是否有更新；留空时按源码版本或构建时间判断。</p>
              </el-form-item>
              <div class="miniapp-save">
                <el-button v-perm="'platform:setting:update'" type="primary" :loading="miniappSaving" @click="saveMiniApp">
                  保存小程序配置
                </el-button>
                <span class="save-hint">修改最新版本号后需点击保存才会生效</span>
              </div>
            </el-form>
          </div>
        </el-tab-pane>
      </el-tabs>
    </section>
  </div>
</template>

<style scoped>
.page-head {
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

.settings-card {
  padding: 20px 22px;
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

.section-head h3 {
  margin: 0;
  font-size: 15px;
}

.section-head p {
  margin: 6px 0 16px;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.settings-form {
  max-width: 720px;
}

.unit {
  margin-left: 8px;
  color: var(--cs-muted);
}

.support-upload {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
}

.support-upload :deep(.el-input) {
  flex: 1;
}

.support-qr {
  width: 64px;
  height: 64px;
  flex-shrink: 0;
  object-fit: cover;
  border-radius: 8px;
  border: 1px solid #eef1f7;
}

.hint {
  margin: 0 0 16px;
  font-size: 12px;
  color: var(--cs-muted);
  line-height: 1.6;
}
.build-row {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}
.build-time {
  font-size: 12px;
  color: var(--cs-muted);
}
.miniapp-save {
  position: sticky;
  bottom: 0;
  z-index: 2;
  display: flex;
  align-items: center;
  justify-content: flex-start;
  gap: 12px;
  padding: 10px 0;
  background: var(--cs-card-bg, #fff);
}
.save-hint {
  font-size: 12px;
  color: var(--cs-muted);
}
</style>
