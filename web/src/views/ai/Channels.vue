<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  RefreshCw,
  MessagesSquare,
  Unlink,
  History,
  KeyRound,
  ShieldCheck,
  RotateCcw,
  Copy,
  Link2,
  Inbox,
} from '@lucide/vue'
import { api, confirmAction, message, success } from '../../api'
import { dateTime } from '../../utils'
import { useWorkspace } from '../../stores/workspace'
import type { EmployeeView } from '../../ai'
import Modal from '../../components/Modal.vue'
import PrivateTarget from './PrivateTarget.vue'
import FeishuTools from './FeishuTools.vue'

const names = uiLabels({ wecom: '企业微信', feishu: '飞书', dingtalk: '钉钉' })
const states = uiLabels({
  linked: '已连接',
  disconnected: '已解绑',
  expired: '已过期',
  pairing: '等待配对',
  invalid: '授权失效',
})
const statuses = uiLabels({
  waiting: '任务处理中',
  queued: '等待投递',
  sending: '投递中',
  delivered: '已送达网关',
  failed: '投递失败',
  blocked: '已停止',
})
const connectivity = uiLabels({
  online: '在线',
  connecting: '连接中',
  reconnecting: '重连中',
  offline: '离线',
})
type Target = {
  native?: { state: keyof typeof connectivity; attempts: number; last: string; next: string }
  calendars?: string[]
  documents?: string[]
  writable?: string[]
  media?: boolean
  voice?: boolean
  name: string
  alias: string
  network: keyof typeof names
  allowAnswers: boolean
  groups: boolean
}
type Link = {
  media: boolean
  voice: boolean
  progress: boolean
  follow: boolean
  groupsEnabled: boolean
  reports: boolean
  reviews: boolean
  id: number
  alias: string
  agentId: number
  skillId: number
  sourceId?: number
  answer: boolean
  signals: boolean
  enabled: boolean
  boundAt?: string
  expiresAt?: string
  createdAt: string
  status: keyof typeof states
}
type Job = {
  stage?: string
  voiceState?: string
  topic?: string
  workflowId?: number
  id: number
  linkId: number
  runId?: number
  state: keyof typeof statuses
  httpCode: number
  attempts: number
  nextAt: string
  createdAt: string
}
const ws = useWorkspace(),
  base = '/ai/channels',
  items = ref<Link[]>([]),
  targets = ref<Target[]>([]),
  employees = ref<EmployeeView[]>([])
const modal = ref<'issue' | 'key' | 'log' | 'tools'>(),
  robot = ref<Target>(),
  selected = ref<Link>(),
  jobs = ref<Job[]>([]),
  token = ref(''),
  busy = ref(false),
  issue = ref(''),
  credentials = ref({ agentId: 0, skillId: 0 }),
  answer = ref(false),
  signals = ref(false)
const media = ref(false),
  voice = ref(false),
  progress = ref(false)
const chatSkill = computed(
  () =>
    employees.value
      .find((x) => x.id === credentials.value.agentId)
      ?.skills.find((s) => s.skillId === credentials.value.skillId)?.kind === 'chat',
)
function utilities(l: Link) {
  const target = targets.value.find((t) => t.alias === l.alias)
  return (
    l.status === 'linked' &&
    target?.native &&
    (target?.calendars?.length || target?.documents?.length || (l.media && ws.can('ai:media:export')))
  )
}
function tools(l: Link) {
  selected.value = l
  robot.value = targets.value.find((t) => t.alias === l.alias)
  modal.value = 'tools'
}
const follow = ref(false),
  groupsEnabled = ref(false),
  reports = ref(false),
  reviews = ref(false)
const active = computed(() => items.value.filter((x) => x.enabled)),
  past = computed(() => items.value.filter((x) => !x.enabled))
