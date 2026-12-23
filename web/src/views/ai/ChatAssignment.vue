<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, watch } from 'vue'
import { api, message } from '../../api'
import { type EmployeeView, type RunDetail, key } from '../../ai'
import { teams, type Team, type WorkOrder } from '../../boards'
import { activities, type Mode } from '../../cooperation'
import { plans } from '../../plans'
import { goals, defaultBudget, type Check } from '../../goals'
import { useWorkspace } from '../../stores/workspace'
import { toolArguments } from '../../toolFields'
import Modal from '../../components/Modal.vue'
import TeamStart from './TeamStart.vue'
import ToolFields from './ToolFields.vue'
import GoalCheck from './GoalCheck.vue'
const props = defineProps<{ turn: RunDetail; modes: Mode[]; teamStaff: EmployeeView[] }>()
const emit = defineEmits<{ close: []; started: [number] }>()
const ws = useWorkspace()
const mode = ref(props.modes[0])
const run = props.turn.run
const goal = ref(props.turn.question.replace(/\s+/g, ' ').slice(0, 600))
const title = ref((run.agentName + ' · ' + goal.value).slice(0, 40))
const staff = ref<EmployeeView[]>([]),
  choices = ref<Team[]>([]),
  teamId = ref(0)
const team = computed(() => choices.value.find((x) => x.id === teamId.value))
const issue = ref(''),
  busy = ref(false),
  loading = ref(false),
  serial = ref(false),
  review = ref(false),
  summary = ref(false)
