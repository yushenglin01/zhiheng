import { test, expect } from 'vitest'
import { distribution } from '../../src/distribution'
import type { Result, Metric } from '../../src/types'
import { blankPlan } from '../../src/utils'
const metric: Metric = {
  key: 'v',
  name: 'value',
  agg: 'sum',
  field: 'c3',
  level: 'member',
  note: '',
  unit: '元',
  denominator: '',
}
const data = (values: (number | null)[]): Result => ({
  plan: { ...blankPlan(), group: 'channel' },
  title: 'channel',
  sourceName: 'sales',
  scope: '部门',
  version: 1,
  asOf: '',
  metrics: [metric],
  limited: false,
  total: { v: 100 },
  rows: values.map((v, i) => ({ channel: '组' + i, v })),
})
test('more than five groups are combined into one exact remainder', () => {
  const s = distribution(data([21, 10, 41, 4, 23, 1]), metric)!
  expect(s.map((v) => v.value)).toEqual([41, 23, 21, 10, 5])
  expect(s[0].label).toBe('组2')
  expect(s[4].label).toBe('其余 2 项')
  expect(s.reduce((n, v) => n + v.percent, 0)).toBe(100)
})
test('a ring never implies additivity for ratios, missing or incomplete data', () => {
  const positive = data([80, 20])
  for (const agg of ['ratio', 'distinct', 'difference', 'max', 'min', 'avg'] as const) {
    expect(distribution(positive, { ...metric, agg })).toBeUndefined()
  }
  for (const invalid of [data([98, 1]), data([-3, 103]), data([null, 100]), { ...positive, limited: true }]) {
    expect(distribution(invalid, metric)).toBeUndefined()
  }
  expect(distribution(data([100]), metric)?.[0].length).toBe(100)
})
