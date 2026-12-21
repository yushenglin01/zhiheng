<script setup lang="ts">
import { ui } from '../../i18n'

import { onMounted, ref } from 'vue'
import { api, message } from '../../api'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
const emit = defineEmits<{ close: []; changed: [] }>()
interface Run {
  id: number
  agentName: string
  phase: string
  startedAt?: string
  stopRequestedAt?: string
}
interface Event {
  runId: number
  actorId: number
  reason: string
  createdAt: string
}
const rows = ref<Run[]>([]),
  history = ref<Event[]>([]),
  selected = ref<number[]>([]),
  reason = ref(''),
  issue = ref(''),
  result = ref(''),
  busy = ref(false)
const path = '/ai/runtime/recovery'
async function load(recover = false) {
  if (busy.value) return
  busy.value = true
  issue.value = ''
  result.value = ''
  try {
    if (recover) {
      const d = await api<{ skipped: number; recovered: number[] }>(path, {
        ids: selected.value,
        reason: reason.value,
      })
      result.value = '已回收 ' + d.recovered.length + ' 项，跳过 ' + d.skipped + ' 项'
      emit('changed')
      reason.value = ''
    }
    const d = await api<{ candidates: Run[] | null; events: Event[] }>(path)
    rows.value = d.candidates || []
    history.value = d.events
    selected.value = []
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => load())
</script>
<template>
  <Modal :title="ui('异常运行回收')" wide @close="emit('close')">
    <div class="stack">
      <p>
        {{
          ui(
            '只处理已运行超过 90 秒或请求停止超过 15 秒仍未响应的任务。回收后任务会标为失败，已发出的请求无法撤回，也不会重新执行。',
          )
        }}
      </p>
      <div class="spread">
        <b>{{ ui('可回收 {0} 项', rows.length) }}</b>
        <button :disabled="busy" @click="load()">{{ ui('重新筛查') }}</button>
      </div>
      <p class="alert bad" role="alert" v-if="issue">{{ issue }}</p>
      <p role="status" v-if="result">{{ result }}</p>
      <label class="check" v-for="r in rows" :key="r.id">
        <input
          type="checkbox"
          :value="r.id"
          v-model="selected"
          :disabled="selected.length >= 50 && !selected.includes(r.id)"
        />
        #{{ r.id }} · {{ r.agentName }} · {{ r.phase }} · {{ r.startedAt ? dateTime(r.startedAt) : '—' }}
        {{ r.stopRequestedAt ? ui(' · 已请求停止') : '' }}
      </label>
      <template v-if="selected.length">
        <label>
          {{ ui('回收原因') }}
          <input maxlength="160" v-model.trim="reason" />
        </label>
        <button class="danger" :disabled="busy || !reason" @click="load(true)">
          {{ ui('确认回收 {0} 项', selected.length) }}
        </button>
      </template>
      <details>
        <summary>{{ ui('最近回收记录 · {0}', history.length) }}</summary>
        <p v-for="h in history" :key="h.runId">
          {{ ui('#{0} · {1} · 操作者 #{2} · {3}', h.runId, dateTime(h.createdAt), h.actorId, h.reason) }}
        </p>
      </details>
    </div>
  </Modal>
</template>
