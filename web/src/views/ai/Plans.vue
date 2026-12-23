<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { RefreshCw, Plus, ArrowLeft, Route, GitFork, ArrowRight, Trash2 } from '@lucide/vue'
import { key, type EmployeeView } from '../../ai'
import { boards, labels, tone, type Summary, type WorkOrder } from '../../boards'
import { plans, plansPath, modes, runtimeName, type PlanRequest, type Runtime } from '../../plans'
import { useWorkspace } from '../../stores/workspace'
import { toolArguments } from '../../toolFields'
import { dateTime } from '../../utils'
import { api, message } from '../../api'
import ToolFields from './ToolFields.vue'
import PlanProgress from './PlanProgress.vue'
import TaskBoard from './TaskBoard.vue'
import PlanOverview from './PlanOverview.vue'
const overview = ref(false)
const ws = useWorkspace(),
  router = useRouter(),
  route = useRoute()
const id = computed(() => Number(route.query.id) || 0)
const staff = ref<EmployeeView[]>([]),
  items = ref<Summary[]>([]),
  runtimes = ref<Runtime[]>([]),
  issue = ref(''),
  busy = ref(false)
const draft = ref<PlanRequest>(),
  lead = ref(''),
  keywords = ref<string[]>([]),
  args = ref<Record<string, string>[]>([])
