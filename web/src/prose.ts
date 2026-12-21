import { lines, type Story, type Report } from './content'
export interface Design {
  name: string
  theme: Story['theme']
  layout: Story['layout']
  sections: string[]
}
export interface SavedDesign {
  id: number
  revision: number
  design: Design
}
// Insert section headings, keeping paragraphs in order and illustrations
// anchored to the original paragraph. Do not guess where existing headings go.
export function applyDesign(spec: Story, d: Design, insert: boolean): Story {
  const result = { ...spec, theme: d.theme, layout: d.layout }
  if (!insert || !d.sections.length) return result
  const rows = lines(spec.body),
    body: string[] = [],
    mapping = new Map<number, number>([[0, 0]])
  let k = 0
  d.sections.forEach((name, i) => {
    const end = Math.ceil((rows.length * (i + 1)) / d.sections.length)
    let first = true
    if (d.layout !== 'cards') body.push('## ' + name)
    else if (k === end) body.push(name)
    while (k < end) {
      body.push((d.layout === 'cards' && first ? name + ' · ' : '') + rows[k++])
      mapping.set(k, body.length)
      first = false
    }
  })
  return {
    ...result,
    images: spec.images.map((x) => ({ ...x, after: mapping.get(x.after) ?? x.after })),
    body: body.join('\n'),
  }
}
export type Attempt = { body: string; report: Report; warning: string }
export function changed(original: string, candidate: string) {
  const numbers = (s: string) =>
    s
      .normalize('NFKC')
      .match(/[+-]?\d+(?:[.,:]\d+)*%?/g)
      ?.sort()
      .join(';') || ''
  if (numbers(original) !== numbers(candidate)) return '数字有变化，请对照原文复核。'
  if (original.length > 100 && candidate.length < original.length * 0.55)
    return '篇幅缩短近半，请检查是否遗漏事实。'
  return ''
}
export function bestDraft(items: Attempt[]) {
  return items.reduce((a, b) =>
    !b.warning &&
    (b.report.blocks.length < a.report.blocks.length ||
      (b.report.blocks.length === a.report.blocks.length && b.report.score > a.report.score))
      ? b
      : a,
  )
}
