import { test, expect, type Page, picture } from './fixture'
import { randomBytes } from 'node:crypto'
const token = () => randomBytes(5).toString('hex')
const button = (p: Page, name: string) => p.getByRole('button', { name, exact: true })
const send = async (p: Page, input: string) => {
  await p.getByLabel('发给数字员工').fill(input)
  await button(p, '发送问题').click()
}
test('数字员工问数、追问、知识引用、查看运行历史', async ({ page }) => {
  await page.goto('/agents')
  await expect(page.getByRole('heading', { name: '经营分析师', exact: true })).toBeVisible()
  await send(page, '昨天投放消耗')
  await expect(page.locator('.turn').last()).toContainText('全部部门')
  await send(page, '按渠道呢')
  await expect(page.locator('.turn').last()).toContainText('已完成')
  await page.locator('.turn').last().getByText('表格', { exact: true }).click()
  await expect(page.locator('.turn').last().locator('tbody tr')).toHaveCount(5)
  await page.locator('.dir-item').filter({ hasText: '知识助理' }).click()
  await send(page, '投放 ROI 如何计算？')
  await expect(page.locator('.turn')).toContainText('游戏投放指标口径')
  await expect(page.locator('.turn blockquote').first()).toBeVisible()
  await page.locator('main').getByRole('link', { name: '运行记录' }).click()
  await page.getByText('查看详情', { exact: true }).first().click()
  await expect(page.getByRole('dialog')).toContainText('游戏投放指标口径')
  await page.getByLabel('关闭', { exact: true }).click()
  await button(page, '全局概况').click()
  await expect(page.getByText('查看详情', { exact: true })).toHaveCount(0)
})
test('配置模型、技能、审批型数字员工，由另一会话批准后接收本部门结果', async ({ page, browser, baseURL }) => {
  const k = token()
  const label = '日报助理' + k
  await page.goto('/models')
  const local = page.getByRole('row').filter({ hasText: '本地规则引擎' })
  await local.getByRole('button', { name: '测试' }).click()
  await expect(local).toContainText('测试通过')
  await button(page, '新增模型').click()
  await page.getByLabel('模型名称').fill('内网规则' + k)
  await page.getByLabel('模型编码').fill('md' + k)
  await button(page, '保存模型').click()
  await expect(page.locator('tbody')).toContainText('内网规则' + k)
  await page.goto('/skills')
  await button(page, '新增技能').click()
  await page.getByLabel('技能名称').fill('昨日分析' + k)
  await page.getByLabel('技能编码').fill('sx' + k)
  await page.getByLabel('输入模板').fill('昨天{{question}}')
  await button(page, '保存技能').click()
  await expect(page.locator('tbody')).toContainText('昨日分析' + k)
  await page.goto('/agents')
  await button(page, '新增数字员工').click()
  await page.getByLabel('员工名称').fill(label)
  await page.getByLabel('员工编码').fill('ax' + k)
  await page.getByLabel('执行技能').selectOption({ label: '昨日分析' + k + ' · 指标问数' })
  await page.getByLabel('使用模型').selectOption({ label: '内网规则' + k })
  await page.getByLabel('运行前需要审批').check()
  await button(page, '保存数字员工').click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.locator('.workroom')).toContainText('提交后需审批')
  const api = async (path: string, data?: unknown) => {
    const me = await (await page.request.get('/api/me')).json()
    const response = await page.request.post('/api' + path, {
      headers: { 'X-CSRF-Token': me.csrf, Origin: baseURL! },
      data,
    })
    expect(response.ok(), path).toBeTruthy()
    return response.json()
  }
  const role = await api('/system/roles', {
    code: 'rv' + k,
    name: '问数操作员' + k,
    active: true,
    grant: {
      codes: ['ai:agent:view', 'ai:agent:run', 'ai:run:view', 'bi:query:execute', 'bi:ask:execute'],
      scope: 'department',
      clearance: 'member',
    },
  })
  const first = randomBytes(16).toString('hex'),
    password = randomBytes(16).toString('hex')
  await api('/users', {
    login: 'staff' + k,
    name: '运营专员' + k,
    active: true,
    password: first,
    department: '华东运营',
    roleIds: [role.id],
  })
  const second = await browser.newContext({ baseURL, locale: 'zh-CN' })
  try {
    const employee = await second.newPage()
    const login = async (pass: string) => {
      const response = await employee.request.post('/api/login', {
        headers: { Origin: baseURL! },
        data: { login: 'staff' + k, password: pass },
      })
      expect(response.ok()).toBeTruthy()
      return response.json()
    }
    const firstSession = await login(first)
    const change = await employee.request.post('/api/password', {
      headers: { Origin: baseURL!, 'X-CSRF-Token': firstSession.csrf },
      data: { old: first, new: password },
    })
    expect(change.ok()).toBeTruthy()
    await login(password)
    await employee.goto('/agents')
    await employee.locator('.dir-item').filter({ hasText: label }).click()
    await send(employee, '投放消耗')
    await expect(employee.locator('.turn')).toContainText('待审批')
    await page.goto('/reviews')
    const row = page.getByRole('row').filter({ hasText: label })
    await row.getByText('处理申请').click()
    await page.getByLabel('审批意见').fill('口径核对完成')
    await button(page, '批准执行').click()
    await expect(row).toHaveCount(0)
    await expect(employee.locator('.turn')).toContainText('华东运营')
    await expect(employee.locator('.turn')).not.toContainText('全部部门')
    await employee.goto('/reviews')
    await expect(employee).not.toHaveURL(/\/reviews$/)
  } finally {
    await second.close()
  }
})
test('智能中心在桌面、平板和手机均无页面横向滚动', async ({ page }) => {
  const failures: string[] = []
  for (const [route, selector] of Object.entries({
    agents: '.workroom',
    skills: 'main tbody',
    models: 'main tbody',
    runs: 'main table',
    reviews: 'main h2',
  })) {
    await page.setViewportSize({ width: 1440, height: 960 })
    await page.goto('/' + route)
    await expect(page.locator(selector).first()).toBeVisible()
    if (route === 'agents') await picture(page, 'agents')
    for (const width of [1024, 768, 390, 320]) {
      await page.setViewportSize({ width, height: 844 })
      if (await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1))
        failures.push(route + ' ' + width)
    }
  }
  expect(failures).toEqual([])
})
