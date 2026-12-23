// Explicit, loopback-only HTTPS fixtures for synthetic UI acceptance. No
// user-configurable DNS override, ports, credentials or forwarding endpoints.
import { createServer } from 'node:https'
import { createHash, createHmac, timingSafeEqual } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'

const portal = 'session.zhiheng.example'
const inbox = 'files.zhiheng.example'
export async function demoSites(settings) {
  const ca = readFileSync(join(settings.root, 'fixtures', 'cert.pem'))
  const key = readFileSync(join(settings.root, 'fixtures', 'key.pem'))
  const session = createHmac('sha256', settings.key).update('demo-example-only').digest('hex')
  const server = createServer({ cert: ca, key }, async (req, res) => {
    function page(text, code = 200) {
      res.writeHead(code, { 'Content-Type': 'text/html; charset=utf-8', 'Cache-Control': 'no-store' })
      res.end('<!doctype html><title>合成协作演示</title><h1>测试工作台</h1>' + text)
    }
    const host = req.headers.host
    if (host === portal && req.method === 'GET') {
      if (req.url === '/start') return page('<a id="signin" href="/login">登录合成测试账号</a>')
      if (req.url === '/login') {
        res.setHeader(
          'Set-Cookie',
          'demo_session=' + session + '; HttpOnly; Secure; SameSite=Lax; Path=/; Max-Age=3600',
        )
        return page('<div id="account">合成审核员已登录</div>')
      }
      const a = Buffer.from(req.headers.cookie || ''),
        b = Buffer.from('demo_session=' + session)
      if (req.url === '/desk' && a.length === b.length && timingSafeEqual(a, b))
        return page('<p id="ticket">合成工单 HX-417，交付数量 14500 件。</p>')
      return page('<p id="signin-required">请先登录</p>')
    }
    if (host !== inbox || req.headers.cookie) return page('拒绝请求', 403)
    if (req.url === '/inbox' && req.method === 'GET') {
      return page(
        '<form method="post" enctype="multipart/form-data" action="/submit"><input type="file" name="report" id="report"></form><p id="site">文件接收站，未携带其他站点的登录状态。</p>',
      )
    }
    if (req.url === '/submit' && req.method === 'POST') {
      const boundary = req.headers['content-type']?.match(
        /^multipart\/form-data; boundary=([a-zA-Z0-9-]+)$/,
      )?.[1]
      if (!boundary || Number(req.headers['content-length']) > 210000) return page('内容无效', 400)
      const chunks = []
      let total = 0
      for await (const part of req) {
        total += part.length
        if (total > 210000) return page('超限', 413)
        chunks.push(part)
      }
      const body = Buffer.concat(chunks)
      const prefix = body.indexOf('\r\n\r\n')
      const suffix = body.lastIndexOf('\r\n--' + boundary + '--')
      if (
        prefix < 0 ||
        suffix <= prefix + 4 ||
        !body.subarray(0, prefix).toString().includes('name="report"')
      )
        return page('请选择文件', 400)
      const file = body.subarray(prefix + 4, suffix)
      return page(
        '<p id="receipt">合成文件已收取 ' +
          file.length +
          ' 字节，SHA-256 ' +
          createHash('sha256').update(file).digest('hex') +
          '</p>',
      )
    }
    page('无此页面', 404)
  })
  await new Promise((resolve, reject) => {
    server.once('error', reject)
    server.listen(0, '127.0.0.1', resolve)
  })
  server.unref()
  return new Map(
    [portal, inbox].map((host) => [host, { ca, port: server.address().port, address: '127.0.0.1' }]),
  )
}
