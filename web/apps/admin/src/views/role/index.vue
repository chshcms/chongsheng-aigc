<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  iamApi,
  type Permission,
  type PermissionMenuNode,
  type PermissionTree,
  type Role,
} from '@cs/api-sdk'
import RowActions from '@/components/RowActions.vue'
import { useIsNarrow } from '@/composables/useIsNarrow'

const { isNarrow } = useIsNarrow()

const loading = ref(false)
const submitting = ref(false)
const roles = ref<Role[]>([])
const permTree = ref<PermissionTree | null>(null)

const createVisible = ref(false)
const permVisible = ref(false)
const current = ref<Role | null>(null)
const selected = ref<string[]>([])
const filterKeyword = ref('')

const form = reactive({ code: '', name: '', dataScope: 'SELF' })

const scopeLabel: Record<string, string> = {
  ALL: '全部数据',
  SELF: '仅本人',
}

function matchPerm(perm: Permission, kw: string) {
  return !kw || perm.name.toLowerCase().includes(kw) || perm.code.toLowerCase().includes(kw)
}

const permGroups = computed(() => {
  const kw = filterKeyword.value.trim().toLowerCase()
  const groups: { name: string; nodes: PermissionMenuNode[] }[] = []
  for (const node of permTree.value?.menus ?? []) {
    const buttons = (node.buttons ?? []).filter((perm) => matchPerm(perm, kw))
    const name = node.group || '其他'
    const menuHit =
      !kw ||
      node.title.toLowerCase().includes(kw) ||
      node.code.toLowerCase().includes(kw) ||
      node.path.toLowerCase().includes(kw) ||
      name.toLowerCase().includes(kw)
    if (!menuHit && buttons.length === 0) continue
    let group = groups.find((item) => item.name === name)
    if (!group) {
      group = { name, nodes: [] }
      groups.push(group)
    }
    group.nodes.push({ ...node, buttons })
  }
  return groups
})

const otherPerms = computed(() => {
  const kw = filterKeyword.value.trim().toLowerCase()
  return (permTree.value?.others ?? []).filter((perm) => matchPerm(perm, kw))
})

async function load() {
  loading.value = true
  try {
    roles.value = await iamApi.roles.list()
  } finally {
    loading.value = false
  }
}

function openCreate() {
  Object.assign(form, { code: '', name: '', dataScope: 'SELF' })
  createVisible.value = true
}

async function submitCreate() {
  if (!form.code || !form.name) {
    ElMessage.warning('请填写角色编码与名称')
    return
  }
  submitting.value = true
  try {
    await iamApi.roles.create({ ...form, permissions: [] })
    ElMessage.success('角色已创建')
    createVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '创建失败')
  } finally {
    submitting.value = false
  }
}

async function openPermissions(role: Role) {
  current.value = role
  selected.value = [...role.permissions]
  filterKeyword.value = ''
  permVisible.value = true
  if (!permTree.value) {
    try {
      permTree.value = await iamApi.permissions.tree()
    } catch (err) {
      ElMessage.error(err instanceof Error ? err.message : '权限加载失败')
    }
  }
}

async function submitPermissions() {
  if (!current.value) return
  submitting.value = true
  try {
    await iamApi.roles.setPermissions(current.value.id, selected.value)
    ElMessage.success('权限已保存，相关成员 30 秒内生效')
    permVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    submitting.value = false
  }
}

async function remove(role: Role) {
  try {
    await ElMessageBox.confirm(`确定删除角色「${role.name}」？`, '删除角色', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await iamApi.roles.remove(role.id)
    ElMessage.success('已删除')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '删除失败')
  }
}

function nodeCodes(node: PermissionMenuNode) {
  return [node.code, ...(node.buttons ?? []).map((perm) => perm.code)]
}

function isNodeChecked(node: PermissionMenuNode) {
  const codes = nodeCodes(node)
  return codes.length > 0 && codes.every((code) => selected.value.includes(code))
}

function onNodeToggle(node: PermissionMenuNode, checked: unknown) {
  const codes = nodeCodes(node)
  if (checked) {
    selected.value = Array.from(new Set([...selected.value, ...codes]))
  } else {
    selected.value = selected.value.filter((code) => !codes.includes(code))
  }
}

