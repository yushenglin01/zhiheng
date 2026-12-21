<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted } from 'vue'
import {
  Plus,
  Webhook,
  RefreshCw,
  Pause,
  Play,
  PencilLine,
  History,
  Trash2,
  KeyRound,
  CalendarClock,
  Send,
} from '@lucide/vue'
import Modal from '../../components/Modal.vue'
import TriggerEditor from './TriggerEditor.vue'
import Schedules from './Schedules.vue'
const scheduleOpen = ref(false)
import { useWorkspace } from '../../stores/workspace'
import { confirmAction, message, success, workspacePath } from '../../api'
import { dateTime } from '../../utils'
import { patterns, targets, rules, receiptLabels, type Rule, type Receipt } from '../../events'
const ws = useWorkspace(),
  items = ref<Rule[]>([]),
  editor = ref<{ item?: Rule }>(),
  issue = ref(''),
  busy = ref(false)
const log = ref<Rule>(),
  events = ref<Receipt[]>([]),
  token = ref(''),
  cred = ref<Rule>(),
  emitOpen = ref(false),
  sending = ref(false)
const topic = ref('order.closed'),
  text = ref(''),
  sender = ref(''),
  channel = ref(''),
  origin = window.location.origin,
  modalErr = ref('')
async function load() {
  busy.value = true
  issue.value = ''
  try {
    items.value = await rules.list()
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
function saved() {
  editor.value = undefined
  success(ui('规则已保存'))
  load()
}
function describe(v: Rule) {
  const f = v.spec.filter
  if (v.pattern === 'cron') return f.expression + ' · ' + f.zone
  if (v.pattern === 'content_match') return '包含「' + f.contains + '」'
  if (v.pattern === 'channel_message') return (f.channel || '所有渠道') + ' · ' + (f.sender || '所有发送者')
  return v.pattern === 'webhook'
    ? '业务事件入口'
    : (f.refId ? '来源 #' + f.refId : '授权范围内') + ' · ' + (f.phase || '任意状态')
}
async function change(t: Rule, remove = false) {
  const next = remove ? '删除规则' : t.enabled ? '暂停规则' : '启用规则'
  if (!(await confirmAction(t.enabled ? ui('未派发事件和入口令牌将失效，已派发任务保留。') : t.name, next)))
    return
  busy.value = true
  try {
    if (remove) await rules.remove(t)
    else await rules.toggle(t)
    await load()
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function history(t: Rule) {
  log.value = t
  modalErr.value = ''
  events.value = []
  try {
    events.value = await rules.history(t)
  } catch (e) {
    modalErr.value = message(e)
  }
}
function openToken(t?: Rule) {
  cred.value = t
  token.value = ''
  modalErr.value = ''
}
async function rotate(t: Rule, revoke = false) {
  if (
    t.hasToken &&
    !(await confirmAction(ui('现有令牌将立即失效。'), revoke ? ui('撤销令牌') : ui('重新签发')))
  )
    return
  busy.value = true
  modalErr.value = ''
  token.value = ''
  try {
    const res = await rules.token(t, revoke)
    t.revision = res.revision
    t.hasToken = !revoke
    token.value = res.token
  } catch (e) {
    modalErr.value = message(e)
  } finally {
    busy.value = false
  }
}
function openMessage() {
  emitOpen.value = true
  modalErr.value = ''
  text.value = ''
}
async function send() {
  if (!(await confirmAction(ui('会按当前身份真实派发命中的规则。'), ui('确认提交')))) return
  sending.value = true
  try {
    const v = await rules.emit(
      topic.value,
      text.value,
      topic.value === 'channel_message' ? sender.value : '',
      topic.value === 'channel_message' ? channel.value : '',
    )
    emitOpen.value = false
    success(ui('已接收，命中 ') + v.receipts.length + ui(' 条规则'))
  } catch (e) {
    modalErr.value = message(e)
  } finally {
    sending.value = false
  }
}
onMounted(load)
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('触发器') }}</h1>
        <p>{{ ui('按计划或内网事件启动工作，执行时重新核对你的授权。') }}</p>
      </div>
      <Schedules v-if="scheduleOpen" @close="scheduleOpen = false" />
      <div class="actions">
        <button @click="scheduleOpen = true">
          <CalendarClock />
          {{ ui('计划任务') }}
        </button>
        <button @click="load" :disabled="busy">
          <RefreshCw />
          {{ ui('刷新') }}
        </button>
        <button v-if="ws.can('ai:trigger:emit')" @click="openMessage">
          <Send />
          {{ ui('提交事件') }}
        </button>
        <button class="primary" v-if="ws.can('ai:trigger:run')" @click="editor = {}">
          <Plus />
          {{ ui('新建触发器') }}
        </button>
      </div>
    </div>
    <div role="alert" class="alert bad" v-if="issue">{{ issue }}</div>
    <div class="trigger-list" v-if="items.length">
      <section class="panel pad stack" v-for="v in items" :key="v.id">
        <div class="row wrap">
          <span class="badge">
            <CalendarClock v-if="v.pattern === 'cron'" />
            <Webhook v-else />
          </span>
          <div class="grow">
            <h2>{{ v.name }}</h2>
            <small>{{ patterns[v.pattern] }} · {{ describe(v) }}</small>
          </div>
          <span class="tag" :class="{ positive: v.enabled }">
            {{ v.enabled ? ui('已启用') : ui('已暂停') }}
          </span>
        </div>
        <div class="item-info stack tight">
          <div class="spread wrap">
            <small>{{ ui('执行目标') }}</small>
            <b>
              {{ targets[v.spec.target] }} #{{ v.spec.targetId }}
              {{ v.spec.version ? ' · v' + v.spec.version : '' }}
            </b>
          </div>
          <div v-if="v.nextAt" class="spread wrap">
            <small>{{ ui('下次执行') }}</small>
            {{ dateTime(v.nextAt) }}
          </div>
          <div class="spread wrap">
            <small>{{ ui('最近派发') }}</small>
            {{ v.lastAt ? dateTime(v.lastAt) : ui('尚未派发') }}
          </div>
          <div class="spread wrap">
            <small>{{ ui('触发限制') }}</small>
            {{ ui('{0} 次 / 分钟 · 冷却 {1} 秒', v.spec.filter.rate, v.spec.filter.cooldown) }}
          </div>
        </div>
        <p v-if="v.issue" class="alert">{{ v.issue }}</p>
        <div class="actions wrap">
          <button @click="history(v)">
            <History />
            {{ ui('记录') }}
          </button>
          <button
            v-if="
              v.enabled &&
              ['webhook', 'channel_message', 'content_match'].includes(v.pattern) &&
              ws.can('ai:trigger:hook')
            "
            @click="openToken(v)"
          >
            <KeyRound />
            {{ ui('入口令牌') }}
          </button>
          <template v-if="ws.can('ai:trigger:run')">
            <button :disabled="busy" @click="change(v)">
              <Pause v-if="v.enabled" />
              <Play v-else />
              {{ v.enabled ? ui('暂停') : ui('启用') }}
            </button>
            <button :aria-label="ui('编辑规则')" @click="editor = { item: v }"><PencilLine /></button>
            <button :aria-label="ui('删除规则')" @click="change(v, true)"><Trash2 /></button>
          </template>
        </div>
      </section>
    </div>
    <section class="panel pad stack" v-else-if="!busy && !issue">
      <div class="row">
        <span class="badge"><CalendarClock /></span>
        <div>
          <h2>{{ ui('暂无触发规则') }}</h2>
          <p>{{ ui('可以从工作日早上查询昨日投放消耗开始，也可以用内网消息触发工作流。') }}</p>
        </div>
      </div>
    </section>
    <TriggerEditor v-if="editor" :item="editor.item" @close="editor = undefined" @saved="saved" />
    <Modal v-if="log" :title="ui('触发记录 · ') + log.name" @close="log = undefined" wide>
      <div class="stack">
        <div class="spread wrap">
          <small>{{ ui('展示最近 100 次。已提交表示任务进入目标队列。') }}</small>
          <button @click="history(log)">
            <RefreshCw />
            {{ ui('刷新记录') }}
          </button>
        </div>
        <div v-for="x in events" :key="x.id" class="event row wrap">
          <div class="grow">
            <b>#{{ x.id }} · {{ x.origin }}</b>
            <small>{{ dateTime(x.createdAt) }} {{ x.issue }}</small>
          </div>
          <span class="tag" :class="{ positive: x.state === 'sent' }">{{ receiptLabels[x.state] }}</span>
          <router-link
            v-if="
              x.resultId &&
              (x.target === 'flow' ? ws.can('ai:flow:view') : x.target === 'agent' && ws.can('ai:run:view'))
            "
            :to="x.target === 'flow' ? '/workflows?tab=mine&run=' + x.resultId : '/runs?run=' + x.resultId"
          >
            {{ targets[x.target] }} #{{ x.resultId }}
          </router-link>
        </div>
        <p v-if="!events.length">{{ ui('暂无命中记录') }}</p>
        <div v-if="modalErr" class="alert bad">{{ modalErr }}</div>
      </div>
    </Modal>
    <Modal v-if="cred" :title="ui('入口令牌')" @close="openToken()">
      <div class="stack">
        <label>
          {{ ui('内网接收地址') }}
          <input readonly :value="origin + workspacePath() + '/events/' + cred.id" />
        </label>
        <p>
          {{
            ui(
              '仅向此规则发起 POST。使用 Authorization 的 Bearer 令牌，JSON 需包含 eventId、topic 和 content，渠道消息另传 channel 和 sender。',
            )
          }}
        </p>
        <label v-if="token">
          {{ ui('仅本次显示') }}
          <input
            readonly
            :value="token"
            autocomplete="off"
            @focus="($event.target as HTMLInputElement).select()"
          />
        </label>
        <p v-else>{{ cred.hasToken ? ui('已有有效令牌，无法再次读取。') : ui('尚未签发令牌。') }}</p>
        <div class="alert bad" v-if="modalErr">{{ modalErr }}</div>
      </div>
      <template #footer>
        <button v-if="cred.hasToken" :disabled="busy" @click="rotate(cred, true)">
          {{ ui('撤销令牌') }}
        </button>
        <button class="primary" :disabled="busy" @click="rotate(cred)">
          {{ cred.hasToken ? ui('重新签发') : ui('签发令牌') }}
        </button>
      </template>
    </Modal>
    <Modal v-if="emitOpen" :title="ui('提交业务事件')" @close="emitOpen = false">
      <div class="stack">
        <label>
          {{ ui('主题') }}
          <input v-model.trim="topic" :placeholder="ui('例如 order.closed 或 channel_message')" />
        </label>
        <div v-if="topic === 'channel_message'" class="grid">
          <label>
            {{ ui('渠道') }}
            <input v-model.trim="channel" />
          </label>
          <label>
            {{ ui('发送者') }}
            <input v-model.trim="sender" />
          </label>
        </div>
        <label>
          {{ ui('事件内容') }}
          <input v-model.trim="text" maxlength="500" />
        </label>
        <small>{{ ui('只匹配你自己的规则。请勿填入密钥或密码。') }}</small>
        <p v-if="modalErr" class="alert bad">{{ modalErr }}</p>
      </div>
      <template #footer>
        <button class="primary" :disabled="sending || !topic" @click="send">{{ ui('提交并派发') }}</button>
      </template>
    </Modal>
  </div>
</template>
<style scoped>
.trigger-list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(410px, 100%), 1fr));
  gap: 16px;
  align-items: start;
}
.badge {
  display: grid;
  place-items: center;
  background: var(--tint);
  color: var(--brand);
  height: 42px;
  width: 42px;
  border-radius: 12px;
}
.badge svg {
  height: 21px;
  width: 21px;
}
.item-info {
  padding: 15px 18px;
  background: var(--faint);
  border-radius: 10px;
  font-size: 13px;
}
.event {
  border-bottom: 1px solid var(--line);
  padding: 8px 0;
}
.event small {
  display: block;
}
.actions {
  flex-wrap: wrap;
}
h2,
small {
  overflow-wrap: anywhere;
}
</style>
