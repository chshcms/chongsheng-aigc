<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { platformUsersApi, type PlatformUser } from '@cs/api-sdk'

const loading = ref(false)
const rows = ref<PlatformUser[]>([])
const total = ref(0)
const filters = reactive({ keyword: '', status: '', page: 1, pageSize: 10 })

const createVisible = ref(false)
const editVisible = ref(false)
const resetVisible = ref(false)
const submitting = ref(false)
const current = ref<PlatformUser | null>(null)

const createForm = reactive({ username: '', nickname: '', password: '' })
const editForm = reactive({ nickname: '', status: 'active' })
const resetPassword = ref('')

async function load() {
  loading.value = true
  try {
    const res = await platformUsersApi.list(filters)
    rows.value = res.list
    total.value = res.total
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function search() {
  filters.page = 1
  void load()
}

function openCreate() {
  Object.assign(createForm, { username: '', nickname: '', password: '' })
  createVisible.value = true
}

async function submitCreate() {
  if (!createForm.username.trim()) {
    ElMessage.warning('请填写登录账号')
    return
  }
  if (createForm.password.length < 6) {
    ElMessage.warning('初始密码至少 6 位')
    return
  }
  submitting.value = true
  try {
    await platformUsersApi.create({
      username: createForm.username.trim(),
      nickname: createForm.nickname.trim(),
      password: createForm.password,
    })
    ElMessage.success('管理员已创建')
    createVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '创建失败')
  } finally {
    submitting.value = false
  }
}

function openEdit(row: PlatformUser) {
  current.value = row
  editForm.nickname = row.nickname
  editForm.status = row.status
  editVisible.value = true
}

async function submitEdit() {
  if (!current.value) return
  submitting.value = true
  try {
    await platformUsersApi.update(current.value.id, {
      nickname: editForm.nickname.trim(),
      status: editForm.status,
    })
    ElMessage.success('已保存')
    editVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    submitting.value = false
  }
}

function openReset(row: PlatformUser) {
  current.value = row
  resetPassword.value = ''
  resetVisible.value = true
}

async function submitReset() {
  if (!current.value) return
  if (resetPassword.value.length < 6) {
    ElMessage.warning('新密码至少 6 位')
    return
  }
  submitting.value = true
  try {
    await platformUsersApi.resetPassword(current.value.id, resetPassword.value)
    ElMessage.success('密码已重置，该账号现有登录已失效')
    resetVisible.value = false
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '重置失败')
  } finally {
    submitting.value = false
  }
}

async function remove(row: PlatformUser) {
  try {
    await ElMessageBox.confirm(
      `确定删除管理员「${row.username}」吗？删除后其登录会话立即失效，且不可恢复。`,
      '删除管理员',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  try {
    await platformUsersApi.remove(row.id)
    ElMessage.success('管理员已删除')
    if (rows.value.length === 1 && filters.page > 1) filters.page -= 1
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '删除失败')
  }
}

function formatTime(value: string | null) {
  if (!value) return '—'
  return new Date(value).toLocaleString('zh-CN')
}

onMounted(load)
</script>

<template>
  <div class="admin-page">
    <section class="page-head">
      <div>
        <h2>管理员管理</h2>
        <p>总后台管理员账号在此统一维护；禁用或删除后其登录会话会立即失效。</p>
      </div>
      <div class="toolbar">
        <el-input
          v-model="filters.keyword"
          placeholder="搜索账号 / 昵称"
          clearable
          style="width: 200px"
          @keyup.enter="search"
          @clear="search"
        />
        <el-select v-model="filters.status" placeholder="全部状态" clearable style="width: 130px" @change="search">
          <el-option label="启用" value="active" />
          <el-option label="禁用" value="disabled" />
        </el-select>
        <el-button :loading="loading" @click="load">刷新</el-button>
        <el-button v-perm="'platform:user:create'" type="primary" @click="openCreate">新增管理员</el-button>
      </div>
    </section>

    <section class="table-card">
      <el-table v-loading="loading" :data="rows" row-key="id">
        <el-table-column label="登录账号" min-width="180">
          <template #default="{ row }">
            <div class="account-cell">
              <strong>{{ row.username }}</strong>
              <el-tag v-if="row.self" size="small" type="success" effect="light">当前登录</el-tag>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="昵称" min-width="140">
          <template #default="{ row }">{{ row.nickname || '—' }}</template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.status === 'active' ? 'success' : 'info'" effect="light">
              {{ row.status === 'active' ? '启用' : '禁用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="最近登录" min-width="170">
          <template #default="{ row }">{{ formatTime(row.lastLoginAt) }}</template>
        </el-table-column>
        <el-table-column label="创建时间" min-width="170">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="220" fixed="right">
          <template #default="{ row }">
            <el-button v-perm="'platform:user:update'" link type="primary" @click="openEdit(row)">编辑</el-button>
            <el-button v-perm="'platform:user:reset'" link type="primary" @click="openReset(row)">重置密码</el-button>
            <el-button v-perm="'platform:user:delete'" link type="danger" :disabled="row.self" @click="remove(row)">
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pager">
        <el-pagination
          v-model:current-page="filters.page"
          v-model:page-size="filters.pageSize"
          :total="total"
          :page-sizes="[10, 20, 50]"
          layout="total, sizes, prev, pager, next"
          @current-change="load"
          @size-change="search"
        />
      </div>
    </section>

    <el-dialog v-model="createVisible" title="新增管理员" width="460px" :close-on-click-modal="false">
      <el-form label-position="top">
        <el-form-item label="登录账号" required>
          <el-input v-model="createForm.username" maxlength="64" placeholder="用于登录总后台" />
        </el-form-item>
        <el-form-item label="昵称">
          <el-input v-model="createForm.nickname" maxlength="64" placeholder="留空则与登录账号一致" />
        </el-form-item>
        <el-form-item label="初始密码" required>
          <el-input v-model="createForm.password" type="password" show-password maxlength="64" placeholder="6-64 位" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitCreate">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="editVisible" title="编辑管理员" width="460px" :close-on-click-modal="false">
      <el-form label-position="top">
        <el-form-item label="登录账号">
          <el-input :model-value="current?.username" disabled />
        </el-form-item>
        <el-form-item label="昵称">
          <el-input v-model="editForm.nickname" maxlength="64" placeholder="管理员昵称" />
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="editForm.status" :disabled="current?.self" style="width: 100%">
            <el-option label="启用" value="active" />
            <el-option label="禁用" value="disabled" />
          </el-select>
          <div v-if="current?.self" class="form-hint">当前登录账号不能禁用自己。</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitEdit">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="resetVisible" title="重置密码" width="460px" :close-on-click-modal="false">
      <el-form label-position="top">
        <el-form-item label="管理员">
          <el-input :model-value="current?.username" disabled />
        </el-form-item>
        <el-form-item label="新密码" required>
          <el-input v-model="resetPassword" type="password" show-password maxlength="64" placeholder="6-64 位" />
          <div class="form-hint">重置后该账号现有登录会立即失效，需用新密码重新登录。</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="resetVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitReset">确认重置</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.admin-page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
}

.page-head h2 {
  margin: 0 0 6px;
  font-size: 20px;
}

.page-head p {
  margin: 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.toolbar {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.table-card {
  padding: 16px;
  background: var(--el-bg-color);
  border: 1px solid var(--el-border-color-light);
  border-radius: 10px;
}

.account-cell {
  display: flex;
  align-items: center;
  gap: 8px;
}

.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}

.form-hint {
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}
</style>