onMounted(load)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>角色权限</h2>
        <p>内置角色不可删除；权限变更后立即失效缓存，成员下一次请求即生效。</p>
      </div>
      <el-button v-perm="'admin:role:create'" type="primary" @click="openCreate">
        <el-icon><Plus /></el-icon>
        新增角色
      </el-button>
    </section>

    <section class="cs-card table-card">
      <el-table v-loading="loading" :data="roles" row-key="id">
        <el-table-column label="角色" min-width="200">
          <template #default="{ row }">
            <div class="role-cell">
              <strong>{{ row.name }}</strong>
              <small>{{ row.code }}</small>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="110">
          <template #default="{ row }">
            <el-tag size="small" :type="row.builtin ? 'warning' : 'info'" effect="plain">
              {{ row.builtin ? '内置' : '自定义' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="数据权限" width="150">
          <template #default="{ row }">{{ scopeLabel[row.dataScope] || row.dataScope }}</template>
        </el-table-column>
        <el-table-column label="成员数" width="100">
          <template #default="{ row }">{{ row.memberCount }} 人</template>
        </el-table-column>
        <el-table-column label="权限项" width="110">
          <template #default="{ row }">
            <span v-if="row.code === 'admin'" class="muted">全部权限</span>
            <span v-else>{{ row.permissions.length }} 项</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" :width="isNarrow ? 70 : 120" fixed="right">
          <template #default="{ row }">
            <RowActions
              :actions="[
                { label: '权限', perm: 'admin:role:assign', onClick: () => openPermissions(row) },
                {
                  label: '删除',
                  perm: 'admin:role:delete',
                  danger: true,
                  hidden: row.builtin,
                  onClick: () => remove(row),
                },
              ]"
            />
          </template>
        </el-table-column>
      </el-table>
    </section>

    <el-dialog v-model="createVisible" title="新增角色" width="480px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="角色编码" required>
          <el-input v-model="form.code" placeholder="如 content_operator" maxlength="32" />
        </el-form-item>
        <el-form-item label="角色名称" required>
          <el-input v-model="form.name" maxlength="32" placeholder="请输入角色名称" />
        </el-form-item>
        <el-form-item label="数据权限范围">
          <el-select v-model="form.dataScope">
            <el-option label="仅本人" value="SELF" />
            <el-option label="全部数据" value="ALL" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitCreate">创建</el-button>
      </template>
    </el-dialog>

    <el-drawer v-model="permVisible" :title="`配置权限 · ${current?.name ?? ''}`" size="600px">
      <el-alert
        v-if="current?.code === 'admin'"
        type="info"
        :closable="false"
        show-icon
        title="管理员角色默认拥有全部权限，无需单独勾选"
        class="admin-tip"
      />
      <el-input v-model="filterKeyword" placeholder="搜索菜单、功能或权限编码" clearable class="perm-search" />
      <div v-loading="!permTree" class="perm-groups">
        <template v-for="group in permGroups" :key="group.name">
          <h4 class="perm-section-title">{{ group.name }}</h4>
          <section v-for="node in group.nodes" :key="node.key" class="perm-group">
            <header>
              <el-checkbox :model-value="isNodeChecked(node)" @change="onNodeToggle(node, $event)">
                <span class="perm-title">{{ node.title }}</span>
              </el-checkbox>
              <span class="perm-path">{{ node.path || node.code }}</span>
            </header>
            <el-checkbox-group v-if="node.buttons.length" v-model="selected" class="perm-items">
              <el-checkbox v-for="perm in node.buttons" :key="perm.code" :value="perm.code">
                {{ perm.name }}
                <span class="perm-code">{{ perm.code }}</span>
              </el-checkbox>
            </el-checkbox-group>
          </section>
        </template>

        <section v-if="otherPerms.length" class="perm-group">
          <h4 class="perm-section-title">其他操作权限</h4>
          <el-checkbox-group v-model="selected" class="perm-items">
            <el-checkbox v-for="perm in otherPerms" :key="perm.code" :value="perm.code">
              {{ perm.name }}
              <span class="perm-code">{{ perm.code }}</span>
            </el-checkbox>
          </el-checkbox-group>
        </section>
      </div>
      <template #footer>
        <el-button @click="permVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitPermissions">保存</el-button>
      </template>
    </el-drawer>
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

.table-card {
  padding: 8px 14px 14px;
}

.role-cell strong {
  display: block;
  font-size: 13px;
}

.role-cell small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.muted {
  color: #9aa6b5;
  font-size: 12px;
}

.admin-tip {
  margin-bottom: 12px;
}

.perm-search {
  margin-bottom: 12px;
}

.perm-groups {
  display: grid;
  gap: 14px;
  align-content: start;
}

.perm-section-title {
  margin: 4px 0 -4px;
  font-size: 12px;
  font-weight: 600;
  color: var(--cs-muted);
}

.perm-group {
  border: 1px solid var(--cs-line);
  border-radius: 10px;
  padding: 10px 14px 14px;
}

.perm-group + .perm-group {
  margin-top: -6px;
}

.perm-group header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-bottom: 8px;
  margin-bottom: 8px;
  border-bottom: 1px dashed var(--cs-line);
}

.perm-title {
  font-size: 13px;
  font-weight: 600;
}

.perm-path {
  font-size: 11px;
  color: #a1adbb;
  word-break: break-all;
}

.perm-items {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px 12px;
}

@media (max-width: 600px) {
  .perm-items {
    grid-template-columns: minmax(0, 1fr);
  }
}

.perm-code {
  margin-left: 6px;
  font-size: 10.5px;
  color: #a1adbb;
}

@media (max-width: 720px) {
  .perm-items {
    grid-template-columns: 1fr;
  }
}
</style>
