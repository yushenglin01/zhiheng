import { test, expect } from './fixture'
import { chromium } from '@playwright/test'
test('独立应用窗口从快捷入口直接打开数字员工', async ({ baseURL }, info) => {
  const app = baseURL + '/agents'
  const context = await chromium.launchPersistentContext('', {
    executablePath: info.project.use.launchOptions?.executablePath,
    headless: true,
    args: [
      '--app=' + app,
      '--no-first-run',
      '--no-default-browser-check',
      '--disable-background-networking',
      '--disable-sync',
      '--disable-component-update',
      '--disable-breakpad',
      '--disable-extensions',
      '--disable-translate',
      '--window-size=1440,960',
      '--class=Zhiheng',
    ],
    locale: 'zh-CN',
    viewport: { width: 1440, height: 960 },
  })
  try {
    await expect.poll(() => context.pages().map((p) => p.url()), { timeout: 9000 }).toContain(app)
    const page = context.pages().find((p) => p.url() === app)!
    await expect(page.getByLabel('发给数字员工')).toBeVisible()
    await expect(page.getByRole('heading', { name: '经营分析师', exact: true })).toBeVisible()
    await expect(page).toHaveTitle(/数字员工/)
    await context.clearCookies()
    await page.evaluate(() => sessionStorage.setItem('zh-out', '1'))
    await page.reload()
    await page.getByRole('button', { name: /平台管理员/ }).click()
    await expect(page.getByLabel('发给数字员工')).toBeVisible()
    await expect(page).toHaveURL(app)
  } finally {
    await context.close()
  }
})
