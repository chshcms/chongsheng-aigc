<script setup lang="ts">
// AI日志：总后台查看各站点的 AI 调用记录，包含请求参数、返回结果与失败错误。
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { aiApi, tenantApi, type AIUsageLog, type TenantSummary } from '@cs/api-sdk'
import { useIsMobile } from '@/composables/useResponsive'

const isMobile = useIsMobile()

const tenants = ref<TenantSummary[]>([])
const tenantId = ref('')
const loading = ref(false)
const rows = ref<AIUsageLog[]>([])
const total = ref(0)
const query = reactive({ page: 1, pageSize: 20, capability: '', status: '', provider: '', keyword: '' })

const detailVisible = ref(false)
const detail = ref<AIUsageLog | null>(null)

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

const statusOptions = [
  { value: '', label: '全部结果' },
  { value: 'success', label: '成功' },
  { value: 'failed', label: '失败' },
]

async function loadTenants() {
  try {
    const res = await tenantApi.list({ page: 1, pageSize: 100 })
    tenants.value = res.list
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载站点失败')
  }
  await load()
}

async function load() {
  loading.value = true
  try {
    const res = await aiApi.platformLogs({
      tenantId: tenantId.value || undefined,
      page: query.page,
      pageSize: query.pageSize,
      capability: query.capability || undefined,
      status: query.status || undefined,
      provider: query.provider || undefined,
      keyword: query.keyword || undefined,
    })
    rows.value = res.list
    total.value = res.total
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载 AI 日志失败')
  } finally {
    loading.value = false
  }
}

function search() {
  query.page = 1
  void load()
}

function openDetail(row: AIUsageLog) {
  detail.value = row
  detailVisible.value = true
}

// 新日志会把实际发往厂商的请求与返回挂在 upstreamRequests / upstreamResponses 下。
function extractUpstream(raw: string | undefined, key: 'upstreamRequests' | 'upstreamResponses') {
  if (!raw) return ''
  try {
    const parsed = JSON.parse(raw) as Record<string, unknown>
    if (parsed && typeof parsed === 'object' && key in parsed) {
      return JSON.stringify(parsed[key], null, 2)
    }
  } catch {
    // 非 JSON 时回退原文展示
  }
  return ''
}

const upstreamRequestText = computed(() => extractUpstream(detail.value?.requestJson, 'upstreamRequests'))
const upstreamResponseText = computed(() => extractUpstream(detail.value?.responseJson, 'upstreamResponses'))

function formatTime(value?: string | null) {
  if (!value) return '—'
  return new Date(value).toLocaleString('zh-CN', { hour12: false })
}

function formatMoney(value: number, currency: string) {
  return `${(value || 0).toFixed(4)} ${currency || 'CNY'}`
}

