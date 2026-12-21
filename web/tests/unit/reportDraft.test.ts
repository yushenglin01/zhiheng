import { describe, it, expect } from 'vitest'
import { reportDraft } from '../../src/reportDraft'
import type { Source } from '../../src/types'
import type { EmployeeView } from '../../src/ai'
const src = {
  id: 7,
  currentId: 3,
  spec: {
    dimensions: [{ name: '渠道' }, { name: '部门' }],
    metrics: [
      { name: '投放消耗', key: 'spend' },
      { name: '新增用户', key: 'users' },
    ],
  },
} as Source
const employees = [
  {
    id: 4,
    skills: [
      { skillId: 3, kind: 'data', run: true, sources: [7] },
      { skillId: 5, kind: 'knowledge', run: true, sources: [] },
    ],
  },
] as EmployeeView[]
describe('工作流草稿', () => {
  it('按已授权资源构造多步骤，不根据姓名或文本直接填写收件人', () => {
    const d = reportDraft('每周一上午九点按部门统计上周投放消耗并附口径，发给张三', src, employees)
    expect(d.schedule).toEqual({ kind: 'weekly', at: '09:00', weekday: 1 })
    expect(d.nodes.map((n) => n.kind)).toEqual(['agent', 'agent', 'merge', 'approval', 'delivery'])
    expect(d.nodes[0]).toMatchObject({ sourceId: 7, question: '上周按部门查看投放消耗' })
    expect(d.recipients).toHaveLength(0)
  })
  it('支持多指标、每日和手动执行', () => {
    const d = reportDraft('每天18:05统计昨天投放消耗和新增用户', src, employees)
    expect(d.schedule?.at).toBe('18:05')
    expect(d.nodes.at(-1)?.needs).toEqual(['data_1', 'data_2'])
    expect(reportDraft('昨日新增用户', src, employees).schedule).toBeUndefined()
  })
  it('不扩展未授权资源，拒绝不明确的范围', () => {
    const weekly = reportDraft('每周一汇总上周投放并附指标口径', src, employees)
    expect(weekly.nodes.map((n) => n.kind)).toEqual(['agent', 'agent', 'merge'])
    expect(weekly.nodes[0].question).toContain('上周查看投放消耗')
    expect(() => reportDraft('每天只看华东投放消耗', src, employees)).toThrow()
    expect(() => reportDraft('每天统计机密', src, employees)).toThrow()
    expect(() => reportDraft('投放消耗', { ...src, id: 8 }, employees)).toThrow()
    for (const q of [
      '每周查看投放消耗',
      '每周日27:00查看投放消耗',
      '上周和本周投放消耗',
      '按渠道和部门看投放消耗',
      '按秘密维度看新增用户',
    ])
      expect(() => reportDraft(q, src, employees)).toThrow()
  })
})
