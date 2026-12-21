import { uiLabels } from './i18n'
import { api } from './api'
import { key, type EmployeeView, type RunDetail } from './ai'
import type { Source } from './types'
export const nodeTypes = uiLabels({
  agent: '数字员工',
  compose: '组合内容',
  condition: '表达式条件',
  delay: '定时等待',
  write_memory: '写入工作记录',
  gate: '指标条件',
  merge: '汇总报告',
  approval: '人工审批',
  delivery: '站内投递',
})
export type NodeKind = keyof typeof nodeTypes
export interface Parameter {
  key: string
  name: string
  type: 'number' | 'date' | 'choice' | 'bool' | 'text'
  default: string
  choices?: string[]
}
export interface Step {
  each?: string[]
  serial?: boolean
  template?: string
  expression?: string
  json?: boolean
  strategy?: 'append' | 'upsert_kv' | 'replace_section' | 'overwrite'
  section?: string
  delay?: number
  key: string
  kind: NodeKind
  name: string
  needs: string[]
  agentId?: number
  skillId?: number
  sourceId?: number
  question?: string
  metric?: string
  operator?: 'gt' | 'gte' | 'lt' | 'lte'
  value?: number
  follow?: boolean
  branch?: 'yes' | 'no'
}
export interface Schedule {
  kind: 'daily' | 'weekly'
  at: string
  weekday?: number
}
export interface Definition {
  inputs?: Parameter[]
  name: string
  note: string
  nodes: Step[]
  recipients: number[]
  schedule?: Schedule
}
export interface Flow {
  id: number
  draft: Definition
  version: number
  revision: number
  enabled: boolean
  dirty: boolean
  nextAt?: string
  issue?: string
  hasHook: boolean
  updatedAt: string
}
export interface Publication {
  flowId: number
  version: number
  spec: Definition
  createdAt: string
}
export interface Recipient {
  id: number
  name: string
  department: string
}
export const phases = uiLabels({
  waiting: '未开始',
  queued: '等待中',
  running: '执行中',
  review: '待审批',
  delivering: '重算中',
  succeeded: '已完成',
  skipped: '已跳过',
  failed: '失败',
  denied: '已失效',
  cancelled: '已取消',
  rejected: '已驳回',
  expired: '已过期',
})
export const triggers = uiLabels({
  event: '事件规则',
  manual: '手动运行',
  schedule: '定时执行',
  hook: '内网触发',
  inbox: '站内投递',
})
export type Phase = keyof typeof phases
export type Progress = Record<string, { state: Phase; branch?: string; startedAt?: string; endedAt?: string }>
export interface Execution {
  id: number
  flowId: number
  version: number
  title: string
  trigger: keyof typeof triggers
  state: Phase
  requestId: string
  createdAt: string
  endedAt?: string
  reviewedAt?: string
  reason?: string
  detail?: string
  progress?: Progress
  applicant?: string
  department?: string
  canReview?: boolean
}
export interface Detail {
  generated?: Record<string, string>
  inputs?: Record<string, string>
  run: Execution
  spec: Definition
  summary?: string[]
  applicant: string
  department: string
  canReview: boolean
  recipients?: Omit<Recipient, 'id'>[]
  results?: Record<string, RunDetail>
  intent?: Record<
    string,
    { employee: string; skill: string; input: string; sourceId?: number; version?: number }
  >
}
export type Tab = 'library' | 'mine' | 'inbox' | 'review'
export function active(v: Execution) {
  return ['queued', 'running', 'review', 'delivering'].includes(v.state)
}
export function tag(v: Execution) {
  return active(v) ? 'warn' : v.state === 'succeeded' ? 'positive' : v.state === 'cancelled' ? '' : 'negative'
}
export function cadence(v?: Schedule) {
  if (!v) return '手动运行'
  return (v.kind === 'weekly' ? '每周' + '一二三四五六日'[(v.weekday ?? 1) - 1] : '每天') + ' ' + v.at
}
export const flows = {
  preflight: (spec: Definition) =>
    api<{ nodes: number; recipients: number; next?: string }>('/ai/flows/preflight', spec),
  list: () => api<Flow[]>('/ai/flows'),
  recipients: (q = '') => api<Recipient[]>('/ai/flows/recipients?q=' + encodeURIComponent(q)),
  save: (draft: Definition, f?: Flow) =>
    api<Flow>('/ai/flows' + (f ? '/' + f.id : ''), { revision: f?.revision ?? 0, draft }, f ? 'PUT' : 'POST'),
  publish: (f: Flow) => api<Flow>('/ai/flows/' + f.id + '/publish', { revision: f.revision }),
  pause: (f: Flow) => api<Flow>('/ai/flows/' + f.id + '/pause', { revision: f.revision }),
  remove: (f: Flow) => api('/ai/flows/' + f.id, { revision: f.revision }, 'DELETE'),
  versions: (id: number) => api<Publication[]>('/ai/flows/' + id + '/versions'),
  token: (f: Flow, revoke = false) =>
    api<{ token: string; revision: number }>('/ai/flows/' + f.id + '/token', {
      revision: f.revision,
      revoke,
    }),
  parameters: (f: Flow) => api<Parameter[]>('/ai/flows/' + f.id + '/inputs'),
  start: (f: Flow, nonce: string, inputs?: Record<string, string>) =>
    api<Execution>('/ai/flows/' + f.id + '/run', { version: f.version, key: nonce, inputs }),
  file: (x: Execution, format: 'docx' | 'xlsx' | 'pptx' | 'pdf') =>
    api<Blob>('/ai/flow-runs/' + x.id + '/export?format=' + format, undefined, 'GET', true),
  runs: (tab: Tab) => api<Execution[]>('/ai/flow-runs?tab=' + tab),
  detail: (x: Execution, review = false) =>
    api<Detail>('/ai/flow-runs/' + x.id + (review ? '?review=1' : '')),
  cancel: (x: Execution) => api('/ai/flow-runs/' + x.id + '/cancel', {}),
  review: (x: Execution, decision: 'approve' | 'reject', reason: string) =>
    api('/ai/flow-runs/' + x.id + '/review', { decision, reason }),
}
export function availableStaff(employees: EmployeeView[]) {
  return employees
    .filter((e) => !e.requiresReview)
    .map((e) => ({ ...e, skills: e.skills.filter((s) => s.run && s.kind !== 'tool') }))
    .filter((e) => e.skills.length)
}
function sample(kind: 'data' | 'knowledge', staff: EmployeeView[]) {
  for (const a of staff) {
    const s = a.skills.find((sk) => sk.kind === kind)
    if (s) return { agentId: a.id, skillId: s.skillId, sourceId: s.sources[0] }
  }
  return { agentId: 0, skillId: 0, sourceId: undefined }
}
export function makeNode(kind: NodeKind, parent?: Step): Step {
  const v: Step = {
    key: 'n_' + key().slice(0, 10),
    kind,
    name: nodeTypes[kind],
    needs: parent ? [parent.key] : [],
  }
  if (parent?.kind === 'gate' || parent?.kind === 'condition') v.branch = 'yes'
  if (kind === 'compose') v.template = '{{input}}'
  if (kind === 'condition') v.expression = 'input != ""'
  if (kind === 'delay') v.delay = 60
  if (kind === 'write_memory') {
    v.section = '工作摘要'
    v.strategy = 'append'
  }
  if (kind === 'gate') {
    v.operator = 'gt'
    v.value = 0
  }
  return v
}
export function weekly(staff: EmployeeView[], sources: Source[]): Definition {
  const d = sample('data', staff),
    k = sample('knowledge', staff)
  const source = sources.find((v) => v.id === d.sourceId)
  const first = source?.spec.metrics[0]
  const metric = source?.spec.metrics.find((v) => v.key === 'spend') ?? first
  const dimension = source?.spec.dimensions[0]
  const question = '近7天' + (dimension ? '按' + dimension.name : '') + '查看' + (metric?.name || '投放消耗')
  const tasks: Step[] = [
    { key: 'data', name: '渠道数据', kind: 'agent', needs: [], ...d, question },
    { key: 'docs', name: '核对指标口径', kind: 'agent', needs: [], ...k, question: '投放 ROI 如何计算？' },
    { key: 'report', name: '汇总经营周报', kind: 'merge', needs: ['data', 'docs'] },
  ]
  return {
    name: '经营周报',
    note: '并行查询渠道表现和知识库，按当前权限生成报告。',
    recipients: [],
    nodes: tasks,
  }
}
export function addReview(spec: Definition, send: boolean) {
  const last = spec.nodes.at(-1)
  if (!last) return
  const review = makeNode('approval', last)
  spec.nodes.push(review)
  if (send) spec.nodes.push(makeNode('delivery', review))
}
// Editing untrusted restored graphs must remain bounded, even for cycles.
export function levels(steps: Step[]) {
  const rows: Step[][] = []
  const seen = new Set<string>()
  let remaining = [...steps]
  while (remaining.length) {
    const next = remaining.filter((v) => (v.needs ?? []).every((k) => seen.has(k)))
    if (!next.length) return { rows: [...rows, remaining], invalid: true }
    rows.push(next)
    for (const n of next) seen.add(n.key)
    remaining = remaining.filter((n) => !seen.has(n.key))
  }
  return { rows, invalid: false }
}
export function downstream(all: Step[], key: string) {
  const blocked = new Set([key])
  for (let i = 0; i < all.length; i++) {
    for (const s of all) if ((s.needs ?? []).some((t) => blocked.has(t))) blocked.add(s.key)
  }
  return blocked
}
export function clean(spec: Definition) {
  const draft: Definition = JSON.parse(JSON.stringify(spec))
  draft.recipients ??= []
  for (const v of draft.nodes) v.needs ??= []
  return draft
}