const requestKey = key()
interface Assignment {
  task: WorkOrder
  check: Check
  values: Record<string, string>
}
const work = ref<Assignment[]>([])
const canSummarize = computed(
  () =>
    mode.value === 'plan' &&
    run.kind === 'chat' &&
    ws.can('ai:plan:discuss') &&
    staff.value.some((x) => x.id === run.agentId && x.skills.some((s) => s.skillId === run.skillId && s.run)),
)
function skills(w: Assignment) {
  return staff.value.find((x) => x.id === w.task.agentId)?.skills.filter((s) => s.run) ?? []
}
function current(w: Assignment) {
  return skills(w).find((s) => s.skillId === w.task.skillId)
}
function update(w: Assignment, reset = false) {
  if (reset) w.task.skillId = skills(w)[0]?.skillId ?? 0
  const skill = current(w)
  w.task.sourceId =
    skill?.kind === 'data'
      ? skill.sources.includes(run.sourceId || 0)
        ? run.sourceId
        : skill.sources[0]
      : undefined
  w.task.title = skill?.skill ?? ''
  w.values = {}
}
function add() {
  const e =
    staff.value.find((x) => !work.value.length && x.id === run.agentId) ??
    staff.value.find((x) => !work.value.some((w) => w.task.agentId === x.id)) ??
    staff.value[0]
  if (!e) return
  const w: Assignment = {
    task: {
      agentId: e.id,
      skillId:
        e.skills.find((s) => s.skillId === run.skillId && e.id === run.agentId && s.run)?.skillId ??
        e.skills.find((s) => s.run)?.skillId ??
        0,
      title: '',
      question: goal.value,
      needs: [],
    },
    check: { kind: 'manual' },
    values: {},
  }
  update(w)
  work.value.push(w)
}
let version = 0
watch(
  mode,
  async (m) => {
    const token = ++version
    loading.value = true
    work.value = []
    issue.value = ''
    summary.value = false
    try {
      if (m === 'team') {
        const list = await teams.list()
        if (token !== version) return
        choices.value = list.filter((t) => t.canRun)
        teamId.value = choices.value[0]?.id ?? 0
      } else {
        const v = await api<{ items: EmployeeView[] }>('/ai/' + m + 's/options')
        if (token !== version) return
        staff.value = v.items.filter((x) => x.skills.some((s) => s.run))
        add()
      }
    } catch (e) {
      if (token === version) issue.value = message(e)
    } finally {
      if (token === version) loading.value = false
    }
  },
  { immediate: true },
)
async function start() {
  if (busy.value || !work.value.length) return
  busy.value = true
  issue.value = ''
  try {
    const tasks = work.value.map((w) => ({
      ...w.task,
      arguments: toolArguments(current(w)?.params, w.values, current(w)?.extension),
    }))
    const base = {
      key: requestKey,
      parentRunId: run.id,
      goal: goal.value,
      title: title.value,
      criteria: '',
      limits: '',
    }
    const share = canSummarize.value && summary.value
    const b =
      mode.value === 'goal'
        ? await goals.create({
            ...base,
            tasks,
            days: 7,
            inspect: true,
            share: false,
            budget: defaultBudget(),
            checks: work.value.map((w) => w.check),
          })
        : await plans.start({
            ...base,
            options: tasks.map((task) => ({ task, required: true, keywords: [], fallback: false })),
            runtime: 'local',
            mode: serial.value ? 'react' : 'plan',
            maxActions: tasks.length,
            review: review.value,
            share,
            inspect: false,
            summarize: share,
            lead: share ? { agentId: run.agentId, skillId: run.skillId } : undefined,
          })
    emit('started', b.id)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('从会话发起协作')" wide @close="emit('close')">
    <div class="stack">
      <div class="tabs">
        <button
          v-for="m in modes"
          :key="m"
          :class="{ selected: mode === m }"
          :disabled="busy"
          @click="mode = m"
        >
          {{ activities[m] }}
        </button>
      </div>
      <small>
        {{
          ui(
            '来源 {0} #{1} · 只发送你在此确认的说明。会话回答、附件和历史消息不会自动转发。',
            run.agentName,
            run.id,
          )
        }}
      </small>
      <p class="alert bad" v-if="issue" role="alert">{{ issue }}</p>
      <p v-if="loading">{{ ui('正在读取可用员工…') }}</p>
      <template v-else-if="mode === 'team'">
        <label v-if="choices.length">
          {{ ui('授权团队') }}
          <select v-model="teamId">
            <option v-for="v in choices" :value="v.id" :key="v.id">{{ v.config.name }}</option>
          </select>
        </label>
        <p v-else>{{ ui('暂时没有可运行的协作团队。') }}</p>
        <TeamStart
          v-if="team"
          :key="team.id"
          :team="team"
          :staff="props.teamStaff"
          :initial-goal="goal"
          :parent-run-id="run.id"
          @opened="emit('started', $event)"
          @close="emit('close')"
        />
      </template>
      <form v-else-if="work.length" class="stack" @submit.prevent="start">
        <div class="grid">
          <label>
            {{ ui('任务名称') }}
            <input required maxlength="64" v-model.trim="title" />
          </label>
          <label>
            {{ ui('共同目标') }}
            <input required maxlength="600" v-model.trim="goal" />
          </label>
        </div>
        <div class="row wrap" v-if="mode === 'plan'">
          <label class="check">
            <input type="checkbox" v-model="serial" />
            {{ ui('按顺序派发') }}
          </label>
          <label class="check">
            <input type="checkbox" v-model="review" />
            {{ ui('每轮派发前确认') }}
          </label>
          <label class="check" v-if="canSummarize">
            <input type="checkbox" v-model="summary" />
            {{ ui('由当前员工读取核验后的结果摘要并汇总') }}
          </label>
          <small>{{ ui('默认并行，离开会话后继续执行') }}</small>
        </div>
        <small v-else>{{ ui('步骤依次执行，有效期 7 天，每步完成后由你验收。') }}</small>
        <section class="panel pad stack tight" v-for="(w, i) in work" :key="i">
          <div class="spread">
            <b>{{ ui('第 {0} 步', i + 1) }}</b>
            <button v-if="work.length > 1" type="button" @click="work.splice(i, 1)">{{ ui('移除') }}</button>
          </div>
          <div class="grid">
            <label>
              {{ ui('执行员工') }}
              <select v-model="w.task.agentId" @change="update(w, true)">
                <option v-for="e in staff" :key="e.id" :value="e.id">{{ e.name }}</option>
              </select>
            </label>
            <label>
              {{ ui('执行技能') }}
              <select v-model="w.task.skillId" @change="update(w)">
                <option v-for="s in skills(w)" :key="s.skillId" :value="s.skillId">{{ s.skill }}</option>
              </select>
            </label>
            <label v-if="current(w)?.kind === 'data'">
              {{ ui('数据源') }}
              <select required v-model="w.task.sourceId">
                <option
                  v-for="x in ws.live.filter((s) => current(w)?.sources.includes(s.id))"
                  :key="x.id"
                  :value="x.id"
                >
                  {{ x.name }}
                </option>
              </select>
            </label>
          </div>
          <label>
            {{ ui('任务说明') }}
            <input v-model.trim="w.task.question" required maxlength="1600" />
          </label>
          <ToolFields
            v-if="current(w)?.params"
            :params="current(w)!.params!"
            :extension="current(w)?.extension"
            v-model="w.values"
          />
          <GoalCheck v-if="mode === 'goal'" v-model="w.check" />
        </section>
        <div class="spread">
          <button type="button" :disabled="busy || work.length >= 8" @click="add">
            {{ ui('添加步骤') }}
          </button>
          <button class="primary" :disabled="busy">
            {{ mode === 'goal' ? ui('确认创建目标') : ui('确认委派') }}
          </button>
        </div>
      </form>
      <p v-else-if="!issue">{{ ui('没有同时具备员工和任务权限的执行人。') }}</p>
    </div>
  </Modal>
</template>
