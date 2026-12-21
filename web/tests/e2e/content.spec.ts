import { randomBytes } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { strFromU8, unzipSync } from 'fflate'
import { expect, picture, test, type Page } from './fixture'

const button = (p: Page, name: string) => p.getByRole('button', { name, exact: true })
const narrow = async (p: Page) => {
  await p.setViewportSize({ width: 390, height: 840 })
  await expect.poll(() => p.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(391)
}
test('部门编辑从选题写作到复核刊发、卡片导出与下架', async ({ page, browser, baseURL }) => {
  const suffix = randomBytes(4).toString('hex'),
    login = 'editor' + suffix
  const title = '渠道复盘 · ' + suffix
  const initial = randomBytes(16).toString('hex'),
    password = randomBytes(16).toString('hex')
  const context = await browser.newContext({
    baseURL,
    locale: 'zh-CN',
    timezoneId: 'Asia/Shanghai',
    viewport: { width: 1440, height: 960 },
  })
  const failures: string[] = []
  await context.route('**/*', (route) => {
    const u = new URL(route.request().url())
    if (u.origin === baseURL || u.protocol === 'data:' || u.protocol === 'blob:') return route.continue()
    failures.push(u.origin)
    return route.abort()
  })
  try {
    await page.goto('/content')
    await expect(button(page, '审核队列')).toBeVisible()
    const actor = await (await page.request.get('/api/me')).json()
    const send = async (p: Page, path: string, data: Record<string, unknown>, csrf = '') => {
      const r = await p.request.post('/api' + path, {
        headers: { Origin: baseURL!, 'X-CSRF-Token': csrf },
        data,
      })
      const out = await r.json()
      expect(r.status(), path + ' ' + (out.error || '')).toBe(200)
      return out
    }
    const role = await send(
      page,
      '/system/roles',
      {
        code: login,
        name: '编辑' + suffix,
        active: true,
        grant: {
          scope: 'department',
          clearance: 'member',
          codes: [
            'ai:content:view',
            'ai:content:edit',
            'ai:content:submit',
            'ai:content:schedule',
            'ai:content:export',
            'knowledge:document:view',
          ],
        },
      },
      actor.csrf,
    )
    await send(
      page,
      '/users',
      {
        login,
        name: '内容编辑' + suffix,
        password: initial,
        department: '华东运营',
        roleIds: [role.id],
        active: true,
      },
      actor.csrf,
    )
    const w = await context.newPage()
    w.on('pageerror', (e) => failures.push(e.message))
    w.on('response', (r) => {
      if (r.status() >= 400) failures.push(new URL(r.url()).pathname + ' ' + r.status())
    })
    const first = await send(w, '/login', { login, password: initial })
    await send(w, '/password', { old: initial, new: password }, first.csrf)
    await send(w, '/login', { login, password })
    await w.goto('/content')
    await expect(button(w, '新建稿件')).toBeVisible()
    await expect(button(w, '审核队列')).toHaveCount(0)
    await expect(button(w, '用词规则')).toHaveCount(0)
    await button(w, '新建稿件').click()
    await w.getByLabel('稿件标题').fill(title)
    await w.getByLabel('选题方向').fill('转化效率')
    await w.getByLabel('摘要').fill('先核对入账日，再看各渠道的投入产出。')
    await w.getByLabel('排版样式').selectOption('cards')
    await button(w, '松绿').click()
    await w.getByPlaceholder('用顿号分隔，最多 8 个').fill('经营周报、渠道')
    const material =
      '按地区拆分数据后，有两个渠道需要复核成本。\n下周三由财务组复核差异，运营组同步调整预算。'
    const compose = async () => {
      await button(w, '写作助手').click()
      await w.getByLabel('补充材料').fill(material)
      await button(w, '生成建议').click()
      await button(w, '采纳并替换正文').click()
    }
    await compose()
    await button(w, '撤销采纳').click()
    await expect(w.getByLabel('正文', { exact: true })).toHaveValue('')
    await compose()
    await expect(w.getByLabel('正文', { exact: true })).toHaveValue(new RegExp('财务组复核差异'))
    const png = await w.evaluate(() => {
      const c = document.createElement('canvas')
      c.width = 640
      c.height = 250
      const ctx = c.getContext('2d')!
      ctx.fillStyle = '#ffffff'
      ctx.fillRect(0, 0, 640, 250)
      const values = [72, 147, 92, 165, 178, 128, 182, 158, 195, 167, 214]
      values.forEach((v, i) => {
        ctx.fillStyle = i === values.length - 1 ? '#0b7365' : '#98cfc5'
        ctx.fillRect(28 + i * 54, 228 - v, 30, v)
      })
      return c.toDataURL('image/png').split(',')[1]
    })
    await button(w, '添加配图').click()
    await w
      .locator('input[type="file"]')
      .setInputFiles({ name: 'trend.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') })
    await w.getByLabel('配图说明').fill('渠道趋势示意')
    await expect(button(w, '加入稿件')).toBeDisabled()
    await w.getByLabel(/确认有权使用此图/).check()
    await button(w, '加入稿件').click()
    await expect(w.locator('article.preview img')).toBeVisible()
    await button(w, '下一张卡片').click()
    await expect(w.locator('article.preview')).toContainText('先核对入账日')
    await button(w, '上一张卡片').click()
    await button(w, '检查稿件').click()
    await expect(w.getByText('通过基础检查')).toBeVisible()
    const aligned = async () => {
      const heading = (await w.getByLabel('稿件标题').boundingBox())!
      const body = (await w.getByLabel('正文', { exact: true }).boundingBox())!
      expect(Math.abs(body.x - heading.x)).toBeLessThan(2)
      expect(Math.abs(body.width - heading.width)).toBeLessThan(2)
    }
    await aligned()
    await w.evaluate(() => window.scrollTo(0, 0))
    await picture(w, 'content-editor')
    await narrow(w)
    await aligned()
    await w.setViewportSize({ width: 1440, height: 960 })
    await button(w, '保存草稿').click()
    await button(w, '提交审核').click()
    const modal = w.getByRole('dialog')
    await modal.getByLabel('审核通过后定时发布').check()
    await expect(modal.locator('input[type="datetime-local"]')).toBeVisible()
    await modal.getByLabel('审核通过后定时发布').uncheck()
    await modal.getByRole('button', { name: '提交审核', exact: true }).click()
    await expect(w.locator('.title-row .tag')).toHaveText('待审核')
    await expect(button(w, '批准发布')).toHaveCount(0)
    await button(page, '审核队列').click()
    await page.locator('.entry').filter({ hasText: title }).click()
    await button(page, '批准发布').click()
    await button(page, '确认通过').click()
    await expect(page.locator('.title-row .tag')).toHaveText('已发布')
    await button(w, '返回工作室').click()
    await button(w, '内容日历').click()
    const item = w.locator('.month .item').filter({ hasText: title })
    await expect(item).toContainText('已发布')
    await picture(w, 'content-calendar')
    await narrow(w)
    await item.click()
    await expect(button(w, '导出卡片素材')).toBeVisible()
    await narrow(w)
    await w.setViewportSize({ width: 1440, height: 960 })
    await picture(w, 'content')
    await w.locator('button.history').filter({ hasText: 'v1 · 保存草稿' }).click()
    await expect(modal).toContainText(title)
    await w.keyboard.press('Escape')
    await expect(modal).toHaveCount(0)
    const download = w.waitForEvent('download')
    await button(w, '导出卡片素材').click()
    const archive = await download
    expect(archive.suggestedFilename()).toMatch(/-v3\.zip$/)
    const files = unzipSync(await readFile(await archive.path()))
    expect(strFromU8(files['notes.txt'])).toContain(material)
    expect(strFromU8(files['article.html'])).toContain('data:image/jpeg;base64,')
    const cards = Object.keys(files).filter((k) => k.endsWith('.png'))
    expect(cards).toHaveLength(4)
    for (const k of cards) {
      const bytes = Buffer.from(files[k])
      expect(bytes.subarray(0, 8).toString('hex')).toBe('89504e470d0a1a0a')
      expect([bytes.readUInt32BE(16), bytes.readUInt32BE(20)]).toEqual([1080, 1440])
    }
    await button(w, '下架稿件').click()
    await button(w, '下架稿件').last().click()
    await expect(w.locator('.title-row .tag')).toHaveText('已撤回')
    await button(w, '编辑稿件').click()
    await w.getByLabel('排版样式').selectOption('bulletin')
    await w
      .getByLabel('正文', { exact: true })
      .fill('## 明细说明\n这是一个内部示例。请对照已审核的账单核实本期变化。\n<script>unsafe()</script>')
    await expect(w.locator('article.preview h2')).toHaveText('明细说明')
    await expect(w.locator('article.preview script')).toHaveCount(0)
    await button(w, '返回工作室').click()
    await button(w, '放弃修改').click()
    await expect(w.locator('.preview.cards')).toBeVisible()
    expect(failures).toEqual([])
  } finally {
    await context.close()
  }
})
