import { test, expect, picture } from './fixture'
test('无内网服务时，不显示生成按钮', async ({ page }) => {
  await page.goto('/media')
  await expect(page.getByText('暂无可用的内网创作服务')).toBeVisible()
  await expect(page.getByRole('button', { name: '开始生成' })).toHaveCount(0)
})
// The browser fixture has no GPU gateway. scripts/qa_enterprise.py exercises real HTTP
// against seven approved private protocol fixtures. Here only emulate the page responses.
test('切换创作方式时收回确认，预览和下载需单独点击', async ({ page }) => {
  const providers = ['image', 'edit', 'tts', 'stt', 'video', 'music', 'model3d'].map((kind, i) => ({
    name: ['海报设计', '素材精修', '知衡语音', '语音助手', '短片创作', '音乐生成', '三维资产'][i],
    kind,
    alias: kind,
    voices: ['qing'],
    daily: 10,
  }))
  let generated = false
  const asset = {
    id: 58,
    provider: 'image',
    kind: 'image',
    prompt: '一张蓝紫色几何构成的封面',
    state: 'succeeded',
    revision: 3,
    createdAt: new Date().toISOString(),
    expiredAt: new Date(Date.now() + 1209600000).toISOString(),
    mime: 'image/png',
    filename: 'zhiheng-58.png',
    size: 67,
  }
  await page.route('**/api/ai/media', async (route) => {
    if (route.request().method() === 'POST') {
      const data = route.request().postDataJSON()
      expect(data).toMatchObject({ provider: 'image', prompt: asset.prompt, consent: true })
      generated = true
      return route.fulfill({ json: asset })
    }
    await route.fulfill({ json: { providers, items: generated ? [asset] : [], before: 0 } })
  })
  await page.route('**/api/ai/media/58/file', (route) =>
    route.fulfill({
      contentType: 'image/png',
      body: Buffer.from(
        'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=',
        'base64',
      ),
    }),
  )
  await page.goto('/media')
  const btn = (name: string) => page.getByRole('button', { name, exact: true })
  const consent = page.getByLabel('同意将以上内容交给所选内网服务处理')
  await page.getByLabel('创作指令').fill(asset.prompt)
  await expect(btn('开始生成')).toBeDisabled()
  await consent.check()
  await btn('图像编辑').click()
  await expect(consent).not.toBeChecked()
  await consent.check()
  await expect(btn('开始生成')).toBeDisabled()
  await btn('文生图').click()
  await consent.check()
  await btn('开始生成').click()
  await expect(page.getByText('已生成', { exact: true })).toBeVisible()
  await expect(consent).not.toBeChecked()
  await picture(page, 'media')
  await btn('预览').click()
  await expect(page.getByRole('dialog').getByRole('img')).toBeVisible()
  const wait = page.waitForEvent('download')
  await btn('下载原文件').click()
  expect((await wait).suggestedFilename()).toEqual(asset.filename)
  await btn('关闭').click()
  await page.setViewportSize({ width: 390, height: 844 })
  await btn('语音转写').click()
  await expect(btn('开始转写')).toBeDisabled()
  expect(await page.evaluate(() => document.body.scrollWidth <= innerWidth)).toBe(true)
})
