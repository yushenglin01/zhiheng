import { test, expect } from './fixture'
import { randomBytes } from 'node:crypto'
test('首次初始化表单与一次性引导，按模型连接状态继续', async ({ page }) => {
  const btn = (name: string) => page.getByRole('button', { name, exact: true })
  await page.goto('/')
  await expect(page.locator('.account-button')).toBeVisible()
  const session = await (await page.request.get('/api/me')).json()
  const info = await (await page.request.get('/api/info')).json()
  const old = randomBytes(10).toString('hex'),
    next = randomBytes(16).toString('hex')
  let saved = false,
    finished = false
  const state = { ready: true, published: 0, registered: 0, enabled: 0, reachable: 0, profiles: 0 }
  await page.route('**/api/info', (r) => r.fulfill({ json: { ...info, hasSession: true, demo: false } }))
  await page.route('**/api/me', (r) =>
    r.fulfill({ json: { ...session, setup: 'initialize', user: { ...session.user, mustChange: true } } }),
  )
  await page.route('**/api/login', (r) => r.fulfill({ json: { ...session, setup: 'guide' } }))
  await page.route('**/api/setup', async (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ json: state })
    const body = r.request().postDataJSON()
    saved = body.title === '企业试用' && body.name === '管理员甲' && body.old === old && body.new === next
    await r.fulfill({ json: { ok: true } })
  })
  await page.route('**/api/setup/probe', async (r) => {
    expect(r.request().postDataJSON()).toEqual({ confirm: true })
    state.reachable = 1
    await r.fulfill({ json: state })
  })
  await page.route('**/api/setup/finish', async (r) => {
    finished = true
    await r.fulfill({ json: { ok: true } })
  })
  await page.reload()
  await expect(page.getByRole('heading', { name: '初始化工作台' })).toBeVisible()
  await page.getByLabel('站点名称').fill('企业试用')
  await page.getByLabel('管理员显示名').fill('管理员甲')
  await page.getByLabel('初始口令', { exact: true }).fill(old)
  await page.getByLabel('新密码', { exact: true }).fill(next)
  await page.getByLabel('再次输入新密码').fill(old)
  await btn('保存并重新登录').click()
  await expect(page.getByRole('alert')).toContainText('不一致')
  expect(saved).toBe(false)
  await page.getByLabel('再次输入新密码').fill(next)
  await btn('保存并重新登录').click()
  await expect(page.getByRole('heading', { name: '登录数据工作台' })).toBeVisible()
  expect(saved).toBe(true)
  await page.locator('input[autocomplete=current-password]').fill(next)
  await page.locator('button[type=submit],form button.primary').first().click()
  const box = page.getByRole('dialog', { name: '配置引导' })
  await expect(box).toContainText('尚未登记内网模型')
  state.registered = 1
  await btn('刷新检查').click()
  await expect(box).toContainText('尚未启用模型服务')
  state.enabled = 1
  await btn('刷新检查').click()
  await btn('重新探测').click()
  await btn('确认探测').click()
  await expect(box).toContainText('1 / 1 个模型端点可达')
  await expect(btn('添加模型')).toBeVisible()
  state.profiles = 1
  state.published = 1
  await btn('刷新检查').click()
  await expect(btn('测试模型')).toBeVisible()
  await expect(box.getByRole('button', { name: '开始问数' })).toBeVisible()
  await btn('不再提醒').click()
  await expect(box).not.toBeVisible()
  expect(finished).toBe(true)
})
test('演示工作台可手动查看配置状态，不能重复初始化', async ({ page }) => {
  await page.goto('/')
  await page.locator('.account-button').click()
  await page.getByRole('button', { name: '配置引导' }).click()
  const dialog = page.getByRole('dialog', { name: '配置引导' })
  await expect(dialog).toContainText('管理员与授权')
  await expect(dialog.getByRole('button', { name: '不再提醒' })).toHaveCount(0)
  await dialog.getByRole('button', { name: '管理角色' }).click()
  await expect(page).toHaveURL(/\/roles$/)
})
