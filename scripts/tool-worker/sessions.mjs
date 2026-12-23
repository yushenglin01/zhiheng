import { createCipheriv, createDecipheriv, createHmac, randomBytes } from 'node:crypto'
import { mkdir, readFile, rename, rm, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { check } from './common.mjs'

// A profile lasts at most twelve hours from the first successful login.
// The only storage source is a fresh, dedicated browser context. Never load
// another browser's data directory or expose state over the polling channel.
const busy = new Set()
const life = 12 * 3600 * 1000
function session(settings, owner, profile) {
  check(/^[1-9][0-9]{0,15}$/.test(owner) && /^[a-z][a-z0-9_-]{1,31}$/.test(profile))
  const key = createHmac('sha256', Buffer.from(settings.key, 'hex'))
    .update('browser/v1/' + owner + '/' + profile)
    .digest()
  const folder = join(settings.root, 'sessions', createHmac('sha256', key).update('directory').digest('hex'))
  return { folder, key }
}
export async function withSession(settings, { owner, profile }, job) {
  if (!profile) return job(null)
  const { key, folder } = session(settings, owner, profile)
  check(!busy.has(folder), '此会话正在使用，请稍后再试')
  busy.add(folder)
  try {
    return await job({
      clear: () => rm(folder, { recursive: true, force: true }),
      async forSite(host) {
        check(settings.sessionHosts?.includes(host), '此站点不支持复用登录')
        const aad = Buffer.from('https://' + host)
        const file = join(folder, createHmac('sha256', key).update(aad).digest('hex'))
        let state,
          until = Date.now() + life
        const raw = await readFile(file).catch((e) => {
          if (e.code !== 'ENOENT') throw e
        })
        if (raw) {
          check(raw.length <= 512 * 1024, '会话数据超限，请清除后重新登录')
          const cipher = createDecipheriv('aes-256-gcm', key, raw.subarray(0, 12))
          cipher.setAAD(aad)
          cipher.setAuthTag(raw.subarray(12, 28))
          const result = JSON.parse(
            Buffer.concat([cipher.update(raw.subarray(28)), cipher.final()]).toString(),
          )
          if (result.until > Date.now()) {
            state = result.state
            until = result.until
          }
        }
        return {
          state,
          async save(context, fresh = false) {
            const snapshot = await context.storageState()
            const cookies = snapshot.cookies.filter(
              (c) =>
                c.domain.replace(/^\./, '') === host &&
                c.secure &&
                (c.expires === -1 || c.expires > Date.now() / 1000),
            )
            const origins = snapshot.origins.filter(
              (o) => o.origin === aad.toString() && o.localStorage?.length,
            )
            if (!cookies.length && !origins.length) {
              await rm(file, { force: true })
              return
            }
            const data = Buffer.from(
              JSON.stringify({ until: fresh ? Date.now() + life : until, state: { cookies, origins } }),
            )
            check(data.length <= 500 * 1024, '会话数据过大')
            const iv = randomBytes(12)
            const cipher = createCipheriv('aes-256-gcm', key, iv)
            cipher.setAAD(aad)
            const bytes = Buffer.concat([cipher.update(data), cipher.final()])
            const temp = file + '.' + randomBytes(8).toString('hex')
            await mkdir(folder, { recursive: true, mode: 0o700 })
            await writeFile(temp, Buffer.concat([iv, cipher.getAuthTag(), bytes]), {
              mode: 0o600,
              flag: 'wx',
            })
            await rename(temp, file)
          },
        }
      },
    })
  } finally {
    busy.delete(folder)
  }
}
