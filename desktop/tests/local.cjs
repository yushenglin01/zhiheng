'use strict'
// Exercise the native parent/child lifecycle against a disposable PostgreSQL.
// Only Rill's authenticated ping endpoint is substituted for this check.
const { launch } = require('./driver.cjs')
const { execFileSync } = require('node:child_process')
const { randomBytes, randomUUID } = require('node:crypto')
const { mkdtempSync, mkdirSync, writeFileSync, rmSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join } = require('node:path')
const { once } = require('node:events')
const { setTimeout: delay } = require('node:timers/promises')
const assert = require('node:assert/strict')
const http = require('node:http')
const net = require('node:net')

async function main() {
  const dir = mkdtempSync(join(tmpdir(), 'zh-local-'))
  const password = randomBytes(24).toString('hex')
  const name = 'zh-desktop-' + randomUUID()
  function docker(...args) {
    return execFileSync('docker', args, {
      encoding: 'utf8',
      timeout: 50000,
      stdio: ['ignore', 'pipe', 'pipe'],
      env: { ...process.env, POSTGRES_PASSWORD: password },
    }).trim()
  }
  let app,
    db,
    origin,
    engineCalls = 0
  const engine = http.createServer((req, res) => {
    if (req.url === '/v1/ping' && req.headers.authorization) {
      engineCalls++
      res.end('{}')
    } else {
      res.writeHead(404)
      res.end()
    }
  })
  try {
    engine.listen(0, '127.0.0.1')
    await once(engine, 'listening')
    db = docker(
      'run',
      '-d',
      '--rm',
      '--pull=never',
      '--name',
      name,
      '--platform=linux/amd64',
      '--read-only',
      '--user=postgres',
      '--security-opt=no-new-privileges',
      '--cap-drop=ALL',
      '--tmpfs',
      '/tmp:rw,nosuid,nodev,mode=1777,size=270m',
      '--tmpfs',
      '/var/run/postgresql:rw,mode=1777',
      '--env',
      'PGDATA=/tmp/pg',
      '--env',
      'POSTGRES_PASSWORD',
      '--env',
      'POSTGRES_USER=zhiheng_desktop',
      '--env',
      'POSTGRES_DB=zhiheng_desktop',
      '-p',
      '127.0.0.1::5432',
      'zhiheng-pg:18.7-amd64',
    )
    const port = Number(docker('port', name, '5432/tcp').split(':').pop())
    assert(port > 1024)
    for (let i = 0; i < 50; i++) {
      try {
        docker('exec', name, 'pg_isready', '-h', '127.0.0.1', '-U', 'zhiheng_desktop')
        break
      } catch {
        if (i === 49) throw Error('database startup')
        await delay(400)
      }
    }
    const reserve = net.createServer()
    reserve.listen(0, '127.0.0.1')
    await once(reserve, 'listening')
    const privatePort = reserve.address().port
    reserve.close()
    const folder = join(dir, 'connection')
    mkdirSync(folder, { mode: 0o700 })
    const config = {
      publicPort: 0,
      privatePort,
      databasePort: port,
      runtimePort: engine.address().port,
      databasePassword: password,
      adminPassword: randomBytes(20).toString('hex'),
      secret: randomBytes(40).toString('hex'),
      services: {},
    }
    writeFileSync(join(folder, 'local.json'), JSON.stringify(config), { mode: 0o600 })
    app = await launch({ dir })
    const picker = await app.windowFor('zhiheng-app:')
    await picker.getByText('本机服务', { exact: true }).click()
    await picker.locator('#enter').click()
    const page = await app.windowFor('http://127.0.0.1:', 62000).catch(async (err) => {
      if (!picker.isClosed()) console.log('desktop response', await picker.locator('#message').innerText())
      throw err
    })
    origin = new URL(page.url()).origin
    assert(Number(new URL(origin).port) > 0)
    const info = await (await fetch(origin + '/api/info')).json()
    assert(info.ready && !info.demo && engineCalls > 0)
    await page.locator('input[autocomplete=username]').waitFor({ timeout: 14000 })
    console.log(
      'PASS private PostgreSQL, dynamic loopback binding, authenticated engine ping and native login view',
    )
    await app.close()
    app = null
    let released = false
    for (let i = 0; i < 35; i++) {
      try {
        await fetch(origin + '/livez', { signal: AbortSignal.timeout(800) })
      } catch {
        released = true
        break
      }
      await delay(500)
    }
    assert(released, 'backend listener survived closing the desktop')
    console.log('PASS parent exit releases the local service')
  } finally {
    await app?.close()
    engine.close()
    if (db) docker('stop', '--timeout', '6', name)
    rmSync(dir, { force: true, recursive: true, maxRetries: 6 })
  }
}
main().catch((e) => {
  console.error(e.message.slice(0, 800))
  process.exitCode = 1
})
