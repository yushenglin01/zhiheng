<script setup lang="ts">
import { ui } from '../../i18n'

import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { ShieldCheck, Send, ArrowUpRight, RotateCcw, LogOut } from '@lucide/vue'
import { widgetPath, approvalPath, siteId, sender, type Site, type Permission } from '../../embedded'
import { uploadData } from '../../media'
import { saveDownload } from '../../api'
import { toolArguments } from '../../toolFields'
import ToolFields from '../ai/ToolFields.vue'
type Uploaded = { name: string; data: string }
type FileInfo = { name: string; id: number }
type Reply = { files?: FileInfo[]; id: number; state: string; text?: string }
type Turn = {
  upload?: Uploaded
  files?: FileInfo[]
  args?: Record<string, unknown>
  question: string
  answer: string
  state: string
  key: string
  id?: number
  previousId?: number
}
const file = ref<File>(),
  consent = ref(false),
  params = ref<Record<string, string>>({})
function pick(e: Event) {
  const input = e.target as HTMLInputElement
  file.value = input.files?.[0]
  input.value = ''
  consent.value = false
}
function review() {
  if (!access.value?.reviews) return
  const popup = window.open(
    approvalPath + '?site=' + alias + '&review=' + access.value.id + '#' + crypto.randomUUID(),
    '_blank',
    'popup,width=540,height=760',
  )
  if (!popup) issue.value = ui('请允许本站打开审批窗口。')
}
async function download(runId: number | undefined, f: FileInfo) {
  if (!runId) return
  try {
    const response = await post<Uploaded>('file', { runId, fileId: f.id })
    const raw = Uint8Array.from(atob(response.data), (s) => s.charCodeAt(0))
    saveDownload(new Blob([raw], { type: 'application/octet-stream' }), response.name)
  } catch (e) {
    issue.value = e instanceof Error ? e.message : ui('无法读取附件')
  }
}
const alias = location.pathname.slice(widgetPath.length),
  origin = location.origin,
  handshake = crypto.randomUUID()
const site = ref<Site>(),
  connected = ref(false),
  issue = ref(''),
  question = ref(''),
  access = ref<Permission>(),
  turns = ref<Turn[]>([]),
  posting = ref(false),
  retry = ref(false)
const area = ref<HTMLElement>(),
  until = ref(''),
  waiting = ref(false)
let popup: Window | null = null,
  nonce = '',
  previousId: number | undefined,
  base = '',
  heartbeat = 0,
  closed = 0,
  timeout = 0,
  verify = 0
