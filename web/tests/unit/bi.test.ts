import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { aliases, bi, historyGroup, recommendKeys, termMatches } from '../../src/bi'
import { useWorkspace } from '../../src/stores/workspace'
import { formula } from '../../src/model'
import type { Column, Metric, Source } from '../../src/types'
import CatalogBrowser from '../../src/components/CatalogBrowser.vue'
import ComposeReport from '../../src/components/ComposeReport.vue'
import ReportPreview from '../../src/components/ReportPreview.vue'

const cols: Column[] = [
  { key: 'c0', name: 'pay_day', type: 'date' },
  { key: 'c1', name: 'order_id', type: 'number' },
  { key: 'c2', name: 'dept', type: 'text' },
  { key: 'c3', name: 'amount', type: 'number' },
  { key: 'c4', name: 'refund', type: 'number' },
  { key: 'c5', name: 'state', type: 'text' },
]
const metric: Metric = {
  key: 'net',
  name: '净收入',
  aliases: '收入,净额',
  agg: 'difference',
  field: 'c3',
  denominator: 'c4',
  divisor: 100,
  whereField: 'c5',
  whereValue: 'paid',
  level: 'admin',
  unit: '元',
  note: '扣除退款',
}
const source: Source = {
  id: 1,
  revision: 1,
  currentId: 2,
  kind: 'csv',
  name: '模拟支付',
  asOf: '',
  from: '2026-12-12',
  to: '2026-12-25',
  updatedAt: '',
  refreshMinutes: 0,
  spec: {
    dateField: 'c0',
    deptField: 'c2',
    metrics: [metric],
    dimensions: [{ key: 'c5', name: '支付状态', aliases: '状态', level: 'admin' }],
  },
}
const primary = {
  plan: {
    sourceId: 1,
    from: '2026-12-19',
    to: '2026-12-25',
    metrics: ['net'],
    group: 'day',
    filterBy: '',
    filterValue: '',
  },
  title: '流水',
  sourceName: '模拟支付',
  scope: '华东',
  version: 2,
  asOf: '',
  metrics: [metric],
  rows: [],
  limited: false,
  total: { net: 1386 },
}
const prior = {
  ...primary,
  plan: { ...primary.plan, from: '2026-12-12', to: '2026-12-18' },
  total: { net: 1106 },
}
beforeEach(() => {
  setActivePinia(createPinia())
})
afterEach(() => {
  vi.restoreAllMocks()
})

test('definitions, historical grouping hints, and suggested join keys preserve business grain', () => {
  expect(aliases('回款,收入；净额、流水，销售')).toEqual(['回款', '收入', '净额', '流水', '销售'])
  expect(termMatches({ name: '流水', aliases: 'Revenue,收入' }, 'revenue')).toBe(true)
  expect(formula(metric, cols)).toBe('state = paid · (合计(amount) − 合计(refund)) ÷ 100')
  expect(historyGroup(source.spec.dimensions, '状态')).toBe('c5')
  const dim = { key: 'c3', name: '广告媒体', aliases: '投放渠道', level: 'admin' as const }
  expect(historyGroup([dim], '渠道')).toBe('c3')
  expect(historyGroup([dim, { ...dim, key: 'c2', name: '充值渠道' }], '渠道')).toBeUndefined()
  expect(historyGroup([dim], '日期')).toBe('day')
  expect(recommendKeys(cols, cols.slice(0, 5))).toEqual([
    ['c0', 'c0'],
    ['c1', 'c1'],
    ['c2', 'c2'],
  ])
})

