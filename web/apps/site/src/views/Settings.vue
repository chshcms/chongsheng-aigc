<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, type UploadRequestOptions } from 'element-plus'
import { clientAuthApi, type ClientWatermarkPref, type EndUserView } from '@cs/api-sdk'
import { clearAuth } from '@cs/shared'
import { siteState } from '../utils/site'
import { locale, t } from '../utils/i18n'

// 账号设置：展示账号信息，支持修改头像、昵称与登录密码
const router = useRouter()
const profile = ref<EndUserView | null>(null)
const loading = ref(false)
const nicknameInput = ref('')
const savingNickname = ref(false)
const uploading = ref(false)
const pwdVisible = ref(false)
const savingPwd = ref(false)
const pwdForm = reactive({ oldPassword: '', newPassword: '', confirm: '' })
// AI 合规水印：非会员强制显示，会员按站点策略可手动关闭。
const watermarkPref = ref<ClientWatermarkPref | null>(null)
const savingWatermark = ref(false)
// 关闭显示水印前需勾选合规提示。
const watermarkAckVisible = ref(false)
const watermarkAck = ref(false)

const watermarkHint = computed(() => {
  const pref = watermarkPref.value
  if (!pref) return ''
  if (!pref.canClose) return t('settings.watermarkLockedHint')
  if (pref.isMember) return t('settings.watermarkMemberHint')
  return t('settings.watermarkAllHint')
})

const nickname = computed(() => profile.value?.nickname || siteState.user?.nickname || t('me.user'))
const account = computed(() => profile.value?.phone || profile.value?.email || t('settings.unboundAccount'))
const avatar = computed(() => profile.value?.avatar || siteState.user?.avatar || '')

/** 日期/时间按当前语言格式化。 */
function dateLocale() {
  return locale.value === 'en' ? 'en-US' : 'zh-CN'
}

function createdAtText() {
  const value = profile.value?.createdAt
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString(dateLocale(), { hour12: false })
}

async function load() {
  loading.value = true
  try {
    profile.value = await clientAuthApi.profile()
  } catch {
    profile.value = null
  } finally {
    nicknameInput.value = profile.value?.nickname || ''
    loading.value = false
  }
}

function applyProfile(next: EndUserView) {
  profile.value = next
  siteState.user = next
  nicknameInput.value = next.nickname || ''
}

function beforeAvatarUpload(file: File) {
  if (!/^image\//i.test(file.type)) {
    ElMessage.warning(t('settings.msgImageRequired'))
    return false
  }
  if (file.size > 5 * 1024 * 1024) {
    ElMessage.warning(t('settings.msgImageTooLarge'))
    return false
  }
  return true
}

async function handleAvatarUpload(options: UploadRequestOptions) {
  uploading.value = true
  try {
    const { url } = await clientAuthApi.uploadAvatar(options.file)
    applyProfile(await clientAuthApi.updateProfile({ avatar: url }))
    ElMessage.success(t('settings.msgAvatarUpdated'))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('settings.msgAvatarFail'))
  } finally {
    uploading.value = false
  }
}

async function saveNickname() {
  const value = nicknameInput.value.trim()
  if (!value) {
    ElMessage.warning(t('settings.nicknamePlaceholder'))
    return
  }
  savingNickname.value = true
  try {
    applyProfile(await clientAuthApi.updateProfile({ nickname: value }))
    ElMessage.success(t('settings.msgNicknameUpdated'))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('settings.msgSaveFail'))
  } finally {
    savingNickname.value = false
  }
}

async function savePassword() {
  if (!pwdForm.oldPassword) {
    ElMessage.warning(t('settings.msgOldPasswordRequired'))
    return
  }
  if (pwdForm.newPassword.length < 6) {
    ElMessage.warning(t('settings.msgPasswordShort'))
    return
  }
  if (pwdForm.newPassword !== pwdForm.confirm) {
    ElMessage.warning(t('settings.msgMismatch'))
    return
  }
  savingPwd.value = true
  try {
    await clientAuthApi.changePassword({ oldPassword: pwdForm.oldPassword, newPassword: pwdForm.newPassword })
    pwdVisible.value = false
    pwdForm.oldPassword = ''
    pwdForm.newPassword = ''
    pwdForm.confirm = ''
    ElMessage.success(t('settings.msgPasswordChanged'))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('settings.msgPasswordFail'))
  } finally {
    savingPwd.value = false
  }
}

