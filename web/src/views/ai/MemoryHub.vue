<script setup lang="ts">
import { ui } from '../../i18n'

import { onMounted, ref, computed } from 'vue'
import { ai, type EmployeeView, type Memory } from '../../ai'
import { api, message, confirmAction, success } from '../../api'
import { dateTime } from '../../utils'
const props = defineProps<{ employee: EmployeeView; notes: Memory[] }>()
const emit = defineEmits<{ reload: []; close: [] }>()
interface Candidate {
  id: number
  revision: number
  body: string
  score: number
  kind: string
  expiresAt: string
}
interface Hub {
  settings: { revision: number; enabled: boolean; consolidate: boolean; lastCycle?: string }
  inbox: Candidate[]
  links: { id: number; noteId: number; agentId: number; skillId: number; revision: number }[]
}
const data = ref<Hub>(),
  busy = ref(false),
  error = ref(''),
  days = ref(30),
  notesId = ref(0),
  target = ref(0),
  destinations = ref<{ name: string; agentId: number; skillId: number }[]>([])
const src = '/ai/agents/' + props.employee.id + '/memory-',
  skillId = props.employee.skillId
const own = computed(() => props.notes.filter((n) => !n.linkId))
const format = 'zhiheng.preferences.v1'
const selected = computed(() => own.value.find((n) => n.id === notesId.value))
const label = (id: number, s: number) =>
  destinations.value.find((v) => v.agentId === id && v.skillId === s)?.name || '员工 #' + id
