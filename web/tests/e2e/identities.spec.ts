import { test, expect } from './fixture'
test('企业身份源登录选项、绑定确认与解除', async ({ page }) => {
  await page.context().clearCookies()
  let demo = false
  await page.route('**/api/info', async (route) => {
    const resp = await route.fetch(),
      info = await resp.json()
    await route.fulfill({
      response: resp,
      json: {
        ...info,
        demo,
        oidc: true,
        providers: [
          { name: '企业身份', code: 'default', selfLink: false },
          { name: '员工中心', code: 'staff', selfLink: true },
        ],
      },
    })
  })
  await page.goto('/')
  await expect(page.getByRole('button', { name: '企业单点登录' })).toBeVisible()
  await expect(page.getByRole('button', { name: '员工中心登录' })).toBeVisible()
  demo = true
  await page.goto('/')
  await expect(page.locator('.nav-link').first()).toBeVisible()
  demo = false
  const state: {
    items: { id: number; code: string; createdAt: string }[]
    pending?: { code: string; subject: string; ticket: string }
  } = { items: [], pending: { code: 'staff', subject: 'internal-128', ticket: 'fixture' } }
  await page.route('**/api/sso/links', (route) => route.fulfill({ json: state }))
  await page.route('**/api/sso/link/confirm', async (route) => {
    const v = route.request().postDataJSON()
    if (v.confirm && v.ticket === 'fixture' && v.password === 'sample') {
      state.items.push({ id: 42, code: 'staff', createdAt: new Date().toISOString() })
      delete state.pending
    }
    await route.fulfill({ json: { ok: true } })
  })
  await page.route('**/api/sso/unlink', async (route) => {
    if (route.request().postDataJSON().id === 42) state.items = []
    await route.fulfill({ json: { ok: true } })
  })
  await page.goto('/?sso=confirm')
  const dlg = page.getByRole('dialog')
  await expect(dlg).toContainText('internal-128')
  const approve = dlg.getByRole('button', { name: '确认绑定' })
  await expect(approve).toBeDisabled()
  await dlg.getByLabel('本地账号密码').fill('sample')
  await dlg.getByLabel(/确认这是我的身份/).check()
  await approve.click()
  await dlg.getByRole('button', { name: '解除绑定' }).click()
  await expect(dlg.getByLabel('本地账号密码')).toHaveValue('')
  await dlg.getByLabel('本地账号密码').fill('sample')
  await dlg.getByLabel(/确认这是我的身份/).check()
  await dlg.getByRole('button', { name: '确认解除' }).click()
  await expect(dlg.getByText('前往员工中心验证')).toBeVisible()
})
