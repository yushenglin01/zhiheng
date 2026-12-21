<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref } from 'vue'
import { CalendarDays, FileText, Send } from '@lucide/vue'
import Modal from '../../components/Modal.vue'
import { api, confirmAction, success, message } from '../../api'
import { dateTime } from '../../utils'

const props = defineProps<{
  id: number
  media: boolean
  target: { name: string; calendars?: string[]; documents?: string[]; writable?: string[] }
}>()
defineEmits<{ close: [] }>()
type When = { timestamp?: string; date?: string }
type Entry = { summary: string; start_time: When; end_time: When }
type Asset = { id: number; filename: string; state: string; size: number }
const base = '/ai/channels/' + props.id + '/feishu'
const view = ref(
  props.target.calendars?.length ? 'calendar' : props.target.documents?.length ? 'document' : 'send',
)
const calendar = ref(props.target.calendars?.[0]),
  name = ref(props.target.documents?.[0])
const day = (d: Date) =>
  [d.getFullYear(), String(d.getMonth() + 1).padStart(2, '0'), String(d.getDate()).padStart(2, '0')].join('-')
const from = ref(day(new Date())),
  to = ref(day(new Date(Date.now() + 6 * 86400000)))
const schedule = ref<{ items: Entry[] | null; has_more?: boolean }>()
const doc = ref<{ title: string; revision_id: number; content: string }>()
const draft = ref(''),
  preview = ref<{ title: string; revision: number; ticket: string; expiresAt: string; text: string }>()
const assets = ref<Asset[]>(),
  busy = ref(false),
  error = ref('')
const writable = computed(() => name.value && props.target.writable?.includes(name.value))
const stamp = (v: When) =>
  v.date || (v.timestamp ? dateTime(new Date(Number(v.timestamp) * 1000).toISOString()) : '待确认')
