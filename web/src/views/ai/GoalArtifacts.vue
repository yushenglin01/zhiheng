<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, computed, watch } from 'vue'
import { api, message } from '../../api'
import { boards, type Board } from '../../boards'
import { goalsPath } from '../../goals'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
interface Artifact {
  id: number
  slot: string
  body: string
  version: number
  runId: number
  origin: 'owner' | 'employee'
  createdAt: string
}
const props = defineProps<{ board: Board; step: number }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const list = ref<Artifact[]>([]),
  selected = ref(0),
  view = ref(0),
  revision = ref(0),
  draft = ref(''),
  issue = ref(''),
  busy = ref(false)
const path = computed(() => goalsPath + '/' + props.board.id + '/artifacts')
const current = computed(() => list.value.find((x) => x.id === view.value))
const s = computed(() => props.board.steps[props.step - 1])
const editable = computed(
  () => ['inspect', 'blocked'].includes(s.value.state) && revision.value === props.board.revision,
)
let sequence = 0
async function load(preferNewest = false) {
  const ticket = ++sequence
  const r = await api<{ items: Artifact[]; selected?: number; revision: number }>(
    path.value + '?step=' + props.step,
  )
  if (ticket !== sequence) return
  list.value = r.items
  selected.value = r.selected || 0
  if (preferNewest) view.value = r.items[0]?.id ?? 0
  else if (!r.items.some((v) => v.id === view.value)) view.value = r.selected || r.items[0]?.id || 0
  revision.value = r.revision
}
watch(
  () => [props.board.id, props.step, props.board.revision],
  async () => {
    try {
      await load()
    } catch (e) {
      list.value = []
      selected.value = 0
      revision.value = 0
      issue.value = message(e)
    }
  },
  { immediate: true },
)
async function submit(action: 'publish' | 'bind' | 'accept') {
  if (busy.value || !editable.value) return
  busy.value = true
  issue.value = ''
  try {
    if (action === 'accept') {
      await boards(goalsPath).act(props.board, 'accept', { step: props.step })
      emit('changed')
      emit('close')
      return
    }
    await api(path.value, {
      step: props.step,
      action,
      revision: revision.value,
      body: action === 'publish' ? draft.value : undefined,
      version: action === 'bind' ? current.value?.version : undefined,
    })
    if (action === 'publish') draft.value = ''
    await load(action === 'publish')
    emit('changed')
  } catch (e) {
    issue.value = message(e)
    emit('changed')
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('产物版本与复验')" wide @close="emit('close')">
    <div class="stack">
      <b>{{ ui('第 {0} 项 · {1}', step, board.policy?.checks[step - 1].slot) }}</b>
      <small>
        {{ ui('首次生成和人工修订分开保留。发布后需选择版本绑定并复验，字段通过后还需核对业务含义。') }}
      </small>
      <p v-if="issue || s.issue" role="alert" class="alert bad">{{ issue || s.issue }}</p>
      <label v-if="list.length">
        {{ ui('历史版本') }}
        <select v-model="view">
          <option v-for="v in list" :key="v.id" :value="v.id">
            v{{ v.version }} · {{ v.origin === 'owner' ? ui('人工提交') : ui('员工结果') }} · #{{ v.runId }} ·
            {{ dateTime(v.createdAt) }} {{ selected === v.id ? ui('· 当前绑定') : '' }}
          </option>
        </select>
      </label>
      <p v-else>{{ ui('暂无可用的 JSON 对象。') }}</p>
      <template v-if="current">
        <pre class="answer">{{ current.body }}</pre>
        <div class="actions" v-if="editable">
          <button @click="draft = current.body">{{ ui('基于此版编辑') }}</button>
          <button :disabled="busy" @click="submit('bind')">
            {{ ui('绑定 v{0} 并复验', current.version) }}
          </button>
          <button
            v-if="selected === current.id && s.state === 'inspect'"
            class="primary"
            :disabled="busy"
            @click="submit('accept')"
          >
            {{ ui('确认验收 v{0}', current.version) }}
          </button>
        </div>
      </template>
      <template v-if="editable">
        <label>
          {{ ui('新版本正文') }}
          <textarea
            v-model="draft"
            rows="6"
            maxlength="32000"
            spellcheck="false"
            placeholder='{"spend":123.45}'
          />
        </label>
        <div class="actions">
          <button :disabled="busy || !draft.trim()" @click="submit('publish')">{{ ui('发布新版本') }}</button>
        </div>
      </template>
    </div>
  </Modal>
</template>
<style scoped>
pre {
  max-height: 32vh;
  overflow: auto;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
