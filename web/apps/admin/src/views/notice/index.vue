<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { noticeApi, type NoticePayload, type NoticeView } from '@cs/api-sdk'
import RowActions from '@/components/RowActions.vue'
import { useIsNarrow } from '@/composables/useIsNarrow'

const { isNarrow } = useIsNarrow()

const loading = ref(false)
const rows = ref<NoticeView[]>([])
const total = ref(0)
const filters = reactive({ page: 1, pageSize: 10, status: '', keyword: '' })

const dialogVisible = ref(false)
const submitting = ref(false)
const editing = ref<NoticeView | null>(null)
const form = reactive<NoticePayload>({
  title: '',
  content: '',
  kind: 'notice',
  level: 'info',
  status: 'draft',
  pinned: false,
  popup: false,
  sort: 0,
})

const kindOptions = [
  { label: '公告', value: 'notice' },
  { label: '活动', value: 'activity' },
  { label: '系统', value: 'system' },
]

const statusOptions = [
  { label: '草稿', value: 'draft', tag: 'info' },
  { label: '已发布', value: 'published', tag: 'success' },
]

function kindLabel(kind: string) {
  return kindOptions.find((item) => item.value === kind)?.label || kind
}

function statusMeta(status: string) {
  return statusOptions.find((item) => item.value === status) || { label: status, tag: 'info' }
}

function statusTag(status: string): 'info' | 'success' {
  return statusMeta(status).tag as 'info' | 'success'
}

async function load() {
  loading.value = true
  try {
    const res = await noticeApi.list(filters)
    rows.value = res.list
    total.value = res.total
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  Object.assign(form, {
    title: '',
    content: '',
    kind: 'notice',
    level: 'info',
    status: 'draft',
    pinned: false,
    popup: false,
    sort: 0,
  })
  dialogVisible.value = true
}

function openEdit(row: NoticeView) {
  editing.value = row
  Object.assign(form, {
    title: row.title,
    content: row.content,
    kind: row.kind || 'notice',
    level: row.level || 'info',
    status: row.status || 'draft',
    pinned: row.pinned,
    popup: row.popup,
    sort: row.sort,
  })
  dialogVisible.value = true
}

async function submit(publishAfter = false) {
  if (!form.title.trim()) {
    ElMessage.warning('请填写公告标题')
    return
  }
  submitting.value = true
  try {
    const payload: NoticePayload = { ...form, status: publishAfter ? 'published' : form.status }
    const saved = await noticeApi.save(payload, editing.value?.id)
    if (publishAfter && saved?.id) {
      await noticeApi.publish(saved.id)
    }
    ElMessage.success(publishAfter ? '已发布' : '已保存')
    dialogVisible.value = false
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    submitting.value = false
  }
}

async function publish(row: NoticeView) {
  try {
    await noticeApi.publish(row.id)
    ElMessage.success('已发布')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '发布失败')
  }
}

async function remove(row: NoticeView) {
  try {
    await ElMessageBox.confirm(`确认删除公告「${row.title}」？`, '删除公告', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await noticeApi.remove(row.id)
    ElMessage.success('已删除')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '删除失败')
  }
}

function formatTime(value?: string | null) {
  if (!value) return '—'
  return new Date(value).toLocaleString('zh-CN', { hour12: false })
}

