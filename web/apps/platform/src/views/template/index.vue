<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox, type UploadRequestOptions } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import { decorationApi, type TemplateView } from '@cs/api-sdk'
import TableActions from '@/components/TableActions.vue'
import { useIsMobile } from '@/composables/useResponsive'

const router = useRouter()
// 小屏操作列聚合为「操作」下拉，列宽同步收窄。
const isMobile = useIsMobile()

const loading = ref(false)
const saving = ref(false)
const list = ref<TemplateView[]>([])
const filters = reactive({ keyword: '', status: '' })

const dialogVisible = ref(false)
const form = reactive({
  id: '',
  name: '',
  category: '',
  terminal: 'pc',
  description: '',
  cover: '',
  status: 'published',
})

const coverUploading = ref(false)

const total = computed(() => list.value.length)

function statusLabel(status: string) {
  return status === 'published' ? '已上架' : '已下架'
}

function terminalLabel(terminal: string) {
  return terminal === 'wap' ? 'WAP 端' : 'PC 端'
}

async function load() {
  loading.value = true
  try {
    list.value = await decorationApi.templates({
      keyword: filters.keyword.trim() || undefined,
      status: filters.status || undefined,
    })
  } finally {
    loading.value = false
  }
}

function openCreate() {
  form.id = ''
  form.name = ''
  form.category = ''
  form.terminal = 'pc'
  form.description = ''
  form.cover = ''
  form.status = 'published'
  dialogVisible.value = true
}

function openEdit(row: TemplateView) {
  form.id = row.id
  form.name = row.name
  form.category = row.category
  form.terminal = row.terminal || 'pc'
  form.description = row.description
  form.cover = row.cover || ''
  form.status = row.status
  dialogVisible.value = true
}

// 封面上传到平台存储，成功后把地址写回表单。
async function uploadCover(options: UploadRequestOptions) {
  coverUploading.value = true
  try {
    const res = await decorationApi.uploadTemplateAsset(options.file, 'image')
    form.cover = res.url
    ElMessage.success('封面已上传')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '封面上传失败')
  } finally {
    coverUploading.value = false
  }
}

function clearCover() {
  form.cover = ''
}

async function submit() {
  if (!form.name.trim()) {
    ElMessage.warning('请填写模版名称')
    return
  }
  saving.value = true
  try {
    const payload = {
      name: form.name.trim(),
      category: form.category.trim(),
      terminal: form.terminal,
      description: form.description.trim(),
      cover: form.cover.trim(),
      status: form.status,
    }
    if (form.id) {
      await decorationApi.saveTemplate(form.id, payload)
      ElMessage.success('模版已更新')
      dialogVisible.value = false
    } else {
      const created = await decorationApi.createTemplate(payload)
      ElMessage.success('模版已创建，正在进入装修')
      dialogVisible.value = false
      openDecor(created)
    }
    await load()
  } finally {
    saving.value = false
  }
}

function openDecor(row: TemplateView) {
  router.push({ name: 'TemplateEditor', params: { id: row.id } })
}

async function toggleStatus(row: TemplateView) {
  const next = row.status === 'published' ? 'offline' : 'published'
  const message =
    next === 'published'
      ? `确认上架模版「${row.name}」？上架后站点可选用该模版。`
      : `确认下架模版「${row.name}」？下架后站点不可再选用该模版。`
  const ok = await ElMessageBox.confirm(message, '模版状态', { type: 'warning' })
    .then(() => true)
    .catch(() => false)
  if (!ok) return
  await decorationApi.setTemplateStatus(row.id, next)
  ElMessage.success(next === 'published' ? '已上架' : '已下架')
  await load()
}

async function remove(row: TemplateView) {
  const ok = await ElMessageBox.confirm(`确认删除模版「${row.name}」？删除后不可恢复。`, '删除模版', {
    type: 'warning',
  }).then(() => true).catch(() => false)
  if (!ok) return
  await decorationApi.removeTemplate(row.id)
  ElMessage.success('已删除')
  await load()
}