const targetName = (alias: string) => targets.value.find((x) => x.alias === alias)?.name || alias
const employee = (x: Link) => employees.value.find((e) => e.id === x.agentId)
const assigned = (r: Target) => active.value.find((x) => x.alias === r.alias)
async function perform(fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  issue.value = ''
  try {
    await fn()
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function refresh() {
  const v = await api<{ targets: Target[]; links: Link[] }>(base)
  items.value = v.links
  targets.value = v.targets
}
function load() {
  return perform(async () => {
    await refresh()
    if (ws.can('ai:channel:link'))
      employees.value = (await api<{ items: EmployeeView[] }>(base + '/options')).items
  })
}
let timer = 0
function close() {
  window.clearTimeout(timer)
  modal.value = undefined
  issue.value = ''
  token.value = ''
}
onUnmounted(close)
function configure(t: Target) {
  close()
  robot.value = t
  media.value = voice.value = progress.value = false
  answer.value = false
  signals.value = false
  follow.value = groupsEnabled.value = reports.value = reviews.value = false
  credentials.value = { agentId: 0, skillId: 0 }
  modal.value = 'issue'
}
function observe(id: number) {
  timer = window.setTimeout(async () => {
    if (modal.value !== 'key' || selected.value?.id !== id) return
    try {
      await refresh()
      if (modal.value !== 'key' || selected.value?.id !== id) return
      const current = items.value.find((l) => l.id === id)
      if (current?.status === 'pairing') observe(id)
      else {
        close()
        if (current?.status === 'linked') success(ui('配对成功，已连接私聊'))
        else issue.value = ui('配对码已失效，请重新生成。')
      }
    } catch (e) {
      issue.value = message(e)
    }
  }, 3000)
}
function pair() {
  return perform(async () => {
    const data = await api<{ code: string; link: Link }>(base + '/pair', {
      alias: robot.value?.alias,
      ...credentials.value,
      answer: answer.value,
      signals: signals.value,
      follow: follow.value,
      groupsEnabled: groupsEnabled.value,
      media: chatSkill.value && media.value,
      voice: chatSkill.value && media.value && answer.value && voice.value,
      progress: progress.value,
      reports: reports.value,
      reviews: reviews.value,
    })
    selected.value = data.link
    token.value = data.code
    modal.value = 'key'
    observe(data.link.id)
    await refresh()
  })
}
async function copy() {
  try {
    await navigator.clipboard.writeText(token.value)
    success(ui('已复制，请仅发送给指定机器人'))
  } catch {
    issue.value = ui('浏览器无法写入剪贴板，请手动复制。')
  }
}
async function remove(l: Link) {
  if (
    !(await confirmAction(
      ui('将立即使配对码或绑定失效，并停止尚未完成的直接请求。已经交给网关的消息无法撤回。'),
      ui('解除绑定'),
    ))
  )
    return
  await perform(async () => {
    await api(base + '/' + l.id, {}, 'DELETE')
    await refresh()
    success(ui('已解除绑定'))
  })
}
function log(l: Link, retry?: number) {
  return perform(async () => {
    modal.value = 'log'
    if (selected.value?.id !== l.id) jobs.value = []
    selected.value = l
    if (retry) await api(base + '/messages/' + retry + '/retry', {})
    jobs.value = await api<Job[]>(base + '/' + l.id + '/history')
  })
}
onMounted(load)
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('消息渠道') }}</h1>
        <p>{{ ui('通过企业内网机器人私聊，使用本人获准的数字员工和数据源。') }}</p>
      </div>
      <button :disabled="busy" @click="load">
        <RefreshCw />
        {{ ui('刷新') }}
      </button>
    </div>
    <div class="alert bad" role="alert" v-if="issue && !modal">{{ issue }}</div>
    <section class="panel pad stack">
      <div class="spread wrap">
        <h2>{{ ui('我的连接') }}</h2>
        <small>{{ ui('已连接 {0} 个机器人', active.filter((a) => a.status === 'linked').length) }}</small>
      </div>
      <div v-for="l in active" :key="l.id" class="spread wrap line">
        <div class="row">
          <span class="badge"><MessagesSquare /></span>
          <div>
            <div class="row wrap">
              <h3>{{ targetName(l.alias) }}</h3>
              <span class="tag" :class="{ positive: l.status === 'linked' }">{{ states[l.status] }}</span>
            </div>
            <small>
              {{ employee(l)?.name || ui('员工 #') + l.agentId }} ·
              {{
                employee(l)?.skills.find((s) => s.skillId === l.skillId)?.skill || ui('技能 #') + l.skillId
              }}
              <template v-if="l.sourceId">
                · {{ ws.live.find((v) => v.id === l.sourceId)?.name || ui('数据源 #') + l.sourceId }}
              </template>
            </small>
            <p>
              {{ l.progress ? ui('进度卡片 · ') : '' }}{{ l.media ? ui('附件 · ') : ''
              }}{{ l.voice ? ui('语音 · ') : '' }}{{ l.follow ? ui('连续追问 · ') : ''
              }}{{ l.groupsEnabled ? ui('群提问 · ') : '' }}{{ l.reports ? ui('报告链接 · ') : ''
              }}{{ l.reviews ? ui('审批卡片 · ') : '' }}{{ l.answer ? ui('回复答案') : ui('仅回传状态')
              }}{{ l.signals ? ui(' · 联动触发器') : '' }} ·
              {{
                l.boundAt
                  ? ui('连接于 ') + dateTime(l.boundAt)
                  : ui('有效期至 ') + dateTime(l.expiresAt || l.createdAt)
              }}
            </p>
          </div>
        </div>
        <div class="actions">
          <button v-if="utilities(l)" @click="tools(l)">{{ ui('飞书工具') }}</button>
          <button v-if="l.boundAt" @click="log(l)">
            <History />
            {{ ui('投递记录') }}
          </button>
          <button @click="remove(l)" :disabled="busy">
            <Unlink />
            {{ ui('解除绑定') }}
          </button>
        </div>
      </div>
      <div v-if="!active.length" class="empty">
        <Inbox />
        <p>
          {{
            busy
              ? ui('正在读取连接…')
              : targets.length
                ? ui('选择下方机器人完成首次配对。')
                : ui('暂无连接，请联系管理员配置内网中继并授予绑定权限。')
          }}
        </p>
      </div>
    </section>
    <div class="gateways" v-if="targets.length">
      <section class="panel pad stack" v-for="t in targets" :key="t.alias">
        <div class="row">
          <span class="badge" :class="t.network"><Link2 /></span>
          <div>
            <h3>{{ t.name }}</h3>
            <small>
              {{ names[t.network] }} · {{ t.alias }} · {{ t.native ? ui('长连接') : ui('签名中继') }}
            </small>
          </div>
          <span class="tag" v-if="t.native" :class="{ positive: t.native.state === 'online' }">
            {{ connectivity[t.native.state] }}
          </span>
        </div>
        <div v-if="t.native" class="row wrap">
          <small>{{ ui('重连 {0} 次', t.native.attempts) }}</small>
          <small v-if="t.native.last && !t.native.last.startsWith('0001')">
            {{ ui('最近通信 {0}', dateTime(t.native.last)) }}
          </small>
          <small v-if="t.native.state === 'reconnecting'">
            {{ ui('下次尝试 {0}', dateTime(t.native.next)) }}
          </small>
        </div>
        <p>
          {{ t.allowAnswers ? ui('可以选择回传答案或任务状态。') : ui('仅回传任务状态，答案在平台查看。') }}
        </p>
        <button
          :class="{ primary: !assigned(t) }"
          @click="configure(t)"
          :disabled="busy || !!assigned(t)?.boundAt"
        >
          <KeyRound />
          {{ assigned(t)?.boundAt ? ui('已绑定') : assigned(t) ? ui('重新生成配对码') : ui('绑定私聊') }}
        </button>
      </section>
    </div>
    <div class="row safety">
      <ShieldCheck />
      <small>
        {{
          ui(
            '默认仅处理单次私聊。启用连续追问后，发送 /new 开启新会话，/help 查看命令。获准群内的提问仍只回复本人。',
          )
        }}
      </small>
    </div>
    <details v-if="past.length" class="panel pad">
      <summary>{{ ui('已结束的连接（{0}）', past.length) }}</summary>
      <div v-for="l in past" :key="l.id" class="line spread wrap">
        <b>{{ targetName(l.alias) }} · #{{ l.id }}</b>
        <small>{{ dateTime(l.createdAt) }} · {{ l.boundAt ? ui('已解绑') : ui('配对码失效') }}</small>
        <button @click="log(l)">{{ ui('投递记录') }}</button>
      </div>
    </details>
    <Modal v-if="modal === 'issue' && robot" :title="ui('绑定 ') + robot.name" @close="close">
      <form class="stack" id="pair" @submit.prevent="pair">
        <PrivateTarget :employees="employees" v-model="credentials" />
        <label class="tick">
          <input type="checkbox" v-model="follow" />
          {{ ui('连续追问，24 小时未使用自动重置') }}
        </label>
        <label class="tick" v-if="robot.groups">
          <input type="checkbox" v-model="groupsEnabled" />
          {{ ui('接收允许的群提问，始终私聊回复') }}
        </label>
        <label class="tick" v-if="!robot.native && ws.can('ai:channel:report')">
          <input type="checkbox" v-model="reports" />
          {{ ui('接收我的报告与收件箱链接，正文需登录查看') }}
        </label>
        <label class="tick" v-if="!robot.native && ws.can('ai:channel:review')">
          <input type="checkbox" v-model="reviews" />
          {{ ui('接收我有权处理的工作流审批卡片') }}
        </label>
        <label class="tick" v-if="robot.allowAnswers">
          <input type="checkbox" v-model="answer" />
          {{ ui('允许将答案摘要和引用发回我的私聊') }}
        </label>
        <label class="tick" v-if="robot.native && robot.network === 'feishu'">
          <input type="checkbox" v-model="progress" />
          {{ ui('用同一张卡片更新任务进度和核验后的结果') }}
        </label>
        <template v-if="robot.media">
          <small v-if="!chatSkill">{{ ui('选择文本对话技能后可授权私聊附件。') }}</small>
          <label v-else class="tick">
            <input type="checkbox" v-model="media" />
            {{ ui('允许内网模型处理我的私聊附件，每条限 3 MiB') }}
          </label>
          <label v-if="chatSkill && robot.voice && media && answer" class="tick">
            <input type="checkbox" v-model="voice" />
            {{ ui('允许语音转写和朗读回传，消耗本人的多媒体额度') }}
          </label>
        </template>
        <label class="tick" v-if="ws.can('ai:channel:signal')">
          <input type="checkbox" v-model="signals" />
          {{ ui('同时允许消息命中我的触发器') }}
        </label>
        <small>
          {{ ui('仅在组织批准的内网环境使用。消息由你选定的员工处理，其他人拿到配对码也可能以你名义提问。') }}
        </small>
        <p role="alert" v-if="issue" class="alert bad">{{ issue }}</p>
      </form>
      <template #footer>
        <button @click="close">{{ ui('取消') }}</button>
        <button class="primary" form="pair" :disabled="!credentials.skillId || busy">
          {{ ui('生成配对码') }}
        </button>
      </template>
    </Modal>
    <Modal v-if="modal === 'key' && robot" :title="ui('等待私聊配对')" @close="close">
      <div class="stack">
        <p>
          {{
            ui('在{0}单独向「{1}」发送下方完整配对码。请勿转发或发至群聊。', names[robot.network], robot.name)
          }}
        </p>
        <div class="row wrap">
          <code class="key">{{ token }}</code>
          <button @click="copy">
            <Copy />
            {{ ui('复制') }}
          </button>
        </div>
        <small>{{ ui('10 分钟内有效，仅展示一次。重新生成会使旧码失效。') }}</small>
        <div role="status">{{ ui('正在等待机器人确认…') }}</div>
        <p role="alert" v-if="issue" class="alert bad">{{ issue }}</p>
      </div>
    </Modal>
    <FeishuTools
      v-if="modal === 'tools' && selected && robot"
      :target="robot"
      :id="selected.id"
      :media="selected.media && ws.can('ai:media:export')"
      @close="close"
    />
    <Modal v-if="modal === 'log' && selected" :title="ui('投递记录')" @close="close">
      <div class="stack">
        <div class="spread">
          <h3>{{ targetName(selected.alias) }}</h3>
          <button :disabled="busy" @click="log(selected)">
            <RefreshCw />
            {{ ui('刷新') }}
          </button>
        </div>
        <p role="alert" v-if="issue" class="alert bad">{{ issue }}</p>
        <div class="empty" v-if="!jobs.length && !busy">{{ ui('暂无记录') }}</div>
        <div class="line spread wrap" v-for="j in jobs" :key="j.id">
          <div>
            <b>
              {{
                j.workflowId
                  ? (j.topic === 'review' ? ui('审批卡片') : ui('报告链接')) + ' #' + j.workflowId
                  : j.runId
                    ? ui('任务 #') + j.runId
                    : j.topic
                      ? ui('会话命令')
                      : ui('配对通知')
              }}
            </b>
            <p>
              {{
                ui(
                  '{0}{1}{2} · 已尝试 {3} 次{4}',
                  j.stage ? j.stage + ' · ' : '',
                  j.voiceState
                    ? ui('语音') +
                        (j.voiceState === 'delivered'
                          ? ui('已送达')
                          : j.voiceState === 'failed'
                            ? ui('发送失败')
                            : ui('处理中')) +
                        ' · '
                    : '',
                  dateTime(j.createdAt),
                  j.attempts,
                  j.httpCode ? ' · HTTP ' + j.httpCode : '',
                )
              }}
            </p>
          </div>
          <span class="tag" :class="{ positive: j.state === 'delivered' }">{{ statuses[j.state] }}</span>
          <button
            v-if="j.state === 'failed' && selected.status === 'linked' && ws.can('ai:channel:link')"
            :disabled="busy"
            @click="log(selected, j.id)"
          >
            <RotateCcw />
            {{ ui('重试') }}
          </button>
        </div>
        <small>{{ ui('送达表示内网网关已接收，最终阅读状态请查看消息客户端。') }}</small>
      </div>
    </Modal>
  </div>
