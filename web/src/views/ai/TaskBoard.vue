<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
  ArrowLeft,
  CheckCheck,
  Check,
  MessageSquarePlus,
  Pause,
  Play,
  RefreshCw,
  X,
  UserRoundCog,
  ListChecks,
  MessagesSquare,
} from '@lucide/vue'
import { boards, labels, tone, type Board, type Team } from '../../boards'
import { type Answer, kinds } from '../../ai'
import { confirmAction, message } from '../../api'
import { dateTime } from '../../utils'
import { useWorkspace } from '../../stores/workspace'
import QueryResult from '../../components/QueryResult.vue'
import SearchResults from '../../components/SearchResults.vue'
import Modal from '../../components/Modal.vue'
import ToolResult from './ToolResult.vue'
import GoalArtifacts from './GoalArtifacts.vue'
import MemberHistory from './MemberHistory.vue'
import CrewProgress from './CrewProgress.vue'
import TeamDocument from './TeamDocument.vue'
const artifact = ref(0),
  historyStep = ref(0)
function respond(action: string) {
  intervene(action, historyStep.value)
  historyStep.value = 0
}
const props = defineProps<{ id: number; teams?: Team[]; path?: string }>()
const emit = defineEmits<{ close: [] }>()
const ws = useWorkspace()
const api = computed(() => boards(props.path))
const b = ref<Board>(),
  answers = ref<Record<string, Answer>>({}),
  busy = ref(false),
  err = ref(''),
  feedback = ref(''),
  source = ref(ws.source?.id),
  member = ref(0),
  tab = ref('tasks')
const selected = ref<{ action: string; step: number }>()
const crew = computed(() => {
  const board = b.value
  const current = props.teams?.find(
    (t) => t.id === board?.teamId && t.revision === board?.teamRevision && t.canRun,
  )
  if (current) return current.config
  if (board?.planning?.crew)
    return { members: board.planning.crew.staff, leadId: board.planning.lead?.agentId, coordinator: true }
  return undefined
})
const total = computed(() => b.value?.steps.filter((s) => s.state === 'accepted').length ?? 0)
const active = computed(
  () => !!b.value && !['completed', 'cancelled', 'denied', 'expired'].includes(b.value.state),
)
let timer = 0,
  generation = 0
