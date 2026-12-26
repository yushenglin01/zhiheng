'use strict'

const {
  app,
  BrowserWindow,
  Tray,
  Menu,
  ipcMain,
  nativeImage,
  protocol,
  dialog,
  shell,
  session,
} = require('electron')
const { join, dirname, basename } = require('node:path')
const {
  readFileSync,
  writeFileSync,
  mkdirSync,
  renameSync,
  existsSync,
  statSync,
  unlinkSync,
} = require('node:fs')
const { randomUUID } = require('node:crypto')
const { runHost } = require('./host.cjs')
const { preferences, isolate, restrict, serviceSession } = require('./browser.cjs')
const {
  pages,
  defaultPage,
  defaultOrigin,
  connection,
  remembered,
  remember,
  forget,
  partition,
  originOf,
  sameService,
} = require('./policy.cjs')

const mac = process.platform === 'darwin'
const pickerURL = 'zhiheng-app://desktop/index.html'
const resources = process.resourcesPath
const profile = join(app.getPath('userData'), 'connection')
const prefsPath = join(profile, 'connections.json')
const entries = { home: '工作台首页', teams: '团队协作', agents: '数字员工', ask: '智能问数' }
const icon = join(resources, 'tray.png')

let picker,
  active,
  tray,
  local,
  pending,
  busy = false,
  quitting = false,
  checking = false
let state = remembered(),
  buildRevision = '',
  notice = '',
  restore = false

app.enableSandbox()
app.commandLine.appendSwitch('disable-background-networking')
app.commandLine.appendSwitch('disable-component-update')
app.commandLine.appendSwitch('disable-sync')
app.commandLine.appendSwitch('force-webrtc-ip-handling-policy', 'disable_non_proxied_udp')
protocol.registerSchemesAsPrivileged([
  { scheme: 'zhiheng-app', privileges: { standard: true, secure: true } },
])

function readState() {
  mkdirSync(profile, { recursive: true, mode: 0o700 })
  try {
    if (statSync(prefsPath).size < 8192) state = remembered(JSON.parse(readFileSync(prefsPath, 'utf8')))
  } catch (e) {
    if (e.code !== 'ENOENT') notice = '连接记录无法读取，请重新选择服务。'
  }
}

function persist(next) {
  const tmp = join(profile, randomUUID() + '.tmp')
  try {
    writeFileSync(tmp, JSON.stringify(next), { flag: 'wx', mode: 0o600 })
    renameSync(tmp, prefsPath)
    state = next
  } finally {
    try {
      unlinkSync(tmp)
    } catch {}
  }
}

function show(win = picker || active?.win) {
  if (!win || win.isDestroyed()) return
  if (win.isMinimized()) win.restore()
  win.show()
  win.focus()
}

function closeToTray(win) {
  win.on('close', (event) => {
    if (quitting) return
    event.preventDefault()
    if (win === picker && active && !busy) dismissPicker()
    else win.hide()
  })
}

function dismissPicker() {
  const old = picker
  picker = null
  old?.destroy()
  show()
}

function choose(reason = '') {
  notice = reason
  if (picker) return show(picker)
  picker = new BrowserWindow({
    width: 888,
    height: 608,
    minWidth: 760,
    minHeight: 558,
    show: false,
    title: '连接工作台 · 知衡',
    backgroundColor: '#ffffff',
    icon,
    autoHideMenuBar: !mac,
    ...(mac ? { titleBarStyle: 'hiddenInset' } : {}),
    webPreferences: { ...preferences, preload: join(__dirname, 'preload.cjs') },
  })
  const win = picker
  restrict(win.webContents, () => false)
  closeToTray(win)
  win.once('ready-to-show', () => {
    if (picker === win) show(win)
  })
  win.webContents.on('render-process-gone', () => {
    if (!quitting && picker === win) {
      picker = null
      win.destroy()
      choose('连接窗口已恢复，请重试。')
    }
  })
  win.loadURL(pickerURL).catch(() => {
    if (!win.isDestroyed()) dialog.showErrorBox('知衡', '连接界面无法加载，请检查安装文件。')
  })
}

