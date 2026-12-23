'use strict'

const { session } = require('electron')
const { isIP } = require('node:net')
const { serviceIP, sameService, partition } = require('./policy.cjs')

const preferences = Object.freeze({
  contextIsolation: true,
  sandbox: true,
  nodeIntegration: false,
  webSecurity: true,
  webviewTag: false,
  allowRunningInsecureContent: false,
  devTools: false,
  spellcheck: false,
})

function isolate(ses) {
  ses.setPermissionCheckHandler(() => false)
  ses.setPermissionRequestHandler((_wc, _permission, callback) => callback(false))
  ses.setDevicePermissionHandler(() => false)
}

function restrict(wc, allowed) {
  wc.setWindowOpenHandler(() => ({ action: 'deny' }))
  wc.on('will-attach-webview', (event) => event.preventDefault())
  const guard = (event) => {
    if (!allowed(event.url)) event.preventDefault()
  }
  wc.on('will-frame-navigate', guard)
  wc.on('will-redirect', guard)
}

async function serviceSession(selected, origin, publicNetwork) {
  const ses = session.fromPartition(partition(selected))
  isolate(ses)
  await ses.setProxy({ mode: 'direct' })
  const hostname = new URL(origin).hostname.replace(/^\[|\]$/g, '')
  async function permitted() {
    if (publicNetwork && (selected.mode !== 'remote' || !origin.startsWith('https://'))) return false
    if (isIP(hostname)) return serviceIP(hostname, publicNetwork)
    const { endpoints } = await ses.resolveHost(hostname)
    return endpoints.length > 0 && endpoints.every((ep) => serviceIP(ep.address, publicNetwork))
  }
  if (!(await permitted())) throw new Error('平台解析地址与连接模式不匹配。')
  ses.webRequest.onBeforeRequest((details, done) => {
    if (!sameService(details.url, origin, details.resourceType !== 'mainFrame')) return done({ cancel: true })
    permitted().then(
      (ok) => done({ cancel: !ok }),
      () => done({ cancel: true }),
    )
  })
  // Keep the OS save dialog and never launch downloaded content. Only the
  // current origin can initiate a download (including in-page blob exports).
  ses.removeAllListeners('will-download')
  ses.on('will-download', (event, item, wc) => {
    if (
      !wc ||
      !sameService(wc.getURL(), origin) ||
      !sameService(item.getURL(), origin, true) ||
      /\.(?:app|bat|cmd|com|cpl|dll|dmg|exe|hta|js|lnk|msi|pkg|ps1|scr|sh|url|vbs)\s*$/i.test(
        item.getFilename(),
      )
    )
      event.preventDefault()
  })
  return ses
}

module.exports = { preferences, isolate, restrict, serviceSession }
