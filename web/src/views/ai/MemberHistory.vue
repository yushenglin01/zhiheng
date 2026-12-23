<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, watch } from 'vue'
import ToolResult from './ToolResult.vue'
import Modal from '../../components/Modal.vue'
import QueryResult from '../../components/QueryResult.vue'
import SearchResults from '../../components/SearchResults.vue'
import { api, message } from '../../api'
import { states, type Run, type Answer } from '../../ai'
import { dateTime } from '../../utils'
import { type Board } from '../../boards'
interface Replay {
  id: number
  agent: string
  question: string
  tool?: string
  state: Run['state']
  reviewedAt?: string
  reuseId?: number
  answer?: Answer
  createdAt: string
}
const props = defineProps<{ board: Board; step: number }>()
const control = computed(() =>
  ['staff', 'dispatch', 'review'].includes(props.board.steps[props.step - 1]?.planRole || ''),
)
defineEmits<{ close: []; respond: [string] }>()
const history = ref<Replay[]>([]),
  issue = ref('')
let version = 0
watch(
  () => [props.board.id, props.step, props.board.revision],
  async () => {
    const v = ++version
    try {
      const res = await api<{ attempts: Replay[] }>(
        '/ai/team-runs/' + props.board.id + '/member?step=' + props.step,
      )
      if (v !== version) return
      history.value = res.attempts
      issue.value = ''
    } catch (e) {
      if (v === version) {
        history.value = []
        issue.value = message(e)
      }
    }
  },
  { immediate: true },
)
</script>
<template>
  <Modal :title="ui('成员子会话')" wide @close="$emit('close')">
    <div class="stack">
      <b>{{ board.steps[step - 1].agent }} · {{ board.steps[step - 1].task.title }}</b>
      <small>{{ ui('按发起顺序回看审批和结果，查看记录不会再次调用工具。') }}</small>
      <p v-if="issue" role="alert" class="alert bad">{{ issue }}</p>
      <p v-else-if="!history.length">{{ ui('尚未派发') }}</p>
      <article v-for="x in history" :key="x.id" class="panel pad stack tight">
        <div class="spread">
          <b>{{ x.agent }} · #{{ x.id }}</b>
          <span class="tag">{{ states[x.state] }}</span>
        </div>
        <small>
          {{ dateTime(x.createdAt) }} {{ x.tool }}
          {{ x.reviewedAt ? ui(' · 审批于 ') + dateTime(x.reviewedAt) : '' }}
          {{ x.reuseId ? ui(' · 授权 #') + x.reuseId : '' }}
        </small>
        <p class="answer">{{ x.question }}</p>
        <template v-if="x.answer">
          <p class="answer">{{ x.answer.text }}</p>
          <ToolResult v-if="x.answer.structured != null" :data="x.answer.structured" />
          <QueryResult v-if="x.answer.result" :data="x.answer.result" report initial-chart />
          <SearchResults
            v-if="x.answer.evidence"
            :hits="x.answer.evidence.items"
            :warning="x.answer.evidence.warning"
          />
        </template>
      </article>
    </div>
    <template #footer>
      <button
        v-if="!control && board.steps[step - 1].state === 'waiting' && board.steps[step - 1].kind === 'chat'"
        @click="$emit('respond', 'feedback')"
      >
        {{ ui('补充派工意见') }}
      </button>
      <button
        v-if="['inspect', 'blocked'].includes(board.steps[step - 1].state)"
        @click="$emit('respond', 'retry')"
      >
        {{ ui('反馈并重试') }}
      </button>
      <button
        v-if="!control && board.state === 'completed' && board.share && board.steps[step - 1].kind === 'chat'"
        @click="$emit('respond', 'reply')"
      >
        {{ ui('追问并同步到团队') }}
      </button>
      <button @click="$emit('close')">{{ ui('返回任务') }}</button>
    </template>
  </Modal>
</template>
