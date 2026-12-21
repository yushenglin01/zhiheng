<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref } from 'vue'
import { Workflow, Repeat2 } from '@lucide/vue'
import { type Board, boards } from '../../boards'
import { modes, runtimeName, plansPath, type Runtime } from '../../plans'
import { confirmAction, message } from '../../api'
const props = defineProps<{ board: Board; runtimes: Runtime[]; reload: (force?: boolean) => Promise<void> }>()
const p = computed(() => props.board.planning!)
const choices = computed(() =>
  props.runtimes.filter((r) => r.name !== p.value.runtime && (!r.model || p.value.lead)),
)
const issued = computed(() => props.board.steps.filter((s) => s.option && s.jobId).length)
const safe = computed(
  () =>
    props.board.state === 'paused' &&
    p.value.phase !== 'summary' &&
    props.board.steps.every((s) => s.state === 'accepted' || (s.state === 'waiting' && !s.past?.length)),
)
const busy = ref(false),
  error = ref('')
async function change(name: string) {
  if (
    !(await confirmAction(
      ui('保留已执行任务，撤销尚未派发的候选。继续派工时会重新规划。'),
      ui('切换至') + runtimeName(name),
    ))
  )
    return
  busy.value = true
  try {
    await boards(plansPath).act(props.board, 'runtime', { runtime: name })
    error.value = ''
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
    await props.reload(true)
  }
}
</script>
<template>
  <div class="counter stack">
    <div class="spread wrap">
      <div class="row wrap">
        <Workflow />
        <b>{{ modes[p.mode] }} · {{ runtimeName(p.runtime) }}</b>
        <span>{{ ui('已规划 {0} 轮', p.round) }}</span>
        <span>{{ ui('已派工 {0} / {1}', issued, p.maxActions) }}</span>
        <span v-if="p.decisions">{{ ui('模型决策 {0} 次', p.decisions) }}</span>
      </div>
      <template v-if="safe">
        <button :disabled="busy" v-for="x in choices" :key="x.name" @click="change(x.name)">
          <Repeat2 />
          {{ ui('切换至{0}', runtimeName(x.name)) }}
        </button>
      </template>
    </div>
    <details>
      <summary>{{ ui('授权候选 · {0}', p.options.length) }}</summary>
      <div v-for="(x, i) in p.options" :key="i" class="row wrap">
        <b>{{ i + 1 }} · {{ x.task.title }}</b>
        <span class="tag">{{ x.agent }}</span>
        <span v-if="x.groups?.length">{{ ui('可继续细分 · {0}', x.groups.join('、')) }}</span>
        <small>
          {{ x.required ? ui('必选') : x.fallback ? ui('无结果时备用') : ui('按需') }} · {{ x.task.question }}
        </small>
      </div>
    </details>
    <p v-if="error" class="alert bad">{{ error }}</p>
  </div>
</template>
<style scoped>
.counter {
  background: var(--lavender, #f6f7ff);
  border-radius: 10px;
  padding: 15px;
  color: var(--body-ink, #414b78);
}
.counter svg {
  color: var(--brand);
}
details .row {
  margin-top: 12px;
  overflow-wrap: anywhere;
}
</style>
