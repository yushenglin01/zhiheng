// Optional operator-assisted interactive sign-in to one approved HTTPS
// origin. Starts fresh. No password fields, state data or tokens travel
// through the application, CLI arguments, terminal, or model prompt.
import { chromium } from '../../web/node_modules/playwright/index.mjs'
import { readFileSync, statSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { createInterface } from 'node:readline/promises'
import { allowedURL, executable, resolveSite } from './browser.mjs'
import { check } from './common.mjs'
import { withSession } from './sessions.mjs'

const [file, owner, profile, raw] = process.argv.slice(2)
check(
  file && process.stdin.isTTY && (statSync(file).mode & 0o077) === 0,
  '请在执行器终端指定配对文件、本人用户编号、会话名和登录页',
)
const settings = JSON.parse(readFileSync(file, 'utf8'))
settings.root = dirname(resolve(file))
const url = allowedURL(raw, settings.sessionHosts ?? [])
check(!url.search && !url.hash, '请使用不含私密参数的登录页')
const { address } = await resolveSite(url, settings)
const rl = createInterface({ input: process.stdin, output: process.stdout })
let browser
try {
  console.log('确认将登录会话授权给知衡用户 #' + owner + ' · ' + profile + ' · ' + url.origin)
  check((await rl.question('核对上述身份后输入 CONFIRM 继续 > ')) === 'CONFIRM', '已取消')
  browser = await chromium.launch({
    executablePath: executable(),
    headless: false,
    chromiumSandbox: true,
    args: [
      '--disable-quic',
      '--disable-background-networking',
      '--disable-sync',
      '--disable-extensions',
      '--force-webrtc-ip-handling-policy=disable_non_proxied_udp',
      '--no-proxy-server',
      '--host-resolver-rules=MAP ' + url.hostname + ' ' + address + ', MAP * ~NOTFOUND',
    ],
  })
  const context = await browser.newContext({
    acceptDownloads: false,
    serviceWorkers: 'block',
    permissions: [],
  })
  await context.routeWebSocket('**/*', (ws) => ws.close())
  await context.route('**/*', (route) => {
    const req = route.request()
    const dest = new URL(req.url())
    return dest.origin === url.origin && ['GET', 'POST', 'OPTIONS', 'HEAD'].includes(req.method())
      ? route.continue()
      : route.abort()
  })
  const page = await context.newPage()
  await page.goto(url.href, { waitUntil: 'domcontentloaded' })
  check(
    (await rl.question('请在新窗口内自行登录，确认页面显示正确的账号后输入 SAVE 授权，其他输入取消 > ')) ===
      'SAVE',
    '已取消',
  )
  check(new URL(page.url()).origin === url.origin)
  await withSession(settings, { owner, profile }, async (session) => {
    const site = await session.forSite(url.hostname)
    await site.save(context, true)
    check((await session.forSite(url.hostname)).state, '未找到可复用的安全会话')
  })
  console.log('已保存独立会话，最多 12 小时。在知衡的网页工具中可提前清除。')
} finally {
  await browser?.close()
  rl.close()
}
