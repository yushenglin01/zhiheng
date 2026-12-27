import { api, saveDownload } from './api'
import type { Selection } from './bi'
import type { Entry, SourceRef, SourceDelay } from './dashboards'
import { ui, uiLabels } from './i18n'
import type { Metric, Task } from './types'

export interface Policy {
  metric: string
  direction: 'down' | 'up'
  limit: number
  target?: number
  horizon: number
  outlier: boolean
}
type State = 'alert' | 'watch' | 'insufficient' | 'normal'
export interface Movement {
  key: string
  name: string
  unit: string
  current: number | null
  previous: number | null
  delta: number | null
  change: number | null
}
interface Driver {
  label: string
  presence: 'both' | 'new' | 'lost' | 'rest'
  current: number | null
  previous: number | null
  delta: number | null
  effect: number | null
  mix: number | null
  within: number | null
  currentWeight: number | null
  previousWeight: number | null
  currentBase?: number
  previousBase?: number
}
export interface Breakdown {
  key: string
  name: string
  mode: 'rate' | 'additive' | 'compare'
  count: number
  weightName?: string
  weightUnit?: string
  fixed?: number
  reason?: string
  rows: Driver[]
  mix: number | null
  within: number | null
}
export interface Observation {
  day: string
  value: number
}
export interface Projection extends Observation {
  low: number
  high: number
  tests: number
  mae: number
  model: string
  risk: boolean
}
export interface Outlook {
  history: Observation[]
  future: Projection[]
  reason?: string
}
export interface Fact {
  id: string
  text: string
}
export interface Insight {
  from: string
  to: string
  priorFrom?: string
  priorTo?: string
  scope: string
  policy: Policy
  status: State
  main: Movement
  metrics: Movement[]
  drivers: Breakdown[]
  outlook: Outlook
  signals: Fact[]
  evidence: Fact[]
  notes: string[]
}
export interface Analysis {
  rebased?: boolean
  reviewKey?: string
  reviewChanged?: boolean
  groupKeys?: string[]
  modelScope?: boolean
  insight: Insight
  sources: SourceRef[]
  asOf: string
  model?: string
  briefing?: { summary: string; probes: { evidence: string; hypothesis: string; check: string }[] }
}
export interface GroupResult {
  scope: string
  label: string
  main: Movement
  drivers: Breakdown[]
}
export function reviewable(b: Breakdown, index: number) {
  const r = b.rows[index]
  return r?.presence === 'both' && r.current != null && r.previous != null && [...r.label].length <= 120
}
export interface Run {
  id: number
  from: string
  to: string
  status: State
  mode: 'manual' | 'worker'
  signals: string[]
  recovered: boolean
  dispatch?: 'created' | 'linked' | 'outside' | 'delayed'
  taskId?: number
  stage?: Task['stage']
  createdAt: string
}
export interface Monitor {
  delays?: SourceDelay[]
  dataTo?: string
  id: number
  dashboardId: number
  version: number
  enabled: boolean
  invalid?: boolean
  pending?: boolean
  running?: boolean
  name?: string
  title?: string
  policy?: Policy
  assigneeId?: number
  schedule: string
  lastStatus?: State
  marker?: string
  nextRunAt?: string
  lastRunAt?: string
  lastError?: string
  activeSince?: string
  acknowledgedAt?: string
  lastCheck?: Run
  history: Run[]
}
export type Control = 'pause' | 'resume' | 'run' | 'remove' | 'ack'
export const states = uiLabels({
  alert: '实际预警',
  watch: '预测预警',
  insufficient: '数据不足',
  normal: '正常',
})
export const signals: Record<string, string> = uiLabels({
  period: '周期变化',
  actual: '偏离日目标',
  outlier: '单日异常',
  forecast: '预测越线',
})
export const stages = uiLabels({
  open: '待处理',
  review: '待验收',
  returned: '已退回',
  approved: '已通过',
  canceled: '已取消',
})
export const statusClass = (s?: State) =>
  s === 'normal' ? 'positive' : s === 'alert' ? 'negative' : s === 'watch' ? 'warn' : ''
