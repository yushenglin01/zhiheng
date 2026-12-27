<script setup lang="ts">
import SourceDelays from './SourceDelays.vue'
import { computed, ref, watch, onBeforeUnmount } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Plus,
  RefreshCw,
  SlidersHorizontal,
  Sparkles,
  Download,
  Save,
  Trash2,
  ChevronLeft,
  Database,
  X,
  PencilLine,
  ArrowUpRight,
  PanelTop,
} from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
import { confirmAction, message, notifyError, success } from '../api'
import { ui } from '../i18n'
import { dateTime } from '../utils'
import type { Source } from '../types'
import type { Selection, Clarification, Answers } from '../bi'
import {
  dashboards,
  common,
  checkedLinks,
  limitingSources,
  normalize,
  manual,
  example,
  range,
  plots,
  type Entry,
  type DashboardPlan,
  type Rendered,
} from '../dashboards'
import BIModelPicker from './BIModelPicker.vue'
import MetricChoice from './MetricChoice.vue'
import DashboardEditor from './DashboardEditor.vue'
import DashboardView from './DashboardView.vue'
import DashboardInsights from './DashboardInsights.vue'
import { insightLocation } from '../insights'
import Modal from './Modal.vue'
const ws = useWorkspace(),
  route = useRoute(),
  router = useRouter()
