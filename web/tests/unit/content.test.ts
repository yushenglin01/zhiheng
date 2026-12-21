import { test, expect } from 'vitest'
import { blank, calendar, day, lines, moveMonth, words, type Detail } from '../../src/content'
import { htmlArticle } from '../../src/contentExport'

test('calendar follows Beijing time through leap day and year change', () => {
  expect(day('2028-02-28T16:00:00Z')).toBe('2028-02-29')
  expect(day('2026-12-31T16:00:00Z')).toBe('2027-01-01')
  expect(calendar('2028-02').at(-1)).toBe(29)
  expect(calendar('2026-02').slice(0, 7)).toEqual([0, 0, 0, 0, 0, 0, 1])
  expect(moveMonth('2026-12', 1)).toBe('2027-01')
  expect(moveMonth('2026-01', -1)).toBe('2025-12')
  expect(lines(' \n 一\r\n\n二 ')).toEqual(['一', '二'])
  expect(words(' 华东、 华北， 华南,\n运营')).toEqual(['华东', '华北', '华南', '运营'])
})

test('exported HTML keeps headings and local images but treats all user text as plain text', () => {
  const d = {
    spec: {
      ...blank(),
      title: '</title><script>标题</script>',
      body: '## 简报\n<img src=x onerror="run()">',
      summary: '<style>body{}</style>',
      tags: ['<a>'],
      images: [{ id: 5, after: 1, alt: '" onerror="run()' }],
    },
    images: [{ id: 5, body: 'YQ==', width: 1, height: 1 }],
    sources: [{ id: 1, title: '<iframe>', revision: 3 }],
  } as Detail
  const html = htmlArticle(d)
  const parsed = new DOMParser().parseFromString(html, 'text/html')
  expect(parsed.querySelector('h2')?.textContent).toBe('简报')
  expect(parsed.querySelector('h2 + figure img')?.getAttribute('alt')).toBe(d.spec.images[0].alt)
  expect(parsed.querySelectorAll('img')).toHaveLength(1)
  expect(parsed.querySelector('script,style,a,iframe,[onerror]')).toBeNull()
  expect(parsed.querySelector('footer')?.textContent).toContain('《<iframe>》 v3')
  expect(parsed.querySelector('meta[http-equiv]')?.getAttribute('content')).toContain("default-src 'none'")
  expect(() => htmlArticle({ ...d, images: [] })).toThrow('配图缺失')
})
