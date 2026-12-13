<script setup lang="ts">
import { computed, onUnmounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { setRefreshToken, setToken } from '@cs/shared'
import { clientAuthApi } from '@cs/api-sdk'
import { loadSiteUser, siteState } from '../utils/site'
import { t } from '../utils/i18n'
import AgreementField from './AgreementField.vue'

// 登录 / 注册弹窗：装修里登录按钮配置「弹窗」打开方式时使用。
const router = useRouter()
const loading = ref(false)
const allowRegister = computed(() => siteState.profile?.allowRegister !== false)
const registerType = computed<'phone' | 'email'>(() =>
  siteState.profile?.registerType === 'email' ? 'email' : 'phone',
)
const registerAccountLabel = computed(() =>
  registerType.value === 'email' ? t('login.email') : t('login.phone'),
)

const loginForm = reactive({ identifier: '', password: '' })
const registerForm = reactive({ phone: '', email: '', password: '', nickname: '', code: '' })
// 用户协议与隐私政策同意状态，登录与注册共用。
const agreed = ref(false)
// 站点启用短信/邮箱通道后，注册需要先获取并填写验证码。
const verifyRequired = computed(() => Boolean(siteState.profile?.verifyCodeRequired))
const codeSending = ref(false)
const codeCountdown = ref(0)
let codeTimer: number | undefined

function startCountdown(seconds = 60) {
  codeCountdown.value = seconds
  window.clearInterval(codeTimer)
  codeTimer = window.setInterval(() => {
    codeCountdown.value -= 1
    if (codeCountdown.value <= 0) window.clearInterval(codeTimer)
  }, 1000)
}

async function sendCode() {
  if (codeSending.value || codeCountdown.value > 0) return
  const identifier = registerType.value === 'email' ? registerForm.email.trim() : registerForm.phone.trim()
  if (!identifier) {
    ElMessage.warning(t('login.msgAccountRequired').replace('{label}', registerAccountLabel.value))
    return
  }
  codeSending.value = true
  try {
    await clientAuthApi.sendVerifyCode({ account: identifier })
    ElMessage.success(t('login.codeSent'))
    startCountdown(60)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('login.msgRegisterFail'))
  } finally {
    codeSending.value = false
  }
}

onUnmounted(() => window.clearInterval(codeTimer))

// 弹窗每次重新打开时重置勾选，避免沿用上次状态造成默认同意。
watch(
  () => siteState.authVisible,
  (visible) => {
    if (visible) agreed.value = false
  },
)

watch(allowRegister, (value) => {
  if (!value) siteState.authMode = 'login'
})

function close() {
  siteState.authVisible = false
}

async function submitLogin() {
  if (!agreed.value) {
    ElMessage.warning(t('login.agreeRequired'))
    return
  }
  if (!loginForm.identifier.trim() || !loginForm.password) {
    ElMessage.warning(t('login.msgMissing'))
    return
  }
  loading.value = true
  try {
    const res = await clientAuthApi.login({ ...loginForm })
    setToken(res.accessToken)
    // 保存刷新令牌，access token 过期后可静默续期，最长 14 天免登录。
    setRefreshToken(res.refreshToken || '')
    await loadSiteUser()
    ElMessage.success(t('login.msgSuccess'))
    close()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('login.msgFail'))
  } finally {
    loading.value = false
  }
}

// 邀请链接携带的邀请码（登录页写入 localStorage），注册时一并提交。
function readInviteCode(): string {
  try {
    return (localStorage.getItem('cs-invite-code') || '').trim()
  } catch {
    return ''
  }
}

async function submitRegister() {
  if (!agreed.value) {
    ElMessage.warning(t('login.agreeRequired'))
    return
  }
  const identifier = registerType.value === 'email' ? registerForm.email.trim() : registerForm.phone.trim()
  if (!identifier) {
    ElMessage.warning(t('login.msgAccountRequired').replace('{label}', registerAccountLabel.value))
    return
  }
  if (registerForm.password.length < 6) {
    ElMessage.warning(t('login.msgPasswordShort'))
    return
  }
  if (verifyRequired.value && !registerForm.code.trim()) {
    ElMessage.warning(t('login.codeRequired'))
    return
  }
  loading.value = true
  try {
    const res = await clientAuthApi.register({
      phone: registerType.value === 'phone' ? identifier : undefined,
      email: registerType.value === 'email' ? identifier : undefined,
      password: registerForm.password,
      nickname: registerForm.nickname,
      code: registerForm.code.trim() || undefined,
      inviteCode: readInviteCode() || undefined,
    })
    setToken(res.accessToken)
    // 保存刷新令牌，access token 过期后可静默续期，最长 14 天免登录。
    setRefreshToken(res.refreshToken || '')
    try {
      localStorage.removeItem('cs-invite-code')
    } catch {
      // 忽略存储异常。
    }
    await loadSiteUser()
    ElMessage.success(t('login.msgRegisterSuccess'))
    close()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('login.msgRegisterFail'))
  } finally {
    loading.value = false
  }
}

