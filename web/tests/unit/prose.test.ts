import { describe, it, expect } from 'vitest'
import { blank, type Report } from '../../src/content'
import { bestDraft, changed, applyDesign, type Design } from '../../src/prose'
const d: Design = { name: '期刊', theme: 'pine', layout: 'bulletin', sections: ['进度', '安排'] }
describe('校对编辑', () => {
  it('保留所有事实段落与插图位置', () => {
    const s = { ...blank(), body: '甲\n乙\n丙', images: [{ id: 1, after: 2, alt: '配图' }] }
    expect(applyDesign(s, d, true)).toMatchObject({
      body: '## 进度\n甲\n乙\n## 安排\n丙',
      images: [{ id: 1, after: 3, alt: '配图' }],
    })
    expect(applyDesign(s, d, false)).toMatchObject({ body: s.body, images: s.images })
    expect(s.images[0].after).toBe(2)
  })
  it('分数相同、丢失数字和新增拦截项时保留较早稿件', () => {
    const base = { body: '增加1.5%', report: { score: 82, blocks: [] } as unknown as Report, warning: '' }
    const next = {
      body: '增加2%',
      report: { score: 95, blocks: [] } as unknown as Report,
      warning: changed(base.body, '增加2%'),
    }
    expect(bestDraft([base, next])).toBe(base)
    expect(bestDraft([base, { ...next, warning: '', report: { ...next.report, blocks: ['拦截'] } }])).toBe(
      base,
    )
    expect(bestDraft([base, { ...base, body: '1.5% 增加' }])).toBe(base)
    expect(bestDraft([base, { ...next, warning: '', body: '增长1.5%' }]).report.score).toBe(95)
  })
})
