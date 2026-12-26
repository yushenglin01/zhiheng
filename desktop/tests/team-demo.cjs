'use strict'

// Optional, real GPT acceptance against the isolated synthetic demo. Keep the
// login, task ID and downloaded documents out of source control.
const { launch } = require('./driver.cjs')
const { expect } = require('../../web/node_modules/@playwright/test')
const { join, resolve } = require('node:path')
const fs = require('node:fs')
const assert = require('node:assert/strict')
const { setTimeout: delay } = require('node:timers/promises')
const root = resolve(__dirname, '../..')
const port = process.env.CODEX_DEMO_PORT || '8722'
assert(/^872[2-9]$/.test(port), '请使用合成预览端口')
const runName = process.env.ZH_DESKTOP_QA_CASE || ''
assert(!runName || /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$/.test(runName), '验收名称无效')
const out = join(root, '.local', 'desktop-qa', port, runName)
const origin = 'http://localhost:' + port
const boardFile = join(out, 'board.txt')
const goal =
  '请组建分析员和交付专员，先让分析员核算合成桌面试用数据（甲组试用 50 台成功 48 台，乙组试用 50 台成功 45 台），再由交付专员根据实算结果确定试用总数不变时整体成功率达到 95% 至少还要成功几台，互相核验后交付包含两组及总体成功率表格、门槛和一条跟进建议的中文简报。'

