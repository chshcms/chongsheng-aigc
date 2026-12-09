<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { appApi } from '@cs/api-sdk'
import { appAdminMenus, mountAdminPlugin } from '@/plugins'

// 应用后台管理页：按清单 menus 中 admin 标记生成顶部 TAB，逐个挂载插件管理界面。

const route = useRoute()
const router = useRouter()
const code = computed(() => String(route.params.code || ''))
const menus = ref<{ key: string; title: string }[]>([])
const active = ref('')
const loading = ref(true)
const error = ref('')
const container = ref<HTMLElement | null>(null)

let cleanup: (() => void) | undefined

function destroy() {
  if (!cleanup) return
  try {
    cleanup()
  } catch (err) {
    console.warn('[plugin] 卸载管理页面失败', err)
  }
  cleanup = undefined
}

async function mountView() {
  destroy()
  const el = container.value
  if (!el || !active.value) return
  el.innerHTML = ''
  try {
    const result = await mountAdminPlugin(code.value, el, active.value)
    if (result) cleanup = result
  } catch (err) {
    error.value = err instanceof Error ? err.message : '管理页面加载失败'
  }
}

async function setup() {
  destroy()
  loading.value = true
  error.value = ''
  menus.value = []
  try {
    const apps = await appApi.installed()
    const app = apps.find((item) => item.code === code.value)
    if (!app) {
      error.value = '应用未安装或已停用'
      return
    }
    menus.value = appAdminMenus(app).map((menu) => ({ key: menu.key, title: menu.title }))
    if (!menus.value.length) {
      error.value = '该应用未提供后台管理页面'
      return
    }
    if (!menus.value.some((menu) => menu.key === active.value)) {
      active.value = menus.value[0].key
    }
    await nextTick()
    await mountView()
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void setup()
})

watch(code, () => {
  active.value = ''
  void setup()
})

watch(active, () => {
  void mountView()
})

onBeforeUnmount(destroy)

// 返回应用列表（直接访问管理页时也能回到列表）。
function goBack() {
  router.push('/apps')
}
</script>

<template>
  <div class="manage-page">
    <div class="manage-head">
      <el-button link type="primary" @click="goBack">← 返回应用列表</el-button>
    </div>
    <el-skeleton v-if="loading && !menus.length" :rows="4" animated />
    <el-alert v-else-if="error" :title="error" type="error" show-icon :closable="false" />
    <template v-else>
      <el-tabs v-if="menus.length > 1" v-model="active" class="manage-tabs">
        <el-tab-pane v-for="menu in menus" :key="menu.key" :label="menu.title" :name="menu.key" />
      </el-tabs>
      <div ref="container" class="manage-container" />
    </template>
  </div>
</template>

<style scoped>
.manage-page {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.manage-head {
  display: flex;
  align-items: center;
}

.manage-tabs {
  background: #fff;
  border: 1px solid #e9edf3;
  border-radius: 10px;
  padding: 4px 16px 0;
}

.manage-container {
  min-height: 360px;
}
</style>
