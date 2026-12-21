<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { computed, ref, onMounted } from 'vue'
import { api, message, confirmAction, success, saveDownload } from '../../api'
import { useWorkspace } from '../../stores/workspace'
import type { EmployeeView, Thread } from '../../ai'
import { dateTime } from '../../utils'
import { ThumbsUp, ThumbsDown, Plus, Trash2, ShieldCheck } from '@lucide/vue'
const props = defineProps<{ employee: EmployeeView }>(),
  emit = defineEmits<{ reload: [] }>()
const ws = useWorkspace()
const levels = uiLabels({ profile: '个人画像', fact: '长期事实', daily: '每日记录', workflow: '工作流结论' })
type Layer = keyof typeof levels
type Key = { id: number; revision: number }
type Text = { layer: Layer; file: string; section: string; label: string; body: string }
type Row = Key &
  Text & {
    confidence: number
    state: 'proposed' | 'active'
    priorId: number
    createdAt: string
    sourceId?: number
    journalId?: number
  }
type Pref = {
  revision: number
  recall: boolean
  daily: boolean
  backend: string
  result: string
  nextReview?: string
}
type Hub = {
  items: Row[]
  unavailable: Key[]
  options: Pref
  copies: number
  ready: boolean
  backends: string[]
}
type Diff = {
  token: string
  skipped: number
  added: number
  conflicts: number
  skills: number
  changes: { skill: string; layer: string; before?: string; label: string; after: string }[]
}
type Log = { id: number; label: string; section: string; createdAt: string; flowId: number }
const base = '/ai/agents/' + props.employee.id
const url = (part = '') => base + '/facts' + part + '?skillId=' + props.employee.skillId
const hub = ref<Hub>(),
  error = ref(''),
  busy = ref(false),
  form = ref<Text>(),
  review = ref<Record<number, string>>({}),
  options = ref<Pref>(),
  layer = ref<Layer | 'all'>('all'),
  keyword = ref('')
const threads = ref<Thread[]>([]),
  thread = ref(0),
  journal = ref<Log[]>([]),
  entry = ref(0),
  linked = ref<number>(),
  data = ref(''),
  diff = ref<Diff>(),
  input = ref<HTMLInputElement>()
const pending = computed(() => hub.value?.items.filter((v) => v.state === 'proposed') || [])
const active = computed(() => hub.value?.items.filter((v) => v.state === 'active') || [])
const visible = computed(() =>
  active.value.filter(
    (v) =>
      (layer.value === 'all' || layer.value === v.layer) &&
      (v.file + v.section + v.label + v.body).toLowerCase().includes(keyword.value.toLowerCase()),
  ),
)
const old = (v: Row) => active.value.find((x) => x.id === v.priorId)
async function reload() {
  const h = await api<Hub>(url())
  hub.value = h
  options.value = { ...h.options }
  review.value = Object.fromEntries(h.items.map((x) => [x.id, x.body]))
}
async function act(action: () => Promise<unknown>, notice = '', refresh = true) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await action()
    if (refresh) {
      await reload()
      diff.value = undefined
      data.value = ''
      emit('reload')
    }
    if (notice) success(notice)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => act(reload, '', false))
