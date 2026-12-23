import { createHash, randomBytes } from 'node:crypto'
import { withSession } from './sessions.mjs'
import { projectFiles } from './sandbox.mjs'
import { lookup } from 'node:dns/promises'
import { request } from 'node:https'
import { isIPv4 } from 'node:net'
import { access } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { check, clean, text, TaskError } from './common.mjs'

const fromWeb = createRequire(new URL('../../web/package.json', import.meta.url))
function chrome() {
  return fromWeb('playwright').chromium
}
export function executable() {
  return process.platform === 'darwin'
    ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
    : chrome().executablePath()
}
export async function browserReady() {
  try {
    chrome()
    await access(executable())
    return true
  } catch {
    return false
  }
}

export function permittedIP(ip, syntheticDNS = false) {
  if (!isIPv4(ip)) return false
  const [a, b, c] = ip.split('.').map(Number)
  if (a === 0 || a === 10 || a === 127 || a >= 224) return false
  if ((a === 169 && b === 254) || (a === 172 && b >= 16 && b <= 31) || (a === 100 && b >= 64 && b <= 127))
    return false
  if (a === 192 && (b === 168 || b === 0 || (b === 88 && c === 99))) return false
  if (a === 198 && (b === 18 || b === 19)) return syntheticDNS
  return !((a === 198 && b === 51 && c === 100) || (a === 203 && b === 0 && c === 113))
}

export function allowedURL(raw, hosts) {
  check(text(raw, 2000) && URL.canParse(raw) && !raw.includes('\\'), '请检查网页地址')
  const url = new URL(raw)
  check(
    url.protocol === 'https:' &&
      !url.port &&
      !url.username &&
      !url.password &&
      /^([a-z0-9-]+\.)+[a-z]{2,63}$/.test(url.hostname) &&
      !/\.(?:localhost|local|internal|lan|home|arpa|test|invalid|onion)$/.test(url.hostname) &&
      hosts.includes(url.hostname),
    '网页地址不在已开放的 HTTPS 站点内',
  )
  return url
}

// Each origin gets an independent browser context. Chrome has no direct
// network. The worker pins a permitted address and performs TLS itself.
export async function resolveSite(url, settings) {
  const fixture = settings.fixtures?.get(url.hostname)
  if (fixture) return fixture
  check(!url.hostname.endsWith('.example'), '演示站点未开启')
  const { address } = await lookup(url.hostname, { family: 4 })
  check(permittedIP(address, settings.syntheticDNS === true), '拒绝访问私网、回环或保留地址')
  return { address }
}

function exchange(url, pin, signal, budget, session, cookie, post) {
  return new Promise((resolve, reject) => {
    const headers = { 'User-Agent': 'ZhihengBrowser/2.0', 'Accept-Encoding': 'identity', Host: url.host }
    if (session && cookie) headers.Cookie = cookie
    if (post)
      Object.assign(headers, {
        'Content-Type': 'multipart/form-data; boundary=' + post.boundary,
        'Content-Length': post.body.length,
        Origin: url.origin,
      })
    const req = request(
      url,
      {
        agent: false,
        family: 4,
        signal,
        servername: url.hostname,
        ca: pin.ca,
        port: pin.port || 443,
        method: post ? 'POST' : 'GET',
        lookup: (_host, _opts, cb) => cb(null, pin.address, 4),
        headers,
      },
      (res) => {
        const returned = {
          'content-type': res.headers['content-type'] || 'application/octet-stream',
          'content-security-policy':
            "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; connect-src 'self'; form-action 'self'; img-src 'none'; object-src 'none'; frame-src 'none'; worker-src 'none'; base-uri 'self'",
          'referrer-policy': 'no-referrer',
          'cache-control': 'no-store',
        }
        if (session && res.headers['set-cookie']?.length) {
          returned['set-cookie'] = res.headers['set-cookie']
            .filter(
              (x) =>
                !/(?:^|;)\s*domain=/i.test(x) ||
                x
                  .split(';')
                  .filter((v) => /^domain=/i.test(v.trim()))
                  .every(
                    (v) =>
                      v
                        .trim()
                        .toLowerCase()
                        .replace(/^domain=\.?/, '') === url.hostname,
                  ),
            )
            .join('\n')
        }
        const code = res.statusCode || 502
        if (
          (code >= 300 && code < 400) ||
          (res.headers['content-encoding'] && res.headers['content-encoding'] !== 'identity')
        ) {
          res.resume()
          reject(new TaskError('请使用最终 HTTPS 地址，网页跳转或编码不受支持'))
          return
        }
        const chunks = []
        res.on('error', reject)
        res.on('data', (bytes) => {
          budget.bytes -= bytes.length
          if (budget.bytes < 0) res.destroy(new TaskError('网页加载超过 6 MB'))
          else chunks.push(bytes)
        })
        res.on('end', () => resolve({ status: code, headers: returned, body: Buffer.concat(chunks) }))
      },
    )
    req.on('error', reject)
    req.setTimeout(8000, () => req.destroy(new TaskError('网页请求超时')))
    req.end(post?.body)
  })
}

