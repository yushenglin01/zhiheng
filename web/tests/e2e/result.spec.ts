import { test, expect } from './fixture'
test('聊天工具的结构化内容只渲染受支持字段，保留 JSON', async ({ page }) => {
  let payload: unknown
  await page.route(/\/ai\/runs\/\d+$/, async (route) => {
    const response = await route.fetch()
    const data = await response.json()
    if (data.answer) data.answer = { text: '工具完成', structured: payload }
    await route.fulfill({ response, json: data })
  })
  await page.goto('/agents')
  const submit = async (value: unknown) => {
    payload = value
    await page.getByLabel('发给数字员工').fill('昨天投放消耗')
    await page.getByRole('button', { name: '发送问题', exact: true }).click()
    const block = page.locator('.turn').last().locator('.tool-result')
    await expect(block).toBeVisible()
    return block
  }
  let c = await submit({ type: 'table', columns: ['商品', '库存'], rows: [['礼盒', 0]] })
  await expect(c.locator('td')).toHaveText(['礼盒', '0'])
  c = await submit({
    type: 'chart',
    data: [
      { name: '退货', value: -2 },
      { name: '销售', value: 8 },
    ],
  })
  await expect(c.locator('.bar')).toHaveCount(2)
  expect(await c.locator('.negative').evaluate((n) => n.getBoundingClientRect().width)).toBeGreaterThan(0)
  await page.setViewportSize({ width: 390, height: 820 })
  c = await submit({
    type: 'product',
    name: '<img src=x>',
    price: 0,
    unit: '元',
    image: 'https://invalid.example/x',
  })
  await expect(c.locator('.products')).toContainText('<img src=x>')
  await expect(c.locator('.products img, .products a')).toHaveCount(0)
  await c.getByText('查看原始 JSON').click()
  await expect(c.locator('pre')).toContainText('invalid.example')
  c = await submit({ type: 'arbitrary', value: '<b>未知</b>' })
  await expect(c.locator('pre')).toBeVisible()
  await expect(c.locator('pre b')).toHaveCount(0)
})
