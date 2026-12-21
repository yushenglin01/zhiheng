import { it, expect } from 'vitest'
import { draftEmployee, draftTeam } from '../../src/staffing'
import type { Options, EmployeeView } from '../../src/ai'
const opts: Options = {
  defaults: { revision: 1, skills: [], modelId: 1, knowledge: 'all' },
  models: [{ id: 1, name: '内置', chat: false, extract: true }],
  skills: [
    { id: 4, name: '问数', kind: 'data' },
    { id: 3, name: '知识检索', kind: 'knowledge' },
    { id: 8, name: '写作', kind: 'chat' },
    { id: 6, name: '工单查询', kind: 'tool' },
  ],
}
it('按可见技能、授权来源和模型能力生成待确认配置', () => {
  const { draft: d, info } = draftEmployee('统计渠道消耗，查阅政策，撰写简报', opts, [
    { id: 47, name: '渠道消耗' },
  ])
  expect([d.skillId, d.sourceId, d.bindings.knowledge, ...d.extraSkills]).toEqual([4, 47, 'local', 3])
  expect(info).toContain('缺少兼容模型')
  expect(draftEmployee('工单查询', opts, []).draft.requiresReview).toBe(true)
  expect(() => draftEmployee('执行工具', opts, [])).toThrow()
})
it('排除已占席员工且不默认分配工具', () => {
  const list = ['data', 'data', 'knowledge', 'tool'].map((kind, n) => ({
    id: n + 1,
    name: '员工' + n,
    active: true,
    skills: [{ kind, available: true, skill: '能力' + n, skillId: n + 6 }],
  })) as EmployeeView[]
  expect(draftTeam('查制度并分析数据', list, [1]).draft.members.map((x) => x.agentId)).toEqual([3, 2])
  expect(() => draftTeam('查制度', list, [1, 2])).toThrow()
})
