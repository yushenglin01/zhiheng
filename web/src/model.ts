import type { Column, Spec, Metric } from './types'
import { aggs } from './utils'
export function inferSpec(cols: Column[]): Spec {
  const dateField = cols.find((c) => c.type === 'date')?.key || ''
  const deptField =
    cols.find(
      (c) => c.key !== dateField && /^(部门|归属部门|部门名称|department|dept|dept_name)$/i.test(c.name),
    )?.key || ''
  const dimensions = cols
    .filter((c) => c.type === 'text' && c.key !== deptField)
    .slice(0, 8)
    .map((c) => ({ key: c.key, name: c.name.slice(0, 40), level: 'admin' as const }))
  const metrics: Metric[] = cols
    .filter((c) => c.type === 'number' && c.key !== deptField)
    .slice(0, 8)
    .map((c, i) => ({
      key: 'metric_' + (i + 1),
      name: c.name.slice(0, 40),
      agg: 'sum',
      field: c.key,
      denominator: '',
      unit: '',
      note: '',
      level: 'admin',
    }))
  if (!metrics.length)
    metrics.push({
      key: 'row_count',
      name: '记录数',
      agg: 'count',
      field: '',
      denominator: '',
      unit: '行',
      note: '',
      level: 'admin',
    })
  return { dateField, deptField, dimensions, metrics }
}
export function formula(m: Metric, cols: Column[]) {
  let result = baseFormula(m, cols)
  if (m.divisor && m.divisor > 1) result = '(' + result + ') ÷ ' + m.divisor
  if (m.whereField)
    result =
      (cols.find((c) => c.key === m.whereField)?.name || '未映射') + ' = ' + m.whereValue + ' · ' + result
  return result
}
function baseFormula(m: Metric, cols: Column[]) {
  const field = (k: string) => cols.find((c) => c.key === k)?.name || '未映射'
  if (m.agg === 'count') return '记录行数'
  if (m.agg === 'ratio')
    return (
      '合计(' + field(m.field) + ') ÷ 合计(' + field(m.denominator) + ')' + (m.unit === '%' ? ' × 100' : '')
    )
  if (m.agg === 'difference') return '合计(' + field(m.field) + ') − 合计(' + field(m.denominator) + ')'
  return aggs[m.agg] + '(' + field(m.field) + ')'
}
