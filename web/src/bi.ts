import { api, saveDownload } from './api'
import type { Column, Detail, ReportResult, Source, Spec } from './types'
export interface BIModel {
  id: number
  name: string
  cloudDemo: boolean
}
export interface Selection {
  modelId: number
  confirmCloud: boolean
}
export interface CatalogEntry {
  name: string
  type: string
  comment?: string
  keyRole?: string
  reference?: string
}
export interface CatalogPage {
  entries: CatalogEntry[]
  limited: boolean
}
export interface ProfileField extends Column {
  empty: number
  distinct: number
  capped?: boolean
  states?: string[]
  first?: string
  last?: string
  nativeType?: string
  comment?: string
  keyRole?: string
}
export interface Understanding {
  revision: number
  model: string
  proposal: { spec: Spec; warnings?: string[]; profile: { rows: number; fields: ProfileField[] } }
}
export interface Clarification {
  term: string
  prompt: string
  options: { key: string; name: string; unit?: string; note?: string }[]
}
export type Answers = Record<string, string>
export interface Composition {
  title: string
  model: string
  result: ReportResult
}
export interface HistoryFile {
  filename: string
  file: string
  sheet: number
  headerRow: number
}
export interface SheetPreview {
  sheet: number
  sheets: string[]
  header?: string[]
  count?: number
  sample?: string[][]
  cached?: boolean
  error?: string
}
export interface Mapping {
  index: number
  metric: string
}
export interface HistoricalCheck {
  rows: number
  version: number
  findings: {
    header: string
    status: 'match' | 'difference' | 'ambiguous' | 'review'
    candidates: string[]
    best: {
      metric: string
      differences: number
      examples?: { group: string; expected: string; actual: string }[]
    }
  }[]
}
export interface KeyCheck {
  leftKeys: number
  rightKeys: number
  missingLeft: number
  missingRight: number
  leftOnly: number
  rightOnly: number
  multiplying: number
  joined: number
  leftRepeats: number
  rightRepeats: number
}
export const bi = {
  models: () => api<BIModel[]>('/bi/models'),
  catalog: (kind: string, alias: string, schema: string, table = '') =>
    api<CatalogPage>('/sources/catalog', { kind, alias, schema, table }),
  understand: (src: Source, selection: Selection, hint: string, includeComments: boolean) =>
    api<Understanding>('/sources/' + src.id + '/understand', {
      ...selection,
      hint,
      includeComments,
      revision: src.revision,
    }),
  compose: (src: Source, selection: Selection, question: string, answers: Answers) =>
    api<Composition | { clarification: Clarification }>('/reports/compose', {
      ...selection,
      sourceId: src.id,
      version: src.currentId,
      question,
      answers,
    }),
  async export(title: string, result: ReportResult) {
    const blob = await api<Blob>(
      '/reports/compose/export',
      { title, query: result.plan, layout: result.layout, version: result.version },
      'POST',
      true,
    )
    saveDownload(blob, title.replace(/[\\/:*?"<>|]/g, '-') + '.xlsx')
  },
  preview: (src: Source, file: HistoryFile, autoSheet = false) =>
    api<SheetPreview>('/sources/' + src.id + '/reconcile', {
      ...file,
      preview: true,
      autoSheet,
      version: src.currentId,
    }),
  reconcile: (
    src: Source,
    file: HistoryFile,
    from: string,
    to: string,
    group: string,
    groupColumn: number,
    columns: Mapping[],
  ) =>
    api<HistoricalCheck>('/sources/' + src.id + '/reconcile', {
      ...file,
      from,
      to,
      group,
      groupColumn,
      columns,
      version: src.currentId,
    }),
  detail: (id: number) => api<Detail>('/sources/' + id),
  relationship: (left: Source, right: Source, pairs: [string, string][]) =>
    api<KeyCheck>('/sources/' + left.id + '/relationship', {
      revision: left.revision,
      other: right.id,
      otherRevision: right.revision,
      keys: pairs.map((p) => p[0]),
      otherKeys: pairs.map((p) => p[1]),
    }),
}
export function aliases(value?: string) {
  return (value || '')
    .split(/[,，、;；]/)
    .map((x) => x.trim())
    .filter(Boolean)
}
export function termMatches(key: { name: string; aliases?: string }, name: string) {
  return [key.name, ...aliases(key.aliases)].some((x) => x.toLowerCase() === name.trim().toLowerCase())
}
export function historyGroup(dims: Spec['dimensions'], heading: string) {
  const name = heading.trim().toLowerCase()
  if (/^(?:日期|统计日|day|date)$/.test(name)) return 'day'
  const exact = dims.filter((d) => termMatches(d, name))
  if (exact.length) return exact.length === 1 ? exact[0].key : undefined
  if (name.length < 2) return
  const match = dims.filter((d) =>
    [d.name, ...aliases(d.aliases)].some((t) => t.toLowerCase().endsWith(name)),
  )
  if (match.length === 1) return match[0].key
}
export function recommendKeys(left: Column[], right: Column[]): [string, string][] {
  const pairs: [string, string][] = []
  for (const c of left) {
    const peer = right.find((r) => r.name === c.name && r.type === c.type)
    if (peer && (c.type !== 'number' || /(?:_id|编号|编码|代码)$/i.test(c.name)))
      pairs.push([c.key, peer.key])
  }
  return pairs.slice(0, 12)
}
