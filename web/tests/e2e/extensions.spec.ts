import { createHmac, randomBytes } from 'node:crypto'
import { test, expect, picture } from './fixture'

if (process.env.ZH_TEST_SANDBOX === '1') {
  test('私聊配对、签名确认和解绑', async ({ page, request }) => {
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await page.goto('/channels')
    await page.locator('.gateways section').filter({ hasText: '运营助手' }).getByRole('button').click()
    const dialog = page.getByRole('dialog')
    const check = dialog.getByLabel(/允许将答案/)
    await expect(check).not.toBeChecked()
    await check.check()
    await btn('生成配对码').click()
    const code = await dialog.locator('.key').innerText()
    expect(code.startsWith('zhbind-')).toBeTruthy()
    const body = JSON.stringify({
      cmd: 'aibot_msg_callback',
      body: {
        msgid: 'sample',
        aibotid: 'qa-wecom',
        chattype: 'single',
        from: { userid: 'example' },
        msgtype: 'text',
        text: { content: code },
      },
    })
    const id = 'im-0-wecom-' + randomBytes(16).toString('hex'),
      stamp = String(Math.floor(Date.now() / 1000))
    const sig = createHmac('sha256', Buffer.from(process.env.ZH_RELAY_KEY || '', 'base64'))
      .update(id + '.' + stamp + '.' + body)
      .digest('base64')
    const res = await request.post('/api/channels/incoming/wecom', {
      data: body,
      headers: {
        'Content-Type': 'application/json',
        'Webhook-Id': id,
        'Webhook-Timestamp': stamp,
        'Webhook-Signature': 'v1,' + sig,
      },
    })
    expect(res.status()).toBe(200)
    await expect(dialog).toHaveCount(0)
    await expect(page.locator('.line')).toContainText('回复答案')
    await expect(page.getByText('配对成功，已连接私聊')).toBeHidden()
    await picture(page, 'channels')
    await page.setViewportSize({ width: 390, height: 844 })
    await btn('投递记录').click()
    await expect(dialog).toContainText('配对通知')
    await btn('关闭').click()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
    await btn('解除绑定').click()
    await page.locator('.el-message-box').getByRole('button', { name: '解除绑定' }).click()
    await expect(page.getByText('已结束的连接', { exact: false })).toBeVisible()
  })
  test('跨源嵌入必须由独立平台窗口授权，提问后可远程撤销', async ({ page, baseURL, request }) => {
    test.setTimeout(90000)
    const host = 'http://localhost:8729'
    const allowed = await request.get('/embedded-chat/ops')
    expect(allowed.headers()['content-security-policy']).toContain('frame-ancestors ' + host + ';')
    expect(allowed.headers()['x-frame-options']).toBeUndefined()
    for (const url of [
      '/',
      '/embeds',
      '/authorize-chat',
      '/embedded-chat/invalid',
      '/embedded-chat/ops?test=1',
      '/api/me',
    ]) {
      const r = await request.get(url)
      expect(r.headers()['x-frame-options']).toBe('DENY')
      expect(r.headers()['content-security-policy']).toContain("frame-ancestors 'none'")
    }
    await page.goto('/embeds')
    const code = await page.locator('.snippet code').innerText()
    expect(code).toContain('data-site="ops"')
    expect(code).not.toContain('ze_')
    const ctx = page.context()
    const rejected: string[] = [],
      cookieCalls: string[] = [],
      issues: string[] = []
    await ctx.route('**/*', async (route) => {
      const u = new URL(route.request().url())
      if (u.origin === host && u.pathname === '/') {
        await route.continue()
        return
      }
      if (u.origin !== baseURL) {
        rejected.push(u.origin)
        await route.abort()
        return
      }
      if (u.pathname.startsWith('/api/embedded-chat/') && route.request().method() === 'POST') {
        const h = await route.request().allHeaders()
        if (h.cookie || h.authorization) cookieCalls.push(u.pathname)
      }
      await route.continue()
    })
    const other = await ctx.newPage()
    other.on('pageerror', (e) => issues.push(e.message))
    await other.setViewportSize({ width: 1120, height: 810 })
    const asset = await request.get('/zh-chat.js')
    expect(asset.status()).toBe(200)
    expect(asset.headers()['content-type']).toContain('javascript')
    other.on('requestfailed', (r) => issues.push(new URL(r.url()).pathname))
    await other.goto(host + '/')
    expect(await other.content()).toContain(code.replace('defer ', 'defer="" '))
    await other.getByRole('button', { name: '咨询知衡' }).click({ timeout: 7500 })
    const f = other.frameLocator('iframe')
    const authorize = f.getByRole('button', { name: '打开知衡授权' })
    await expect(authorize).toBeVisible()
    const pending = ctx.waitForEvent('page')
    await authorize.click()
    const popup = await pending
    await expect(popup.locator('.identity')).toContainText(host)
    await expect(popup.getByLabel('查询数据源')).toBeVisible()
    await picture(popup, 'portal-approval')
    await popup.getByRole('button', { name: '授权本次对话' }).click()
    const input = f.getByRole('textbox', { name: '输入问题' })
    await input.fill('昨天投放消耗')
    await f.getByRole('button', { name: '发送' }).click()
    await expect(f.locator('article .answer').last()).toContainText('消耗', { timeout: 28000 })
    await picture(other, 'portal-chat')
    await other.setViewportSize({ width: 365, height: 720 })
    await input.fill('按渠道呢')
    await input.press('Enter')
    await expect(f.locator('article .answer').nth(1)).toContainText('消耗', { timeout: 24000 })
    expect(await f.locator('body').evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true)
    const seen = await other.locator('body').getAttribute('data-events')
    expect(Object.keys(JSON.parse(seen || '{}')).sort()).toEqual(['nonce', 'site', 'type'])
    expect(
      await other.locator('iframe').evaluate((e) => (e as HTMLIFrameElement).contentDocument === null),
    ).toBe(true)
    await page.bringToFront()
    await page.getByRole('button', { name: '刷新' }).click()
    await page.getByRole('button', { name: '结束授权' }).first().click()
    await page.locator('.el-message-box').getByRole('button', { name: '结束授权' }).click()
    await expect(page.getByText('已结束授权')).toBeVisible()
    await other.bringToFront()
    await expect(f.getByRole('alert')).toContainText('授权已失效', { timeout: 22000 })
    await expect(f.locator('.history')).toHaveCount(0)
    expect([rejected, cookieCalls, issues]).toEqual([[], [], []])
    await other.close()
  })
  test('门户明示附件许可、会话内下载与独立审批窗', async ({ page, baseURL }) => {
    await page.goto('/embeds')
    await expect(page.locator('.snippet code')).toBeVisible()
    const ctx = page.context(),
      host = 'http://localhost:8729'
    const origin = baseURL
    const bytes = Buffer.from('附件内容').toString('base64')
    const site = { alias: 'ops', origin: host, name: '运营门户', spaceId: 0 }
    const pending = [
      {
        id: 42,
        tool: 'office/ticket',
        login: 'member',
        department: '研发',
        name: '张三',
        input: '工单 317',
        agent: '工单助手',
      },
    ]
    let mode = 'chat'
    const issued = {
      id: 9,
      token: 'ze_' + 'e'.repeat(64),
      expiresAt: new Date(Date.now() + 900000).toISOString(),
    }
    await ctx.route('**/*', async (route) => {
      const req = route.request(),
        url = new URL(req.url())
      if (url.origin === host && url.pathname === '/') return route.continue()
      if (url.protocol === 'blob:') return route.continue()
      if (url.origin !== origin) return route.abort()
      if (url.pathname === '/api/ai/embeds/options') {
        return route.fulfill({
          json: {
            items: [
              {
                id: 7,
                name: '专用助手',
                skills: [{ run: true, kind: mode, skillId: 4, skill: '测试技能', attach: true }],
              },
            ],
          },
        })
      }
      if (url.pathname === '/api/ai/embeds') {
        if (req.method() === 'GET')
          return route.fulfill({ json: { sites: [site], grants: [{ id: 9, active: true, alias: 'ops' }] } })
        const p = req.postDataJSON()
        expect(p.attachments).toBe(mode === 'chat')
        expect(p.tools && p.reviews).toBe(mode === 'tool')
        return route.fulfill({
          json: {
            ...issued,
            attachments: p.attachments,
            reviews: p.reviews,
            kind: mode,
            agent: '专用助手',
            skill: '测试技能',
          },
        })
      }
      if (url.pathname === '/api/ai/embeds/9/reviews') return route.fulfill({ json: pending })
      if (url.pathname === '/api/ai/embeds/9/reviews/42') {
        expect(req.postDataJSON()).toEqual({ decision: 'approve', reason: '本人已核验' })
        pending.pop()
        return route.fulfill({ json: { ok: true } })
      }
      if (req.method() === 'POST' && url.pathname.startsWith('/api/embedded-chat/ops/')) {
        const p = req.postDataJSON()
        expect(p.ticket).toBe(issued.token)
        if (url.pathname.endsWith('/send')) {
          expect(p.files).toEqual([{ name: '示例.txt', data: bytes }])
          expect(p.consent).toBe(true)
          return route.fulfill({ json: { id: 25 } })
        }
        if (url.pathname.endsWith('/read'))
          return route.fulfill({
            json: { state: 'succeeded', text: '文件已读', files: [{ id: 13, name: '示例.txt' }] },
          })
        if (url.pathname.endsWith('/file')) {
          expect(p.fileId).toBe(13)
          return route.fulfill({ json: { name: '示例.txt', data: bytes } })
        }
        return route.fulfill({ json: { ok: true } })
      }
      return route.continue()
    })
    const other = await ctx.newPage()
    await other.goto(host + '/')
    await other.getByRole('button', { name: '咨询知衡' }).click()
    const iframe = other.frameLocator('iframe')
    const launch = async () => {
      const popup = ctx.waitForEvent('page')
      await iframe.getByText('打开知衡授权').click()
      return popup
    }
    const first = await launch()
    await first.getByLabel(/允许本次会话/).check()
    await first.getByText('授权本次对话').click()
    await iframe
      .locator('input[type=file]')
      .setInputFiles({ name: '示例.txt', mimeType: 'text/plain', buffer: Buffer.from('附件内容') })
    await iframe.getByLabel('输入问题').fill('帮我读一下')
    const send = iframe.getByRole('button', { name: '发送' })
    await expect(send).toBeDisabled()
    await iframe.getByLabel(/同意由授权服务处理/).check()
    await send.click()
    await expect(iframe.getByText('文件已读')).toBeVisible()
    const download = other.waitForEvent('download')
    await iframe.getByText('下载 示例.txt').click()
    expect((await download).suggestedFilename()).toBe('示例.txt')
    await iframe.getByText('结束', { exact: true }).click()
    mode = 'tool'
    const second = await launch()
    await second.getByLabel(/允许提交工具/).check()
    await second.getByLabel(/允许在知衡确认窗/).check()
    await second.getByText('授权本次对话').click()
    const popup = ctx.waitForEvent('page')
    await iframe.getByText('工具审批').click()
    const review = await popup
    await expect(review.getByText('工单 317')).toBeVisible()
    await review.getByLabel('审批意见').fill('本人已核验')
    await review.getByText('仅本次批准').click()
    await expect(review.getByText('暂无待处理申请。')).toBeVisible()
    expect(pending).toHaveLength(0)
    await review.close()
    await other.close()
  })
  test('管理员挂接，员工逐次授权副本，审批后下载文本', async ({ page, browser, baseURL }) => {
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await page.goto('/tools')
    await btn('创建扩展员工').click()
    await page.locator('.el-message-box').getByRole('button', { name: '创建扩展员工' }).click()
    await expect(page.getByRole('row').filter({ hasText: '文本检查员' })).toBeVisible()
    const operator = await browser.newContext({
      baseURL,
      viewport: { width: 1260, height: 880 },
      acceptDownloads: true,
    })
    try {
      const res = await operator.request.post('/api/login', {
        data: { login: 'text.operator', password: process.env.ZH_TEST_PASS },
      })
      expect(res.ok()).toBe(true)
      const other = await operator.newPage()
      await other.route('**/*', async (route) => {
        const url = new URL(route.request().url())
        if (url.origin !== baseURL && url.protocol !== 'blob:') await route.abort()
        else await route.continue()
      })
      await other.goto('/agents')
      await other.locator('.dir-item').filter({ hasText: '文本检查员' }).click()
      const click = (name: string) => other.getByRole('button', { name, exact: true }).click()
      await click('文件沙箱')
      await click('新建文本')
      await other.getByLabel('相对路径').fill('notes/test.txt')
      await other.getByLabel('文件正文').fill('一\n二\n三')
      await other.getByLabel(/允许生成文件副本/).check()
      await picture(other, 'sandbox')
      await click('应用到本次')
      await other.getByLabel('发给数字员工').fill('检查行数')
      await other.getByLabel('发送问题').click()
      await expect(other.locator('.turn').last()).toContainText('待审批')
      await page.goto('/reviews')
      await btn('处理申请').click()
      await expect(page.getByRole('dialog')).toContainText('notes/test.txt')
      await btn('批准执行').click()
      await expect(other.locator('.turn').last()).toContainText('3 行', { timeout: 30000 })
      await other.getByText('文件副本 · result/summary.txt').click()
      const download = other.waitForEvent('download')
      await click('下载文本')
      expect((await download).suggestedFilename()).toBe('summary.txt')
      await expect(other.getByRole('button', { name: '文件沙箱', exact: true })).toBeVisible()
      await other.setViewportSize({ width: 390, height: 844 })
      await click('文件沙箱')
      const dialog = other.getByRole('dialog')
      await expect(dialog.getByText('0 / 6 份', { exact: false })).toBeVisible()
      expect(await dialog.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true)
    } finally {
      await operator.close()
    }
  })
}
