import { test, expect } from './fixture'
import { randomBytes } from 'node:crypto'
function pdf() {
  const stream = 'BT /F1 12 Tf 12 130 Td (Item  Qty  Unit) Tj ET'
  const scan = '0.1 0.4 0.8 rg 30 30 20 80 re f 80 30 20 115 re f'
  const objects = [
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Count 2 /Kids [3 0 R 4 0 R] >>',
    '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 5 0 R >> >> /Contents 6 0 R >>',
    '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << >> /Contents 7 0 R >>',
    '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>',
    ...[stream, scan].map((s) => '<< /Length ' + s.length + ' >>\nstream\n' + s + '\nendstream'),
  ]
  let raw = '%PDF-1.4\n'
  const offsets = objects.map((s, i) => {
    const off = raw.length
    raw += i + 1 + ' 0 obj\n' + s + '\nendobj\n'
    return String(off).padStart(10, '0') + ' 00000 n \n'
  })
  const pos = raw.length
  raw +=
    'xref\n0 8\n0000000000 65535 f \n' +
    offsets.join('') +
    'trailer\n<< /Root 1 0 R /Size 8 >>\nstartxref\n' +
    pos +
    '\n%%EOF'
  return Buffer.from(raw)
}
test('本机解析表格页和图表页，确认后入库，点击检索结果定位第二页', async ({ page }) => {
  const term = 'CHART-' + parseInt(randomBytes(5).toString('hex'), 16)
  let calls = 0
  page.on('request', (r) => {
    if (r.url().includes('/knowledge/ocr')) calls++
  })
  await page.goto('/knowledge')
  await page.getByRole('button', { name: '批量导入', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: '批量导入资料' })
  await dialog
    .locator('input[type=file]')
    .setInputFiles({ name: '经营统计.pdf', mimeType: 'application/pdf', buffer: pdf() })
  await expect(dialog.getByLabel('本页正文')).toHaveValue(/Item.*Qty/)
  await dialog.getByLabel('核对页面').selectOption('1')
  await expect(dialog.getByLabel('本页正文')).toHaveValue('')
  await expect(dialog.getByRole('img')).toBeVisible()
  const save = dialog.getByRole('button', { name: '导入已核对的资料' })
  await dialog.getByLabel('本页正文').fill(term + ' 图表 · 合计 195 元')
  await expect(save).toBeDisabled()
  await dialog.getByLabel(/我已核对/).check()
  await save.click()
  await expect(dialog).toHaveCount(0)
  await page.getByLabel('检索知识').fill(term)
  await page.getByRole('button', { name: '检索', exact: true }).click()
  await page.getByRole('button', { name: /核对原文 · 第 2 页/ }).click()
  const evidence = page.getByRole('dialog', { name: '核对原文' })
  await expect(evidence).toContainText('合计 195 元')
  await expect(evidence.getByRole('img')).toBeVisible()
  expect(calls).toBe(0)
})
test('词表编辑拒绝重复条目，未登记目录默认不启用', async ({ page }) => {
  await page.goto('/knowledge')
  await page.getByRole('button', { name: '入库设置' }).click()
  const settings = page.getByRole('dialog', { name: '入库与检索设置' })
  await expect(settings).toContainText('当前空间没有获准的同步目录')
  await settings.getByRole('button', { name: '企业同义词' }).click()
  await settings.getByRole('textbox').fill('费率，费率')
  await settings.getByRole('button', { name: '保存词表' }).click()
  await expect(settings.getByRole('alert')).toContainText('重复')
})

test('文本员工通过客户端抽取和补录发送对话专用 PDF 文字', async ({ page }) => {
  await page.route('**/api/ai/agents', async (route) => {
    const response = await route.fetch(),
      data = await response.json()
    const a = data.items.find((x: { code: string }) => x.code === 'analyst')
    Object.assign(a.skills[0], {
      kind: 'chat',
      attach: true,
      models: [{ id: a.modelId, name: '纯文本', modalities: [] }],
    })
    await route.fulfill({ response, json: data })
  })
  let saved = 0
  page.on('request', (r) => {
    if (/\/documents\/import|\/knowledge\/ocr|\/files\/page/.test(r.url())) saved++
  })
  await page.goto('/agents')
  await page
    .locator('.editor input[type=file]')
    .setInputFiles({ name: '复核清单.pdf', mimeType: 'application/pdf', buffer: pdf() })
  const modal = page.getByRole('dialog', { name: '核对 PDF 对话附件' })
  await modal.getByLabel('第 2 页正文').fill('人工核对 200')
  await modal.getByRole('button', { name: '上一页' }).click()
  await expect(modal.getByLabel('第 1 页正文')).toHaveValue(/Item/)
  await modal.getByRole('button', { name: '使用核对后的文字' }).click()
  await page.getByText('复核清单.txt', { exact: true }).click()
  await expect(page.getByRole('dialog')).toContainText('人工核对 200')
  expect(saved).toBe(0)
})
