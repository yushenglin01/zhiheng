import { uiLabels } from './i18n'
export const scopes = uiLabels({
  query: '指标取数',
  ask: '智能问数',
  search: '检索知识',
  agent: '运行员工',
  event: '提交业务事件',
})
export type Scope = keyof typeof scopes
export const topics = uiLabels({
  'control.test': '测试通知',
  'agent.finished': '员工运行结束',
  'workflow.finished': '工作流结束',
  'board.finished': '任务板完成',
  'media.finished': '多媒体处理结束',
  'business.event': '业务事件已接收',
})
export type Topic = keyof typeof topics
export const states = uiLabels({
  active: '有效',
  expired: '已过期',
  invalid: '授权已变更',
  revoked: '已撤销',
  queued: '待发送',
  sending: '发送中',
  delivered: '已送达',
  failed: '失败',
  cancelled: '已取消',
})
export type Resource = { id: number; name: string }
export type TokenDraft = {
  name: string
  scopes: Scope[]
  sourceIds: number[]
  agentIds: number[]
  days: number
}
export type Token = TokenDraft & {
  id: number
  prefix: string
  expiresAt: string
  lastUsedAt?: string
  createdAt: string
  status: keyof typeof states
  revokedAt?: string
}
export type Hook = {
  id: number
  alias: string
  topics: Topic[]
  enabled: boolean
  available: boolean
  createdAt: string
}
export type Delivery = {
  id: number
  topic: Topic
  refId: number
  phase: string
  attempts: number
  httpCode: number
  state: keyof typeof states
  nextAt: string
  createdAt: string
}
export type Registry = {
  docs?: boolean
  spaceId: number
  options: { scopes: Scope[]; sources: Resource[]; agents: Resource[] }
  tokens: Token[]
  hooks: { targets: Record<string, string>; items: Hook[]; topics: Topic[] }
}
export const paths: Record<Scope, string[]> = {
  ask: ['POST /ask'],
  query: ['POST /query'],
  search: ['POST /search'],
  agent: ['POST /ai/agents/{id}/run', 'GET /ai/runs/{id}'],
  event: ['POST /ai/events'],
}
export function body(d: TokenDraft) {
  return {
    ...d,
    name: d.name.trim(),
    agentIds: d.scopes.includes('agent') ? d.agentIds : [],
    sourceIds: d.scopes.some((s) => s === 'ask' || s === 'query') ? d.sourceIds : [],
  }
}
export function draft(): TokenDraft {
  return { name: '', scopes: [], days: 30, sourceIds: [], agentIds: [] }
}