async function refresh() {
  data.value = await api<Hub>(src + 'hub?skillId=' + skillId)
}
async function act(fn: () => Promise<unknown>, msg: string) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await fn()
    await refresh()
    emit('reload')
    success(msg)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(async () => {
  try {
    await refresh()
    const list = await ai.agents()
    destinations.value = list.items.flatMap((a) =>
      a.skills
        .filter(
          (s) =>
            s.kind === 'chat' && s.run && a.memory && (a.id !== props.employee.id || s.skillId !== skillId),
        )
        .map((s) => ({ name: a.name + ' · ' + s.skill, agentId: a.id, skillId: s.skillId })),
    )
  } catch (e) {
    error.value = message(e)
  }
})
async function save(now: boolean) {
  if (!data.value) return
  const { revision, enabled, consolidate } = data.value.settings
  await act(
    () => api(src + 'hub', { skillId, revision, enabled, consolidate, now }, 'PUT'),
    now ? '已按使用次数和置顶顺序归纳，至少需要两条不同的偏好' : '已保存偏好设置',
  )
}
async function review(c: Candidate, accept: boolean) {
  await act(
    () => api('/ai/memory-inbox/' + c.id, { revision: c.revision, body: c.body, accept, days: days.value }),
    accept ? '偏好已保存，使用时请勾选' : '已忽略该建议',
  )
}
async function share() {
  const n = selected.value,
    d = destinations.value[target.value]
  if (
    !n ||
    !d ||
    !(await confirmAction(
      ui('该偏好可在你与「') + d.name + ui('」对话时选择。源偏好变更或撤回后关联失效。'),
      ui('关联偏好'),
    ))
  )
    return
  await act(
    () =>
      api('/ai/memory/' + n.id + '/link', { revision: n.revision, agentId: d.agentId, skillId: d.skillId }),
    '已关联',
  )
}
async function revoke(id: number, revision: number) {
  if (await confirmAction(ui('使用过此关联的回答会失效。'), ui('撤回关联')))
    await act(() => api('/ai/memory-links/' + id, { revision }, 'DELETE'), '已撤回')
}
const selector = ref<HTMLInputElement>()
async function backup() {
  if (
    !(await confirmAction(
      ui('快照为明文 JSON，仅包含本人在当前技能中保存的内容。请妥善保管。'),
      ui('下载记忆快照'),
    ))
  )
    return
  const items = own.value.map(({ kind, body, pinned, expiresAt }) => ({ kind, body, pinned, expiresAt }))
  const url = URL.createObjectURL(
    new Blob([JSON.stringify({ format, items }, null, 2)], { type: 'application/json' }),
  )
  const a = document.createElement('a')
  a.href = url
  a.download = 'zhiheng-preferences.json'
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
async function restore() {
  const f = selector.value?.files?.[0]
  if (!f || !selector.value) return
  selector.value.value = ''
  try {
    if (f.size > 128 * 1024) throw Error(ui('快照上限 128 KiB'))
    const v = JSON.parse(await f.text())
    if (v?.format !== format || !Array.isArray(v.items) || v.items.length < 1 || v.items.length > 40)
      throw Error(ui('请使用知衡记忆快照'))
    if (
      !(await confirmAction(
        ui('追加 ') + v.items.length + ui(' 条记录到当前员工。重复、过期或超限将全部取消。'),
        ui('导入记忆快照'),
      ))
    )
      return
    await act(() => api(src + 'import', { format, items: v.items, skillId, confirm: true }), '快照已导入')
  } catch (e) {
    error.value = message(e)
  }
}
</script>
<template>
  <div class="stack">
    <div class="alert bad" role="alert" v-if="error">{{ error }}</div>
    <template v-if="data">
      <section class="sys-box pad stack tight">
        <b>{{ ui('提取与归纳') }}</b>
        <label class="check">
          <input type="checkbox" v-model="data.settings.enabled" />
          {{ ui('从明确表达偏好的问题中提取建议') }}
        </label>
        <small>
          {{ ui('仅识别本人新发的「请记住…」「以后请…」等明确偏好。跳过引用、附件和模型回复。') }}
        </small>
        <label class="check">
          <input type="checkbox" v-model="data.settings.consolidate" />
          {{ ui('每日汇总已保存偏好') }}
        </label>
        <small>{{ ui('所有建议需本人确认，7 天后过期。关闭并保存将清空对应的待确认建议。') }}</small>
        <div class="row wrap">
          <button class="primary" :disabled="busy" @click="save(false)">{{ ui('保存设置') }}</button>
          <button :disabled="busy" @click="save(true)">{{ ui('保存并立即归纳') }}</button>
        </div>
        <small v-if="data.settings.lastCycle">
          {{ ui('上次归纳 {0}', dateTime(data.settings.lastCycle)) }}
        </small>
      </section>
      <div class="row wrap">
        <b class="grow">{{ ui('待确认建议 · {0}', data.inbox.length) }}</b>
        <label v-if="data.inbox.length">
          {{ ui('接受后保留') }}
          <select v-model="days">
            <option v-for="v in [7, 30, 90, 365]" :key="v" :value="v">{{ ui('{0} 天', v) }}</option>
          </select>
        </label>
      </div>
      <section v-for="v in data.inbox" :key="v.id" class="sys-box pad stack tight">
        <small>
          {{
            ui(
              '{0} · 出现 {1} 次 · {2} 到期',
              v.kind === 'summary' ? ui('多条归纳') : ui('对话提取'),
              v.score,
              dateTime(v.expiresAt),
            )
          }}
        </small>
        <input v-model.trim="v.body" maxlength="240" :aria-label="ui('核对建议内容')" />
        <div class="row">
          <button class="primary" @click="review(v, true)" :disabled="busy || !v.body">
            {{ ui('确认保存') }}
          </button>
          <button @click="review(v, false)" :disabled="busy">{{ ui('忽略') }}</button>
        </div>
      </section>
      <section class="sys-box pad stack tight">
        <b>{{ ui('跨员工关联') }}</b>
        <small>{{ ui('只在本人账号下生效。源偏好改变时会同步撤销关联。') }}</small>
        <template v-if="destinations.length">
          <select v-model="notesId" :aria-label="ui('选择源偏好')">
            <option :value="0">{{ ui('选择本人保存的偏好') }}</option>
            <option v-for="n in own.filter((n) => n.kind === 'preference')" :key="n.id" :value="n.id">
              {{ n.body }}
            </option>
          </select>
          <div class="row wrap">
            <select class="grow" v-model="target" :aria-label="ui('目标员工')">
              <option v-for="(d, i) in destinations" :key="i" :value="i">{{ d.name }}</option>
            </select>
            <button @click="share" :disabled="busy || !selected">{{ ui('关联偏好') }}</button>
          </div>
        </template>
        <small v-else>{{ ui('当前没有可关联的其他对话员工或技能。') }}</small>
        <div class="row wrap" v-for="v in data.links" :key="v.id">
          <span class="grow break">
            {{ own.find((n) => n.id === v.noteId)?.body }} → {{ label(v.agentId, v.skillId) }}
          </span>
          <button @click="revoke(v.id, v.revision)" :disabled="busy">{{ ui('撤回关联') }}</button>
        </div>
      </section>
      <div class="row wrap">
        <button :disabled="busy || !own.length" @click="backup">{{ ui('下载记忆快照') }}</button>
        <input hidden ref="selector" type="file" accept=".json" @change="restore" />
        <button :disabled="busy" @click="selector?.click()">{{ ui('导入记忆快照') }}</button>
      </div>
    </template>
  </div>
</template>
<style scoped>
select {
  min-width: 0;
  max-width: 100%;
}
.grow {
  min-width: 0;
  overflow-wrap: anywhere;
}
</style>
