<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { aiApi, tenantApi, type AITask, type TenantSummary } from '@cs/api-sdk'

const loading = ref(false)
const rows = ref<(AITask & { tenantName?: string })[]>([])
const total = ref(0)
const query = reactive({ page: 1, pageSize: 20, capability: '', status: '' })

const tenants = ref<TenantSummary[]>([])
const tenantId = ref('')

const statusOptions = [
  { value: '', label: '全部状态' },
  { value: 'queued', label: '排队中' },
  { value: 'running', label: '生成中' },
  { value: 'failed', label: '失败' },
  { value: 'succeeded', label: '已完成' },
  { value: 'canceled', label: '已取消' },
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
const capabilityOptions = [
  { value: '', label: '全部能力' },
  { value: 'image', label: '图片生成' },
  { value: 'video', label: '视频生成' },
  { value: 'digital_human', label: '数字人' },
]

function statusType(status: string) {
  if (status === 'failed') return 'danger'
  if (status === 'succeeded') return 'success'
  if (status === 'running' || status === 'queued') return 'primary'
  return 'info'
}

function formatTime(value: string | null) {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString('zh-CN', { hour12: false })
}

async function loadTenants() {
  try {
    const res = await tenantApi.list({ page: 1, pageSize: 100 })
    tenants.value = res.list
  } catch {
    // 站点列表仅用于筛选，加载失败时保持空列表即可。
  }
}

async function load() {
  loading.value = true
  try {
    const res = await aiApi.platformTasks({
      tenantId: tenantId.value || undefined,
      page: query.page,
      pageSize: query.pageSize,
      capability: query.capability || undefined,
      status: query.status || undefined,
    })
    rows.value = res.list
    total.value = res.total
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载任务记录失败')
  } finally {
    loading.value = false
  }
}

function search() {
  query.page = 1
  void load()
}

onMounted(() => {
  void loadTenants()
  void load()
})
</script>

<template>
  <div class="page">
    <div class="toolbar">
      <div>
        <h2>任务记录</h2>
        <p class="sub">包含各站点排队中、生成中、失败与已完成的任务，执行中的任务也能实时查看。</p>
      </div>
      <div class="actions">
        <el-select v-model="tenantId" placeholder="全部站点" clearable style="width: 180px" @change="search">
          <el-option label="全部站点" value="" />
          <el-option v-for="item in tenants" :key="item.id" :label="item.name" :value="item.id" />
        </el-select>
        <el-select v-model="query.capability" placeholder="全部能力" style="width: 130px" @change="search">
          <el-option v-for="item in capabilityOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-select v-model="query.status" placeholder="全部状态" style="width: 120px" @change="search">
          <el-option v-for="item in statusOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-button @click="load">刷新</el-button>
      </div>
    </div>

    <el-empty v-if="!tenants.length" description="暂无站点" />

    <template v-else>
      <el-table v-loading="loading" :data="rows" stripe>
        <template #empty>
          <el-empty description="暂无任务记录" :image-size="80" />
        </template>
        <el-table-column prop="id" label="任务 ID" min-width="200" show-overflow-tooltip />
        <el-table-column prop="upstreamJobId" label="上游任务 ID" min-width="180" show-overflow-tooltip />
        <el-table-column label="站点" min-width="130" show-overflow-tooltip>
          <template #default="{ row }">{{ row.tenantName || row.tenantId || '—' }}</template>
        </el-table-column>
        <el-table-column prop="capability" label="能力" width="130" />
        <el-table-column prop="model" label="模型" min-width="140" show-overflow-tooltip />
        <el-table-column label="状态" width="100" align="center">
          <template #default="{ row }">
            <el-tag :type="statusType(row.status)" size="small" effect="light">
              {{ statusText[row.status] || row.status }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="进度" width="80" align="center">
          <template #default="{ row }">{{ row.progress || 0 }}%</template>
        </el-table-column>
        <el-table-column prop="errorMsg" label="失败原因" min-width="180" show-overflow-tooltip />
        <el-table-column label="时间" width="165">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
      </el-table>

      <div v-if="total > 0" class="pager">
        <el-pagination
          v-model:current-page="query.page"
          v-model:page-size="query.pageSize"
          :total="total"
          :page-sizes="[20, 50, 100]"
          layout="total, sizes, prev, pager, next"
          @current-change="load"
          @size-change="search"
        />
      </div>
    </template>
  </div>
</template>

<style scoped>
.toolbar {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}

.toolbar h2 {
  margin: 0;
  font-size: 18px;
}

.toolbar .sub {
  margin: 4px 0 0;
  color: #8a95a5;
  font-size: 12.5px;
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
