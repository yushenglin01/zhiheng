import { test, expect, vi, afterEach } from 'vitest'

afterEach(() => {
  vi.doUnmock('../../src/locale/en')
  vi.resetModules()
})
test('a slow dictionary cannot overwrite a newer locale choice', async () => {
  let resolve!: (module: { english: Record<string, string> }) => void
  const loaded = new Promise<{ english: Record<string, string> }>((done) => {
    resolve = done
  })
  vi.doMock('../../src/locale/en', () => loaded)
  const { setLanguage, language } = await import('../../src/appearance')
  const first = setLanguage('en', false)
  await setLanguage('zh-CN', false)
  resolve({ english: { 登录: 'Sign in' } })
  await first
  expect(language.value).toBe('zh-CN')
})
test('an unavailable language chunk keeps the current locale usable', async () => {
  vi.doMock('../../src/locale/en', () => {
    throw new Error('offline')
  })
  const { setLanguage, language, languageError } = await import('../../src/appearance')
  await setLanguage('en', false)
  expect(language.value).toBe('zh-CN')
  expect(languageError.value).toBe(true)
  await setLanguage('zh-CN', false)
  expect(languageError.value).toBe(false)
})
