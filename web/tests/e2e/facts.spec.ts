import { test, expect } from './fixture'
test('长期记忆冲突并排核对，修改后须确认，移动端无横向滚动', async ({ page }) => {
  await page.route('**/ai/agents', async (route) => {
    const response = await route.fetch()
    const result = await response.json()
    const employee = result.items[0]
    employee.memory = true
    employee.skills[0].kind = 'chat'
    employee.kind = 'chat'
    await route.fulfill({ response, json: result })
  })
  const base = {
    file: '差旅',
    label: '报销周期',
    section: '规则',
    layer: 'fact',
    revision: 1,
    confidence: 70,
    createdAt: '2026-05-01T00:00:00Z',
  }
  const current = { ...base, id: 1, body: '按周', state: 'active' }
  const proposed = { ...base, id: 2, body: '按月', state: 'proposed', priorId: 1 }
  let body = ''
  await page.route(/\/ai\/agents\/\d+\/facts\?/, async (route) => {
    if (route.request().method() === 'POST') {
      const p = route.request().postDataJSON()
      if (p.id === 2 && p.action === 'accept') body = p.value.body
      return route.fulfill({ json: { ok: true } })
    }
    await route.fulfill({
      json: {
        items: body ? [{ ...current, body }] : [current, proposed],
        copies: 0,
        ready: true,
        options: { revision: 0, recall: false, daily: false, backend: '' },
        unavailable: [],
        backends: [],
      },
    })
  })
  await page.goto('/agents')
  await page.getByRole('button', { name: '个人记忆', exact: true }).click()
  await page.getByRole('button', { name: '长期记忆', exact: true }).click()
  const d = page.getByRole('dialog', { name: '个人记忆' })
  await expect(d).toContainText('已有内容 · 按周')
  await expect(d.getByLabel('在普通文本对话中按问题自动召回')).not.toBeChecked()
  await page.setViewportSize({ width: 390, height: 844 })
  expect(await d.evaluate((n) => n.scrollWidth <= n.clientWidth + 2)).toBe(true)
  await d.getByLabel('候选内容').fill('每月复核一次')
  await d.getByRole('button', { name: '替换原值' }).click()
  expect(body).toBe('')
  await page.getByRole('button', { name: '确认记忆', exact: true }).last().click()
  await expect(d).toContainText('每月复核一次')
  await expect(d.getByLabel('候选内容')).toHaveCount(0)
})
