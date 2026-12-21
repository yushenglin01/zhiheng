import { test, expect } from './fixture'
test('内网服务未登记时的可操作指引', async ({ page }) => {
  for (const [path, name] of [
    ['/models', '模型服务接入'],
    ['/tools', '工具与运行时接入'],
  ]) {
    await page.goto(path)
    await page.getByRole('button', { name, exact: true }).click()
    const d = page.getByRole('dialog', { name })
    await expect(d).toContainText('仅可接入运维批准的内网端点')
    await expect(d).toContainText('尚未登记可用端点')
    await d.getByRole('button', { name: '完成' }).click()
  }
})
test('服务配置界面可以选择已登记的版本和较低的文件权限', async ({ page }) => {
  const choice = {
    kind: 'extension',
    alias: 'assistant_test',
    version: '1',
    trust: 'copy',
    timeout: 30,
    active: false,
    discovery: 'auto',
  }
  const versions = ['1', '2'].map((version) => ({
    info: {
      name: '预算检查',
      runtime: 'WASI',
      protocol: 'acp',
      version,
      readFiles: true,
      writeFiles: version === '1',
    },
    timeout: 30,
    digest: 'a'.repeat(64),
  }))
  let saved: unknown
  await page.route('**/ai/services', async (route) => {
    if (route.request().method() === 'PUT') {
      saved = route.request().postDataJSON()
      return route.fulfill({ json: { revision: 2 } })
    }
    return route.fulfill({
      json: { revision: 1, items: [{ protocol: 'acp', choice, versions }], history: [] },
    })
  })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/tools')
  await page.getByRole('button', { name: '工具与运行时接入', exact: true }).click()
  const d = page.getByRole('dialog').first()
  await d.getByLabel('已批准版本').selectOption('2')
  await expect(d.getByLabel('文件权限')).toHaveValue('text')
  await d.getByLabel('文件权限').selectOption('read')
  await d.getByLabel('启用服务').check()
  await d.getByRole('button', { name: '接入服务', exact: true }).click()
  await page.getByRole('button', { name: '应用服务设置', exact: true }).last().click()
  await expect
    .poll(() => saved)
    .toMatchObject({ revision: 1, choice: { ...choice, version: '2', trust: 'read', active: true } })
  expect(await d.evaluate((n) => n.scrollWidth <= n.clientWidth + 2)).toBeTruthy()
})
test('技能菜单只选择，不直接发起任务', async ({ page }) => {
  await page.goto('/agents')
  const input = page.getByLabel('发给数字员工')
  await input.fill('/skill 知识助理')
  const menu = page.getByRole('group', { name: '技能菜单' })
  await expect(menu.getByText(/知识助理/).first()).toBeVisible()
  await input.press('Enter')
  await expect(page.locator('.turn')).toHaveCount(0)
  await menu.getByRole('button').first().click()
  await expect(page.getByRole('heading', { name: '知识助理', exact: true })).toBeVisible()
  await expect(input).toHaveValue('')
  await page.getByLabel('查找技能', { exact: true }).click()
  await expect(menu).toBeVisible()
})
