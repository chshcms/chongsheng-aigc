<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { clientAiApi, type AITask } from '@cs/api-sdk'

// 任务记录：包含排队中、生成中、失败与已完成的生成任务。
const loading = ref(false)
const list = ref<AITask[]>([])
const total = ref(0)
const query = reactive({ page: 1, pageSize: 15, capability: '', status: '' })

const capabilityOptions = [
  { value: '', label: '全部能力' },
  { value: 'chat', label: 'AI 对话' },
  { value: 'image', label: '图片生成' },
  { value: 'video', label: '视频生成' },
  { value: 'music', label: '音乐生成' },
  { value: 'tts', label: '语音合成' },
  { value: 'asr', label: '语音识别' },
  { value: 'digital_human', label: '数字人视频' },
]
const statusOptions = [
  { value: '', label: '全部状态' },
  { value: 'running', label: '进行中' },
  { value: 'failed', label: '失败' },
  { value: 'succeeded', label: '已完成' },
]
const statusText: Record<string, string> = {
  queued: '排队中',
  running: '生成中',
  succeeded: '已完成',
  failed: '失败',
  canceled: '已取消',
  canceling: '取消中',
  blocked: '已拦截',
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
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString('zh-CN', { hour12: false })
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
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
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
        <h2>任务记录</h2>
        <p class="sub">排队中、生成中、失败与已完成的任务都可以在这里查看。</p>
      </div>
      <div class="actions">
        <el-select v-model="query.capability" style="width: 130px" @change="search">
          <el-option v-for="item in capabilityOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-select v-model="query.status" style="width: 120px" @change="search">
          <el-option v-for="item in statusOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-button @click="load">刷新</el-button>
      </div>
    </div>

    <el-table v-loading="loading" :data="list" stripe>
      <template #empty>
        <el-empty description="暂无任务记录" :image-size="80" />
      </template>
      <el-table-column prop="id" label="任务 ID" min-width="200" show-overflow-tooltip />
      <el-table-column prop="capability" label="能力" width="140" />
      <el-table-column prop="model" label="模型" min-width="140" show-overflow-tooltip />
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag :type="statusType(row.status)" size="small" effect="light">{{ statusText[row.status] || row.status }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="进度" width="80">
        <template #default="{ row }">{{ row.progress || 0 }}%</template>
      </el-table-column>
      <el-table-column prop="errorMsg" label="失败原因" min-width="180" show-overflow-tooltip />
      <el-table-column label="时间" width="165">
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