function unavailable(win, reason) {
  if (quitting || active?.win !== win) return
  active = null
  win.destroy()
  const backend = local
  local = null
  void backend?.stop()
  menus()
  choose(reason)
}

async function enter(raw) {
  const selected = connection(raw)
  if (!selected) return { error: '请填写完整的 HTTPS 根地址。本机可用 http://localhost:端口。' }
  if (busy) return { error: '正在处理上一次连接，请稍后重试。' }
  busy = true
  let candidate, started
  try {
    const existing = active
    if (existing?.selected.mode === 'local' && selected.mode === 'remote') {
      const choice = await dialog.showMessageBox(picker, {
        type: 'question',
        buttons: ['切换服务', '取消'],
        cancelId: 1,
        message: '切换成功后会停止本机后端',
        detail: '请先保存当前工作，本机运行中的任务可能暂时中断。',
      })
      if (choice.response !== 0) return { error: '已保留本机连接。' }
    }
    let reply
    if (selected.mode === 'local' && local && existing) {
      reply = { origin: existing.origin }
    } else {
      const task = runHost(
        resources,
        selected.mode === 'local' ? 'serve' : 'probe',
        selected.origin || profile,
        () => {
          if (local === task && active)
            unavailable(active.win, '本机服务意外退出，请检查数据库和 Rill 后重试。')
          else if (started === task && candidate && !candidate.isDestroyed()) candidate.destroy()
        },
      )
      pending = task
      if (selected.mode === 'local') started = task
      reply = await task.ready
    }
    const origin = originOf(reply.origin)
    if (
      !origin ||
      (selected.mode === 'remote' ? origin !== selected.origin : !/^http:\/\/127\.0\.0\.1:\d+$/.test(origin))
    )
      throw new Error('服务地址校验失败。')
    if (quitting) return {}
    const ses = await serviceSession(selected, origin, reply.publicNetwork === true)
    const win = new BrowserWindow({
      title: '知衡',
      width: 1440,
      height: 944,
      minWidth: 880,
      minHeight: 620,
      show: false,
      icon,
      backgroundColor: '#f6f7fb',
      webPreferences: { ...preferences, session: ses },
    })
    candidate = win
    closeToTray(win)
    const wc = win.webContents
    restrict(wc, (url) => sameService(url, origin))
    wc.on('page-title-updated', (event, title) => {
      event.preventDefault()
      win.setTitle(
        (title || '知衡') + '  ·  ' + (selected.mode === 'local' ? '本机服务' : new URL(origin).host),
      )
    })
    wc.on('render-process-gone', () => unavailable(win, '工作台进程已退出，请重新连接。'))
    wc.on('did-fail-load', (_ev, code, _description, _url, main) => {
      if (main && code !== -3) unavailable(win, '无法连接工作台，请检查网络后重试。')
    })
    let timedOut = false
    const timeout = setTimeout(() => {
      timedOut = true
      if (!win.isDestroyed()) wc.stop()
    }, 20000)
    try {
      await win.loadURL(origin + pages[selected.page])
      if (timedOut || win.isDestroyed() || !sameService(wc.getURL(), origin)) throw Error()
    } catch {
      throw new Error('工作台加载失败，请检查网络和证书后重试。')
    } finally {
      clearTimeout(timeout)
    }
    if (quitting) return {}
    persist(remember(state, selected, raw.auto === true))
    const previous = local
    local = selected.mode === 'local' ? started || previous : null
    active = { win, origin, selected }
    candidate = started = null
    notice = ''
    existing?.win.destroy()
    if (previous && previous !== local) await previous.stop()
    menus()
    // Resolve the invoke before disposing the trusted picker frame.
    setImmediate(dismissPicker)
    return {}
  } catch (e) {
    return { error: e.code ? '无法打开工作台，请检查配置目录权限和连接。' : e.message }
  } finally {
    if (candidate && !candidate.isDestroyed()) candidate.destroy()
    if (started) await started.stop()
    pending = null
    busy = false
  }
}