const items = ref<Entry[]>([])
const saved = ref<Entry>()
const question = ref('')
const ids = ref<number[]>([])
const lookups = ref<number[]>([])
const model = ref<Selection>()
const choice = ref<Clarification>()
const answers = ref<Answers>({})
const active = ref<DashboardPlan>()
const out = ref<Rendered>()
const limiting = computed(() => (out.value ? limitingSources(out.value.sources, out.value.plan.to) : []))
const editing = ref(false)
const designer = ref(false)
const saving = ref(false)
const clone = ref(false)
const rolling = ref(false)
const title = ref('')
const issue = ref('')
const listIssue = ref('')
const progress = ref('')
const provider = ref('')
const addSource = ref(0)
const dirty = ref(false)
const busy = computed(() => !!progress.value)
const canCreate = computed(() => ws.can('bi:card:create'))
const multi = computed(() => ws.can('bi:pivot:execute'))
const selected = computed(() =>
  ids.value
    .map((id) => ws.live.find((v) => v.id === id))
    .filter((s): s is Source => !!s)
    .map((s) => ({ ...s, lookup: lookups.value.includes(s.id) })),
)
const fingerprint = computed(() =>
  selected.value.map((s) => s.id + '-' + s.currentId + (s.lookup ? '-dim' : '')).join(','),
)
const unselected = computed(() => ws.live.filter((s) => !ids.value.includes(s.id)))
const dates = computed(() => range(selected.value))
const hint = computed(() => example(selected.value))
const checked = computed(() =>
  route.query.sources === ids.value.join(',') &&
  route.query.versions === selected.value.map((s) => s.currentId).join(',')
    ? checkedLinks(selected.value, String(route.query.keys || ''))
    : [],
)
const routeId = computed(() => Number(route.query.id) || 0)
const analysis = computed(() => routeId.value > 0 && !!route.query.insights)
const panelName = computed(() =>
  out.value && active.value && !editing.value ? active.value.title : ui('智能看板'),
)
let epoch = 0
let listKey = 0
function reset() {
  choice.value = undefined
  answers.value = {}
}
watch(question, reset)
watch(model, reset)
watch(fingerprint, () => {
  reset()
  model.value = undefined
  if (
    active.value &&
    active.value.sources.some((s) => !selected.value.some((v) => s.id === v.id && s.version === v.currentId))
  ) {
    ++epoch
    progress.value = ''
    active.value = undefined
    out.value = undefined
    designer.value = saving.value = false
    issue.value = ui('来源版本或权限已变化，请重新加载。')
  }
})
function setSources(newIds: number[]) {
  ids.value = [...new Set(newIds)]
    .filter((id) => ws.live.some((s) => s.id === id))
    .slice(0, multi.value ? 4 : 1)
  lookups.value = lookups.value
    .filter((id) => ids.value.includes(id))
    .slice(0, Math.min(2, Math.max(0, ids.value.length - 1)))
  question.value = ''
  reset()
  model.value = undefined
  issue.value = ''
  provider.value = ''
  addSource.value = 0
  active.value = undefined
  out.value = undefined
}
function toggleLookup(id: number) {
  lookups.value = lookups.value.includes(id) ? lookups.value.filter((v) => v !== id) : [...lookups.value, id]
  reset()
  issue.value = provider.value = ''
  active.value = out.value = undefined
}
function include() {
  if (addSource.value) setSources([...ids.value, addSource.value])
}
async function list() {
  const key = ++listKey
  listIssue.value = ''
  try {
    const data = await dashboards.list()
    if (key === listKey) items.value = data
  } catch (e) {
    if (key === listKey) listIssue.value = message(e)
  }
}
async function execute(p: DashboardPlan, id: number) {
  progress.value = ui('正在核对来源并计算…')
  const data = await dashboards.run(p)
  if (epoch !== id) return
  data.plan = normalize(data.plan)
  out.value = data
  active.value = normalize({ ...data.plan, charts: plots(data) })
  designer.value = editing.value = false
}
async function load() {
  const id = ++epoch
  progress.value = issue.value = ''
  designer.value = saving.value = dirty.value = false
  active.value = out.value = saved.value = undefined
  provider.value = ''
  reset()
  void list()
  if (!routeId.value) {
    lookups.value = []
    const init = String(route.query.sources || '')
      .split(',')
      .map(Number)
      .filter(Boolean)
    editing.value = true
    setSources(init.length ? init : [ws.source?.id || 0])
    if (init.length && ids.value.length !== init.length)
      issue.value = ui('部分来源尚未发布或已无权使用，请重新选择。')
    return
  }
  editing.value = false
  progress.value = ui('正在读取看板…')
  try {
    const item = await dashboards.open(routeId.value)
    if (epoch !== id) return
    saved.value = item
    lookups.value = item.plan.sources.filter((s) => s.lookup).map((s) => s.id)
    ids.value = item.plan.sources.map((s) => s.id)
    if (
      item.plan.sources.some((r) => !selected.value.some((s) => r.id === s.id && r.version === s.currentId))
    ) {
      await ws.loadSources()
      if (epoch !== id) return
    }
    active.value = normalize(item.plan)
    await execute(active.value, id)
  } catch (e) {
    if (id === epoch) issue.value = message(e)
  } finally {
    if (id === epoch) progress.value = ''
  }
}
watch(() => route.fullPath, load, { immediate: true })
onBeforeUnmount(() => {
  epoch++
  listKey++
})
async function open(which = 0) {
  if (dirty.value && !(await confirmAction(ui('当前调整尚未保存，确认离开？'), ui('离开')))) return
  if (routeId.value === which && !route.query.sources && !analysis.value) {
    await load()
    return
  }
  await router.push({ path: '/cards', query: { tab: 'smart', ...(which ? { id: String(which) } : {}) } })
}
async function design() {
  if (!model.value || !question.value.trim() || busy.value || !selected.value.length) return
  const id = ++epoch
  progress.value = ui('正在设计看板…')
  issue.value = ''
  active.value = out.value = choice.value = undefined
  provider.value = ''
  try {
    const report = await dashboards.design(
      selected.value,
      question.value.trim().replace(/[\r\n]+/g, ' '),
      model.value,
      answers.value,
    )
    if (id !== epoch) return
    if ('clarification' in report) {
      choice.value = report.clarification
      return
    }
    provider.value = report.model
    active.value = normalize(report.plan)
    const plan = active.value
    if (checked.value.some((l) => !plan.links.some((v) => v.fields.every((k, i) => l.fields[i] === k)))) {
      designer.value = true
      issue.value = ui('模型建议与先前核对的业务键不同，请复核后计算。')
      return
    }
    if (selected.value.length > 1 && !plan.links.some((l) => common(l, plan.sources))) {
      designer.value = true
      issue.value = ui('没有明确的公共字段，请核对关联方式后计算。')
      return
    }
    await execute(active.value, id)
  } catch (e) {
    if (id === epoch) issue.value = message(e)
  } finally {
    if (id === epoch) progress.value = ''
  }
}
function choose(k: string) {
  if (!choice.value) return
  answers.value = { ...answers.value, [choice.value.term]: k }
  void design()
}
function edit() {
  if (!active.value) {
    active.value = manual(selected.value)
    if (checked.value.length) active.value.links = checked.value
  }
  issue.value = ''
  designer.value = true
}
function editRequest() {
  editing.value = true
  reset()
}
function closeDesigner() {
  designer.value = false
  issue.value = ''
}
async function run(p: DashboardPlan, change = true) {
  if (busy.value) return
  const id = ++epoch
  issue.value = ''
  try {
    await execute(p, id)
    if (id === epoch && change) dirty.value = true
  } catch (e) {
    if (id !== epoch) return
    issue.value = message(e)
    if (!designer.value) {
      active.value = p
      out.value = undefined
    }
  } finally {
    if (id === epoch) progress.value = ''
  }
}
function filter(group: string, value: string) {
  if (!active.value || busy.value) return
  if (active.value.filterBy === group && active.value.filterValue === value) {
    group = ''
    value = ''
  }
  void run({ ...active.value, filterBy: group, filterValue: value })
}
function saveDialog(copy = false) {
  if (!active.value) return
  title.value = active.value.title
  clone.value = copy
  rolling.value = saved.value?.rolling || false
  saving.value = true
  issue.value = ''
}
async function save() {
  if (!active.value || busy.value) return
  const id = ++epoch
  progress.value = ui('正在复核并保存…')
  try {
    const entry = await dashboards.save(
      { ...active.value, title: title.value },
      rolling.value,
      clone.value ? undefined : saved.value,
    )
    if (id !== epoch) return
    saving.value = false
    dirty.value = false
    success(ui('已保存到我的智能看板'))
    await open(entry.id)
  } catch (e) {
    if (id === epoch) issue.value = message(e)
  } finally {
    if (id === epoch) progress.value = ''
  }
}
async function remove(entry: Entry) {
  if (!(await confirmAction(ui('移除个人看板及其关联设置？来源和指标不会变化。'), ui('移除看板')))) return
  try {
    await dashboards.remove(entry)
    if (entry.id === routeId.value) {
      dirty.value = false
      await open()
    } else await list()
  } catch (e) {
    notifyError(e)
  }
}
async function download() {
  if (!active.value || busy.value) return
  progress.value = ui('正在按导出权限重新计算…')
  try {
    await dashboards.export(active.value)
  } catch (e) {
    notifyError(e)
  } finally {
    progress.value = ''
  }
}
</script>
<template>
  <div class="page">
    <div class="title-row">
      <div class="stack tight heading">
        <div class="row wrap trail">
          <button class="link" @click="$router.push('/cards')">
            <ChevronLeft />
            {{ ui('我的看板') }}
          </button>
          <span v-if="saved" class="tag">{{ saved.rolling ? ui('滚动区间') : ui('固定区间') }}</span>
          <small v-if="dirty">{{ ui('未保存的调整') }}</small>
        </div>
        <h1 class="break">{{ panelName }}</h1>
      </div>
      <div class="actions">
        <label v-if="items.length" class="picker">
          <select
            :value="routeId"
            :disabled="busy"
            :aria-label="ui('我的智能看板')"
            @change="open(Number(($event.target as HTMLSelectElement).value))"
          >
            <option :value="0">{{ ui('我的智能看板') }} ({{ items.length }})</option>
            <option v-for="v in items" :key="v.id" :value="v.id" :disabled="v.invalid">
              {{ v.invalid ? ui('权限或定义已更改') : v.title }}
            </option>
          </select>
        </label>
        <button v-if="(saved || out) && canCreate" :disabled="busy" @click="open()">
          <Plus />
          {{ ui('新建看板') }}
        </button>
        <button v-if="routeId && !out" :disabled="busy" @click="load">
          <RefreshCw />
          {{ ui('重新加载') }}
        </button>
      </div>
    </div>
    <div v-if="listIssue" class="alert bad" role="alert">
      {{ listIssue }}
      <button @click="list">{{ ui('重试') }}</button>
    </div>
    <section v-if="editing && canCreate" class="panel pad stack">
      <div class="spread wrap">
        <h2>{{ ui('选择分析来源') }}</h2>
        <small>{{ multi ? ui('最多 4 个已发布来源，可跨数据库') : ui('仅可使用单一来源') }}</small>
      </div>
      <div v-if="!ws.live.length" class="alert">{{ ui('请先发布一份数据源，再生成报表。') }}</div>
      <div v-else class="source-grid">
        <div v-for="(s, i) in selected" :key="s.id" class="selected-source">
          <Database />
          <div class="grow">
            <b class="break">{{ s.name }}</b>
            <small>
              v{{ s.currentId }} ·
              <span>{{ s.from }}</span>
              –
              <span>{{ s.to.startsWith(s.from.slice(0, 4)) ? s.to.slice(5) : s.to }}</span>
            </small>
            <label v-if="selected.length > 1" class="check as-lookup">
              <input
                type="checkbox"
                :checked="s.lookup"
                :disabled="busy || (!s.lookup && (lookups.length >= 2 || lookups.length >= ids.length - 1))"
                :aria-label="ui('将来源 {0} 作为快照维表', i + 1)"
                @change="toggleLookup(s.id)"
              />
              {{ ui('作为快照维表') }}
            </label>
          </div>
          <button
            class="icon"
            :disabled="busy"
            :aria-label="ui('移除来源 {0}', i + 1)"
            @click="setSources(ids.filter((v) => v !== s.id))"
          >
            <X />
          </button>
        </div>
        <select
          v-if="ids.length < (multi ? 4 : 1) && unselected.length"
          v-model="addSource"
          class="add-source"
          :disabled="busy"
          :aria-label="ui('添加分析来源')"
          @change="include"
        >
          <option :value="0" disabled>{{ ui('＋ 添加分析来源') }}</option>
          <option v-for="s in unselected" :key="s.id" :value="s.id">{{ s.name }} · {{ s.kind }}</option>
        </select>
      </div>
      <small v-if="lookups.length">
        {{ ui('快照维表只提供属性，按授权部门和业务键匹配。两期共用当前快照，不按维表日期筛选。') }}
      </small>
      <div v-if="ids.length && dates.from > dates.to" role="alert" class="alert bad">
        {{ ui('各来源没有共同的日期范围，请先刷新或调整来源') }}
      </div>
      <template v-else-if="selected.length">
        <small v-if="checked.length">
          {{
            ui(
              '从关联检查带入的已发布业务键有 {0}。可在手动配置中调整。',
              checked.map((l) => l.name).join('、'),
            )
          }}
        </small>
        <div class="row wrap">
          <small>{{ ui('共同日期范围') }} {{ dates.from }} — {{ dates.to }}</small>
          <small v-if="selected.length > 1">{{ ui('各业务表先汇总，再按日期、部门和业务字段核对。') }}</small>
        </div>
        <div class="stack tight">
          <label>
            {{ ui('想看什么看板？') }}
            <textarea
              v-model="question"
              maxlength="700"
              rows="3"
              :disabled="busy"
              :placeholder="hint"
              @keydown.ctrl.enter.prevent="design"
              @keydown.meta.enter.prevent="design"
            ></textarea>
          </label>
          <button class="link suggestion" :disabled="busy" @click="question = hint">
            <ArrowUpRight />
            {{ ui('填入示例') }}
          </button>
        </div>
        <div class="spread wrap">
          <BIModelPicker
            v-if="ws.can('bi:ask:execute')"
            :key="fingerprint"
            v-model="model"
            :disabled="busy"
          />
          <div class="actions">
            <button :disabled="busy" @click="edit">
              <SlidersHorizontal />
              {{ active ? ui('复核关联') : ui('手动配置') }}
            </button>
            <button
              v-if="ws.can('bi:ask:execute')"
              class="primary"
              :disabled="busy || !model || !!choice || !question.trim()"
              @click="design"
            >
              <Sparkles />
              {{ ui('生成完整看板') }}
            </button>
          </div>
        </div>
        <MetricChoice v-if="choice" :question="choice" @choose="choose" />
      </template>
    </section>
    <div v-if="progress && !saving && !designer" role="status" class="alert">{{ progress }}</div>
    <div v-if="issue && !saving && !designer" role="alert" class="alert bad">
      {{ issue }}
      <button v-if="active && !busy" class="btn-sm" @click="edit">{{ ui('核对配置') }}</button>
      <button v-if="active?.filterBy && !busy" class="btn-sm" @click="filter('', '')">
        {{ ui('清除筛选') }}
      </button>
    </div>
    <template v-if="active && out && !editing">
      <div v-if="saved" class="tabs">
        <button :class="{ selected: !analysis }" :disabled="busy" @click="analysis && open(saved.id)">
          {{ ui('看板概览') }}
        </button>
        <button
          :class="{ selected: analysis }"
          :disabled="busy || dirty"
          @click="!analysis && router.push(insightLocation(saved.id))"
        >
          {{ ui('经营分析') }}
        </button>
        <small v-if="dirty">{{ ui('保存调整后可分析') }}</small>
      </div>
      <div v-if="saved?.rolling && !dirty" class="stack tight">
        <small class="break">
          {{ ui('数据截至 {0}', out.plan.to) }}
          <span v-if="limiting.length">· {{ ui('决定共同截止日的来源为 {0}', limiting.join(' / ')) }}</span>
        </small>
        <SourceDelays :items="out.delays" />
      </div>
      <DashboardInsights
        v-if="analysis && saved"
        :key="saved.id"
        :entry="saved"
        :sources="out.plan.sources"
        :metrics="out.result.metrics"
        :initial="String(route.query.insights)"
      />
      <template v-else>
        <div class="spread wrap">
          <small>
            {{ provider || ui('已确认的看板定义') }} · {{ ui('Rill 计算') }} · {{ dateTime(out.result.asOf) }}
          </small>
          <div class="actions">
            <button v-if="!saved" :disabled="busy" @click="editRequest">
              <PencilLine />
              {{ ui('调整需求') }}
            </button>
            <button :disabled="busy" @click="edit">
              <SlidersHorizontal />
              {{ ui('口径与关联') }}
            </button>
            <button :disabled="busy" @click="saved && !dirty ? load() : run(active, false)">
              <RefreshCw />
              {{ ui('刷新') }}
            </button>
            <button v-if="ws.can('bi:query:export')" :disabled="busy" @click="download">
              <Download />
              {{ ui('导出 Excel') }}
            </button>
            <button v-if="saved && canCreate" :disabled="busy" @click="saveDialog(true)">
              {{ ui('另存为') }}
            </button>
            <button
              v-if="saved ? ws.can('bi:card:update') : canCreate"
              class="primary"
              :disabled="busy"
              @click="saveDialog()"
            >
              <Save />
              {{ saved ? ui('保存调整') : ui('保存看板') }}
            </button>
          </div>
        </div>
        <DashboardView
          :data="out"
          :plan="active"
          :locked="busy"
          @filter="filter"
          @charts="
            (items) => {
              if (active) {
                active.charts = items
                dirty = true
              }
            }
          "
        />
      </template>
    </template>
    <section v-if="!routeId && !out && items.length" class="panel pad stack">
      <h2>{{ ui('已保存的看板') }}</h2>
      <div v-for="item in items" :key="item.id" class="spread wrap item">
        <button class="link" :disabled="busy || item.invalid" @click="open(item.id)">
          <PanelTop />
          {{ item.invalid ? ui('权限或定义已更改') : item.title }}
        </button>
        <div class="actions">
          <small v-if="!item.invalid">
            {{ ui('{0} 个来源', item.count) }} · {{ dateTime(item.updatedAt) }}
          </small>
          <button
            v-if="!item.invalid"
            class="btn-sm"
            :disabled="busy"
            @click="router.push(insightLocation(item.id))"
          >
            {{ ui('经营分析') }}
          </button>
          <button
            v-if="ws.can('bi:card:delete')"
            :disabled="busy"
            class="icon danger-text"
            :aria-label="ui('移除看板')"
            @click="remove(item)"
          >
            <Trash2 />
          </button>
        </div>
      </div>
    </section>
    <p v-else-if="!canCreate && !routeId && !items.length" class="alert">{{ ui('暂无可查看的智能看板') }}</p>
    <DashboardEditor
      v-if="designer && active"
      :sources="selected"
      :plan="active"
      :error="issue"
      :busy="busy"
      @close="closeDesigner"
      @run="run"
    />
    <Modal v-if="saving" :title="ui('保存到我的智能看板')" @close="!busy && (saving = false)">
      <form id="save-dashboard" class="stack" @submit.prevent="save">
        <label>
          {{ ui('看板名称') }}
          <input v-model.trim="title" required maxlength="60" :disabled="busy" />
        </label>
        <label class="check">
          <input v-model="rolling" type="checkbox" :disabled="busy" />
          {{ ui('滚动至所有业务表共同的最新日期') }}
        </label>
        <small>
          {{ ui('保存关联、指标、筛选和图表设置。打开时按当前权限复算。口径变化后需重新确认。') }}
        </small>
        <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
      </form>
      <template #footer>
        <button :disabled="busy" @click="saving = false">{{ ui('取消') }}</button>
        <button form="save-dashboard" class="primary" :disabled="busy || !title">
          {{ progress || ui('确认保存') }}
        </button>
      </template>
    </Modal>
  </div>
