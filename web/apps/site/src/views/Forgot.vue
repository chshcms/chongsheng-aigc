<script setup lang="ts">
import { computed, onUnmounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { clientAuthApi } from '@cs/api-sdk'
import { siteState } from '../utils/site'
import { t } from '../utils/i18n'

// 忘记密码：通过站点已开启的短信 / 邮箱验证码重置登录密码。
const router = useRouter()
const siteName = computed(() => siteState.profile?.title || siteState.profile?.name || t('login.siteBadge'))

const form = reactive({ account: '', code: '', password: '', confirm: '' })
const loading = ref(false)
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

onUnmounted(() => window.clearInterval(codeTimer))

async function sendCode() {
  if (codeSending.value || codeCountdown.value > 0) return
  const account = form.account.trim()
  if (!account) {
    ElMessage.warning(t('forgot.msgAccountRequired'))
    return
  }
  codeSending.value = true
  try {
    await clientAuthApi.sendResetCode({ account })
    ElMessage.success(t('forgot.codeSent'))
    startCountdown(60)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('forgot.msgFail'))
  } finally {
    codeSending.value = false
  }
}

async function submit() {
  const account = form.account.trim()
  if (!account) {
    ElMessage.warning(t('forgot.msgAccountRequired'))
    return
  }
  if (!form.code.trim()) {
    ElMessage.warning(t('forgot.msgCodeRequired'))
    return
  }
  if (form.password.length < 6) {
    ElMessage.warning(t('forgot.msgPasswordShort'))
    return
  }
  if (form.password !== form.confirm) {
    ElMessage.warning(t('forgot.msgMismatch'))
    return
  }
  loading.value = true
  try {
    await clientAuthApi.resetPassword({ account, code: form.code.trim(), password: form.password })
    ElMessage.success(t('forgot.msgSuccess'))
    router.replace('/login')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('forgot.msgFail'))
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="forgot-page">
    <header class="page-head">
      <h1>{{ t('forgot.title') }}</h1>
      <p>{{ t('forgot.subtitle').replace('{site}', siteName) }}</p>
    </header>

    <section class="card">
      <el-form label-position="top" @submit.prevent="submit">
        <el-form-item :label="t('forgot.account')">
          <el-input v-model="form.account" size="large" :placeholder="t('forgot.accountPlaceholder')" />
        </el-form-item>
        <el-form-item :label="t('forgot.code')">
          <div class="code-row">
            <el-input v-model="form.code" size="large" maxlength="6" :placeholder="t('forgot.codePlaceholder')" />
            <el-button size="large" :loading="codeSending" :disabled="codeCountdown > 0" @click="sendCode">
              {{ codeCountdown > 0 ? `${codeCountdown}s` : t('forgot.sendCode') }}
            </el-button>
          </div>
        </el-form-item>
        <el-form-item :label="t('forgot.newPassword')">
          <el-input v-model="form.password" size="large" type="password" show-password :placeholder="t('forgot.passwordPlaceholder')" />
        </el-form-item>
        <el-form-item :label="t('forgot.confirmPassword')">
          <el-input v-model="form.confirm" size="large" type="password" show-password :placeholder="t('forgot.confirmPlaceholder')" @keyup.enter="submit" />
        </el-form-item>
        <el-button type="primary" size="large" class="submit" :loading="loading" @click="submit">
          {{ t('forgot.submit') }}
        </el-button>
        <small class="hint">{{ t('forgot.footnote').replace('{site}', siteName) }}</small>
      </el-form>
      <div class="actions">
        <el-button link type="primary" @click="router.push('/login')">{{ t('forgot.back') }}</el-button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.forgot-page {
  width: 100%;
  max-width: 480px;
  margin: 0 auto;
}

.page-head {
  margin-bottom: 22px;
}

.page-head h1 {
  margin: 0;
  font-size: 26px;
  color: var(--site-ink, #0f172a);
}

.page-head p {
  margin: 8px 0 0;
  font-size: 13.5px;
  color: var(--site-muted, #536174);
}

.card {
  padding: 24px;
  border-radius: 16px;
  background: var(--site-surface, #ffffff);
  border: 1px solid var(--site-line, #e5e9f2);
}

.submit {
  width: 100%;
  margin-top: 4px;
}

.code-row {
  display: flex;
  gap: 8px;
  width: 100%;
}

.code-row :deep(.el-input) {
  flex: 1;
}

.hint {
  display: block;
  margin-top: 10px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--site-muted, #94a3b8);
}

.actions {
  display: flex;
  justify-content: center;
  margin-top: 12px;
}
</style>
