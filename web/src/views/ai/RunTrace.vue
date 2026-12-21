<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { Play, Pause, Download, RefreshCw } from '@lucide/vue'
import { api, message, saveDownload } from '../../api'
import { states, type Run } from '../../ai'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
import Empty from '../../components/Empty.vue'
type Event = { id: number; state: Run['state']; at: string; event: string; phase: string; service: string }
type Attempt = {
  id: number
  at: string
  elapsedMs: number
  protocol: string
  service: string
  state: string
  model: string
  input?: number
  output?: number
  amount?: string
}
type Trace = {
  runId: number
  createdAt: string
  endedAt?: string
  agent: string
  skill: string
  events: Event[]
  attempts: Attempt[]
}
const props = defineProps<{ id: number; monitor?: boolean }>(),
  emit = defineEmits<{ close: [] }>()
const data = ref<Trace>(),
  step = ref(0),
  error = ref(''),
  busy = ref(false),
  timer = ref(0)
const current = computed(() => data.value?.events[step.value - 1])
const time = (a: string, b: string) => Math.max(0, Math.round(new Date(b).getTime() - new Date(a).getTime()))
function pause() {
  window.clearInterval(timer.value)
  timer.value = 0
}
function play() {
  if (timer.value) {
    pause()
    return
  }
  const n = data.value?.events.length || 0
  if (step.value >= n) step.value = 1
  timer.value = window.setInterval(() => {
    if (step.value < n) step.value++
    if (step.value >= n) pause()
  }, 700)
}
async function load() {
  pause()
  error.value = ''
  busy.value = true
  try {
    data.value = await api<Trace>('/ai/' + (props.monitor ? 'runtime' : 'runs') + '/' + props.id + '/events')
    step.value = data.value.events.length
  } catch (e) {
    error.value = message(e)
    data.value = undefined
  } finally {
    busy.value = false
  }
}
function download() {
  if (data.value)
    saveDownload(
      new Blob([JSON.stringify(data.value, null, 2)], { type: 'application/json' }),
      '运行轨迹-' + props.id + '.json',
    )
}
const statuses: Record<string, string> = uiLabels({
  ok: '完成',
  running: '调用中',
  error: '异常',
  cancelled: '已取消',
  interrupted: '中断',
})
onMounted(load)
onBeforeUnmount(pause)
</script>
<template>
  <Modal :title="ui('运行回放 #') + id" wide @close="emit('close')">
    <Empty v-if="!data" :busy="busy" :error="error" />
    <div v-else class="stack">
      <div class="row wrap">
        <b class="grow">{{ data.agent }} · {{ data.skill }}</b>
        <small>{{ dateTime(data.createdAt) }}</small>
        <span v-if="data.endedAt" class="tag">{{ time(data.createdAt, data.endedAt) }} ms</span>
      </div>
      <small v-if="current?.event === 'snapshot'">{{ ui('此运行早于事件记录功能，仅有状态快照。') }}</small>
      <div class="row wrap scrub" v-else-if="current">
        <button class="icon" :aria-label="timer ? ui('暂停回放') : ui('播放轨迹')" @click="play">
          <Pause v-if="timer" />
          <Play v-else />
        </button>
        <input
          :aria-label="ui('运行步骤')"
          type="range"
          min="1"
          :max="data.events.length"
          v-model.number="step"
          @input="pause"
          class="grow"
        />
        <small>{{ step }} / {{ data.events.length }}</small>
      </div>
      <ol class="steps">
        <li v-for="(v, i) in data.events" :key="v.id" :class="{ upcoming: i >= step, here: i === step - 1 }">
          <span class="time">+{{ time(data.createdAt, v.at) }} ms</span>
          <strong>{{ states[v.state] }}</strong>
          <span class="grow">
            {{
              v.event === 'created'
                ? ui('已接收请求')
                : v.event === 'service'
                  ? ui('使用服务 ') + v.service
                  : ['running', 'queued', 'pending'].includes(v.state)
                    ? v.phase || ui('等待调度')
                    : ui('执行结束')
            }}
          </span>
        </li>
      </ol>
      <template v-if="data.attempts.length">
        <b>{{ ui('模型调用 · {0} 次', data.attempts.length) }}</b>
        <div class="scroll">
          <table>
            <thead>
              <tr>
                <th>{{ ui('服务与模型') }}</th>
                <th>{{ ui('状态') }}</th>
                <th>{{ ui('输入 / 输出 Token') }}</th>
                <th>{{ ui('耗时') }}</th>
                <th v-if="data.attempts.some((v) => v.amount)">{{ ui('核算金额') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="a in data.attempts" :key="a.id">
                <td>
                  {{ a.service }} · {{ a.model }}
                  <small class="sys-code">{{ a.protocol }}</small>
                </td>
                <td>{{ statuses[a.state] || a.state }}</td>
                <td>{{ a.input ?? ui('未知') }} / {{ a.output ?? ui('未知') }}</td>
                <td>{{ a.elapsedMs }} ms</td>
                <td v-if="data.attempts.some((v) => v.amount)">{{ a.amount ? '¥' + a.amount : '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
      <small>{{ ui('回放仅展示已记录的阶段与调用状态。不会重发请求或执行工具。') }}</small>
    </div>
    <template #footer>
      <button @click="load" :disabled="busy">
        <RefreshCw />
        {{ ui('刷新') }}
      </button>
      <button :disabled="!data" @click="download">
        <Download />
        {{ ui('导出轨迹') }}
      </button>
      <button class="primary" @click="emit('close')">{{ ui('完成') }}</button>
    </template>
  </Modal>
</template>
<style scoped>
.scrub {
  background: var(--lavender, #f6f7ff);
  border-radius: 12px;
  padding: 12px;
}
.scrub input {
  width: 100px;
  accent-color: var(--brand);
  min-height: 0;
}
.steps {
  margin: 0;
  padding: 0;
  list-style: none;
}
.steps li {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 12px 10px;
  border-left: 2px solid var(--stroke, #dce1fb);
  font-size: 13px;
  flex-wrap: wrap;
}
.steps li.here {
  border-color: var(--brand);
  background: var(--lavender, #f5f6ff);
  color: var(--brand);
}
.steps li.upcoming {
  opacity: 0.4;
}
.steps .time {
  min-width: 88px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}
.steps strong {
  min-width: 64px;
}
</style>
