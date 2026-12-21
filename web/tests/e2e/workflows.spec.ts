import { test, expect, picture, type Page } from './fixture'
import { randomBytes } from 'node:crypto'
const token = () => randomBytes(4).toString('hex')
const button = (p: Page, name: string) => p.getByRole('button', { name, exact: true })
async function sample(page: Page) {
  await page.goto('/workflows')
  await expect(page.locator('main h1')).toHaveText('工作流')
  await expect(page.getByText('我的工作流', { exact: true })).toBeVisible()
  if (await button(page, '查看周报模板').isVisible()) await button(page, '查看周报模板').click()
  await button(page, '使用周报模板').click()
  await expect(page.locator('.editor .flow-node')).toHaveCount(3)
}
async function layout(page: Page) {
  const bad: number[] = []
  for (const width of [1280, 1024, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 844 })
    await page.evaluate(
      () => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve(null)))),
    )
    if (await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1))
      bad.push(width)
  }
  expect(bad).toEqual([])
  await page.setViewportSize({ width: 1440, height: 960 })
}
test('一句话生成报表只带入编排，检查并保存前不执行', async ({ page }) => {
  const name = '自然语言草稿' + token()
  const mutations: string[] = []
  page.on('request', (r) => {
    if (r.method() === 'POST' && r.url().includes('/api/ai/flows')) mutations.push(new URL(r.url()).pathname)
  })
  await page.goto('/workflows')
  await button(page, '一句话生成').click()
  await page.getByLabel('报表需求').fill('每周一上午九点按渠道汇总上周投放消耗，附口径并审批')
  await expect(page.locator('.draft-result')).toContainText('09:00')
  await button(page, '带入编排').click()
  await expect(page.locator('.editor .flow-node')).toHaveCount(4)
  await expect(page.getByLabel('执行问题')).toHaveValue('上周按渠道查看投放消耗')
  await page.getByLabel('工作流名称').fill(name)
  expect(mutations).toEqual([])
  await button(page, '检查编排').click()
  await expect(page.getByText(/检查通过 · 4 个节点/)).toBeVisible()
  expect(mutations).toEqual(['/api/ai/flows/preflight'])
  await layout(page)
  await button(page, '保存草稿').click()
  await expect(page.locator('.flow-card').filter({ hasText: name })).toContainText('草稿')
  expect(mutations).toEqual(['/api/ai/flows/preflight', '/api/ai/flows'])
})
test('周报模板、发布运行、核对两类结果和版本回读', async ({ page }) => {
  const name = '渠道周报' + token()
  await sample(page)
  await page.getByLabel('工作流名称').fill(name)
  await expect(page.getByLabel('执行问题')).toHaveValue(/近7天/)
  await page.getByLabel('运行频率').selectOption('weekly')
  await page.getByLabel('星期').selectOption('1')
  await page.locator('.flow-node').filter({ hasText: '核对指标口径' }).click()
  await expect(page.getByLabel('执行问题')).toHaveValue('投放 ROI 如何计算？')
  await picture(page, 'workflow-editor')
  await button(page, '保存草稿').click()
  const card = page.locator('.flow-card').filter({ hasText: name })
  await card.getByRole('button', { name: '发布', exact: true }).click()
  await button(page, '确认发布').click()
  await expect(card).toContainText('已发布 v1')
  await expect(card).toContainText('下次执行')
  await card.getByRole('button', { name: '运行', exact: true }).click()
  await expect(page.locator('.report')).toContainText('全部部门', { timeout: 35000 })
  await expect(page.locator('.report')).toContainText('游戏投放指标口径')
  await expect(page).toHaveURL(/workflows\?tab=mine&run=\d+$/)
  await page.reload()
  await expect(page.locator('.report')).toContainText('全部部门')
  await expect(page.locator('main h1')).toHaveText(name)
  await picture(page, 'workflow-report')
  for (const [action, suffix] of [
    ['导出 Word', 'docx'],
    ['导出 Excel', 'xlsx'],
    ['导出 PPT', 'pptx'],
  ] as const) {
    const request = page.waitForEvent('download')
    await button(page, action).click()
    const file = await request
    expect(file.suggestedFilename()).toContain('知衡-工作流报告-')
    expect(file.suggestedFilename().endsWith('.' + suffix)).toBe(true)
    expect(await file.failure()).toBeNull()
  }
  await layout(page)
  await button(page, '查看执行轨迹').click()
  await expect(page.locator('.flow-node.succeeded')).toHaveCount(3)
  await button(page, '核对指标口径').click()
  await expect(page.locator('.turn blockquote').first()).toBeVisible()
  await button(page, '返回工作流').click()
  await expect(page.getByRole('row').filter({ hasText: name })).toContainText('已完成')
  await layout(page)
  await button(page, '流程库').click()
  await card.getByText('版本', { exact: true }).click()
  await button(page, '载入编辑器').click()
  await expect(page.getByLabel('工作流名称')).toHaveValue(name)
  await button(page, '取消').click()
  await card.getByLabel('停用', { exact: true }).click()
  await button(page, '确认停用').click()
  await expect(card).toContainText('已停用')
})
test('可视化配置审批投递和不同视口', async ({ page }) => {
  await sample(page)
  await button(page, '加入审批与投递').click()
  await expect(page.locator('.flow-node')).toHaveCount(5)
  await expect(page.getByLabel('搜索收件人')).toBeVisible()
  await button(page, '保存草稿').click()
  await expect(page.getByRole('alert')).toContainText('选择收件人')
  await page.locator('.flow-node').filter({ hasText: '渠道数据' }).click()
  await layout(page)
  await page.setViewportSize({ width: 390, height: 844 })
  await picture(page, 'workflow-mobile')
})
test('三个独立会话完成部门周报复核和按权限收件', async ({ browser, page, baseURL }) => {
  test.setTimeout(90000)
  const id = token(),
    title = '部门周报' + id
  await page.goto('/workflows')
  await expect(page.locator('main h1')).toHaveText('工作流')
  const admin = await (await page.request.get('/api/me')).json()
  async function post(who: Page, path: string, data: unknown, csrf?: string) {
    const resp = await who.request.post('/api' + path, {
      data,
      headers: { Origin: baseURL!, 'X-CSRF-Token': csrf ?? admin.csrf },
    })
    expect(resp.ok(), path).toBeTruthy()
    return resp.json()
  }
  const common = [
    'ai:flow:view',
    'ai:agent:view',
    'ai:agent:run',
    'bi:query:execute',
    'bi:ask:execute',
    'knowledge:document:view',
    'knowledge:document:search',
  ]
  const maker = await browser.newContext({ baseURL, locale: 'zh-CN' }),
    box = await browser.newContext({ baseURL, locale: 'zh-CN' })
  try {
    async function authorize(who: Page, code: string, scope: string, codes: string[]) {
      const login = code + id,
        old = randomBytes(15).toString('hex'),
        secret = randomBytes(15).toString('hex')
      const role = await post(page, '/system/roles', {
        code: login,
        name: login,
        active: true,
        grant: { codes: [...common, ...codes], scope, clearance: 'member' },
      })
      await post(page, '/users', {
        name: login,
        login,
        department: '华东运营',
        active: true,
        password: old,
        roleIds: [role.id],
      })
      const initial = await post(who, '/login', { login, password: old }, '')
      await post(who, '/password', { old, new: secret }, initial.csrf)
      await post(who, '/login', { login, password: secret }, '')
    }
    const owner = await maker.newPage(),
      recipient = await box.newPage()
    await authorize(owner, 'maker', 'all', ['ai:flow:edit', 'ai:flow:publish', 'ai:flow:run', 'ai:flow:send'])
    await authorize(recipient, 'viewer', 'department', ['ai:flow:receive'])
    await sample(owner)
    await owner.getByLabel('工作流名称').fill(title)
    await button(owner, '加入审批与投递').click()
    await owner.getByRole('checkbox', { name: new RegExp('viewer' + id) }).check()
    await button(owner, '保存草稿').click()
    await button(owner, '发布').click()
    await button(owner, '确认发布').click()
    await button(owner, '运行').click()
    await expect(owner.locator('.report')).toContainText('全部授权部门')
    await expect(owner.locator('main')).toContainText('待审批')
    await expect(button(owner, '批准流程')).toHaveCount(0)
    await button(page, '待我审批').click()
    const pending = page.getByRole('row').filter({ hasText: title })
    await pending.getByText('处理申请').click()
    await expect(page.locator('.intent')).toHaveCount(2)
    await expect(page.locator('.report')).toHaveCount(0)
    await page.getByLabel('审批意见').fill('收件人和指标口径已确认')
    await button(page, '批准流程').click()
    await expect(pending).toHaveCount(0)
    await expect(owner.locator('.detail .tag')).toHaveText('已完成', { timeout: 28000 })
    await recipient.goto('/workflows')
    await expect(button(recipient, '新建工作流')).toHaveCount(0)
    await expect(button(recipient, '待我审批')).toHaveCount(0)
    await recipient.getByRole('row').filter({ hasText: title }).getByText('查看详情').click()
    await expect(recipient.locator('.report')).toContainText('华东运营')
    await expect(recipient.locator('.report')).not.toContainText(/全部(授权)?部门/)
    await expect(recipient.locator('.val strong').first()).not.toHaveText(
      await owner.locator('.val strong').first().innerText(),
    )
    await picture(recipient, 'workflow-inbox')
  } finally {
    await maker.close()
    await box.close()
  }
})
test('从审批中心、运行记录、报表和指南进入工作流及专题，只打开本人可见记录', async ({ page }) => {
  for (const [url, entry, target] of [
    ['/reviews', '工作流审批', '待我审批'],
    ['/runs', '工作流记录', '运行记录'],
    ['/reports?tab=inbox', '工作流收件箱', '我的收件箱'],
  ] as const) {
    await page.goto(url)
    await button(page, entry).click()
    await expect(page.locator('.tabs button.selected')).toHaveText(target)
    await page.reload()
    await expect(page.locator('.tabs button.selected')).toHaveText(target)
  }
  const reads: string[] = []
  page.on('request', (r) => {
    if (r.url().includes('/flow-runs/')) reads.push(r.url())
  })
  await page.goto('/workflows?tab=mine&run=999999999')
  await expect(page.getByText(/当前列表中没有这份报告/)).toBeVisible()
  expect(reads).toEqual([])
  await button(page, '使用指南').click()
  await button(page, '打开个人专题').click()
  await expect(page.locator('.directory h2')).toHaveText('我的专题')
})