function installPicker() {
  isolate(session.defaultSession)
  const assets = {
    'index.html': 'text/html; charset=utf-8',
    'picker.css': 'text/css',
    'picker.js': 'text/javascript',
    'network.svg': 'image/svg+xml',
    'mark.svg': 'image/svg+xml',
  }
  protocol.handle('zhiheng-app', (request) => {
    const u = new URL(request.url)
    const name = u.pathname.slice(1)
    if (request.method !== 'GET' || u.host !== 'desktop' || !Object.hasOwn(assets, name))
      return new Response('', { status: 404 })
    const path = name === 'mark.svg' ? join(resources, name) : join(__dirname, name)
    return new Response(readFileSync(path), {
      headers: {
        'Content-Type': assets[name],
        'X-Content-Type-Options': 'nosniff',
        'Content-Security-Policy':
          "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'",
      },
    })
  })
  function handle(name, fn) {
    ipcMain.handle('picker:' + name, (event, options) => {
      if (
        !picker ||
        event.sender !== picker.webContents ||
        event.senderFrame !== picker.webContents.mainFrame ||
        event.senderFrame.url !== pickerURL
      )
        throw new Error('来源无效')
      return fn(options)
    })
  }
  handle('state', () => {
    const shouldRestore = restore
    restore = false
    return {
      ...state,
      version: app.getVersion(),
      buildRevision,
      localConfig: existsSync(join(profile, 'local.json')),
      notice,
      restore: shouldRestore,
      active: !!active,
      defaultOrigin,
      defaultPage,
      mac,
    }
  })
  handle('enter', enter)
  handle('cancel', () => {
    if (active && !busy) dismissPicker()
  })
  handle('folder', async () => !(await shell.openPath(profile)))
  handle('forget', async (origin) => {
    if (busy || !state.history.includes(origin)) return { error: '无法移除这条连接。' }
    if (active?.origin === origin)
      return { error: '此连接正在使用，请先切换服务，或退出后用 --choose 启动。' }
    const ses = session.fromPartition(partition({ mode: 'remote', origin }))
    try {
      await ses.clearStorageData()
      await ses.clearCache()
      await ses.clearAuthCache()
      persist(forget(state, origin))
      return { history: state.history }
    } catch {
      return { error: '清理失败，请关闭连接后重试。' }
    }
  })
}

async function checkUpdates(automatic = false) {
  if (checking || quitting) return
  checking = true
  const win = () => picker || active?.win
  try {
    const { version } = await runHost(resources, automatic ? 'auto-check' : 'check-updates', profile).ready
    if (quitting) return
    if (!version) {
      if (!automatic)
        await dialog.showMessageBox(win(), {
          message: '当前已是最新版本',
          detail: '知衡 ' + app.getVersion(),
        })
      return
    }
    const choice = await dialog.showMessageBox(win(), {
      message: '发现知衡 ' + version,
      detail: '下载并校验内网安装包，在系统安装程序中确认更新。',
      buttons: ['下载更新', '稍后'],
      cancelId: 1,
    })
    if (choice.response !== 0 || quitting) return
    win()?.setProgressBar(2)
    const next = await runHost(resources, 'download-update:' + version, profile).ready
    win()?.setProgressBar(-1)
    if (quitting) return
    if (
      next.version !== version ||
      !next.path ||
      dirname(dirname(next.path)) !== profile ||
      basename(next.path) !== (mac ? 'Zhiheng.dmg' : 'Zhiheng-Setup.exe')
    )
      throw new Error('请重新检查版本。')
    const result = await dialog.showMessageBox(win(), {
      message: '安装包已通过签名和文件校验',
      detail: next.path,
      buttons: ['打开安装包', '在文件夹中显示'],
      cancelId: 1,
    })
    if (result.response === 1) shell.showItemInFolder(next.path)
    else if (await shell.openPath(next.path)) throw new Error('无法打开系统安装程序。')
  } catch (e) {
    win()?.setProgressBar(-1)
    if (!automatic && !quitting) dialog.showErrorBox('检查更新', e.message)
  } finally {
    checking = false
  }
}