onMounted(load)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>模版管理</h2>
        <p>维护平台级装修模版，站点可复用统一上架的物料组合。</p>
      </div>
      <el-button v-perm="'platform:template:manage'" type="primary" :icon="Plus" @click="openCreate">
        新建模版
      </el-button>
    </section>

    <section class="cs-card toolbar">
      <el-input
        v-model="filters.keyword"
        class="toolbar__input"
        placeholder="搜索模版名称或分类"
        clearable
        @keyup.enter="load"
        @clear="load"
      />
      <el-select v-model="filters.status" class="toolbar__select" placeholder="全部状态" clearable @change="load">
        <el-option label="已上架" value="published" />
        <el-option label="已下架" value="offline" />
      </el-select>
      <el-button @click="load">查询</el-button>
      <span class="toolbar__count">共 {{ total }} 个模版</span>
    </section>

    <section class="cs-card table-card">
      <el-table v-loading="loading" :data="list" row-key="id">
        <el-table-column label="模版" min-width="240">
          <template #default="{ row }">
            <div class="template-cell">
              <el-image
                v-if="row.cover"
                :src="row.cover"
                :preview-src-list="[row.cover]"
                :initial-index="0"
                preview-teleported
                hide-on-click-modal
                fit="cover"
                class="template-cell__cover"
              >
                <template #error>
                  <div class="template-cell__placeholder">无封面</div>
                </template>
              </el-image>
              <div v-else class="template-cell__placeholder">无封面</div>
              <div class="template-cell__meta">
                <strong>{{ row.name }}</strong>
                <span>{{ row.description || '—' }}</span>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="分类" prop="category" min-width="110" />
        <el-table-column label="端类型" width="110">
          <template #default="{ row }">
            <el-tag :type="row.terminal === 'wap' ? 'warning' : 'primary'" size="small" effect="plain">
              {{ terminalLabel(row.terminal) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="物料" width="90">
          <template #default="{ row }">{{ row.blocks.length }} 个</template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.status === 'published' ? 'success' : 'info'" size="small" effect="light">
              {{ statusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="更新时间" min-width="170">
          <template #default="{ row }">{{ new Date(row.updatedAt).toLocaleString('zh-CN') }}</template>
        </el-table-column>
        <el-table-column label="操作" :width="isMobile ? 88 : 220" fixed="right">
          <template #default="{ row }">
            <TableActions
              :actions="[
                { key: 'decor', label: '装修', perm: 'platform:template:manage', onClick: () => openDecor(row) },
                { key: 'edit', label: '编辑', perm: 'platform:template:manage', onClick: () => openEdit(row) },
                {
                  key: 'status',
                  label: row.status === 'published' ? '下架' : '上架',
                  type: row.status === 'published' ? 'warning' : 'success',
                  perm: 'platform:template:manage',
                  onClick: () => toggleStatus(row),
                },
                {
                  key: 'remove',
                  label: '删除',
                  type: 'danger',
                  perm: 'platform:template:manage',
                  onClick: () => remove(row),
                },
              ]"
            />
          </template>
        </el-table-column>
        <template #empty>
          <el-empty description="暂无模版，点击右上角新建" />
        </template>
      </el-table>
    </section>

    <el-dialog v-model="dialogVisible" :title="form.id ? '编辑模版' : '新建模版'" width="560px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="模版名称" required>
          <el-input v-model="form.name" maxlength="64" placeholder="例如：电商首页经典版" />
        </el-form-item>
        <el-row :gutter="12">
          <el-col :xs="24" :sm="8">
            <el-form-item label="分类">
              <el-input v-model="form.category" maxlength="32" placeholder="例如：电商、内容、工具" />
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-form-item label="端类型">
              <el-select v-model="form.terminal">
                <el-option label="PC 端" value="pc" />
                <el-option label="WAP 端" value="wap" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-form-item label="状态">
              <el-select v-model="form.status">
                <el-option label="已上架" value="published" />
                <el-option label="已下架" value="offline" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="封面图">
          <div class="cover-field">
            <el-upload
              class="cover-uploader"
              :show-file-list="false"
              accept="image/jpeg,image/png,image/webp,image/gif"
              :http-request="uploadCover"
              :disabled="coverUploading"
            >
              <div v-loading="coverUploading" class="cover-box">
                <el-image v-if="form.cover" :src="form.cover" fit="cover" class="cover-box__img" />
                <div v-else class="cover-box__empty">
                  <el-icon><Plus /></el-icon>
                  <span>上传封面</span>
                </div>
                <span v-if="form.cover" class="cover-box__mask">点击更换</span>
              </div>
            </el-upload>
            <div class="cover-field__meta">
              <span>建议 750×420，支持 JPG / PNG / WebP，5MB 以内</span>
              <el-button v-if="form.cover" link type="danger" @click="clearCover">移除封面</el-button>
            </div>
          </div>
        </el-form-item>
        <el-form-item label="模版说明">
          <el-input v-model="form.description" type="textarea" :rows="2" maxlength="200" show-word-limit />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submit">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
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
}

.toolbar__input {
  width: 240px;
}

.toolbar__select {
  width: 140px;
}

.toolbar__count {
  margin-left: auto;
  font-size: 12px;
  color: var(--cs-muted);
}

.table-card {
  padding: 8px 18px 18px;
}

.template-cell {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}

.template-cell__cover {
  width: 72px;
  height: 44px;
  border-radius: 6px;
  flex-shrink: 0;
  overflow: hidden;
  cursor: zoom-in;
  box-shadow: 0 2px 8px rgba(15, 23, 42, 0.16);
  transition: box-shadow 0.2s, transform 0.2s;
}

.template-cell__cover:hover {
  box-shadow: 0 6px 16px rgba(15, 23, 42, 0.24);
  transform: translateY(-1px);
}

.template-cell__placeholder {
  width: 72px;
  height: 44px;
  border-radius: 6px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 11px;
  color: var(--cs-muted);
  background: var(--cs-panel-2, #f5f7fa);
  border: 1px dashed var(--cs-border);
}

.template-cell__meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.template-cell__meta span {
  font-size: 12px;
  color: var(--cs-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cover-field {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.cover-box {
  position: relative;
  width: 180px;
  height: 101px;
  border-radius: 8px;
  border: 1px dashed var(--cs-border);
  overflow: hidden;
  background: var(--cs-panel-2, #f5f7fa);
  cursor: pointer;
}

.cover-box__img {
  width: 100%;
  height: 100%;
}

.cover-box__empty {
  width: 100%;
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  font-size: 12px;
  color: var(--cs-muted);
}

.cover-box__mask {
  position: absolute;
  inset: auto 0 0;
  padding: 4px 0;
  text-align: center;
  font-size: 12px;
  color: #fff;
  background: rgba(0, 0, 0, 0.45);
  opacity: 0;
  transition: opacity 0.2s;
}

.cover-box:hover .cover-box__mask {
  opacity: 1;
}

.cover-field__meta {
  display: flex;
  align-items: center;
  gap: 12px;
  font-size: 12px;
  color: var(--cs-muted);
}

@media (max-width: 768px) {
  .page-head {
    flex-direction: column;
  }

  .toolbar {
    flex-wrap: wrap;
    padding: 12px;
  }

  .toolbar__input {
    width: 100%;
  }

  .toolbar__select {
    flex: 1;
    width: auto;
    min-width: 120px;
  }

  .toolbar__count {
    width: 100%;
    margin-left: 0;
  }

  .table-card {
    padding: 8px 12px 12px;
  }
}
</style>
