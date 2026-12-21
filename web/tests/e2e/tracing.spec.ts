import { test, expect } from './fixture'
test('内网追踪必须连接测试及人工确认，停用后需重新核验', async ({ page }) => {
  const btn = (name: string) => page.getByRole('button', { name, exact: true })
  await page.goto('/runtime')
  await btn('内网追踪').click()
  await expect(page.getByText(/请运维在服务配置中登记内网 Langfuse/)).toBeVisible()
  const policy = { enabled: false, samplePercent: 100, revision: 1, checkedAt: '' }
  const changes: object[] = []
  await page.route('**/api/ai/tracing', async (route) => {
    if (route.request().method() === 'PUT') {
      const body = route.request().postDataJSON()
      changes.push(body)
      policy.enabled = body.enabled
      policy.revision++
      if (!policy.enabled) policy.checkedAt = ''
    }
    await route.fulfill({ json: { available: true, policy, stats: { sent: 0, retry: 0, failed: 0 } } })
  })
  await page.route('**/api/ai/tracing/test', async (route) => {
    expect(route.request().postDataJSON()).toEqual({ confirm: true, revision: 1 })
    policy.checkedAt = new Date().toISOString()
    policy.revision++
    await route.fulfill({ json: { ok: true } })
  })
  await btn('刷新统计').click()
  const consent = page.getByRole('checkbox', { name: /已核对目标/ })
  await expect(btn('启用上报')).toBeDisabled()
  await consent.check()
  await expect(btn('启用上报')).toBeDisabled()
  await btn('测试连接').click()
  await btn('确认测试').click()
  await expect(page.getByText(/上次通过/)).toBeVisible()
  await expect(consent).not.toBeChecked()
  await expect(btn('启用上报')).toBeDisabled()
  await consent.check()
  await btn('启用上报').click()
  await btn('停止上报').click()
  await expect(btn('启用上报')).toBeDisabled()
  expect(changes).toEqual([
    { revision: 2, enabled: true, samplePercent: 100, confirm: true },
    { revision: 3, enabled: false, samplePercent: 100, confirm: false },
  ])
})