export function validateSteps(steps, settings = {}) {
  check(Array.isArray(steps) && steps.length <= 8)
  let sent = false
  for (const { action, selector, value, destination } of steps) {
    if (action === 'open') {
      check(settings.workspaceHosts && selector === undefined && destination === undefined)
      allowedURL(value, settings.workspaceHosts)
      continue
    }
    check(text(selector, 240) && selector.trim() && !selector.includes('>>') && !/[\r\n]/.test(selector))
    check(['read', 'wait', 'click', 'press', 'fill', 'upload'].includes(action))
    if (action === 'upload') {
      check(!sent && settings.uploadTargets?.includes(destination) && text(value, 180) && value.trim())
      allowedURL(destination, settings.workspaceHosts)
      sent = true
      continue
    }
    check(destination === undefined)
    if (action === 'fill') check(text(value, 500))
    else if (action === 'press') check(['Enter', 'Escape', 'Tab', 'ArrowDown', 'ArrowUp'].includes(value))
    else check(value === undefined)
  }
}

async function filePart(locator, attachment, step, origin) {
  check(
    attachment?.name === step.value && new URL(step.destination).origin === origin,
    '文件或上传地址与本步不符',
  )
  projectFiles({ [attachment.name]: attachment.data })
  const filename = attachment.name.split('/').at(-1)
  const buffer = Buffer.from(attachment.data, 'base64')
  const hash = createHash('sha256').update(buffer).digest('hex')
  check(buffer.length && hash === attachment.sha256, '项目文件已变化')
  const form = await locator.evaluate((el) => ({
    input: el.tagName === 'INPUT' && el.type === 'file' && !el.disabled,
    name: el.name,
    action: el.form?.action,
    method: el.form?.method,
    encoding: el.form?.enctype,
  }))
  check(
    form.input &&
      form.action === step.destination &&
      form.method === 'post' &&
      form.encoding === 'multipart/form-data' &&
      /^[a-zA-Z][a-zA-Z0-9_-]{0,70}$/.test(form.name),
    '请核对文件选择器、multipart 表单和获准的提交地址',
  )
  // Read only the approved input's metadata. Keep bytes out of the DOM
  // and its event handlers. Build one file part for the exact endpoint.
  const mimeType = 'application/octet-stream'
  const boundary = 'zh' + randomBytes(18).toString('hex')
  const body = Buffer.concat([
    Buffer.from(
      '--' +
        boundary +
        '\r\nContent-Disposition: form-data; name="' +
        form.name +
        '"; filename="' +
        filename +
        '"\r\nContent-Type: ' +
        mimeType +
        '\r\n\r\n',
    ),
    buffer,
    Buffer.from('\r\n--' + boundary + '--\r\n'),
  ])
  return { boundary, body, hash, count: buffer.length }
}

