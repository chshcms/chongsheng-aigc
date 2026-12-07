<script setup lang="ts">
import { computed, markRaw, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import {
  MarkerType,
  VueFlow,
  useVueFlow,
  type Connection,
  type Edge as FlowEdge,
  type Node as FlowNode,
} from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { Controls } from '@vue-flow/controls'
import WorkflowNode from './WorkflowNode.vue'
import '@vue-flow/core/dist/style.css'
import '@vue-flow/core/dist/theme-default.css'
import '@vue-flow/controls/dist/style.css'

interface BaseOption {
  id: string
  name: string
}

interface ToolOption {
  name: string
  description: string
}

interface AgentOption {
  id: string
  name: string
}

interface NodeMeta {
  label: string
  color: string
}

interface NodeData {
  nodeType: string
  name: string
  config: Record<string, any>
  meta: NodeMeta
}

const props = defineProps<{
  modelValue: string
  bases?: BaseOption[]
  tools?: ToolOption[]
  agents?: AgentOption[]
}>()

const emit = defineEmits<{ (e: 'update:modelValue', value: string): void }>()

const NODE_META: Record<string, NodeMeta> = {
  start: { label: '开始', color: '#10b981' },
  end: { label: '结束', color: '#ef4444' },
  llm: { label: '模型', color: '#6366f1' },
  knowledge: { label: '知识检索', color: '#0ea5e9' },
  tool: { label: '工具', color: '#f59e0b' },
  http: { label: 'HTTP 请求', color: '#8b5cf6' },
  condition: { label: '条件分支', color: '#ec4899' },
  loop: { label: '循环', color: '#14b8a6' },
  code: { label: '表达式', color: '#64748b' },
  human: { label: '人工审批', color: '#eab308' },
  template: { label: '模板', color: '#06b6d4' },
  variable: { label: '变量', color: '#64748b' },
  subflow: { label: '子流程', color: '#a855f7' },
}

const PALETTE = [
  'start',
  'knowledge',
  'llm',
  'tool',
  'http',
  'condition',
  'loop',
  'code',
  'template',
  'variable',
  'human',
  'subflow',
  'end',
]

const OP_OPTIONS = [
  { value: 'contains', label: '包含' },
  { value: 'eq', label: '等于' },
  { value: 'ne', label: '不等于' },
  { value: 'gt', label: '大于' },
  { value: 'lt', label: '小于' },
]

const nodeTypes: any = { wf: markRaw(WorkflowNode) }

// 使用宽松类型承载 Vue Flow 的节点与连线，避免泛型递归导致类型检查过深。
const nodes = ref<any[]>([])
const edges = ref<any[]>([])
const selectedId = ref('')
const argsText = ref('{}')
const headersText = ref('{}')
const canvasRef = ref<HTMLElement>()
const editorRef = ref<HTMLElement>()
const isFullscreen = ref(false)

const { screenToFlowCoordinate, fitView } = useVueFlow()

let syncing = false
let emitTimer: number | undefined
let lastEmitted = ''

const selectedNode = computed<any>(() => nodes.value.find((n) => n.id === selectedId.value))
const selectedData = computed<NodeData | undefined>(() => selectedNode.value?.data as NodeData | undefined)
const selectedType = computed(() => selectedData.value?.nodeType || '')

function metaOf(type: string): NodeMeta {
  return NODE_META[type] || { label: type, color: '#94a3b8' }
}

function defaultConfig(type: string): Record<string, any> {
  switch (type) {
    case 'template':
      return { template: '{{input}}', output: 'text' }
    case 'variable':
      return { name: 'var', value: '' }
    case 'knowledge':
      return { baseIds: [], query: '{{input}}', topK: 4, output: 'context' }
    case 'llm':
      return { prompt: '{{input}}', systemPrompt: '', output: 'text' }
    case 'tool':
      return { tool: '', args: {}, output: 'tool' }
    case 'http':
      return { method: 'GET', url: '', headers: {}, body: '', output: 'http' }
    case 'condition':
      return { left: '{{last}}', op: 'contains', right: '' }
    case 'loop':
      return { items: '', template: '{{item}}', max: 10, separator: '\n', parallel: false, output: 'loop' }
    case 'code':
      return { expr: '', output: 'code' }
    case 'human':
      return { message: '请确认是否继续' }
    case 'subflow':
      return { agentId: '', version: 0, input: '{{last}}', output: 'subflow' }
    case 'end':
      return { template: '', outputKey: 'last' }
    default:
      return {}
  }
}

function newNodeId(type: string): string {
  return `${type}_${Date.now().toString(36)}${Math.floor(Math.random() * 1000)}`
}

function makeEdge(source: string, target: string, condition: string, id?: string): FlowEdge {
  return {
    id: id || `e_${source}_${target}_${Date.now().toString(36)}${Math.floor(Math.random() * 1000)}`,
    source,
    target,
    sourceHandle: condition === 'false' ? 'false' : condition === 'true' ? 'true' : undefined,
    label: condition === 'true' ? '是' : condition === 'false' ? '否' : '',
    data: { condition },
    markerEnd: MarkerType.ArrowClosed,
  }
}

function buildJson(): string {
  return JSON.stringify(
    {
      nodes: nodes.value.map((n) => ({
        id: n.id,
        type: n.data?.nodeType || 'template',
        name: n.data?.name || '',
        config: n.data?.config || {},
        position: { x: Math.round(n.position.x), y: Math.round(n.position.y) },
      })),
      edges: edges.value.map((e) => ({
        from: e.source,
        to: e.target,
        condition: String(e.data?.condition || ''),
      })),
    },
    null,
    2,
  )
}

function applyGraph(raw: string) {
  syncing = true
  let parsed: any = {}
  try {
    parsed = raw ? JSON.parse(raw) : {}
  } catch {
    parsed = {}
  }
  const rawNodes = Array.isArray(parsed.nodes) ? parsed.nodes : []
  const rawEdges = Array.isArray(parsed.edges) ? parsed.edges : []
  nodes.value = rawNodes.map((n: any, i: number) => ({
    id: String(n.id || `node_${i}`),
    type: 'wf',
    position: {
      x: Number(n.position?.x ?? 80 + (i % 4) * 220),
      y: Number(n.position?.y ?? 60 + Math.floor(i / 4) * 140),
    },
    data: {
      nodeType: String(n.type || 'template'),
      name: String(n.name || ''),
      config: { ...(n.config || {}) },
      meta: metaOf(String(n.type || 'template')),
    },
  }))
  const ids = new Set(nodes.value.map((n) => n.id))
  edges.value = rawEdges
    .filter((e: any) => ids.has(String(e.from)) && ids.has(String(e.to)))
    .map((e: any, i: number) => makeEdge(String(e.from), String(e.to), String(e.condition || ''), `e_${i}_${e.from}_${e.to}`))
  selectedId.value = ''
  nextTick(() => {
    updateDrafts()
    lastEmitted = buildJson()
    syncing = false
    if (nodes.value.length) {
      window.setTimeout(() => fitView({ padding: 0.2 }), 150)
    }
  })
}

function addNode(type: string, position?: { x: number; y: number }) {
  const id = newNodeId(type)
  const index = nodes.value.length
  nodes.value.push({
    id,
    type: 'wf',
    position: position || { x: 80 + (index % 4) * 220, y: 60 + Math.floor(index / 4) * 140 },
    data: { nodeType: type, name: metaOf(type).label, config: defaultConfig(type), meta: metaOf(type) },
  })
  selectedId.value = id
  updateDrafts()
}

function handleConnect(conn: Connection) {
  if (!conn.source || !conn.target || conn.source === conn.target) return
  const source = nodes.value.find((n) => n.id === conn.source)
  let condition = ''
  if (source?.data?.nodeType === 'condition') {
    condition = conn.sourceHandle === 'false' ? 'false' : 'true'
  }
  edges.value.push(makeEdge(conn.source, conn.target, condition))
}

function onDragStart(event: DragEvent, type: string) {
  event.dataTransfer?.setData('text/wf-node', type)
  if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move'
}

function onDrop(event: DragEvent) {
  const type = event.dataTransfer?.getData('text/wf-node')
  if (!type) return
  const point = screenToFlowCoordinate({ x: event.clientX, y: event.clientY })
  addNode(type, { x: Math.round(point.x), y: Math.round(point.y) })
}

function onNodeClick(payload: { node: FlowNode }) {
  selectedId.value = payload.node.id
  updateDrafts()
}

function updateDrafts() {
  const cfg = selectedData.value?.config || {}
  argsText.value = JSON.stringify(cfg.args || {}, null, 2)
  headersText.value = JSON.stringify(cfg.headers || {}, null, 2)
}

function applyArgs() {
  if (!selectedData.value) return
  try {
    selectedData.value.config.args = JSON.parse(argsText.value || '{}')
  } catch {
    ElMessage.warning('工具参数 JSON 格式有误')
  }
}

function applyHeaders() {
  if (!selectedData.value) return
  try {
    selectedData.value.config.headers = JSON.parse(headersText.value || '{}')
  } catch {
    ElMessage.warning('请求头 JSON 格式有误')
  }
}

function removeSelected() {
  if (!selectedId.value) return
  nodes.value = nodes.value.filter((n) => n.id !== selectedId.value)
  edges.value = edges.value.filter((e) => e.source !== selectedId.value && e.target !== selectedId.value)
  selectedId.value = ''
}

function insertTemplate() {
  const tpl = [
    { id: 'start', type: 'start', name: '开始', config: {}, position: { x: 40, y: 180 } },
    {
      id: 'knowledge',
      type: 'knowledge',
      name: '知识检索',
      config: { baseIds: [], query: '{{input}}', topK: 4, output: 'context' },
      position: { x: 280, y: 180 },
    },
    {
      id: 'answer',
      type: 'llm',
      name: '生成回答',
      config: {
        prompt: '资料：{{context}}\n\n问题：{{input}}\n\n请基于资料回答，并标注引用。',
        systemPrompt: '你是严谨的知识库助手。',
        output: 'text',
      },
      position: { x: 540, y: 180 },
    },
    { id: 'end', type: 'end', name: '结束', config: { template: '{{text}}' }, position: { x: 800, y: 180 } },
  ]
  applyGraph(
    JSON.stringify({
      nodes: tpl,
      edges: [
        { from: 'start', to: 'knowledge', condition: '' },
        { from: 'knowledge', to: 'answer', condition: '' },
        { from: 'answer', to: 'end', condition: '' },
      ],
    }),
  )
}

async function toggleFullscreen() {
  try {
    if (document.fullscreenElement) {
      await document.exitFullscreen()
    } else {
      await editorRef.value?.requestFullscreen()
    }
  } catch {
    ElMessage.warning('当前浏览器不支持全屏')
  }
}

function onFullscreenChange() {
  isFullscreen.value = document.fullscreenElement === editorRef.value
  window.setTimeout(() => fitView({ padding: 0.2 }), 200)
}

watch(
  () => props.modelValue,
  (value) => {
    if (value === lastEmitted) return
    applyGraph(value)
  },
)

watch(
  [nodes, edges],
  () => {
    if (syncing) return
    if (emitTimer) window.clearTimeout(emitTimer)
    emitTimer = window.setTimeout(() => {
      const json = buildJson()
      if (json === lastEmitted) return
      lastEmitted = json
      emit('update:modelValue', json)
    }, 250)
  },
  { deep: true },
)

// 小屏切换布局后重新适配画布视图
const narrowMedia = window.matchMedia('(max-width: 900px)')
function onNarrowChange() {
  window.setTimeout(() => fitView({ padding: 0.2 }), 260)
}

onMounted(() => {
  document.addEventListener('fullscreenchange', onFullscreenChange)
  narrowMedia.addEventListener('change', onNarrowChange)
  if (props.modelValue) applyGraph(props.modelValue)
})

onUnmounted(() => {
  document.removeEventListener('fullscreenchange', onFullscreenChange)
  narrowMedia.removeEventListener('change', onNarrowChange)
  if (document.fullscreenElement === editorRef.value) document.exitFullscreen().catch(() => {})
})
</script>

<template>
  <div ref="editorRef" class="wf-editor">
    <div class="wf-palette">
      <div class="wf-palette-title">节点</div>
      <button
        v-for="type in PALETTE"
        :key="type"
        class="wf-palette-item"
        draggable="true"
        type="button"
        @dragstart="onDragStart($event, type)"
        @click="addNode(type)"
      >
        <span class="dot" :style="{ background: metaOf(type).color }" />
        {{ metaOf(type).label }}
      </button>
      <div class="wf-palette-tip">拖拽或点击添加节点到画布</div>
      <el-button size="small" text type="primary" class="wf-template-btn" @click="insertTemplate">
        插入示例流程
      </el-button>
    </div>

    <div ref="canvasRef" class="wf-canvas" @drop="onDrop" @dragover.prevent>
      <el-button class="wf-fullscreen-btn" size="small" @click="toggleFullscreen">
        {{ isFullscreen ? '退出全屏' : '全屏编辑' }}
      </el-button>
      <VueFlow
        v-model:nodes="nodes"
        v-model:edges="edges"
        :node-types="nodeTypes"
        :default-viewport="{ zoom: 0.9 }"
        :min-zoom="0.3"
        :max-zoom="1.6"
        fit-view-on-init
        :delete-key-code="['Backspace', 'Delete']"
        @connect="handleConnect"
        @node-click="onNodeClick"
        @edge-click="selectedId = ''"
      >
        <Background :gap="16" pattern-color="#e2e8f0" />
        <Controls :show-interactive="false" />
      </VueFlow>
      <div class="wf-hint">拖拽节点调整位置，从节点右侧圆点拖出连线；条件分支可连「是 / 否」两条线</div>
    </div>

    <div class="wf-panel">
      <template v-if="selectedData">
        <div class="wf-panel-head">
          <span>{{ selectedData.meta?.label }}参数</span>
          <el-button link type="danger" size="small" @click="removeSelected">删除节点</el-button>
        </div>
        <el-form label-position="top" size="small" class="wf-form">
          <el-form-item label="节点名称">
            <el-input v-model="selectedData.name" />
          </el-form-item>

          <template v-if="selectedType === 'knowledge'">
            <el-form-item label="知识库">
              <el-select v-model="selectedData.config.baseIds" multiple filterable clearable placeholder="选择知识库">
                <el-option v-for="base in props.bases || []" :key="base.id" :label="base.name" :value="base.id" />
              </el-select>
            </el-form-item>
            <el-form-item label="检索内容">
              <el-input v-model="selectedData.config.query" placeholder="{{input}}" />
            </el-form-item>
            <el-form-item label="Top K">
              <el-input-number v-model="selectedData.config.topK" :min="1" :max="20" controls-position="right" />
            </el-form-item>
            <el-form-item label="输出变量">
              <el-input v-model="selectedData.config.output" placeholder="context" />
            </el-form-item>
          </template>

          <template v-else-if="selectedType === 'llm'">
            <el-form-item label="提示词">
              <el-input v-model="selectedData.config.prompt" type="textarea" :rows="4" placeholder="支持 {{input}}、{{context}} 等变量" />
            </el-form-item>
            <el-form-item label="系统提示词">
              <el-input v-model="selectedData.config.systemPrompt" type="textarea" :rows="2" placeholder="留空继承智能体默认值" />
            </el-form-item>
            <el-form-item label="模型">
              <el-input v-model="selectedData.config.model" placeholder="留空走默认模型" />
            </el-form-item>
            <el-form-item label="输出变量">
              <el-input v-model="selectedData.config.output" placeholder="text" />
            </el-form-item>
          </template>

          <template v-else-if="selectedType === 'tool'">
            <el-form-item label="工具">
              <el-select v-model="selectedData.config.tool" filterable placeholder="选择内置工具">
                <el-option v-for="tool in props.tools || []" :key="tool.name" :label="tool.name" :value="tool.name">
                  <span>{{ tool.name }}</span>
                  <span class="wf-option-desc">{{ tool.description }}</span>
                </el-option>
              </el-select>
            </el-form-item>
            <el-form-item label="参数（JSON）">
              <el-input v-model="argsText" type="textarea" :rows="4" @blur="applyArgs" />
            </el-form-item>
            <el-form-item label="输出变量">
              <el-input v-model="selectedData.config.output" placeholder="tool" />
            </el-form-item>
          </template>

          <template v-else-if="selectedType === 'http'">
            <el-form-item label="请求方法">
              <el-select v-model="selectedData.config.method">
                <el-option v-for="m in ['GET', 'POST', 'PUT', 'DELETE']" :key="m" :label="m" :value="m" />
              </el-select>
            </el-form-item>
            <el-form-item label="请求地址">
              <el-input v-model="selectedData.config.url" placeholder="https://api.example.com/path" />
            </el-form-item>
            <el-form-item label="请求头（JSON）">
              <el-input v-model="headersText" type="textarea" :rows="3" @blur="applyHeaders" />
            </el-form-item>
            <el-form-item label="请求体">
              <el-input v-model="selectedData.config.body" type="textarea" :rows="3" placeholder="支持 {{变量}} 渲染" />
            </el-form-item>
            <el-form-item label="输出变量">
              <el-input v-model="selectedData.config.output" placeholder="http" />
            </el-form-item>
          </template>

          <template v-else-if="selectedType === 'condition'">
            <el-form-item label="左值">
              <el-input v-model="selectedData.config.left" placeholder="{{last}}" />
            </el-form-item>
            <el-form-item label="判断方式">
              <el-select v-model="selectedData.config.op">
                <el-option v-for="op in OP_OPTIONS" :key="op.value" :label="op.label" :value="op.value" />
              </el-select>
            </el-form-item>
            <el-form-item label="右值">
              <el-input v-model="selectedData.config.right" placeholder="比较内容" />
            </el-form-item>
            <p class="wf-panel-tip">结果为真走「是」分支，否则走「否」分支。</p>
          </template>

          <template v-else-if="selectedType === 'loop'">
            <el-form-item label="循环数据">
              <el-input v-model="selectedData.config.items" placeholder="逗号或换行分隔，支持 {{变量}}" />
            </el-form-item>
            <el-form-item label="循环模板">
              <el-input v-model="selectedData.config.template" placeholder="{{item}}" />
            </el-form-item>
            <el-form-item label="最大条数">
              <el-input-number v-model="selectedData.config.max" :min="1" :max="50" controls-position="right" />
            </el-form-item>
            <el-form-item label="结果分隔符">
              <el-input v-model="selectedData.config.separator" />
            </el-form-item>
            <el-form-item label="并行执行">
              <el-switch v-model="selectedData.config.parallel" />
            </el-form-item>
            <el-form-item label="输出变量">
              <el-input v-model="selectedData.config.output" placeholder="loop" />
            </el-form-item>
          </template>

          <template v-else-if="selectedType === 'code'">
            <el-form-item label="表达式">
              <el-input v-model="selectedData.config.expr" type="textarea" :rows="4" placeholder="例如 upper({{input}})" />
            </el-form-item>
            <el-form-item label="输出变量">
              <el-input v-model="selectedData.config.output" placeholder="code" />
            </el-form-item>
          </template>

          <template v-else-if="selectedType === 'template'">
            <el-form-item label="模板内容">
              <el-input v-model="selectedData.config.template" type="textarea" :rows="4" placeholder="支持 {{变量}} 渲染" />
            </el-form-item>
            <el-form-item label="输出变量">
              <el-input v-model="selectedData.config.output" placeholder="text" />
            </el-form-item>
          </template>

          <template v-else-if="selectedType === 'variable'">
            <el-form-item label="变量名">
              <el-input v-model="selectedData.config.name" placeholder="var" />
            </el-form-item>
            <el-form-item label="变量值">
              <el-input v-model="selectedData.config.value" placeholder="支持 {{变量}}" />
            </el-form-item>
          </template>

          <template v-else-if="selectedType === 'human'">
            <el-form-item label="审批提示">
              <el-input v-model="selectedData.config.message" type="textarea" :rows="3" />
            </el-form-item>
          </template>

          <template v-else-if="selectedType === 'subflow'">
            <el-form-item label="子流程智能体">
              <el-select v-model="selectedData.config.agentId" filterable placeholder="选择智能体">
                <el-option v-for="agent in props.agents || []" :key="agent.id" :label="agent.name" :value="agent.id" />
              </el-select>
            </el-form-item>
            <el-form-item label="版本">
              <el-input-number v-model="selectedData.config.version" :min="0" controls-position="right" />
            </el-form-item>
            <el-form-item label="输入">
              <el-input v-model="selectedData.config.input" placeholder="{{last}}" />
            </el-form-item>
            <el-form-item label="输出变量">
              <el-input v-model="selectedData.config.output" placeholder="subflow" />
            </el-form-item>
          </template>

          <template v-else-if="selectedType === 'end'">
            <el-form-item label="输出模板">
              <el-input v-model="selectedData.config.template" type="textarea" :rows="3" placeholder="留空输出最后一个节点的结果" />
            </el-form-item>
            <el-form-item label="输出变量名">
              <el-input v-model="selectedData.config.outputKey" placeholder="last" />
            </el-form-item>
          </template>

          <p v-else-if="selectedType === 'start'" class="wf-panel-tip">开始节点无需配置，运行时输出用户输入。</p>
        </el-form>
      </template>
      <div v-else class="wf-panel-empty">点击画布中的节点编辑参数</div>
    </div>
  </div>
</template>

<style scoped>
.wf-editor {
  display: flex;
  height: 480px;
  border: 1px solid var(--el-border-color-light);
  border-radius: 10px;
  overflow: hidden;
  background: #f8fafc;
}

.wf-editor:fullscreen {
  width: 100vw;
  height: 100vh;
  border: none;
  border-radius: 0;
}

.wf-fullscreen-btn {
  position: absolute;
  top: 10px;
  right: 10px;
  z-index: 5;
}

.wf-palette {
  width: 124px;
  flex: none;
  padding: 10px 8px;
  border-right: 1px solid var(--el-border-color-light);
  background: #fff;
  overflow-y: auto;
}

.wf-palette-title {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin-bottom: 8px;
}

.wf-palette-item {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  margin-bottom: 6px;
  padding: 6px 8px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 8px;
  background: #fff;
  font-size: 12.5px;
  color: var(--el-text-color-regular);
  cursor: grab;
  text-align: left;
}

.wf-palette-item:hover {
  border-color: var(--el-color-primary);
  color: var(--el-color-primary);
}

.wf-palette-item .dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: none;
}

