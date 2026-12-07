<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { WarningFilled } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { brandName, clearToken, getTenantCode } from '@cs/shared'
import { siteApi, type SiteSupportInfo } from '@cs/api-sdk'

const router = useRouter()
const loading = ref(false)
const error = ref('')
const support = ref<SiteSupportInfo | null>(null)

const tenantCode = computed(() => getTenantCode())
const logoChar = brandName.trim().charAt(0) || 'A'

function formatTime(value?: string | null) {
  if (!value) {
    return '未设置'
  }
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) {
    return '未设置'
  }
  return date.toLocaleString('zh-CN', { hour12: false })
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    support.value = await siteApi.publicSupport(tenantCode.value)
  } catch (err) {
    support.value = null
    error.value = err instanceof Error ? err.message : '加载租户信息失败'
  } finally {
    loading.value = false
  }
}

async function recheck() {
  await load()
  if (error.value || !support.value) {
    return
  }
  if (support.value.expireState !== 'expired') {
    ElMessage.success('租户已恢复可用，正在进入控制台')
    await router.replace('/dashboard')
    return
  }
  ElMessage.warning('租户仍处于过期状态，请联系平台客服续期')
}

function toLogin() {
  clearToken()
  router.replace('/login')
}

onMounted(load)
</script>

<template>
  <div class="expired-page">
    <section v-loading="loading" class="expired-card">
      <header class="head">
        <div class="logo">{{ logoChar }}</div>
        <div class="head-text">
          <strong>{{ brandName }}</strong>
          <span>{{ support?.tenantName || tenantCode }}</span>
        </div>
      </header>

      <div class="status">
        <div class="status-icon">
          <el-icon><WarningFilled /></el-icon>
        </div>
        <div>
          <h1>租户已过期</h1>
          <p>当前站点服务已到期，后台功能已暂停使用。请联系平台客服完成续期后再继续使用。</p>
        </div>
      </div>

      <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />

      <div class="meta">
        <div class="meta-item">
          <label>站点编码</label>
          <strong>{{ tenantCode || '—' }}</strong>
        </div>
        <div class="meta-item">
          <label>到期时间</label>
          <strong class="expire-time">{{ formatTime(support?.expireAt) }}</strong>
        </div>
        <div v-if="support?.graceUntil" class="meta-item">
          <label>宽限期至</label>
          <strong>{{ formatTime(support.graceUntil) }}</strong>
        </div>
      </div>

      <div class="support">
        <h2>平台客服联系方式</h2>
        <div class="support-body">
          <div class="qr">
            <img v-if="support?.supportWechatQr" :src="support.supportWechatQr" alt="客服微信二维码" />
            <p v-else class="empty">平台暂未配置客服二维码</p>
            <span>微信扫码添加客服</span>
          </div>
          <div class="contact">
            <template v-if="support?.supportPhone">
              <label>客服电话</label>
              <a :href="`tel:${support.supportPhone}`">{{ support.supportPhone }}</a>
            </template>
            <p v-else class="empty">平台暂未配置客服电话</p>
            <p class="tip">续期完成后点击「重新检查」即可恢复访问。</p>
          </div>
        </div>
      </div>

      <footer class="actions">
        <el-button @click="toLogin">返回登录</el-button>
        <el-button type="primary" :loading="loading" @click="recheck">重新检查</el-button>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.expired-page {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  padding: 32px 20px;
  background:
    radial-gradient(1000px 480px at 15% -10%, #e3ebfb 0%, rgba(227, 235, 251, 0) 60%),
    #eef2f8;
}

.expired-card {
  width: 100%;
  max-width: 560px;
  padding: 30px 34px 26px;
  border-radius: 18px;
  background: #fff;
  box-shadow: 0 24px 60px rgba(30, 45, 90, 0.14);
}

.head {
  display: flex;
  align-items: center;
  gap: 12px;
}

.logo {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  flex: none;
  border-radius: 12px;
  background: linear-gradient(140deg, #6d8cff, #3f5bf6);
  font-size: 19px;
  font-weight: 700;
  color: #fff;
}

.head-text {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.head-text strong {
  font-size: 16px;
  color: #1c2333;
}

.head-text span {
  font-size: 12px;
  color: #98a3b2;
}

.status {
  display: flex;
  gap: 14px;
  margin-top: 26px;
  padding: 18px;
  border-radius: 14px;
  background: #fff5f5;
  box-shadow: 0 0 0 1px #ffdede inset;
}

.status-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  flex: none;
  border-radius: 50%;
  background: #ffe9e9;
  font-size: 20px;
  color: #e5484d;
}

.status h1 {
  margin: 0;
  font-size: 19px;
  color: #1c2333;
}

.status p {
  margin: 6px 0 0;
  font-size: 13px;
  line-height: 1.6;
  color: #6b7383;
}

.meta {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 32px;
  margin-top: 18px;
  padding: 16px 18px;
  border-radius: 12px;
  background: #f7f9fc;
}

.meta-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.meta-item label {
  font-size: 12px;
  color: #98a3b2;
}

.meta-item strong {
  font-size: 14px;
  font-weight: 600;
  color: #1c2333;
}

.expire-time {
  color: #e5484d;
}

.support {
  margin-top: 22px;
}

.support h2 {
  margin: 0 0 12px;
  font-size: 15px;
  color: #1c2333;
}

.support-body {
  display: flex;
  gap: 22px;
  align-items: flex-start;
  padding: 16px 18px;
  border-radius: 12px;
  box-shadow: 0 0 0 1px #e6ebf3 inset;
}

.qr {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  width: 132px;
  flex: none;
}

.qr img {
  width: 120px;
  height: 120px;
  border-radius: 8px;
  object-fit: contain;
  background: #f2f4f8;
}

.qr span {
  font-size: 12px;
  color: #98a3b2;
}

.contact {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-top: 6px;
}

.contact label {
  font-size: 12px;
  color: #98a3b2;
}

.contact a {
  font-size: 18px;
  font-weight: 700;
  color: #2f6bff;
  text-decoration: none;
}

.contact a:hover {
  text-decoration: underline;
}

.contact .tip {
  margin: 6px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: #98a3b2;
}

.empty {
  margin: 0;
  font-size: 13px;
  color: #98a3b2;
}

.actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 24px;
}

@media (max-width: 560px) {
  .expired-card {
    padding: 24px 20px 20px;
  }

  .support-body {
    flex-direction: column;
    align-items: center;
  }

  .contact {
    align-items: center;
    text-align: center;
  }
}
</style>
