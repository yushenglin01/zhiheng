// Host-side launcher. No cookies, messages, grants or platform APIs are exposed.
;(function () {
  const script = document.currentScript
  if (!script || !script.src) return
  const platform = new URL(script.src).origin
  const site = script.dataset.site
  if (!site || !/^[a-z][a-z0-9_]{1,40}$/.test(site) || platform === location.origin) return
  function start() {
    if (!document.body || document.getElementById('zh-chat-' + site)) return
    const box = document.createElement('div')
    box.id = 'zh-chat-' + site
    const root = box.attachShadow({ mode: 'open' })
    const styles = document.createElement('style')
    if (script.nonce) styles.nonce = script.nonce
    styles.textContent =
      ':host{all:initial;position:fixed;z-index:2147483000;right:18px;bottom:18px}' +
      'button{display:block;margin-left:auto;background:#4c50db;color:#fff;border:none;border-radius:24px;font:600 14px/1.2 system-ui;padding:14px 21px;cursor:pointer;box-shadow:0 6px 18px #282e7636}' +
      'iframe{display:block;margin-bottom:10px;width:min(398px,calc(100vw - 36px));height:min(622px,calc(100dvh - 104px));border:1px solid #dce1ed;border-radius:17px;box-sizing:border-box;box-shadow:0 12px 50px #1d285328;background:white}iframe[hidden]{display:none}'
    const trigger = document.createElement('button')
    trigger.type = 'button'
    trigger.textContent = '咨询知衡'
    trigger.setAttribute('aria-expanded', 'false')
    const frame = document.createElement('iframe')
    frame.title = '知衡内网助手'
    frame.referrerPolicy = 'no-referrer'
    frame.setAttribute(
      'sandbox',
      'allow-scripts allow-same-origin allow-popups allow-popups-to-escape-sandbox allow-downloads',
    )
    frame.setAttribute('allow', "camera 'none'; microphone 'none'; geolocation 'none'; payment 'none'")
    frame.hidden = true
    let started = false
    trigger.addEventListener('click', function () {
      if (!started) {
        frame.src = platform + '/embedded-chat/' + site
        started = true
      }
      frame.hidden = !frame.hidden
      trigger.textContent = frame.hidden ? '咨询知衡' : '收起对话'
      trigger.setAttribute('aria-expanded', String(!frame.hidden))
      if (!frame.hidden) frame.focus()
    })
    window.addEventListener('message', function (event) {
      if (
        !box.isConnected ||
        event.source !== frame.contentWindow ||
        event.origin !== platform ||
        event.data?.type !== 'zh-ready' ||
        event.data.site !== site ||
        typeof event.data.nonce !== 'string'
      )
        return
      frame.contentWindow.postMessage({ type: 'zh-host', site, nonce: event.data.nonce }, platform)
    })
    root.append(styles, frame, trigger)
    document.body.appendChild(box)
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start, { once: true })
  else start()
})()
