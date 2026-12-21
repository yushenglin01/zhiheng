import { test, expect, picture, type Page } from './fixture'

async function edge(page: Page) {
  return page.evaluate(() => {
    if (document.documentElement.scrollWidth <= innerWidth + 1) return ''
    return (
      Array.from(document.querySelectorAll<HTMLElement>('.page *'))
        .filter(
          (el) => el.getBoundingClientRect().right > innerWidth + 1 && !el.closest('.scroll, .tabs, .tokens'),
        )
        .slice(0, 5)
        .map((el) => el.tagName + '.' + el.className)
        .join(' ') +
      ' overflow=' +
      document.documentElement.scrollWidth
    )
  })
}

const primary = {
  '': 'main .kpis',
  ask: '.welcome',
  explore: 'main tbody',
  cards: '.start, .board',
  reports: '.tabs',
  knowledge: 'main h2',
  tasks: 'main tbody',
  sources: 'main tbody',
  metrics: 'fieldset',
  people: 'main tbody',
  operations: 'main h2',
  audit: 'main tbody',
}
test('授权目录全部入口在桌面、平板与手机宽度内，表格可独立滚动', async ({ page }) => {
  test.setTimeout(120000)
  await page.goto('/')
  await expect(page.locator('main .kpis')).toBeVisible()
  const issues: string[] = []
  const access = (await (await page.request.get('/api/access')).json()) as { pages: { path: string }[] }
  const routes = Object.fromEntries(access.pages.map((p) => [p.path.slice(1), 'main h1, main .page']))
  const entries = { ...routes, ...primary }
  expect(Object.keys(routes)).toHaveLength(37)
  expect(Object.keys(entries)).toHaveLength(access.pages.length)
  for (const [view, selector] of Object.entries(entries)) {
    await page.goto('/' + view)
    await expect(page.locator(selector).first()).toBeVisible()
    await expect(page).toHaveTitle(/知衡/)
    await expect(page.locator('.sidebar nav a.active')).toHaveAttribute('href', '/' + view)
    for (const w of [1440, 1024, 768, 390, 360, 320]) {
      await page.setViewportSize({ width: w, height: w < 600 ? 844 : 960 })
      // Let size observers settle, including the SVG chart.
      await page.evaluate(
        () =>
          new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve(true)))),
      )
      const issue = await edge(page)
      if (issue) issues.push(view + ' ' + w + ' ' + issue)
      if (
        view &&
        w === 1440 &&
        ['ask', 'explore', 'operations', 'metrics', 'sources', 'knowledge', 'reports'].includes(view)
      )
        await picture(page, 'page-' + view)
    }
  }
  expect(issues).toEqual([])
})

test('概览切换游戏、渠道和比率，明细与图表一致', async ({ page }) => {
  await page.goto('/')
  await expect(page.locator('.ring')).toBeVisible()
  await expect(page.locator('.labels .rank-row')).toHaveCount(5)
  const before = await page.locator('.kpi-value').first().innerText()
  const rows = page.locator('.detail tbody tr')
  await page.getByRole('button', { name: '按游戏' }).click()
  await expect(rows).toHaveCount(3)
  await expect(page.locator('.labels .rank-row')).toHaveCount(3)
  await expect(page.locator('.detail tfoot td').nth(1)).toHaveText(before)
  const highest = page.locator('.labels .rank-row').first()
  await highest.focus()
  await expect(page.locator('.ring strong')).toHaveText(await highest.locator('b').innerText())
  await page.getByLabel('排名指标').selectOption('roi')
  await expect(page.locator('.ring')).toHaveCount(0)
  await expect(page.locator('h2', { hasText: '游戏排行' })).toBeVisible()
  await expect(page.locator('.rank-row').first()).toContainText('%')
  await page.getByRole('button', { name: '按渠道' }).click()
  await expect(rows).toHaveCount(5)
  await page.locator('.chart').focus()
  await page.keyboard.press('ArrowLeft')
  await expect(page.locator('.chart .tip')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.locator('.chart .tip')).not.toBeVisible()
})

test('手机连续追问后输入框可操作，结果与操作栏可独立浏览', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/ask')
  const prompt = page.getByLabel('输入问题')
  for (const [i, q] of ['近7天各渠道投放消耗与充值收入', '按游戏呢'].entries()) {
    await prompt.fill(q)
    await page.getByRole('button', { name: '发送', exact: true }).click()
    await expect(page.locator('.turn')).toHaveCount(i + 1)
    await expect(page.locator('.turn').last().locator('tbody tr')).toHaveCount(i ? 3 : 5)
    await expect(prompt).toBeInViewport({ ratio: 1 })
    await expect(page.getByRole('heading', { level: 1 })).toBeInViewport()
    expect(await edge(page)).toBe('')
  }
  await page.getByRole('button', { name: '指标', exact: true }).click()
  await page.getByRole('button', { name: '投放 ROI', exact: true }).click()
  await expect(prompt).toHaveValue('投放 ROI')
  await expect(prompt).toBeInViewport({ ratio: 1 })
  await page.getByRole('button', { name: '指标', exact: true }).click()
  await page.locator('.turn').last().locator('footer').scrollIntoViewIfNeeded()
  await expect(page.locator('.turn').last().locator('footer')).toBeInViewport({ ratio: 0.98 })
  await picture(page, 'ask-mobile')
})