function stop() {
  window.clearTimeout(timer)
  generation++
}
async function refresh(force = false) {
  stop()
  const nonce = generation
  try {
    const id = props.id
    const value = (await api.value.read(id, true)).board
    if (nonce !== generation) return
    const change = value.revision !== b.value?.revision
    if (change || force) {
      b.value = value
      answers.value = {}
      err.value = ''
      if (value.steps.some((s) => ['accepted', 'inspect'].includes(s.state))) {
        const v = await api.value.read(id)
        if (nonce !== generation) return
        b.value = v.board
        answers.value = v.answers ?? {}
      }
    }
    if (active.value)
      timer = window.setTimeout(() => refresh(), ['working', 'cooldown'].includes(value.state) ? 1800 : 6500)
  } catch (e) {
    if (nonce === generation) {
      answers.value = {}
      err.value = message(e)
    }
  }
}
watch(
  () => props.id,
  () => {
    b.value = undefined
    artifact.value = 0
    historyStep.value = 0
    selected.value = undefined
    answers.value = {}
    refresh(true)
  },
  { immediate: true },
)
onBeforeUnmount(stop)
async function act(action: string, step = 0, text = '') {
  if (!b.value || busy.value) return
  if (
    action === 'cancel' &&
    !(await confirmAction(ui('未完成的任务将被取消，已经发出的外部调用无法撤回。'), ui('取消任务')))
  )
    return
  busy.value = true
  stop()
  err.value = ''
  try {
    await api.value.act(b.value, action, {
      step,
      message: text.trim(),
      sourceId: source.value,
      agentId: member.value,
    })
    selected.value = undefined
    feedback.value = ''
    await refresh(true)
  } catch (e) {
    await refresh(true)
    err.value = message(e)
  } finally {
    busy.value = false
  }
}
function intervene(action: string, step: number) {
  feedback.value = ''
  member.value =
    crew.value?.members.find((m) => !crew.value?.coordinator || m.agentId !== crew.value.leadId)?.agentId || 0
  selected.value = { action, step }
}
</script>
<template>
  <div class="page">
    <div class="title-row">
      <div class="row">
        <button class="icon" :aria-label="ui('返回列表')" @click="emit('close')"><ArrowLeft /></button>
        <h1>{{ b?.title || ui('任务详情') }}</h1>
        <span v-if="b" class="tag" :class="tone(b.state)">{{ labels[b.state] }}</span>
      </div>
      <div class="actions">
        <button :aria-label="ui('刷新')" @click="refresh(true)"><RefreshCw /></button>
        <template v-if="b && active">
          <button v-if="b.state === 'paused'" :disabled="busy" @click="act('resume')">
            <Play />
            {{ ui('继续派工') }}
          </button>
          <button v-else :disabled="busy" @click="act('pause')">
            <Pause />
            {{ ui('暂停派工') }}
          </button>
          <button :disabled="busy" @click="act('cancel')">
            <X />
            {{ ui('取消任务') }}
          </button>
        </template>
      </div>
    </div>
    <p class="alert bad" role="alert" v-if="err">{{ err }}</p>
    <template v-if="b">
      <section class="panel pad stack tight">
        <div class="spread wrap">
          <small>
            {{
              ui(
                '任务 #{0} · {1} {2}',
                b.id,
                dateTime(b.createdAt),
                b.parentRunId ? ui(' · 会话 #') + b.parentRunId : '',
              )
            }}
          </small>
          <b>{{ ui('{0} / {1} 已完成', total, b.steps.length) }}</b>
        </div>
        <progress :max="Math.max(1, b.steps.length)" :value="total" />
        <h2>{{ b.goal }}</h2>
        <p v-if="b.criteria">{{ ui('验收标准 · {0}', b.criteria) }}</p>
        <p v-if="b.limits">{{ ui('执行限制 · {0}', b.limits) }}</p>
        <p v-if="b.issue" class="alert">{{ b.issue }}</p>
        <p v-if="b.state === 'paused' && !b.issue" class="alert">
          {{ ui('已暂停后续派工。已派发的员工任务仍会结束并保存进度。') }}
        </p>
        <small v-if="active">
          {{ ui('截止 {0} {1}', dateTime(b.expiresAt), b.share ? ui(' · 已允许讨论前置摘要') : '') }}
        </small>
        <slot :board="b" :reload="refresh" />
      </section>
      <CrewProgress v-if="b.planning?.crew" :board="b" :answers="answers" />
      <div class="tabs">
        <button :class="{ selected: tab === 'tasks' }" @click="tab = 'tasks'">
          <ListChecks />
          {{ ui('任务板') }}
        </button>
        <button :class="{ selected: tab === 'events' }" @click="tab = 'events'">
          <MessagesSquare />
          {{ ui('讨论与记录') }}
        </button>
      </div>
      <div v-if="tab === 'tasks'" class="stack">
        <section v-for="(s, i) in b.steps" :key="i" class="panel pad stack block">
          <div class="spread wrap">
            <div class="row wrap">
              <span class="num">{{ String(i + 1).padStart(2, '0') }}</span>
              <div>
                <h3>{{ s.task.title }}</h3>
                <small v-if="s.option">{{ ui('第 {0} 轮 · 候选 {1} ·', s.round, s.option) }}</small>
                <small>{{ s.agent }} · {{ kinds[s.kind] }} {{ s.jobId ? ' · #' + s.jobId : '' }}</small>
              </div>
            </div>
            <span class="tag" :class="tone(s.state)">{{ labels[s.state] }}</span>
          </div>
          <div>
            <small v-if="s.task.needs?.length">
              {{ ui('{0}任务 {1}', s.task.consult ? ui('讨论') : ui('等待'), s.task.needs.join('、')) }}
            </small>
            <div class="tag" v-if="s.drill">
              {{ ui('依据前序第 {0} 行，再按 {1} 分组', s.drill.row, s.drill.group) }}
            </div>
            <small v-if="s.planRole === 'decision'">{{ ui('按候选范围与执行预算校验本轮决策') }}</small>
            <small v-else-if="s.planRole === 'staff'">{{ ui('按目标设计新岗位，限已授权的技能范围') }}</small>
            <small v-else-if="s.planRole === 'dispatch'">
              {{ ui('根据已有结果选择执行成员和工具参数') }}
            </small>
            <small v-else-if="s.planRole === 'review'">{{ ui('核对目标、成稿及执行证据') }}</small>
            <p v-else-if="s.task.question !== s.task.title">{{ s.task.question }}</p>
          </div>
          <details v-if="s.planRole === 'action' && s.task.arguments && Object.keys(s.task.arguments).length">
            <summary>{{ b.planning?.crew ? ui('主管拟定的工具参数') : ui('固定工具参数') }}</summary>
            <pre class="answer">{{ JSON.stringify(s.task.arguments, null, 2) }}</pre>
          </details>
          <p v-if="s.feedback">{{ ui('修改意见 · {0}', s.feedback) }}</p>
          <p v-if="s.issue" class="alert bad">{{ s.issue }}</p>
          <template v-if="answers[i + 1]">
            <TeamDocument v-if="answers[i + 1].brief" :answer="answers[i + 1]" />
            <p class="answer" v-else>{{ answers[i + 1].text }}</p>
            <ToolResult v-if="answers[i + 1].structured != null" :data="answers[i + 1].structured" />
            <QueryResult v-if="answers[i + 1].result" :data="answers[i + 1].result!" report initial-chart />
            <SearchResults
              v-if="answers[i + 1].evidence"
              :hits="answers[i + 1].evidence!.items"
              :warning="answers[i + 1].evidence!.warning"
            />
          </template>
          <div
            class="actions"
            v-if="b.kind === 'team' || b.policy?.checks[i]?.slot || (active && b.kind === 'plan')"
          >
            <button v-if="b.kind === 'team'" @click="historyStep = i + 1">{{ ui('成员子会话') }}</button>
            <button v-if="b.policy?.checks[i]?.slot && s.jobId" @click="artifact = i + 1">
              {{ ui('产物版本与复验') }}
            </button>
            <button
              v-if="
                active &&
                b.kind !== 'goal' &&
                ws.can('ai:run:cancel') &&
                ['waiting', 'queued', 'running', 'pending'].includes(s.state)
              "
              @click="intervene('stop', i + 1)"
            >
              {{ ui('中断该步骤') }}
            </button>
          </div>
          <div v-if="active && ['inspect', 'blocked', 'waiting'].includes(s.state)" class="actions">
            <button v-if="crew && !(b.planning?.crew && s.planRole)" @click="intervene('reassign', i + 1)">
              <UserRoundCog />
              {{ ui('改派') }}
            </button>
            <button v-if="s.state !== 'waiting'" @click="intervene('retry', i + 1)">
              <RefreshCw />
              {{ ui('要求重试') }}
            </button>
            <button
              v-if="s.state === 'inspect' && !b.policy?.checks[i]?.slot"
              class="primary"
              :disabled="busy || !answers[i + 1]"
              @click="act('accept', i + 1)"
            >
              <Check />
              {{ ui('确认验收') }}
            </button>
          </div>
        </section>
      </div>
      <div v-else class="panel pad stack">
        <div class="event" v-for="(e, i) in b.journal" :key="i">
          <div class="row wrap">
            <b>{{ e.who }}</b>
            <span v-if="e.step" class="tag">{{ ui('任务 {0}', e.step) }}</span>
            <small>{{ dateTime(e.at) }}</small>
          </div>
          <p>{{ e.message || labels[e.kind] }}</p>
          <p class="answer" v-if="e.step && ['inspect', 'accepted'].includes(e.kind) && answers[e.step]">
            {{ answers[e.step].text }}
          </p>
        </div>
      </div>
      <section v-if="(crew && b.state === 'completed') || active" class="panel pad stack">
        <label>
          {{ active ? ui('添加工作备注') : ui('继续与团队对话') }}
          <input
            v-model="feedback"
            :placeholder="active ? ui('在讨论记录中补充背景') : ui('例如 @知识助理 投放口径')"
            maxlength="500"
          />
        </label>
        <div v-if="crew && !active" class="row wrap">
          <button
            v-for="m in crew.members"
            class="flat"
            :key="m.agentId"
            @click="feedback = '@' + m.name + ' '"
          >
            @{{ m.name }}
          </button>
        </div>
        <div class="spread wrap">
          <select
            v-if="crew && !active && crew.members.some((m) => m.kind === 'data')"
            v-model="source"
            :aria-label="ui('追问数据源')"
          >
            <option v-for="v in ws.live" :key="v.id" :value="v.id">{{ v.name }}</option>
          </select>
          <button
            class="primary"
            :disabled="busy || !feedback.trim()"
            @click="act(active ? 'note' : 'follow', 0, feedback)"
          >
            <MessageSquarePlus />
            {{ active ? ui('记录备注') : ui('交给负责人') }}
          </button>
        </div>
      </section>
      <p class="row muted" v-else-if="b.state === 'completed'">
        <CheckCheck />
        {{ ui('本轮任务已结束') }}
      </p>
      <GoalArtifacts
        v-if="artifact"
        :board="b"
        :step="artifact"
        @changed="refresh(true)"
        @close="artifact = 0"
      />
      <MemberHistory
        v-if="historyStep"
        :board="b"
        :step="historyStep"
        @close="historyStep = 0"
        @respond="respond"
      />
      <Modal v-if="selected" :title="labels[selected.action]" @close="selected = undefined">
        <div class="stack">
          <label v-if="selected.action === 'reassign'">
            {{ ui('新成员') }}
            <select v-model.number="member">
              <option v-for="m in crew?.members" :key="m.agentId" :value="m.agentId">{{ m.name }}</option>
            </select>
          </label>
          <label
            v-if="
              selected.action === 'reassign' &&
              crew?.members.find((x) => x.agentId === member)?.kind === 'data'
            "
          >
            {{ ui('数据源') }}
            <select v-model="source">
              <option v-for="v in ws.live" :key="v.id" :value="v.id">{{ v.name }}</option>
            </select>
          </label>
          <label>
            {{ ui('依据或修订意见') }}
            <input v-model.trim="feedback" maxlength="500" />
          </label>
          <small v-if="selected.action === 'stop'">
            {{ ui('该步骤会停止派发并等待重试。其他独立任务继续执行，已发出的调用无法撤回。') }}
          </small>
          <small v-else-if="selected.action === 'feedback'">
            {{ ui('更新该成员的待派发说明，已执行内容保留。') }}
          </small>
          <small v-else-if="selected.action === 'reply'">
            {{ ui('将此追问作为新步骤加入原团队，成员只会收到核验后的指定步骤摘要。') }}
          </small>
          <small v-else>{{ ui('将按最新配置重新提交。请核实此前外部调用状态，避免重复执行。') }}</small>
          <div v-if="err" class="alert bad">{{ err }}</div>
        </div>
        <template #footer>
          <button
            class="primary"
            :disabled="busy || !feedback"
            @click="act(selected.action, selected.step, feedback)"
          >
            {{ ui('确认提交') }}
          </button>
        </template>
      </Modal>
    </template>
  </div>
</template>
<style scoped>
progress {
  display: block;
  width: 100%;
  height: 7px;
  border: none;
  border-radius: 9px;
  overflow: hidden;
  accent-color: var(--brand);
}
progress::-webkit-progress-bar {
  background: var(--tint);
}
progress::-webkit-progress-value {
  background: var(--accent-solid, var(--brand));
  border-radius: 5px;
}
.answer {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  color: var(--ink);
  padding: 14px 16px;
  background: var(--faint);
  border-radius: 10px;
}
.block {
  overflow-wrap: anywhere;
}
.num {
  background: var(--tint);
  color: var(--brand);
  padding: 7px 10px;
  border-radius: 10px;
  font-weight: 700;
}
.event {
  border-left: 2px solid var(--tint);
  padding-left: 16px;
  overflow-wrap: anywhere;
}
.event p {
  margin-top: 6px;
}
.actions,
.tabs {
  flex-wrap: wrap;
}
select {
  width: auto;
  max-width: 100%;
}
h1,
h2,
h3,
p {
  overflow-wrap: anywhere;
}
</style>