export async function browse(args, signal, settings) {
  return withSession(settings, args, (profile) => visit(args, signal, settings, profile))
}
async function visit({ url: raw, steps = [], attachment, workspace }, signal, settings, profile) {
  const hosts = workspace ? settings.workspaceHosts : settings.hosts
  check(workspace || (!profile && !attachment))
  validateSteps(steps, workspace ? settings : {})
  check(steps.some((s) => s.action === 'upload') === Boolean(attachment))
  const start = allowedURL(raw, hosts)
  if (profile) check(settings.sessionHosts?.includes(start.hostname), '登录会话未授权给此站点')
  signal.throwIfAborted()
  const browser = await chrome().launch({
    executablePath: executable(),
    headless: true,
    chromiumSandbox: true,
    timeout: 9000,
    args: [
      '--proxy-server=http://127.0.0.1:9',
      '--proxy-bypass-list=<-loopback>',
      '--disable-quic',
      '--host-resolver-rules=MAP * ~NOTFOUND',
      '--force-webrtc-ip-handling-policy=disable_non_proxied_udp',
      '--disable-background-networking',
      '--disable-extensions',
      '--disable-sync',
      '--disable-default-apps',
    ],
  })
  const close = () => browser.close().catch(() => {})
  signal.addEventListener('abort', close, { once: true })
  let index = 0,
    blocked
  const budget = { bytes: 6 * 1024 * 1024, requests: 50 }
  const sessions = new Map()
  const visits = []
  async function open(url) {
    const pin = await resolveSite(url, settings)
    const site =
      profile && settings.sessionHosts?.includes(url.hostname) ? await profile.forSite(url.hostname) : null
    let context = sessions.get(url.origin)?.context
    if (!context) {
      context = await browser.newContext({
        serviceWorkers: 'block',
        acceptDownloads: false,
        permissions: [],
        viewport: { width: 1280, height: 880 },
        storageState: site?.state,
      })
      sessions.set(url.origin, { context, site })
    }
    const page = await context.newPage()
    visits.push({ host: url.hostname, session: !!site, restored: !!site?.state })
    page.on('popup', (other) => void other.close().catch(() => {}))
    page.on('dialog', (dialog) => void dialog.dismiss().catch(() => {}))
    let sending
    if (context.pages().length === 1) {
      await context.routeWebSocket('**/*', (ws) => ws.close())
      // Block requests from popups, frames and pages with no route.
      await context.route('**/*', (route) => route.abort().catch(() => {}))
    }
    await page.route('**/*', async (route) => {
      const entry = route.request()
      const nav = entry.isNavigationRequest()
      try {
        const target = allowedURL(entry.url(), [url.hostname])
        check(
          target.origin === url.origin &&
            entry.method() === 'GET' &&
            ['document', 'script', 'stylesheet', 'fetch', 'xhr'].includes(entry.resourceType()) &&
            entry.frame() === page.mainFrame() &&
            --budget.requests >= 0,
          '仅允许同站请求，请使用跨站打开操作',
        )
        const post = nav && sending && target.href === sending.destination ? sending.part : null
        if (post) sending = undefined
        const cookie = site ? await entry.headerValue('cookie') : null
        const response = await exchange(target, pin, signal, budget, site, cookie, post)
        if (nav)
          check(
            response.status >= 200 &&
              response.status < 300 &&
              /^(text\/html|text\/plain|application\/xhtml\+xml|application\/json)\b/i.test(
                response.headers['content-type'],
              ),
            '网页或上传回执不可读',
          )
        await route.fulfill(response)
      } catch (e) {
        if (nav) blocked = e instanceof TaskError ? e : new TaskError('网页请求失败，请检查站点或网络')
        await route.abort().catch(() => {})
      }
    })
    page.setDefaultTimeout(4000)
    const go = (address) => page.goto(address, { waitUntil: 'domcontentloaded', timeout: 13000 })
    await go(url.href)
    return {
      page,
      origin: url.origin,
      async send(destination, part) {
        sending = { destination, part }
        await go(destination)
        check(!sending, '未能提交文件')
      },
    }
  }
  try {
    signal.throwIfAborted()
    let view = await open(start)
    const trace = []
    for (const step of steps) {
      const { action, selector, value, destination } = step
      index++
      signal.throwIfAborted()
      if (action === 'open') {
        const next = allowedURL(value, hosts)
        view = await open(next)
        trace.push({ action, selector: next.hostname })
        continue
      }
      const target = view.page.locator('css=' + selector).first()
      const record = { action, selector }
      if (action === 'read') record.text = clean(await target.innerText(), 900)
      if (action === 'click') await target.click()
      if (action === 'wait') await target.waitFor({ state: 'visible' })
      if (action === 'fill') {
        const kind = await target.getAttribute('type')
        check(!['password', 'file', 'hidden'].includes(kind?.toLowerCase()), '不允许填写密码、文件或隐藏字段')
        await target.fill(value)
      }
      if (action === 'press') await target.press(value)
      if (action === 'upload') {
        const part = await filePart(target, attachment, step, view.origin)
        await view.send(destination, part)
        Object.assign(record, { file: value, destination, sha256: part.hash, bytes: part.count })
      }
      if (blocked) throw blocked
      trace.push(record)
    }
    const page = view.page
    await page.waitForLoadState('domcontentloaded')
    const end = allowedURL(page.url(), [new URL(view.origin).hostname])
    // Keep redirect state, codes and fragment data out of history and model input.
    if (profile) {
      end.search = ''
      end.hash = ''
    }
    if (blocked) throw blocked
    const title = clean(await page.title(), 240)
    const reads = trace.filter((s) => s.action === 'read').map((s) => s.text)
    const body = reads.length ? reads.join('\n\n') : clean(await page.locator('body').innerText(), 4000)
    signal.throwIfAborted()
    for (const { site, context } of sessions.values()) if (site) await site.save(context)
    return {
      text: [title, end.href, body].filter(Boolean).join('\n'),
      structured: { kind: 'browser', title, url: end.href, trace, ...(workspace ? { visits } : {}) },
    }
  } catch (e) {
    if (blocked) throw blocked
    if (e instanceof TaskError) throw e
    throw new TaskError(
      index ? '第 ' + index + ' 步未完成，请检查选择器、站点范围和加载状态' : '网页打开失败或超时',
      { cause: e },
    )
  } finally {
    signal.removeEventListener('abort', close)
    await close()
  }
}
