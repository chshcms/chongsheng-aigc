<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  knowledgeApi,
  type KnowledgeBase,
  type KnowledgeDocument,
  type KnowledgeSearchResult,
} from '@cs/api-sdk'
import RowActions from '@/components/RowActions.vue'
import { useIsNarrow } from '@/composables/useIsNarrow'

const { isNarrow } = useIsNarrow()

const loading = ref(false)
const bases = ref<KnowledgeBase[]>([])
const activeId = ref('')
const documents = ref<KnowledgeDocument[]>([])
const activeTab = ref('docs')

const baseDialog = ref(false)
const baseForm = reactive({ id: '', name: '', description: '' })
const baseSubmitting = ref(false)

const docDialog = ref(false)
const docForm = reactive({ title: '', content: '', sourceType: 'text' })
const docSubmitting = ref(false)

const searchQuery = ref('')
const searching = ref(false)
const searchResult = ref<KnowledgeSearchResult | null>(null)
const fileInput = ref<HTMLInputElement | null>(null)

const activeBase = computed(() => bases.value.find((item) => item.id === activeId.value) || null)

async function loadBases() {
  loading.value = true
  try {
    bases.value = await knowledgeApi.bases()
    if (!activeId.value && bases.value.length) {
      activeId.value = bases.value[0].id
    }
    if (activeId.value) {
      await loadDocuments()
    }
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

async function loadDocuments() {
  if (!activeId.value) {
    documents.value = []
    return
  }
  documents.value = await knowledgeApi.documents(activeId.value)
}

async function selectBase(id: string) {
  activeId.value = id
  searchResult.value = null
  searchQuery.value = ''
  await loadDocuments()
}

function openBaseDialog(base?: KnowledgeBase) {
  Object.assign(baseForm, {
    id: base?.id || '',
    name: base?.name || '',
    description: base?.description || '',
  })
  baseDialog.value = true
}

async function submitBase() {
  if (!baseForm.name.trim()) {
    ElMessage.warning('请填写知识库名称')
    return
  }
  baseSubmitting.value = true
  try {
    await knowledgeApi.saveBase({ name: baseForm.name, description: baseForm.description }, baseForm.id || undefined)
    ElMessage.success('知识库已保存')
    baseDialog.value = false
    await loadBases()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    baseSubmitting.value = false
  }
}

async function removeBase(base: KnowledgeBase) {
  try {
    await ElMessageBox.confirm(`删除「${base.name}」将同时删除全部文档与索引，确认继续？`, '删除知识库', { type: 'warning' })
    await knowledgeApi.deleteBase(base.id)
    ElMessage.success('已删除')
    if (activeId.value === base.id) {
      activeId.value = ''
    }
    await loadBases()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

async function setDefault(base: KnowledgeBase) {
  try {
    await knowledgeApi.setDefaultBase(base.id)
    ElMessage.success(`已将「${base.name}」设为默认知识库，前台 AI 对话会自动使用`)
    await loadBases()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '设置失败')
  }
}

function openDocDialog() {
  Object.assign(docForm, { title: '', content: '', sourceType: 'text' })
  docDialog.value = true
}

function pickFile() {
  fileInput.value?.click()
}

async function onFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  if (file.size > 2 * 1024 * 1024) {
    ElMessage.warning('文本文件不超过 2MB')
    input.value = ''
    return
  }
  docForm.content = await file.text()
  if (!docForm.title) {
    docForm.title = file.name.replace(/\.[^.]+$/, '')
  }
  docForm.sourceType = 'file'
  input.value = ''
}

async function submitDoc() {
  if (!activeId.value) {
    ElMessage.warning('请先选择知识库')
    return
  }
  if (!docForm.content.trim()) {
    ElMessage.warning('请粘贴或选择文档内容')
    return
  }
  docSubmitting.value = true
  try {
    await knowledgeApi.createDocument(activeId.value, {
      title: docForm.title,
      content: docForm.content,
      sourceType: docForm.sourceType,
    })
    ElMessage.success('文档已入库并完成分块索引')
    docDialog.value = false
    await loadBases()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '入库失败')
  } finally {
    docSubmitting.value = false
  }
}

async function reindex(doc: KnowledgeDocument) {
  try {
    await knowledgeApi.reindexDocument(doc.id)
    ElMessage.success('索引已重建')
    await loadBases()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '重建失败')
  }
}

