<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, watch, nextTick } from 'vue'
import { api, message, confirmAction } from '../../api'
import Modal from '../../components/Modal.vue'
import { nodeTypes, type Definition } from '../../workflow'
type Issue = { path: string; message: string; line?: number }
type Inspection = { valid: boolean; nodes?: number; spec?: Definition; issues: Issue[] }
const props = defineProps<{ spec: Definition }>()
const emit = defineEmits<{ close: []; apply: [spec: Definition] }>()
const initial = JSON.stringify(props.spec, null, 2)
const code = ref(initial),
  area = ref<HTMLTextAreaElement>(),
  result = ref<Inspection>(),
  error = ref(''),
  busy = ref(false),
  items = ref<string[]>([]),
  index = ref(0)
const fields = [
  'key',
  'kind',
  'name',
  'needs',
  'agentId',
  'skillId',
  'sourceId',
  'question',
  'follow',
  'template',
  'json',
  'each',
  'serial',
  'expression',
  'strategy',
  'section',
  'delay',
  'metric',
  'operator',
  'value',
  'branch',
  'inputs',
  'nodes',
  'recipients',
  'schedule',
  'at',
  'weekday',
  'type',
  'default',
  'choices',
  'note',
]
const issue = (raw: string) => {
  error.value = raw
  items.value = []
}
watch(
  code,
  () => {
    result.value = undefined
    error.value = ''
  },
  { flush: 'sync' },
)
function suggest(force = false) {
  const el = area.value
  if (!el) return
  const start = el.value.slice(0, el.selectionStart)
  const token = start.match(/"([\w.]*)$/)
  const variable = start.match(/\{\{([\w.]*)$/)
  const fragment = variable?.[1] ?? token?.[1] ?? ''
  if (!force && !fragment.length && !variable) {
    items.value = []
    return
  }
  const all = variable
    ? [
        'now',
        'flow.id',
        ...(props.spec.inputs ?? []).map((x) => 'inputs.' + x.key),
        ...props.spec.nodes.map((x) => 'outputs.' + x.key + '.text'),
      ]
    : /"kind"\s*:\s*"[\w]*$/.test(start)
      ? [...Object.keys(nodeTypes), 'daily', 'weekly']
      : fields
  items.value = all.filter((x) => x.startsWith(fragment) && x !== fragment).slice(0, 9)
  index.value = 0
}
function select(value: string) {
  const el = area.value
  if (!el) return
  const text = el.value
  const n = el.selectionStart
  const fragment = text.slice(0, n).match(/[\w.]*$/)?.[0] ?? ''
  let end = el.selectionEnd
  while (end < text.length && /[\w.]/.test(text[end])) end++
  const start = n - fragment.length
  const before = text.slice(0, start)
  const literal = before.endsWith('"') || before.endsWith('{{')
  const insert = literal ? value : JSON.stringify(value)
  el.setRangeText(insert, start, end, 'end')
  code.value = el.value
  items.value = []
  el.focus()
}
function keys(e: KeyboardEvent) {
  if (e.isComposing) return
  if (e.key === ' ' && (e.ctrlKey || e.metaKey)) {
    e.preventDefault()
    suggest(true)
    return
  }
  if (!items.value.length) return
  if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
    e.preventDefault()
    index.value = (index.value + (e.key === 'ArrowUp' ? -1 : 1) + items.value.length) % items.value.length
  } else if (e.key === 'Tab' || e.key === 'Enter') {
    e.preventDefault()
    select(items.value[index.value])
  } else if (e.key === 'Escape') {
    e.preventDefault()
    items.value = []
  }
}
async function check() {
  const raw = code.value
  result.value = undefined
  issue('')
  busy.value = true
  try {
    if (new Blob([raw]).size > 160 * 1024) throw Error(ui('请将定义缩短至 160 KiB 以内'))
    const res = await api<Inspection>('/ai/flows/diagnose', { source: raw })
    if (raw === code.value) result.value = res
  } catch (e) {
    if (raw === code.value) issue(message(e))
  } finally {
    busy.value = false
  }
}
function format() {
  if (!result.value?.valid) return
  const inspected = result.value
  code.value = JSON.stringify(JSON.parse(code.value), null, 2)
  result.value = inspected
}
function go(v: Issue) {
  const el = area.value
  if (!el) return
  const lines = code.value.split('\n')
  let line = v.line
  if (!line) {
    const path = v.path.match(/\.nodes\[(\d+)\]/)
    if (path) line = lines.map((x, i) => (x.includes('"key":') ? i + 1 : 0)).filter(Boolean)[Number(path[1])]
  }
  const n = Math.max(0, (line || 1) - 1)
  const start = lines.slice(0, n).reduce((sum, x) => sum + x.length + 1, 0)
  el.focus()
  el.setSelectionRange(start, start + (lines[n]?.length || 0))
  el.scrollTop = Math.max(0, n * 21 - 45)
}
async function close() {
  if (initial === code.value || (await confirmAction(ui('未应用到编排的源码修改会丢失。'), ui('关闭源码'))))
    emit('close')
}
function changed() {
  nextTick(() => suggest())
}
</script>
<template>
  <Modal :title="ui('工作流源码')" wide @close="close">
    <div class="stack">
      <small>
        {{ ui('编辑 JSON，输入属性或按 Ctrl + 空格补全。检查通过后才能带回编排，仍需单独保存和发布。') }}
      </small>
      <div class="code">
        <textarea
          ref="area"
          :aria-label="ui('工作流 JSON 定义')"
          rows="16"
          v-model="code"
          spellcheck="false"
          autocomplete="off"
          @input="changed"
          @keydown="keys"
          @click="items = []"
        />
        <div class="complete" v-if="items.length" role="listbox" :aria-label="ui('补全选项')">
          <button
            v-for="(x, i) in items"
            :key="x"
            role="option"
            :aria-selected="i === index"
            @click="select(x)"
          >
            {{ x }}
          </button>
        </div>
      </div>
      <div class="row wrap">
        <button @click="suggest(true)">{{ ui('显示补全') }}</button>
        <button :disabled="!result?.valid" @click="format">{{ ui('格式化') }}</button>
        <button @click="check" :disabled="busy">{{ ui('独立预检查') }}</button>
        <small>{{ ui('{0} 行', code.split('\n').length) }}</small>
      </div>
      <p v-if="error" class="alert bad" role="alert">{{ error }}</p>
      <p v-else-if="result?.valid" class="alert" role="status">
        {{ ui('检查通过 · 展开为 {0} 个节点，未执行', result.nodes) }}
      </p>
      <div v-else-if="result" class="issues stack tight">
        <b>{{ ui('发现 {0} 项问题', result.issues.length) }}</b>
        <button v-for="(v, i) in result.issues" :key="i" class="flat" @click="go(v)">
          <code>{{ v.path }}</code>
          <span>{{ v.line ? ui('第 ') + v.line + ui(' 行 · ') : '' }}{{ v.message }}</span>
        </button>
      </div>
    </div>
    <template #footer>
      <button @click="close">{{ ui('取消') }}</button>
      <button
        class="primary"
        :disabled="busy || !result?.valid || !result.spec"
        @click="result?.spec && emit('apply', result.spec)"
      >
        {{ ui('应用到编排') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.code {
  display: grid;
  min-width: 0;
  gap: 6px;
}
textarea {
  width: 100%;
  max-width: 100%;
  background: #141e38;
  color: #e3ebff;
  caret-color: white;
  font:
    13px/21px ui-monospace,
    monospace;
  white-space: pre;
  min-height: 240px;
  max-height: 55vh;
  tab-size: 2;
  padding: 14px;
}
.complete {
  display: flex;
  gap: 6px;
  overflow-x: auto;
}
.complete button[aria-selected='true'] {
  background: var(--accent-solid, var(--brand));
  color: white;
}
.issues {
  max-height: 215px;
  overflow: auto;
}
.issues button {
  height: auto;
  text-align: left;
  justify-content: flex-start;
  flex-wrap: wrap;
  overflow-wrap: anywhere;
  white-space: normal;
}
.issues code {
  color: var(--red-ink, #b64530);
}
</style>