function formatJsonPayload(raw?: string) {
  if (!raw) return '—'
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

onMounted(() => {
  void loadTenants()
})
</script>

<template>
  <div class="ai-log-page">
    <div class="toolbar">
      <div>
        <h2>AI日志</h2>
        <p class="sub">记录每次 AI 调用的提交参数与返回内容，包含失败的调用与上游错误信息。</p>
      </div>
      <div class="actions">
        <el-select v-model="tenantId" placeholder="全部站点" clearable style="width: 180px" @change="search">
          <el-option label="全部站点" value="" />
          <el-option v-for="item in tenants" :key="item.id" :label="item.name" :value="item.id" />
        </el-select>
        <el-select v-model="query.status" placeholder="全部结果" style="width: 120px" @change="search">
          <el-option v-for="item in statusOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-select v-model="query.capability" placeholder="全部能力" style="width: 130px" @change="search">
          <el-option v-for="item in capabilityOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-input v-model="query.provider" placeholder="厂商" clearable style="width: 120px" @keyup.enter="search" />
        <el-input v-model="query.keyword" placeholder="站点名称" clearable style="width: 160px" @keyup.enter="search" />
        <el-button type="primary" @click="search">查询</el-button>
        <el-button @click="load">刷新</el-button>
      </div>
    </div>

    <el-empty v-if="!tenants.length" description="暂无站点" />

    <template v-else>
      <el-table v-loading="loading" :data="rows" stripe>
        <template #empty>
          <el-empty description="暂无 AI 日志记录" :image-size="80" />
        </template>
        <el-table-column type="expand" width="42">
          <template #default="{ row }">
            <div class="payload-grid">
              <div class="payload-item">
                <div class="payload-label">提交参数</div>
                <pre>{{ formatJsonPayload(row.requestJson) }}</pre>
              </div>
              <div class="payload-item">
                <div class="payload-label">返回内容</div>
                <pre>{{ formatJsonPayload(row.responseJson) }}</pre>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="时间" width="165">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="站点" min-width="130" show-overflow-tooltip>
          <template #default="{ row }">{{ row.tenantName || row.tenantCode || row.tenantId || '—' }}</template>
        </el-table-column>
        <el-table-column label="结果" width="86">
          <template #default="{ row }">
            <el-tag :type="row.status === 'failed' ? 'danger' : 'success'" size="small" effect="light">
              {{ row.status === 'failed' ? '失败' : '成功' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="能力" width="130">
          <template #default="{ row }">{{ row.capability || '—' }}</template>
        </el-table-column>
        <el-table-column prop="scene" label="场景" min-width="130" show-overflow-tooltip />
        <el-table-column label="厂商 / 模型" min-width="150">
          <template #default="{ row }">
            <div>{{ row.provider || '—' }}</div>
            <div class="muted">{{ row.model || '—' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="用量" width="140">
          <template #default="{ row }">
            <div>{{ row.quantity }} {{ row.unit }}</div>
            <div class="muted">in {{ row.tokensIn }} / out {{ row.tokensOut }}</div>
          </template>
        </el-table-column>
        <el-table-column label="金额" width="140">
          <template #default="{ row }">
            <div>{{ formatMoney(row.retailAmount, row.currency) }}</div>
            <div class="muted">成本 {{ formatMoney(row.costAmount, row.currency) }}</div>
          </template>
        </el-table-column>
        <el-table-column label="耗时" width="92">
          <template #default="{ row }">{{ row.latencyMs ? `${row.latencyMs} ms` : '—' }}</template>
        </el-table-column>
        <el-table-column prop="requestId" label="请求 ID" min-width="160" show-overflow-tooltip />
        <el-table-column prop="upstreamJobId" label="上游任务 ID" min-width="160" show-overflow-tooltip />
        <el-table-column label="操作" width="96" fixed="right">
          <template #default="{ row }">
            <el-button type="primary" link @click="openDetail(row)">查看详情</el-button>
          </template>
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

    <el-dialog v-model="detailVisible" title="AI 日志详情" :width="isMobile ? '94%' : '780px'" destroy-on-close>
      <template v-if="detail">
        <el-descriptions :column="2" border size="small">
          <el-descriptions-item label="时间">{{ formatTime(detail.createdAt) }}</el-descriptions-item>
          <el-descriptions-item label="结果">
            {{ detail.status === 'failed' ? '失败' : '成功' }}
          </el-descriptions-item>
          <el-descriptions-item label="能力">{{ detail.capability || '—' }}</el-descriptions-item>
          <el-descriptions-item label="场景">{{ detail.scene || '—' }}</el-descriptions-item>
          <el-descriptions-item label="厂商 / 模型">
            {{ detail.provider || '—' }} / {{ detail.model || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="站点">
            {{ detail.tenantName || detail.tenantCode || detail.tenantId || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="用量">
            {{ detail.quantity }} {{ detail.unit }}（in {{ detail.tokensIn }} / out {{ detail.tokensOut }}）
          </el-descriptions-item>
          <el-descriptions-item label="金额">
            {{ formatMoney(detail.retailAmount, detail.currency) }}（成本 {{ formatMoney(detail.costAmount, detail.currency) }}）
          </el-descriptions-item>
          <el-descriptions-item label="耗时">
            {{ detail.latencyMs ? `${detail.latencyMs} ms` : '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="请求 ID">{{ detail.requestId || '—' }}</el-descriptions-item>
        </el-descriptions>
        <div v-if="detail.errorMsg" class="detail-block">
          <div class="payload-label">错误信息</div>
          <pre class="error">{{ detail.errorMsg }}</pre>
        </div>
        <div class="detail-block">
          <div class="payload-label">{{ upstreamRequestText ? '提交到厂商的请求' : '提交参数' }}</div>
          <pre>{{ upstreamRequestText || formatJsonPayload(detail.requestJson) }}</pre>
        </div>
        <div class="detail-block">
          <div class="payload-label">{{ upstreamResponseText ? '厂商返回内容' : '返回内容' }}</div>
          <pre>{{ upstreamResponseText || formatJsonPayload(detail.responseJson) }}</pre>
        </div>
      </template>
    </el-dialog>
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
.muted {
  color: #8a95a5;
  font-size: 11.5px;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
.payload-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
  padding: 8px 12px;
}
.payload-item {
  min-width: 0;
}
.payload-label {
  margin-bottom: 6px;
  color: #4e5969;
  font-size: 12px;
  font-weight: 600;
}
.payload-item pre,
.detail-block pre {
  margin: 0;
  max-height: 320px;
  overflow: auto;
  padding: 10px 12px;
  border-radius: 8px;
  background: #f7f8fa;
  border: 1px solid #eceef2;
  color: #1f2329;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
}
.detail-block {
  margin-top: 14px;
}
.detail-block pre.error {
  background: #fef3f2;
  border-color: #fde2e1;
  color: #d54941;
}
@media (max-width: 768px) {
  .payload-grid {
    grid-template-columns: 1fr;
  }
}
</style>
