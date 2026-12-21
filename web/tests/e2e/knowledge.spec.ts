import { test, expect, picture, type Page } from './fixture'
import { randomBytes } from 'node:crypto'
import { execFileSync } from 'node:child_process'

const button = (p: Page, name: string) => p.getByRole('button', { name, exact: true })
const tag = () => randomBytes(4).toString('hex')
const docx = () =>
  execFileSync('python3', [
    '-c',
    `
import zipfile,sys,io
buf=io.BytesIO()
with zipfile.ZipFile(buf,"w",zipfile.ZIP_DEFLATED) as z:
 z.writestr("[Content_Types].xml",'<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>')
 z.writestr("word/document.xml",'<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>ROI 计算应先汇总收入和消耗，再相除。#投放</w:t></w:r><w:del><w:r><w:t>旧指标</w:t></w:r></w:del></w:p></w:body></w:document>')
sys.stdout.buffer.write(buf.getvalue())
`,
  ])
test('个人记忆保存、保留期限、填入后不自动发问、删除', async ({ page }) => {
  const key = tag(),
    text = '昨天投放消耗 ' + key
  await page.goto('/agents')
  await button(page, '个人记忆').click()
  await button(page, '新增常用问题').click()
  await page.getByLabel('常用问题', { exact: true }).fill(text)
  await page.getByLabel('保留期限').selectOption('30')
  await page.getByLabel('置顶').check()
  await button(page, '保存记忆').click()
  const item = page.locator('.entry').filter({ hasText: key })
  await expect(item).toContainText('到期')
  await page.reload()
  await button(page, '个人记忆').click()
  await item.getByLabel('编辑记忆').click()
  await expect(page.getByLabel('保留期限')).toHaveValue('-1')
  await expect(page.getByLabel('置顶')).toBeChecked()
  await page.getByLabel('常用问题', { exact: true }).fill('本月投放消耗 ' + key)
  await button(page, '保存记忆').click()
  await item.getByLabel('填入问题').click()
  await expect(page.getByLabel('发给数字员工')).toHaveValue('本月投放消耗 ' + key)
  await expect(page.locator('.turn')).toHaveCount(0)
  await button(page, '个人记忆').click()
  await item.getByLabel('删除记忆').click()
  await page.locator('.el-message-box').getByRole('button', { name: '删除记忆' }).click()
  await expect(item).toHaveCount(0)
})

test('Word 预览、合并两篇资料、核对出处和更新引用', async ({ page }) => {
  const key = tag(),
    a = '投放口径 ' + key,
    b = '渠道复盘 ' + key
  await page.goto('/knowledge')
  await button(page, '新建文档').click()
  const editor = page.getByRole('dialog')
  await editor.locator('input[type=file]').setInputFiles({
    name: a + '.docx',
    mimeType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
    buffer: docx(),
  })
  await expect(editor.getByLabel('标题', { exact: true })).toHaveValue(a)
  await expect(editor.locator('textarea')).toHaveValue('ROI 计算应先汇总收入和消耗，再相除。#投放')
  await button(page, '保存文档').click()
  await expect(editor).toHaveCount(0)
  await button(page, '新建文档').click()
  await editor.getByLabel('标题', { exact: true }).fill(b)
  await editor.locator('textarea').fill('渠道预算按周复盘。ROI 低于目标值时，按渠道复核消耗。#投放')
  await button(page, '保存文档').click()
  await expect(editor).toHaveCount(0)
  await button(page, '个人专题').click()
  await button(page, '新建专题').click()
  await editor.getByLabel('专题标题').fill('渠道经营复盘 ' + key)
  await editor.getByLabel('主题词').fill('ROI')
  for (const title of [a, b])
    await editor.locator('.picker label').filter({ hasText: title }).getByRole('checkbox').check()
  await button(page, '保存专题').click()
  await expect(page.locator('.quote')).toHaveCount(2)
  await expect(page).toHaveURL(/knowledge\?tab=briefs$/)
  await page.reload()
  await expect(page.locator('.quote')).toHaveCount(2)
  await button(page, 'ROI · 2').click()
  await page.locator('.quote').filter({ hasText: b }).click()
  await expect(page.locator('.source')).toContainText('渠道预算按周复盘')
  await picture(page, 'briefs')
  for (const width of [320, 390, 768, 1440]) {
    await page.setViewportSize({ width, height: 840 })
    await expect
      .poll(() => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), {
        message: '页面溢出 ' + width,
        timeout: 2200,
      })
      .toBeLessThanOrEqual(1)
  }
  await button(page, '更新引用').click()
  await page.locator('.el-message-box').getByRole('button', { name: '更新引用' }).click()
  await expect(page.locator('.brief-grid .panel-head').last()).toContainText('v2')
  await button(page, '删除专题').click()
  await page.locator('.el-message-box').getByRole('button', { name: '删除专题' }).click()
  await expect(page.locator('.directory .entry').filter({ hasText: key })).toHaveCount(0)
  await button(page, '知识检索').click()
  await expect(page.getByText(a, { exact: true })).toBeVisible()
})
