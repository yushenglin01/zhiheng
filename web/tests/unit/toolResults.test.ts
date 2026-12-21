import { describe, it, expect } from 'vitest'
import { parseToolResult } from '../../src/toolResults'
describe('工具结构化结果', () => {
  it('按字段顺序映射，保留零、假与空值', () => {
    expect(
      parseToolResult({
        type: 'table',
        columns: [{ key: 'n', label: '数量' }, 'active', 'remark'],
        rows: [{ n: 0, active: false }],
      }),
    ).toMatchObject({ columns: ['数量', 'active', 'remark'], rows: [[0, false, null]] })
  })
  it('明确零点，保留正负值', () => {
    expect(
      parseToolResult({
        type: 'chart',
        data: [
          { label: '退货', value: -3 },
          { label: '销售', value: 7 },
        ],
      }),
    ).toMatchObject({ min: -3, max: 7 })
  })
  it('卡片忽略外部资源与行为，异常数据只显示 JSON', () => {
    expect(
      parseToolResult({
        type: 'product',
        name: '套装',
        image: 'https://invalid.example/x',
        price: 0,
        action: 'open',
      }),
    ).toEqual({ type: 'products', title: '工具结果', items: [{ name: '套装', price: 0 }] })
    for (const x of [
      { type: 'chart', data: [{ label: 'A', value: Infinity }] },
      { rows: [{ a: {} }] },
      { type: 'table', columns: ['__proto__'], rows: [[1]] },
      { type: 'html', html: '<img/>' },
      { type: 'products', items: Array(1000) },
    ])
      expect(parseToolResult(x)).toBeUndefined()
  })
})
