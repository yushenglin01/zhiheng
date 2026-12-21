import { test, expect } from './fixture'
test('飞书授权日历和文档，改动后重新预览，一次性确认', async ({ page }) => {
  const target = {
    alias: 'internal',
    name: '内网办公',
    network: 'feishu',
    native: { state: 'online', attempts: 2, last: new Date().toISOString() },
    calendars: ['公共日历'],
    documents: ['文档一', '文档二'],
    writable: ['文档一'],
  }
  const link = {
    id: 10,
    alias: 'internal',
    agentId: 1,
    skillId: 1,
    enabled: true,
    status: 'linked',
    boundAt: new Date().toISOString(),
  }
  await page.route('**/api/ai/channels', (route) =>
    route.fulfill({ json: { targets: [target], links: [link] } }),
  )
  let count = 0
  await page.route('**/api/ai/channels/10/feishu', (route) => {
    const p = route.request().postDataJSON()
    if (p.action === 'calendar')
      return route.fulfill({
        json: {
          items: [
            { summary: '业务评审', start_time: { date: '2026-07-03' }, end_time: { date: '2026-07-04' } },
          ],
        },
      })
    if (p.action === 'read')
      return route.fulfill({
        json: { title: p.name, revision_id: count + 1, content: count ? '更新的段落' : '原始段落' },
      })
    if (p.action === 'preview')
      return route.fulfill({
        json: {
          title: p.name,
          revision: p.revision,
          ticket: 'proof',
          text: p.text,
          expiresAt: new Date().toISOString(),
        },
      })
    expect(p).toEqual({
      action: 'append',
      name: '文档一',
      revision: 1,
      text: '更新的段落',
      ticket: 'proof',
      confirm: true,
    })
    count++
    return route.fulfill({ json: { ok: true } })
  })
  const btn = (name: string) => page.getByRole('button', { name, exact: true })
  await page.goto('/channels')
  await expect(page.getByText('重连 2 次')).toBeVisible()
  await btn('飞书工具').click()
  await btn('查询日程').click()
  await expect(page.getByText('业务评审')).toBeVisible()
  await btn('文档').click()
  await btn('读取文档').click()
  const text = page.getByLabel('追加到末尾')
  await text.fill('草稿')
  await btn('预览追加').click()
  await expect(btn('确认追加')).toBeVisible()
  await text.fill('更新的段落')
  await expect(btn('确认追加')).toHaveCount(0)
  expect(count).toBe(0)
  await btn('预览追加').click()
  await btn('确认追加').click()
  await expect(page.getByText('文档一 · 版本 2')).toBeVisible()
  expect(count).toBe(1)
  await page.setViewportSize({ width: 360, height: 800 })
  await page.getByLabel('授权文档').selectOption('文档二')
  await btn('读取文档').click()
  await expect(page.getByText('文档二 · 版本 2')).toBeVisible()
  await expect(text).toHaveCount(0)
  await expect(page.getByRole('dialog')).toBeInViewport()
})
