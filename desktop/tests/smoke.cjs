'use strict'

const { execFileSync } = require('node:child_process')
const { launch, defaultExecutable, privateConnection } = require('./driver.cjs')
const { expect } = require('../../web/node_modules/@playwright/test')
const assert = require('node:assert/strict')
const http = require('node:http')
const { mkdtempSync, readFileSync, rmSync } = require('node:fs')
const { join } = require('node:path')
const { tmpdir } = require('node:os')
const { once } = require('node:events')

async function fixture() {
  const hits = []
  const server = http.createServer((req, res) => {
    hits.push(req.url)
    if (req.url === '/readyz' || req.url === '/api/info') {
      res.setHeader('Content-Type', 'application/json')
      res.end(
        JSON.stringify(
          req.url === '/readyz'
            ? { status: 'ready' }
            : { ready: true, version: '1.4.0', demo: true, hasSession: false },
        ),
      )
      return
    }
    res.writeHead(200, { 'Content-Type': 'text/html;charset=utf-8' })
    res.end('<!DOCTYPE html><meta charset="utf-8"><title>桌面验收</title><h1>隔离服务</h1>')
  })
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  return { url: 'http://127.0.0.1:' + server.address().port, hits, close: () => server.close() }
}

async function main() {
  const a = await fixture(),
    b = await fixture()
  const dir = mkdtempSync(join(tmpdir(), 'zh-desktop-smoke-'))
  const options = { dir, exe: process.argv[2] || undefined }
  const launchPicker = async () => {
    const instance = await launch({ ...options, args: ['--choose'] })
    try {
      const win = await instance.windowFor('zhiheng-app:')
      await expect(win.locator('#version')).toHaveText('v' + require('../package.json').version)
      return [instance, win]
    } catch (err) {
      await instance.close()
      throw err
    }
  }
  let app, page
  try {
    privateConnection(dir)
    const previous = process.env.ZH_DESKTOP_PREVIOUS_EXE
    if (previous) {
      // Use a throwaway profile shared only by the two packaged versions.
      app = await launch({ dir, exe: previous, args: ['--choose'] })
      const old = await app.windowFor('zhiheng-app:')
      await expect(old.locator('#version')).toHaveText(/^v\d+\.\d+\.\d+$/)
      const from = await old.locator('#version').innerText()
      assert.notEqual(from, 'v' + require('../package.json').version)
      await old.locator('#origin').fill(a.url)
      await old.locator('#page').selectOption('agents')
      await old.locator('#auto').check()
      await old.locator('#enter').click()
      await expect((await app.windowFor(a.url + '/agents')).locator('h1')).toHaveText('隔离服务')
      await app.close()
      app = await launch(options)
      await expect((await app.windowFor(a.url + '/agents')).locator('h1')).toHaveText('隔离服务')
      await app.close()
      console.log('PASS saved connection and page restored from', from, 'to', require('../package.json').version)
    }
    ;[app, page] = await launchPicker()
    await expect(page.getByRole('heading')).toHaveText('连接工作台')
    assert.equal(await page.evaluate(() => typeof window.require), 'undefined')
    for (const invalid of [
      'http://8.8.8.8',
      'http://intranet',
      'https://u:p@example.test',
      'https://127.0.0.1/path',
      'javascript:alert(1)',
    ]) {
      await page.locator('#origin').fill(invalid)
      await page.locator('#enter').click()
      await expect(page.locator('#message')).toContainText('HTTPS 根地址')
    }
    await page.getByText('本机服务', { exact: true }).click()
    await page.locator('#enter').click()
    await expect(page.locator('#message')).toContainText('local.json', { timeout: 10000 })
    await page.getByText('已有服务', { exact: true }).click()
    await page.locator('#origin').fill(a.url)
    await page.locator('#page').selectOption('teams')
    await page.locator('#enter').click()
    const work = await app.windowFor(a.url + '/teams')
    await expect(work.locator('h1')).toHaveText('隔离服务')
    assert.deepEqual(
      await work.evaluate(() => [typeof window.require, typeof window.process, typeof window.desktop]),
      ['undefined', 'undefined', 'undefined'],
    )
    await work.evaluate(() => {
      document.cookie = 'only_a=test; max-age=120; path=/'
      localStorage.setItem('a', 'saved')
    })
    const permitted = await work.evaluate(async (url) => {
      try {
        await fetch(url + '/blocked', { mode: 'no-cors' })
        return true
      } catch {
        return false
      }
    }, b.url)
    assert.equal(permitted, false)
    assert(!b.hits.includes('/blocked'))
    await work.evaluate((url) => {
      location.href = url + '/other'
    }, b.url)
    await work.waitForTimeout(260)
    assert.equal(work.url(), a.url + '/teams')
    assert(!b.hits.includes('/other'))
    console.log('PASS connection picker, local configuration, blocked foreign requests and navigation')
    await app.close()
    app = await launch(options)
    const restored = await app.windowFor(a.url + '/teams')
    assert.equal(
      await restored.evaluate(() => localStorage.getItem('a')),
      process.platform === 'darwin' ? null : 'saved',
    )
    await restored.evaluate(() => {
      document.cookie = 'only_a=test; path=/'
      localStorage.setItem('a', 'saved')
    })
    assert.equal(await restored.evaluate(() => document.cookie), 'only_a=test')
    function reopen() {
      execFileSync(options.exe || defaultExecutable(), ['--user-data-dir=' + dir, '--choose'], {
        timeout: 12000,
        stdio: 'ignore',
      })
      return app.windowFor('zhiheng-app:')
    }
    page = await reopen()
    await expect(page.locator('#origin')).toHaveValue(a.url)
    await page.locator('#origin').fill(b.url)
    await page.locator('#page').selectOption('ask')
    await page.locator('#auto').uncheck()
    await page.locator('#enter').click()
    const second = await app.windowFor(b.url + '/ask')
    // Cookies normally ignore the port. Seeing none here proves isolation
    // between two platform origins even when they share a hostname.
    assert.equal(await second.evaluate(() => document.cookie), '')
    console.log('PASS automatic restore, single instance, page selection, isolated cookies')
    page = await reopen()
    await page.locator('#recent').click()
    await expect(page.locator('#history>div')).toHaveCount(2)
    await page.getByRole('button', { name: '移除连接并清除登录状态 ' + a.url }).click()
    await expect(page.locator('#history>div')).toHaveCount(1)
    const prefs = JSON.parse(readFileSync(join(dir, 'connection', 'connections.json'), 'utf8'))
    assert.deepEqual(prefs.history, [b.url])
    assert.equal(prefs.auto, false)
    await page.locator('#origin').fill(a.url)
    await page.locator('#enter').click()
    const forgotten = await app.windowFor(a.url + '/ask')
    assert.deepEqual(await forgotten.evaluate(() => [document.cookie, localStorage.getItem('a')]), ['', null])
    console.log('PASS recent servers, remove session and offline preferences')
  } finally {
    try {
      await app?.close()
    } finally {
      a.close()
      b.close()
      rmSync(dir, { recursive: true, force: true, maxRetries: 8, retryDelay: 250 })
    }
  }
}
main().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
