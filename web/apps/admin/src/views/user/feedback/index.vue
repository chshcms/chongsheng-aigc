<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { userAdminApi, type UserFeedback } from '@cs/api-sdk'

const loading = ref(false)
const rows = ref<UserFeedback[]>([])
const status = ref('')
const replyVisible = ref(false)
const replyText = ref('')
const current = ref<UserFeedback | null>(null)
const page = ref(1)
const pageSize = ref(10)

const pagedRows = computed(() => {
  const start = (page.value - 1) * pageSize.value
  return rows.value.slice(start, start + pageSize.value)
})

async function load() {
  loading.value = true
  try {
    rows.value = await userAdminApi.feedbacks(status.value)
    page.value = 1
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function openReply(row: UserFeedback) {
  current.value = row
  replyText.value = row.reply || ''
  replyVisible.value = true
}

async function submitReply() {
  if (!current.value) return
  if (!replyText.value.trim()) {
    ElMessage.warning('请填写回复内容')
    return
  }
  try {
    await userAdminApi.reply(current.value.id, replyText.value.trim())
    ElMessage.success('已回复')
    replyVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '回复失败')
  }
}

function statusText(value: string) {
  return value === 'resolved' ? '已处理' : '处理中'
}

onMounted(load)
</script>

<template>
  <div class="page-container">
    <div class="page-header">
      <div>
        <h2>用户反馈</h2>
        <p>查看站点用户提交的意见与问题，回复后状态自动标记为已处理。</p>
      </div>
      <el-select v-model="status" placeholder="全部状态" clearable style="width: 140px" @change="load">
        <el-option label="处理中" value="pending" />
        <el-option label="已处理" value="resolved" />
      </el-select>
    </div>

    <div class="cs-card">
      <el-table v-loading="loading" :data="pagedRows" stripe class="feedback-table">
        <el-table-column prop="content" label="反馈内容" min-width="260" show-overflow-tooltip />
        <el-table-column prop="contact" label="联系方式" min-width="160" />
        <el-table-column prop="page" label="来源页面" width="110" />
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 'resolved' ? 'success' : 'warning'">
              {{ statusText(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="reply" label="官方回复" min-width="200" show-overflow-tooltip />
        <el-table-column label="提交时间" width="170">
          <template #default="{ row }">{{ new Date(row.createdAt).toLocaleString('zh-CN', { hour12: false }) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="70" fixed="right" align="center">
          <template #default="{ row }">
            <el-button link type="primary" v-perm="'admin:user:feedback:reply'" @click="openReply(row)">
              回复
            </el-button>
          </template>
        </el-table-column>
        <template #empty>
          <el-empty description="暂无用户反馈" />
        </template>
      </el-table>

      <div class="pager">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :total="rows.length"
          layout="total, prev, pager, next, sizes"
          :page-sizes="[10, 20, 50]"
        />
      </div>
    </div>

    <el-dialog v-model="replyVisible" title="回复反馈" width="480px">
      <p class="quote">{{ current?.content }}</p>
      <el-input
        v-model="replyText"
        type="textarea"
        :rows="4"
        maxlength="500"
        show-word-limit
        placeholder="填写给用户的回复内容"
      />
      <template #footer>
        <el-button @click="replyVisible = false">取消</el-button>
        <el-button type="primary" @click="submitReply">提交回复</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.page-header {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}

.page-header h2 {
  margin: 0;
  font-size: 18px;
}

.page-header p {
  margin: 6px 0 0;
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}

.quote {
  margin: 0 0 12px;
  padding: 10px 12px;
  border-radius: 10px;
  background: var(--el-fill-color-light);
  font-size: 12.5px;
  color: var(--el-text-color-regular);
  white-space: pre-wrap;
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding: 12px 0;
}

.feedback-table :deep(.el-table__cell) {
  padding: 16px 0;
}
</style>
