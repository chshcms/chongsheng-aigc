<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  agentApi,
  knowledgeApi,
  type Agent,
  type AgentRun,
  type AgentStep,
  type AgentTool,
  type AgentVersion,
  type KnowledgeBase,
} from '@cs/api-sdk'
import WorkflowCanvas from '@/components/WorkflowCanvas.vue'
import RowActions from '@/components/RowActions.vue'
import { useIsNarrow } from '@/composables/useIsNarrow'

const { isNarrow } = useIsNarrow()

const loading = ref(false)
const agents = ref<Agent[]>([])
const bases = ref<KnowledgeBase[]>([])

const dialog = ref(false)
const submitting = ref(false)
const form = reactive({
  id: '',
  name: '',
  description: '',
  kind: 'chat',
  providerKey: '',
  model: '',
  temperature: 0.7,
  maxTokens: 0,
  systemPrompt: '',
  knowledgeBaseIds: [] as string[],
  graphJson: '',
})

const runDialog = ref(false)
const runAgent = ref<Agent | null>(null)
const runInput = ref('')
const running = ref(false)
const runResult = ref<AgentRun | null>(null)
const runHistory = ref<AgentRun[]>([])

const versionDialog = ref(false)
const versions = ref<AgentVersion[]>([])
const tools = ref<AgentTool[]>([])

const isWorkflow = computed(() => form.kind === 'workflow')

