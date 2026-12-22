<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import type { AppView } from '@cs/api-sdk'
import { locale, t } from '../utils/i18n'

// 前端应用模块（ESM）加载契约：
//   export function mount(el: HTMLElement, ctx: { app: AppView; locale: string }) : void | (() => void)
// 模块通过 HTTPS 提供，返回值可选为卸载函数；未导出 mount 时回退到 default 导出。
const props = defineProps<{ app: AppView; src: string }>()

const host = ref<HTMLElement>()
const error = ref('')
let cleanup: (() => void) | undefined

onMounted(async () => {
  try {
    const mod = (await import(/* @vite-ignore */ props.src)) as {
      mount?: (el: HTMLElement | undefined, ctx: unknown) => unknown
      default?:
        | ((el: HTMLElement | undefined, ctx: unknown) => unknown)
        | { mount?: (el: HTMLElement | undefined, ctx: unknown) => unknown }
    }
    // default 既允许直接是 mount 函数，也允许是 { mount, unmount } 对象
    const fallback = mod.default
    const mount = mod.mount || (typeof fallback === 'function' ? fallback : fallback?.mount)
    if (typeof mount !== 'function') {
      throw new Error(t('deco.appMountMissing'))
    }
    const result = await mount(host.value, { app: props.app, locale: locale.value === 'en' ? 'en-US' : 'zh-CN' })
    if (typeof result === 'function') cleanup = result as () => void
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('deco.appLoadFail')
  }
})

onBeforeUnmount(() => cleanup?.())
</script>

<template>
  <div class="runtime">
    <p v-if="error" class="runtime-error">{{ error }}</p>
    <div ref="host" class="runtime-host" />
  </div>
</template>

<style scoped>
.runtime-host {
  min-height: 60vh;
}

.runtime-error {
  margin: 0 0 12px;
  padding: 10px 12px;
  border-radius: 10px;
  background: #fef2f2;
  color: #b91c1c;
  font-size: 12.5px;
}
</style>