test('独立源码诊断、补全和表单回填不写入或运行', async ({ page }) => {
  const posts: string[] = []
  page.on('request', (x) => {
    if (x.method() === 'POST' && x.url().includes('/api/ai/flows')) posts.push(new URL(x.url()).pathname)
  })
  await sample(page)
  await button(page, 'JSON 源码').click()
  const d = page.getByRole('dialog', { name: '工作流源码' })
  const field = d.getByLabel('工作流 JSON 定义')
  const doc = JSON.parse(await field.inputValue())
  await field.fill('{"name":"季度","nodes":[{"kind":"agent","key":"a","needs":["x"]}]}')
  await button(page, '独立预检查').click()
  await expect(d).toContainText('$.nodes[0].agentId')
  await expect(d).toContainText('$.nodes[0].needs[0]')
  await expect(button(page, '应用到编排')).toBeDisabled()
  await field.fill('{"que')
  await expect(d.getByRole('option', { name: 'question' })).toBeVisible()
  await field.press('Tab')
  await expect(field).toHaveValue('{"question')
  doc.name = '来自源码的季度报告'
  await field.fill(JSON.stringify(doc))
  await button(page, '独立预检查').click()
  await expect(d).toContainText(/检查通过 · 展开为 3/)
  await button(page, '格式化').click()
  await button(page, '应用到编排').click()
  await expect(page.getByLabel('工作流名称')).toHaveValue(doc.name)
  expect(posts).toEqual(['/api/ai/flows/diagnose', '/api/ai/flows/diagnose'])
})