.wf-palette-tip {
  margin: 8px 0;
  font-size: 11px;
  color: var(--el-text-color-placeholder);
  line-height: 1.5;
}

.wf-template-btn {
  padding-left: 0;
}

.wf-canvas {
  position: relative;
  flex: 1;
  min-width: 0;
}

.wf-hint {
  position: absolute;
  left: 12px;
  bottom: 10px;
  padding: 3px 10px;
  border-radius: 6px;
  background: rgb(255 255 255 / 88%);
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
  pointer-events: none;
}

.wf-panel {
  width: 280px;
  flex: none;
  border-left: 1px solid var(--el-border-color-light);
  background: #fff;
  overflow-y: auto;
  padding: 12px;
}

.wf-panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
  font-weight: 600;
  margin-bottom: 10px;
}

.wf-form :deep(.el-form-item) {
  margin-bottom: 12px;
}

.wf-panel-empty {
  padding-top: 60px;
  text-align: center;
  font-size: 12.5px;
  color: var(--el-text-color-placeholder);
}

.wf-panel-tip {
  margin: 0;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  line-height: 1.6;
}

.wf-option-desc {
  margin-left: 8px;
  font-size: 11.5px;
  color: var(--el-text-color-placeholder);
}

/* 小屏：节点栏改为顶部横向条，画布与参数面板上下排列 */
@media (max-width: 900px) {
  .wf-editor {
    flex-direction: column;
    height: auto;
  }

  .wf-editor:fullscreen {
    height: 100vh;
  }

  .wf-palette {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    padding: 8px;
    border-right: none;
    border-bottom: 1px solid var(--el-border-color-light);
    overflow-x: auto;
    overflow-y: hidden;
  }

  .wf-palette-title,
  .wf-palette-tip {
    display: none;
  }

  .wf-palette-item {
    flex: none;
    width: auto;
    margin-bottom: 0;
    white-space: nowrap;
  }

  .wf-template-btn {
    flex: none;
    margin-left: 4px;
    padding-left: 8px;
  }

  .wf-canvas {
    flex: none;
    height: 320px;
    width: 100%;
  }

  .wf-editor:fullscreen .wf-canvas {
    flex: 1;
    height: auto;
    min-height: 0;
  }

  .wf-hint {
    display: none;
  }

  .wf-panel {
    width: 100%;
    max-height: 240px;
    border-left: none;
    border-top: 1px solid var(--el-border-color-light);
  }

  /* 未选中节点时收起参数面板，避免小屏浪费空间 */
  .wf-panel:has(.wf-panel-empty) {
    display: none;
  }

  .wf-panel-empty {
    padding-top: 12px;
  }
}
</style>
