<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, onMounted } from 'vue'
import {
  ArrowLeft,
  Plus,
  Trash2,
  Save,
  Settings2,
  CalendarClock,
  Waypoints,
  Check,
  Send,
  ShieldCheck,
  UsersRound,
} from '@lucide/vue'
import { useWorkspace } from '../../stores/workspace'
import { confirmAction, message, success } from '../../api'
import {
  flows,
  downstream,
  makeNode,
  nodeTypes,
  levels,
  clean,
  addReview,
  type Recipient,
  type Flow,
  type Definition,
  type NodeKind,
  type Step,
} from '../../workflow'
import type { EmployeeView } from '../../ai'
import FlowParameters from './FlowParameters.vue'
import FlowMap from './FlowMap.vue'
import FlowSource from './FlowSource.vue'
const sourceOpen = ref(false)
function useSource(v: Definition) {
  draft.value = clean(v)
  selected.value = draft.value.nodes[0]?.key
  sourceOpen.value = false
  error.value = ''
  if (draft.value.recipients.length) void loadRecipients()
}
const props = defineProps<{ record?: Flow; initial: Definition; staff: EmployeeView[] }>()
const emit = defineEmits<{ close: []; saved: [flow: Flow] }>()
const ws = useWorkspace(),
  draft = ref(clean(props.initial))
const baseline = JSON.stringify(draft.value)
const selected = ref<string | undefined>(draft.value.nodes[0]?.key)
const node = computed(() => draft.value.nodes.find((n) => n.key === selected.value))
const choices = computed(() => {
  const all = draft.value.nodes
  const blocked = downstream(all, selected.value ?? '')
  return all.filter((s) => !blocked.has(s.key) && s.kind !== 'delivery')
})
const parent = computed(() => draft.value.nodes.find((n) => n.key === node.value?.needs[0]))
const dataNode = computed(() => parent.value?.kind === 'agent' && parent.value.sourceId)
const metricOptions = computed(() => ws.live.find((s) => s.id === parent.value?.sourceId)?.spec.metrics ?? [])
const person = computed(() => props.staff.find((a) => a.id === node.value?.agentId))
const skill = computed(() => person.value?.skills.find((s) => s.skillId === node.value?.skillId))
const links = computed(() => ws.live.filter((v) => skill.value?.sources.includes(v.id)))
const kind = ref<NodeKind>('agent')
const saving = ref(false),
  error = ref(''),
  roster = ref<Recipient[]>([]),
  query = ref('')
