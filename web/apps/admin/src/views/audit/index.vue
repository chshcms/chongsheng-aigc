<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { iamApi, type AuditLog, type LoginLog } from '@cs/api-sdk'

const tab = ref('audit')
const loading = ref(false)
const rows = ref<AuditLog[]>([])
const total = ref(0)
const loginRows = ref<LoginLog[]>([])
const loginTotal = ref(0)
const loginPage = reactive({ page: 1, pageSize: 10 })
const filters = reactive({ module: '', action: '', result: '', keyword: '', page: 1, pageSize: 10 })

async function loadAudit() {
  loading.value = true
  try {
    const res = await iamApi.audit.list(filters)
    rows.value = res.list
    total.value = res.total
  } finally {
    loading.value = false
  }
}

async function loadLogin() {
  loading.value = true
  try {
    const res = await iamApi.audit.loginLogs(loginPage)
    loginRows.value = res.list
    loginTotal.value = res.total
  } finally {
    loading.value = false
  }
}

function switchTab(name: string) {
  if (name === 'login' && !loginRows.value.length) {
    void loadLogin()
  }
}

function formatTime(value: string) {
  return value ? new Date(value).toLocaleString('zh-CN', { hour12: false }) : '—'
}

function actorText(row: AuditLog) {
  if (!row.actorId) return '系统'
  return `${row.actorType === 'platform' ? '平台' : '成员'} · ${row.actorId.slice(-8)}`
}

onMounted(loadAudit)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>审计日志</h2>
        <p>记录登录、成员、角色、越权等敏感操作；默认保留 180 天。</p>
      </div>
    </section>

    <section class="cs-card">
      <el-tabs v-model="tab" @tab-change="switchTab">
        <el-tab-pane label="操作审计" name="audit">
          <div class="toolbar">
            <el-input
              v-model="filters.keyword"
              placeholder="搜索对象或操作人"
              clearable
              style="width: 220px"
              @keyup.enter="loadAudit"
              @clear="loadAudit"
            />
            <el-select v-model="filters.module" placeholder="全部模块" clearable style="width: 140px" @change="loadAudit">
              <el-option label="认证" value="auth" />
              <el-option label="组织权限" value="iam" />
              <el-option label="租户" value="tenant" />
            </el-select>
            <el-select v-model="filters.result" placeholder="全部结果" clearable style="width: 130px" @change="loadAudit">
              <el-option label="成功" value="success" />
              <el-option label="拒绝" value="denied" />
              <el-option label="失败" value="fail" />
            </el-select>
            <el-button @click="loadAudit">查询</el-button>
          </div>

          <el-table v-loading="loading" :data="rows" row-key="id">
            <el-table-column label="时间" width="170">
              <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
            </el-table-column>
            <el-table-column label="操作人" min-width="150">
              <template #default="{ row }">{{ actorText(row) }}</template>
            </el-table-column>
            <el-table-column label="模块" width="110" prop="module" />
            <el-table-column label="动作" width="180" prop="action" />
            <el-table-column label="对象" min-width="180" prop="object" />
            <el-table-column label="结果" width="100">
              <template #default="{ row }">
                <el-tag size="small" :type="row.result === 'success' ? 'success' : row.result === 'denied' ? 'warning' : 'danger'">
                  {{ row.result }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="TraceId" width="160">
              <template #default="{ row }"><span class="trace">{{ row.traceId || '—' }}</span></template>
            </el-table-column>
          </el-table>

          <div class="pager">
            <el-pagination
              v-model:current-page="filters.page"
              v-model:page-size="filters.pageSize"
              :total="total"
              layout="total, prev, pager, next, sizes"
              :page-sizes="[10, 20, 50]"
              @change="loadAudit"
            />
          </div>
        </el-tab-pane>

        <el-tab-pane label="登录日志" name="login">
          <el-table v-loading="loading" :data="loginRows" row-key="id">
            <el-table-column label="时间" width="170">
              <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
            </el-table-column>
            <el-table-column label="主体" width="140" prop="subjectType" />
            <el-table-column label="IP" width="150" prop="ip" />
            <el-table-column label="User-Agent" min-width="240" prop="ua" />
            <el-table-column label="结果" width="100">
              <template #default="{ row }">
                <el-tag size="small" :type="row.result === 'success' ? 'success' : 'danger'">{{ row.result }}</el-tag>
              </template>
            </el-table-column>
          </el-table>
          <div class="pager">
            <el-pagination
              v-model:current-page="loginPage.page"
              v-model:page-size="loginPage.pageSize"
              :total="loginTotal"
              layout="total, prev, pager, next"
              @change="loadLogin"
            />
          </div>
        </el-tab-pane>
      </el-tabs>
    </section>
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

.toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 0 14px;
  flex-wrap: wrap;
}

.trace {
  font-size: 11px;
  color: #8b97a7;
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 12px;
}
</style>