async function run(fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await fn()
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
function reset() {
  doc.value = undefined
  preview.value = undefined
  draft.value = ''
  error.value = ''
  schedule.value = undefined
}
function change(tab: string) {
  reset()
  view.value = tab
}
function list() {
  return run(async () => {
    schedule.value = undefined
    schedule.value = await api(base, {
      action: 'calendar',
      name: calendar.value,
      from: new Date(from.value + 'T00:00:00').toISOString(),
      to: new Date(to.value + 'T23:59:59').toISOString(),
    })
  })
}
async function read() {
  reset()
  doc.value = await api(base, { action: 'read', name: name.value })
}
function prepare() {
  return run(async () => {
    preview.value = await api(base, {
      action: 'preview',
      name: name.value,
      revision: doc.value?.revision_id,
      text: draft.value,
    })
  })
}
function append() {
  return run(async () => {
    const p = preview.value
    if (!p) return
    preview.value = undefined
    await api(base, {
      action: 'append',
      name: name.value,
      revision: p.revision,
      text: p.text,
      ticket: p.ticket,
      confirm: true,
    })
    success(ui('已追加到文档末尾'))
    await read()
  })
}
function works() {
  return run(async () => {
    assets.value = (await api<{ items: Asset[] }>('/ai/media')).items.filter(
      (a) => a.state === 'succeeded' && a.size <= 12 * 1024 * 1024,
    )
  })
}
async function send(a: Asset) {
  if (
    !(await confirmAction(
      ui('将「') +
        a.filename +
        ui('」发送到你绑定的「') +
        props.target.name +
        ui('」私聊，已发出的作品无法收回。'),
      ui('确认发送'),
    ))
  )
    return
  return run(async () => {
    await api(base, { action: 'send', mediaId: a.id, confirm: true })
    success(ui('已发送到绑定的私聊'))
  })
}
</script>
<template>
  <Modal :title="target.name + ui(' · 飞书工具')" @close="$emit('close')">
    <div class="stack bot-tools">
      <div class="row wrap">
        <button
          v-if="target.calendars?.length"
          :disabled="busy"
          :class="{ primary: view === 'calendar' }"
          @click="change('calendar')"
        >
          <CalendarDays />
          {{ ui('日历') }}
        </button>
        <button
          v-if="target.documents?.length"
          :disabled="busy"
          :class="{ primary: view === 'document' }"
          @click="change('document')"
        >
          <FileText />
          {{ ui('文档') }}
        </button>
        <button v-if="media" :disabled="busy" :class="{ primary: view === 'send' }" @click="change('send')">
          <Send />
          {{ ui('发送作品') }}
        </button>
      </div>
      <small>{{ ui('仅显示管理员授权的资源。所有操作按当前账号复核权限并记录审计。') }}</small>
      <form class="stack" @submit.prevent="list" v-if="view === 'calendar'">
        <label>
          {{ ui('授权日历') }}
          <select v-model="calendar" :disabled="busy" @change="reset">
            <option v-for="item in target.calendars" :key="item">{{ item }}</option>
          </select>
        </label>
        <div class="row wrap range">
          <label>
            {{ ui('开始日期') }}
            <input type="date" required v-model="from" :disabled="busy" @input="reset" />
          </label>
          <label>
            {{ ui('结束日期') }}
            <input type="date" required v-model="to" :min="from" :disabled="busy" @input="reset" />
          </label>
        </div>
        <button :disabled="busy">{{ ui('查询日程') }}</button>
        <template v-if="schedule">
          <article v-for="(event, index) in schedule.items" :key="index">
            <b>{{ event.summary || ui('未命名日程') }}</b>
            <p>{{ ui('{0} 至 {1}', stamp(event.start_time), stamp(event.end_time)) }}</p>
          </article>
          <p v-if="!schedule.items?.length">{{ ui('所选日期内没有日程。') }}</p>
          <small v-if="schedule.has_more">{{ ui('仅显示前 100 条，缩短查询日期可查看其余日程。') }}</small>
        </template>
      </form>
      <template v-else-if="view === 'document'">
        <label>
          {{ ui('授权文档') }}
          <select v-model="name" :disabled="busy" @change="reset">
            <option v-for="item in target.documents" :key="item">{{ item }}</option>
          </select>
        </label>
        <button @click="run(read)" :disabled="busy">{{ ui('读取文档') }}</button>
        <article v-if="doc">
          <b>{{ ui('{0} · 版本 {1}', doc.title, doc.revision_id) }}</b>
          <pre>{{ doc.content }}</pre>
        </article>
        <template v-if="doc && writable">
          <label>
            {{ ui('追加到末尾') }}
            <textarea
              v-model="draft"
              rows="3"
              maxlength="1500"
              @input="preview = undefined"
              :placeholder="ui('仅支持纯文本')"
              :disabled="busy"
            />
          </label>
          <button v-if="!preview" @click="prepare" :disabled="busy || !draft.trim()">
            {{ ui('预览追加') }}
          </button>
          <template v-else>
            <article class="preview">
              <b>{{ ui('即将写入「{0}」版本 {1}', preview.title, preview.revision) }}</b>
              <pre>{{ preview.text }}</pre>
              <small>{{ ui('确认有效至 {0}，更新后无法在此撤销。', dateTime(preview.expiresAt)) }}</small>
            </article>
            <button class="primary" :disabled="busy" @click="append">{{ ui('确认追加') }}</button>
          </template>
        </template>
      </template>
      <template v-else>
        <button @click="works" :disabled="busy">{{ ui('读取最近的作品') }}</button>
        <small>{{ ui('显示最近 40 条记录中已生成且不超过 12 MiB 的作品，仅发送至本人。') }}</small>
        <p v-if="assets && !assets.length">{{ ui('没有可发送的作品。') }}</p>
        <article class="spread wrap" v-for="a in assets" :key="a.id">
          <b>{{ a.filename }}</b>
          <button @click="send(a)" :disabled="busy">{{ ui('发送至私聊') }}</button>
        </article>
      </template>
      <p v-if="error" role="alert" class="alert bad">{{ error }}</p>
      <p role="status" v-if="busy">{{ ui('正在核对内网服务响应…') }}</p>
    </div>
  </Modal>
</template>
<style scoped>
.bot-tools article {
  background: var(--faint);
  padding: 14px 16px;
  border-radius: 12px;
  border: 1px solid var(--line);
  overflow-wrap: anywhere;
}
.bot-tools .preview {
  background: var(--tint);
}
.bot-tools pre {
  white-space: pre-wrap;
  font: inherit;
  max-height: 28vh;
  overflow: auto;
  margin: 10px 0;
}
.range label {
  flex: 1 1 160px;
  min-width: 0;
}
</style>
