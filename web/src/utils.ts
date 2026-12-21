import { ui, uiLabels } from './i18n'
import { language } from './appearance'
import type { Agg, Plan, Role, Metric, Row } from './types'
export const roles: Record<Role, string> = uiLabels({ admin: '管理员', manager: '部门主管', member: '成员' })
export const scopes: Record<Role, string> = uiLabels({
  member: '全部成员',
  manager: '主管及以上',
  admin: '仅管理员',
})
export const aggs: Record<Agg, string> = uiLabels({
  sum: '求和',
  count: '行数',
  avg: '平均值',
  distinct: '去重计数',
  max: '最大值',
  min: '最小值',
  ratio: '比率',
  difference: '差额',
})
export const phases = uiLabels({ pending: '待发布', building: '发布中', ready: '已发布', failed: '发布失败' })
export const kinds: Record<string, string> = uiLabels({
  publish: '发布指标',
  rollback: '回退口径',
  refresh: '刷新数据',
})
export const loginRoles = [
  ['admin', '平台管理员', '全公司视角'],
  ['lin', '林知夏', '华东运营 · 主管'],
  ['chen', '陈嘉', '华东运营 · 成员'],
  ['zhou', '周予安', '华南运营 · 成员'],
]
const timeOptions: Intl.DateTimeFormatOptions = {
  timeZone: 'Asia/Shanghai',
  hour12: false,
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
}
const zhTime = new Intl.DateTimeFormat('zh-CN', timeOptions)
const enTime = new Intl.DateTimeFormat('en-GB', { ...timeOptions, month: 'short' })
export function dateTime(s?: string) {
  if (!s) return '—'
  const date = new Date(s)
  return language.value === 'en' ? enTime.format(date) : zhTime.format(date).replaceAll('/', '-')
}
export function dayISO(n = 0) {
  return new Date(Date.now() + 8 * 3600000 + n * 86400000).toISOString().slice(0, 10)
}
export function offset(day: string, n: number) {
  return new Date(new Date(day + 'T00:00:00Z').getTime() + n * 86400000).toISOString().slice(0, 10)
}
export function period(n: number, until = dayISO(-1)) {
  return { from: offset(until, 1 - n), to: until }
}
// Keep suggested questions anchored to the last available business day on historical sources.
export function questionPeriod(n: number, end: string) {
  return end === dayISO(-1) ? '近 ' + n + ' 天' : period(n, end).from + ' 至 ' + end + ' '
}
export function blankPlan(): Plan {
  return { sourceId: 0, metrics: [], group: '', ...period(7), filterBy: '', filterValue: '' }
}
export function fmt(v: Row[string] | undefined, m?: Metric, compact = false) {
  if (v == null || v === '') return '—'
  const value = Number(v)
  if (!Number.isFinite(value)) return String(v)
  const precision = m?.unit === '元' || m?.unit === '%' || !Number.isInteger(value) ? 2 : 0
  const scale = compact ? Math.abs(value) : 0
  const unit =
    language.value === 'en'
      ? scale >= 1e9
        ? 'B'
        : scale >= 1e6
          ? 'M'
          : scale >= 1e3
            ? 'k'
            : ''
      : scale >= 1e4
        ? '万'
        : ''
  const divisor = { '': 1, k: 1e3, 万: 1e4, M: 1e6, B: 1e9 }[unit]
  return (
    (value / divisor).toLocaleString(language.value, {
      maximumFractionDigits: unit ? 1 : precision,
      minimumFractionDigits: unit ? 0 : precision,
    }) +
    unit +
    (m?.unit === '%' ? '%' : '')
  )
}
export function delta(a: unknown, b: unknown) {
  if (a == null || b == null || Number(b) === 0) return null
  return (100 * (Number(a) - Number(b))) / Math.abs(Number(b))
}
export function isBusy(phase?: string) {
  return phase === 'pending' || phase === 'building'
}
export async function readFile(file: File, limit = 16 * 1024 * 1024) {
  if (file.size > limit) throw new Error(ui('文件超过 ') + Math.floor(limit / 1024) + ' KiB')
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
  } catch {
    throw new Error(ui('请使用 UTF-8 编码文件'))
  }
}
