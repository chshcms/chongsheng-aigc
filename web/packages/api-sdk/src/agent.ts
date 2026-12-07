import { request } from './http'

export interface AgentNode {
  id: string
  type: string
  name: string
  config?: Record<string, unknown> | null
}

export interface AgentEdge {
  from: string
  to: string
  condition?: string
}

export interface AgentGraph {
  nodes: AgentNode[]
  edges: AgentEdge[]
}

export interface AgentStep {
  nodeId: string
  name: string
  type: string
  status: string
  input: string
  output: string
  durationMs: number
  error?: string
}

export interface Agent {
  id: string
  name: string
  description: string
  kind: 'chat' | 'workflow'
  status: string
  currentVersion: number
  providerKey: string
  model: string
  temperature: number
  maxTokens: number
  systemPrompt: string
  knowledgeBaseIds: string[]
  graph: AgentGraph
  createdAt: string
  updatedAt: string
}

export interface AgentVersion {
  id: string
  agentId: string
  version: number
  kind: string
  providerKey: string
  model: string
  systemPrompt: string
  createdAt: string
}

export interface AgentRun {
  id: string
  agentId: string
  agentName: string
  agentVersion: number
  input: string
  output: string
  status: string
  errorMsg: string
  approvalNote?: string
  tokensIn: number
  tokensOut: number
  durationMs: number
  createdAt: string
  steps: AgentStep[]
}

export interface AgentTool {
  name: string
  description: string
  args: string[]
}

export interface AgentPayload {
  name: string
  description?: string
  kind: string
  providerKey?: string
  model?: string
  temperature?: number
  maxTokens?: number
  systemPrompt?: string
  knowledgeBaseIds?: string[]
  graphJson?: string
}

export const agentApi = {
  list() {
    return request<Agent[]>({ url: '/admin/agents' })
  },
  get(id: string) {
    return request<Agent>({ url: `/admin/agents/${id}` })
  },
  save(payload: AgentPayload, id?: string) {
    return request<Agent>({
      url: id ? `/admin/agents/${id}` : '/admin/agents',
      method: id ? 'PUT' : 'POST',
      data: payload,
    })
  },
  remove(id: string) {
    return request<null>({ url: `/admin/agents/${id}`, method: 'DELETE' })
  },
  publish(id: string) {
    return request<Agent>({ url: `/admin/agents/${id}/publish`, method: 'POST' })
  },
  versions(id: string) {
    return request<AgentVersion[]>({ url: `/admin/agents/${id}/versions` })
  },
  rollback(id: string, version: number) {
    return request<Agent>({ url: `/admin/agents/${id}/rollback`, method: 'POST', data: { version } })
  },
  run(id: string, input: string) {
    return request<AgentRun>({ url: `/admin/agents/${id}/run`, method: 'POST', data: { input } })
  },
  runs(id: string, limit = 20) {
    return request<AgentRun[]>({ url: `/admin/agents/${id}/runs`, params: { limit } })
  },
  getRun(id: string) {
    return request<AgentRun>({ url: `/admin/agent-runs/${id}` })
  },
  approveRun(agentId: string, runId: string, approved: boolean, comment = '') {
    return request<AgentRun>({
      url: `/admin/agents/${agentId}/runs/${runId}/approve`,
      method: 'POST',
      data: { approved, comment },
    })
  },
  tools() {
    return request<AgentTool[]>({ url: '/admin/agent-tools' })
  },
}

// 站点前台（C 端）可见的已发布智能体，不含模型与提示词配置。
export interface ClientAgent {
  id: string
  name: string
  description: string
  kind: 'chat' | 'workflow'
}

export const clientAgentApi = {
  list() {
    return request<ClientAgent[]>({ url: '/client/agents' })
  },
  get(id: string) {
    return request<ClientAgent>({ url: `/client/agents/${id}` })
  },
  run(id: string, input: string) {
    // 智能体运行可能包含多个节点，最长等待 5 分钟。
    return request<AgentRun>({ url: `/client/agents/${id}/run`, method: 'POST', data: { input }, timeout: 300_000 })
  },
}
