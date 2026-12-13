<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { setRefreshToken, setToken } from '@cs/shared'
import { clientAuthApi } from '@cs/api-sdk'
import { siteState } from '../utils/site'
import { t } from '../utils/i18n'
import AgreementField from '../components/AgreementField.vue'

const router = useRouter()
const route = useRoute()
const mode = ref<'login' | 'register'>(route.query.mode === 'register' ? 'register' : 'login')
const loading = ref(false)
// 用户协议与隐私政策同意状态，登录与注册共用。
const agreed = ref(false)
const allowRegister = computed(() => siteState.profile?.allowRegister !== false)

watch(allowRegister, (value) => {
  if (!value) mode.value = 'login'
})

// 邀请链接携带的邀请码：注册时提交，刷新或页面跳转后仍保留。
const INVITE_STORAGE_KEY = 'cs-invite-code'
const inviteCode = ref('')
onMounted(() => {
  const fromQuery = String(route.query.invite || '').trim()
  if (fromQuery) {
    inviteCode.value = fromQuery.toUpperCase()
    try {
      localStorage.setItem(INVITE_STORAGE_KEY, inviteCode.value)
    } catch {
      // 隐私模式与 localStorage 不可用，仅本次注册生效。
    }
    if (allowRegister.value) mode.value = 'register'
    return
  }
  try {
    inviteCode.value = (localStorage.getItem(INVITE_STORAGE_KEY) || '').trim()
  } catch {
    inviteCode.value = ''
  }
})

const loginForm = reactive({ identifier: '', password: '' })
const registerForm = reactive({ phone: '', email: '', password: '', nickname: '', code: '' })
const registerType = computed<'phone' | 'email'>(() => (siteState.profile?.registerType === 'email' ? 'email' : 'phone'))
const registerAccountLabel = computed(() => (registerType.value === 'email' ? t('login.email') : t('login.phone')))
// 站点启用短信/邮箱通知后，注册需要先获取并填写验证码。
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
    ElMessage.success(t('login.msgSuccess'))
    const redirect = (route.query.redirect as string) || '/'
    router.push(redirect)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('login.msgFail'))
  } finally {
    loading.value = false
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
      inviteCode: inviteCode.value || undefined,
    })
    setToken(res.accessToken)
    // 保存刷新令牌，access token 过期后可静默续期，最长 14 天免登录。
    setRefreshToken(res.refreshToken || '')
    try {
      localStorage.removeItem(INVITE_STORAGE_KEY)
    } catch {
      // 忽略存储异常。
    }
    ElMessage.success(t('login.msgRegisterSuccess'))
    router.push((route.query.redirect as string) || '/')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('login.msgRegisterFail'))
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="login-wrap">
    <section class="intro">
      <div class="badge">{{ t('login.siteBadge') }}</div>
      <h1>{{ siteState.profile?.title || t('login.siteBadge') }}</h1>
      <p>{{ siteState.profile?.description || t('login.subtitle') }}</p>
      <ul>
        <li>{{ t('login.intro1') }}</li>
        <li>{{ t('login.intro2') }}</li>
        <li>{{ t('login.intro3') }}</li>
      </ul>
    </section>

    <section class="card form-card">
      <div class="tabs">
        <button :class="{ active: mode === 'login' }" @click="mode = 'login'">{{ t('login.tabLogin') }}</button>
        <button v-if="allowRegister" :class="{ active: mode === 'register' }" @click="mode = 'register'">{{ t('login.tabRegister') }}</button>
      </div>

      <el-form v-if="mode === 'login'" label-position="top" @submit.prevent="submitLogin">
        <el-form-item :label="t('login.accountLabel')">
          <el-input v-model="loginForm.identifier" size="large" :placeholder="t('login.identifierPlaceholder')" />
        </el-form-item>
        <el-form-item :label="t('login.password')">
          <el-input v-model="loginForm.password" size="large" type="password" :placeholder="t('login.passwordPlaceholder')" show-password @keyup.enter="submitLogin" />
        </el-form-item>
        <div class="forgot-row">
          <router-link to="/forgot">{{ t('login.forgotPassword') }}</router-link>
        </div>
        <AgreementField v-model="agreed" />
        <el-button type="primary" size="large" class="submit" :loading="loading" @click="submitLogin">
          {{ t('login.submit') }}
        </el-button>
      </el-form>

      <el-form v-else label-position="top" @submit.prevent="submitRegister">
        <el-alert
          v-if="inviteCode"
          class="invite-hint"
          type="success"
          :closable="false"
          show-icon
          :title="`${t('invite.codeLabel')}: ${inviteCode}`"
        />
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
    </section>
  </div>
</template>

<style scoped>
.login-wrap {
  display: grid;
  grid-template-columns: minmax(0, 1.1fr) 400px;
  gap: 40px;
  align-items: center;
  padding: 20px 0 40px;
}

.intro .badge {
  display: inline-block;
  padding: 5px 12px;
  border-radius: 999px;
  background: rgba(47, 107, 255, 0.1);
  color: var(--site-brand);
  font-size: 12px;
  font-weight: 600;
}

.intro h1 {
  margin: 16px 0 12px;
  font-size: 38px;
  letter-spacing: -0.02em;
}

.intro p {
  margin: 0 0 18px;
  color: var(--site-muted);
  line-height: 1.7;
  max-width: 480px;
}

.intro ul {
  margin: 0 0 22px;
  padding-left: 18px;
  color: #536174;
  font-size: 13px;
  line-height: 1.9;
}

.form-card {
  padding: 24px;
}

.invite-hint {
  margin-bottom: 14px;
}

.tabs {
  display: flex;
  gap: 6px;
  padding: 4px;
  border-radius: 12px;
  background: #eef2f9;
  margin-bottom: 20px;
}

.tabs button {
  flex: 1;
  border: 0;
  background: transparent;
  padding: 9px;
  border-radius: 9px;
  font-size: 13.5px;
  color: var(--site-muted);
  cursor: pointer;
}

.tabs button.active {
  background: var(--site-surface);
  color: var(--site-ink);
  font-weight: 600;
  box-shadow: 0 1px 4px rgba(19, 36, 63, 0.08);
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

@media (max-width: 900px) {
  .login-wrap {
    grid-template-columns: 1fr;
  }
}
</style>
