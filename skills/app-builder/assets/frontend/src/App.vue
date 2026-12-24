<script setup lang="ts">
import { ref } from 'vue'
import type { PluginContext } from '@cs/plugin-contract'
import { hasToken, request, requestLogin } from './api'

defineProps<{ context: PluginContext }>()

// 简易双语：跟随站点语言 cs-site-locale（zh / en）。
// 需要随站点切换实时更新时，改用 @cs/ui/i18n 导出的响应式 locale。
const lang = localStorage.getItem('cs-site-locale') === 'en' ? 'en' : 'zh'
const labels = {
  zh: {
    checking: '检测后端连接…',
    ok: '后端已连通',
    bad: '后端返回异常',
    fail: '请求失败',
    retry: '重新检测',
    hint: '把这里替换成实际业务界面。',
    loginHint: '登录后即可使用该应用。',
    login: '去登录',
  },
  en: {
    checking: 'Checking backend…',
    ok: 'Backend connected',
    bad: 'Unexpected backend response',
    fail: 'Request failed',
    retry: 'Retry',
    hint: 'Replace this with the real business UI.',
    loginHint: 'Sign in to use this app.',
    login: 'Sign in',
  },
}
const l = labels[lang]

const status = ref(l.checking)
const busy = ref(false)
const loggedIn = ref(hasToken())

// 需要登录的页面：未登录时展示登录入口，宿主优先走原生登录页。
function goLogin() {
  requestLogin()
}

async function ping() {
  busy.value = true
  try {
    const data = await request<{ pong: boolean }>('/ping')
    status.value = data?.pong ? l.ok : l.bad
  } catch (err) {
    status.value = err instanceof Error ? err.message : l.fail
  } finally {
    busy.value = false
  }
}

if (loggedIn.value) ping()
</script>

<template>
  <div class="app-root">
    <div v-if="!loggedIn" class="app-login">
      <p>{{ l.loginHint }}</p>
      <button @click="goLogin">{{ l.login }}</button>
    </div>
    <template v-else>
      <header class="app-head">
        <h2>__APP_TITLE__</h2>
        <button :disabled="busy" @click="ping">{{ l.retry }}</button>
      </header>
      <p class="app-status">{{ status }}</p>
      <p class="app-hint">{{ l.hint }}</p>
    </template>
  </div>
</template>

<style scoped>
/* 颜色全部走站点主题变量，自动适配亮色 / 暗夜黑主题。
   根容器 100% 铺满宿主应用页宽度，禁止设置固定 max-width 居中。 */
.app-root {
  width: 100%;
  max-width: none;
  padding: 20px 24px;
  color: var(--site-ink, #1f2329);
}
@media (max-width: 760px) {
  .app-root {
    padding: 14px 12px;
  }
}
.app-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.app-head h2 {
  margin: 0;
  font-size: 18px;
}
.app-head button,
.app-login button {
  border: 0;
  border-radius: 6px;
  padding: 8px 14px;
  background: var(--site-brand, #2f6bff);
  color: var(--site-bg, #fff);
  cursor: pointer;
}
.app-head button:disabled {
  opacity: 0.6;
  cursor: default;
}
.app-login {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 20px;
  border: 1px dashed var(--site-line, #e5e7eb);
  border-radius: 10px;
  background: var(--site-surface, #fff);
}
.app-login p {
  margin: 0;
  color: var(--site-muted, #8a919f);
  font-size: 14px;
}
.app-status {
  margin: 12px 0 4px;
  font-size: 14px;
}
.app-hint {
  margin: 0;
  color: var(--site-muted, #8a919f);
  font-size: 13px;
}
</style>
