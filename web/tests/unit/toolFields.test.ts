import { describe, it, expect } from 'vitest'
import { toolArguments } from '../../src/toolFields'
describe('只读工具字段', () => {
  it('保留布尔值、结构化参数且不发送未登记字段', () => {
    expect(
      toolArguments(
        { count: { type: 'integer', minimum: 0 }, enabled: { type: 'boolean' }, args: { type: 'array' } },
        { count: '0', enabled: 'false', args: '[{"p":true}]', actor: 'root' },
      ),
    ).toEqual({ count: 0, enabled: false, args: [{ p: true }] })
  })
  it('拦截缺项、无效 JSON 和小数', () => {
    expect(() => toolArguments({ name: { type: 'string', required: true } })).toThrow()
    expect(() => toolArguments({ name: { type: 'integer' } }, { name: '1.8' })).toThrow()
    expect(() => toolArguments({ name: { type: 'object' } }, { name: '{{' })).toThrow()
  })
})
