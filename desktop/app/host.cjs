'use strict'
const { spawn } = require('node:child_process')
const { join } = require('node:path')

const message = '无法启动知衡组件，请检查安装文件或重新安装。'

function hostEnvironment(env) {
  const result = {}
  // Do not pass shell credentials or a deployment's environment to a desktop instance.
  for (const [name, value] of Object.entries(env)) {
    if (
      /^(PATH|HOME|TMP|TEMP|TMPDIR|USERPROFILE|SYSTEMROOT|WINDIR|LOCALAPPDATA|APPDATA|LANG|LC_ALL|TZ)$/i.test(
        name,
      )
    )
      result[name] = value
  }
  return result
}

function runHost(resources, action, argument, exited) {
  const service = action === 'serve'
  const binary = join(resources, process.platform === 'win32' ? 'zhiheng-host.exe' : 'zhiheng-host')
  const child = spawn(binary, action === '--version' ? [action] : [action, argument], {
    cwd: resources,
    env: hostEnvironment(process.env),
    windowsHide: true,
    shell: false,
    stdio: ['pipe', 'pipe', 'ignore'],
  })
  let closing = false,
    running = false
  const closed = new Promise((resolve) => child.once('close', resolve))
  child.stdin.on('error', () => {})
  const stop = async () => {
    if (!closing) {
      closing = true
      child.stdin.end()
      if (!service) child.kill()
      const timer = setTimeout(() => child.kill(), 15000)
      timer.unref()
      closed.then(() => clearTimeout(timer))
    }
    return closed
  }
  const ready = new Promise((resolve, reject) => {
    let buffer = ''
    const timeout = setTimeout(
      () => fail('操作超时，请检查服务或网络后重试。'),
      service ? 65000 : action.startsWith('download-update:') ? 245000 : 16000,
    )
    function fail(text) {
      clearTimeout(timeout)
      reject(new Error(text))
      void stop()
    }
    child.once('error', () => fail(message))
    child.stdout.setEncoding('utf8')
    child.stdout.on('data', (chunk) => {
      if (running || closing) return
      buffer += chunk
      if (buffer.length > 8192) return fail(message)
      const index = buffer.indexOf('\n')
      if (index === -1) return
      let reply
      try {
        reply = JSON.parse(buffer.slice(0, index))
      } catch {
        return fail(message)
      }
      if (!reply || typeof reply !== 'object') return fail(message)
      if (typeof reply.error === 'string') return fail(reply.error.slice(0, 200))
      clearTimeout(timeout)
      running = true
      resolve(reply)
    })
    child.once('close', () => {
      clearTimeout(timeout)
      if (!running) reject(new Error(message))
      else if (!closing && service) exited?.()
    })
  })
  return { ready, stop, closed }
}
module.exports = { runHost, hostEnvironment }
