<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted, computed } from 'vue'
import { Plus, BookmarkCheck, Trash2, PencilLine, Pin, ArrowUpRight, ShieldCheck } from '@lucide/vue'
import { ai, type EmployeeView, type Memory, type MemoryRef, type Selection } from '../../ai'
import { confirmAction, message } from '../../api'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
import { useWorkspace } from '../../stores/workspace'
import Journal from './Journal.vue'
import MemoryHub from './MemoryHub.vue'
import FactMemory from './FactMemory.vue'
const facts = ref(false)
import Empty from '../../components/Empty.vue'
const ws = useWorkspace()
const props = defineProps<{ employee: EmployeeView; prompt: string; selection: MemoryRef[] }>()
const emit = defineEmits<{ close: []; apply: [selection: Selection]; invalidate: [] }>()
const notes = ref<Memory[]>([]),
  selected = ref<number[]>(props.selection.map((v) => v.id))
const busy = ref(false),
  issue = ref(''),
  saving = ref(false),
  edit = ref<Memory>()
const form = ref({ body: '', kind: 'question' as Memory['kind'], days: 0, pinned: false })
const tab = ref<Memory['kind']>(props.employee.kind === 'chat' ? 'preference' : 'question')
const hub = ref(false),
  query = ref('')
const list = computed(() =>
  notes.value.filter(
    (n) => n.kind === tab.value && n.body.toLowerCase().includes(query.value.trim().toLowerCase()),
  ),
)
const composing = ref(false)
async function load() {
  busy.value = true
  try {
    notes.value = await ai.notes(props.employee)
    selected.value = selected.value.filter((id) =>
      notes.value.some(
        (x) =>
          x.id === id &&
          x.kind === 'preference' &&
          props.selection.every(
            (old) => old.id !== id || (old.revision === x.revision && old.linkId === x.linkId),
          ),
      ),
    )
    if (
      props.selection.some(
        (v) => !notes.value.some((x) => x.id === v.id && x.revision === v.revision && x.linkId === v.linkId),
      )
    )
      emit('invalidate')
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(load)
function start(v?: Memory) {
  edit.value = v
  form.value = {
    kind: tab.value,
    body:
      v?.body ??
      (tab.value === 'question' && props.prompt.trim().length <= 500 && !props.prompt.includes('\n')
        ? props.prompt.trim()
        : ''),
    days: v?.expiresAt ? -1 : 0,
    pinned: v?.pinned ?? false,
  }
  composing.value = true
  issue.value = ''
}
async function save() {
  if (!form.value.body || saving.value) return
  saving.value = true
  issue.value = ''
  try {
    await ai.saveNote(props.employee, { ...form.value, id: edit.value?.id, revision: edit.value?.revision })
    composing.value = false
    await load()
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
async function remove(v: Memory) {
  if (!(await confirmAction(ui('删除后不会在新对话中使用。关联该偏好的旧回答会失效。'), ui('删除记忆'))))
    return
  saving.value = true
  try {
    await ai.deleteNote(v)
    await load()
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
function apply(prompt?: string) {
  const memories = notes.value
    .filter((n) => n.kind === 'preference' && selected.value.includes(n.id))
    .map(({ id, revision, linkId }) => ({ id, revision, linkId }))
    .sort((a, b) => a.id - b.id)
  emit('apply', { memories, prompt })
}
</script>
<template>
  <Modal :wide="facts" :title="ui('个人记忆')" @close="!saving && emit('close')">
    <div class="stack">
      <div class="row wrap">
        <b>{{ employee.name }}</b>
        <span class="tag">{{ employee.skill }}</span>
        <small>{{ ui('只有本人可见') }}</small>
      </div>
      <div v-if="issue" class="alert bad" role="alert">{{ issue }}</div>
      <Journal v-if="!composing && !hub && !facts && ws.can('ai:flow:view')" :agent-id="employee.id" />
      <FactMemory v-if="facts" :employee="employee" @reload="load" />
      <MemoryHub v-else-if="hub" :employee="employee" :notes="notes" @reload="load" @close="hub = false" />
      <form class="stack" id="memory-form" v-else-if="composing" @submit.prevent="save">
        <label>
          {{ tab === 'question' ? ui('常用问题') : ui('偏好内容') }}
          <input
            v-model.trim="form.body"
            :maxlength="tab === 'question' ? 500 : 240"
            :placeholder="ui('请使用单行文本，不要填写敏感信息')"
            required
          />
        </label>
        <label>
          {{ ui('保留期限') }}
          <select v-model="form.days">
            <option v-if="edit?.expiresAt" :value="-1">
              {{ ui('保留到 {0}', dateTime(edit.expiresAt)) }}
            </option>
            <option :value="0">{{ ui('直到手动删除') }}</option>
            <option v-for="day in [7, 30, 90, 365]" :key="day" :value="day">
              {{ ui('从保存起 {0} 天', day) }}
            </option>
          </select>
        </label>
        <label class="check">
          <input type="checkbox" v-model="form.pinned" />
          {{ ui('置顶') }}
        </label>
        <small v-if="tab === 'preference'">
          {{
            ui(
              '仅在本人选择后随文本问题传给已批准的内网模型。修改、删除或到期后，使用旧偏好的运行结果会失效。',
            )
          }}
        </small>
      </form>
      <template v-else>
        <div class="tabs" v-if="employee.kind === 'chat'">
          <button :class="{ selected: tab === 'preference' }" @click="tab = 'preference'">
            {{ ui('对话偏好') }}
          </button>
          <button :class="{ selected: tab === 'question' }" @click="tab = 'question'">
            {{ ui('常用问题') }}
          </button>
          <button @click="hub = true">{{ ui('归纳与共享') }}</button>
          <button @click="facts = true">{{ ui('长期记忆') }}</button>
        </div>
        <div class="row help">
          <ShieldCheck />
          <small>
            {{
              tab === 'question'
                ? ui('选择问题后只会填入输入框，确认后再发送。')
                : ui('每次对话最多选 6 条。更换偏好会开启新对话。跨员工关联后仍需本人选择，不带入工作流。')
            }}
          </small>
        </div>
        <input
          v-if="notes.length"
          type="search"
          v-model="query"
          :placeholder="ui('搜索记忆')"
          :aria-label="ui('搜索记忆')"
        />
        <Empty
          v-if="busy || !list.length"
          :busy="busy"
          :text="tab === 'question' ? ui('还没有保存常用问题') : ui('还没有对话偏好')"
        />
        <div v-else class="stack tight">
          <div class="entry row" v-for="n in list" :key="n.id">
            <input
              v-if="tab === 'preference'"
              type="checkbox"
              v-model="selected"
              :value="n.id"
              :aria-label="ui('选择偏好 ') + n.body"
              :disabled="selected.length >= 6 && !selected.includes(n.id)"
            />
            <div class="grow">
              <p>
                <Pin v-if="n.pinned" />
                {{ n.body }}
              </p>
              <small>
                {{ n.expiresAt ? dateTime(n.expiresAt) + ui(' 到期') : ui('长期保留') }}
                {{ n.linkId ? ui(' · 来自员工 #') + n.agentId : '' }}
                {{ n.recalls ? ui(' · 已使用 ') + n.recalls + ui(' 次') : '' }}
              </small>
            </div>
            <button
              class="icon"
              :aria-label="ui('填入问题')"
              :title="ui('填入问题')"
              v-if="tab === 'question'"
              @click="apply(n.body)"
            >
              <ArrowUpRight />
            </button>
            <button
              v-if="!n.linkId"
              class="icon"
              :aria-label="ui('编辑记忆')"
              :title="ui('编辑')"
              @click="start(n)"
            >
              <PencilLine />
            </button>
            <button
              v-if="!n.linkId"
              class="icon"
              :aria-label="ui('删除记忆')"
              :title="ui('删除')"
              @click="remove(n)"
            >
              <Trash2 />
            </button>
          </div>
        </div>
      </template>
    </div>
    <template #footer>
      <button v-if="facts" @click="facts = false">{{ ui('返回记忆') }}</button>
      <button v-else-if="hub" @click="hub = false">{{ ui('返回记忆') }}</button>
      <template v-else-if="composing">
        <button :disabled="saving" @click="composing = false">{{ ui('取消') }}</button>
        <button class="primary" form="memory-form" :disabled="saving || !form.body">
          <BookmarkCheck />
          {{ ui('保存记忆') }}
        </button>
      </template>
      <template v-else>
        <button :disabled="busy || saving" @click="start()">
          <Plus />
          {{ tab === 'question' ? ui('新增常用问题') : ui('新增对话偏好') }}
        </button>
        <button v-if="employee.kind === 'chat'" class="primary" @click="apply()" :disabled="busy || saving">
          {{ ui('使用所选偏好 ({0})', selected.length) }}
        </button>
      </template>
    </template>
  </Modal>
</template>
<style scoped>
.help {
  background: var(--faint);
  padding: 12px;
  border-radius: 9px;
  color: var(--brand);
}
.help small {
  color: var(--body-ink, #4e5b77);
}
.entry {
  border: 1px solid var(--line);
  padding: 12px;
  border-radius: 10px;
  gap: 7px;
}
.entry p {
  overflow-wrap: anywhere;
}
.entry p svg {
  width: 14px;
  vertical-align: middle;
  margin-right: 5px;
  color: var(--brand);
}
.entry:has(input:checked) {
  border-color: var(--stroke, #abb5fc);
  background: var(--lavender, #f6f7ff);
}
.entry button {
  width: 28px;
  min-height: 32px;
  padding: 4px;
}
</style>