test('choosing a table through the parent v-model returns its fields and clears the old catalog on a connection change', async () => {
  const catalog = vi
    .spyOn(bi, 'catalog')
    .mockResolvedValueOnce({ entries: [{ name: 'paid', type: 'view' }], limited: false })
    .mockResolvedValueOnce({
      entries: [{ name: 'pay_day', type: 'date', comment: '日期列', keyRole: 'index' }],
      limited: false,
    })
  const shell = defineComponent({
    components: { CatalogBrowser },
    setup: () => ({ alias: ref('finance'), table: ref(''), fields: ref('old') }),
    template:
      '<CatalogBrowser v-model:table="table" v-model:fields="fields" kind="clickhouse" :alias="alias" schema="approved" :disabled="false"/>',
  })
  const wrapper = mount(shell)
  await wrapper.get('button').trigger('click')
  await flushPromises()
  await wrapper.get('select').setValue('paid')
  await flushPromises()
  expect(catalog).toHaveBeenLastCalledWith('clickhouse', 'finance', 'approved', 'paid')
  expect(wrapper.text()).toContain('日期列')
  expect(wrapper.text()).toContain('主索引和排序键不保证行唯一')
  expect(wrapper.vm.fields).toBe('')
  await wrapper.get('input[type=checkbox]').setValue(true)
  expect(wrapper.vm.fields).toBe('pay_day')
  wrapper.vm.alias = 'events'
  await flushPromises()
  expect(wrapper.text()).not.toContain('日期列')
  wrapper.unmount()
})

test('cloud consent precedes compose and is reset with the version when switching sources', async () => {
  const ws = useWorkspace()
  ws.sources = [source, { ...source, id: 2, currentId: 8, name: '另一来源' }]
  ws.selected = 1
  vi.spyOn(bi, 'models').mockResolvedValue([{ name: 'Cloud demo', cloudDemo: true, id: 8 }])
  const compose = vi
    .spyOn(bi, 'compose')
    .mockResolvedValueOnce({
      clarification: { term: '收入', prompt: '选择收入', options: [{ name: '净收入', key: 'net' }] },
    })
    .mockResolvedValueOnce({ title: '已确认报表', model: 'Cloud demo', result: primary })
  const w = mount(ComposeReport, { attachTo: document.body, global: { stubs: { ReportPreview: true } } })
  await flushPromises()
  await w.get('textarea').setValue('收入周报')
  await w.get('form').trigger('submit')
  expect(compose).not.toHaveBeenCalled()
  await w.get('input[type=checkbox]').setValue(true)
  await w.get('form').trigger('submit')
  await flushPromises()
  expect(w.text()).toContain('选择收入')
  await w.get('.choose-term button').trigger('click')
  await flushPromises()
  expect(compose).toHaveBeenLastCalledWith(
    expect.objectContaining({ id: 1, currentId: 2 }),
    { modelId: 8, confirmCloud: true },
    '收入周报',
    { 收入: 'net' },
  )
  expect(w.text()).toContain('收入 = 净收入')
  expect(w.get('form').isVisible()).toBe(false)
  await w.get('.brief-summary button').trigger('click')
  expect(w.get('form').isVisible()).toBe(true)
  await w.getComponent({ name: 'SourceSelect' }).get('select').setValue(2)
  await flushPromises()
  expect(w.text()).not.toContain('已确认报表')
  expect((w.get('input[type=checkbox]').element as HTMLInputElement).checked).toBe(false)
  expect((w.get('textarea').element as HTMLTextAreaElement).value).toBe('')
  w.unmount()
})

test('stale compose replies cannot attach a report to a new version', async () => {
  const ws = useWorkspace()
  ws.sources = [source]
  ws.selected = 1
  vi.spyOn(bi, 'models').mockResolvedValue([{ name: 'Configured', id: 0, cloudDemo: false }])
  let finish!: (value: { title: string; model: string; result: typeof primary }) => void
  vi.spyOn(bi, 'compose').mockReturnValue(
    new Promise((r) => {
      finish = r
    }),
  )
  const w = mount(ComposeReport, { global: { stubs: { ReportPreview: true } } })
  await flushPromises()
  await w.get('textarea').setValue('净收入')
  await w.get('form').trigger('submit')
  ws.sources = [{ ...source, currentId: 99 }]
  await flushPromises()
  finish({ title: '已过期', model: 'Configured', result: primary })
  await flushPromises()
  expect(w.text()).not.toContain('已过期')
  w.unmount()
})

test('report preview switches the displayed period and keeps the actual change visible', async () => {
  const w = mount(ReportPreview, {
    props: { data: { ...primary, previous: [prior], changes: { net: '280' } } },
    global: { stubs: { QueryResult: true } },
  })
  expect(w.text()).toContain('较前期增加 280 元')
  await w.get('.pillset button:nth-child(2)').trigger('click')
  expect(w.findComponent({ name: 'QueryResult' }).props('data').plan.from).toBe('2026-12-12')
  w.unmount()
})