export function amount(n: number | null | undefined, unit = '', signed = false) {
  if (n == null || !Number.isFinite(n)) return '—'
  const abs = Math.abs(n)
  return (
    (n < 0 ? '−' : signed && n > 0 ? '+' : '') +
    (abs > 0 && abs < 0.0001
      ? abs.toPrecision(3)
      : abs.toLocaleString(undefined, { maximumFractionDigits: abs < 1 ? 4 : 2 })) +
    unit
  )
}
export const deltaUnit = (m: Pick<Metric, 'unit'>) => (m.unit === '%' ? ' ' + ui('个百分点') : m.unit)
export const changeUnit = (m: Pick<Metric, 'unit'>) => (m.unit === '%' ? deltaUnit(m) : '%')
export const defaults = (metric: string): Policy => ({
  metric,
  direction: 'down',
  limit: 10,
  horizon: 7,
  outlier: true,
})
export function firstMetric(metrics: Metric[], rules: Monitor[], key?: string) {
  const saved = rules.find((m) => m.policy && metrics.some((v) => v.key === m.policy?.metric))
  return (
    metrics.find((v) => v.key === key)?.key ||
    saved?.policy?.metric ||
    metrics.find((v) => v.key.startsWith('calc') && v.unit === '%')?.key ||
    metrics[0]?.key ||
    ''
  )
}
export function policyLabel(p: Policy, m: Pick<Metric, 'unit'>) {
  const text =
    p.direction === 'down'
      ? ui('下降至少 {0}', amount(p.limit, changeUnit(m)))
      : ui('上升至少 {0}', amount(p.limit, changeUnit(m)))
  return text + (p.target == null ? '' : ' · ' + ui('日目标 {0}', amount(p.target, m.unit)))
}
export function validPolicy(p: Policy) {
  return (
    !!p.metric &&
    Number.isFinite(p.limit) &&
    p.limit >= 0.01 &&
    p.limit <= 1e6 &&
    Number.isInteger(p.horizon) &&
    p.horizon >= 1 &&
    p.horizon <= 7 &&
    (p.target === undefined || (Number.isFinite(p.target) && Math.abs(p.target) <= 1e15))
  )
}
export function samePolicy(a?: Policy, b?: Policy) {
  return (
    !!a &&
    !!b &&
    a.metric === b.metric &&
    a.direction === b.direction &&
    a.limit === b.limit &&
    a.outlier === b.outlier &&
    a.target === b.target &&
    a.horizon === b.horizon
  )
}
export const insightLocation = (id: number, key = 'auto') => ({
  path: '/cards',
  query: { tab: 'smart', id: String(id), insights: key },
})
export function needsAttention(m: Monitor) {
  return !m.invalid && m.enabled && !!m.activeSince && !m.acknowledgedAt
}
function request(entry: Entry, sources: SourceRef[], policy: Policy) {
  return { generation: entry.generation, sources, policy }
}
export const insights = {
  analyze: (entry: Entry, sources: SourceRef[], policy: Policy, model?: Selection, reviewKey?: string) =>
    api<Analysis>('/dashboards/' + entry.id + '/analysis', {
      ...request(entry, sources, policy),
      explain: !!model,
      reviewKey,
      ...model,
    }),
  group: (entry: Entry, report: Analysis, group: string, index: number) =>
    api<GroupResult>('/dashboards/' + entry.id + '/analysis/group', {
      ...request(entry, report.sources, report.insight.policy),
      reviewKey: report.reviewKey,
      modelScope: report.modelScope,
      group,
      position: index + 1,
    }),
  list: () => api<Monitor[]>('/monitors'),
  digest: (m: Monitor) =>
    api<{ scope: string; facts: Fact[] }>('/monitors/' + m.id + '/digest', {
      version: m.version,
      marker: m.marker,
    }),
  save: (
    entry: Entry,
    sources: SourceRef[],
    policy: Policy,
    version: number,
    schedule: string,
    assigneeId: number,
  ) =>
    api<{ id: number; version: number }>('/dashboards/' + entry.id + '/monitors', {
      ...request(entry, sources, policy),
      version,
      schedule,
      assigneeId,
    }),
  control: (m: Monitor, action: Control) =>
    api('/monitors/' + m.id + '/control', { action, version: m.version, marker: m.marker }),
  review: (id: number, latest = false) =>
    api<Analysis>('/tasks/' + id + '/analysis' + (latest ? '?latest=1' : ''), {}),
  export: async (entry: Entry, sources: SourceRef[], policy: Policy) => {
    const data = await api<Blob>(
      '/dashboards/' + entry.id + '/analysis/export',
      request(entry, sources, policy),
      'POST',
      true,
    )
    saveDownload(data, entry.title.replace(/[\\/:*?"<>|]/g, '-') + '-' + ui('经营分析') + '.xlsx')
  },
}
