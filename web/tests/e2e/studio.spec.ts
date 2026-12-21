import { test, expect, picture, type Page } from './fixture'
import { randomBytes } from 'node:crypto'
const button = (p: Page, name: string) => p.getByRole('button', { name, exact: true })
const tag = () => randomBytes(4).toString('hex')
test('多技能切换清理上下文，个人模板只复制员工配置', async ({ page }) => {
  const key = tag(),
    name = '经营专员' + key
  await page.goto('/agents')
  await button(page, '新增数字员工').click()
  await page.getByLabel('员工名称').fill(name)
  await page.getByLabel('员工编码').fill('assistant' + key)
  await page.getByLabel('执行技能').selectOption({ label: '指标问数 · 指标问数' })
  await page.getByLabel('知识检索', { exact: true }).check()
  await page.getByLabel('角色定位').fill('经营分析')
  await page.getByLabel('工作目标').fill('复核部门周报')
  await button(page, '保存数字员工').click()
  await expect(page.locator('.workroom')).toContainText('复核部门周报')
  await expect(button(page, '指标问数')).toHaveAttribute('aria-pressed', 'true')
  const stream = page.waitForRequest((r) => r.url().endsWith('/stream') && r.resourceType() === 'eventsource')
  await page.getByLabel('发给数字员工').fill('昨天投放消耗')
  await button(page, '发送问题').click()
  await stream
  await expect(page.locator('.turn')).toContainText('全部部门')
  await button(page, '知识检索').click()
  await expect(page.locator('.turn')).toHaveCount(0)
  await expect(page.getByLabel('问数数据源')).toHaveCount(0)
  await page.getByLabel('发给数字员工').fill('投放 ROI 如何计算？')
  await button(page, '发送问题').click()
  await expect(page.locator('.turn')).toContainText('游戏投放指标口径')
  await picture(page, 'agent-studio')
  await button(page, '保存为模板').click()
  await page.getByLabel('模板名称').fill('复核模板' + key)
  await button(page, '保存模板').click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await button(page, '我的模板').click()
  await page
    .locator('.sys-box')
    .filter({ hasText: '复核模板' + key })
    .getByText('从模板创建')
    .click()
  await expect(page.getByLabel('员工编码')).toHaveValue('')
  await expect(page.getByLabel('工作目标')).toHaveValue('复核部门周报')
  await expect(page.getByLabel('知识检索', { exact: true })).toBeChecked()
  await page.getByLabel('员工名称').fill('副本' + key)
  await page.getByLabel('员工编码').fill('copy' + key)
  await button(page, '保存数字员工').click()
  await expect(page.locator('.workroom')).toContainText('副本' + key)
  await expect(page.locator('.turn')).toHaveCount(0)
})
test('导入技能时先停用，编辑、下载及版本恢复', async ({ page }) => {
  const key = tag(),
    name = '指标复核' + key
  await page.goto('/skills')
  await page.locator('input[type=file]').setInputFiles({
    name: 'SKILL.md',
    mimeType: 'text/markdown',
    buffer: Buffer.from(
      '---\nname: check_' +
        key +
        '\ntitle: ' +
        name +
        '\nkind: data\ndescription: 部门复核\ntemplate: "昨天{{question}}"\n---\n',
    ),
  })
  await expect(page.getByLabel('技能名称')).toHaveValue(name)
  await button(page, '保存技能').click()
  const row = page.getByRole('row').filter({ hasText: name })
  await expect(row).toContainText('已停用')
  const download = page.waitForEvent('download')
  await row.getByLabel('导出技能包').click()
  expect((await download).suggestedFilename()).toEqual('SKILL.md')
  await row.getByText('编辑').click()
  await page.getByLabel('输入模板').fill('近7天{{question}}')
  await button(page, '保存技能').click()
  await page.getByRole('dialog', { name: '保存变更' }).getByRole('button', { name: '取消' }).click()
  await expect(page.getByRole('dialog', { name: '编辑技能' })).toBeVisible()
  await button(page, '保存技能').click()
  await button(page, '保存变更').click()
  await expect(row).toContainText('近7天')
  await row.getByText('版本').click()
  await button(page, '恢复此版本').click()
  await expect(page.getByLabel('输入模板')).toHaveValue('昨天{{question}}')
  await button(page, '保存技能').click()
  await button(page, '保存变更').click()
  await expect(row).toContainText('昨天')
  await row.getByText('版本').click()
  await expect(page.getByRole('dialog')).toContainText('v3 · ' + name)
})
test('监控页七天统计和不同视口', async ({ page }) => {
  await page.goto('/runtime')
  await expect(page.locator('.bars .col')).toHaveCount(7)
  await expect(page.locator('.stats strong')).toHaveCount(4)
  await button(page, '刷新').click()
  await expect(button(page, '刷新')).toBeEnabled()
  await picture(page, 'runtime')
  for (const width of [1024, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 844 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width + 1)
  }
})

test('根据明示岗位生成草稿，保存前可核对权限', async ({ page }) => {
  await page.goto('/agents')
  await button(page, '新增数字员工').click()
  await page.getByLabel('一句话创建员工').fill('名为渠道复核员，统计投放消耗，查询制度口径')
  await button(page, '生成岗位草稿').click()
  await expect(page.getByLabel('员工名称')).toHaveValue('渠道复核员')
  await expect(page.getByLabel('知识检索', { exact: true })).toBeChecked()
  await expect(page.getByLabel('员工编码')).toHaveValue(/^staff_/)
  await expect(page.getByLabel('知识范围')).toHaveValue('local')
})

test('工作区分目录保存文本，重新打开复核并清理', async ({ page }) => {
  const path = '小组' + tag()
  await page.goto('/agents')
  await button(page, '个人工作区').click()
  await button(page, '新建文件').click()
  await page.getByLabel('文件路径').fill(path + '/摘要.md')
  await page.getByLabel('正文', { exact: true }).fill('工作区草稿 137')
  await button(page, '保存文件').click()
  await expect(page.getByText(/版本 1/)).toBeVisible()
  await button(page, '关闭').click()
  await button(page, '个人工作区').click()
  await button(page, path).click()
  await button(page, '摘要.md').click()
  await expect(page.getByLabel('正文', { exact: true })).toHaveValue('工作区草稿 137')
  await button(page, '删除文件').click()
  await button(page, '删除文件').last().click()
  await expect(page.getByLabel('文件路径')).toHaveCount(0)
})
