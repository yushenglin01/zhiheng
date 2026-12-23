import { spawn, execFile } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { readFile } from 'node:fs/promises'
import { createHash, randomBytes } from 'node:crypto'
import { join } from 'node:path'
import { promisify } from 'node:util'
import { check, clean, text, TaskError } from './common.mjs'

export const image = 'python@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e'
const runDocker = promisify(execFile)

// This constant runs in the guest. Script and stdin travel on the pipe,
// never as command-line options, host paths or shell interpolations.
const bootstrap = String.raw`import json, os, sys
job = json.load(sys.stdin)
with open('/work/input', 'wb') as data:
    data.write(job['stdin'].encode('utf-8'))
with open('/work/script', 'wb') as script:
    script.write(job['code'].encode('utf-8'))
sys.stdin.close()
fd = os.open('/work/input', os.O_RDONLY)
os.dup2(fd, 0)
argv = ['/bin/sh'] if job['language'] == 'sh' else ['/usr/local/bin/python', '-I', '-B', '-u']
os.execv(argv[0], argv + ['/work/script'])
`

const projectGuest = readFileSync(new URL('./project_guest.py', import.meta.url), 'utf8')
export function sandboxArgs(name, advanced = false) {
  return [
    'run',
    '--rm',
    '--init',
    '-i',
    '--name',
    name,
    '--pull=never',
    '--network=none',
    '--read-only',
    '--cap-drop=ALL',
    '--security-opt=no-new-privileges',
    '--user=65534:65534',
    '--cpus=0.5',
    '--pids-limit=32',
    '--memory=128m',
    '--memory-swap=128m',
    '--ulimit=nofile=64:64',
    '--ulimit=core=0:0',
    '--tmpfs=/work:rw,noexec,nosuid,nodev,size=16m,mode=1777',
    '--workdir=/work',
    '-e',
    'HOME=/work',
    '-e',
    'TMPDIR=/work',
    image,
    '/bin/busybox',
    'timeout',
    '-s',
    'KILL',
    '10',
    '/usr/local/bin/python',
    '-I',
    '-B',
    '-c',
    advanced ? projectGuest : bootstrap,
  ]
}

export async function sandboxReady() {
  try {
    await runDocker('docker', ['image', 'inspect', image, '--format', '{{.Id}}'], { timeout: 3000 })
    return true
  } catch {
    return false
  }
}

const digest = (bytes) => createHash('sha256').update(bytes).digest('hex')

export function projectFiles(files) {
  check(files && typeof files === 'object' && !Array.isArray(files) && Object.keys(files).length <= 32)
  let total = 0
  const paths = new Set()
  const directories = new Set()
  for (const [key, data] of Object.entries(files)) {
    const lower = key.toLowerCase()
    check(!paths.has(lower) && !directories.has(lower), '项目路径冲突')
    paths.add(lower)
    for (let i = lower.indexOf('/'); i !== -1; i = lower.indexOf('/', i + 1)) {
      const dir = lower.slice(0, i)
      check(!paths.has(dir), '项目路径冲突')
      directories.add(dir)
    }
    check(
      Buffer.byteLength(key) <= 180 &&
        !key.includes('..') &&
        key.split('/').length <= 6 &&
        key
          .split('/')
          .every(
            (part) =>
              /^[\p{Script=Han}a-zA-Z0-9_][\p{Script=Han}a-zA-Z0-9_. -]{0,79}$/u.test(part) &&
              !/[ .]$/.test(part) &&
              !['__proto__', 'prototype', 'constructor'].includes(part),
          ),
      '请使用普通相对路径保存文件',
    )
    check(typeof data === 'string' && data.length <= 262144)
    const bytes = Buffer.from(data, 'base64')
    total += bytes.length
    check(
      bytes.toString('base64') === data && bytes.length <= 192 * 1024 && total <= 256 * 1024,
      '项目文件无效或超出限制',
    )
  }
  return files
}

async function dependencies(pins, settings) {
  const wheels = {}
  check(pins && Object.keys(pins).length <= 6)
  let total = 0
  for (const [key, hash] of Object.entries(pins)) {
    const record = settings.wheels?.[key]
    check(
      record &&
        record.sha256 === hash &&
        /^[a-zA-Z0-9_.]+-[a-zA-Z0-9.]+-py3-none-any\.whl$/.test(record.file),
      '依赖未获批准',
    )
    const bytes = await readFile(join(settings.root, 'wheels', record.file)).catch(() => null)
    check(bytes && digest(bytes) === hash, '离线依赖缺失或校验失败')
    total += bytes.length
    check(total <= 2 * 1024 * 1024, '依赖包合计超过 2 MiB')
    wheels[record.file] = bytes.toString('base64')
  }
  return wheels
}

