import { test, expect, picture } from './fixture'
import { randomBytes } from 'node:crypto'
test('从编制到双员工协作，查看授权结果、点名追问与解散', async ({ page }) => {
  test.setTimeout(76000)
  const name = '经营分析组' + randomBytes(3).toString('hex')
  const btn = (s: string) => page.getByRole('button', { name: s, exact: true })
  const fit = async () => {
    for (const width of [1024, 390, 320]) {
      await page.setViewportSize({ width, height: 870 })
      await page.evaluate(
        () => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))),
      )
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth),
        String(width),
      ).toBeLessThanOrEqual(1)
    }
    await page.setViewportSize({ width: 1440, height: 960 })
  }
  await page.goto('/teams')
  await btn('新建团队').click()
  await page.getByLabel('团队名称').fill(name)
  const form = page.getByRole('dialog')
  await expect(
    form.getByRole('combobox', { name: '员工', exact: true }).first().locator('option:checked'),
  ).toHaveText('经营分析师')
  await expect(
    form.getByRole('combobox', { name: '员工', exact: true }).last().locator('option:checked'),
  ).toHaveText('知识助理')
  await page.getByLabel('团队说明').fill('核查投放数据与口径，生成带引用的业务简报。')
  await btn('保存团队').click()
  const team = page.locator('section.team').filter({ hasText: name })
  await expect(team).toBeVisible()
  await fit()
  await team.getByRole('button', { name: '与团队对话' }).click()
  await page.getByLabel('协作目标').fill('昨天投放消耗；@知识助理 ROI 如何计算')
  await page.getByLabel('验收标准').fill('核实指标并列出来源')
  await btn('生成分工草案').click()
  await expect(page.getByLabel('分配成员')).toHaveCount(2)
  await fit()
  expect(
    Math.abs(
      (await page.locator('.team-brief').boundingBox())!.x - (await page.locator('main h1').boundingBox())!.x,
    ),
  ).toBeLessThan(2)
  await page.setViewportSize({ width: 1440, height: 1280 })
  await picture(page, 'team-plan')
  await btn('确认并派发').click()
  await expect(page.getByText('2 / 2 已完成')).toBeVisible({ timeout: 26000 })
  await expect(page.locator('main')).toContainText('全部部门')
  await expect(page.locator('main')).toContainText('游戏投放指标口径')
  await btn('讨论与记录').click()
  await expect(page.locator('.event')).toHaveCount(6)
  await fit()
  await page.getByLabel('继续与团队对话').fill('@知识助理 ROI')
  await btn('交给负责人').click()
  await expect(page.getByText('3 / 3 已完成')).toBeVisible({ timeout: 18000 })
  await page.reload()
  await expect(page.getByText('3 / 3 已完成')).toBeVisible()
  await btn('返回列表').click()
  await team.getByRole('button', { name: '解散团队' }).click()
  await page.locator('.el-message-box').getByRole('button', { name: '解散团队' }).click()
  await expect(team).toHaveCount(0)
})

test('从任务描述建议负责人和可用人员，核对后再保存', async ({ page }) => {
  await page.goto('/teams')
  await page.getByRole('button', { name: '新建团队' }).click()
  await page.getByLabel('一句话组建团队').fill('名为口径组，查阅制度并分析数据')
  await page.getByRole('button', { name: '建议分工' }).click()
  await expect(page.getByLabel('团队名称')).toHaveValue('口径组')
  await expect(page.getByRole('dialog').getByRole('combobox', { name: '员工', exact: true })).toHaveCount(2)
})