const hasDelivery = computed(() => draft.value.nodes.some((v) => v.kind === 'delivery'))
const hasReview = computed(() => draft.value.nodes.some((v) => v.kind === 'approval'))
const canAddReview = computed(
  () => !hasReview.value && !hasDelivery.value && draft.value.nodes.length < 47 && ws.can('ai:flow:send'),
)
const canFollow = computed(
  () =>
    node.value?.agentId === parent.value?.agentId &&
    node.value?.skillId === parent.value?.skillId &&
    node.value?.sourceId === parent.value?.sourceId &&
    (dataNode.value || skill.value?.kind === 'chat') &&
    node.value?.needs.length === 1,
)
const matching = computed(() =>
  roster.value.filter(
    (x) =>
      draft.value.recipients.includes(x.id) || [x.name, x.department].join(' ').includes(query.value.trim()),
  ),
)
const lost = computed(() => draft.value.recipients.filter((id) => !roster.value.some((v) => v.id === id)))
async function loadRecipients() {
  if (!ws.can('ai:flow:send')) return
  try {
    const rows = await flows.recipients(query.value)
    roster.value = [
      ...roster.value.filter(
        (v) => draft.value.recipients.includes(v.id) && !rows.some((r) => r.id === v.id),
      ),
      ...rows,
    ]
  } catch (e) {
    error.value = message(e)
  }
}
onMounted(loadRecipients)
function chooseSkill(n: Step) {
  const current = props.staff.find((a) => a.id === n.agentId)?.skills.find((s) => s.skillId === n.skillId)
  n.sourceId = current?.kind === 'data' ? current.sources[0] : undefined
  delete n.follow
}
function choosePerson(n: Step) {
  n.skillId = props.staff.find((v) => v.id === n.agentId)?.skills[0]?.skillId
  chooseSkill(n)
}
function add() {
  const step = makeNode(kind.value, node.value)
  if (step.kind === 'write_memory') step.agentId = props.staff.find((v) => v.memory)?.id
  if (step.kind === 'agent') {
    step.agentId = props.staff[0]?.id
    choosePerson(step)
  }
  if (step.kind === 'delivery' && !hasReview.value) {
    error.value = ui('请先添加人工审批节点。')
    return
  }
  draft.value.nodes.push(step)
  selected.value = step.key
  error.value = ''
}
function withDelivery() {
  addReview(draft.value, true)
  selected.value = draft.value.nodes.at(-1)?.key
  error.value = ''
}
function link(n: Step, k: string) {
  const parent = draft.value.nodes.find((i) => i.key === k)
  if (!parent) return
  const chosen = n.needs.includes(k)
  if (chosen) n.needs = n.needs.filter((key) => key !== k)
  else if (
    ['gate', 'condition'].includes(parent.kind) ||
    ['approval', 'delivery', 'gate', 'write_memory'].includes(n.kind) ||
    n.branch
  )
    n.needs = [k]
  else n.needs.push(k)
  if (!chosen && ['gate', 'condition'].includes(parent.kind)) n.branch = 'yes'
  else delete n.branch
  if (n.kind === 'gate') n.metric = ws.live.find((v) => v.id === parent.sourceId)?.spec.metrics[0]?.key
  delete n.follow
}
function remove(n: Step) {
  if (draft.value.nodes.length <= 1) return
  draft.value.nodes = draft.value.nodes.filter((v) => v.key !== n.key)
  for (const p of draft.value.nodes) {
    if (p.needs.includes(n.key)) {
      p.needs = p.needs.filter((k) => k !== n.key)
      delete p.branch
      delete p.follow
    }
  }
  if (n.kind === 'delivery') draft.value.recipients = []
  selected.value = draft.value.nodes[0]?.key
}
function changeItems(n: Step, e: Event) {
  const values = (e.target as HTMLTextAreaElement).value
    .split('\n')
    .map((v) => v.trim())
    .filter(Boolean)
  n.each = values.length ? values : undefined
  if (!values.length) delete n.serial
}
function insertVar(n: Step, k: string) {
  if (n.kind === 'condition') n.expression = (n.expression || '') + k
  else n.template = (n.template || '') + '{{' + k + '}}'
}
function schedule(e: Event) {
  const v = (e.target as HTMLSelectElement).value
  const at = draft.value.schedule?.at || '08:30'
  draft.value.schedule =
    v === 'weekly' ? { kind: 'weekly', at, weekday: 1 } : v === 'daily' ? { kind: 'daily', at } : undefined
}
async function verifyDraft() {
  if (saving.value) return
  saving.value = true
  error.value = ''
  try {
    const result = await flows.preflight(draft.value)
    success(
      ui('检查通过 · ') +
        result.nodes +
        ui(' 个节点，') +
        result.recipients +
        ui(' 名收件人。尚未保存或执行。'),
    )
  } catch (e) {
    error.value = message(e)
  } finally {
    saving.value = false
  }
}
async function submit() {
  if (saving.value) return
  const s = draft.value
  if (!s.name.trim()) {
    error.value = ui('请填写工作流名称。')
    return
  }
  if (levels(s.nodes).invalid) {
    error.value = ui('存在无效依赖，请核对连线。')
    return
  }
  for (const n of s.nodes) {
    if (
      !n.name ||
      (n.kind === 'agent' && (!n.agentId || !n.skillId || !n.question)) ||
      (n.kind === 'gate' && (!n.metric || !Number.isFinite(n.value)))
    ) {
      selected.value = n.key
      error.value = ui('请补全「') + (n.name || nodeTypes[n.kind]) + ui('」的配置。')
      return
    }
  }
  if (hasDelivery.value && !s.recipients.length) {
    error.value = ui('请为投递节点选择收件人。')
    return
  }
  error.value = ''
  saving.value = true
  try {
    const data = await flows.save(s, props.record)
    success(ui('已保存草稿'))
    emit('saved', data)
  } catch (e) {
    error.value = message(e)
  } finally {
    saving.value = false
  }
}
async function close() {
  if (
    baseline !== JSON.stringify(draft.value) &&
    !(await confirmAction(ui('离开后尚未保存的编排会丢失。'), ui('放弃修改')))
  )
    return
  emit('close')
}
</script>
<template>
  <div class="page sys-page editor">
    <div class="title-row">
      <div class="row">
        <button type="button" class="icon" :aria-label="ui('返回流程库')" :disabled="saving" @click="close">
          <ArrowLeft />
        </button>
        <div>
          <h1>{{ record ? ui('编辑工作流') : ui('新建工作流') }}</h1>
          <p>{{ ui('选中节点配置任务和前置步骤。保存草稿后，再到流程库发布。') }}</p>
        </div>
      </div>
      <div class="actions">
        <button @click="close" :disabled="saving">{{ ui('取消') }}</button>
        <button @click="sourceOpen = true" :disabled="saving">{{ ui('JSON 源码') }}</button>
        <FlowSource v-if="sourceOpen" :spec="draft" @apply="useSource" @close="sourceOpen = false" />
        <button @click="verifyDraft" :disabled="saving">{{ ui('检查编排') }}</button>
        <button class="primary" @click="submit" :disabled="saving">
          <Save />
          {{ ui('保存草稿') }}
        </button>
      </div>
    </div>
    <div class="alert bad" role="alert" v-if="error">{{ error }}</div>
    <section class="panel">
      <div class="panel-head">
        <div class="row">
          <Waypoints class="accent" />
          <h2>{{ ui('流程编排') }}</h2>
          <small>{{ ui('{0} / 48 个节点', draft.nodes.length) }}</small>
        </div>
        <div class="actions">
          <button v-if="canAddReview" @click="withDelivery">
            <Send />
            {{ ui('加入审批与投递') }}
          </button>
          <select :aria-label="ui('添加节点类型')" v-model="kind" class="compact-select">
            <option
              v-for="(label, k) in nodeTypes"
              :value="k"
              :key="k"
              :disabled="
                (k === 'delivery' && (!ws.can('ai:flow:send') || hasDelivery)) ||
                (k === 'approval' && hasReview) ||
                (k === 'write_memory' && !ws.can('ai:agent:memory'))
              "
            >
              {{ label }}
            </option>
          </select>
          <button @click="add" :disabled="draft.nodes.length >= 48">
            <Plus />
            {{ ui('添加节点') }}
          </button>
        </div>
      </div>
      <FlowMap
        :nodes="draft.nodes"
        :focus="selected"
        :staff="staff"
        editable
        @select="selected = $event.key"
      />
      <div class="row wrap caption">
        <span class="dot" />
        {{ ui('已选中') }}
        <b>{{ node?.name }}</b>
        <small>{{ ui('新节点默认接在选中节点之后。在下方取消前置勾选即可并行运行。') }}</small>
      </div>
    </section>
    <div class="setup">
      <section class="panel pad stack" v-if="node">
        <div class="spread wrap">
          <div class="row">
            <Settings2 class="accent" />
            <h2>{{ nodeTypes[node.kind] }}</h2>
          </div>
          <button class="flat danger-text" :disabled="draft.nodes.length === 1" @click="remove(node)">
            <Trash2 />
            {{ ui('移除节点') }}
          </button>
        </div>
        <label>
          {{ ui('节点名称') }}
          <input v-model.trim="node.name" maxlength="40" />
        </label>
        <div class="stack tight">
          <b>{{ ui('前置步骤') }}</b>
          <div class="row wrap" v-if="choices.length">
            <label class="check chip" v-for="v in choices" :key="v.key">
              <input type="checkbox" :checked="node.needs.includes(v.key)" @change="link(node, v.key)" />
              {{ v.name }}
            </label>
          </div>
          <small v-if="!node.needs.length">
            {{ ui('流程启动后立即执行。只显示不会形成循环的可选节点。') }}
          </small>
          <label v-if="parent?.kind === 'gate' || parent?.kind === 'condition'">
            {{ ui('执行分支') }}
            <select v-model="node.branch">
              <option value="yes">{{ ui('满足条件') }}</option>
              <option value="no">{{ ui('不满足条件') }}</option>
            </select>
          </label>
        </div>
        <template v-if="node.kind === 'agent'">
          <div class="grid">
            <label>
              {{ ui('执行员工') }}
              <select v-model="node.agentId" @change="choosePerson(node)">
                <option :value="0" disabled>{{ ui('选择可用员工') }}</option>
                <option v-for="a in staff" :value="a.id" :key="a.id">{{ a.name }}</option>
              </select>
            </label>
            <label>
              {{ ui('执行技能') }}
              <select v-model="node.skillId" @change="chooseSkill(node)">
                <option v-for="s in person?.skills" :value="s.skillId" :key="s.skillId">{{ s.skill }}</option>
              </select>
            </label>
          </div>
          <small v-if="!skill" class="alert">
            {{ ui('未选中可用技能。逐次审批的员工和工具不能用于自动流程。') }}
          </small>
          <label v-if="skill?.kind === 'data'">
            {{ ui('问数数据源') }}
            <select v-model="node.sourceId">
              <option v-for="s in links" :key="s.id" :value="s.id">{{ s.name }}</option>
            </select>
          </label>
          <label v-if="canFollow" class="check">
            <input type="checkbox" v-model="node.follow" />
            {{ ui('沿用同一员工和技能的上游对话上下文') }}
          </label>
          <label>
            {{ ui('执行问题') }}
            <input
              v-model.trim="node.question"
              maxlength="500"
              :placeholder="ui('例如 昨天按渠道查看投放消耗')"
            />
          </label>
          <small v-pre>参数写作 {{ inputs.period }}。批量执行请在问题中加入 {{ item }}。</small>
          <label>
            {{ ui('批量输入（可选，每行一项）') }}
            <textarea
              rows="2"
              :value="node.each?.join('\\n')"
              @change="changeItems(node, $event)"
              :placeholder="ui('可设置 2 至 12 项')"
            />
          </label>
          <label v-if="node.each?.length" class="check">
            <input type="checkbox" v-model="node.serial" />
            {{ ui('依次执行，关闭则并行处理') }}
          </label>
        </template>
        <template v-else-if="node.kind === 'compose' || node.kind === 'condition'">
          <label v-if="node.kind === 'condition'">
            {{ ui('条件表达式') }}
            <textarea
              rows="3"
              v-model.trim="node.expression"
              maxlength="400"
              placeholder="inputs.amount >= 100"
            />
          </label>
          <template v-else>
            <label>
              {{ ui('组合模板') }}
              <textarea rows="5" v-model="node.template" maxlength="4096" />
            </label>
            <label class="check">
              <input type="checkbox" v-model="node.json" />
              {{ ui('检查 JSON 输出格式') }}
            </label>
          </template>
          <small v-if="node.kind === 'condition'">
            {{ ui('可使用输入参数、上游文本和数值指标。支持比较、加减、括号和逻辑运算。') }}
          </small>
          <small v-else v-pre>用 {{ input }} 合并上游结果。过滤器支持 lower、upper、length、toJson。</small>
          <small>{{ ui('点击插入上游变量') }}</small>
          <div class="row wrap">
            <template v-for="n in draft.nodes.filter((n) => node?.needs.includes(n.key))" :key="n.key">
              <button class="flat" @click="insertVar(node, 'outputs.' + n.key + '.text')">
                {{ ui('{0} · 文本', n.name) }}
              </button>
              <button
                v-for="m in ws.live.find((s) => s.id === n.sourceId)?.spec.metrics"
                :key="m.key"
                class="flat"
                @click="insertVar(node, 'outputs.' + n.key + '.total.' + m.key)"
              >
                {{ n.name }} · {{ m.name }}
              </button>
            </template>
            <button
              v-for="v in draft.inputs"
              :key="v.key"
              class="flat"
              @click="insertVar(node, 'inputs.' + v.key)"
            >
              {{ v.name || v.key }}
            </button>
          </div>
        </template>
        <label v-else-if="node.kind === 'delay'">
          {{ ui('等待秒数') }}
          <input type="number" min="1" max="3600" v-model.number="node.delay" />
        </label>
        <template v-else-if="node.kind === 'write_memory'">
          <label>
            {{ ui('记录所属员工') }}
            <select v-model="node.agentId">
              <option v-for="a in staff.filter((a) => a.memory)" :key="a.id" :value="a.id">
                {{ a.name }}
              </option>
            </select>
          </label>
          <label>
            {{ ui('记录分区') }}
            <input v-model.trim="node.section" maxlength="48" />
          </label>
          <label>
            {{ ui('保留方式') }}
            <select v-model="node.strategy">
              <option value="append">{{ ui('追加一条') }}</option>
              <option value="upsert_kv">{{ ui('更新本节点记录') }}</option>
              <option value="replace_section">{{ ui('替换本分区') }}</option>
              <option value="overwrite">{{ ui('替换本流程全部分区') }}</option>
            </select>
          </label>
          <small>{{ ui('仅成功完成后写入引用，读取时按当前权限重新核对。不会覆盖对话偏好。') }}</small>
        </template>
        <template v-else-if="node.kind === 'gate'">
          <label>
            {{ ui('汇总指标') }}
            <select v-model="node.metric">
              <option v-for="m in metricOptions" :key="m.key" :value="m.key">{{ m.name }}</option>
            </select>
          </label>
          <div class="grid">
            <label>
              {{ ui('判断条件') }}
              <select v-model="node.operator">
                <option value="gt">{{ ui('大于') }}</option>
                <option value="gte">{{ ui('大于等于') }}</option>
                <option value="lt">{{ ui('小于') }}</option>
                <option value="lte">{{ ui('小于等于') }}</option>
              </select>
            </label>
            <label>
              {{ ui('阈值') }}
              <input type="number" step="any" v-model.number="node.value" />
            </label>
          </div>
          <small>{{ ui('选择一个上游问数节点。汇总值缺失将结束本次流程。条件判断仅用于个人报告。') }}</small>
        </template>
        <template v-else-if="node.kind === 'delivery'">
          <div class="spread wrap">
            <b class="row">
              <UsersRound />
              {{ ui('站内收件人') }}
            </b>
            <small>{{ ui('已选 {0} / 12 人', draft.recipients.length) }}</small>
          </div>
          <form class="row" @submit.prevent="loadRecipients">
            <input :aria-label="ui('搜索收件人')" v-model="query" :placeholder="ui('按姓名查找')" />
            <button>{{ ui('查找') }}</button>
          </form>
          <div class="stack tight roster">
            <label v-for="n in matching" class="check" :key="n.id">
              <input
                type="checkbox"
                :value="n.id"
                v-model="draft.recipients"
                :disabled="draft.recipients.length >= 12 && !draft.recipients.includes(n.id)"
              />
              {{ n.name }}
              <small>{{ n.department }}</small>
            </label>
            <label v-for="id in lost" class="check" :key="id">
              <input type="checkbox" v-model="draft.recipients" :value="id" />
              {{ ui('不可用的收件人 #{0}', id) }}
            </label>
            <small v-if="!matching.length">
              {{ ui('未找到收件人。请先为其他账号授予工作流接收和相应员工的业务权限。') }}
            </small>
          </div>
          <small>{{ ui('审批通过后按每位收件人自己的权限重算。单人失败时整批结果均不可见。') }}</small>
        </template>
        <div v-else class="note row">
          <ShieldCheck />
          <p>
            {{
              node.kind === 'approval'
                ? ui('另一名有复核权限的用户在「待我审批」核对任务和收件人。超过 24 小时未完成的流程会失效。')
                : ui('请勾选至少两个上游步骤。汇总时保留问数结果、指标范围和资料引用，跳过未执行的分支。')
            }}
          </p>
        </div>
      </section>
      <section class="panel pad stack meta">
        <h2>{{ ui('流程设置') }}</h2>
        <label>
          {{ ui('工作流名称') }}
          <input v-model.trim="draft.name" maxlength="48" :placeholder="ui('例如 经营周报')" />
        </label>
        <label>
          {{ ui('用途说明') }}
          <textarea
            rows="2"
            v-model.trim="draft.note"
            maxlength="240"
            :placeholder="ui('填写使用场景，便于其他参与者理解')"
          />
        </label>
        <FlowParameters v-model="draft.inputs" />
        <template v-if="ws.can('ai:flow:schedule')">
          <hr />
          <h3 class="row">
            <CalendarClock class="accent" />
            {{ ui('触发方式') }}
          </h3>
          <label>
            {{ ui('运行频率') }}
            <select :value="draft.schedule?.kind || 'manual'" @change="schedule">
              <option value="manual">{{ ui('手动运行') }}</option>
              <option value="daily">{{ ui('每天') }}</option>
              <option value="weekly">{{ ui('每周') }}</option>
            </select>
          </label>
          <div class="row" v-if="draft.schedule">
            <label class="grow" v-if="draft.schedule.kind === 'weekly'">
              {{ ui('星期') }}
              <select v-model="draft.schedule.weekday">
                <option v-for="(d, i) in ['一', '二', '三', '四', '五', '六', '日']" :key="d" :value="i + 1">
                  {{ ui('周{0}', ui(d)) }}
                </option>
              </select>
            </label>
            <label class="grow">
              {{ ui('北京时间') }}
              <input v-model="draft.schedule.at" type="time" />
            </label>
          </div>
          <small>{{ ui('发布后生效。定时和内网触发均使用发布时的账号，并在执行时重新校验。') }}</small>
        </template>
        <div class="row muted" v-if="record?.enabled">
          <Check />
          {{ ui('已有发布版本 v{0}', record.version) }}
        </div>
      </section>
    </div>
  </div>