const group = ref('all')
const leads = computed(() =>
  staff.value.flatMap((x) =>
    x.skills
      .filter((s) => s.kind === 'chat' && s.run)
      .map((s) => ({
        label: x.name + ' · ' + s.skill,
        value: x.id + '-' + s.skillId,
        agentId: x.id,
        skillId: s.skillId,
      })),
  ),
)
const model = computed(() => runtimes.value.find((s) => s.name === draft.value?.runtime)?.model)
const list = computed(() =>
  items.value.filter(
    (x) =>
      group.value === 'all' ||
      (group.value === 'done'
        ? x.state === 'completed'
        : group.value === 'wait'
          ? ['paused', 'inspect', 'blocked'].includes(x.state)
          : x.state === 'working'),
  ),
)
function go(id?: number) {
  router.push({ path: '/plans', query: id ? { id } : {} })
}
function skills(t: WorkOrder) {
  return staff.value.find((x) => x.id === t.agentId)?.skills.filter((v) => v.run) ?? []
}
function skill(t: WorkOrder) {
  return skills(t).find((v) => v.skillId === t.skillId)
}
function pick(t: WorkOrder, i: number, reset = false) {
  if (reset) t.skillId = skills(t)[0]?.skillId || 0
  const s = skill(t)
  t.sourceId = s?.kind === 'data' ? s.sources[0] : undefined
  args.value[i] = {}
  resetGroups(i)
}
const capacity = computed(() =>
  Math.min(8, draft.value?.options.reduce((sum, o) => sum + 1 + (o.groups?.length ? 1 : 0), 0) || 0),
)
function dimensions(t: WorkOrder) {
  return [...(ws.live.find((x) => x.id === t.sourceId)?.spec.dimensions || []), { key: 'day', name: '日期' }]
}
function resetGroups(i: number) {
  const d = draft.value
  if (!d?.options[i]) return
  d.options[i].groups = []
  d.maxActions = Math.min(capacity.value, d.maxActions)
}
function tuneLimit() {
  const d = draft.value
  if (d) d.maxActions = capacity.value
}
function add() {
  const d = draft.value,
    e = staff.value[0]
  if (!d || !e || d.options.length >= 8) return
  const t: WorkOrder = { title: '', question: '', agentId: e.id, skillId: 0, needs: [] }
  pick(t, d.options.length, true)
  keywords.value.push('')
  const initial = d.maxActions === d.options.length
  d.options.push({ task: t, groups: [], required: !d.options.length, keywords: [], fallback: false })
  if (initial) d.maxActions++
}
function remove(i: number) {
  const d = draft.value
  if (!d || d.options.length <= 1) return
  d.options.splice(i, 1)
  keywords.value.splice(i, 1)
  args.value.splice(i, 1)
  d.maxActions = Math.min(capacity.value, d.maxActions)
}
function init() {
  draft.value = {
    key: key(),
    title: '',
    goal: '',
    mode: 'react',
    runtime: 'local',
    criteria: '',
    limits: '',
    review: true,
    inspect: false,
    summarize: false,
    share: false,
    maxActions: 0,
    options: [],
  }
  issue.value = ''
  args.value = []
  keywords.value = []
  lead.value = leads.value[0]?.value ?? ''
  add()
}
let fetchCount = 0
async function load() {
  const token = ++fetchCount
  busy.value = true
  issue.value = ''
  draft.value = undefined
  try {
    const [r, rows, emps] = await Promise.all([
      plans.runtimes(),
      id.value ? [] : boards(plansPath).list(),
      !id.value && ws.can('ai:plan:run') ? api<{ items: EmployeeView[] }>(plansPath + '/options') : undefined,
    ])
    if (token !== fetchCount) return
    runtimes.value = r
    items.value = rows
    staff.value = emps?.items.filter((x) => x.skills.some((s) => s.run)) ?? []
    const preset = staff.value.find((s) => s.id === Number(route.query.agent))
    if (preset) {
      init()
      const d = draft.value as PlanRequest | undefined
      if (!d) return
      d.title = preset.name + '的规划'
      d.options = []
      d.maxActions = 0
      keywords.value = []
      args.value = []
      for (const s of preset.skills.filter((s) => s.run)) {
        add()
        const v = d.options.at(-1)!
        v.task.agentId = preset.id
        v.task.skillId = s.skillId
        v.task.title = s.skill
        v.required = false
        pick(v.task, d.options.length - 1)
      }
      if (d.options.length === 1) d.options[0].required = true
      const leadOption = leads.value.find((s) => s.agentId === preset.id)
      if (leadOption) lead.value = leadOption.value
    }
  } catch (e) {
    if (token === fetchCount) issue.value = message(e)
  } finally {
    if (token === fetchCount) busy.value = false
  }
}
watch(id, load, { immediate: true })
async function start() {
  const d = draft.value
  if (!d || busy.value) return
  busy.value = true
  try {
    const emp = leads.value.find((x) => x.value === lead.value)
    if ((model.value || (d.summarize && d.share)) && (!d.share || !emp))
      throw new Error(ui('请指定文本员工并确认共享摘要'))
    if (d.options.some((o) => o.required && o.fallback)) throw new Error(ui('必选任务不能设为备用'))
    if (d.options.filter((o) => o.required).length > d.maxActions)
      throw new Error(ui('动作上限必须覆盖所有必选任务'))
    const b = await plans.start({
      ...d,
      summarize: d.summarize && d.share,
      lead: d.share && emp ? { agentId: emp.agentId, skillId: emp.skillId } : undefined,
      options: d.options.map((o, i) => ({
        ...o,
        keywords: keywords.value[i]
          .split(/[,，、]/)
          .map((v) => v.trim())
          .filter(Boolean),
        task: {
          ...o.task,
          question: o.task.question || d.goal,
          arguments: skill(o.task)?.params
            ? toolArguments(skill(o.task)?.params, args.value[i], skill(o.task)?.extension)
            : undefined,
        },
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
  <TaskBoard v-if="id" :id="id" :path="plansPath" @close="go()">
    <template #default="{ board, reload }">
      <PlanProgress v-if="board.planning" :board="board" :runtimes="runtimes" :reload="reload" />
    </template>
  </TaskBoard>
  <form v-else-if="draft" class="page" @submit.prevent="start">
    <div class="title-row">
      <div class="row">
        <button type="button" :aria-label="ui('返回列表')" @click="draft = undefined"><ArrowLeft /></button>
        <h1>{{ ui('新建规划') }}</h1>
      </div>
    </div>
    <section class="panel pad stack">
      <div class="grid">
        <label>
          {{ ui('规划名称') }}
          <input v-model.trim="draft.title" maxlength="64" required :placeholder="ui('例如，渠道投放复盘')" />
        </label>
        <label>
          {{ ui('运行时') }}
          <select v-model="draft.runtime">
            <option v-for="e in runtimes" :value="e.name" :key="e.name" :disabled="e.model && !leads.length">
              {{ runtimeName(e.name) }}{{ e.model && !leads.length ? ui(' · 需要文本员工') : '' }}
            </option>
          </select>
        </label>
        <label class="full">
          {{ ui('目标说明') }}
          <input
            v-model.trim="draft.goal"
            maxlength="600"
            :placeholder="ui('描述要解决的问题，作为未单独填写的任务问题')"
            required
          />
        </label>
        <label>
          {{ ui('验收标准') }}
          <input v-model.trim="draft.criteria" maxlength="320" :placeholder="ui('可选，供文本员工参考')" />
        </label>
        <label>
          {{ ui('执行限制') }}
          <input
            v-model.trim="draft.limits"
            maxlength="320"
            :placeholder="ui('可选，例如仅采用已核准的口径')"
          />
        </label>
      </div>
      <div class="variants">
        <button
          type="button"
          v-for="(value, mode) in modes"
          :aria-pressed="draft.mode === mode"
          :key="mode"
          @click="draft.mode = mode"
        >
          <component :is="mode === 'react' ? Route : GitFork" />
          <div>
            <b>{{ value }}</b>
            <small>
              {{
                mode === 'react'
                  ? ui('每轮执行一项，再根据结果选择下一步。')
                  : ui('一次安排多个动作，无依赖的任务可以并行。')
              }}
            </small>
          </div>
        </button>
      </div>
      <small v-if="!model">
        {{ ui('本地规则优先选择必选任务，再匹配目标中的关键词。未匹配时从第一项普通候选开始。') }}
      </small>
      <small v-else>{{ ui('模型只能选择候选编号与派工顺序，不能增加工具、数据源或修改执行参数。') }}</small>
      <div v-if="leads.length && ws.can('ai:plan:discuss')" class="row wrap">
        <label class="check">
          <input v-model="draft.share" type="checkbox" :required="model" />
          {{ ui('同意规划及协作模型读取前序结果摘要') }}
        </label>
        <label v-if="draft.share">
          {{ ui('规划员工') }}
          <select v-model="lead">
            <option v-for="x in leads" :key="x.value" :value="x.value">{{ x.label }}</option>
          </select>
        </label>
        <label class="check" v-if="draft.share">
          <input v-model="draft.summarize" type="checkbox" />
          {{ ui('完成后生成总结') }}
        </label>
      </div>
    </section>
    <div class="spread wrap">
      <h2>{{ ui('候选动作 · {0} / 8', draft.options.length) }}</h2>
      <small>{{ ui('工具仍需另一名审批人确认，参数在派工前固定。') }}</small>
    </div>
    <section class="panel pad stack" v-for="(o, i) in draft.options" :key="i">
      <div class="spread wrap">
        <h3>{{ ui('候选 {0}', i + 1) }}</h3>
        <button type="button" v-if="draft.options.length > 1" @click="remove(i)">
          <Trash2 />
          {{ ui('移除') }}
        </button>
      </div>
      <div class="grid">
        <label>
          {{ ui('动作名称') }}
          <input required v-model.trim="o.task.title" maxlength="64" :placeholder="ui('如核对投放金额')" />
        </label>
        <label>
          {{ ui('执行员工') }}
          <select v-model="o.task.agentId" @change="pick(o.task, i, true)">
            <option v-for="x in staff" :key="x.id" :value="x.id">{{ x.name }}</option>
          </select>
        </label>
        <label>
          {{ ui('所用技能') }}
          <select v-model="o.task.skillId" @change="pick(o.task, i)">
            <option v-for="s in skills(o.task)" :key="s.skillId" :value="s.skillId">{{ s.skill }}</option>
          </select>
        </label>
        <label v-if="skill(o.task)?.kind === 'data'">
          {{ ui('数据源') }}
          <select required v-model="o.task.sourceId" @change="resetGroups(i)">
            <option
              v-for="x in ws.live.filter((v) => skill(o.task)?.sources.includes(v.id))"
              :key="x.id"
              :value="x.id"
            >
              {{ x.name }}
            </option>
          </select>
        </label>
        <div class="full stack tight" v-if="skill(o.task)?.kind === 'data'">
          <b>
            {{ ui('按结果继续细分') }}
            <small>{{ ui('可选 · 最多 3 个维度') }}</small>
          </b>
          <div class="row wrap">
            <label class="check" v-for="dim in dimensions(o.task)" :key="dim.key">
              <input
                type="checkbox"
                v-model="o.groups"
                :value="dim.key"
                @change="tuneLimit"
                :disabled="(o.groups?.length || 0) >= 3 && !o.groups?.includes(dim.key)"
              />
              {{ dim.name }}
            </label>
          </div>
          <small>
            {{
              ui(
                '仅对未筛选的分组结果追加一次取数，计入动作预算。{0}',
                model
                  ? ui('规划员工可读前 10 行分组名和首个指标值，选择行号及维度。')
                  : ui('从前 10 行中选择首个指标最大的行，按第一个可用维度细分。'),
              )
            }}
          </small>
        </div>
        <label class="full">
          {{ ui('任务问题') }}
          <input
            v-model.trim="o.task.question"
            :placeholder="draft.goal || ui('留空使用目标说明')"
            maxlength="1600"
          />
        </label>
        <label v-if="!o.fallback && !model">
          {{ ui('匹配词') }}
          <input v-model="keywords[i]" maxlength="160" :placeholder="ui('用逗号分隔，最多 6 个')" />
        </label>
        <div class="row wrap">
          <label class="check">
            <input type="checkbox" :disabled="o.fallback" v-model="o.required" />
            {{ ui('必选') }}
          </label>
          <label class="check">
            <input type="checkbox" :disabled="o.required" v-model="o.fallback" />
            {{ ui('上一步无结果时备用') }}
          </label>
        </div>
      </div>
      <ToolFields
        v-if="skill(o.task)?.params"
        :params="skill(o.task)!.params!"
        :extension="skill(o.task)?.extension"
        v-model="args[i]"
      />
    </section>
    <button type="button" v-if="draft.options.length < 8" @click="add">
      <Plus />
      {{ ui('添加候选') }}
    </button>
    <section class="panel pad spread wrap">
      <div class="row wrap">
        <label class="max">
          {{ ui('动作上限') }}
          <input type="number" min="1" :max="capacity" v-model.number="draft.maxActions" required />
        </label>
        <label class="check">
          <input v-model="draft.review" type="checkbox" />
          {{ ui('派工前确认') }}
        </label>
        <label class="check">
          <input v-model="draft.inspect" type="checkbox" />
          {{ ui('逐项验收') }}
        </label>
      </div>
      <button class="primary" type="submit" :disabled="busy">
        <Route />
        {{ ui('开始规划') }}
      </button>
    </section>
    <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
  </form>
  <div v-else class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('自主规划') }}</h1>
        <p>{{ ui('设定目标与可用动作，根据实际结果推进。每轮决策和审批可回看。') }}</p>
      </div>
      <div class="actions">
        <button v-if="ws.can('ai:plan:inspect')" :aria-expanded="overview" @click="overview = !overview">
          {{ overview ? ui('收起看板') : ui('空间计划看板') }}
        </button>
        <button @click="load" :disabled="busy">
          <RefreshCw />
          {{ ui('刷新') }}
        </button>
        <button v-if="ws.can('ai:plan:run')" class="primary" :disabled="busy || !staff.length" @click="init">
          <Plus />
          {{ ui('新建规划') }}
        </button>
      </div>
    </div>
    <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
    <PlanOverview v-if="overview && ws.can('ai:plan:inspect')" />
    <div class="tabs" v-if="items.length">
      <button
        v-for="(t, v) in { all: '全部规划', active: '进行中', wait: '待处理', done: '已完成' }"
        :key="v"
        :class="{ selected: group === v }"
        @click="group = v"
      >
        {{ ui(t) }}
      </button>
    </div>
    <div v-if="!list.length && !busy && !issue" class="panel pad stack blank">
      <Route />
      <b>{{ staff.length ? ui('当前没有符合条件的规划') : ui('尚无可用员工或派工权限') }}</b>
      <small>{{ ui('新建后可在这里跟踪派工进度和待处理事项。') }}</small>
    </div>
    <div class="plans">
      <button v-for="x in list" :key="x.id" class="panel pad stack plan" @click="go(x.id)">
        <div class="spread wrap">
          <span class="tag" :class="tone(x.state)">{{ labels[x.state] }}</span>
          <small>{{ dateTime(x.updatedAt) }}</small>
        </div>
        <div>
          <h3>{{ x.title }}</h3>
          <p>{{ x.goal }}</p>
        </div>
        <div class="spread wrap">
          <small>
            {{ x.mode === 'react' ? ui('逐轮选择') : ui('先规划后执行') }} · {{ runtimeName(x.runtime) }}
          </small>
          <b>{{ ui('{0} 轮', x.round) }}</b>
        </div>
        <progress :value="x.done" :max="Math.max(1, x.total)" />
        <div class="spread">
          <small>{{ ui('{0} / {1} 步完成', x.done, x.total) }}</small>
          <ArrowRight />
        </div>
      </button>
    </div>
  </div>
</template>
<style scoped>
.variants,
.grid,
.plans {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}
.grid .full {
  grid-column: 1/-1;
}
.variants button {
  height: auto;
  text-align: left;
  justify-content: flex-start;
  gap: 13px;
  padding: 15px 18px;
  white-space: normal;
}
.variants button[aria-pressed='true'] {
  color: var(--brand);
  background: var(--lavender, #f3f4ff);
  border-color: var(--stroke, #a5afff);
}
.variants b,
.variants small {
  display: block;
  line-height: 1.6;
}
.max {
  display: flex;
  flex-direction: row;
  align-items: center;
  gap: 12px;
}
.max input {
  width: 80px;
}
.plans {
  grid-template-columns: repeat(auto-fill, minmax(min(320px, 100%), 1fr));
}
.plan {
  width: 100%;
  height: auto;
  white-space: normal;
  align-items: stretch;
  text-align: left;
  overflow-wrap: anywhere;
  justify-content: space-between;
  min-height: 215px;
}
.plan p {
  color: var(--muted);
  font-weight: 400;
  margin-top: 6px;
  overflow: hidden;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
}
.plan svg,
.blank svg {
  color: var(--brand);
}
.blank {
  min-height: 210px;
  align-items: center;
  justify-content: center;
}
progress {
  width: 100%;
  accent-color: var(--brand);
  height: 7px;
}
@media (max-width: 720px) {
  .grid,
  .variants {
    grid-template-columns: 1fr;
  }
}
</style>