async function loadWatermark() {
  try {
    watermarkPref.value = await clientAuthApi.watermark()
  } catch {
    watermarkPref.value = null
  }
}

async function toggleWatermark(value: string | number | boolean) {
  if (!value) {
    // 关闭前必须勾选合规提示，确认后才提交。
    watermarkAck.value = false
    watermarkAckVisible.value = true
    return
  }
  await saveWatermark(true)
}

async function saveWatermark(enabled: boolean) {
  savingWatermark.value = true
  try {
    watermarkPref.value = await clientAuthApi.updateWatermark(enabled)
    ElMessage.success(t('settings.watermarkSaved'))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('settings.watermarkSaveFail'))
    await loadWatermark()
  } finally {
    savingWatermark.value = false
  }
}

async function confirmDisableWatermark() {
  if (!watermarkAck.value) {
    ElMessage.warning(t('settings.watermarkAckRequired'))
    return
  }
  watermarkAckVisible.value = false
  await saveWatermark(false)
}

function logout() {
  clearAuth()
  siteState.user = null
  ElMessage.success(t('settings.msgLoggedOut'))
  router.push('/login')
}

onMounted(() => {
  void load()
  void loadWatermark()
})
</script>

<template>
  <div class="settings-page">
    <header class="page-head">
      <h1>{{ t('settings.title') }}</h1>
      <p>{{ t('settings.subtitle') }}</p>
    </header>

    <section v-loading="loading" class="card">
      <div class="account">
        <el-upload
          class="avatar-upload"
          :show-file-list="false"
          :before-upload="beforeAvatarUpload"
          :http-request="handleAvatarUpload"
        >
          <el-avatar :size="56" :src="avatar || undefined">{{ nickname.slice(0, 1) }}</el-avatar>
          <span class="avatar-mask">{{ uploading ? t('settings.uploading') : t('settings.changeAvatar') }}</span>
        </el-upload>
        <div class="account-meta">
          <strong>{{ nickname }}</strong>
          <p>{{ account }}</p>
        </div>
      </div>

      <el-form label-position="top" class="nickname-form" @submit.prevent>
        <el-form-item :label="t('settings.nickname')">
          <div class="inline">
            <el-input v-model="nicknameInput" maxlength="32" show-word-limit :placeholder="t('settings.nicknamePlaceholder')" />
            <el-button type="primary" :loading="savingNickname" @click="saveNickname">{{ t('settings.save') }}</el-button>
          </div>
        </el-form-item>
      </el-form>

      <div class="rows">
        <div class="row">
          <span class="label">{{ t('settings.accountLevel') }}</span>
          <span>{{ profile?.planName || profile?.level || t('settings.normalUser') }}</span>
        </div>
        <div class="row">
          <span class="label">{{ t('me.balance') }}</span>
          <span>¥{{ (profile?.walletBalance ?? 0).toFixed(2) }}</span>
        </div>
        <div class="row">
          <span class="label">{{ t('settings.registeredAt') }}</span>
          <span>{{ createdAtText() }}</span>
        </div>
      </div>
    </section>

    <section v-if="watermarkPref" class="card">
      <h2>{{ t('settings.watermark') }}</h2>
      <div class="watermark-row">
        <div class="watermark-meta">
          <span>{{ t('settings.watermarkShow') }}</span>
          <p>{{ watermarkHint }}</p>
        </div>
        <el-switch
          :model-value="watermarkPref.enabled"
          :disabled="!watermarkPref.canClose"
          :loading="savingWatermark"
          @change="toggleWatermark"
        />
      </div>
    </section>

    <section class="card">
      <h2>{{ t('settings.security') }}</h2>
      <div class="security">
        <span>{{ t('settings.loginPassword') }}</span>
        <el-button @click="pwdVisible = true">{{ t('settings.changePassword') }}</el-button>
      </div>
    </section>

    <section class="card">
      <h2>{{ t('settings.shortcuts') }}</h2>
      <div class="links">
        <span @click="router.push('/assets')">{{ t('me.assets') }}</span>
        <span @click="router.push('/recharge')">{{ t('settings.rechargeBuy') }}</span>
        <span @click="router.push('/tasks')">{{ t('tasks.title') }}</span>
        <span @click="router.push('/ledger')">{{ t('settings.balanceRecords') }}</span>
        <span @click="router.push('/notices')">{{ t('settings.notifications') }}</span>
        <span @click="router.push('/agreements/terms')">{{ t('legal.termsTitle') }}</span>
        <span @click="router.push('/agreements/privacy')">{{ t('legal.privacyTitle') }}</span>
        <span @click="router.push('/contact')">{{ t('settings.contact') }}</span>
      </div>
    </section>

    <section class="card">
      <el-button type="danger" plain @click="logout">{{ t('me.logout') }}</el-button>
    </section>

    <el-dialog v-model="watermarkAckVisible" :title="t('settings.watermarkAckTitle')" width="420px">
      <p class="watermark-ack-text">{{ t('settings.watermarkAckText') }}</p>
      <el-checkbox v-model="watermarkAck">{{ t('settings.watermarkAckCheck') }}</el-checkbox>
      <template #footer>
        <el-button @click="watermarkAckVisible = false">{{ t('settings.watermarkAckCancel') }}</el-button>
        <el-button
          type="primary"
          :disabled="!watermarkAck"
          :loading="savingWatermark"
          @click="confirmDisableWatermark"
        >
          {{ t('settings.watermarkAckConfirm') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="pwdVisible" :title="t('settings.changePassword')" width="380px">
      <el-form label-position="top">
        <el-form-item :label="t('settings.oldPassword')">
          <el-input v-model="pwdForm.oldPassword" type="password" show-password :placeholder="t('settings.oldPasswordPlaceholder')" />
        </el-form-item>
        <el-form-item :label="t('settings.newPassword')">
          <el-input v-model="pwdForm.newPassword" type="password" show-password :placeholder="t('settings.passwordPlaceholder')" />
        </el-form-item>
        <el-form-item :label="t('settings.confirmPassword')">
          <el-input v-model="pwdForm.confirm" type="password" show-password :placeholder="t('forgot.confirmPlaceholder')" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="pwdVisible = false">{{ t('me.cancel') }}</el-button>
        <el-button type="primary" :loading="savingPwd" @click="savePassword">{{ t('settings.save') }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.settings-page {
  width: 100%;
  max-width: 720px;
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
  padding: 20px 22px;
  margin-bottom: 14px;
  border-radius: 16px;
  background: var(--site-surface, #ffffff);
  border: 1px solid var(--site-line, #e5e9f2);
}

.watermark-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.watermark-meta p {
  margin: 6px 0 0;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--site-muted, #536174);
}

.watermark-ack-text {
  margin: 0 0 12px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--site-muted, #536174);
}

.account {
  display: flex;
  align-items: center;
  gap: 14px;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--site-line, #e5e9f2);
}

.avatar-upload {
  position: relative;
  border-radius: 50%;
  overflow: hidden;
  cursor: pointer;
}

.avatar-mask {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  font-size: 11px;
  color: #fff;
  background: rgba(15, 23, 42, 0.5);
  opacity: 0;
  transition: opacity 0.18s ease;
}

.avatar-upload:hover .avatar-mask {
  opacity: 1;
}

.account-meta strong {
  display: block;
  font-size: 16px;
  color: var(--site-ink, #0f172a);
}

.account-meta p {
  margin: 4px 0 0;
  font-size: 12.5px;
  color: var(--site-muted, #536174);
}

.nickname-form {
  padding-top: 16px;
}

.inline {
  display: flex;
  gap: 10px;
  width: 100%;
}

.rows {
  padding-top: 4px;
}

.row {
  display: flex;
  justify-content: space-between;
  gap: 16px;
  padding: 9px 0;
  font-size: 13px;
  color: var(--site-ink, #0f172a);
}

.row .label {
  color: var(--site-muted, #536174);
}

.card h2 {
  margin: 0 0 12px;
  font-size: 15.5px;
  color: var(--site-ink, #0f172a);
}

.security {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
  color: var(--site-ink, #0f172a);
}

.links {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}

.links span {
  padding: 7px 14px;
  border-radius: 999px;
  font-size: 12.5px;
  cursor: pointer;
  color: var(--site-brand, #2f6bff);
  background: color-mix(in srgb, var(--site-brand, #2f6bff) 10%, transparent);
}
</style>
