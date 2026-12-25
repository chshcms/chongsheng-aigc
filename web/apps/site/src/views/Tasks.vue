<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { clientAiApi, type AITask } from '@cs/api-sdk'
import { dateLocale, t } from '../utils/i18n'

// 任务记录：包含排队中、生成中、失败与已完成的生成任务。
const loading = ref(false)
const list = ref<AITask[]>([])
const total = ref(0)
const query = reactive({ page: 1, pageSize: 15, capability: '', status: '' })

const capabilityOptions = computed(() => [
  { value: '', label: t('tasks.allCapability') },
  { value: 'chat', label: t('tasks.capChat') },
  { value: 'image', label: t('tasks.capImage') },
  { value: 'video', label: t('tasks.capVideo') },
  { value: 'music', label: t('tasks.capMusic') },
  { value: 'tts', label: t('tasks.capTts') },
  { value: 'asr', label: t('tasks.capAsr') },
  { value: 'digital_human', label: t('tasks.capDigital') },
  { value: 'realtime_digital_human', label: t('tasks.capRealtimeDigital') },
])
const statusOptions = computed(() => [
  { value: '', label: t('tasks.allStatus') },
  { value: 'running', label: t('tasks.statusRunningFilter') },
  { value: 'failed', label: t('tasks.statusFailed') },
  { value: 'succeeded', label: t('tasks.statusSucceeded') },
])
const statusKeys: Record<string, string> = {
  queued: 'tasks.statusQueued',
  running: 'tasks.statusRunning',
  succeeded: 'tasks.statusSucceeded',
  failed: 'tasks.statusFailed',
  canceled: 'tasks.statusCanceled',
  canceling: 'tasks.statusCanceling',
  blocked: 'tasks.statusBlocked',
}

function statusText(status: string) {
  return statusKeys[status] ? t(statusKeys[status]) : status
}

function statusType(status: string) {
  if (status === 'failed') return 'danger'
  if (status === 'succeeded') return 'success'
  if (status === 'running' || status === 'queued') return 'primary'
  return 'info'
}

function formatTime(value?: string) {
  if (!value) return '—'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString(dateLocale(), { hour12: false })
}

async function load() {
  loading.value = true
  try {
    const res = await clientAiApi.tasks({
      page: query.page,
      pageSize: query.pageSize,
      capability: query.capability || undefined,
      status: query.status || undefined,
    })
    list.value = res.list
    total.value = res.total
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('tasks.loadFailed'))
  } finally {
    loading.value = false
  }
}

function search() {
  query.page = 1
  void load()
}

onMounted(load)
</script>

<template>
  <div class="tasks page-card">
    <div class="head">
      <div>
        <h2>{{ t('tasks.title') }}</h2>
        <p class="sub">{{ t('tasks.subtitle') }}</p>
      </div>
      <div class="actions">
        <el-select v-model="query.capability" style="width: 130px" @change="search">
          <el-option v-for="item in capabilityOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-select v-model="query.status" style="width: 120px" @change="search">
          <el-option v-for="item in statusOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-button @click="load">{{ t('tasks.refresh') }}</el-button>
      </div>
    </div>

    <el-table v-loading="loading" :data="list" stripe>
      <template #empty>
        <el-empty :description="t('tasks.empty')" :image-size="80" />
      </template>
      <el-table-column prop="id" :label="t('tasks.colId')" min-width="200" show-overflow-tooltip />
      <el-table-column prop="capability" :label="t('tasks.colCapability')" width="140" />
      <el-table-column prop="model" :label="t('tasks.colModel')" min-width="140" show-overflow-tooltip />
      <el-table-column :label="t('tasks.colStatus')" width="100">
        <template #default="{ row }">
          <el-tag :type="statusType(row.status)" size="small" effect="light">{{ statusText(row.status) }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column :label="t('tasks.colProgress')" width="80">
        <template #default="{ row }">{{ row.progress || 0 }}%</template>
      </el-table-column>
      <el-table-column prop="errorMsg" :label="t('tasks.colError')" min-width="180" show-overflow-tooltip />
      <el-table-column :label="t('tasks.colTime')" width="165">
        <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
      </el-table-column>
    </el-table>

    <div class="pager">
      <el-pagination
        v-model:current-page="query.page"
        v-model:page-size="query.pageSize"
        :total="total"
        :page-sizes="[15, 30, 50]"
        layout="total, sizes, prev, pager, next"
        @current-change="load"
        @size-change="search"
      />
    </div>
  </div>
</template>

<style scoped>
.tasks {
  padding: 20px;
}
.head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}
.head h2 {
  margin: 0;
  font-size: 18px;
}
.sub {
  margin: 6px 0 0;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
.actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