async function loadAgents() {
  loading.value = true
  try {
    agents.value = await agentApi.list()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

async function loadBases() {
  try {
    bases.value = await knowledgeApi.bases()
  } catch {
    bases.value = []
  }
}

function openCreate() {
  Object.assign(form, {
    id: '',
    name: '',
    description: '',
    kind: 'chat',
    providerKey: '',
    model: '',
    temperature: 0.7,
    maxTokens: 0,
    systemPrompt: '',
    knowledgeBaseIds: [],
    graphJson: '',
  })
  dialog.value = true
}

async function openEdit(row: Agent) {
  try {
    const detail = await agentApi.get(row.id)
    Object.assign(form, {
      id: detail.id,
      name: detail.name,
      description: detail.description,
      kind: detail.kind,
      providerKey: detail.providerKey,
      model: detail.model,
      temperature: detail.temperature || 0.7,
      maxTokens: detail.maxTokens,
      systemPrompt: detail.systemPrompt,
      knowledgeBaseIds: detail.knowledgeBaseIds || [],
      graphJson:
        detail.graph && detail.graph.nodes.length ? JSON.stringify(detail.graph, null, 2) : '',
    })
    dialog.value = true
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载详情失败')
  }
}

async function submit() {
  if (!form.name.trim()) {
    ElMessage.warning('请填写智能体名称')
    return
  }
  if (isWorkflow.value && form.graphJson.trim()) {
    try {
      JSON.parse(form.graphJson)
    } catch {
      ElMessage.warning('工作流 JSON 格式有误')
      return
    }
  }
  submitting.value = true
  try {
    await agentApi.save(
      {
        name: form.name,
        description: form.description,
        kind: form.kind,
        providerKey: form.providerKey,
        model: form.model,
        temperature: Number(form.temperature) || 0,
        maxTokens: Number(form.maxTokens) || 0,
        systemPrompt: form.systemPrompt,
        knowledgeBaseIds: form.knowledgeBaseIds,
        graphJson: form.graphJson || '{}',
      },
      form.id || undefined,
    )
    ElMessage.success('已保存')
    dialog.value = false
    await loadAgents()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    submitting.value = false
  }
}

async function publish(row: Agent) {
  try {
    await ElMessageBox.confirm(`发布后将生成新版本并快照当前配置，确认发布「${row.name}」？`, '发布智能体', {
      type: 'warning',
    })
    await agentApi.publish(row.id)
    ElMessage.success('已发布')
    await loadAgents()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

async function remove(row: Agent) {
  try {
    await ElMessageBox.confirm(`确认删除智能体「${row.name}」？运行记录将一并删除。`, '删除智能体', {
      type: 'warning',
    })
    await agentApi.remove(row.id)
    ElMessage.success('已删除')
    await loadAgents()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

async function openRun(row: Agent) {
  runAgent.value = row
  runInput.value = ''
  runResult.value = null
  runHistory.value = []
  runDialog.value = true
  try {
    runHistory.value = await agentApi.runs(row.id, 10)
  } catch {
    runHistory.value = []
  }
}

async function executeRun() {
  if (!runAgent.value) return
  if (!runInput.value.trim()) {
    ElMessage.warning('请输入运行内容')
    return
  }
  running.value = true
  try {
    const res = await agentApi.run(runAgent.value.id, runInput.value)
    runResult.value = res
    if (res.status === 'waiting_approval') {
      ElMessage.info('流程已挂起，等待人工审批')
    } else if (res.status !== 'succeeded') {
      ElMessage.warning(res.errorMsg || '运行失败')
    }
    runHistory.value = await agentApi.runs(runAgent.value.id, 10)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '运行失败')
  } finally {
    running.value = false
  }
}

async function showVersions(row: Agent) {
  try {
    versions.value = await agentApi.versions(row.id)
    versionDialog.value = true
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载版本失败')
  }
}

async function rollback(version: AgentVersion) {
  try {
    await ElMessageBox.confirm(`将配置回滚到 v${version.version} 并生效，确认继续？`, '版本回滚', {
      type: 'warning',
    })
    await agentApi.rollback(version.agentId, version.version)
    ElMessage.success(`已回滚到 v${version.version}`)
    versionDialog.value = false
    await loadAgents()
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

function openHistory(item: AgentRun) {
  runResult.value = item
}

function stepTypeText(type: string) {
  const map: Record<string, string> = {
    start: '开始',
    template: '模板',
    variable: '变量',
    knowledge: '知识检索',
    llm: '模型',
    tool: '工具',
    http: 'HTTP',
    condition: '条件',
    loop: '循环',
    code: '表达式',
    human: '人工审批',
    subflow: '子流程',
    end: '结束',
  }
  return map[type] || type
}

function statusTag(status: string) {
  if (status === 'published') return 'success'
  if (status === 'succeeded') return 'success'
  if (status === 'waiting_approval') return 'warning'
  if (status === 'failed') return 'danger'
  return 'info'
}

function statusText(status: string) {
  if (status === 'succeeded') return '成功'
  if (status === 'waiting_approval') return '待审批'
  if (status === 'failed') return '失败'
  return status
}

async function approveRun(run: AgentRun, approved: boolean) {
  if (!runAgent.value) return
  try {
    if (!approved) {
      await ElMessageBox.confirm('拒绝后流程将按「拒绝」分支继续执行，确认拒绝？', '人工审批', { type: 'warning' })
    }
    const res = await agentApi.approveRun(runAgent.value.id, run.id, approved)
    runResult.value = res
    ElMessage.success(approved ? '已通过审批' : '已拒绝')
    runHistory.value = await agentApi.runs(runAgent.value.id, 10)
  } catch (err) {
    if (err instanceof Error) ElMessage.error(err.message)
  }
}

function stepRows(run: AgentRun | null): AgentStep[] {
  return run?.steps || []
}

async function loadTools() {
  try {
    tools.value = await agentApi.tools()
  } catch {
    tools.value = []
  }
}

onMounted(async () => {
  await Promise.all([loadAgents(), loadBases(), loadTools()])
})
</script>

<template>
  <div class="agent-page">
    <div class="toolbar">
      <div>
        <h2>智能体</h2>
        <p class="sub">把提示词、知识库与工作流封装为可发布、可回滚、可调试的 AI 应用。</p>
      </div>
      <el-button type="primary" @click="openCreate">新建智能体</el-button>
    </div>

    <el-table v-loading="loading" :data="agents" stripe>
      <el-table-column prop="name" label="名称" min-width="160">
        <template #default="{ row }">
          <div class="name-cell">
            <span class="name">{{ row.name }}</span>
            <span class="desc">{{ row.description || '—' }}</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="类型" width="100">
        <template #default="{ row }">
          <el-tag :type="row.kind === 'workflow' ? 'warning' : ''" size="small">
            {{ row.kind === 'workflow' ? '工作流' : '对话' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag :type="statusTag(row.status)" size="small">
            {{ row.status === 'published' ? '已发布' : '草稿' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="版本" width="80">
        <template #default="{ row }">v{{ row.currentVersion }}</template>
      </el-table-column>
      <el-table-column label="模型" min-width="140">
        <template #default="{ row }">
          <span class="muted">{{ row.model || '默认路由' }}</span>
        </template>
      </el-table-column>
      <el-table-column label="更新时间" width="180">
        <template #default="{ row }">{{ new Date(row.updatedAt).toLocaleString('zh-CN', { hour12: false }) }}</template>
      </el-table-column>
      <el-table-column label="操作" :width="isNarrow ? 70 : 250" fixed="right">
        <template #default="{ row }">
          <RowActions
            :actions="[
              { label: '调试', onClick: () => openRun(row) },
              { label: '编辑', onClick: () => openEdit(row) },
              { label: '发布', onClick: () => publish(row) },
              { label: '版本', onClick: () => showVersions(row) },
              { label: '删除', danger: true, onClick: () => remove(row) },
            ]"
          />
        </template>
      </el-table-column>
    </el-table>

    <el-dialog
      v-model="dialog"
      :title="form.id ? '编辑智能体' : '新建智能体'"
      :width="isWorkflow ? 'min(1080px, calc(100vw - 24px))' : 'min(760px, calc(100vw - 24px))'"
      top="6vh"
      class="agent-dialog"
    >
      <el-form label-width="92px">
        <el-form-item label="名称" required>
          <el-input v-model="form.name" maxlength="64" placeholder="例如：售前资料问答" />
        </el-form-item>
        <el-form-item label="说明">
          <el-input v-model="form.description" maxlength="255" placeholder="一句话描述用途" />
        </el-form-item>
        <el-form-item label="类型">
          <el-radio-group v-model="form.kind">
            <el-radio-button value="chat">对话型</el-radio-button>
            <el-radio-button value="workflow">工作流</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-row :gutter="12">
          <el-col :xs="24" :sm="12">
            <el-form-item label="厂商标识">
              <el-input v-model="form.providerKey" placeholder="留空走默认路由，如 openai" />
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="12">
            <el-form-item label="模型">
              <el-input v-model="form.model" placeholder="留空走默认模型" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="12">
          <el-col :xs="24" :sm="12">
            <el-form-item label="温度">
              <el-slider v-model="form.temperature" :min="0" :max="2" :step="0.1" show-input />
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="12">
            <el-form-item label="最大 Tokens">
              <el-input-number v-model="form.maxTokens" :min="0" :step="128" controls-position="right" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="系统提示词">
          <el-input v-model="form.systemPrompt" type="textarea" :rows="4" placeholder="设定角色、风格与边界" />
        </el-form-item>
        <el-form-item label="知识库">
          <el-select v-model="form.knowledgeBaseIds" multiple filterable clearable class="full" placeholder="可选，多个知识库联合检索">
            <el-option v-for="base in bases" :key="base.id" :label="base.name" :value="base.id" />
          </el-select>
        </el-form-item>
        <template v-if="isWorkflow">
          <el-form-item label="工作流定义">
            <div class="graph-box">
              <WorkflowCanvas v-model="form.graphJson" :bases="bases" :tools="tools" :agents="agents" />
            </div>
          </el-form-item>
        </template>
      </el-form>
      <template #footer>
        <el-button @click="dialog = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submit">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="runDialog" :title="`调试：${runAgent?.name || ''}`" width="880px" top="6vh">
      <el-input
        v-model="runInput"
        type="textarea"
        :rows="3"
        placeholder="输入测试问题，运行后将展示输出与节点轨迹"
      />
      <div class="run-actions">
        <el-button type="primary" :loading="running" @click="executeRun">运行</el-button>
        <template v-if="runResult?.status === 'waiting_approval'">
          <el-button size="small" type="success" @click="approveRun(runResult, true)">通过审批</el-button>
          <el-button size="small" type="danger" @click="approveRun(runResult, false)">拒绝</el-button>
        </template>
        <span v-if="runResult" class="muted">
          状态：{{ statusText(runResult.status) }}
          · 耗时 {{ runResult.durationMs }}ms
          · Tokens {{ runResult.tokensIn }} / {{ runResult.tokensOut }}
        </span>
      </div>
      <template v-if="runResult">
        <div class="block-title">输出</div>
        <pre class="output">{{ runResult.output || runResult.errorMsg || '（无输出）' }}</pre>
        <template v-if="stepRows(runResult).length">
          <div class="block-title">节点轨迹</div>
          <el-table :data="stepRows(runResult)" size="small" border>
            <el-table-column prop="name" label="节点" width="140" />
            <el-table-column label="类型" width="100">
              <template #default="{ row }">{{ stepTypeText(row.type) }}</template>
            </el-table-column>
            <el-table-column prop="input" label="输入" min-width="160" show-overflow-tooltip />
            <el-table-column prop="output" label="输出" min-width="200" show-overflow-tooltip />
            <el-table-column prop="durationMs" label="耗时(ms)" width="100" />
            <el-table-column label="状态" width="90">
              <template #default="{ row }">
                <el-tag :type="statusTag(row.status)" size="small">{{ statusText(row.status) }}</el-tag>
              </template>
            </el-table-column>
          </el-table>
        </template>
      </template>
      <template v-if="runHistory.length">
        <div class="block-title">最近运行</div>
        <el-table :data="runHistory" size="small">
          <el-table-column label="时间" width="180">
            <template #default="{ row }">{{ new Date(row.createdAt).toLocaleString('zh-CN', { hour12: false }) }}</template>
          </el-table-column>
          <el-table-column prop="input" label="输入" min-width="220" show-overflow-tooltip />
          <el-table-column label="状态" width="90">
            <template #default="{ row }">
              <el-tag :type="statusTag(row.status)" size="small">{{ statusText(row.status) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="durationMs" label="耗时(ms)" width="100" />
          <el-table-column label="操作" :width="isNarrow ? 70 : 150">
            <template #default="{ row }">
              <RowActions
                :actions="[
                  { label: '查看', onClick: () => openHistory(row) },
                  {
                    label: '通过',
                    hidden: row.status !== 'waiting_approval',
                    onClick: () => approveRun(row, true),
                  },
                  {
                    label: '拒绝',
                    danger: true,
                    hidden: row.status !== 'waiting_approval',
                    onClick: () => approveRun(row, false),
                  },
                ]"
              />
            </template>
          </el-table-column>
        </el-table>
      </template>
    </el-dialog>

    <el-dialog v-model="versionDialog" title="版本记录" width="640px">
      <el-table :data="versions" size="small">
        <el-table-column label="版本" width="90">
          <template #default="{ row }">v{{ row.version }}</template>
        </el-table-column>
        <el-table-column label="类型" width="90">
          <template #default="{ row }">{{ row.kind === 'workflow' ? '工作流' : '对话' }}</template>
        </el-table-column>
        <el-table-column prop="model" label="模型" min-width="120" />
        <el-table-column label="发布时间" width="180">
          <template #default="{ row }">{{ new Date(row.createdAt).toLocaleString('zh-CN', { hour12: false }) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="70" fixed="right" align="center">
          <template #default="{ row }">
            <el-button link type="primary" @click="rollback(row)">回滚</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-dialog>
  </div>
</template>

<style scoped>
.agent-page {
  padding: 4px;
}
/* el-row 的负边距会超出弹窗内容区，导致出现横向滚动条 */
:global(.agent-dialog .el-row) {
  margin-left: 0;
  margin-right: 0;
}
:global(.agent-dialog .el-slider) {
  min-width: 0;
}
/* 小屏下温度滑块输入与 Tokens 输入框自适应宽度，避免溢出 */
:global(.agent-dialog .el-slider__input) {
  width: 110px;
  flex: none;
}
:global(.agent-dialog .el-input-number) {
  max-width: 100%;
}
.toolbar {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: 16px;
}
.toolbar h2 {
  margin: 0 0 4px;
  font-size: 18px;
}
.sub {
  margin: 0;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
.name-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.name {
  font-weight: 600;
}
.desc {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.muted {
  color: var(--el-text-color-secondary);
}
.full {
  width: 100%;
}
.graph-box {
  width: 100%;
}
.run-actions {
  display: flex;
  align-items: center;
  gap: 12px;
  margin: 10px 0 4px;
}
.block-title {
  margin: 16px 0 8px;
  font-weight: 600;
  font-size: 14px;
}
.output {
  margin: 0;
  padding: 12px;
  background: var(--el-fill-color-light);
  border-radius: 8px;
  white-space: pre-wrap;
  word-break: break-word;
  font-family: inherit;
  max-height: 260px;
  overflow: auto;
}
</style>
