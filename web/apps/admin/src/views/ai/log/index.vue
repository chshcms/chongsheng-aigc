<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { aiApi, type AIUsageLog } from '@cs/api-sdk'

const loading = ref(false)
const rows = ref<AIUsageLog[]>([])
const total = ref(0)
const query = reactive({ page: 1, pageSize: 20, capability: '', provider: '', keyword: '', status: '' })

const capabilityOptions = [
  { value: '', label: '全部能力' },
  { value: 'chat', label: '文本对话' },
  { value: 'image', label: '图片生成' },
  { value: 'video', label: '视频生成' },
  { value: 'tts', label: '语音合成' },
  { value: 'asr', label: '语音识别' },
  { value: 'music', label: '音乐生成' },
  { value: 'digital_human', label: '数字人' },
  { value: 'realtime_digital_human', label: '实时数字人' },
  { value: 'voice_clone', label: '声音复刻' },
  { value: 'audio', label: '音频生成' },
  { value: 'embedding', label: '向量' },
  { value: 'rerank', label: '重排' },
  { value: 'moderation', label: '内容审核' },
]

async function load() {
  loading.value = true
  try {
    const res = await aiApi.usageLogs({
      page: query.page,
      pageSize: query.pageSize,
      capability: query.capability || undefined,
      provider: query.provider || undefined,
      keyword: query.keyword || undefined,
      status: query.status || undefined,
    })
    rows.value = res.list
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

function formatTime(value: string) {
  return value ? new Date(value).toLocaleString('zh-CN') : '—'
}

function money(value: number, currency: string) {
  return `${(value || 0).toFixed(4)} ${currency || 'CNY'}`
}

onMounted(() => {
  void load()
})
</script>

<template>
  <div>
    <div class="toolbar">
      <div>
        <h2>AI日志</h2>
        <p class="sub">记录每次 AI 调用的能力、模型、用量与计费金额。</p>
      </div>
      <div class="actions">
        <el-input v-model="query.keyword" placeholder="昵称 / 手机号 / 邮箱" clearable style="width: 180px" @keyup.enter="search" />
        <el-input v-model="query.provider" placeholder="厂商" clearable style="width: 120px" @keyup.enter="search" />
        <el-select v-model="query.capability" style="width: 130px" @change="search">
          <el-option v-for="item in capabilityOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-select v-model="query.status" placeholder="全部结果" style="width: 120px" @change="search">
          <el-option label="全部结果" value="" />
          <el-option label="成功" value="success" />
          <el-option label="失败" value="failed" />
        </el-select>
        <el-button type="primary" @click="search">查询</el-button>
      </div>
    </div>

    <el-table v-loading="loading" :data="rows" stripe>
      <el-table-column prop="requestId" label="请求 ID" min-width="180" show-overflow-tooltip />
      <el-table-column prop="capability" label="能力" width="140" />
      <el-table-column label="结果" width="90">
        <template #default="{ row }">
          <el-tag :type="row.status === 'failed' ? 'danger' : 'success'" size="small" effect="light">
            {{ row.status === 'failed' ? '失败' : '成功' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="scene" label="场景" min-width="140" show-overflow-tooltip />
      <el-table-column label="模型" min-width="120">
        <template #default="{ row }">
          <div>{{ row.provider }}</div>
          <div class="muted">{{ row.model }}</div>
        </template>
      </el-table-column>
      <el-table-column label="用户" min-width="120">
        <template #default="{ row }">
          <div>{{ row.nickname || row.userId || '—' }}</div>
          <div class="muted">{{ row.phone || row.email || row.userType || '—' }}</div>
        </template>
      </el-table-column>
      <el-table-column label="用量" width="150">
        <template #default="{ row }">
          <div>{{ row.quantity }} {{ row.unit }}</div>
          <div class="muted">in {{ row.tokensIn }} / out {{ row.tokensOut }}</div>
        </template>
      </el-table-column>
      <el-table-column label="金额" width="140">
        <template #default="{ row }">
          <div>{{ money(row.retailAmount, row.currency) }}</div>
          <div class="muted">成本 {{ money(row.costAmount, row.currency) }}</div>
        </template>
      </el-table-column>
      <el-table-column label="耗时" width="120">
        <template #default="{ row }">{{ row.latencyMs ? `${row.latencyMs} ms` : '—' }}</template>
      </el-table-column>
      <el-table-column label="时间" width="165">
        <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
      </el-table-column>
    </el-table>

    <div class="pager">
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
  </div>
</template>

<style scoped>
.toolbar {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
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
}
.muted {
  color: #8a95a5;
  font-size: 11.5px;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
