import { test, expect } from './fixture'
// Expose attachment controls for browser-only preview on an air-gapped
// fixture without GPU models. Actual model requests are tested by contracts.
test('浏览器本地预览 PDF 与纯文本，未确认时不允许发送', async ({ page }) => {
  await page.route('**/api/ai/agents', async (route) => {
    const response = await route.fetch(),
      data = await response.json()
    const a = data.items.find((x: { code: string }) => x.code === 'analyst')
    Object.assign(a.skills[0], {
      kind: 'chat',
      attach: true,
      models: [{ id: a.modelId, name: '测试', modalities: ['pdf'] }],
    })
    await route.fulfill({ response, json: data })
  })
  await page.goto('/agents')
  const file = page.locator('.editor input[type=file]')
  const pieces = [
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Count 1 /Kids [3 0 R] >>',
    '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << >> /Contents 4 0 R >>',
    '<< /Length 0 >>\nstream\nendstream',
  ]
  let raw = '%PDF-1.4\n'
  const offsets = pieces.map((v, i) => {
    const off = raw.length
    raw += i + 1 + ' 0 obj\n' + v + '\nendobj\n'
    return String(off).padStart(10, '0') + ' 00000 n \n'
  })
  const pos = raw.length
  raw +=
    'xref\n0 5\n0000000000 65535 f \n' +
    offsets.join('') +
    'trailer\n<< /Root 1 0 R /Size 5 >>\nstartxref\n' +
    pos +
    '\n%%EOF'
  await file.setInputFiles([
    { name: 'page.pdf', mimeType: 'application/pdf', buffer: Buffer.from(raw) },
    { name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('附件测试') },
  ])
  await page.getByText('notes.txt', { exact: true }).click()
  await expect(page.getByRole('dialog')).toContainText('附件测试')
  await page.getByRole('dialog').getByRole('button', { name: '关闭', exact: true }).last().click()
  await page.getByText('page.pdf', { exact: true }).click()
  await expect(page.getByRole('dialog')).toContainText('1 / 1')
  await expect(page.getByLabel('PDF 内容预览')).toHaveAttribute('width', '400')
  await page.getByRole('dialog').getByRole('button', { name: '关闭', exact: true }).last().click()
  await page.getByLabel('发给数字员工').fill('预览测试')
  await expect(page.getByLabel('发送问题')).toBeDisabled()
  await page.getByLabel('同意本轮内网模型', { exact: false }).check()
  await expect(page.getByLabel('发送问题')).toBeEnabled()
})
