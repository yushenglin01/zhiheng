'use strict'

const { test } = require('node:test')
const assert = require('node:assert/strict')
const {
  privateIP,
  serviceIP,
  originOf,
  connection,
  sameService,
  remembered,
  remember,
  forget,
  partition,
} = require('../app/policy.cjs')
const { hostEnvironment } = require('../app/host.cjs')

test('Public DNS requires a successful public probe and cannot switch to a private address', () => {
  for (const ip of ['8.8.8.8', '2606:4700:4700::1111']) {
    assert(serviceIP(ip, true))
    assert(!serviceIP(ip, false))
  }
  for (const ip of ['127.0.0.1', '10.0.0.1', '::1', 'fd00::1']) {
    assert(!serviceIP(ip, true))
    assert(serviceIP(ip, false))
  }
  for (const ip of ['0.0.0.0', '100.64.0.1', '169.254.169.254', '192.0.2.1', '224.1.2.3', 'fe80::1', '2001:db8::1', '::ffff:169.254.169.254'])
    assert(!serviceIP(ip, true), ip)
})

test('Only canonical domains or permitted IPs, with HTTP confined to loopback', () => {
  for (const address of [
    '127.1.2.3',
    '10.1.2.3',
    '172.16.0.3',
    '172.31.254.1',
    '192.168.2.4',
    '::1',
    'fd56::5',
    'fc01::1',
    '::ffff:192.168.0.1',
  ])
    assert(privateIP(address), address)
  for (const address of [
    '0.0.0.0',
    '172.32.1.2',
    '172.15.1.2',
    '169.254.169.254',
    '8.8.8.8',
    '100.64.0.1',
    '::',
    'ff01::',
    'fd00::1%lo',
    '2001:4860::1',
    '::ffff:8.8.8.8',
    'invalid',
  ])
    assert(!privateIP(address), address)
  for (const origin of [
    'http://localhost:8722',
    'http://127.0.0.1:8080',
    'http://[::1]:8888',
    'https://office.internal',
    'https://8.8.8.8',
    'https://[2606:4700:4700::1111]',
    'https://192.168.7.1',
    'https://[fd01::1]',
  ])
    assert.equal(originOf(' ' + origin + '/ '), origin)
  for (const bad of [
    null,
    [],
    42,
    'https://127.1',
    'https://2130706433',
    'https://0x7f000001',
    'http://public',
    'http://10.0.0.2',
    'http://8.8.8.8',
    'https://169.254.169.254',
    'https://u@internal',
    'https://internal:443',
    'https://internal:0',
    'https://internal:65536',
    'https://internal/path',
    'https://internal//',
    'https://internal?token=test',
    'https://internal#',
    'https://a..test',
    'file:///tmp',
    'javascript:alert(1)',
  ])
    assert.equal(originOf(bad), null, String(bad))
})

test('Navigation cannot escape a selected origin or invoke scheme handlers', () => {
  const origin = 'https://office.local'
  for (const bad of [
    'file:///tmp/a',
    'data:text/html,hello',
    'about:blank',
    'https://office.local.attacker.local',
    'https://office.local@other.local',
    'http://office.local',
    'https://office.local:7443',
    'https://user@office.local',
    'blob:https://other.local/1',
    'ws://office.local',
  ])
    assert(!sameService(bad, origin, true), bad)
  assert(sameService(origin + '/teams?run=5', origin))
  assert(sameService('blob:' + origin + '/1', origin, true))
  assert(!sameService('blob:' + origin + '/1', origin))
  assert(sameService('wss://office.local/path', origin, true))
})

test('History is bounded, deduplicated and contains no secrets or arbitrary routes', () => {
  assert.equal(connection({ mode: 'remote', origin: 'https://abc', page: 'constructor' }), null)
  assert.equal(connection({ mode: 'remote', origin: 'https://abc', page: '../api' }), null)
  assert.deepEqual(connection({ mode: 'local', origin: 'https://abc', page: 'teams' }), {
    mode: 'local',
    page: 'teams',
  })
  let s = remembered({ history: ['invalid', 'http://10.1.1.1', 'https://admin:test@trusted'], auto: true })
  assert.equal(s.auto, false)
  for (let i = 0; i < 12; i++)
    s = remember(
      s,
      { mode: 'remote', origin: 'https://service' + i, page: 'teams', password: 'sensitive' },
      true,
    )
  assert.equal(s.history.length, 8)
  s = remember(s, { mode: 'remote', origin: 'https://service6', page: 'ask' }, true)
  assert.equal(s.history[0], 'https://service6')
  assert.equal(s.history.filter((o) => o === s.last.origin).length, 1)
  assert(!JSON.stringify(s).includes('sensitive'))
  const other = forget(s, s.last.origin)
  assert(!other.auto && !other.last && other.history.length === 7)
  assert.notEqual(partition({ mode: 'local' }), partition({ mode: 'remote', origin: 'http://127.0.0.1' }))
  assert.notEqual(
    partition({ mode: 'remote', origin: 'https://one' }),
    partition({ mode: 'remote', origin: 'https://two' }),
  )
})

test('Child environment excludes deployment credentials and proxy changes', () => {
  assert.deepEqual(
    hostEnvironment({
      Path: 'p',
      SystemRoot: 'c',
      ZH_SECRET: 's',
      PGPASSWORD: 's',
      OPENAI_API_KEY: 's',
      HTTPS_PROXY: 'url',
      NODE_OPTIONS: 'extra',
    }),
    { Path: 'p', SystemRoot: 'c' },
  )
})

test('Mac ad-hoc builds keep credentials in memory while Windows uses the encrypted persistent store', () => {
  const remote = { mode: 'remote', origin: 'http://localhost:8722' }
  assert(!partition(remote, 'darwin').startsWith('persist:'))
  assert(partition(remote, 'win32').startsWith('persist:'))
})
