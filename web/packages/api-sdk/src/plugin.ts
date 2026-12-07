import { request } from './http'

/** 插件实例运行状态。 */
export interface PluginInstance {
  code: string
  runtime: string
  status: string
  baseUrl?: string
  healthPath?: string
  lastError?: string
  restarts: number
  /** 子进程 pid，仅 process 运行时存在。 */
  pid?: number
  startedAt?: string
  lastCheckAt?: string
}

/** 插件实例日志条目（仅内存，最多 500 条）。 */
export interface PluginLogEntry {
  time: string
  level: string
  line: string
}

export const pluginApi = {
  /** 平台端列出全部插件实例状态。 */
  instances() {
    return request<{ items: PluginInstance[] }>({ url: '/platform/plugins/instances' })
  },
  /** 平台端查询插件实例日志，tail 取值 1-500，默认 200。 */
  logs(code: string, tail = 200) {
    return request<{ items: PluginLogEntry[] }>({
      url: `/platform/plugins/${code}/logs`,
      params: { tail },
    })
  },
  /** 平台端重启插件实例（子进程重新拉起或外部服务重新健康检查）。 */
  restart(code: string) {
    return request<PluginInstance>({ url: `/platform/plugins/${code}/restart`, method: 'POST' })
  },
}
