import { afterEach, expect, test, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { flushPromises, mount } from '@vue/test-utils'
import {
  amount,
  changeUnit,
  defaults,
  deltaUnit,
  firstMetric,
  insights,
  needsAttention,
  policyLabel,
  samePolicy,
  validPolicy,
  type Analysis,
  type Breakdown,
  type Monitor,
  type Run,
} from '../../src/insights'
import { useWorkspace } from '../../src/stores/workspace'
import type { Metric } from '../../src/types'
import MonitorRule from '../../src/components/MonitorRule.vue'
import GroupCheck from '../../src/components/GroupCheck.vue'
import { language, setLanguage } from '../../src/appearance'

afterEach(() => {
  vi.restoreAllMocks()
  language.value = 'zh-CN'
})
const rule: Monitor = {
  id: 1,
  dashboardId: 8,
  version: 1,
  enabled: true,
  name: '净回款',
  title: '当月回款',
  policy: defaults('s1_net'),
  schedule: '09:00',
  history: [],
  activeSince: '2026-12-11T10:00:00Z',
  marker: 'one',
  lastStatus: 'alert',
}
test('ratio changes use points while monetary movements use an amount and relative percentage', async () => {
  expect(amount(null, '%')).toBe('—')
  expect(amount(0, '%')).toBe('0%')
  expect(amount(-25, deltaUnit({ unit: '%' }), true)).toBe('−25 个百分点')
  expect(amount(10, deltaUnit({ unit: '元' }), true)).toBe('+10元')
  expect(changeUnit({ unit: '元' })).toBe('%')
  expect(policyLabel({ ...defaults('calc1'), target: 0 }, { unit: '%' })).toContain('日目标 0%')
  await setLanguage('en', false)
  expect(policyLabel(defaults('m'), { unit: '%' })).toContain('percentage points')
})
test('metric selection respects the link first and uses saved policy otherwise', () => {
  const metrics = [
    { key: 's1_net', unit: '元' },
    { key: 'calc1', unit: '%' },
  ] as Metric[]
  expect(firstMetric(metrics, [])).toBe('calc1')
  expect(firstMetric(metrics, [rule], 'bad')).toBe('s1_net')
  expect(firstMetric(metrics, [rule], 'calc1')).toBe('calc1')
  expect(needsAttention(rule)).toBe(true)
  expect(needsAttention({ ...rule, enabled: false })).toBe(false)
  expect(needsAttention({ ...rule, acknowledgedAt: '2026-12-11T13:00:00Z' })).toBe(false)
  expect(needsAttention({ ...rule, invalid: true })).toBe(false)
})
test('a preview must match all policy inputs before enabling', () => {
  const p = defaults('s1_orders')
  expect(validPolicy(p)).toBe(true)
  expect(samePolicy(p, { ...p })).toBe(true)
  for (const v of [
    { horizon: 0 },
    { horizon: 8 },
    { horizon: 2.5 },
    { limit: 0 },
    { limit: Infinity },
    { target: NaN },
  ]) {
    expect(validPolicy({ ...p, ...v })).toBe(false)
    expect(samePolicy(p, { ...p, ...v })).toBe(false)
  }
  for (const v of [{ target: 0 }, { outlier: false }, { metric: 'different' }])
    expect(samePolicy(p, { ...p, ...v })).toBe(false)
})
test('the current check can be older than all ten recent checks after restoring a rule', async () => {
  setActivePinia(createPinia())
  const run: Run = {
    id: 1,
    from: '2026-12-01',
    to: '2026-12-07',
    status: 'alert',
    mode: 'worker',
    recovered: false,
    signals: ['actual'],
    createdAt: '2026-12-08T00:00:00Z',
  }
  const history: Run[] = [{ ...run, id: 12, signals: [], status: 'normal', recovered: true }]
  const w = mount(MonitorRule, { props: { rule: { ...rule, history, lastCheck: run } } })
  expect(w.get('.info').text()).toContain('偏离日目标')
  expect(w.get('.history').text()).toContain('已恢复')
  expect(w.find('.tag.positive').exists()).toBe(false)
  await w.setProps({ rule: { ...rule, history, lastCheck: undefined, pending: true } })
  expect(w.get('.info').text()).not.toContain('偏离日目标')
  w.unmount()
})
test('group review offers only two-period groups and clears the last figures on a failed switch', async () => {
  const entry = { id: 1, generation: 2, title: '合成分析', rolling: false, count: 3, updatedAt: '' }
  const report = { insight: { from: '2026-12-10', to: '2026-12-16' } } as Analysis
  const row = { presence: 'both', current: 94.5, previous: 127 }
  const by = {
    key: 'k2',
    name: '游戏',
    rows: [
      { ...row, label: '甲' },
      { ...row, label: '缺值', current: null },
      { ...row, label: '乙' },
      { ...row, label: '新增', presence: 'new' },
      { ...row, label: '合计', presence: 'rest' },
    ],
  } as Breakdown
  const model = vi.spyOn(insights, 'analyze')
  const check = vi
    .spyOn(insights, 'group')
    .mockResolvedValueOnce({
      label: '甲',
      scope: '本部门',
      drivers: [],
      main: {
        key: 'calc1',
        name: '回报率',
        unit: '%',
        current: 94.5,
        previous: 127,
        delta: -32.5,
        change: -32.5,
      },
    })
    .mockRejectedValueOnce(new Error('看板已变化'))
  const w = mount(GroupCheck, {
    props: { entry, report, by, index: 0 },
    global: { stubs: { Modal: { template: '<div><slot /></div>' } } },
  })
  await flushPromises()
  expect(w.text()).toContain('94.5%')
  expect(w.findAll('option').map((v) => v.text())).toEqual(['甲', '乙'])
  await w.get('select').setValue('2')
  await flushPromises()
  expect(check.mock.calls[1].slice(2)).toEqual(['k2', 2])
  expect(w.text()).not.toContain('94.5%')
  expect(w.find('[role=alert]').exists()).toBe(true)
  expect(model).not.toHaveBeenCalled()
  w.unmount()
})
test('ignore a late digest after a release change, clear on pause and never request a model', async () => {
  setActivePinia(createPinia())
  const ws = useWorkspace()
  vi.spyOn(ws, 'can').mockReturnValue(true)
  const model = vi.spyOn(insights, 'analyze')
  let complete!: (v: { scope: string; facts: { id: string; text: string }[] }) => void
  const read = vi
    .spyOn(insights, 'digest')
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          complete = resolve
        }),
    )
    .mockResolvedValue({ scope: '本部门', facts: [{ id: 'total', text: '最新数据' }] })
  const w = mount(MonitorRule, { props: { rule, autoBrief: true } })
  await w.setProps({ rule: { ...rule, marker: 'two' } })
  await flushPromises()
  expect(w.text()).toContain('最新数据')
  complete({ scope: '旧范围', facts: [{ id: 'total', text: '过时数值' }] })
  await flushPromises()
  expect(w.text()).not.toContain('过时数值')
  await w.setProps({ rule: { ...rule, enabled: false } })
  expect(w.text()).not.toContain('最新数据')
  expect(read).toHaveBeenCalledTimes(2)
  expect(model).not.toHaveBeenCalled()
  w.unmount()
})

test('data cutoff is visible outside history and separate from the latest check', () => {
  setActivePinia(createPinia())
  const w = mount(MonitorRule, {
    props: {
      rule: {
        ...rule,
        dataTo: '2026-12-21',
        lastRunAt: '2026-12-25T09:00:00Z',
        delays: [{ name: '销售', to: '2026-12-21', hours: 89, blocked: true }],
        lastCheck: {
          id: 3,
          mode: 'worker',
          from: '2026-12-15',
          to: '2026-12-20',
          status: 'alert',
          signals: [],
          dispatch: 'delayed',
          recovered: false,
          createdAt: '2026-12-24T09:00:00Z',
        },
      },
    },
  })
  expect(w.get('.info').text()).toContain('数据截至 2026-12-20')
  expect(w.get('.info').text()).toContain('当前看板截至 2026-12-21')
  expect(w.text()).toContain('销售 截至 2026-12-21')
  expect(w.text()).toContain('暂停新派单')
  expect(w.text()).toContain('本次因数据延迟未派单')
  w.unmount()
})