async function scroll() {
  await nextTick()
  if (area.value) area.value.scrollTop = area.value.scrollHeight
}
function revoke(note = '') {
  tokenReset()
  file.value = undefined
  consent.value = false
  params.value = {}
  question.value = ''
  turns.value = []
  previousId = undefined
  posting.value = false
  retry.value = false
  issue.value = note
}
function tokenReset() {
  window.clearInterval(heartbeat)
  window.clearTimeout(verify)
  access.value = undefined
}
async function post<T>(op: string, data: object = {}, keepalive = false): Promise<T> {
  const ticket = access.value?.token
  if (!ticket) throw new Error(ui('会话尚未授权'))
  const r = await fetch(base + '/' + op, {
    method: 'POST',
    credentials: 'omit',
    redirect: 'error',
    cache: 'no-store',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ticket, ...data }),
    keepalive,
    signal: keepalive ? undefined : AbortSignal.timeout(40000),
  })
  if (ticket !== access.value?.token) throw new Error(ui('会话已结束'))
  const v = await r.json()
  if (!r.ok) {
    if ([401, 403].includes(r.status)) revoke('授权已失效，请重新连接。')
    throw new Error(v.error || ui('请求没有完成'))
  }
  return v as T
}
function disconnect() {
  if (access.value) void post('close', {}, true).catch(() => {})
  revoke()
}
function message(e: MessageEvent) {
  if (!site.value) return
  if (sender(e, window.parent, site.value.origin, 'zh-host', alias, handshake)) {
    connected.value = true
    window.clearTimeout(timeout)
    return
  }
  if (!connected.value || !waiting.value || !sender(e, popup, origin, 'zh-access', alias, nonce)) return
  const g: Permission = e.data.grant
  if (!g || !/^ze_[a-f0-9]{64}$/.test(g.token) || !Number.isFinite(Date.parse(g.expiresAt))) return
  window.clearInterval(closed)
  waiting.value = false
  popup = null
  revoke()
  access.value = g
  const expiry = Date.parse(g.expiresAt)
  until.value = new Date(expiry).toLocaleTimeString('zh-CN', {
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
  verify = window.setTimeout(() => revoke('授权已到期，请重新连接。'), Math.max(0, expiry - Date.now()))
  heartbeat = window.setInterval(() => {
    if (access.value && !posting.value) void post('check').catch(() => {})
  }, 12000)
}
onMounted(async () => {
  document.title = '知衡 · 内网助手'
  if (!siteId.test(alias) || window === window.parent) {
    issue.value = ui('请从已登记的内网门户打开对话。')
    return
  }
  window.addEventListener('message', message)
  window.addEventListener('pagehide', disconnect)
  try {
    const r = await fetch('/api/embedded-chat/' + alias, { credentials: 'omit', redirect: 'error' })
    if (!r.ok) throw new Error()
    const p: Site = await r.json()
    site.value = p
    base = (p.spaceId ? '/api/w/' + p.spaceId : '/api') + widgetPath + alias
    window.parent.postMessage({ type: 'zh-ready', nonce: handshake, site: alias }, p.origin)
    timeout = window.setTimeout(() => {
      if (!connected.value) issue.value = ui('无法确认门户来源，请重新打开。')
    }, 7000)
  } catch {
    issue.value = ui('无法加载内网门户配置。')
  }
})
onBeforeUnmount(() => {
  window.removeEventListener('message', message)
  window.removeEventListener('pagehide', disconnect)
  window.clearInterval(closed)
  window.clearTimeout(timeout)
  popup?.close()
  disconnect()
})
function open() {
  if (!connected.value || waiting.value) return
  nonce = crypto.randomUUID()
  popup = window.open(approvalPath + '?site=' + alias + '#' + nonce, '_blank', 'popup,width=514,height=750')
  if (!popup) {
    issue.value = ui('请允许此站点弹出知衡授权窗口。')
    return
  }
  waiting.value = true
  issue.value = ''
  closed = window.setInterval(() => {
    if (popup?.closed) {
      window.clearInterval(closed)
      window.setTimeout(() => {
        if (popup?.closed) {
          popup = null
          waiting.value = false
        }
      }, 500)
    }
  }, 600)
}
const pause = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms))
async function send(resume = false) {
  if (posting.value || !access.value) return
  const token = access.value.token
  if (!resume) {
    const text = question.value.trim()
    if (!text || retry.value) return
    if (file.value && !consent.value) {
      issue.value = ui('请先确认附件处理')
      return
    }
    posting.value = true
    try {
      const args =
        access.value.kind === 'tool' ? toolArguments(access.value.params || {}, params.value) : undefined
      const upload = file.value ? { name: file.value.name, data: await uploadData(file.value) } : undefined
      if (token !== access.value?.token) return
      turns.value.push({
        upload,
        args,
        question: text,
        key: crypto.randomUUID(),
        state: '正在提交',
        answer: '',
        previousId,
      })
      file.value = undefined
      consent.value = false
      params.value = {}
    } catch (e) {
      issue.value = e instanceof Error ? e.message : ui('无法读取附件')
      return
    } finally {
      posting.value = false
    }
    question.value = ''
  }
  const t = turns.value.at(-1)
  if (!t) return
  posting.value = true
  retry.value = false
  issue.value = ''
  scroll()
  try {
    if (!t.id) {
      const created = await post<{ id: number }>('send', {
        question: t.question,
        key: t.key,
        previousId: t.previousId,
        files: t.upload ? [t.upload] : undefined,
        consent: !!t.upload,
        arguments: t.args,
      })
      t.id = created.id
      t.upload = undefined
    }
    while (access.value?.token === token) {
      const result = await post<Reply>('read', { runId: t.id })
      if (access.value?.token !== token) return
      t.files = result.files
      if (result.state === 'succeeded') {
        t.answer = result.text || '已完成。'
        if (access.value?.kind === 'chat' || access.value?.kind === 'data') previousId = t.id
        t.state = ''
        break
      }
      if (!['running', 'queued', 'pending'].includes(result.state)) {
        t.state = result.state === 'rejected' ? '本次申请已驳回。' : '任务未完成，请在知衡运行记录中查看。'
        break
      }
      t.state =
        result.state === 'pending' ? '等待平台审批…' : result.state === 'queued' ? '正在排队…' : '正在处理…'
      await pause(result.state === 'pending' ? 3000 : 1200)
    }
  } catch (e) {
    if (access.value?.token === token) {
      t.state = '未收到回复'
      issue.value = e instanceof Error ? e.message : ui('暂时无法连接知衡')
      retry.value = true
    }
  } finally {
    if (access.value?.token === token) posting.value = false
    scroll()
  }
}
function nextQuestion() {
  if (!turns.value.length) return
  retry.value = false
  issue.value = ''
  question.value = turns.value.at(-1)?.question || ''
}
</script>
<template>
  <main class="chat">
    <header class="row">
      <img src="/mark.svg" alt="" width="30" />
      <div class="grow">
        <b>{{ access?.agent || ui('知衡助手') }}</b>
        <small>
          {{ access ? access.skill + ' · ' + until + ui(' 到期') : site?.name || ui('内网对话') }}
        </small>
      </div>
      <button v-if="access?.reviews" @click="review">{{ ui('工具审批') }}</button>
      <button v-if="access" @click="disconnect">
        <LogOut />
        {{ ui('结束') }}
      </button>
    </header>
    <div class="start" v-if="!access">
      <div class="shield"><ShieldCheck :size="34" /></div>
      <h1>{{ ui('用自己的权限提问') }}</h1>
      <p>{{ ui('在知衡中选择员工和技能。授权仅在本窗口有效，最长 15 分钟。') }}</p>
      <button v-if="connected" class="primary" @click="open" :disabled="waiting">
        {{ waiting ? ui('等待授权…') : ui('打开知衡授权') }}
        <ArrowUpRight />
      </button>
      <small v-if="issue" role="alert">{{ issue }}</small>
    </div>
    <template v-else>
      <div class="history" ref="area" aria-live="polite">
        <div v-if="!turns.length" class="answer">{{ ui('已连接{0}，请问你想了解什么？', access.agent) }}</div>
        <article v-for="turn in turns" :key="turn.key">
          <div class="question">{{ turn.question }}</div>
          <button v-for="f in turn.files" :key="f.id" class="attachment" @click="download(turn.id, f)">
            {{ ui('下载 {0}', f.name) }}
          </button>
          <div class="answer">{{ turn.answer || turn.state }}</div>
        </article>
      </div>
      <div v-if="issue" class="warn" role="alert">
        {{ issue }}
        <div v-if="retry" class="row">
          <button @click="send(true)">
            <RotateCcw />
            {{ ui('重试') }}
          </button>
          <button @click="nextQuestion">{{ ui('修改问题') }}</button>
        </div>
      </div>
      <div v-if="access.attachments && !retry" class="extras stack tight">
        <label class="row wrap">
          {{ ui('上传附件') }}
          <input type="file" :aria-label="ui('上传附件')" :disabled="posting" @change="pick" />
        </label>
        <label v-if="file" class="tick">
          <input type="checkbox" v-model="consent" :disabled="posting" />
          {{ ui('同意由授权服务处理 {0}', file.name) }}
        </label>
      </div>
      <div v-if="access.kind === 'tool'" class="extras stack tight">
        <small>{{ ui('每次提交仅在另一位审批人批准后执行。') }}</small>
        <ToolFields v-if="access.params && !posting && !retry" :params="access.params" v-model="params" />
      </div>
      <div class="row entry">
        <input
          v-model="question"
          maxlength="500"
          :aria-label="ui('输入问题')"
          @keydown.enter="!$event.isComposing && send()"
          autocomplete="off"
          :placeholder="ui('输入问题…')"
          :disabled="posting || retry"
        />
        <button
          class="primary"
          :disabled="!question.trim() || posting || retry || (!!file && !consent)"
          :aria-label="ui('发送')"
          @click="send()"
        >
          <Send />
        </button>
      </div>
    </template>
  </main>
