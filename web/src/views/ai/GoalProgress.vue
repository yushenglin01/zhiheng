<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref } from 'vue'
import { ListChecks, SlidersHorizontal } from '@lucide/vue'
import { type Board, boards, labels } from '../../boards'
import { checks, goals, goalsPath, defaultBudget, type Attempt, type Check } from '../../goals'
import { key } from '../../ai'
import { message } from '../../api'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
import GoalBudget from './GoalBudget.vue'
import GoalCheck from './GoalCheck.vue'
const props = defineProps<{ board: Board; reload: (force?: boolean) => Promise<void> }>()
const g = computed(() => props.board.policy!)
const active = computed(() => !['completed', 'expired', 'cancelled', 'denied'].includes(props.board.state))
const mode = ref(''),
  step = ref(0),
  text = ref(''),
  busy = ref(false),
  error = ref(''),
  budget = ref(defaultBudget())
const acceptance = ref<Check>({ kind: 'answer' }),
  attempts = ref<Attempt[]>([])
const extend = ref(0),
  slot = ref(''),
  batchKey = ref('')
const slots = computed(() =>
  g.value.checks.filter((c, i) => c.slot && props.board.steps[i]?.state === 'accepted'),
)
const writers = computed(() =>
  props.board.steps
    .map((s, i) => ({ n: i + 1, agent: s.agent, kind: s.kind }))
    .filter((s) => props.board.share && s.kind === 'chat'),
)
const pending = computed(
  () =>
    props.board.steps.filter(
      (s, i) =>
        s.state === 'waiting' &&
        s.kind !== 'tool' &&
        s.task.question.includes('{{input}}') &&
        !g.value.inputs?.some((x) => x.step === i + 1),
    ).length,
)
const items = computed(() =>
  text.value
    .split(/\r?\n/)
    .map((x) => x.trim())
    .filter(Boolean),
)
function open(name: string, i = 0) {
  mode.value = name
  step.value = i
  error.value = ''
  text.value = ''
  if (name === 'queue') {
    extend.value = pending.value ? 0 : writers.value[0]?.n || 0
    slot.value = ''
    batchKey.value = key()
  }
  if (name === 'budget') budget.value = { ...g.value.budget }
  if (name === 'amend') acceptance.value = { ...g.value.checks[i - 1] }
}
async function show() {
  open('history')
  attempts.value = []
  try {
    attempts.value = await goals.attempts(props.board.id)
  } catch (e) {
    error.value = message(e)
  }
}
async function submit() {
  busy.value = true
  try {
    const params =
      mode.value === 'budget'
        ? { budget: budget.value }
        : mode.value === 'amend'
          ? { check: acceptance.value }
          : { message: text.value }
    if (mode.value === 'queue')
      await goals.queue(props.board.id, {
        key: batchKey.value,
        items: items.value,
        workerStep: extend.value,
        slot: extend.value ? slot.value : '',
      })
    else await boards(goalsPath).act(props.board, mode.value, { step: step.value, ...params })
    mode.value = ''
    await props.reload(true)
  } catch (e) {
    error.value = message(e)
    await props.reload(true)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="stack tight goal-counter">
    <div class="spread wrap">
      <div class="row wrap">
        <b>{{ ui('任务轮次 {0} / {1}', g.used, g.budget.turns || ui('不限')) }}</b>
        <b>{{ ui('模型调用 {0} / {1}', g.modelCalls, g.budget.calls || ui('不限')) }}</b>
        <span v-if="board.state === 'cooldown' && g.after">{{ ui('下次 {0}', dateTime(g.after)) }}</span>
      </div>
      <div class="row wrap">
        <button v-if="active && (pending || writers.length)" @click="open('queue')">
          {{ ui('追加要求') }}
        </button>
        <button v-if="active" @click="open('budget')">
          <SlidersHorizontal />
          {{ ui('调整预算') }}
        </button>
        <button @click="show">
          <ListChecks />
          {{ ui('执行证据') }}
        </button>
      </div>
    </div>
    <details v-if="g.inputs?.length">
      <summary>{{ ui('补充要求 · {0} 条未消费', g.inputs.filter((x) => !x.consumedBy).length) }}</summary>
      <p v-for="v in g.inputs" :key="v.step">
        {{ ui('第 {0} 项 · {1}', v.step, v.text) }}
        <small>
          {{ v.slot ? ui('产物 ') + v.slot : '' }}
          {{ v.consumedBy ? ui('已交给 #') + v.consumedBy : active ? ui('排队中') : ui('未消费') }}
        </small>
      </p>
    </details>
    <div v-for="(v, i) in g.checks" :key="i" class="spread wrap">
      <div>
        {{ ui('第 {0} 项 · {1}', i + 1, checks[v.kind]) }}
        <small>{{ ui('{0} {1} · 要求 v{2}', v.slot, v.fields?.join('、') || v.contains, v.revision) }}</small>
      </div>
      <div class="row wrap" v-if="active && ['waiting', 'blocked'].includes(board.steps[i].state)">
        <button class="flat" @click="open('amend', i + 1)">{{ ui('修改验收条件') }}</button>
        <button
          v-if="
            board.steps[i].state === 'waiting' &&
            board.steps[i].task.question.includes('{{input}}') &&
            !g.inputs?.some((x) => x.step === i + 1)
          "
          class="primary"
          @click="open('input', i + 1)"
        >
          {{ ui('补充输入') }}
        </button>
      </div>
    </div>
    <Modal
      v-if="mode"
      :title="
        mode === 'queue'
          ? ui('追加要求')
          : mode === 'input'
            ? ui('补充第 ') + step + ui(' 项输入')
            : mode === 'budget'
              ? ui('调整预算')
              : mode === 'history'
                ? ui('执行证据')
                : ui('修改验收条件')
      "
      @close="mode = ''"
    >
      <div class="stack">
        <template v-if="mode === 'history'">
          <div v-for="a in attempts" :key="a.id" class="stack tight">
            <div class="spread wrap">
              <b>{{ ui('第 {0} 项 · 第 {1} 次', a.step, a.generation) }}</b>
              <span class="tag">{{ labels[a.state] || a.state }}</span>
            </div>
            <small>
              {{
                ui(
                  '员工运行 #{0} · 要求 v{1} {2} · {3}',
                  a.runId,
                  a.checkRevision,
                  a.slot,
                  dateTime(a.createdAt),
                )
              }}
            </small>
            <p v-if="a.detail">{{ a.detail }}</p>
          </div>
          <p v-if="!attempts.length">{{ ui('尚未派发') }}</p>
        </template>
        <template v-else-if="mode === 'queue'">
          <label>
            {{ ui('派工方式') }}
            <select v-model="extend">
              <option v-if="pending" :value="0">{{ ui('依次填入待输入步骤 · 剩余 {0} 项', pending) }}</option>
              <option v-for="w in writers" :key="w.n" :value="w.n">
                {{ ui('新增串行步骤 · 沿用第 {0} 项的 {1}', w.n, w.agent) }}
              </option>
            </select>
          </label>
          <label v-if="extend && slots.length">
            {{ ui('参考已验收的产物') }}
            <select v-model="slot">
              <option value="">{{ ui('只使用前一步结果') }}</option>
              <option v-for="s in slots" :key="s.slot" :value="s.slot">{{ s.slot }}</option>
            </select>
          </label>
          <label>
            {{ ui('每行一条补充要求') }}
            <textarea
              v-model="text"
              rows="6"
              maxlength="4008"
              :placeholder="ui('核对本月口径\n再补充异常项说明')"
            ></textarea>
          </label>
          <small>
            {{
              ui(
                '{0} / 8 条，每条最多 500 字。{1}',
                items.length,
                extend ? ui('新增步骤读取前一步已验收结果，计入原预算。') : ui('提交后不可替换。'),
              )
            }}
          </small>
        </template>
        <GoalBudget v-else-if="mode === 'budget'" v-model="budget" />
        <GoalCheck v-else-if="mode === 'amend'" v-model="acceptance" />
        <template v-else>
          <p>{{ board.steps[step - 1].task.question }}</p>
          <label>
            {{ ui('补充内容') }}
            <input v-model.trim="text" maxlength="500" />
          </label>
          <small>{{ ui('输入会随待派任务保存，提交后不再替换。') }}</small>
        </template>
        <p v-if="error" class="alert bad">{{ error }}</p>
      </div>
      <template #footer>
        <button
          v-if="mode !== 'history'"
          :disabled="
            busy ||
            (mode === 'queue' &&
              (!items.length || items.length > 8 || (!extend && items.length > pending))) ||
            (mode === 'input' && !text)
          "
          class="primary"
          @click="submit"
        >
          {{ ui('提交变更') }}
        </button>
      </template>
    </Modal>
  </div>
</template>
<style scoped>
.goal-counter {
  border-top: 1px solid var(--line);
  padding-top: 14px;
  margin-top: 8px;
  font-size: 13px;
}
.goal-counter b {
  color: var(--active);
  font-variant-numeric: tabular-nums;
}
.goal-counter .spread {
  gap: 10px;
  overflow-wrap: anywhere;
}
</style>