</template>
<style scoped>
.heading {
  min-width: 0;
}
.picker select {
  width: auto;
  max-width: min(300px, 78vw);
}
.trail .link {
  gap: 3px;
  font-size: 13px;
}
.source-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(246px, 100%), 1fr));
  gap: 10px;
}
.selected-source {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 12px;
  border: 1px solid var(--line);
  background: var(--faint);
  border-radius: 10px;
  min-width: 0;
}
.selected-source small {
  display: block;
  font-variant-numeric: tabular-nums;
  margin-top: 4px;
}
.selected-source b {
  display: block;
  font-size: 13px;
  text-wrap: balance;
}
.selected-source small span {
  white-space: nowrap;
}
.as-lookup {
  margin-top: 8px;
  color: var(--muted);
  font-size: 12px;
}
.selected-source > svg {
  height: 18px;
  width: 18px;
  flex-shrink: 0;
  color: var(--brand);
}
.add-source {
  border: 1px dashed var(--brand);
  color: var(--active);
  height: 100%;
  min-height: 52px;
  min-width: 0;
}
textarea {
  font: inherit;
  line-height: 1.7;
  resize: vertical;
}
button.suggestion {
  align-self: flex-start;
  text-align: left;
  white-space: normal;
  height: auto;
  line-height: 1.6;
  max-width: 100%;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.item + .item {
  border-top: 1px solid var(--line);
  padding-top: 12px;
}
.trail button {
  min-height: 22px;
}
.item button.link {
  white-space: normal;
  overflow-wrap: anywhere;
  text-align: left;
}
@media (max-width: 560px) {
  .picker,
  .picker select {
    max-width: 100%;
  }
  .source-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
