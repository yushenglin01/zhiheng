import { test, expect } from './fixture'
import { readFile } from 'node:fs/promises'
test('下载工作空间规范，使用个人令牌调试并在发送后清空凭据', async ({ page, baseURL }) => {
  const me = await (await page.request.get('/api/me')).json()
  const credential = await page.request.post('/api/developer/tokens', {
    headers: { Origin: baseURL!, 'X-CSRF-Token': me.csrf },
    data: { name: '规范调试', scopes: ['search'], days: 1 },
  })
  expect(credential.status()).toBe(200)
  const { item, token } = await credential.json()
  try {
    await page.goto('/swagger-ui.html')
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    const download = page.waitForEvent('download')
    await btn('下载规范').click()
    const spec = JSON.parse(await readFile(await (await download).path(), 'utf8'))
    expect(spec.openapi).toBe('3.1.0')
    expect(spec.servers).toEqual([{ url: '/api' }])
    expect(spec.paths['/search'].post['x-scope']).toBe('search')
    expect(spec.paths['/a2a']).toBeUndefined()
    expect(JSON.stringify(spec)).not.toContain('zhp_')
    await page.getByLabel('筛选接口').fill('知识')
    await expect(page.getByLabel('接口列表').getByRole('button')).toHaveCount(1)
    const field = page.getByLabel('个人令牌', { exact: true })
    await expect(btn('发送请求')).toBeDisabled()
    await field.fill(token)
    const waiting = page.waitForRequest((q) => q.url().endsWith('/api/search') && q.method() === 'POST')
    await btn('发送请求').click()
    await btn('确认发送').click()
    const request = await waiting
    const headers = await request.allHeaders()
    expect(headers.cookie).toBeUndefined()
    expect(Boolean(headers.authorization?.startsWith('Bearer zhp_'))).toBe(true)
    await expect(page.getByLabel('调试响应')).toContainText('items')
    await expect(field).toHaveValue('')
    await btn('清空调试信息').click()
    await expect(page.getByLabel('调试响应')).toHaveCount(0)
  } finally {
    const res = await page.request.delete('/api/developer/tokens/' + item.id, {
      headers: { Origin: baseURL!, 'X-CSRF-Token': me.csrf },
      data: {},
    })
    expect(res.status()).toBe(200)
  }
})
