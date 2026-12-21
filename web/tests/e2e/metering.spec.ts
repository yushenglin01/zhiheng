import { test, expect, picture } from './fixture'
test('本人事件回放与导出不会重复执行，成本提取仅统计授权范围', async ({ page }) => {
  let sent = 0
  page.on('request', (req) => {
    if (req.method() === 'POST' && req.url().endsWith('/run')) sent++
  })
  await page.goto('/agents')
  await page.getByLabel('发给数字员工').fill('昨天投放消耗')
  await page.getByLabel('发送问题').click()
  await page.getByRole('button', { name: '运行回放', exact: true }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('校验身份与执行权限')
  await expect(dialog).toContainText('正在按权限查询 Rill')
  await expect(dialog).not.toContainText('昨天投放消耗')
  await page.getByLabel('播放轨迹').click()
  await expect(page.getByLabel('运行步骤')).toHaveValue('1')
  await picture(page, 'run-replay')
  const downloading = page.waitForEvent('download')
  await page.getByText('导出轨迹', { exact: true }).click()
  const file = await downloading
  expect(file.suggestedFilename()).toMatch(/运行轨迹-\d+\.json/)
  expect(sent).toBe(1)
  await page.getByRole('button', { name: '完成', exact: true }).click()
  await page.goto('/runtime')
  await page.getByText('回放', { exact: true }).first().click()
  await expect(dialog).toContainText('已接收请求')
  await page.getByRole('button', { name: '完成', exact: true }).click()
  await page.getByRole('button', { name: '成本报表' }).click()
  await expect(dialog).toContainText('按北京时间')
  await page.setViewportSize({ width: 390, height: 844 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(true)
})
