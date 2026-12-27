import { api, saveDownload } from './api'
import { ui } from './i18n'
import { aliases, recommendKeys, type Answers, type Clarification, type Selection } from './bi'
import { period } from './utils'
import type { Dimension, Metric, ReportResult, Source, Result, Detail } from './types'

export interface LinkField {
  name: string
  fields: string[]
  labels?: { source: number; from: string; to: string }[]
  hidden?: boolean
}
export interface Formula {
  name: string
  op: 'difference' | 'percent' | 'quotient'
  left: string
  right: string
}
export type Kind = 'line' | 'bar' | 'donut' | 'table' | 'auto'
export interface Plot {
  group: string
  metric: string
  kind: Kind
}
export interface Suggested extends Plot {
  reason: string
  allowed: Kind[]
}
export interface SourceRef {
  id: number
  version: number
  lookup?: boolean
}
export type DashboardSource = Source & { lookup?: boolean }
export interface DashboardPlan {
  sources: SourceRef[]
  title: string
  from: string
  to: string
  compare: boolean
  match: 'strict' | 'full'
  dayOnly?: boolean
  metrics: string[]
  links: LinkField[]
  formulas: Formula[]
  charts: Plot[]
  filterBy: string
  filterValue: string
}
export interface Check {
  from: string
  to: string
  full: boolean
  matched: number
  keys: number
  bySource?: number[]
  rawRows?: number[]
  multi: number
  direct: number
  hidden?: boolean
}
export interface SourceDelay {
  name: string
  to: string
  hours: number
  blocked?: boolean
}
export interface Rendered {
  delays?: SourceDelay[]
  plan: DashboardPlan
  sources: (SourceRef &
    Pick<Source, 'name' | 'kind' | 'from' | 'to' | 'asOf'> & { fields?: Record<string, string> })[]
  dimensions: Dimension[]
  result: ReportResult
  checks: Check[]
  charts: Suggested[]
  choices: Suggested[]
}
export interface Entry {
  id: number
  generation: number
  title: string
  rolling: boolean
  updatedAt: string
  count: number
  invalid?: boolean
}
export interface Saved extends Entry {
  plan: DashboardPlan
}
type Proposal = { model: string; plan: DashboardPlan } | { clarification: Clarification }
export const refs = (sources: DashboardSource[]) =>
  sources.map((s) => ({ id: s.id, version: s.currentId, ...(s.lookup ? { lookup: true } : {}) }))
