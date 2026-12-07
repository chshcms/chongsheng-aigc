<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { iamApi, type Member, type Role } from '@cs/api-sdk'
import { useUserStore } from '@/stores/user'
import RowActions from '@/components/RowActions.vue'

const userStore = useUserStore()
const selfId = computed(() => userStore.user?.id || '')

// 操作列宽度：桌面端展示多个按钮，窄屏折叠为「更多」后收窄
const narrowMedia = window.matchMedia('(max-width: 900px)')
const isNarrow = ref(narrowMedia.matches)
const actionColumnWidth = computed(() => (isNarrow.value ? 70 : 240))
function syncActionColumn() {
  isNarrow.value = narrowMedia.matches
}

const loading = ref(false)
const rows = ref<Member[]>([])
const total = ref(0)
const roles = ref<Role[]>([])
const filters = reactive({ keyword: '', status: '', page: 1, pageSize: 10 })

const createVisible = ref(false)
const editVisible = ref(false)
const submitting = ref(false)
const current = ref<Member | null>(null)

const createForm = reactive({
  nickname: '',
  phone: '',
  email: '',
  password: '',
  roleId: '',
})

const editForm = reactive({ nickname: '', status: 'active', roleId: '' })

async function load() {
  loading.value = true
  try {
    const res = await iamApi.members.list(filters)
    rows.value = res.list
    total.value = res.total
  } finally {
    loading.value = false
  }
}

async function loadOptions() {
  roles.value = await iamApi.roles.list()
}

function openCreate() {
  Object.assign(createForm, { nickname: '', phone: '', email: '', password: '', roleId: '' })
  createVisible.value = true
}

async function submitCreate() {
  if (!createForm.nickname.trim()) {
    ElMessage.warning('请填写成员名称')
    return
  }
  if (!createForm.phone.trim() && !createForm.email.trim()) {
    ElMessage.warning('手机号与邮箱至少填写一项')
    return
  }
  if (createForm.password.length < 6) {
    ElMessage.warning('初始密码至少 6 位')
    return
  }
  submitting.value = true
  try {
    await iamApi.members.create({
      nickname: createForm.nickname,
      phone: createForm.phone,
      email: createForm.email,
      password: createForm.password,
      roleIds: createForm.roleId ? [createForm.roleId] : [],
    })
    ElMessage.success('成员已创建')
    createVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '创建失败')
  } finally {
    submitting.value = false
  }
}

function openEdit(row: Member) {
  current.value = row
  Object.assign(editForm, {
    nickname: row.nickname,
    status: row.status,
    roleId: row.roles[0]?.id || '',
  })
  editVisible.value = true
}

async function submitEdit() {
  if (!current.value) return
  submitting.value = true
  try {
    await iamApi.members.update(current.value.id, { nickname: editForm.nickname, status: editForm.status })
    const currentRoleId = current.value.roles[0]?.id || ''
    if (editForm.roleId !== currentRoleId) {
      await iamApi.members.setRoles(current.value.id, editForm.roleId ? [editForm.roleId] : [])
    }
    ElMessage.success('已保存')
    editVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    submitting.value = false
  }
}

