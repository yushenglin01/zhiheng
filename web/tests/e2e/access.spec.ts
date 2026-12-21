import { test, expect, type Page, picture } from './fixture'
import { randomBytes } from 'node:crypto'
const button = (p: Page, name: string) => p.getByRole('button', { name, exact: true })
const token = () => randomBytes(4).toString('hex')

test('建立部门、岗位、最小角色，分配并以新用户实际登录', async ({ page }) => {
  const k = token()
  const name = '广告分析' + k,
    position = '专员' + k,
    department = '渠道' + k,
    login = 'u' + k
  const first = randomBytes(12).toString('hex'),
    changed = randomBytes(12).toString('hex')
  await page.goto('/departments')
  await button(page, '新增部门').click()
  await page.getByLabel('部门名称').fill(department)
  await button(page, '保存部门').click()
  await expect(page.getByRole('row').filter({ hasText: department })).toBeVisible()
  await page.goto('/positions')
  await button(page, '新增岗位').click()
  await page.getByLabel('岗位名称').fill(position)
  await page.getByLabel('岗位编码').fill('p' + k)
  await button(page, '保存岗位').click()
  await expect(page.getByRole('row').filter({ hasText: position })).toBeVisible()
  await page.goto('/roles')
  await button(page, '新建角色').click()
  await page.getByLabel('角色名称').fill(name)
  await page.getByLabel('角色编码').fill('analyst_' + k)
  await button(page, '菜单与操作').click()
  await page.getByRole('checkbox', { name: '导出 CSV', exact: true }).check()
  await expect(page.getByRole('checkbox', { name: '数据探索', exact: true })).toBeChecked()
  await page.getByRole('checkbox', { name: '导出 CSV', exact: true }).uncheck()
  await button(page, '数据范围').click()
  await page.getByLabel('行级数据范围').selectOption('selected')
  await page.getByRole('checkbox', { name: '华东运营', exact: true }).check()
  await page.getByLabel('数据源授权').selectOption('selected')
  await page.getByRole('checkbox', { name: '游戏投放明细', exact: true }).check()
  await button(page, '保存角色').click()
  await expect(page.getByText('角色已保存', { exact: true })).toBeVisible()
  await page.goto('/audit')
  await page.getByRole('row').filter({ hasText: name }).getByText('查看变更').click()
  await expect(page.getByRole('dialog')).toContainText('bi:query:execute')
  await expect(page.getByRole('dialog')).toContainText('尚未创建')
  await button(page, '关闭').click()
  await page.goto('/people')
  await button(page, '新增用户').click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('姓名').fill('测试分析员')
  await dialog.getByLabel('登录账号').fill(login)
  await dialog.getByLabel('所属部门').selectOption(department)
  await dialog.getByLabel('初始密码').fill(first)
  await button(page, '角色与岗位').click()
  await dialog.getByRole('checkbox', { name: '普通成员' }).uncheck()
  await dialog.getByRole('checkbox', { name }).check()
  await dialog.getByRole('checkbox', { name: position }).check()
  await button(page, '保存用户').click()
  await expect(dialog).toHaveCount(0)
  await page.getByLabel('搜索成员').fill(login)
  await page.getByRole('row').filter({ hasText: login }).getByLabel('查看有效权限').click()
  await expect(page.getByText('账号未启用或等待首次改密')).toBeVisible()
  await button(page, '平台管理员').click()
  await button(page, '退出登录').click()
  const signIn = async (pass: string) => {
    await page.locator('[autocomplete=username]').fill(login)
    await page.locator('[autocomplete=current-password]').fill(pass)
    await button(page, '登录').click()
  }
  await signIn(first)
  await page.getByLabel('当前密码').fill(first)
  await page.getByLabel('新密码', { exact: true }).fill(changed)
  await page.getByLabel('再次输入新密码').fill(changed)
  await button(page, '保存并重新登录').click()
  await signIn(changed)
  await expect(page.getByRole('heading', { name: '数据探索', exact: true })).toBeVisible()
  await expect(page.getByRole('navigation').getByRole('link')).toHaveCount(1)
  await button(page, '运行查询').click()
  await expect(page.locator('tbody tr').first()).toBeVisible()
  await expect(button(page, '导出')).toHaveCount(0)
  await expect(button(page, '加入看板')).toHaveCount(0)
  await page.goto('/roles')
  await expect(page.getByRole('heading', { name: '数据探索', exact: true })).toBeVisible()
  await expect(page).toHaveURL(/\/explore$/)
})

test('菜单调整、数据权限预览、在线会话和登录审计', async ({ page }) => {
  await page.goto('/menus')
  const name = '试验分组' + token()
  await button(page, '新增目录').click()
  await page.getByLabel('显示名称').fill(name)
  await button(page, '保存菜单').click()
  const row = page.getByRole('row').filter({ hasText: name })
  await expect(row).toBeVisible()
  await row.getByLabel('删除目录').click()
  await button(page, '删除目录').last().click()
  await expect(row).toHaveCount(0)
  await page.goto('/policies')
  await page.locator('.dir-item').filter({ hasText: '陈嘉' }).click()
  await expect(page.locator('main tbody')).toContainText('游戏投放明细')
  await page.getByRole('row').filter({ hasText: '游戏投放明细' }).getByText('试算权限').click()
  await button(page, '开始试算').click()
  await expect(page.getByRole('dialog')).toContainText('允许查询 · 华东运营')
  await button(page, '返回').click()
  await page.getByLabel('按操作检查').selectOption('bi:query:export')
  await expect(page.getByText('该操作没有可用的数据源')).toBeVisible()
  await page.goto('/sessions')
  await expect(page.locator('main')).toContainText('当前账号')
  await page.goto('/logins')
  await expect(page.locator('main tbody')).toContainText('登录')
  await page.goto('/settings')
  await expect(page.getByLabel('站点名称')).toHaveValue('知衡')
})

test('管理页面在大屏和移动屏可读', async ({ page }) => {
  const issues: string[] = []
  for (const [route, selector] of Object.entries({
    roles: '.grant-tree',
    people: 'main tbody',
    policies: 'main tbody',
    departments: 'main tbody',
    positions: 'main h2',
    menus: 'main tbody',
    sessions: 'main tbody',
    logins: 'main tbody',
    settings: '.sys-settings',
  })) {
    await page.setViewportSize({ width: 1440, height: 960 })
    await page.goto('/' + route)
    await expect(page.locator(selector).first()).toBeVisible()
    if (['roles', 'people', 'policies'].includes(route)) await picture(page, route)
    for (const width of [1024, 768, 390, 320]) {
      await page.setViewportSize({ width, height: 844 })
      if (await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1))
        issues.push(route + ' ' + width)
    }
  }
  expect(issues).toEqual([])
})