async function settings() {
  const p = options.value
  if (!p) return
  const explain = p.backend
    ? '已确认的手填内容可手动同步到所选内网服务。启用召回后，会发送过滤后的问题用于排序。'
    : '仅在平台内检索。旧服务上的副本将排队移除。'
  if (
    !(await confirmAction(
      explain +
        ui(
          ' 自动回顾会在次日上午七点将本人前一天的部分文本发送给该员工默认模型。关闭自动召回将使引用旧事实的会话失效。',
        ),
      ui('保存记忆设置'),
    ))
  )
    return
  await act(
    () =>
      api(
        url('/settings'),
        { revision: p.revision, recall: p.recall, daily: p.daily, backend: p.backend, consent: true },
        'PUT',
      ),
    '已保存记忆设置',
  )
}
async function sync() {
  if (
    !(await confirmAction(
      ui('只同步已确认且可信的手填记录或清退停用的副本。会话原文和工作流结论不参与同步。'),
      ui('同步记忆索引'),
    ))
  )
    return
  await act(() => api(url('/sync'), { consent: true }), '已同步内网索引')
}
function draft() {
  linked.value = undefined
  form.value = { layer: 'fact', file: '长期事实', section: '业务', label: '', body: '' }
}
async function add() {
  if (!form.value) return
  const value = form.value
  await act(async () => {
    const row = await api<Row>(url(), { action: 'add', value, journalId: linked.value })
    form.value = undefined
    linked.value = undefined
    success(row.state === 'proposed' ? ui('已加入待确认列表') : ui('已写入个人记忆'))
  })
}
async function change(v: Key, action: string) {
  if (
    action === 'forget' &&
    !(await confirmAction(ui('引用此记录的对话需重新开始。确认移除个人记忆？'), ui('移除记忆')))
  )
    return
  if (
    action === 'accept' &&
    !(await confirmAction(ui('确认此内容可以用于后续对话。有同名记录时会替换旧值。'), ui('确认记忆')))
  )
    return
  await act(
    () =>
      api(url(), {
        id: v.id,
        revision: v.revision,
        action,
        value: action === 'accept' ? { body: review.value[v.id] } : undefined,
      }),
    '记忆已更新',
  )
}
async function listThreads() {
  await act(
    async () => {
      const res = await api<{ items: Thread[] }>(base + '/threads?state=open&page=1')
      threads.value = res.items.filter((x) => x.skillId === props.employee.skillId && !x.overrideId)
      thread.value = threads.value[0]?.id || 0
      if (!thread.value) throw Error(ui('最近会话中没有使用此技能和默认模型的对话'))
    },
    '',
    false,
  )
}
async function extract() {
  if (
    !(await confirmAction(
      ui('仅发送本人的简短纯文本问题给该员工默认模型，不发送附件和回答。内容会核对原文后进入待确认列表。'),
      ui('提炼候选'),
    ))
  )
    return
  await act(async () => {
    const v = await api<{ count: number }>(url('/extract'), { consent: true, threadId: thread.value })
    success(ui('提炼到 ') + v.count + ui(' 条候选'))
  })
}
async function listRecords() {
  await act(
    async () => {
      journal.value = await api<Log[]>(base + '/journal')
      entry.value = journal.value[0]?.id || 0
      if (!entry.value) throw Error(ui('此员工没有可用的工作流记录'))
    },
    '',
    false,
  )
}
async function useRecord() {
  const row = journal.value.find((x) => x.id === entry.value)
  if (!row) return
  await act(
    async () => {
      const sample = await api<{ body: string }>(url('/workflow'), { id: row.id })
      linked.value = row.id
      form.value = {
        layer: 'workflow',
        file: '流程-' + row.flowId,
        section: row.section.slice(0, 36),
        label: row.label.slice(0, 36),
        body: sample.body,
      }
    },
    '',
    false,
  )
}
async function exportFile() {
  if (
    !(await confirmAction(ui('文件含本人可迁移的记忆明文。请仅保存在获准的内网位置。'), ui('下载员工快照')))
  )
    return
  await act(
    async () =>
      saveDownload(
        await api<Blob>(url('/archive'), undefined, 'GET', true),
        '知衡-个人记忆-' + props.employee.id + '.zip',
      ),
    '',
    false,
  )
}
async function pick() {
  const f = input.value?.files?.[0]
  if (!input.value || !f) return
  input.value.value = ''
  diff.value = undefined
  data.value = ''
  await act(
    async () => {
      if (f.size > 2 * 1024 * 1024) throw Error(ui('请选择 2 MiB 以内的员工记忆快照'))
      const bytes = new Uint8Array(await f.arrayBuffer())
      let raw = ''
      for (let i = 0; i < bytes.length; i += 16384)
        raw += String.fromCharCode(...bytes.subarray(i, i + 16384))
      data.value = btoa(raw)
      diff.value = await api<Diff>(url('/archive'), { data: data.value })
    },
    '',
    false,
  )
}
async function apply() {
  if (
    !diff.value ||
    !(await confirmAction(
      ui('新偏好和常用问题将合并。导入的事实进入待确认列表，已有内容不会被覆盖。'),
      ui('确认合并'),
    ))
  )
    return
  await act(
    () => api(url('/archive'), { data: data.value, token: diff.value?.token, confirm: true }),
    '已处理员工快照',
  )
}
</script>
<template>
  <div class="stack fact-hub">
    <div class="row wrap">
      <ShieldCheck />
      <b>{{ ui('本人长期记忆') }}</b>
      <small>{{ ui('每轮最多自动使用 3 条，可信度低于 50 时停用。') }}</small>
    </div>
    <p class="alert bad" role="alert" v-if="error">{{ error }}</p>
    <fieldset class="stack" :disabled="busy" v-if="hub && options">
      <section class="panel pad stack tight">
        <p class="alert" v-if="!hub.ready">{{ ui('账号或服务授权已变化，请重新核实后保存。') }}</p>
        <label class="check">
          <input type="checkbox" v-model="options.recall" />
          {{ ui('在普通文本对话中按问题自动召回') }}
        </label>
        <label class="check">
          <input type="checkbox" v-model="options.daily" />
          {{ ui('次日 07:00 回顾本人对话（北京时间）') }}
        </label>
        <small v-if="options.result">{{ options.result }}</small>
        <label v-if="hub.backends.length || hub.copies">
          {{ ui('检索服务') }}
          <select v-model="options.backend">
            <option value="">{{ ui('仅平台本地') }}</option>
            <option v-for="alias in hub.backends" :key="alias">{{ alias }}</option>
          </select>
        </label>
        <div class="row wrap">
          <button @click="settings">{{ ui('保存记忆设置') }}</button>
          <button v-if="hub.options.backend || hub.copies" @click="sync">
            {{ ui('同步记忆索引 · 已有 {0} 条', hub.copies) }}
          </button>
        </div>
      </section>
      <div class="row wrap">
        <button @click="draft">
          <Plus />
          {{ ui('新增事实') }}
        </button>
        <button @click="listThreads">{{ ui('从会话提炼') }}</button>
        <button v-if="ws.can('ai:flow:view')" @click="listRecords">{{ ui('复核工作流结论') }}</button>
      </div>
      <div v-if="threads.length" class="row wrap">
        <select v-model="thread" :aria-label="ui('选择要提炼的会话')">
          <option v-for="x in threads" :key="x.id" :value="x.id">
            {{ x.title }} · {{ dateTime(x.updatedAt) }}
          </option>
        </select>
        <button @click="extract">{{ ui('提炼候选') }}</button>
      </div>
      <div v-if="journal.length" class="row wrap">
        <select v-model="entry" :aria-label="ui('要复核的工作流记录')">
          <option v-for="x in journal" :key="x.id" :value="x.id">
            {{ x.section }} / {{ x.label }} · {{ dateTime(x.createdAt) }}
          </option>
        </select>
        <button @click="useRecord">{{ ui('核验来源并摘录') }}</button>
      </div>
      <section class="panel pad stack tight" v-if="form">
        <label v-if="!linked">
          {{ ui('记忆层') }}
          <select v-model="form.layer">
            <option value="profile">{{ ui('个人画像') }}</option>
            <option value="fact">{{ ui('长期事实') }}</option>
            <option value="daily">{{ ui('每日记录') }}</option>
          </select>
        </label>
        <small v-else>{{ ui('工作流结论仅摘录前 180 字，请核对。原记录停用或撤权后停止引用。') }}</small>
        <div class="keys">
          <label>
            {{ ui('文件') }}
            <input v-model.trim="form.file" maxlength="36" />
          </label>
          <label>
            {{ ui('章节') }}
            <input v-model.trim="form.section" maxlength="36" />
          </label>
          <label>
            {{ ui('键') }}
            <input v-model.trim="form.label" maxlength="36" />
          </label>
        </div>
        <label>
          {{ ui('内容') }}
          <input v-model.trim="form.body" maxlength="180" :placeholder="ui('单行，不含敏感信息')" />
        </label>
        <small>{{ ui('层级、文件、章节和键相同的修改会先生成待确认项。') }}</small>
        <div class="row wrap">
          <button @click="form = undefined">{{ ui('取消') }}</button>
          <button
            class="primary"
            :disabled="!form.body || !form.label || !form.file || !form.section"
            @click="add"
          >
            {{ ui('保存记录') }}
          </button>
        </div>
      </section>
      <h3 v-if="pending.length">{{ ui('逐条确认 · {0}', pending.length) }}</h3>
      <article v-for="v in pending" :key="v.id" class="panel pad stack tight">
        <small>
          {{ levels[v.layer] }} · {{ v.file }} / {{ v.section }} / {{ v.label }} · {{ dateTime(v.createdAt) }}
        </small>
        <p v-if="old(v)" class="alert">{{ ui('已有内容 · {0}', old(v)?.body) }}</p>
        <input :aria-label="ui('候选内容')" v-model="review[v.id]" maxlength="180" />
        <div class="row wrap">
          <button @click="change(v, 'dismiss')">{{ old(v) ? ui('保留原值') : ui('忽略') }}</button>
          <button class="primary" @click="change(v, 'accept')">
            {{ old(v) ? ui('替换原值') : ui('确认记忆') }}
          </button>
        </div>
      </article>
      <div v-for="v in hub.unavailable" :key="v.id" class="row wrap">
        <small>{{ ui('来源已不可用 · #{0}', v.id) }}</small>
        <button @click="change(v, 'forget')">{{ ui('清除失效引用') }}</button>
      </div>
      <div class="row wrap">
        <select v-model="layer" :aria-label="ui('筛选记忆层')">
          <option value="all">{{ ui('全部生效记录') }}</option>
          <option v-for="(name, k) in levels" :key="k" :value="k">{{ name }}</option>
        </select>
        <input type="search" :placeholder="ui('搜索记忆')" v-model.trim="keyword" />
      </div>
      <small v-if="!visible.length">{{ ui('暂无匹配的记录') }}</small>
      <article class="panel pad stack tight" v-for="v in visible" :key="v.id">
        <small>{{ levels[v.layer] }} · {{ v.file }} / {{ v.section }} / {{ v.label }}</small>
        <b>{{ v.body }}</b>
        <div class="row wrap">
          <small>{{ ui('可信度 {0} {1}', v.confidence, v.confidence < 50 ? ui('· 已暂停') : '') }}</small>
          <button class="flat" @click="change(v, 'correct')">
            <ThumbsUp />
            {{ ui('准确') }}
          </button>
          <button class="flat" @click="change(v, 'wrong')">
            <ThumbsDown />
            {{ ui('不准确') }}
          </button>
          <button class="icon" :aria-label="ui('移除记忆')" @click="change(v, 'forget')"><Trash2 /></button>
        </div>
      </article>
      <details>
        <summary>{{ ui('员工记忆快照') }}</summary>
        <div class="stack">
          <small>
            {{
              ui(
                '含当前员工各已授权技能的个人常用问题、偏好、已确认的画像与事实。不含敏感条目、低可信内容、工作流结论和共享授权。',
              )
            }}
          </small>
          <div class="row wrap">
            <button @click="exportFile">{{ ui('下载员工快照') }}</button>
            <button @click="input?.click()">{{ ui('预览 ZIP') }}</button>
            <input type="file" ref="input" hidden accept=".zip" @change="pick" />
          </div>
          <template v-if="diff">
            <p>
              {{
                ui(
                  '涉及 {0} 个技能，新增 {1} 条，冲突 {2} 条，跳过 {3} 条',
                  diff.skills,
                  diff.added,
                  diff.conflicts,
                  diff.skipped,
                )
              }}
            </p>
            <div class="diffs">
              <p v-for="(x, i) in diff.changes" :key="i">
                {{ x.skill }} · {{ x.label }}
                <br />
                <del v-if="x.before">{{ x.before }}</del>
                {{ x.after }}
              </p>
            </div>
            <button v-if="diff.changes.length" @click="apply">{{ ui('确认合并') }}</button>
          </template>
        </div>
      </details>
    </fieldset>
  </div>
</template>
<style scoped>
.fact-hub,
fieldset {
  min-width: 0;
  overflow-wrap: anywhere;
}
fieldset {
  border: 0;
  padding: 0;
  margin: 0;
}
label:not(.check) {
  display: grid;
  gap: 6px;
}
input,
select {
  min-width: 0;
  max-width: 100%;
}
.keys {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 145px), 1fr));
  gap: 10px;
}
.diffs {
  max-height: 210px;
  overflow: auto;
}
summary {
  cursor: pointer;
  color: var(--brand);
  padding: 7px 0;
}
</style>
