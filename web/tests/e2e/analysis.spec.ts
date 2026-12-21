import { readdirSync } from 'node:fs'
import { test, expect, picture, type Page } from './fixture'
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
test.beforeEach(() =>
  test.skip(
    !['http://127.0.0.1:8711', 'http://127.0.0.1:8714'].includes(process.env.ZH_TEST_URL ?? ''),
    'Only use synthetic fixtures',
  ),
)

test('ROI 透视表交换行列后整体与原始聚合一致', async ({ page }) => {
  await page.goto('/explore')
  const roi = await page.locator('tfoot td').nth(3).innerText()
  await button(page, '透视').click()
  await page.getByLabel('透视指标').selectOption('roi')
  const matrix = page.locator('.matrix')
  await expect(matrix.locator('tbody tr')).toHaveCount(5)
  await expect(matrix.locator('tfoot td').last()).toHaveText(roi)
  await picture(page, 'pivot')
  await button(page, '交换行列').click()
  await expect(matrix.locator('tbody tr')).toHaveCount(3)
  await expect(matrix.locator('tfoot td').last()).toHaveText(roi)
  const file = page.waitForEvent('download')
  await button(page, '导出透视表').click()
  expect((await file).suggestedFilename()).toContain('透视表')
})

test('保存排行和趋势卡片、重载、查看详情和移除', async ({ page }) => {
  await page.goto('/explore')
  await button(page, '加入看板').click()
  await page.getByLabel('卡片名称').fill('渠道消耗排行')
  await button(page, '保存卡片').click()
  await button(page, '留在当前页').click()
  await page.getByLabel('分组方式').selectOption('day')
  const response = page.waitForResponse((r) => r.url().endsWith('/api/query') && r.status() === 200)
  await button(page, '运行查询').click()
  await response
  await expect(page.locator('tbody tr')).toHaveCount(14)
  await button(page, '加入看板').click()
  await page.getByLabel('卡片名称').fill('投放消耗趋势')
  await button(page, '保存卡片').click()
  await button(page, '查看看板').click()
  await expect(page.locator('article .chart')).toHaveCount(1)
  await page.reload()
  await expect(page.locator('article .rank-row')).toHaveCount(5)
  await expect(page.locator('article .chart')).toHaveCount(1)
  await picture(page, 'board')
  await button(page, '查看详情').first().click()
  await expect(page.getByRole('dialog').locator('tbody tr')).toHaveCount(14)
  await button(page, '关闭').click()
  for (const remaining of [1, 0]) {
    await page.locator('article').first().getByRole('button', { name: '移除卡片' }).click()
    await page.locator('.el-message-box').getByRole('button', { name: '移除卡片' }).click()
    await expect(page.locator('article')).toHaveCount(remaining)
  }
})

test('周月报时间控件以及 PostgreSQL 连接管理表单', async ({ page }) => {
  await page.goto('/explore')
  await button(page, '设为报表').click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('生成方式').selectOption('weekly')
  await dialog.getByLabel('统计范围').selectOption('previous_week')
  await dialog.getByLabel('执行日').selectOption('5')
  await expect(dialog.getByLabel('执行日')).toHaveValue('5')
  await dialog.getByLabel('生成方式').selectOption('monthly')
  await dialog.getByLabel('统计范围').selectOption('previous_month')
  await dialog.getByLabel('每月几日').fill('31')
  await expect(dialog).toContainText('改为月末执行')
  await button(page, '关闭').click()
  await page.goto('/sources')
  await button(page, '连接管理').click()
  await button(page, '登记连接').click()
  await expect(dialog).toContainText('db:5432 / postgres')
  await expect(dialog).toContainText('此目标未启用 TLS')
  await expect(dialog.locator('input[type=password]')).toHaveValue('')
  await button(page, '返回').click()
  await button(page, '完成').click()
})

test('通过查询创建复核任务，按接收人的部门重新取数', async ({ page }) => {
  const title = '渠道复测-' + Date.now()
  await page.goto('/explore')
  await button(page, '发起复核').click()
  await page.getByLabel('复核标题').fill(title)
  await page.getByLabel('复核负责人').selectOption({ label: '陈嘉 · 华东运营' })
  await button(page, '确认发起').click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await page.locator('.account-button').click()
  await page.getByRole('button', { name: /陈嘉/ }).click()
  await expect(page.locator('.title-row')).toContainText('华东运营')
  await page.getByRole('link', { name: '协作任务' }).click()
  await page.getByRole('row').filter({ hasText: title }).getByRole('button', { name: '查看' }).click()
  await button(page, '按我的权限取数').click()
  await expect(page.getByRole('dialog').locator('tbody tr')).toHaveCount(5)
  await expect(page.getByRole('dialog')).toContainText('华东运营')
  await expect(page.getByRole('dialog')).not.toContainText('全部部门')
})

test('管理员可查看引擎、队列、存储和配置状态', async ({ page }) => {
  await page.goto('/operations')
  await expect(page.getByText('已就绪', { exact: true })).toBeVisible()
  await expect(page.locator('main')).toContainText('PostgreSQL 已连接')
  await expect(page.locator('main')).toContainText(
    '已应用 ' +
      readdirSync('../internal/store/migrations').filter((n) => n.endsWith('.sql')).length +
      ' 个数据库迁移',
  )
  await expect(page.locator('main')).not.toContainText('postgres://')
})