async function removeDoc(doc: KnowledgeDocument) {
  try {
    await ElMessageBox.confirm(`确认删除文档「${doc.title}」？`, '删除文档', { type: 'warning' })
    await knowledgeApi.deleteDocument(doc.id)
    ElMessage.success('已删除')
    await loadBases()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

async function runSearch() {
  if (!activeId.value) {
    ElMessage.warning('请先选择知识库')
    return
  }
  if (!searchQuery.value.trim()) {
    ElMessage.warning('请输入检索内容')
    return
  }
  searching.value = true
  try {
    searchResult.value = await knowledgeApi.search(activeId.value, searchQuery.value.trim(), 5)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '检索失败')
  } finally {
    searching.value = false
  }
}

onMounted(loadBases)
</script>

<template>
  <div v-loading="loading" class="page-container">
    <section class="page-head">
      <div>
        <h2>知识库</h2>
        <p>上传产品手册、售后政策等资料，自动完成清洗、分块与索引；对话时可勾选知识库，让回答带引用。</p>
      </div>
      <el-button v-perm="'admin:knowledge:manage'" type="primary" @click="openBaseDialog()">新建知识库</el-button>
    </section>

    <div class="layout">
      <aside class="cs-card base-panel">
        <header class="panel-head">
          <h3>知识库列表</h3>
          <span>{{ bases.length }} 个</span>
        </header>
        <div v-if="!bases.length" class="empty">暂无知识库，点击右上角新建</div>
        <article
          v-for="base in bases"
          :key="base.id"
          class="base-item"
          :class="{ 'base-item--active': base.id === activeId }"
          @click="selectBase(base.id)"
        >
          <div class="base-item__main">
            <div class="base-item__title">
              <strong>{{ base.name }}</strong>
              <el-tag v-if="base.isDefault" size="small" type="success" effect="plain">默认</el-tag>
            </div>
            <small>{{ base.docCount }} 篇文档 · {{ base.chunkCount }} 个分块</small>
          </div>
          <span v-perm="'admin:knowledge:manage'" class="more-wrap" @click.stop>
            <el-dropdown trigger="click">
              <span class="more">···</span>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item v-if="!base.isDefault" @click="setDefault(base)">设为默认</el-dropdown-item>
                  <el-dropdown-item @click="openBaseDialog(base)">编辑</el-dropdown-item>
                  <el-dropdown-item divided @click="removeBase(base)">删除</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </span>
        </article>
      </aside>

      <section class="cs-card main-panel">
        <template v-if="activeBase">
          <header class="main-head">
            <div>
              <h3>{{ activeBase.name }}</h3>
              <p>{{ activeBase.description || '暂无描述' }}</p>
            </div>
            <el-button v-perm="'admin:knowledge:manage'" type="primary" plain @click="openDocDialog">添加文档</el-button>
          </header>

          <el-tabs v-model="activeTab">
            <el-tab-pane label="文档" name="docs">
              <el-table :data="documents" size="small">
                <el-table-column label="标题" min-width="220">
                  <template #default="{ row }">
                    <div class="doc-cell">
                      <strong>{{ row.title }}</strong>
                      <small>{{ row.sourceType }} · {{ row.charCount }} 字符</small>
                    </div>
                  </template>
                </el-table-column>
                <el-table-column prop="chunkCount" label="分块" width="80" />
                <el-table-column label="状态" width="100">
                  <template #default="{ row }">
                    <el-tag :type="row.status === 'ready' ? 'success' : row.status === 'failed' ? 'danger' : 'warning'" size="small">
                      {{ row.status === 'ready' ? '已就绪' : row.status === 'failed' ? '失败' : '处理中' }}
                    </el-tag>
                  </template>
                </el-table-column>
                <el-table-column label="入库时间" min-width="160">
                  <template #default="{ row }">{{ new Date(row.createdAt).toLocaleString('zh-CN') }}</template>
                </el-table-column>
                <el-table-column label="操作" :width="isNarrow ? 70 : 150">
                  <template #default="{ row }">
                    <RowActions
                      :actions="[
                        {
                          label: '重建索引',
                          perm: 'admin:knowledge:manage',
                          onClick: () => reindex(row),
                        },
                        {
                          label: '删除',
                          perm: 'admin:knowledge:manage',
                          danger: true,
                          onClick: () => removeDoc(row),
                        },
                      ]"
                    />
                  </template>
                </el-table-column>
              </el-table>
              <p v-if="!documents.length" class="empty">还没有文档，先添加一篇试试召回效果</p>
            </el-tab-pane>

            <el-tab-pane label="召回测试" name="search">
              <div class="search-bar">
                <el-input
                  v-model="searchQuery"
                  placeholder="输入用户可能提出的问题，例如：大家电怎么申请换货？"
                  clearable
                  @keyup.enter="runSearch"
                />
                <el-button type="primary" :loading="searching" @click="runSearch">检索</el-button>
              </div>
              <p v-if="searchResult" class="search-meta">
                共命中 {{ searchResult.total }} 个分块 · 耗时 {{ searchResult.tookMs }} ms
              </p>
              <div v-for="(hit, index) in searchResult?.hits || []" :key="hit.chunkId" class="hit">
                <div class="hit__head">
                  <span class="hit__index">资料 {{ index + 1 }}</span>
                  <strong>{{ hit.docTitle }}</strong>
                  <span class="hit__score">相关度 {{ hit.score }}</span>
                </div>
                <p>{{ hit.content }}</p>
              </div>
              <p v-if="searchResult && !searchResult.hits.length" class="empty">没有命中分块，尝试换一个说法或补充文档</p>
            </el-tab-pane>
          </el-tabs>
        </template>
        <div v-else class="empty-empty">选择左侧知识库查看文档与召回测试</div>
      </section>
    </div>

    <el-dialog v-model="baseDialog" :title="baseForm.id ? '编辑知识库' : '新建知识库'" width="440px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="名称">
          <el-input v-model="baseForm.name" placeholder="如：售后服务手册" />
        </el-form-item>
        <el-form-item label="描述">
          <el-input v-model="baseForm.description" type="textarea" :rows="2" placeholder="说明资料范围与用途" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="baseDialog = false">取消</el-button>
        <el-button type="primary" :loading="baseSubmitting" @click="submitBase">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="docDialog" title="添加文档" width="640px" destroy-on-close>
      <el-form label-position="top">
        <el-form-item label="标题">
          <el-input v-model="docForm.title" placeholder="留空时自动截取正文开头" />
        </el-form-item>
        <el-form-item label="内容">
          <el-input v-model="docForm.content" type="textarea" :rows="10" placeholder="粘贴纯文本，或从本地选择 .txt / .md 文件" />
          <div class="upload-row">
            <el-button size="small" @click="pickFile">选择文本文件</el-button>
            <span class="hint">支持 .txt / .md / .csv，单文件不超过 2MB</span>
            <input ref="fileInput" type="file" accept=".txt,.md,.csv" hidden @change="onFileChange" />
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="docDialog = false">取消</el-button>
        <el-button type="primary" :loading="docSubmitting" @click="submitDoc">入库并建索引</el-button>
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
  max-width: 900px;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.layout {
  display: grid;
  grid-template-columns: 300px minmax(0, 1fr);
  gap: 14px;
  align-items: start;
}