</template>
<style scoped>
.line {
  border-top: 1px solid var(--line);
  padding: 16px 0 2px;
}
.line p,
.gateways p {
  margin: 6px 0 0;
  font-size: 13px;
  color: var(--muted);
}
.gateways {
  display: grid;
  gap: 16px;
  grid-template-columns: repeat(auto-fit, minmax(min(270px, 100%), 1fr));
}
.badge {
  height: 42px;
  width: 42px;
  flex: none;
  display: grid;
  place-items: center;
  background: var(--lavender, #eeefff);
  color: var(--brand);
  border-radius: 13px;
}
.wecom {
  background: var(--soft, #e8f7f4);
  color: var(--green-ink, #187d76);
}
.dingtalk {
  background: var(--blue-wash, #eaf4ff);
  color: var(--blue-ink, #1970c7);
}
.safety svg {
  flex: none;
  color: var(--brand);
}
.tick {
  display: flex;
  align-items: center;
  flex-direction: row;
  gap: 8px;
}
.tick input {
  width: auto;
}
.key {
  user-select: all;
  overflow-wrap: anywhere;
  background: var(--lavender, #f1f3ff);
  padding: 12px;
  border-radius: 9px;
  color: var(--brand);
}
summary {
  cursor: pointer;
}
.line h3,
.gateways h3 {
  overflow-wrap: anywhere;
}
.line .row {
  min-width: 0;
}
</style>
