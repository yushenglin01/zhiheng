import { it, expect } from 'vitest'
import { levels, weekly, addReview, downstream, clean, cadence } from '../../src/workflow'
it('并行分层和后置审批，编辑副本不改变原方案', () => {
  const spec = weekly([], [])
  const copy = clean(spec)
  addReview(copy, true)
  const layout = levels(copy.nodes)
  expect(layout.invalid).toBe(false)
  expect(layout.rows.map((r) => r.length)).toEqual([2, 1, 1, 1])
  expect(spec.nodes).toHaveLength(3)
  expect(downstream(copy.nodes, 'data').size).toBe(4)
  expect(cadence({ kind: 'weekly', weekday: 7, at: '08:30' })).toBe('每周日 08:30')
})
it('失效连接和循环均可被检测且不会挂起编辑器', () => {
  const spec = weekly([], [])
  spec.nodes[0].needs = ['report']
  expect(levels(spec.nodes).invalid).toBe(true)
  expect(downstream(spec.nodes, 'data').size).toBe(2)
  spec.nodes[0].needs = ['stale']
  expect(levels(spec.nodes).invalid).toBe(true)
})
