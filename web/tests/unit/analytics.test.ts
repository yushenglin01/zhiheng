import { test, expect, vi, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ResultTable from '../../src/components/ResultTable.vue'
import KpiCards from '../../src/components/KpiCards.vue'
import { dayISO, period, fmt, delta, questionPeriod, blankPlan, readFile } from '../../src/utils'
import { inferSpec, formula } from '../../src/model'
import { linePath, niceScale, calendarRows, dayTicks } from '../../src/chart'
import type { Column, Metric, Result } from '../../src/types'
const m: Metric = {
  key: 'roi',
  name: '投放 ROI',
  field: 'c3',
  denominator: 'c4',
  unit: '%',
  note: '',
  level: 'member',
  agg: 'ratio',
}
const cols: Column[] = [
  { key: 'c0', name: 'date', type: 'date' },
  { key: 'c1', name: '部门', type: 'text' },
  { key: 'c2', name: '渠道', type: 'text' },
  { key: 'c3', name: '收入', type: 'number' },
  { key: 'c4', name: '消耗', type: 'number' },
]
const data: Result = {
  plan: { ...blankPlan(), group: 'c2', metrics: ['roi'] },
  sourceName: 'demo',
  title: 'ROI',
  scope: '东区',
  asOf: '',
  version: 2,
  limited: false,
  metrics: [m],
  rows: [
    { c2: '甲', roi: 120 },
    { c2: '乙', roi: 180 },
    { c2: '丙', roi: 60 },
  ],
  total: { roi: 150 },
}
afterEach(() => {
  vi.useRealTimers()
})
test('China time crossing midnight and leap days', () => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2024-02-29T16:01:00Z'))
  expect(dayISO()).toBe('2024-03-01')
  expect(period(2)).toEqual({ from: '2024-02-28', to: '2024-02-29' })
})
test('historical snapshot prompts use real date bounds instead of the current week', () => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-12-19T20:00:00Z'))
  expect(questionPeriod(7, '2026-12-19')).toBe('近 7 天')
  expect(questionPeriod(7, '2026-06-03')).toBe('2026-05-28 至 2026-06-03 ')
})
test('missing values are not silently zeroed', () => {
  expect(fmt(null, m)).toBe('—')
  expect(fmt(0, m)).toBe('0.00%')
  expect(delta(null, 10)).toBeNull()
  expect(delta(5, 0)).toBeNull()
  expect(delta(-3, -6)).toBe(50)
})
test('guard file size and decoding', async () => {
  await expect(readFile({ size: 1025 } as File, 1024)).rejects.toThrow('文件超过')
  await expect(
    readFile({ size: 1, arrayBuffer: async () => new Uint8Array([255]).buffer } as File),
  ).rejects.toThrow('UTF-8')
})
test('recommendations are private by default', () => {
  const spec = inferSpec(cols)
  expect(spec.deptField).toBe('c1')
  expect(spec.dateField).toBe('c0')
  expect(spec.dimensions.map((d) => d.name)).toEqual(['渠道'])
  expect([...spec.metrics, ...spec.dimensions].every((v) => v.level === 'admin')).toBe(true)
  expect(inferSpec(cols.slice(0, 3)).metrics[0].agg).toBe('count')
  expect(formula(m, cols)).toBe('合计(收入) ÷ 合计(消耗) × 100')
})
test('a missing day is blank and date ticks remain readable', () => {
  const sparse = [
    { day: '2024-03-01', value: 0 },
    { day: '2024-02-28', value: 34 },
  ]
  const padded = calendarRows(sparse)
  expect(padded).toEqual([sparse[1], { day: '2024-02-29' }, sparse[0]])
  for (const width of [190, 300, 560, 900]) {
    for (const count of [2, 3, 7, 14, 28, 30, 60, 90, 366]) {
      const labels = dayTicks(count, width)
      expect(labels[0]).toBe(0)
      expect(labels.at(-1)).toBe(count - 1)
      expect(labels.slice(1).every((v, i) => ((v - labels[i]) * width) / (count - 1) >= 50)).toBe(true)
    }
  }
})
test('chart handles empty, negative and constant series', () => {
  for (const values of [[], [1, 1, 1], [-56, -0.5, 0.1], [0], [-18, -2]]) {
    const { min, max, ticks } = niceScale(values)
    expect(min).toBeLessThanOrEqual(Math.min(0, ...values))
    expect(max).toBeGreaterThanOrEqual(Math.max(0, ...values))
    expect(max).toBeGreaterThan(min)
    expect(ticks.every(Number.isFinite)).toBe(true)
    expect(linePath(values.map((y, x) => ({ x, y })))).not.toMatch(/Infinity|NaN/)
  }
})
test('server weighted aggregate survives pagination and sorting', async () => {
  const w = mount(ResultTable, { props: { data, pageSize: 2 } })
  expect(w.get('tfoot').text()).toContain('150.00%')
  await w.findAll('th button')[1].trigger('click')
  expect(w.get('tbody td').text()).toBe('乙')
  await w.get('[aria-label="下一页"]').trigger('click')
  expect(w.get('tbody td').text()).toBe('丙')
  await w.setProps({ data: { ...data, rows: [{ c2: '杭州', roi: null }] } })
  expect(w.get('tbody').text()).toContain('杭州')
  expect(w.get('tbody').text()).toContain('—')
})
test('KPI comparisons use the previous aggregate and suppress absent periods', async () => {
  const w = mount(KpiCards, { props: { result: data } })
  expect(w.text()).toContain('暂无上期数据')
  await w.setProps({ previous: { ...data, total: { roi: 100 } } })
  expect(w.text()).toContain('50.0%')
  expect(w.get('path').attributes('d')).not.toContain('NaN')
})
