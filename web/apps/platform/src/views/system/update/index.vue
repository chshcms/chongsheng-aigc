<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { UploadFilled } from '@element-plus/icons-vue'
import { systemApi, type CommitRecord, type SystemInfoView, type UpdateCheckView } from '@cs/api-sdk'

const loading = ref(false)
const checking = ref(false)
const info = ref<SystemInfoView | null>(null)
const commits = ref<CommitRecord[]>([])
const commitError = ref('')
const result = ref<UpdateCheckView | null>(null)

const updateVisible = ref(false)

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

async function loadCommits() {
  try {
    commits.value = await systemApi.commits(30)
    commitError.value = ''
  } catch (err: any) {
    commits.value = []
    commitError.value = err?.message || '获取提交记录失败'
  }
}

async function load() {
  loading.value = true
  try {
    await Promise.all([loadInfo(), loadCommits()])
  } finally {
    loading.value = false
  }
}

// 检查更新比对仓库 version.go 的版本号：远端更高就弹窗提示更新。
async function checkUpdate() {
  checking.value = true
  try {
    result.value = await systemApi.checkUpdate()
    if (result.value.hasUpdate) {
      updateVisible.value = true
    } else {
      ElMessage.success('当前已是最新版本')
    }
  } finally {
    checking.value = false
  }
}

// 进入页面自动检查一次：有新版本直接弹窗，检查失败不打扰，可手动再试。
async function autoCheck() {
  try {
    result.value = await systemApi.checkUpdate()
    if (result.value.hasUpdate) updateVisible.value = true
  } catch {
    // 自动检查失败保持静默，避免打开页面就弹错误。
  }
}

onMounted(async () => {
  await load()
  await autoCheck()
})
</script>

<template>
  <div v-loading="loading" class="page-container">
    <section class="page-head">
      <h2>系统更新</h2>
      <p>按开源仓库 version.go 中的版本号判断是否有新版本。</p>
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
      <h3 class="card-title">提交记录</h3>
      <p v-if="commitError" class="commit-error">{{ commitError }}</p>
      <div v-if="commits.length" class="commit-list">
        <div v-for="item in commits" :key="item.hash" class="commit-item">
          <code class="commit-hash">{{ item.shortHash }}</code>
          <div class="commit-body">
            <p class="commit-msg">{{ item.message }}</p>
            <span class="commit-meta">{{ item.author }} · {{ formatTime(item.committedAt) }}</span>
          </div>
        </div>
      </div>
      <el-empty v-else-if="!commitError" description="暂无提交记录" :image-size="80" />
    </section>

    <el-dialog v-model="updateVisible" title="发现新版本" width="560px" class="update-dialog">
      <div v-if="result" class="update-body">
        <div class="update-hero">
          <span class="update-badge">新版本</span>
          <code class="update-commit">v{{ result.latestVersion }}</code>
          <span class="update-current">当前 v{{ result.currentVersion }}</span>
        </div>
        <p v-if="result.committedAt" class="update-time">发布时间：{{ formatTime(result.committedAt) }}</p>
        <p v-if="result.author" class="update-time">提交人：{{ result.author }}</p>
        <div class="update-notes">
          <h4>更新介绍</h4>
          <p>{{ result.notes || '该版本未填写更新说明。' }}</p>
        </div>
      </div>
      <template #footer>
        <el-button @click="updateVisible = false">稍后</el-button>
        <el-button v-if="result?.downloadUrl" type="primary" tag="a" :href="result.downloadUrl" target="_blank" rel="noreferrer">
          立即更新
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
  padding: 16px 22px 20px;
}

.card-title {
  margin: 0 0 10px;
  font-size: 14px;
  font-weight: 650;
  color: var(--cs-ink);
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

.update-commit {
  font-size: 16px;
  font-weight: 650;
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

.commit-error {
  margin: 0;
  font-size: 12.5px;
  color: #d97706;
}

.commit-list {
  display: flex;
  flex-direction: column;
}

.commit-item {
  display: flex;
  gap: 12px;
  padding: 10px 0;
  border-bottom: 1px solid var(--cs-line);
}

.commit-item:last-child {
  border-bottom: none;
  padding-bottom: 0;
}

.commit-hash {
  flex-shrink: 0;
  height: fit-content;
  padding: 1px 6px;
  border-radius: 5px;
  font-size: 12px;
  color: var(--cs-brand);
  background: rgba(47, 107, 255, 0.08);
}

.commit-body {
  min-width: 0;
  flex: 1;
}

.commit-msg {
  margin: 0;
  font-size: 13px;
  line-height: 1.6;
  color: var(--cs-ink);
  word-break: break-word;
}

.commit-meta {
  font-size: 12px;
  color: var(--cs-muted);
}
</style>