export const dashboards = {
  design: (sources: DashboardSource[], question: string, selection: Selection, answers: Answers) =>
    api<Proposal>('/dashboards/design', { sources: refs(sources), question, ...selection, answers }),
  run: (plan: DashboardPlan) => api<Rendered>('/dashboards/run', plan),
  list: () => api<Entry[]>('/dashboards'),
  open: (id: number) => api<Saved>('/dashboards/' + id),
  save: (plan: DashboardPlan, rolling: boolean, old?: Entry) =>
    api<Pick<Entry, 'id' | 'generation'>>(
      '/dashboards' + (old ? '/' + old.id : ''),
      { plan, rolling, generation: old?.generation || 0 },
      old ? 'PUT' : 'POST',
    ),
  remove: (item: Entry) => api('/dashboards/' + item.id, { generation: item.generation }, 'DELETE'),
  export: async (plan: DashboardPlan) => {
    const body = await api<Blob>('/dashboards/export', plan, 'POST', true)
    saveDownload(body, plan.title.replace(/[\\/:*?"<>|]/g, '-') + '-' + plan.to + '.xlsx')
  },
}
export function normalize(input: DashboardPlan): DashboardPlan {
  const p = JSON.parse(JSON.stringify(input)) as DashboardPlan
  p.links ??= []
  p.formulas ??= []
  p.charts ??= []
  p.filterBy ??= ''
  p.filterValue ??= ''
  return p
}
// A common end date can lag another publication without violating any SLA.
export function limitingSources(sources: Pick<DashboardSource, 'name' | 'to' | 'lookup'>[], end: string) {
  const facts = sources.filter((s) => !s.lookup)
  if (!facts.some((s) => s.to > end)) return []
  return facts.filter((s) => s.to === end).map((s) => s.name)
}
export function range(selected: DashboardSource[]) {
  const sources = selected.filter((s) => !s.lookup)
  const from =
    sources
      .map((s) => s.from)
      .sort()
      .at(-1) || ''
  const to = sources.map((s) => s.to).sort()[0] || ''
  const start = to ? period(7, to).from : ''
  return { from, to, start: from > start ? from : start, compare: !!to && period(14, to).from >= from }
}
export function available(sources: DashboardSource[]) {
  return sources.flatMap((s, i) =>
    s.lookup ? [] : s.spec.metrics.map((m) => ({ ...m, source: i + 1, key: 's' + (i + 1) + '_' + m.key })),
  )
}
const names = (d: Dimension) => [d.name, ...aliases(d.aliases)].map((s) => s.toLowerCase().replace(/\s/g, ''))
export function commonKeys(s: DashboardSource[], limit = 3) {
  const result: LinkField[] = []
  const first = s.findIndex((v) => !v.lookup)
  for (const d of s[first]?.spec.dimensions || []) {
    if (result.length >= limit) break
    const words = names(d)
    const fields = s.map((src, i) => {
      if (i === first) return d.key
      const matches = src.spec.dimensions.filter((x) => names(x).some((word) => words.includes(word)))
      if (matches.length !== 1 || result.some((l) => l.fields[i] === matches[0].key)) return ''
      const other = names(matches[0])
      if (
        s[first].spec.dimensions.some((v) => v.key !== d.key && names(v).some((word) => other.includes(word)))
      )
        return ''
      return matches[0].key
    })
    if (fields.every((v, i) => v || s[i].lookup)) result.push({ name: d.name, fields })
  }
  return result
}
// Snapshot checks can use draft columns. Only approved dimensions from the
// same release may be carried through to a dashboard.
export function relationshipPairs(left: Detail, right: Detail, live: Source[]): [string, string][] {
  const current = (d: Detail) =>
    live.find((s) => s.id === d.source.id && s.currentId === d.source.currentId && s.currentId > 0)
  const a = current(left),
    b = current(right)
  if (!a || !b) return recommendKeys(left.columns, right.columns)
  const pairs: [string, string][] = []
  function add(x: string, y: string) {
    if (!x || !y || pairs.some(([i, j]) => x === i || y === j)) return
    if (left.columns.some((c) => c.key === x) && right.columns.some((c) => c.key === y)) pairs.push([x, y])
  }
  add(a.spec.dateField, b.spec.dateField)
  add(a.spec.deptField, b.spec.deptField)
  for (const l of commonKeys([a, b], 12)) add(l.fields[0], l.fields[1])
  return pairs.length ? pairs.slice(0, 12) : recommendKeys(left.columns, right.columns)
}
export function checkedLinks(src: DashboardSource[], keys: string): LinkField[] {
  if (src.length !== 2 || src.some((s) => s.lookup) || !keys || keys.length > 150) return []
  const links: LinkField[] = []
  for (const part of keys.split(',')) {
    const fields = part.split('-')
    if (
      fields.length !== 2 ||
      fields.some((key, i) => !/^c\d+$/.test(key) || links.some((l) => l.fields[i] === key))
    )
      return []
    const dims = src.map((s, i) =>
      s.spec.dimensions.find((d) => d.key === fields[i] && d.key !== s.spec.deptField),
    )
    if (!dims[0] || !dims[1]) continue
    links.push({ name: dims[0].name, fields, ...(links.length >= 3 ? { hidden: true } : {}) })
  }
  return links.length <= 6 ? links : []
}
export function manual(sources: DashboardSource[]): DashboardPlan {
  const r = range(sources)
  const all = available(sources)
  const selected = all.filter((m, i) => i === all.findIndex((x) => m.source === x.source))
  if (sources.length === 1) selected.push(...all.slice(1, 3))
  const links = commonKeys(sources)
  sources.forEach((s, i) => {
    if (!s.lookup || !links.some((l) => l.fields[i])) return
    const attrs = s.spec.dimensions.filter((d) => !links.some((l) => l.fields[i] === d.key))
    if (attrs.length === 1 && links.length < 3)
      links.push({ name: attrs[0].name, fields: sources.map((_, j) => (j === i ? attrs[0].key : '')) })
  })
  return {
    title: ui('经营看板'),
    sources: refs(sources),
    from: r.start,
    to: r.to,
    match: 'strict',
    compare: r.compare,
    metrics: selected.map((m) => m.key),
    links,
    formulas: [],
    charts: [],
    filterBy: '',
    filterValue: '',
  }
}
export function example(sources: DashboardSource[]) {
  const r = range(sources)
  if (!r.to || r.from > r.to) return ''
  const plan = manual(sources)
  const dims = plan.links.map((x) => x.name).join('、')
  const metrics = available(sources)
  const chosen = plan.metrics
  const basic = metrics.filter((m) => chosen.includes(m.key))
  const focus = basic.map((m) => m.name).join('、')
  const cost = basic.find((m) => /投放消耗|广告花费|广告成本/.test(m.name))
  const paid = basic.find((m) => /支付成功流水|成功支付金额|充值收入/.test(m.name))
  const refund = basic.find((m) => /退款金额|退款额/.test(m.name))
  let calc = ''
  if (sources.length > 1 && paid && cost && cost.unit === paid.unit && cost.unit) {
    if (refund && refund.unit === paid.unit)
      calc += ui('，计算扣退款净收入（{0}减{1}）', paid.name, refund.name)
    calc += ui('，计算投放回报率（{0}除以{1}，用百分比）', paid.name, cost.name)
  }
  return ui(
    '生成 {0} 至 {1} 的经营看板，展示{2}{3}，{4}附每日趋势{5}。',
    r.start,
    r.to,
    focus,
    calc,
    dims ? ui('按{0}拆分，', dims) : '',
    r.compare ? ui('，和前七天环比') : '',
  )
}
export const keyName = (p: DashboardPlan, k: string) =>
  k === 'day' ? ui('每日趋势') : p.links[Number(k.slice(1)) - 1]?.name || k
export const common = (l: LinkField, sources: SourceRef[]) =>
  l.fields.every((v, i) => v || sources[i]?.lookup)
export function chartOptions(data: Rendered, p: Plot, prior = false) {
  const rec = data.choices.find((c) => c.group === p.group && c.metric === p.metric)!
  const allowed = rec.allowed
  const kind = p.kind === 'auto' || !allowed.includes(p.kind) ? rec.kind : p.kind
  const views = [data.result, ...(data.result.extra || [])]
  const i = views.findIndex((v) => v.plan.group === p.group)
  const current = views[i]
  const previous = data.result.previous?.[i]
  return {
    rec,
    allowed,
    kind,
    view: (prior ? previous : current) || current,
    previous: prior ? undefined : previous,
  }
}
export function plots(data: Rendered): Plot[] {
  return data.charts.map(
    (c) =>
      data.plan.charts.find((p) => p.group === c.group && p.metric === c.metric) ?? {
        group: c.group,
        metric: c.metric,
        kind: 'auto',
      },
  )
}
export function compareRows(current: Result, metric: Metric, previous?: Result) {
  const old = previous?.rows || []
  const values = current.rows.map((row, i) => ({
    ...row,
    __previous: old[i]?.[metric.key] ?? null,
    __day: old[i]?.day ?? null,
  }))
  return {
    values,
    metrics: previous
      ? [
          { ...metric, name: ui('本期') },
          { ...metric, key: '__previous', name: ui('前期') },
        ]
      : [metric],
  }
}
export function bars(view: Result, key: string, previous?: Result) {
  const group = view.plan.group
  const old = new Map(
    previous?.rows.map((row, i) => [group === 'day' ? String(i) : String(row[group]), row[key]]) || [],
  )
  const value = (x: unknown) => (x == null || x === '' || !Number.isFinite(Number(x)) ? null : Number(x))
  const rows = view.rows.map((r, i) => ({
    label: String(r[group]),
    value: value(r[key]),
    old: value(old.get(group === 'day' ? String(i) : String(r[group]))),
  }))
  if (group !== 'day') rows.sort((a, b) => (b.value ?? -Infinity) - (a.value ?? -Infinity))
  const vals = rows.flatMap((r) => [r.value ?? 0, r.old ?? 0])
  const lo = Math.min(0, ...vals),
    hi = Math.max(0, ...vals),
    span = hi - lo || 1
  const zero = (-lo / span) * 100
  function pos(v: number | null) {
    return {
      left: ((Math.min(0, v ?? 0) - lo) / span) * 100 + '%',
      width: (Math.abs(v ?? 0) / span) * 100 + '%',
    }
  }
  return { rows, zero, pos }
}
