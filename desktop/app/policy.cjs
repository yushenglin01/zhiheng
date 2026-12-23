'use strict'

const { createHash } = require('node:crypto')
const { BlockList, isIP } = require('node:net')

const pages = Object.freeze({ teams: '/teams', home: '/', agents: '/agents', ask: '/ask' })
const defaultOrigin = 'http://localhost:8722'
const defaultPage = 'teams'

function privateIP(input) {
  const family = isIP(input)
  if (!family || input.includes('%')) return false
  if (family === 4) {
    const [a, b] = input.split('.').map(Number)
    return a === 127 || a === 10 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168)
  }
  const ip = new URL('http://[' + input + ']').hostname.slice(1, -1)
  if (ip.startsWith('::ffff:')) {
    const [hi, lo] = ip
      .slice(7)
      .split(':')
      .map((x) => parseInt(x, 16))
    return privateIP([hi >> 8, hi & 255, lo >> 8, lo & 255].join('.'))
  }
  return ip === '::1' || /^f[cd][0-9a-f]{2}:/.test(ip)
}

// Match the Go probe when Chromium resolves the service again. A public
// connection is only enabled by the authenticated HTTPS probe, never history.
const reserved = new BlockList()
for (const [address, prefix] of [
  ['0.0.0.0', 8], ['100.64.0.0', 10], ['169.254.0.0', 16], ['192.0.0.0', 24],
  ['192.0.2.0', 24], ['192.88.99.0', 24], ['198.18.0.0', 15], ['198.51.100.0', 24],
  ['203.0.113.0', 24], ['224.0.0.0', 3], ['2001::', 23], ['2001:db8::', 32],
  ['2002::', 16], ['3fff::', 20],
]) reserved.addSubnet(address, prefix, isIP(address) === 6 ? 'ipv6' : 'ipv4')

function serviceIP(address, publicNetwork) {
  if (!publicNetwork) return privateIP(address)
  if (isIP(address) === 4) return !privateIP(address) && !reserved.check(address)
  if (isIP(address) !== 6 || address.includes('%')) return false
  return /^[23][a-f0-9]{3}:/i.test(address) && !reserved.check(address, 'ipv6')
}

// Go validates the same origin and all DNS answers before a browser session
// is opened. Reject ambiguous browser URL spellings before saving to history.
function originOf(input) {
  if (typeof input !== 'string' || input.length > 300) return null
  const raw = input.trim().replace(/\/$/, '')
  if (!/^https?:\/\/[a-zA-Z0-9.:\[\]-]+$/.test(raw)) return null
  let url
  try {
    url = new URL(raw)
  } catch {
    return null
  }
  if (url.origin !== raw.toLowerCase() || url.port === '0') return null
  const host = url.hostname.replace(/^\[|\]$/g, '')
  if (isIP(host)) {
    if (!privateIP(host) && !serviceIP(host, true)) return null
  } else if (
    host.length > 253 ||
    !host.split('.').every((part) => /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(part))
  )
    return null
  if (
    url.protocol === 'http:' &&
    host !== 'localhost' &&
    host !== '::1' &&
    !/^127\.\d+\.\d+\.\d+$/.test(host)
  )
    return null
  return url.origin
}

function sameService(input, origin, resource = false) {
  try {
    const u = new URL(input)
    if (u.username || u.password) return false
    if (resource && u.protocol === 'blob:') return u.origin === origin
    if (resource && (u.protocol === 'ws:' || u.protocol === 'wss:')) {
      u.protocol = u.protocol === 'ws:' ? 'http:' : 'https:'
    }
    return ['http:', 'https:'].includes(u.protocol) && u.origin === origin
  } catch {
    return false
  }
}

function connection(input) {
  if (!input || !Object.hasOwn(pages, input.page) || typeof input.page !== 'string') return null
  if (input.mode === 'local') return { mode: 'local', page: input.page }
  const origin = originOf(input.origin)
  return input.mode === 'remote' && origin ? { mode: 'remote', origin, page: input.page } : null
}

function remembered(input) {
  const history = Array.isArray(input?.history)
    ? input.history.slice(0, 32).map(originOf).filter(Boolean)
    : []
  const last = connection(input?.last)
  if (last?.origin) history.unshift(last.origin)
  return { last, history: [...new Set(history)].slice(0, 8), auto: !!last && input?.auto === true }
}

function remember(state, selected, auto) {
  return remembered({ history: state.history, last: selected, auto })
}

function forget(state, origin) {
  return remembered({
    ...state,
    history: state.history.filter((v) => v !== origin),
    last: state.last?.origin === origin ? null : state.last,
  })
}

// Development Mac packages use an ad-hoc identity that changes on every
// rebuild. Keep tokens in memory so a new build never requests access to
// the previous build's Keychain item. Server selection is stored separately.
function partition(selected, platform = process.platform) {
  const prefix = platform === 'darwin' ? 'zh-' : 'persist:zh-'
  if (selected.mode === 'local') return prefix + 'local'
  return prefix + createHash('sha256').update(selected.origin).digest('hex')
}

module.exports = {
  pages,
  defaultPage,
  defaultOrigin,
  privateIP,
  serviceIP,
  originOf,
  sameService,
  connection,
  remembered,
  remember,
  forget,
  partition,
}
