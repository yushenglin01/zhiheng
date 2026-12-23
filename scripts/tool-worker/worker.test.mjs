import test from 'node:test'
import assert from 'node:assert/strict'
import { createHash, randomBytes } from 'node:crypto'
import { mkdtemp, mkdir, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { execFileSync } from 'node:child_process'
import { withSession } from './sessions.mjs'
import { demoSites } from './demo-sites.mjs'
import { allowedURL, browse, permittedIP, validateSteps } from './browser.mjs'
import { parseResults } from './search.mjs'
import { verifyDocument } from './market.mjs'
import { image, projectFiles, sandbox, sandboxArgs, sandboxReady } from './sandbox.mjs'

test('browser limits hosts, IP ranges and actions', () => {
  const hosts = ['docs.python.org']
  assert.equal(allowedURL('https://docs.python.org/3/', hosts).hostname, hosts[0])
  for (const url of [
    'file:///tmp/sample',
    'https://localhost',
    'https://10.0.0.1',
    'https://[::1]',
    'http://docs.python.org',
    'https://user@docs.python.org',
    'https://docs.python.org:8000',
    'https://docs.python.org.example.net',
  ]) {
    assert.throws(() => allowedURL(url, hosts))
  }
  for (const ip of [
    '::1',
    '::ffff:127.0.0.1',
    '0.0.0.0',
    '10.0.0.1',
    '100.64.0.1',
    '169.254.1.1',
    '172.16.0.1',
    '127.0.0.1',
    '192.168.1.1',
    '224.0.0.1',
    '203.0.113.2',
  ]) {
    assert.equal(permittedIP(ip, true), false, ip)
  }
  assert.equal(permittedIP('198.18.0.1'), false)
  assert.equal(permittedIP('198.18.0.1', true), true)
  assert.equal(permittedIP('1.1.1.1'), true)
  const step = { action: 'read', selector: 'title' }
  validateSteps([step, { action: 'fill', selector: 'input', value: 'test' }])
  for (const steps of [
    Array(9).fill(step),
    [{ action: 'evaluate', selector: 'body' }],
    [{ ...step, selector: 'x >> y' }],
    [{ ...step, value: 'x' }],
    [{ action: 'press', selector: 'input', value: 'Control+V' }],
  ]) {
    assert.throws(() => validateSteps(steps))
  }
})

test('parse Exa SSE and ignore unsafe or duplicate results', () => {
  const text = [
    'Title: Docs',
    'URL: https://docs.python.org/',
    'Published: N/A',
    'Highlights:',
    'Python manuals',
    'Title: Other',
    'URL: javascript:void(0)',
    'Title: Duplicate',
    'URL: https://docs.python.org/',
    'Title: Last',
    'URL: https://go.dev/',
    'Highlights:',
    'Go',
  ].join('\n')
  const msg = JSON.stringify({ id: 1, result: { content: [{ type: 'text', text }] } })
  assert.deepEqual(parseResults('event: message\ndata: ' + msg + '\n', 3), [
    { title: 'Docs', url: 'https://docs.python.org/', snippet: 'Python manuals' },
    { title: 'Last', url: 'https://go.dev/', snippet: 'Go' },
  ])
  assert.equal(parseResults(msg, 1).length, 1)
  assert.throws(() => parseResults('data: {"error":"failed"}', 1))
})

test('market verification uses exact bytes including non-ASCII and newlines', () => {
  const raw = Buffer.from('技能\r\n')
  const file = { size: raw.length, sha256: createHash('sha256').update(raw).digest('hex') }
  assert.equal(verifyDocument(raw, file), raw.toString())
  assert.throws(() => verifyDocument(Buffer.from('示例\r\n'), file))
  assert.throws(() => verifyDocument(raw, { ...file, size: 3 }))
})

test('sandbox command is fixed and has no bind or host network', async () => {
  const args = sandboxArgs('job')
  for (const flag of [
    '--rm',
    '--init',
    '--network=none',
    '--user=65534:65534',
    '--read-only',
    '--cap-drop=ALL',
    '--security-opt=no-new-privileges',
    '--memory=128m',
    '--pull=never',
    image,
  ])
    assert.ok(args.includes(flag))
  assert.match(image, /^python@sha256:[0-9a-f]{64}$/)
  assert.ok(!args.some((a) => ['--mount', '--volume', '-v', '--privileged', '--network=host'].includes(a)))
  await assert.rejects(sandbox({ language: 'unknown', code: 'ignored' }, new AbortController().signal))
})

const real = { skip: process.env.ZH_SANDBOX_TEST !== '1' }
test('Docker integration isolates jobs, honors stdin and reports failure', real, async () => {
  assert.ok(await sandboxReady())
  const run = (language, code, stdin = '') => sandbox({ language, code, stdin }, AbortSignal.timeout(18000))
  const one = await run(
    'sh',
    'set -eu\ntest "$(id -u)" = 65534\ntest "$(ls /sys/class/net)" = lo\ntest ! -e /var/run/docker.sock\necho private > /work/test\nwc -l',
    'one\ntwo\nthree\n',
  )
  assert.equal(Number(one.text), 3)
  const two = await run(
    'python',
    'import os,sys\nassert not os.path.exists("/work/test")\nprint(sum(map(int,sys.stdin.read().split())))',
    '8 13',
  )
  assert.equal(two.text, '21')
  await assert.rejects(run('sh', 'exit 9'), /退出码 9/)
  await assert.rejects(run('python', 'print("x"*18000)'), /超过 16 KB/)
  await assert.rejects(sandbox({ language: 'sh', code: 'sleep 7' }, AbortSignal.timeout(600)), /已取消/)
})
test('Docker integration enforces the in-container execution deadline', real, async () => {
  const start = Date.now()
  await assert.rejects(sandbox({ language: 'sh', code: 'sleep 25' }, AbortSignal.timeout(18000)), /时间|超时/)
  assert.ok(Date.now() - start < 17000)
})

const portal = 'session.zhiheng.example',
  inbox = 'files.zhiheng.example'
const site = 'https://' + portal,
  other = 'https://' + inbox
const policy = { workspaceHosts: [portal, inbox], sessionHosts: [portal], uploadTargets: [other + '/submit'] }
const steps = [
  { action: 'open', value: other + '/inbox' },
  { action: 'upload', selector: '#report', value: 'report.txt', destination: other + '/submit' },
  { action: 'read', selector: '#receipt' },
]
const sha = (data) => createHash('sha256').update(data).digest('hex')
async function privateSettings(t) {
  const root = await mkdtemp(join(tmpdir(), 'zh-worker-test-'))
  t.after(() => rm(root, { recursive: true, force: true }))
  return { ...policy, root, key: randomBytes(32).toString('hex') }
}
test('workspace actions require allowed sites and a single exact upload', () => {
  validateSteps(steps, policy)
  for (const list of [steps, [steps[0]], [steps[1]]]) assert.throws(() => validateSteps(list))
  for (const list of [
    [{ action: 'open', value: 'https://elsewhere.example/' }],
    [{ ...steps[0], selector: '.invalid' }],
    [{ ...steps[1], destination: other + '/other' }],
    [steps[1], steps[1]],
    [{ ...steps[2], destination: other + '/submit' }],
  ]) {
    assert.throws(() => validateSteps(list, policy))
  }
})
test('project snapshots, wheel pins and package source fail closed', async () => {
  projectFiles({ '资料/清单.txt': 'YQ==', 'a/b': '' })
  const invalid = [
    { '../a': '' },
    { '/x': '' },
    { 'a\\b': '' },
    { 'a/.hidden': '' },
    { 'constructor/x': '' },
    { a: 'wxyz!' },
    { A: '', a: '' },
    { A: '', 'a/test': '' },
    { 'a/test': '', a: '' },
    { x: Buffer.alloc(192 * 1024 + 1).toString('base64') },
  ]
  for (const files of invalid) assert.throws(() => projectFiles(files))
  const run = (job) => sandbox({ language: 'python', code: 'print(1)', ...job }, AbortSignal.timeout(1000))
  await assert.rejects(run({ pins: { 'demo==1.0': sha('a') } }), /依赖未获批准/)
  await assert.rejects(run({ script: 'demo@1:scripts/stats.py', sourceHash: sha('changed') }), /内容已变更/)
})
test('login state is isolated by user, profile and host, and can be cleared', async (t) => {
  const settings = await privateSettings(t)
  const key = { owner: '10', profile: 'demo' }
  const fixture = {
    cookies: [
      { domain: portal, secure: true, expires: -1, value: 'synthetic' },
      { domain: inbox, secure: true, expires: -1 },
      { domain: portal, secure: false, expires: -1 },
    ],
    origins: [
      { origin: site, localStorage: [{ name: 'mode', value: 'demo' }] },
      { origin: other, localStorage: [{ name: 'unused' }] },
    ],
  }
  await withSession(settings, key, async (s) => {
    const entry = await s.forSite(portal)
    assert.equal(entry.state, undefined)
    await entry.save({ storageState: () => fixture })
    await assert.rejects(s.forSite(inbox))
    await assert.rejects(
      withSession(settings, key, async () => {}),
      /正在使用/,
    )
  })
  const load = (who) => withSession(settings, who, async (s) => (await s.forSite(portal)).state)
  assert.deepEqual(await load(key), { cookies: [fixture.cookies[0]], origins: [fixture.origins[0]] })
  assert.equal(await load({ ...key, owner: '11' }), undefined)
  assert.equal(await load({ ...key, profile: 'different' }), undefined)
  await withSession(settings, key, (s) => s.clear())
  assert.equal(await load(key), undefined)
})
test('project files survive only a successful sandbox and a checked skill receives argv', real, async () => {
  const run = (job) => sandbox(job, AbortSignal.timeout(18000))
  const prior = {
    project: 'demo@1',
    files: { 'input.txt': Buffer.from('42').toString('base64') },
    language: 'python',
  }
  const first = await run({
    ...prior,
    code: 'from pathlib import Path\nPath("report.txt").write_text(Path("input.txt").read_text()+" OK")',
  })
  const code = 'cat "$1"'
  const second = await run({
    language: 'sh',
    code,
    project: 'demo@2',
    script: 'demo@4:scripts/show.sh',
    argv: ['report.txt'],
    sourceHash: sha(code),
    files: first.files,
  })
  assert.equal(second.text, '42 OK')
  assert.deepEqual(second.files, first.files)
  await assert.rejects(run({ ...prior, code: 'import os; os.symlink("/work/main","bad")' }), /普通文件/)
  await assert.rejects(
    run({ ...prior, code: 'open("input.txt","w").write("oops");raise SystemExit(8)' }),
    /退出码 8/,
  )
  assert.deepEqual(Object.keys(prior.files), ['input.txt'])
})
test(
  'HTTPS browser reuses a session, crosses origins without cookies and verifies a file receipt',
  { skip: process.env.ZH_BROWSER_TEST !== '1' },
  async (t) => {
    const settings = await privateSettings(t)
    const fixtures = join(settings.root, 'fixtures')
    await mkdir(fixtures)
    execFileSync(
      'openssl',
      [
        'req',
        '-new',
        '-newkey',
        'rsa:2048',
        '-nodes',
        '-x509',
        '-days',
        '1',
        '-subj',
        '/CN=' + portal,
        '-addext',
        'subjectAltName=DNS:' + portal + ',DNS:' + inbox,
        '-keyout',
        join(fixtures, 'key.pem'),
        '-out',
        join(fixtures, 'cert.pem'),
      ],
      { stdio: 'ignore' },
    )
    settings.fixtures = await demoSites(settings)
    const user = { owner: '100', profile: 'test_site' }
    const run = (path, actions = [], options = {}) =>
      browse(
        { ...user, workspace: true, url: site + path, steps: actions, ...options },
        AbortSignal.timeout(18000),
        settings,
      )
    const login = await run('/start', [
      { action: 'click', selector: '#signin' },
      { action: 'read', selector: '#account' },
    ])
    assert.match(login.text, /已登录/)
    const bytes = Buffer.from('合成报告')
    const attachment = { name: 'report.txt', data: bytes.toString('base64'), sha256: sha(bytes) }
    const res = await run('/desk', [{ action: 'read', selector: '#ticket' }, ...steps], { attachment })
    assert.match(res.text, /HX-417/)
    assert.ok(res.text.includes(attachment.sha256))
    assert.deepEqual(
      res.structured.visits.map((x) => x.restored),
      [true, false],
    )
    assert.equal(res.structured.trace[2].bytes, bytes.length)
    assert.match((await run('/desk', [], { owner: '101' })).text, /请先登录/)
    await assert.rejects(
      run('/desk', steps, { attachment: { ...attachment, sha256: sha('stale') } }),
      /项目文件已变化/,
    )
    await withSession(settings, user, (s) => s.clear())
    assert.match((await run('/desk')).text, /请先登录/)
  },
)