</template>
<style scoped>
.setup {
  display: grid;
  grid-template-columns: minmax(0, 1.65fr) minmax(275px, 1fr);
  gap: 18px;
  align-items: start;
}
.compact-select {
  width: 128px;
  min-height: 36px;
  padding-block: 6px;
}
.caption {
  padding: 12px 23px;
  font-size: 12px;
  color: var(--muted);
}
.caption b {
  color: var(--ink);
  overflow-wrap: anywhere;
}
.dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--accent-solid, var(--brand));
}
.accent {
  color: var(--brand);
}
.note {
  font-size: 13px;
  line-height: 1.8;
  background: var(--lavender, #f4f6ff);
  border-radius: 9px;
  color: var(--body-ink, #484e77);
  padding: 15px;
  align-items: flex-start;
}
.note svg {
  margin-top: 4px;
}
.chip {
  padding: 6px 10px;
  border: 1px solid var(--line);
  border-radius: 8px;
  overflow-wrap: anywhere;
  max-width: 100%;
}
.chip:has(input:checked) {
  border-color: var(--stroke, #c3c9f8);
  background: var(--lavender, #f3f5ff);
  color: var(--brand);
}
.roster {
  max-height: 210px;
  overflow: auto;
  padding: 10px;
  border: 1px solid var(--line);
  border-radius: 8px;
}
.meta textarea {
  min-height: 72px;
}
@media (max-width: 940px) {
  .setup {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 600px) {
  .editor .pad {
    padding: 16px;
  }
  .editor .caption {
    padding: 12px 15px;
  }
}
</style>