function menus() {
  const open = { label: '显示知衡', click: () => show() }
  const swap = { label: '切换连接…', accelerator: 'CmdOrCtrl+Shift+K', click: () => choose() }
  const update = { label: '检查更新…', click: () => void checkUpdates() }
  const quit = { label: '退出知衡', accelerator: 'CmdOrCtrl+Q', click: () => app.quit() }
  const separator = { type: 'separator' }
  const links = Object.entries(entries).map(([id, label], idx) => ({
    label,
    accelerator: 'CmdOrCtrl+' + (idx + 1),
    enabled: !!active,
    click: () => {
      if (!active || busy) return
      if (picker) dismissPicker()
      show()
      const { win, origin } = active
      win.loadURL(origin + pages[id]).catch(() => unavailable(win, '无法打开页面，请重新连接。'))
    },
  }))
  const main = [
    open,
    swap,
    update,
    separator,
    { label: '隐藏窗口', accelerator: 'CmdOrCtrl+W', click: () => BrowserWindow.getFocusedWindow()?.hide() },
    quit,
  ]
  main.unshift({ label: '关于知衡', role: 'about' }, separator)
  Menu.setApplicationMenu(
    Menu.buildFromTemplate([
      { label: mac ? '知衡' : '文件', submenu: main },
      {
        label: '编辑',
        submenu: [
          { role: 'undo', label: '撤销' },
          { role: 'redo', label: '重做' },
          separator,
          { role: 'cut', label: '剪切' },
          { role: 'copy', label: '复制' },
          { role: 'paste', label: '粘贴' },
          { role: 'selectAll', label: '全选' },
        ],
      },
      { label: '前往', submenu: links },
      {
        label: '视图',
        submenu: [
          {
            label: '刷新',
            accelerator: 'CmdOrCtrl+R',
            enabled: !!active,
            click: () => active?.win.webContents.reloadIgnoringCache(),
          },
          { role: 'resetZoom', label: '实际大小' },
          { role: 'zoomIn', label: '放大' },
          { role: 'zoomOut', label: '缩小' },
          separator,
          { role: 'togglefullscreen', label: '全屏' },
        ],
      },
    ]),
  )
  tray.setToolTip(active ? '知衡 · ' + (local ? '本机服务' : active.origin) : '知衡')
  tray.setContextMenu(
    Menu.buildFromTemplate([open, separator, ...links, separator, swap, update, separator, quit]),
  )
}

async function launch() {
  readState()
  const host = await runHost(resources, '--version').ready
  if (host.version !== app.getVersion()) throw new Error('桌面程序与更新组件版本不一致')
  buildRevision = host.buildRevision || ''
  if (buildRevision) app.setAboutPanelOptions({ copyright: '构建提交 ' + buildRevision })
  installPicker()
  const image = nativeImage
    .createFromPath(mac ? join(resources, 'trayTemplate.png') : icon)
    .resize({ height: mac ? 18 : 24 })
  if (mac) image.setTemplateImage(true)
  tray = new Tray(image)
  if (!mac) tray.on('click', () => show())
  menus()
  restore = state.auto && !process.argv.includes('--choose')
  choose()
  if (existsSync(join(profile, 'updates.json'))) void checkUpdates(true)
}

if (!app.requestSingleInstanceLock()) app.quit()
else {
  app.on('second-instance', (_event, argv) => (argv.includes('--choose') ? choose() : show()))
  app.on('activate', () => show())
  app.on('window-all-closed', () => {})
  app.on('before-quit', (event) => {
    if (quitting) return
    quitting = true
    if (local || pending) {
      event.preventDefault()
      Promise.allSettled([local?.stop(), pending?.stop()]).then(() => app.quit())
    }
  })
  app
    .whenReady()
    .then(launch)
    .catch(() => {
      dialog.showErrorBox('知衡', '无法启动桌面端，请检查个人配置目录和程序完整性。')
      app.quit()
    })
}
