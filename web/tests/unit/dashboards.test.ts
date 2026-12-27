import { afterEach, expect, test, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import {
  available,
  bars,
  chartOptions,
  checkedLinks,
  commonKeys,
  compareRows,
  dashboards,
  example,
  limitingSources,
  manual,
  normalize,
  plots,
  range,
  refs,
  relationshipPairs,
  type DashboardSource,
  type Rendered,
} from '../../src/dashboards'
import { useWorkspace } from '../../src/stores/workspace'
import type { Result, Metric, Detail } from '../../src/types'
import DashboardEditor from '../../src/components/DashboardEditor.vue'
import DashboardView from '../../src/components/DashboardView.vue'
import SmartDashboards from '../../src/components/SmartDashboards.vue'

const { route } = vi.hoisted(() => ({
  route: { query: { sources: '1,2,3' }, fullPath: '/cards?tab=smart&sources=1,2,3' },
}))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ push: vi.fn() }) }))
afterEach(() => vi.restoreAllMocks())
test('the common date identifies all limiting business tables and ignores lookup dates', () => {
  const to = '2026-12-21'
  const tables = [
    { name: 'A', to },
    { name: 'B', to },
    { name: 'C', to: '2026-12-25', lookup: true },
  ]
  expect(limitingSources(tables, to)).toEqual([])
  expect(limitingSources([...tables, { name: 'D', to: '2026-12-24' }], to)).toEqual(['A', 'B'])
})
const cost: Metric = {
  key: 'spend',
  name: '投放消耗',
  agg: 'sum',
  level: 'member',
  unit: '元',
  field: '',
  denominator: '',
  note: '',
}
function source(id: number, cols: string[], metric: Metric): DashboardSource {
  return {
    id,
    name: '来源 ' + id,
    currentId: 10 + id,
    kind: 'csv',
    from: '2026-12-12',
    to: '2026-12-25',
    revision: 2,
    updatedAt: '',
    refreshMinutes: 0,
    asOf: '',
    spec: {
      dateField: 'c0',
      deptField: 'c1',
      metrics: [metric],
      dimensions: cols.map((name, i) => ({ key: 'c' + (i + 2), name, level: 'member' })),
    },
  }
}
function sources() {
  const a = source(1, ['渠道', '游戏'], cost)
  const b = source(2, ['游戏', '投放渠道'], { ...cost, key: 'paid', name: '支付成功流水' })
  b.from = '2026-12-10'
  b.spec.dimensions[1].aliases = '渠道,媒体'
  const c = source(3, ['产品分组', '游戏'], { ...cost, key: 'hidden', name: '资料条数' })
  c.lookup = true
  c.from = c.to = '2026-12-26'
  return [a, b, c]
}
test('use business aliases, not physical order, and require unique suggestions', () => {
  const [a, b, c] = sources()
  expect(commonKeys([a, b, c])).toEqual([
    { name: '渠道', fields: ['c2', 'c3', ''] },
    { name: '游戏', fields: ['c3', 'c2', 'c3'] },
  ])
  expect(range([a, b, c])).toEqual({
    from: '2026-12-12',
    start: '2026-12-19',
    to: '2026-12-25',
    compare: true,
  })
  expect(available([c, a, b]).map((x) => x.key)).toEqual(['s2_spend', 's3_paid'])
  const opts = manual([c, a, b])
  expect(opts.links[2]).toEqual({ name: '产品分组', fields: ['c2', '', ''] })
  expect(opts.sources).toEqual([
    { id: 3, version: 13, lookup: true },
    { id: 1, version: 11 },
    { id: 2, version: 12 },
  ])
  expect(example([a, b, c])).toContain('投放回报率')
  expect(example([a, b, c])).toContain('产品分组')
  b.spec.dimensions.push({ key: 'c9', name: '媒体类别', aliases: '渠道', level: 'member' })
  expect(commonKeys([a, b])).toEqual([{ name: '游戏', fields: ['c3', 'c2'] }])
  expect(
    normalize({
      ...opts,
      links: undefined,
      charts: undefined,
      formulas: undefined,
    } as unknown as typeof opts),
  ).toMatchObject({ links: [], charts: [], formulas: [] })
})
test('a relationship check matches different raw names and hands off only published dimensions', () => {
  const [a, b] = sources()
  const detail = (source: DashboardSource, names: string[]) =>
    ({
      source,
      columns: names.map((name, i) => ({ key: 'c' + i, name, type: i === 0 ? 'date' : 'text' })),
    }) as Detail
  const left = detail(a, ['day', 'dept', 'channel', 'game', 'private_id'])
  const right = detail(b, ['ds', 'team', 'title', 'medium', 'private_id'])
  const pairs = relationshipPairs(left, right, [a, b])
  expect(pairs).toEqual([
    ['c0', 'c0'],
    ['c1', 'c1'],
    ['c2', 'c3'],
    ['c3', 'c2'],
  ])
  expect(checkedLinks([a, b], 'c0-c0,c1-c1,c2-c3,c3-c2,c4-c4')).toEqual(commonKeys([a, b]))
  expect(checkedLinks([a, b], 'c2-c3,c2-c2')).toEqual([])
  expect(checkedLinks([a, b], 'c2-c3,c3-x')).toEqual([])
  expect(relationshipPairs(left, right, [])).toEqual([['c4', 'c4']])
  a.spec.dimensions.push({ key: 'c9', name: '媒介', aliases: '媒体', level: 'member' })
  expect(commonKeys([a, b])).toEqual([{ name: '游戏', fields: ['c3', 'c2'] }])
})
const view: Result = {
  plan: {
    sourceId: 1,
    from: '2026-12-19',
    to: '2026-12-25',
    metrics: ['spend'],
    group: 'k1',
    filterBy: '',
    filterValue: '',
  },
  title: '测试',
  sourceName: '业务表',
  scope: '华东',
  version: 1,
  asOf: '',
  metrics: [cost],
  limited: false,
  rows: [
    { k1: '甲', spend: -20 },
    { k1: '乙', spend: 10 },
    { k1: '丙', spend: null },
  ],
  total: { spend: -10 },
}
test('align prior categories by value and day series by position, retaining nulls and a shared zero', () => {
  const prior = {
    ...view,
    rows: [
      { k1: '乙', spend: 20 },
      { k1: '甲', spend: 0 },
    ],
  }
  const band = bars(view, 'spend', prior)
  expect(band.rows).toEqual([
    { label: '乙', value: 10, old: 20 },
    { label: '甲', value: -20, old: 0 },
    { label: '丙', value: null, old: null },
  ])
  expect(band.zero).toBe(50)
  expect(band.pos(-20)).toEqual({ width: '50%', left: '0%' })
  expect(band.pos(10)).toEqual({ width: '25%', left: '50%' })
  const points = compareRows(view, cost, { ...prior, rows: [{ day: '2026-12-12', spend: 0 }] })
  expect(points.values[0]).toMatchObject({ __previous: 0, __day: '2026-12-12' })
  expect(points.values[1].__previous).toBeNull()
})
test('a saved donut cannot override a non-additive or negative series', () => {
  const plan = manual(sources())
  plan.charts = [{ group: 'k1', metric: 'spend', kind: 'donut' }]
  const choices: Rendered['choices'] = [
    { group: 'k1', metric: 'spend', kind: 'bar', allowed: ['bar', 'table'], reason: '包含负数' },
  ]
  const data: Rendered = {
    plan,
    result: view,
    checks: [],
    charts: choices,
    choices,
    sources: [],
    dimensions: [],
  }
  expect(plots(data)).toEqual(plan.charts)
  expect(chartOptions(data, plan.charts[0]).kind).toBe('bar')
})
const modal = { template: '<section><slot/><slot name="footer"/></section>' }
test('changing the grouping clears obsolete chart and detail selections', async () => {
  const plan = manual(sources())
  plan.metrics = ['spend']
  plan.charts = []
  const day = { ...view, plan: { ...view.plan, group: 'day' } }
  const data: Rendered = {
    plan,
    result: { ...day, extra: [view] },
    checks: [],
    charts: [],
    choices: [],
    sources: [],
    dimensions: [],
  }
  const w = mount(DashboardView, {
    props: { data, plan, locked: false },
    global: { stubs: { DashboardChart: true, ResultTable: true } },
  })
  await w.get('[aria-label="新增图表分组"]').setValue('k1')
  await w.findAll('.table-block button')[1].trigger('click')
  await w.setProps({ data: { ...data, result: day }, plan: { ...plan, links: [] } })
  await w.get('.extra button').trigger('click')
  expect(w.emitted('charts')?.[0][0]).toEqual([{ group: 'day', metric: 'spend', kind: 'auto' }])
  expect(w.get('.table-block button').attributes('aria-pressed')).toBe('true')
  w.unmount()
})
test('editing a lookup does not mutate a saved plan, cannot count its rows and forces complete matching', async () => {
  const src = sources()
  const plan = manual(src)
  const w = mount(DashboardEditor, {
    props: { plan, sources: src, busy: false, error: '' },
    global: { stubs: { Modal: modal } },
  })
  expect(w.text()).not.toContain('资料条数')
  expect(w.text()).toContain('每张快照维表')
  expect(w.get('select[disabled]').attributes('disabled')).toBeDefined()
  await w.get('[aria-label="统一字段名 3"]').setValue('产品线')
  expect(plan.links[2].name).toBe('产品分组')
  await w.get('form').trigger('submit')
  expect(w.emitted('run')?.[0][0]).toMatchObject({
    sources: refs(src),
    links: [plan.links[0], plan.links[1], { name: '产品线', fields: ['', '', 'c2'] }],
  })
  w.unmount()
})
test('a non-overlapping date range requires explicit lookup selection before design', async () => {
  setActivePinia(createPinia())
  const ws = useWorkspace()
  ws.sources = sources().map(({ ...s }) => ({ ...s, lookup: false }))
  vi.spyOn(ws, 'can').mockReturnValue(true)
  vi.spyOn(dashboards, 'list').mockResolvedValue([])
  const w = mount(SmartDashboards, { global: { stubs: { Modal: modal, BIModelPicker: true } } })
  await flushPromises()
  expect(w.findAll('.selected-source')).toHaveLength(3)
  expect(w.find('textarea').exists()).toBe(false)
  await w.get('[aria-label="将来源 3 作为快照维表"]').setValue(true)
  expect(w.get('textarea').attributes('placeholder')).toContain('产品分组')
  await w.get('[aria-label="将来源 3 作为快照维表"]').setValue(false)
  expect(w.find('textarea').exists()).toBe(false)
  w.unmount()
})