onMounted(load)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>消息通知</h2>
        <p>发布站点公告、活动与系统消息，C 端用户登录后即可在「消息通知」中查看。</p>
      </div>
      <el-button v-perm="'admin:notice:manage'" type="primary" @click="openCreate">新建公告</el-button>
    </section>

    <section class="cs-card toolbar">
      <el-input
        v-model="filters.keyword"
        placeholder="搜索标题 / 内容"
        clearable
        style="width: 260px"
        @keyup.enter="filters.page = 1; load()"
        @clear="filters.page = 1; load()"
      />
      <el-select v-model="filters.status" placeholder="全部状态" clearable style="width: 140px" @change="filters.page = 1; load()">
        <el-option label="草稿" value="draft" />
        <el-option label="已发布" value="published" />
      </el-select>
      <el-button @click="load">查询</el-button>
    </section>

    <section class="cs-card table-card">
      <el-table v-loading="loading" :data="rows" row-key="id">
        <el-table-column label="公告" min-width="240">
          <template #default="{ row }">
            <div class="title-cell">
              <strong>{{ row.title }}</strong>
              <small>{{ row.content ? row.content.slice(0, 60) : '暂无内容' }}</small>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="90">
          <template #default="{ row }">{{ kindLabel(row.kind) }}</template>
        </el-table-column>
        <el-table-column label="标记" width="120">
          <template #default="{ row }">
            <el-tag v-if="row.pinned" size="small" type="warning" effect="plain">置顶</el-tag>
            <el-tag v-if="row.level === 'warning'" size="small" type="danger" effect="plain" class="ml">重要</el-tag>
            <el-tag v-if="row.popup" size="small" type="primary" effect="plain" class="ml">弹窗</el-tag>
            <span v-if="!row.pinned && row.level !== 'warning' && !row.popup" class="muted">—</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="statusTag(row.status)">
              {{ statusMeta(row.status).label }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="排序" width="80" prop="sort" />
        <el-table-column label="发布时间" width="180">
          <template #default="{ row }">{{ formatTime(row.publishedAt) }}</template>
        </el-table-column>
        <el-table-column label="更新时间" width="180">
          <template #default="{ row }">{{ formatTime(row.updatedAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" :width="isNarrow ? 70 : 110" fixed="right">
          <template #default="{ row }">
            <RowActions
              :actions="[
                { label: '编辑', perm: 'admin:notice:manage', onClick: () => openEdit(row) },
                {
                  label: '发布',
                  perm: 'admin:notice:manage',
                  hidden: row.status === 'published',
                  onClick: () => publish(row),
                },
                {
                  label: '删除',
                  perm: 'admin:notice:manage',
                  danger: true,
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

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑公告' : '新建公告'" width="620px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="标题" required>
          <el-input v-model="form.title" maxlength="128" show-word-limit />
        </el-form-item>
        <div class="form-row">
          <el-form-item label="类型">
            <el-select v-model="form.kind" style="width: 160px">
              <el-option v-for="item in kindOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="重要标记">
            <el-switch v-model="form.level" active-value="warning" inactive-value="info" active-text="重要" />
          </el-form-item>
          <el-form-item label="置顶">
            <el-switch v-model="form.pinned" />
          </el-form-item>
          <el-form-item label="首页弹窗">
            <el-switch v-model="form.popup" />
            <span class="muted" style="margin-left: 8px; font-size: 12px">开启后未读用户进入首页时弹窗展示</span>
          </el-form-item>
          <el-form-item label="排序">
            <el-input-number v-model="form.sort" :min="0" :max="999" controls-position="right" style="width: 120px" />
          </el-form-item>
        </div>
        <el-form-item label="内容">
          <el-input v-model="form.content" type="textarea" :rows="8" maxlength="4000" show-word-limit />
        </el-form-item>
        <el-form-item label="状态">
          <el-radio-group v-model="form.status">
            <el-radio value="draft">存为草稿</el-radio>
            <el-radio value="published">立即发布</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button :loading="submitting" @click="submit(false)">保存</el-button>
        <el-button type="primary" :loading="submitting" @click="submit(true)">保存并发布</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.page-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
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

.table-card {
  padding: 8px 14px 14px;
}

.title-cell strong {
  display: block;
  font-size: 13px;
}

.title-cell small {
  display: block;
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--cs-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 340px;
}

.form-row {
  display: flex;
  flex-wrap: wrap;
  gap: 0 18px;
}

.pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 12px;
}

.ml {
  margin-left: 4px;
}

.muted {
  color: var(--cs-muted);
}
</style>
