<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { pluginApi, type PluginInstance, type PluginLogEntry } from '@cs/api-sdk'
import { useIsMobile } from '@/composables/useResponsive'

const isMobile = useIsMobile()
const loading = ref(false)
const instances = ref<PluginInstance[]>([])

// 实例状态文案与配色：running 绿、unhealthy 橙、idle/stopped 灰，未知状态按灰色兜底。
const STATUS_META: Record<string, { text: string; type: 'success' | 'warning' | 'info' }> = {
  running: { text: '运行中', type: 'success' },
  unhealthy: { text: '异常', type: 'warning' },
  idle: { text: '未启动', type: 'info' },
  stopped: { text: '已停止', type: 'info' },
}
function statusText(status: string) {
  return STATUS_META[status]?.text || status || '未知'
}
function statusType(status: string) {
  return STATUS_META[status]?.type || 'info'
}

function formatTime(value?: string) {
  if (!value) return '—'
  return new Date(value).toLocaleString('zh-CN', { hour12: false })
}

async function load() {
  loading.value = true
  try {
    const res = await pluginApi.instances()
    instances.value = res.items
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '插件实例加载失败')
  } finally {
    loading.value = false
  }
}

// 重启实例：同一个实例同时只允许一次重启请求，避免重复点击。
const restartingCode = ref('')
async function restart(row: PluginInstance) {
  if (restartingCode.value) return
  restartingCode.value = row.code
  try {
    const starting = row.status === 'idle' || row.status === 'stopped'
    await pluginApi.restart(row.code)
    ElMessage.success(`插件 ${row.code} ${starting ? '已启动' : '已重启'}`)
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '重启失败')
  } finally {
    restartingCode.value = ''
  }
}

// 日志抽屉：手动刷新展示 loading，自动刷新时静默拉取避免闪烁。
const logVisible = ref(false)
const logCode = ref('')
const logLoading = ref(false)
const logError = ref('')
const logs = ref<PluginLogEntry[]>([])
const autoRefresh = ref(false)
let logTimer: ReturnType<typeof setInterval> | null = null

function stopLogTimer() {
  if (logTimer !== null) {
    clearInterval(logTimer)
    logTimer = null
  }
}

function startLogTimer() {
  stopLogTimer()
  logTimer = setInterval(() => void loadLogs(true), 3000)
}

async function loadLogs(silent = false) {
  const code = logCode.value
  if (!code) return
  if (!silent) logLoading.value = true
  try {
    const res = await pluginApi.logs(code, 200)
    logs.value = res.items
    logError.value = ''
  } catch (err) {
    logError.value = err instanceof Error ? err.message : '日志加载失败'
  } finally {
    if (!silent) logLoading.value = false
  }
}

function openLogs(row: PluginInstance) {
  logCode.value = row.code
  logs.value = []
  logError.value = ''
  autoRefresh.value = false
  stopLogTimer()
  logVisible.value = true
  void loadLogs()
}

// 自动刷新开关控制 3 秒定时器；关闭抽屉或离开页面时统一清理。
watch(autoRefresh, (enabled) => {
  if (enabled) {
    startLogTimer()
  } else {
    stopLogTimer()
  }
})

watch(logVisible, (visible) => {
  if (!visible) {
    autoRefresh.value = false
    stopLogTimer()
  }
})

onMounted(load)
onBeforeUnmount(stopLogTimer)
</script>

