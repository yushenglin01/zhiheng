'use strict'
const { chromium } = require('../../web/node_modules/playwright')
const { spawn, execFileSync } = require('node:child_process')
const { join, resolve } = require('node:path')
const { mkdtempSync, mkdirSync, readFileSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { once } = require('node:events')
const { setTimeout: delay } = require('node:timers/promises')

// An elevated Windows runner's temp directory may be owned by Administrators
// and inherit grants for other users. Create a private test profile explicitly.
function privateConnection(dir) {
  const folder = join(dir, 'connection')
  mkdirSync(folder, { mode: 0o700 })
  if (process.platform === 'win32') {
    const script = `
      $ErrorActionPreference = 'Stop'
      $sid = [Security.Principal.WindowsIdentity]::GetCurrent().User
      $acl = [Security.AccessControl.DirectorySecurity]::new()
      $acl.SetOwner($sid)
      $acl.SetAccessRuleProtection($true, $false)
      $acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new(
        $sid, 'FullControl', 'ContainerInherit, ObjectInherit', 'None', 'Allow'))
      Set-Acl -LiteralPath $env:ZH_TEST_PROFILE -AclObject $acl
    `
    execFileSync('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command', script], {
      env: { ...process.env, ZH_TEST_PROFILE: folder },
      timeout: 15000,
    })
  }
  return folder
}

function defaultExecutable() {
  const dist = resolve(__dirname, '../dist/package')
  if (process.platform === 'win32') return join(dist, 'windows-amd64/win-unpacked/知衡.exe')
  return join(
    dist,
    process.arch === 'arm64' ? 'darwin-arm64/mac-arm64' : 'darwin-amd64/mac',
    '知衡.app/Contents/MacOS/知衡',
  )
}

// A Windows GUI process may not write Chromium's diagnostic line to stderr.
// Only read the loopback transport from this test's own temporary profile.
function debugEndpoint(dir) {
  try {
    const [port, path] = readFileSync(join(dir, 'DevToolsActivePort'), 'utf8').trim().split(/\r?\n/)
    if (/^[1-9]\d{0,4}$/.test(port) && +port <= 65535 && /^\/devtools\/browser\/[a-f0-9-]+$/.test(path))
      return 'ws://127.0.0.1:' + port + path
  } catch {}
}

// Use the production package as built. A temporary test-only profile and
// ephemeral loopback debugging socket are passed by this harness only.
async function launch({
  dir = mkdtempSync(join(tmpdir(), 'zh-desktop-')),
  exe = defaultExecutable(),
  args = [],
} = {}) {
  const prior = debugEndpoint(dir)
  const child = spawn(
    exe,
    ['--user-data-dir=' + dir, '--remote-debugging-address=127.0.0.1', '--remote-debugging-port=0', ...args],
    { stdio: ['ignore', 'ignore', 'pipe'] },
  )
  const done = once(child, 'exit')
  let log = ''
  child.stderr.setEncoding('utf8')
  child.stderr.on('data', (chunk) => {
    log = (log + chunk).slice(-5500)
  })
  let browser
  async function close() {
    if (child.exitCode === null && !child.signalCode) {
      try {
        if (browser)
          await Promise.race([
            browser.newBrowserCDPSession().then((cdp) => cdp.send('Browser.close')),
            delay(1600),
          ])
      } catch {}
      if (!(await Promise.race([done.then(() => true), delay(1200, false)]))) child.kill()
      if (!(await Promise.race([done.then(() => true), delay(5000, false)]))) child.kill('SIGKILL')
    }
    await browser?.close().catch(() => {})
  }
  try {
    for (let i = 0; i < 200 && child.exitCode === null && !child.signalCode; i++) {
      const match = log.match(
        /DevTools listening on (ws:\/\/127\.0\.0\.1:\d+\/devtools\/browser\/[a-f0-9-]+)/,
      )
      const endpoint = match?.[1] || debugEndpoint(dir)
      if (endpoint && endpoint !== prior) {
        browser = await chromium.connectOverCDP(endpoint, { timeout: 10000 })
        break
      }
      await delay(80)
    }
    if (!browser) throw new Error('Desktop did not start ' + log.slice(-1300))
    const context = browser.contexts()[0]
    async function windowFor(prefix, timeout = 20000) {
      const until = Date.now() + timeout
      while (Date.now() < until) {
        const p = context.pages().find((p) => !p.isClosed() && p.url().startsWith(prefix))
        if (p) {
          await p.waitForLoadState('domcontentloaded')
          return p
        }
        await delay(100)
      }
      throw new Error(
        'Window missing ' +
          prefix +
          ' ' +
          JSON.stringify(context.pages().map((p) => p.url())) +
          ' ' +
          log.slice(-500),
      )
    }
    return { windowFor, dir, browser, context, close, logs: () => log }
  } catch (err) {
    await close()
    throw err
  }
}
module.exports = { launch, defaultExecutable, privateConnection }