</template>
<style scoped>
.chat {
  height: 100dvh;
  background: var(--wash, #f6f7fc);
  display: flex;
  flex-direction: column;
  overscroll-behavior: contain;
  color: var(--ink);
  font-size: 14px;
}
header,
.extras {
  padding: 8px 14px;
  background: var(--var(--surface, white));
  max-height: 32dvh;
  overflow: auto;
  overflow-wrap: anywhere;
}
.extras input[type='file'] {
  max-width: 100%;
  width: 190px;
  min-width: 0;
}
.attachment {
  max-width: 100%;
  min-width: 0;
  white-space: normal;
  overflow-wrap: anywhere;
  margin-bottom: 8px;
}
.entry {
  padding: 16px;
  background: var(--surface, white);
  border-bottom: 1px solid var(--line);
}
header b {
  font-size: 16px;
}
header small {
  display: block;
  margin-top: 4px;
}
.start {
  display: flex;
  align-items: center;
  justify-content: center;
  flex-direction: column;
  flex: 1;
  padding: 24px;
  text-align: center;
  gap: 18px;
  background: var(--surface, white);
  overflow: auto;
}
.start p {
  max-width: 260px;
  line-height: 1.8;
  color: var(--muted);
}
.start h1 {
  font-size: 19px;
}
.shield {
  display: grid;
  place-items: center;
  width: 64px;
  height: 64px;
  color: var(--brand);
  background: var(--lavender, #eeefff);
  border-radius: 20px;
}
.start button {
  min-width: 178px;
}
.history {
  flex: 1;
  overflow: auto;
  overscroll-behavior: contain;
  padding: 18px 14px;
}
.answer,
.question {
  width: fit-content;
  max-width: 92%;
  padding: 11px 14px;
  line-height: 1.75;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  margin-bottom: 15px;
}
.answer {
  background: var(--surface, white);
  border: 1px solid var(--stroke, #e5e9f5);
  border-radius: 5px 15px 15px 15px;
}
.question {
  background: var(--accent-solid, var(--brand));
  color: white;
  border-radius: 15px 5px 15px 15px;
  margin-left: auto;
}
.warn {
  color: var(--amber-ink, #9f4226);
  padding: 10px 14px;
  overflow-wrap: anywhere;
}
.warn .row {
  margin-top: 8px;
}
.entry {
  border-top: 1px solid var(--line);
  border-bottom: 0;
}
.entry input {
  flex: 1;
  min-width: 0;
}
.entry button {
  flex: none;
}
</style>
<style>
html:has(.chat),
body:has(.chat),
#app:has(.chat) {
  min-width: 0;
}
</style>