async function resetPassword(row: Member) {
  try {
    const { value } = await ElMessageBox.prompt(`为「${row.nickname}」设置新密码`, '重置密码', {
      inputPlaceholder: '至少 6 位',
      inputValidator: (v) => (v && v.length >= 6 ? true : '密码至少 6 位'),
      confirmButtonText: '重置',
      cancelButtonText: '取消',
    })
    await iamApi.members.resetPassword(row.id, value)
    ElMessage.success('密码已重置，该成员已下线')
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

async function kick(row: Member) {
  try {
    await ElMessageBox.confirm(`踢下线后「${row.nickname}」需要重新登录，确定继续？`, '踢下线', {
      type: 'warning',
      confirmButtonText: '确定',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  await iamApi.members.kick(row.id)
  ElMessage.success('已踢下线')
}

async function remove(row: Member) {
  try {
    await ElMessageBox.confirm(`确定移除成员「${row.nickname}」？`, '移除成员', {
      type: 'warning',
      confirmButtonText: '移除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  await iamApi.members.remove(row.id)
  ElMessage.success('已移除')
  await load()
}

function formatTime(value: string) {
  return new Date(value).toLocaleString('zh-CN', { hour12: false })
}

onMounted(async () => {
  narrowMedia.addEventListener('change', syncActionColumn)
  await Promise.all([load(), loadOptions()])
})

onUnmounted(() => {
  narrowMedia.removeEventListener('change', syncActionColumn)
})
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>团队成员</h2>
        <p>添加租户成员并分配角色，权限变更即时生效。</p>
      </div>
      <el-button v-perm="'admin:member:create'" type="primary" @click="openCreate">
        <el-icon><Plus /></el-icon>
        添加成员
      </el-button>
    </section>

    <section class="cs-card toolbar">
      <el-input
        v-model="filters.keyword"
        placeholder="搜索名称/手机号/邮箱"
        clearable
        style="width: 230px"
        @keyup.enter="load"
        @clear="load"
      />
      <el-select v-model="filters.status" placeholder="全部状态" clearable style="width: 130px" @change="load">
        <el-option label="正常" value="active" />
        <el-option label="已停用" value="disabled" />
      </el-select>
      <el-button @click="load">查询</el-button>
      <span class="toolbar__count">共 {{ total }} 人</span>
    </section>

    <section class="cs-card table-card">
      <el-table v-loading="loading" :data="rows" row-key="id">
        <el-table-column label="成员" min-width="190">
          <template #default="{ row }">
            <div class="member-cell">
              <span class="member-cell__avatar">{{ row.nickname.slice(0, 1) }}</span>
              <div>
                <strong>{{ row.nickname }}</strong>
                <small>{{ row.phone || row.email }}</small>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="角色" min-width="180">
          <template #default="{ row }">
            <el-tag v-for="role in row.roles" :key="role.id" size="small" effect="plain" class="role-tag">
              {{ role.name }}
            </el-tag>
            <span v-if="!row.roles.length" class="muted">未分配</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 'active' ? 'success' : 'info'">
              {{ row.status === 'active' ? '正常' : '已停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="加入时间" width="170">
          <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" :width="actionColumnWidth" fixed="right">
          <template #default="{ row }">
            <RowActions
              :actions="[
                { label: '编辑', perm: 'admin:member:update', onClick: () => openEdit(row) },
                { label: '重置密码', onClick: () => resetPassword(row) },
                { label: '踢下线', disabled: row.id === selfId, onClick: () => kick(row) },
                {
                  label: '移除成员',
                  divided: true,
                  disabled: row.id === selfId,
                  onClick: () => remove(row),
                },
              ]"
            />
          </template>
        </el-table-column>
      </el-table>

      <div class="pager">
        <el-pagination
          v-model:current-page="filters.page"
          v-model:page-size="filters.pageSize"
          :total="total"
          layout="total, prev, pager, next, sizes"
          :page-sizes="[10, 20, 50]"
          @change="load"
        />
      </div>
    </section>

    <el-dialog v-model="createVisible" title="添加成员" width="560px" destroy-on-close>
      <el-form label-position="top">
        <div class="form-grid">
          <el-form-item label="成员名称" required>
            <el-input v-model="createForm.nickname" maxlength="32" placeholder="请输入成员名称" />
          </el-form-item>
          <el-form-item label="初始密码" required>
            <el-input v-model="createForm.password" show-password maxlength="64" placeholder="至少 6 位" />
          </el-form-item>
          <el-form-item label="手机号">
            <el-input v-model="createForm.phone" maxlength="32" placeholder="手机号与邮箱至少填一项" />
          </el-form-item>
          <el-form-item label="邮箱">
            <el-input v-model="createForm.email" maxlength="128" placeholder="手机号与邮箱至少填一项" />
          </el-form-item>
          <el-form-item label="角色">
            <el-select v-model="createForm.roleId" clearable placeholder="请选择角色">
              <el-option v-for="r in roles" :key="r.id" :label="r.name" :value="r.id" />
            </el-select>
          </el-form-item>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitCreate">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="editVisible" title="编辑成员" width="480px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="成员名称">
          <el-input v-model="editForm.nickname" maxlength="32" />
        </el-form-item>
        <el-form-item label="状态">
          <el-radio-group v-model="editForm.status">
            <el-radio value="active">正常</el-radio>
            <el-radio value="disabled">停用</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="角色">
          <el-select v-model="editForm.roleId" clearable placeholder="请选择角色">
            <el-option v-for="r in roles" :key="r.id" :label="r.name" :value="r.id" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitEdit">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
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
  padding: 14px 18px;
  margin-bottom: 14px;
  flex-wrap: wrap;
}

.toolbar__count {
  margin-left: auto;
  font-size: 12px;
  color: var(--cs-muted);
}

.table-card {
  padding: 8px 14px 14px;
}

.member-cell {
  display: flex;
  align-items: center;
  gap: 10px;
}

.member-cell__avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: 50%;
  background: linear-gradient(135deg, #12a37a, #5bd0a8);
  color: #fff;
  font-size: 12px;
  font-weight: 600;
}

.member-cell strong {
  display: block;
  font-size: 13px;
}

.member-cell small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.role-tag {
  margin-right: 6px;
  margin-bottom: 4px;
}

.muted {
  color: #9aa6b5;
  font-size: 12px;
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 12px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

@media (max-width: 720px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
