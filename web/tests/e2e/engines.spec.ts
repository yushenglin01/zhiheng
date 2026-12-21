import { test, expect, picture } from './fixture'
test('为不同数据库隔离连接，SQL 输入只接受表和字段', async ({ page }) => {
  await page.goto('/sources')
  const btn = (name: string) => page.getByRole('button', { name, exact: true })
  await btn('接入数据源').click()
  const dlg = page.getByRole('dialog')
  await btn('PostgreSQL').click()
  await expect(dlg.getByLabel('Schema')).toHaveValue('public')
  await expect(dlg.getByLabel('已登记连接')).toBeEnabled()
  for (const k of ['MySQL', 'MariaDB', 'ClickHouse']) {
    await btn(k).click()
    await expect(dlg.getByLabel('已批准数据库')).toHaveAttribute('readonly', '')
    await expect(dlg.getByLabel('已登记连接')).toBeDisabled()
    await expect(dlg.getByText('尚未登记可用连接。', { exact: false })).toBeVisible()
    await expect(btn('预览数据')).toBeDisabled()
  }
  await btn('PostgreSQL').click()
  await expect(dlg.getByLabel('已登记连接')).toBeEnabled()
  await picture(page, 'connectors')
  await btn('CSV 文件').click()
  await expect(dlg.getByText('选择 CSV 文件')).toBeVisible()
})