export async function sandbox(args, signal, settings = {}) {
  const { language, code, stdin = '', argv = [], files, pins = {}, script, sourceHash } = args
  const advanced = Boolean(args.project || script || argv.length || Object.keys(pins).length)
  if (script)
    check(
      /:scripts\/.+\.(py|sh)$/.test(script) &&
        digest(code) === sourceHash &&
        Buffer.byteLength(code) <= 16384 &&
        (script.endsWith('.py') ? language === 'python' : language === 'sh'),
      '技能脚本内容已变更',
    )
  check(
    ['sh', 'python'].includes(language) &&
      text(code, script ? 16384 : 2000) &&
      code.trim() &&
      text(stdin, 2000),
  )
  check(Array.isArray(argv) && argv.length <= 12 && argv.every((x) => text(x, 240)))
  check(Boolean(files) === Boolean(args.project))
  const job = { language, code, stdin }
  if (advanced)
    Object.assign(job, {
      argv,
      files: projectFiles(files ?? {}),
      save: Boolean(files),
      wheels: await dependencies(pins, settings),
    })
  signal.throwIfAborted()
  const name = 'zh-tool-' + randomBytes(16).toString('hex')
  const start = Date.now()
  const proc = spawn('docker', sandboxArgs(name, advanced), { stdio: ['pipe', 'pipe', 'pipe'] })
  let error
  const stop = (message) => {
    if (error) return
    error = new TaskError(message)
    proc.kill('SIGKILL')
  }
  const abort = () => stop('脚本已取消')
  const timer = setTimeout(() => stop('脚本运行超时，已终止沙箱'), 14500)
  signal.addEventListener('abort', abort, { once: true })
  const stdout = []
  const stderr = []
  let total = 0
  const collect = (target) => (block) => {
    total += block.length
    if (total > (advanced ? 560000 : 16000)) stop('标准输出和错误输出合计超过 16 KB，沙箱已停止')
    else target.push(block)
  }
  proc.stdout.on('data', collect(stdout))
  proc.stderr.on('data', collect(stderr))
  proc.stdin.on('error', () => {}) // Docker may fail before consuming stdin.
  const exit = new Promise((resolve) => {
    proc.once('close', resolve)
    proc.once('error', () => resolve(null))
  })
  proc.stdin.end(JSON.stringify(job))
  const status = await exit
  clearTimeout(timer)
  signal.removeEventListener('abort', abort)
  if (error || status === null) {
    // Use only the per-job random name. BusyBox also enforces a deadline if
    // Docker temporarily loses its connection to the worker.
    await runDocker('docker', ['rm', '--force', name], { timeout: 3500 }).catch(() => {})
    throw error ?? new TaskError('无法启动隔离容器，请检查 Docker')
  }
  check(
    (status !== 125 && status !== 126 && status !== 127) ||
      !Buffer.concat(stderr).toString().startsWith('docker:'),
    '无法启动隔离容器，请确认 Docker 和固定版本的镜像可用',
  )
  let out = clean(Buffer.concat(stdout).toString(), 11000)
  let err = clean(Buffer.concat(stderr).toString(), 11000)
  let changed
  if (advanced && status === 0) {
    let reply
    try {
      reply = JSON.parse(Buffer.concat(stdout).toString())
    } catch {
      throw new TaskError('项目运行输出格式无效')
    }
    check(reply.error !== 'install', '离线依赖未能安装，请核对版本和包格式')
    check(reply.error !== 'limit', '标准输出和错误输出合计超过 16 KB')
    check(Number.isInteger(reply.status), '项目仅支持普通文件，禁止链接、特殊路径或超限文件')
    out = clean(reply.out, 11000)
    err = clean(reply.err, 11000)
    check(
      reply.status === 0,
      '脚本退出码 ' + reply.status + '。' + (err || out).replace(/\s+/g, ' ').slice(0, 240),
    )
    if (files) changed = projectFiles(reply.files)
  }
  check(status !== 137, '脚本达到运行时间或内存上限，沙箱已停止')
  check(status === 0, '脚本退出码 ' + status + '。' + (err || out).replace(/\s+/g, ' ').slice(0, 240))
  const durationMs = Date.now() - start
  return {
    text: [out || '运行完成，未产生标准输出', err && '标准错误\n' + err].filter(Boolean).join('\n\n'),
    structured: {
      kind: 'sandbox',
      language,
      exitCode: status,
      durationMs,
      ...(script ? { script, sourceHash } : {}),
      ...(Object.keys(pins).length ? { packages: Object.keys(pins) } : {}),
      ...(changed ? { project: args.project, paths: Object.keys(changed).sort() } : {}),
    },
    ...(changed ? { files: changed } : {}),
  }
}
