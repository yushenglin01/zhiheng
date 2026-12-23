import { createHash } from 'node:crypto'
import { check, clean, request, TaskError, text } from './common.mjs'

const part = /^[a-z0-9][a-z0-9._-]{0,79}$/i
const release = /^[a-z0-9][a-z0-9.+_-]{0,47}$/i
const cache = new Map()

async function hub(endpoint, params, signal, raw = false) {
  const url = new URL('https://clawhub.ai/api/v1/' + endpoint)
  url.search = new URLSearchParams(params)
  const data = await request(
    url,
    { headers: { Accept: raw ? 'text/plain, text/markdown' : 'application/json' } },
    signal,
    raw ? 65536 : 1600000,
    'ClawHub',
  )
  if (raw) return data
  try {
    return JSON.parse(data.toString())
  } catch {
    throw new TaskError('ClawHub 返回的数据格式异常')
  }
}

export async function listSkills({ query }, signal) {
  check(text(query, 100) && !/[\r\n]/.test(query))
  const current = cache.get(query)
  if (current && current.until > Date.now()) return current.items
  const list = query
    ? (await hub('search', { q: query, limit: '12' }, signal)).results
    : (await hub('skills', { sort: 'downloads', limit: '12' }, signal)).items
  check(Array.isArray(list), 'ClawHub 目录返回格式异常')
  const items = list
    .filter((x) => x.ownerHandle && part.test(x.ownerHandle) && x.slug && part.test(x.slug))
    .slice(0, 12)
    .map((x) => ({
      owner: x.ownerHandle,
      slug: x.slug,
      name: clean(x.displayName || x.slug, 100),
      summary: clean(x.summary, 320),
      version: clean(x.latestVersion?.version || x.version, 48),
      downloads: Math.max(0, Math.trunc(x.downloads ?? x.stats?.downloads ?? 0)) || 0,
    }))
  if (cache.size >= 50) cache.delete(cache.keys().next().value)
  cache.set(query, { until: Date.now() + 90000, items })
  return items
}

export function verifyDocument(data, file) {
  check(
    data.length === file.size && createHash('sha256').update(data).digest('hex') === file.sha256,
    '技能文件校验失败，请重新预览',
  )
  try {
    return new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(data)
  } catch {
    throw new TaskError('技能文档必须使用 UTF-8 编码')
  }
}

export async function inspectSkill({ owner, slug, version = '' }, signal) {
  check(
    typeof owner === 'string' &&
      part.test(owner) &&
      typeof slug === 'string' &&
      part.test(slug) &&
      typeof version === 'string' &&
      (!version || release.test(version)),
  )
  const path = 'skills/' + slug
  const detail = await hub(path, { owner }, signal)
  check(detail.owner?.handle === owner && detail.skill?.slug === slug, '发布者或技能标识与所选条目不符')
  const selected = version || detail.latestVersion?.version
  check(selected && release.test(selected), '未找到有效的公开版本')
  const releaseInfo = await hub(path + '/versions/' + selected, { owner }, signal)
  const v = releaseInfo.version
  check(
    releaseInfo.skill?.slug === slug && v?.version === selected && Array.isArray(v.files),
    '版本信息不一致，请刷新后重试',
  )
  check(v.files.length <= 300, '文件清单超过 300 项')
  const docs = v.files.filter((x) => x.path === 'SKILL.md')
  check(
    docs.length === 1 && docs[0].size > 0 && docs[0].size <= 65536,
    '此版本缺少有效的 SKILL.md 或超过 64 KB',
  )
  const security = v.security
  check(
    !detail.moderation?.isMalwareBlocked &&
      !detail.moderation?.isSuspicious &&
      security?.status === 'clean' &&
      security.hasScanResult !== false,
    '该版本未通过 ClawHub 安全扫描，已阻止导入',
  )
  const document = await hub(path + '/file', { owner, path: 'SKILL.md', version: selected }, signal, true)
  const files = v.files.map((x) => ({ path: x.path, size: x.size, sha256: x.sha256 }))
  // Only small, explicit text and script files are previewed. Never
  // unpack an archive or follow a path/URL contained in a skill document.
  const extras = files
    .filter(
      (x) =>
        /^(references|templates)\/[\w/.-]+\.(?:md|txt)$/.test(x.path) &&
        !x.path.includes('..') &&
        !x.path.includes('/.') &&
        !x.path.includes('//') &&
        x.path.length <= 180 &&
        x.path.split('/').length <= 9 &&
        x.size > 0 &&
        x.size <= 12000,
    )
    .slice(0, 3)
  await Promise.all(
    extras.map(async (file) => {
      const bytes = await hub(path + '/file', { owner, path: file.path, version: selected }, signal, true)
      const body = verifyDocument(bytes, file)
      if (Array.from('\n资料 ' + file.path + '\n' + body).length <= 4000 && !body.includes('\0'))
        file.content = body
    }),
  )
  const scripts = files
    .filter(
      (x) =>
        /^scripts\/[a-zA-Z0-9_][a-zA-Z0-9_./-]{0,130}\.(py|sh)$/.test(x.path) &&
        !x.path.includes('..') &&
        !x.path.includes('/.') &&
        !x.path.includes('//') &&
        x.path.split('/').length <= 6 &&
        x.size > 0 &&
        x.size <= 16384,
    )
    .slice(0, 4)
  await Promise.all(
    scripts.map(async (file) => {
      const bytes = await hub(path + '/file', { owner, path: file.path, version: selected }, signal, true)
      const body = verifyDocument(bytes, file)
      if (!body.includes('\0')) {
        file.content = body
        file.script = true
      }
    }),
  )
  return {
    owner,
    slug,
    version: selected,
    name: clean(detail.skill.displayName || slug, 100),
    license: clean(v.license, 100),
    warnings: Boolean(security.hasWarnings),
    status: security.status,
    files,
    document: verifyDocument(document, docs[0]),
  }
}