.base-panel {
  padding: 14px;
}

.panel-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 10px;
}

.panel-head h3 {
  margin: 0;
  font-size: 15px;
}

.panel-head span {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.base-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 10px 12px;
  border-radius: 10px;
  cursor: pointer;
  border: 1px solid transparent;
}

.base-item:hover {
  background: #f6f9fe;
}

.base-item--active {
  background: #eef4ff;
  border-color: #c7dbff;
}

.base-item__main {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.base-item__title {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
}

.base-item__main strong {
  font-size: 13.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.base-item__main small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.more {
  color: var(--cs-muted);
  cursor: pointer;
  padding: 0 4px;
}

.main-panel {
  padding: 16px;
  min-height: 420px;
}

.main-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  margin-bottom: 8px;
}

.main-head h3 {
  margin: 0;
  font-size: 16px;
}

.main-head p {
  margin: 4px 0 0;
  font-size: 12px;
  color: var(--cs-muted);
}

.doc-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.doc-cell small {
  font-size: 11.5px;
  color: var(--cs-muted);
}

.search-bar {
  display: flex;
  gap: 10px;
  margin-bottom: 12px;
}

.search-meta {
  margin: 0 0 10px;
  font-size: 12px;
  color: var(--cs-muted);
}

.hit {
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px solid var(--cs-border, #e8edf3);
  margin-bottom: 10px;
}

.hit__head {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 6px;
  font-size: 12.5px;
}

.hit__index {
  padding: 1px 8px;
  border-radius: 999px;
  background: #eef4ff;
  color: #2563eb;
  font-size: 11.5px;
}

.hit__score {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--cs-muted);
}

.hit p {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.7;
  color: #4b5563;
  white-space: pre-wrap;
}

.empty {
  margin: 16px 0;
  font-size: 12px;
  color: var(--cs-muted);
}

.empty-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 360px;
  color: var(--cs-muted);
  font-size: 13px;
}

.upload-row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 8px;
}

.hint {
  font-size: 11.5px;
  color: #98a3b2;
}

@media (max-width: 1000px) {
  .layout {
    grid-template-columns: 1fr;
  }
}
</style>
