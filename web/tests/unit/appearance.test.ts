import { afterEach, expect, test } from 'vitest'
import { ui, uiLabels, siteTitle } from '../../src/i18n'
import { language, setLanguage } from '../../src/appearance'
import { english } from '../../src/locale/en'
import { dateTime, fmt, questionPeriod } from '../../src/utils'

afterEach(() => {
  language.value = 'zh-CN'
})
test('translations preserve positional values and never translate the interpolated strings', async () => {
  const fields = (s: string) => s.match(/\{\d+\}/g)?.sort() ?? []
  for (const [key, value] of Object.entries(english)) {
    expect(fields(value), key).toEqual(fields(key))
    expect(value.length, key).toBeGreaterThan(0)
  }
  const labels = uiLabels({ view: '经营概览', export: '导出 CSV' })
  expect(labels.view).toBe('经营概览')
  await setLanguage('en', false)
  expect(labels.view).toBe('Overview')
  expect(Object.keys(labels)).toEqual(['view', 'export'])
  expect(siteTitle('经营概览')).toBe('经营概览')
  expect(siteTitle('知衡')).toBe('ZhiHeng')
  expect(ui('共 {0} 条', '经营概览{0}')).toBe('经营概览{0} records')
  expect(ui('toString')).toBe('toString')
})
test('dates and magnitudes keep the Shanghai business day and query vocabulary', async () => {
  const timestamp = '2024-02-29T16:01:00Z'
  expect(dateTime(timestamp)).toContain('2024-03-01')
  expect(fmt(-1250000, undefined, true)).toBe('-125万')
  const prompt = questionPeriod(7, '2024-03-01')
  await setLanguage('en', false)
  expect(dateTime(timestamp)).toContain('01 Mar 2024')
  expect(fmt(-1250000, undefined, true)).toBe('-1.3M')
  expect(fmt(5600, undefined, true)).toBe('5.6k')
  expect(fmt(5600)).toBe('5,600')
  expect(questionPeriod(7, '2024-03-01')).toBe(prompt)
})