async function run() {
  const start = process.argv.includes('--start')
  if (start && fs.existsSync(boardFile)) throw new Error('已创建验收任务，省略 --start 直接复查')
  if (!start && !fs.existsSync(boardFile)) throw new Error('还没有演示任务编号')
  const loginFile = process.env.ZH_DESKTOP_DEMO_LOGIN
  const check = await fetch(origin + '/api/info', { redirect: 'error' })
  assert.equal((await check.json()).demo, true, '必须使用演示实例')
  fs.mkdirSync(out, { recursive: true, mode: 0o700 })
  const app = await launch({ exe: process.env.ZH_DESKTOP_EXE })
  try {
    const picker = await app.windowFor('zhiheng-app:')
    await expect(picker.locator('#version')).toHaveText('v' + require('../package.json').version)
    await expect(picker.locator('#origin')).toHaveValue('http://localhost:8722')
    await picker.locator('#origin').fill(origin)
    await picker.screenshot({ path: join(out, 'connect.png'), scale: 'css' })
    await picker.locator('#enter').click()
    const p = await app.windowFor(origin + '/teams')
    await expect(p.getByRole('button', { name: '一句话组队' }).first()).toBeVisible({ timeout: 20000 })
    assert.equal(
      await p.evaluate(
        () => typeof window.desktop + ':' + typeof window.require + ':' + typeof window.process,
      ),
      'undefined:undefined:undefined',
    )
    if (loginFile) {
      const [username, password] = fs.readFileSync(loginFile, 'utf8').trim().split(/\r?\n/)
      assert(username && password)
      await p.locator('.account-button').click()
      await p.locator('.account-pop').getByRole('button', { name: '退出登录' }).click()
      await p.locator('input[autocomplete=username]').fill(username)
      await p.locator('input[autocomplete=current-password]').fill(password)
      await p.getByRole('button', { name: '登录', exact: true }).click()
      await expect(p.locator('.account-button')).toBeVisible({ timeout: 10000 })
      await p.goto(origin + '/teams')
    }
    let id
    if (start) {
      await p.getByRole('button', { name: '一句话组队', exact: true }).first().click()
      const d = p.getByRole('dialog')
      await d.locator('textarea').fill(goal)
      const models = d.getByLabel('主管和文本成员使用的模型')
      const options = await models
        .locator('option')
        .evaluateAll((els) => els.map((v) => ({ id: v.value, name: v.textContent })))
      const model = options.find((x) => /GPT.*Codex.*演示/i.test(x.name))
      if (!model) throw Error('缺少 GPT 演示模型')
      await models.selectOption(model.id)
      await d.getByLabel(/同意创建团队/).check()
      await d.screenshot({ path: join(out, 'goal.png'), scale: 'css' })
      const response = p.waitForResponse(
        (r) => r.url().endsWith('/ai/teams/autonomous') && r.request().method() === 'POST',
      )
      await d.getByRole('button', { name: '组队并执行' }).click()
      const b = await (await response).json()
      assert(Number.isSafeInteger(b.id) && b.id > 0, b.error || '创建失败')
      id = b.id
      fs.writeFileSync(boardFile, String(id), { flag: 'wx', mode: 0o600 })
      console.log('创建成功', model.name, '任务', id, b.state)
    } else {
      id = Number(fs.readFileSync(boardFile, 'utf8'))
      assert(Number.isSafeInteger(id) && id > 0)
      await p.goto(origin + '/teams?run=' + id)
    }
    const crew = p.locator('section.crew')
    await expect(crew).toBeVisible({ timeout: 15000 })
    let summary
    for (let n = 0; n < 125; n++) {
      const status = await p.evaluate(async (id) => {
        const d = await (await fetch('/api/ai/team-runs/' + id)).json()
        const b = d.board
        return {
          id: b.id,
          state: b.state,
          phase: b.planning.phase,
          steps: b.steps.map((x) => [x.jobId, x.agent, x.state]),
          issue: b.issue || b.steps.find((x) => x.state === 'blocked')?.issue,
        }
      }, id)
      if (summary !== JSON.stringify(status)) {
        summary = JSON.stringify(status)
        console.log('进度', summary)
      }
      if (status.state === 'blocked') throw new Error('任务受阻 ' + (status.issue || status.phase))
      if (status.state !== 'working') break
      if (n === 5) await crew.screenshot({ path: join(out, 'progress.png'), scale: 'css' })
      await delay(2500)
    }
    const delivery = crew.locator('.delivery')
    await expect(delivery).toContainText('独立复核通过', { timeout: 20000 })
    const text = await delivery.innerText()
    for (const pct of ['96', '90', '93', '95'])
      assert(new RegExp(pct + '(?:\\.0+)?\\s*[%％]').test(text), pct)
    assert(/2\s*台|两台/.test(text), '缺少最少追加成功数')
    await delivery.screenshot({ path: join(out, 'delivery.png'), scale: 'css' })
    await crew.screenshot({ path: join(out, 'crew.png'), scale: 'css' })
    console.log('桌面简报校验通过', id)
    if (process.argv.includes('--export')) {
      const cdp = await app.context.newCDPSession(p)

      const downloads = join(out, 'downloads')
      fs.mkdirSync(downloads, { recursive: true })
      // Chromium can replace a file with the same name. Always observe the
      // new download in an empty directory so a replay cannot reuse old data.
      const current = fs.mkdtempSync(join(app.dir, 'exports-'))
      await cdp.send('Page.setDownloadBehavior', { behavior: 'allow', downloadPath: current })
      for (const [name, ext] of [
        ['Word', 'docx'],
        ['PowerPoint', 'pptx'],
        ['PDF', 'pdf'],
        ['Markdown', 'md'],
      ]) {
        await delivery.getByRole('button', { name, exact: true }).click()
        let file
        for (let i = 0; i < 125 && !file; i++) {
          file = fs.readdirSync(current).find((f) => f.endsWith('.' + ext))
          if (!file) await delay(100)
        }
        assert(file, '未收到 ' + name + ' 文件')
        const bytes = fs.readFileSync(join(current, file))
        if (ext === 'md') assert(/93(?:\.0+)?\s*[%％]/.test(bytes.toString()))
        else if (ext === 'pdf') assert.equal(bytes.subarray(0, 5).toString(), '%PDF-')
        else assert.equal(bytes.subarray(0, 4).toString(), 'PK\x03\x04')
        fs.copyFileSync(join(current, file), join(downloads, file))
        console.log('已导出', ext, bytes.length)
      }
    }
  } finally {
    await app.close()
    fs.rmSync(app.dir, { recursive: true, force: true, maxRetries: 8, retryDelay: 250 })
  }
}
run().catch((e) => {
  console.error(e.message.slice(0, 650))
  process.exitCode = 1
})
