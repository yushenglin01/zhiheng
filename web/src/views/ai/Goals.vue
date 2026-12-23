<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowUpRight, Plus, Target, Trash2, Play, RefreshCw } from '@lucide/vue'
import { key, type EmployeeView } from '../../ai'
import { useWorkspace } from '../../stores/workspace'
import { goals, goalsPath, defaultBudget, type GoalRequest } from '../../goals'
import { boards, labels, tone, type Summary, type WorkOrder } from '../../boards'
import { api, message } from '../../api'
import { dateTime } from '../../utils'
import { toolArguments } from '../../toolFields'
import GoalBudget from './GoalBudget.vue'
import GoalCheck from './GoalCheck.vue'
import GoalProgress from './GoalProgress.vue'
import TaskBoard from './TaskBoard.vue'
import ToolFields from './ToolFields.vue'
const ws = useWorkspace(),
  router = useRouter(),
  route = useRoute()
const id = computed(() => Number(route.query.id) || 0)
const items = ref<Summary[]>([]),
  staff = ref<EmployeeView[]>([]),
  busy = ref(false),
  issue = ref(''),
  draft = ref<GoalRequest>()
const args = ref<Record<number, Record<string, string>>>({})
function skills(t: WorkOrder) {
  return staff.value.find((e) => e.id === t.agentId)?.skills.filter((x) => x.run) ?? []
}
function skill(t: WorkOrder) {
  return skills(t).find((x) => x.skillId === t.skillId)
}
function pick(t: WorkOrder, i: number, reset = false) {
  if (reset) t.skillId = skills(t)[0]?.skillId || 0
  const s = skill(t)
  t.sourceId = s?.kind === 'data' ? s.sources[0] : undefined
  t.consult = false
  args.value[i] = {}
}
function add() {
  const p = draft.value,
    emp = staff.value[0]
  if (!p || !emp) return
  const t: WorkOrder = { agentId: emp.id, skillId: 0, title: '', question: '', needs: [] }
  pick(t, p.tasks.length, true)
  p.tasks.push(t)
  p.checks.push({ kind: 'answer' })
}
function init() {
  draft.value = {
    title: '',
    goal: '',
    criteria: '',
    limits: '',
    days: 7,
    share: false,
    inspect: false,
    budget: defaultBudget(),
    key: key(),
    tasks: [],
    checks: [],
  }
  issue.value = ''
  args.value = {}
  add()
}
function pop() {
  draft.value?.tasks.pop()
  draft.value?.checks.pop()
}
async function load() {
  draft.value = undefined
  issue.value = ''
  if (id.value) return
  busy.value = true
  try {
    items.value = await boards(goalsPath).list()
    if (ws.can('ai:goal:run'))
      staff.value = (await api<{ items: EmployeeView[] }>('/ai/goals/options')).items.filter((x) =>
        x.skills.some((s) => s.run),
      )
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
watch(id, load, { immediate: true })
function go(id?: number) {
  router.push({ path: '/goals', query: id ? { id } : {} })
}
async function submit() {
  const p = draft.value
  if (busy.value || !p) return
  busy.value = true
  issue.value = ''
  try {
    const b = await goals.create({
      ...p,
      tasks: p.tasks.map((t, i) => ({
        ...t,
        consult: p.share && !!t.consult,
        arguments: skill(t)?.params
          ? toolArguments(skill(t)?.params, args.value[i], skill(t)?.extension)
          : undefined,
      })),
    })
    go(b.id)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <TaskBoard v-if="id" :id="id" :path="goalsPath" @close="go()">
    <template #default="{ board, reload }">
      <GoalProgress v-if="board.policy" :board="board" :reload="reload" />
    </template>
  </TaskBoard>
  <div v-else-if="draft" class="page">
    <div class="title-row">
      <div>
        <h1>{{ ui('新建持续目标') }}</h1>
        <p>{{ ui('按清单逐项执行，离开页面后仍会保存进度。') }}</p>
      </div>
      <button @click="load">{{ ui('返回列表') }}</button>
    </div>
    <section class="panel pad stack">
      <div class="grid">
        <label>
          {{ ui('目标名称') }}
          <input v-model.trim="draft.title" maxlength="64" :placeholder="ui('例如 核实本周投放数据')" />
        </label>
        <label>
          {{ ui('有效天数') }}
          <input v-model.number="draft.days" type="number" min="1" max="90" />
        </label>
      </div>
      <label>
        {{ ui('目标说明') }}
        <input v-model.trim="draft.goal" maxlength="1000" :placeholder="ui('交付目标及适用范围')" />
      </label>
      <div class="grid">
        <label>
          {{ ui('验收说明') }}
          <input v-model.trim="draft.criteria" maxlength="500" />
        </label>
        <label>
          {{ ui('执行限制') }}
          <input v-model.trim="draft.limits" maxlength="500" />
        </label>
      </div>
      <GoalBudget v-model="draft.budget" />
      <div class="row wrap">
        <label class="check">
          <input type="checkbox" v-model="draft.inspect" />
          {{ ui('每项都需人工验收') }}
        </label>
        <label v-if="ws.can('ai:goal:discuss')" class="check">
          <input type="checkbox" v-model="draft.share" />
          {{ ui('允许内网文本模型使用前一步摘要') }}
        </label>
      </div>
    </section>
    <div class="spread wrap">
      <h2>{{ ui('验收清单 · {0} / 48', draft.tasks.length) }}</h2>
      <small v-pre>任务问题中填 {{ input }}，执行时会等待你补充内容。</small>
    </div>
    <section class="panel pad stack" v-for="(t, i) in draft.tasks" :key="i">
      <div class="spread wrap">
        <h3>{{ ui('步骤 {0}', i + 1) }}</h3>
        <button v-if="i === draft.tasks.length - 1 && i > 0" @click="pop">
          <Trash2 />
          {{ ui('移除步骤') }}
        </button>
      </div>
      <div class="grid">
        <label>
          {{ ui('任务名称') }}
          <input v-model.trim="t.title" maxlength="64" />
        </label>
        <label>
          {{ ui('执行员工') }}
          <select v-model="t.agentId" @change="pick(t, i, true)">
            <option v-for="e in staff" :key="e.id" :value="e.id">{{ e.name }}</option>
          </select>
        </label>
        <label>
          {{ ui('所用技能') }}
          <select v-model="t.skillId" @change="pick(t, i)">
            <option v-for="s in skills(t)" :key="s.skillId" :value="s.skillId">{{ s.skill }}</option>
          </select>
        </label>
        <label v-if="skill(t)?.kind === 'data'">
          {{ ui('数据源') }}
          <select v-model="t.sourceId">
            <option
              v-for="x in ws.live.filter((x) => skill(t)?.sources.includes(x.id))"
              :key="x.id"
              :value="x.id"
            >
              {{ x.name }}
            </option>
          </select>
        </label>
        <label class="full">
          {{ ui('任务问题') }}
          <input v-model.trim="t.question" maxlength="1600" />
        </label>
      </div>
      <ToolFields
        v-if="skill(t)?.params"
        :params="skill(t)!.params!"
        :extension="skill(t)?.extension"
        v-model="args[i]"
      />
      <label class="check" v-if="i && draft.share && skill(t)?.kind === 'chat'">
        <input v-model="t.consult" type="checkbox" />
        {{ ui('使用前一步已验收摘要') }}
      </label>
      <GoalCheck v-model="draft.checks[i]" />
    </section>
    <div class="actions">
      <button @click="add" :disabled="draft.tasks.length >= 48">
        <Plus />
        {{ ui('添加步骤') }}
      </button>
      <button class="primary" @click="submit" :disabled="busy || !draft.title || !draft.goal">
        <Play />
        {{ ui('开始目标') }}
      </button>
    </div>
    <div role="alert" class="alert bad" v-if="issue">{{ issue }}</div>
  </div>
  <div v-else class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('持续目标') }}</h1>
        <p>{{ ui('按证据推进清单，等待输入或达到预算时保留现场。') }}</p>
      </div>
      <div class="actions">
        <button @click="load" :disabled="busy">
          <RefreshCw />
          {{ ui('刷新') }}
        </button>
        <button v-if="ws.can('ai:goal:run')" class="primary" :disabled="busy || !staff.length" @click="init">
          <Plus />
          {{ ui('新建目标') }}
        </button>
      </div>
    </div>
    <div role="alert" class="alert bad" v-if="issue">{{ issue }}</div>
    <section class="panel pad row wrap" v-if="!items.length && !busy && !issue">
      <Target />
      <div>
        <h2>{{ ui('暂无持续目标') }}</h2>
        <p>{{ ui('可将跨天的经营分析拆成取数、检索和人工复核。') }}</p>
      </div>
    </section>
    <div class="goals">
      <button v-for="x in items" class="panel pad stack goal" :key="x.id" @click="go(x.id)">
        <div class="spread wrap">
          <h2>{{ x.title }}</h2>
          <span class="tag" :class="tone(x.state)">{{ labels[x.state] }}</span>
        </div>
        <p>{{ x.goal }}</p>
        <progress :max="x.total" :value="x.done" />
        <div class="spread wrap">
          <small>{{ ui('{0} / {1} 已完成 · {2}', x.done, x.total, dateTime(x.updatedAt)) }}</small>
          <ArrowUpRight />
        </div>
      </button>
    </div>
  </div>
</template>
<style scoped>
.goals {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(370px, 100%), 1fr));
  gap: 16px;
}
.goal {
  align-items: stretch;
  justify-content: start;
  white-space: normal;
  text-align: left;
  overflow-wrap: anywhere;
}
.goal p {
  flex: 1;
  color: var(--muted);
}
.goal progress {
  width: 100%;
  accent-color: var(--brand);
  height: 7px;
}
.actions {
  flex-wrap: wrap;
}
</style>