// 未开放注册时只保留登录态。
function switchMode(next: 'login' | 'register') {
  siteState.authMode = next
}

// 关闭弹窗并跳转找回密码页。
function openForgot() {
  siteState.authVisible = false
  router.push('/forgot')
}
</script>

<template>
  <el-dialog
    v-model="siteState.authVisible"
    :close-on-click-modal="false"
    width="420px"
    align-center
    append-to-body
    class="auth-dialog"
    :title="siteState.authMode === 'login' ? t('login.tabLogin') : t('login.tabRegister')"
  >
    <div class="auth-tabs">
      <button :class="{ active: siteState.authMode === 'login' }" @click="switchMode('login')">
        {{ t('login.tabLogin') }}
      </button>
      <button
        v-if="allowRegister"
        :class="{ active: siteState.authMode === 'register' }"
        @click="switchMode('register')"
      >
        {{ t('login.tabRegister') }}
      </button>
    </div>

    <el-form v-if="siteState.authMode === 'login'" label-position="top" @submit.prevent="submitLogin">
      <el-form-item :label="t('login.accountLabel')">
        <el-input v-model="loginForm.identifier" size="large" :placeholder="t('login.identifierPlaceholder')" />
      </el-form-item>
      <el-form-item :label="t('login.password')">
        <el-input
          v-model="loginForm.password"
          size="large"
          type="password"
          :placeholder="t('login.passwordPlaceholder')"
          show-password
          @keyup.enter="submitLogin"
        />
      </el-form-item>
      <div class="forgot-row">
        <a href="javascript:void(0)" @click="openForgot">{{ t('login.forgotPassword') }}</a>
      </div>
      <AgreementField v-model="agreed" />
      <el-button type="primary" size="large" class="submit" :loading="loading" @click="submitLogin">
        {{ t('login.submit') }}
      </el-button>
    </el-form>

    <el-form v-else label-position="top" @submit.prevent="submitRegister">
      <el-form-item :label="registerAccountLabel">
        <el-input
          v-if="registerType === 'email'"
          v-model="registerForm.email"
          size="large"
          :placeholder="t('login.emailPlaceholder')"
        />
        <el-input v-else v-model="registerForm.phone" size="large" :placeholder="t('login.phonePlaceholder')" />
      </el-form-item>
      <el-form-item v-if="verifyRequired" :label="t('login.code')">
        <div class="code-row">
          <el-input v-model="registerForm.code" size="large" maxlength="6" :placeholder="t('login.codePlaceholder')" />
          <el-button size="large" :loading="codeSending" :disabled="codeCountdown > 0" @click="sendCode">
            {{ codeCountdown > 0 ? `${codeCountdown}s` : t('login.sendCode') }}
          </el-button>
        </div>
      </el-form-item>
      <el-form-item :label="t('login.nickname')">
        <el-input v-model="registerForm.nickname" size="large" :placeholder="t('login.nicknamePlaceholder')" />
      </el-form-item>
      <el-form-item :label="t('login.password')">
        <el-input v-model="registerForm.password" size="large" type="password" show-password :placeholder="t('login.passwordMin')" />
      </el-form-item>
      <AgreementField v-model="agreed" />
      <el-button type="primary" size="large" class="submit" :loading="loading" @click="submitRegister">
        {{ t('login.registerSubmitShort') }}
      </el-button>
    </el-form>
  </el-dialog>
</template>

<style scoped>
.auth-tabs {
  display: flex;
  gap: 6px;
  padding: 4px;
  border-radius: 12px;
  background: var(--el-fill-color-light, #eef2f9);
  margin-bottom: 18px;
}

.auth-tabs button {
  flex: 1;
  border: 0;
  background: transparent;
  padding: 9px;
  border-radius: 9px;
  font-size: 13.5px;
  color: var(--site-muted, #64748b);
  cursor: pointer;
}

.auth-tabs button.active {
  background: var(--site-surface, #ffffff);
  color: var(--site-ink, #0f172a);
  font-weight: 600;
}

.submit {
  width: 100%;
  margin-top: 4px;
}

.forgot-row {
  display: flex;
  justify-content: flex-end;
  margin: -8px 0 10px;
  font-size: 13px;
}

.forgot-row a {
  color: var(--site-brand, #2f6bff);
  text-decoration: none;
}

.code-row {
  display: flex;
  gap: 8px;
  width: 100%;
}

.code-row :deep(.el-input) {
  flex: 1;
}
</style>
