import { readFileSync, statSync } from 'node:fs'
import { createHmac, randomBytes, timingSafeEqual } from 'node:crypto'
import { request } from 'node:http'
import { dirname, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { browse, browserReady } from './browser.mjs'
import { search } from './search.mjs'
import { withSession } from './sessions.mjs'
import { demoSites } from './demo-sites.mjs'
import { sandbox, sandboxReady } from './sandbox.mjs'
import { listSkills, inspectSkill } from './market.mjs'
import { check, TaskError } from './common.mjs'

// A separate operator-owned file keeps other service credentials out of
// this process. No CLI token, remote URL, local model or listening socket.
const file = process.argv[2]
check(file && statSync(file).isFile() && (statSync(file).mode & 0o077) === 0, '请指定仅本人可读的配置文件')
const settings = JSON.parse(readFileSync(file, 'utf-8'))
check(
  /^[0-9a-f]{64}$/.test(settings.key) &&
    Number.isInteger(settings.port) &&
    settings.port > 0 &&
    settings.port <= 65535 &&
    Array.isArray(settings.hosts),
  '请检查配对配置',
)
settings.root = dirname(resolve(file))
if (settings.demoSites === true) settings.fixtures = await demoSites(settings)
const key = Buffer.from(settings.key, 'hex')
function sign(op, nonce, body) {
  return createHmac('sha256', key)
    .update(op + '\n' + nonce + '\n')
    .update(body)
    .digest()
}

function call(op, args, signal) {
  const body = Buffer.from(JSON.stringify(args))
  const nonce = Math.floor(Date.now() / 1000) + '.' + randomBytes(16).toString('hex')
  return new Promise((resolve, reject) => {
    const req = request(
      {
        hostname: '127.0.0.1',
        port: settings.port,
        method: 'POST',
        path: '/api/tool-worker/' + op,
        headers: {
          'Content-Type': 'application/json',
          'Content-Length': body.length,
          'X-Worker-Nonce': nonce,
          'X-Worker-Mac': sign(op, nonce, body).toString('hex'),
        },
        signal: AbortSignal.any([signal, AbortSignal.timeout(op === 'claim' ? 17000 : 5000)]),
      },
      (res) => {
        let size = 0
        const bytes = []
        res.on('data', (block) => {
          size += block.length
          if (size > 1024 * 1024) res.destroy(new Error('Over limit'))
          else bytes.push(block)
        })
        res.on('error', reject)
        res.on('end', () => {
          try {
            const raw = Buffer.concat(bytes)
            const mac = Buffer.from(String(res.headers['x-worker-mac'] || ''), 'hex')
            check(
              res.statusCode === 200 &&
                mac.length === 32 &&
                timingSafeEqual(sign('reply/' + op, nonce, raw), mac),
            )
            resolve(JSON.parse(raw.toString()))
          } catch (e) {
            reject(e)
          }
        })
      },
    )
    req.on('error', reject)
    req.end(body)
  })
}

async function dispatch({ kind, args }, signal) {
  switch (kind) {
    case 'probe':
      return args.kind === 'browser'
        ? browserReady()
        : args.kind === 'sandbox'
          ? sandboxReady()
          : args.kind === 'web_search'
    case 'web_search':
      return search(args, signal)
    case 'browser':
      return browse(args, signal, settings)
    case 'session_forget':
      return withSession(settings, args, async (session) => {
        await session.clear()
        return true
      })
    case 'sandbox':
      return sandbox(args, signal, settings)
    case 'market_search':
      return listSkills(args, signal)
    case 'market_preview':
      return inspectSkill(args, signal)
    default:
      throw new TaskError('未知工具类型')
  }
}

const shutdown = new AbortController()
process.on('SIGINT', () => shutdown.abort())
process.on('SIGTERM', () => shutdown.abort())

async function execute(job) {
  const { id, until } = job
  const remaining = until - Date.now()
  if (!/^[a-f0-9]{40}$/.test(id) || !Number.isSafeInteger(until) || remaining <= 0 || remaining > 46000)
    return
  const task = new AbortController()
  const signal = AbortSignal.any([task.signal, shutdown.signal, AbortSignal.timeout(remaining)])
  const alive = async () => {
    try {
      if (await call('active', { id }, signal)) return
    } catch {
      /* stop the job on disconnection */
    }
    task.abort()
  }
  const timer = setInterval(alive, 1500)
  const reply = { id }
  try {
    reply.data = await dispatch(job, signal)
  } catch (e) {
    reply.error = e instanceof TaskError ? e.message.trim() : '执行失败，请检查工具环境和输入参数'
  } finally {
    clearInterval(timer)
  }
  if (!signal.aborted) await call('result', reply, shutdown.signal)
}

async function pull() {
  let failed = false
  while (!shutdown.signal.aborted) {
    try {
      const job = await call('claim', {}, shutdown.signal)
      if (failed) console.info('工具执行器已恢复连接')
      failed = false
      if (job) await execute(job)
    } catch {
      if (shutdown.signal.aborted) break
      if (!failed) console.error('工具执行器无法配对，等待本地服务')
      failed = true
      await delay(3000)
    }
  }
}
await Promise.all([pull(), pull()])
