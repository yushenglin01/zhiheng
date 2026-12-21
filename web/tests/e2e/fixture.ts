import { test as base, expect, type Page, type BrowserContext } from '@playwright/test'
import { mkdirSync } from 'node:fs'
// Keep each page in a fresh browser context. Reuse only the authenticated
// demo administrator's session cookie in this worker, never a user's browser
// storage or a disk file. Login, logout and account switching remain real.
let adminSession: { origin: string; cookies: Awaited<ReturnType<BrowserContext['cookies']>> } | undefined
// A module-level beforeEach would register only on the first spec importing this module.
const test = base.extend<{ demoChecks: void }>({
  demoChecks: [
    async ({ page, request, baseURL }, use, info) => {
      const failures: string[] = []
      const state = await request.get('/api/info')
      expect((await state.json()).demo, 'Refusing to run against production').toBe(true)
      if (adminSession && adminSession.origin === baseURL) {
        await page.context().addCookies(adminSession.cookies)
        const me = await page.request.get('/api/me')
        if (me.status() === 401) {
          await page.context().clearCookies()
          adminSession = undefined
        } else {
          expect(me.status()).toBe(200)
          expect((await me.json()).user.login).toBe('admin')
        }
      }
      await page.route('**/*', async (route) => {
        const url = new URL(route.request().url())
        if (url.origin !== baseURL && url.protocol !== 'blob:' && url.protocol !== 'data:') {
          failures.push('External request ' + url.origin)
          await route.abort()
          return
        }
        await route.continue()
      })
      page.on('pageerror', (err) => failures.push(err.message))
      page.on('response', (response) => {
        if (response.status() >= 400 && new URL(response.url()).pathname !== '/api/me')
          failures.push(new URL(response.url()).pathname + ' ' + response.status())
      })

      await use()
      expect(failures).toEqual([])
      if (!baseURL || page.isClosed() || info.status !== 'passed') return
      const cookies = (await page.context().cookies(baseURL)).filter(
        (c) => c.name === 'zh_session' && c.httpOnly,
      )
      if (cookies.length !== 1) return
      const me = await page.request.get('/api/me')
      if (me.ok() && (await me.json()).user.login === 'admin') adminSession = { origin: baseURL, cookies }
    },
    { auto: true },
  ],
})
export async function picture(page: Page, file: string) {
  if (!process.env.ZH_SCREENSHOTS) return
  mkdirSync('../artifacts', { recursive: true })
  await page.screenshot({
    path: '../artifacts/' + file + '.png',
    animations: 'disabled',
    fullPage: !['mobile', 'ask', 'report', 'postgres'].includes(file),
  })
}

export { test, expect, type Page }
