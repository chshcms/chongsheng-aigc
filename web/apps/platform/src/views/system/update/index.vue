<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { UploadFilled } from '@element-plus/icons-vue'
import { systemApi, type SystemInfoView, type UpdateCheckView, type UpdateRecord } from '@cs/api-sdk'

const loading = ref(false)
const checking = ref(false)
const info = ref<SystemInfoView | null>(null)
const records = ref<UpdateRecord[]>([])
const result = ref<UpdateCheckView | null>(null)

const updateVisible = ref(false)

// 更新日志按版本号去重，保留最近一次检查的说明。
const logs = computed(() => {
  const seen = new Set<string>()
  const out: UpdateRecord[] = []
  for (const item of records.value) {
    if (!item.latestVersion || seen.has(item.latestVersion)) continue
    seen.add(item.latestVersion)
    out.push(item)
  }
  return out
})

const statusText = computed(() => {
  if (result.value?.hasUpdate) return `发现新版本 v${result.value.latestVersion}`
  if (result.value) return '当前已是最新版本'
  return '点击「检查更新」获取最新版本'
})

const statusTone = computed(() => {
  if (result.value?.hasUpdate) return 'is-new'
  if (result.value) return 'is-latest'
  return 'is-idle'
})

function formatTime(value: string) {
  if (!value) return '—'
  return new Date(value).toLocaleString('zh-CN')
}

async function loadInfo() {
  info.value = await systemApi.info()
}

async function loadRecords() {
  records.value = await systemApi.updateRecords(30)
}

async function load() {
  loading.value = true
  try {
    await Promise.all([loadInfo(), loadRecords()])
  } finally {
    loading.value = false
  }
}

async function checkUpdate() {
  checking.value = true
  try {
    result.value = await systemApi.checkUpdate()
    if (result.value.hasUpdate) {
      updateVisible.value = true
    } else {
      ElMessage.success('当前已是最新版本')
    }
    await loadRecords()
  } finally {
    checking.value = false
  }
}

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="page-container">
    <section class="page-head">
      <h2>系统更新</h2>
      <p>检查并更新系统版本。</p>
    </section>

    <section class="cs-card version-card">
      <div class="version-main">
        <div class="version-icon">
          <el-icon><UploadFilled /></el-icon>
        </div>
        <div class="version-meta">
          <span class="version-label">当前版本</span>
          <strong class="version-value">v{{ info?.version || '—' }}</strong>
          <span class="version-state" :class="statusTone">{{ statusText }}</span>
        </div>
      </div>
      <div class="version-actions">
        <el-button
          v-perm="'platform:system:update:manage'"
          type="primary"
          :loading="checking"
          @click="checkUpdate"
        >
          检查更新
        </el-button>
      </div>
    </section>

    <section class="cs-card log-card">
      <h3>更新日志</h3>
      <div v-if="logs.length" class="log-list">
        <div v-for="item in logs" :key="item.id" class="log-item">
          <span class="log-dot" />
          <div class="log-body">
            <div class="log-head">
              <strong>v{{ item.latestVersion }}</strong>
              <time>{{ formatTime(item.createdAt) }}</time>
            </div>
            <p class="log-notes">{{ item.notes || item.message }}</p>
          </div>
        </div>
      </div>
      <el-empty v-else description="暂无更新日志" :image-size="80" />
    </section>

    <el-dialog v-model="updateVisible" title="发现新版本" width="560px" class="update-dialog">
      <div v-if="result" class="update-body">
        <div class="update-hero">
          <span class="update-badge">新版本</span>
          <strong>v{{ result.latestVersion }}</strong>
          <span class="update-current">当前 v{{ result.currentVersion }}</span>
        </div>
        <p v-if="result.publishedAt" class="update-time">发布时间：{{ formatTime(result.publishedAt) }}</p>
        <div class="update-notes">
          <h4>更新说明</h4>
          <p>{{ result.notes || '该版本未提供更新说明。' }}</p>
        </div>
      </div>
      <template #footer>
        <el-button @click="updateVisible = false">稍后</el-button>
        <el-button v-if="result?.downloadUrl" type="primary" tag="a" :href="result.downloadUrl" target="_blank" rel="noreferrer">
          前往下载
        </el-button>
      </template>
    </el-dialog>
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

.version-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 20px 22px;
  margin-bottom: 16px;
}

.version-main {
  display: flex;
  align-items: center;
  gap: 16px;
  min-width: 0;
}

.version-icon {
  width: 56px;
  height: 56px;
  border-radius: 14px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: #fff;
  font-size: 24px;
  background: linear-gradient(135deg, var(--cs-brand), var(--cs-brand-deep));
  box-shadow: 0 8px 18px rgba(47, 107, 255, 0.25);
  flex-shrink: 0;
}

.version-meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.version-label {
  font-size: 13px;
  color: var(--cs-muted);
}

.version-value {
  font-size: 24px;
  font-weight: 700;
  color: var(--cs-ink);
  line-height: 1.2;
}

.version-state {
  font-size: 12.5px;
}

.version-state.is-latest {
  color: #16a34a;
}

.version-state.is-new {
  color: #d97706;
}

.version-state.is-idle {
  color: var(--cs-muted);
}

.version-actions {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-shrink: 0;
}

.log-card {
  padding: 20px 22px;
}

.log-card h3 {
  margin: 0 0 16px;
  font-size: 15px;
  font-weight: 600;
}

.log-list {
  display: flex;
  flex-direction: column;
}

.log-item {
  position: relative;
  display: flex;
  gap: 14px;
  padding-bottom: 18px;
}

.log-item:last-child {
  padding-bottom: 0;
}

.log-item::before {
  content: '';
  position: absolute;
  left: 5px;
  top: 14px;
  bottom: 0;
  width: 1px;
  background: var(--cs-line);
}

.log-item:last-child::before {
  display: none;
}

.log-dot {
  position: relative;
  z-index: 1;
  width: 11px;
  height: 11px;
  margin-top: 5px;
  border-radius: 50%;
  border: 2px solid var(--cs-brand);
  background: #fff;
  flex-shrink: 0;
}

.log-body {
  min-width: 0;
  flex: 1;
}

.log-head {
  display: flex;
  align-items: baseline;
  gap: 10px;
}

.log-head strong {
  font-size: 14px;
  color: var(--cs-ink);
}

.log-head time {
  font-size: 12px;
  color: var(--cs-muted);
}

.log-notes {
  margin: 6px 0 0;
  font-size: 12.5px;
  line-height: 1.7;
  color: var(--cs-ink-2);
  white-space: pre-wrap;
  word-break: break-word;
}

.update-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.update-hero {
  display: flex;
  align-items: center;
  gap: 10px;
}

.update-hero strong {
  font-size: 22px;
  color: var(--cs-ink);
}

.update-badge {
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 12px;
  color: var(--cs-brand);
  background: rgba(47, 107, 255, 0.1);
}

.update-current {
  margin-left: auto;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.update-time {
  margin: 0;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.update-notes {
  padding: 12px 14px;
  border-radius: 10px;
  background: rgba(47, 107, 255, 0.04);
  border: 1px solid var(--cs-line);
}

.update-notes h4 {
  margin: 0 0 6px;
  font-size: 13px;
  color: var(--cs-ink-2);
}

.update-notes p {
  margin: 0;
  font-size: 13px;
  line-height: 1.7;
  color: var(--cs-ink);
  white-space: pre-wrap;
  word-break: break-word;
}

@media (max-width: 720px) {
  .version-card {
    flex-direction: column;
    align-items: stretch;
  }

  .version-actions {
    justify-content: flex-end;
  }
}
</style>