<template>
  <div>
    <div class="toolbar">
      <div>
        <h2>插件实例</h2>
        <p class="sub">展示所有声明了后端运行时的插件应用；首次访问会自动启动，也可在此查看日志、启动或重启实例。</p>
      </div>
      <el-button :loading="loading" @click="load">刷新</el-button>
    </div>

    <el-table v-loading="loading" :data="instances" stripe>
      <el-table-column prop="code" label="应用编码" min-width="160" show-overflow-tooltip />
      <el-table-column prop="runtime" label="runtime" width="100" />
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag :type="statusType(row.status)" size="small" effect="plain">
            {{ statusText(row.status) }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="baseUrl" min-width="220" show-overflow-tooltip>
        <template #default="{ row }">
          <span v-if="row.baseUrl">{{ row.baseUrl }}</span>
          <span v-else class="muted">—</span>
        </template>
      </el-table-column>
      <el-table-column label="重启次数" width="100" align="center">
        <template #default="{ row }">{{ row.restarts }}</template>
      </el-table-column>
      <el-table-column label="启动时间" width="170">
        <template #default="{ row }">{{ formatTime(row.startedAt) }}</template>
      </el-table-column>
      <el-table-column label="最近检查" width="170">
        <template #default="{ row }">{{ formatTime(row.lastCheckAt) }}</template>
      </el-table-column>
      <el-table-column label="最后错误" min-width="220" show-overflow-tooltip>
        <template #default="{ row }">
          <span v-if="row.lastError" class="error-text">{{ row.lastError }}</span>
          <span v-else class="muted">—</span>
        </template>
      </el-table-column>
      <el-table-column label="操作" :width="isMobile ? 84 : 130" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click="openLogs(row)">日志</el-button>
          <el-button
            v-perm="'platform:plugin:manage'"
            link
            type="warning"
            :loading="restartingCode === row.code"
            :disabled="!!restartingCode && restartingCode !== row.code"
            @click="restart(row)"
          >
            {{ row.status === 'idle' || row.status === 'stopped' ? '启动' : '重启' }}
          </el-button>
        </template>
      </el-table-column>
      <template #empty>
        <el-empty v-if="!loading" description="暂无插件实例" />
      </template>
    </el-table>

    <el-drawer
      v-model="logVisible"
      :title="`插件日志 · ${logCode}`"
      :size="isMobile ? '100%' : '720px'"
    >
      <div class="log-toolbar">
        <el-switch v-model="autoRefresh" active-text="自动刷新（3 秒）" />
        <el-button :loading="logLoading" @click="loadLogs()">刷新</el-button>
      </div>

      <el-alert v-if="logError" type="error" :closable="false" show-icon :title="logError" class="log-alert" />

      <div v-loading="logLoading" class="log-panel">
        <el-empty v-if="!logLoading && !logs.length" description="暂无日志" />
        <div
          v-for="(item, index) in logs"
          :key="`${item.time}-${index}`"
          class="log-line"
          :class="{ 'is-error': item.level === 'error', 'is-warn': item.level === 'warn' }"
        >
          <span class="log-time">{{ item.time }}</span>
          <span class="log-level">{{ (item.level || 'info').toUpperCase() }}</span>
          <span class="log-content">{{ item.line }}</span>
        </div>
      </div>
    </el-drawer>
  </div>
</template>

<style scoped>
.toolbar {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  margin-bottom: 16px;
  gap: 12px;
}
.toolbar h2 {
  margin: 0 0 4px;
  font-size: 18px;
}
.sub {
  margin: 0;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
.muted {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.error-text {
  color: var(--el-color-danger);
  font-size: 12px;
}
.log-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}
.log-alert {
  margin-bottom: 12px;
}
.log-panel {
  min-height: 160px;
  max-height: calc(100vh - 220px);
  overflow-y: auto;
}
/* 日志使用等宽字体并保留原始换行，便于排查堆栈信息。 */
.log-line {
  display: flex;
  gap: 10px;
  padding: 2px 0;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, 'Courier New', monospace;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-regular);
}
.log-time {
  flex: none;
  color: var(--el-text-color-secondary);
}
.log-level {
  flex: none;
  width: 48px;
  color: var(--el-text-color-secondary);
}
.log-content {
  flex: 1;
  min-width: 0;
  white-space: pre-wrap;
  word-break: break-all;
}
.log-line.is-warn {
  color: var(--el-color-warning);
}
.log-line.is-error {
  color: var(--el-color-danger);
}
.log-line.is-error .log-time,
.log-line.is-error .log-level {
  color: var(--el-color-danger);
}
@media (max-width: 720px) {
  .toolbar {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
