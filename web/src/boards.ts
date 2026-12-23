import { uiLabels } from './i18n'
import { api } from './api'
import { type Answer, type Kind } from './ai'
export interface Member {
  agentId: number
  skillId: number
  name: string
  duty: string
  kind: Kind
}
export interface TeamConfig {
  name: string
  note: string
  enabled: boolean
  coordinator: boolean
  leadId: number
  members: Member[]
}
export interface Team {
  id: number
  revision: number
  config: TeamConfig
  canRun: boolean
  canManage: boolean
}
export interface CrewOptions {
  allowed: boolean
  models?: { id: number; name: string }[]
  tools?: {
    skillId: number
    name: string
    kind: string
    hosts?: string[]
    workspace?: import('./lab').WorkspacePolicy
  }[]
  maxActions?: number
}
export interface CrewStart {
  assets?: Record<string, string>
  key: string
  goal: string
  modelId: number
  tools: number[]
  share: boolean
}
export interface Crew {
  staff: (Member & { ability: string })[]
  revisions: number
  delivery?: number
}
export interface WorkOrder {
  title: string
  agentId: number
  skillId: number
  sourceId?: number
  question: string
  needs: number[]
  consult?: boolean
  arguments?: Record<string, unknown>
}
export interface TeamRequest {
  parentRunId?: number
  revision: number
  goal: string
  criteria: string
  limits: string
  share: boolean
  inspect: boolean
  sourceId?: number
  rounds: number
  key: string
  tasks?: WorkOrder[]
}
export interface WorkStep {
  drill?: { row: number; group: string }
  planRole?: string
  option?: number
  round?: number
  task: WorkOrder
  agent: string
  kind: Kind
  state: string
  jobId?: number
  past?: number[]
  feedback?: string
  issue?: string
}
export interface Checkpoint {
  at: string
  step?: number
  who: string
  kind: string
  message: string
}
export interface Summary {
  runtime?: string
  mode?: string
  round?: number
  id: number
  teamId?: number
  goal: string
  title: string
  state: string
  revision: number
  done: number
  total: number
  updatedAt: string
}
export interface Board extends Omit<Summary, 'done' | 'total'> {
  kind: 'plan' | 'team' | 'goal'
  parentRunId?: number
  parentAgentId?: number
  criteria: string
  limits: string
  planning?: import('./plans').Plan
  policy?: import('./goals').Progress
  teamRevision?: number
  inspect: boolean
  share: boolean
  issue?: string
  nextAt?: string
  createdAt: string
  expiresAt: string
  steps: WorkStep[]
  journal: Checkpoint[]
}
export interface Detail {
  board: Board
  answers?: Record<string, Answer>
}
export const labels: Record<string, string> = uiLabels({
  needs_input: '等待补充输入',
  cooldown: '等待续跑',
  assigned: '已派发',
  revision: '已要求修订',
  returned: '退回',
  working: '执行中',
  waiting: '待派发',
  pending: '等待审批',
  queued: '排队中',
  running: '执行中',
  paused: '已暂停',
  blocked: '待处理',
  inspect: '待验收',
  accepted: '已完成',
  completed: '已完成',
  denied: '授权变化',
  cancelled: '已取消',
  expired: '已过期',
  retry: '要求重试',
  accept: '确认验收',
  pause: '暂停派工',
  resume: '继续派工',
  cancel: '取消任务',
  reassign: '改派',
  note: '反馈',
  stop: '中断该步骤',
  reply: '追问该成员',
  feedback: '补充派工意见',
  bind: '绑定并复验',
  publish: '发布新版',
  finish: '提交完成',
  linked: '关联会话',
})
export function tone(s: string) {
  return ['completed', 'accepted'].includes(s)
    ? 'positive'
    : ['pending', 'blocked', 'inspect', 'paused'].includes(s)
      ? 'warn'
      : ''
}
export const teams = {
  crewOptions: () => api<CrewOptions>('/ai/teams/autonomous'),
  formCrew: (p: CrewStart) => api<Board>('/ai/teams/autonomous', p),
  delivery: (id: number, format: string) =>
    api<Blob>(
      '/ai/team-runs/' + id + '/delivery?format=' + encodeURIComponent(format),
      undefined,
      'GET',
      true,
    ),
  list: () => api<Team[]>('/ai/teams'),
  save: (config: TeamConfig, t?: Team) =>
    api<Team>(
      '/ai/teams' + (t ? '/' + t.id : ''),
      { config, revision: t?.revision || 0 },
      t ? 'PUT' : 'POST',
    ),
  remove: (t: Team) => api('/ai/teams/' + t.id, { revision: t.revision }, 'DELETE'),
  plan: (t: Team, p: TeamRequest) => api<WorkOrder[]>('/ai/teams/' + t.id + '/plan', p),
  start: (t: Team, p: TeamRequest) => api<Board>('/ai/teams/' + t.id + '/start', p),
}
export function boards(path = '/ai/team-runs') {
  return {
    list: () => api<Summary[]>(path),
    read: (id: number, summary = false) => api<Detail>(path + '/' + id + (summary ? '?summary=1' : '')),
    act: (b: Board, action: string, data: Record<string, unknown> = {}) =>
      api<Board>(path + '/' + b.id + '/action', { revision: b.revision, action, ...data }),
  }
}
