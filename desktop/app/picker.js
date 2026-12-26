'use strict'

const el = (id) => document.getElementById(id)
const form = el('connect')
const mode = () => form.elements.mode.value
const setMessage = (text) => {
  el('message').textContent = text || ''
}
function updateMode() {
  const local = mode() === 'local'
  el('local').hidden = !local
  el('remote').hidden = local
  el('enter').querySelector('span').textContent = local ? '启动并进入' : '进入工作台'
  setMessage()
  closeRecent()
}

function closeRecent() {
  el('history').hidden = true
  el('recent').setAttribute('aria-expanded', 'false')
}
function showHistory(items) {
  const list = el('history')
  list.replaceChildren()
  el('recent').hidden = !items.length
  for (const address of items) {
    const row = document.createElement('div')
    const button = document.createElement('button')
    button.type = 'button'
    button.textContent = button.title = address
    button.addEventListener('click', () => {
      el('origin').value = address
      closeRecent()
      setMessage()
      el('origin').focus()
    })
    const remove = document.createElement('button')
    remove.type = 'button'
    remove.textContent = '移除'
    remove.setAttribute('aria-label', '移除连接并清除登录状态 ' + address)
    remove.title = '同时清除此服务的登录状态'
    remove.addEventListener('click', async () => {
      const result = await window.desktop.forget(address)
      closeRecent()
      if (result.error) return setMessage(result.error)
      if (el('origin').value === address) el('origin').value = ''
      showHistory(result.history)
      el('origin').focus()
    })
    row.append(button, remove)
    list.append(row)
  }
}
el('recent').addEventListener('click', () => {
  if (!el('history').hidden) return closeRecent()
  el('history').hidden = false
  el('recent').setAttribute('aria-expanded', 'true')
  el('history').querySelector('button')?.focus()
})
document.addEventListener('click', (event) => {
  if (!el('recent').contains(event.target) && !el('history').contains(event.target)) closeRecent()
})
document.addEventListener('keydown', (event) => {
  if (event.key === 'Escape') {
    if (!el('history').hidden) {
      closeRecent()
      el('recent').focus()
    } else if (!el('cancel').hidden) el('cancel').click()
  }
})
el('cancel').addEventListener('click', () => window.desktop.cancel())
el('origin').addEventListener('input', () => setMessage())
el('folder').addEventListener('click', async () => {
  if (!(await window.desktop.folder())) setMessage('无法打开配置目录，请检查个人目录权限。')
})
form.querySelectorAll('[name=mode]').forEach((radio) => radio.addEventListener('change', updateMode))
form.addEventListener('submit', async (event) => {
  event.preventDefault()
  if (el('enter').disabled) return
  closeRecent()
  setMessage()
  const selected = {
    mode: mode(),
    origin: el('origin').value,
    page: el('page').value,
    auto: el('auto').checked,
  }
  const controls = [...document.querySelectorAll('button,input,select')]
  controls.forEach((c) => (c.disabled = true))
  el('enter').querySelector('span').textContent =
    selected.mode === 'local' ? '正在启动本机服务…' : '正在检查连接…'
  try {
    const reply = await window.desktop.enter(selected)
    if (!reply.error) return
    controls.forEach((c) => (c.disabled = false))
    updateMode()
    setMessage(reply.error)
  } catch {
    controls.forEach((c) => (c.disabled = false))
    updateMode()
    setMessage('连接中断，请重试。')
  }
})

async function setup() {
  const data = await window.desktop.state()
  el('version').textContent = 'v' + data.version
  if (data.buildRevision) el('version').title = '构建提交 ' + data.buildRevision
  el('config').textContent = data.localConfig ? '已找到本机配置' : '请添加本机配置'
  form.elements.mode.value = data.last?.mode || 'remote'
  el('origin').value = data.last?.origin || data.history[0] || data.defaultOrigin
  el('page').value = data.last?.page || data.defaultPage
  el('auto').checked = !data.last || data.auto
  el('cancel').hidden = !data.active
  el('session-note').hidden = !data.mac
  showHistory(data.history)
  updateMode()
  setMessage(data.notice)
  if (data.restore && data.last && !data.notice) form.requestSubmit()
}
setup().catch(() => setMessage('无法读取连接设置，请退出并重新打开知衡。'))
