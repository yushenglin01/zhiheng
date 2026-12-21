<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref } from 'vue'
import { api, message } from '../../api'
import { type Answer, type Run } from '../../ai'
import { type Activity, boardClient } from '../../cooperation'
import { goalsPath } from '../../goals'
import type { Board, Detail } from '../../boards'
import Modal from '../../components/Modal.vue'
const props = defineProps<{ run: Run; tool: NonNullable<Answer['goalTool']>; activities: Activity[] }>()
const emit = defineEmits<{ changed: [number] }>()
const target = ref(0),
  review = ref<Detail>(),
  open = ref(false),
  busy = ref(false),
  issue = ref(''),
  applied = ref(0)
const create = computed(() => props.tool.tool === 'setGoal')
const complete = computed(() => props.tool.tool === 'requestCompletion')
const valid = computed(() =>
  props.activities.filter(
    (x) =>
      x.kind === 'goal' &&
      x.parentRunId &&
      x.parentRunId < props.run.id &&
      !['completed', 'denied', 'expired', 'cancelled'].includes(x.state),
  ),
)
const action = computed(() =>
  create.value ? '创建目标' : complete.value ? '验收最后一步并完成' : '追加验收条件',
)
const last = computed(() => review.value?.board.steps.at(-1))
async function preview() {
  busy.value = true
  issue.value = ''
  review.value = undefined
  try {
    if (!create.value) {
      const d = await boardClient('goal').read(target.value)
      const b = d.board
      if (
        complete.value &&
        (b.state !== 'inspect' ||
          b.steps.at(-1)?.state !== 'inspect' ||
          b.policy?.checks.at(-1)?.slot ||
          !d.answers?.[b.steps.length])
      )
        throw Error(ui('请进入目标详情完成前序检查或托管产物验收。'))
      review.value = d
    }
    open.value = true
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function apply() {
  if (busy.value) return
  busy.value = true
  issue.value = ''
  try {
    const b = review.value?.board
    if (!b && !create.value) return
    const data = b
      ? await boardClient('goal').act(b, complete.value ? 'finish' : 'appendCheck', {
          proposalId: props.run.id,
          step: b.steps.length,
        })
      : await api<Board>(goalsPath + '/from-chat', { runId: props.run.id })
    open.value = false
    applied.value = data.id
    emit('changed', data.id)
  } catch (e) {
    issue.value = message(e)
    open.value = false
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="stack tight">
    <div class="row wrap" v-if="!applied">
      <select v-if="!create" v-model="target" :aria-label="ui('本次协作目标')">
        <option :value="0">{{ ui('选择本会话中的目标') }}</option>
        <option v-for="v in valid" :value="v.id" :key="v.id">#{{ v.id }} · {{ v.title }}</option>
      </select>
      <button :disabled="busy || (!target && !create)" @click="preview">{{ ui('核对{0}', action) }}</button>
    </div>
    <RouterLink v-else :to="'/goals?id=' + applied">{{ ui('查看目标 #{0}', applied) }}</RouterLink>
    <p v-if="issue" class="alert bad">{{ issue }}</p>
    <Modal v-if="open" :title="action" @close="open = false">
      <div class="stack">
        <b>{{ tool.title || review?.board.title }}</b>
        <p>{{ tool.task || review?.board.goal }}</p>
        <p v-if="tool.criterion">{{ ui('验收条件 · {0}', tool.criterion) }}</p>
        <small v-if="!complete">
          {{
            ui('由 {0} 用默认已授权文本模型执行，必须人工验收。追加条件会生成独立核对步骤。', run.agentName)
          }}
        </small>
        <template v-if="complete && review">
          <b>{{ last?.task.title }}</b>
          <p class="answer">{{ review.answers?.[review.board.steps.length]?.text }}</p>
          <small>{{ ui('核对最后一步产物后再确认。员工无法自行宣布完成。') }}</small>
        </template>
      </div>
      <template #footer>
        <button @click="open = false">{{ ui('返回') }}</button>
        <button class="primary" :disabled="busy" @click="apply">{{ ui('确认{0}', action) }}</button>
      </template>
    </Modal>
  </div>
</template>
