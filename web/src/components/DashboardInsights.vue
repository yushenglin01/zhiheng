<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import { BellRing, Download, RefreshCw, Sparkles } from '@lucide/vue'
import { ui } from '../i18n'
import { message, success, ApiError } from '../api'
import type { Selection } from '../bi'
import type { Entry, SourceRef } from '../dashboards'
import type { Metric } from '../types'
import { useWorkspace } from '../stores/workspace'
import {
  defaults,
  firstMetric,
  insights,
  needsAttention,
  policyLabel,
  samePolicy,
  type Policy,
  type Analysis,
  type Monitor,
} from '../insights'
import BIModelPicker from './BIModelPicker.vue'
import MonitorRule from './MonitorRule.vue'
import MonitorEditor from './MonitorEditor.vue'
import InsightReport from './InsightReport.vue'

const props = defineProps<{ entry: Entry; sources: SourceRef[]; metrics: Metric[]; initial: string }>()
const ws = useWorkspace()
const rules = ref<Monitor[]>([])
const report = ref<Analysis>()
const policy = ref<Policy>(defaults(''))
const model = ref<Selection>()
const progress = ref('')
const issue = ref('')
const ruleError = ref('')
const editing = ref(false)
const explain = ref(false)
const main = computed(() => props.metrics.find((m) => m.key === policy.value.metric))
const rule = computed(() => rules.value.find((m) => m.policy?.metric === policy.value.metric))
const invalid = computed(() => rules.value.filter((m) => m.invalid))
const canView = computed(() => ws.can('bi:report:view'))
const canSave = computed(
  () =>
    canView.value &&
    !ruleError.value &&
    !invalid.value.length &&
    ws.can('bi:report:run') &&
    ws.can(rule.value ? 'bi:report:update' : 'bi:report:create'),
)
const locked = computed(() => !!progress.value)
let epoch = 0,
  refreshID = 0,
  alive = true,
  timer: number | undefined
async function refresh() {
  if (!canView.value) return
  const id = ++refreshID
  window.clearTimeout(timer)
  try {
    const items = await insights.list()
    if (id !== refreshID || !alive) return
    rules.value = items.filter((m) => m.dashboardId === props.entry.id)
    ws.setAttention(items.filter(needsAttention).length)
    ruleError.value = ''
    if (!document.hidden && rules.value.some((r) => r.enabled)) {
      const checking = rules.value.some(
        (r) =>
          r.enabled &&
          !r.lastError &&
          (r.running || (r.pending && (!r.nextRunAt || Date.parse(r.nextRunAt) <= Date.now()))),
      )
      timer = window.setTimeout(
        () => {
          if (alive && !document.hidden) void refresh()
        },
        checking ? 3500 : 30000,
      )
    }
  } catch (e) {
    if (id === refreshID && alive) {
      ruleError.value = message(e)
      rules.value = []
    }
  }
}
function choose(key: string) {
  const saved = rules.value.find((m) => m.policy?.metric === key)
  policy.value = { ...(saved?.policy || defaults(key)) }
  report.value = undefined
  void calculate()
}
function setExplain(show: boolean) {
  model.value = undefined
  explain.value = show
}
function reloadAnalysis() {
  void calculate()
  void refresh()
}
async function calculate(ai = false) {
  if (!ai) setExplain(false)
  if (!main.value || (ai && (!model.value || !report.value?.reviewKey))) return
  const id = ++epoch
  progress.value = ai ? ui('正在按核算证据撰写简报…') : ui('正在核对两期数据并滚动回测…')
  issue.value = ''
  try {
    const data = await insights.analyze(
      props.entry,
      props.sources,
      policy.value,
      ai ? model.value : undefined,
      ai ? report.value?.reviewKey : undefined,
    )
    if (id !== epoch || !alive) return
    report.value = data
    if (ai) setExplain(false)
    if (data.reviewChanged) {
      issue.value = ui('分析权限或证据已变化，尚未调用模型。请查看更新后的范围与证据，再确认生成简报。')
    }
  } catch (e) {
    if (id !== epoch || !alive) return
    issue.value = message(e)
    if (e instanceof ApiError && [403, 404, 409].includes(e.status)) {
      report.value = undefined
      setExplain(false)
    }
  } finally {
    if (id === epoch) progress.value = ''
  }
}
async function apply(data: Analysis, saved: boolean) {
  setExplain(false)
  editing.value = false
  policy.value = { ...data.insight.policy }
  report.value = data
  issue.value = ''
  if (saved) {
    success(ui('巡检已启用'))
    await refresh()
  }
}
async function download() {
  progress.value = ui('正在按导出权限重新计算…')
  issue.value = ''
  try {
    await insights.export(props.entry, props.sources, policy.value)
  } catch (e) {
    issue.value = message(e)
  } finally {
    progress.value = ''
  }
}
function visibilityChanged() {
  window.clearTimeout(timer)
  if (alive && !document.hidden) void refresh()
}
onMounted(async () => {
  progress.value = ui('正在读取规则…')
  await refresh()
  if (!alive) return
  document.addEventListener('visibilitychange', visibilityChanged)
  choose(firstMetric(props.metrics, rules.value, props.initial))
})
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', visibilityChanged)
  alive = false
  epoch++
  refreshID++
  window.clearTimeout(timer)
})
</script>
<template>
  <div class="stack analysis">
    <div class="spread wrap">
      <div class="row wrap tools">
        <select
          :value="policy.metric"
          :disabled="locked"
          :aria-label="ui('分析指标')"
          @change="choose(($event.target as HTMLSelectElement).value)"
        >
          <option v-for="m in metrics" :key="m.key" :value="m.key">{{ m.name }}</option>
        </select>
        <small v-if="main">{{ policyLabel(policy, main) }} · {{ ui('预测 {0} 天', policy.horizon) }}</small>
      </div>
      <div class="actions">
        <button :disabled="locked || !main" @click="editing = true">
          <BellRing />
          {{ ui('预警设置') }}
        </button>
        <button
          class="icon"
          :aria-label="ui('刷新分析')"
          :title="ui('刷新分析')"
          :disabled="locked || !main"
          @click="reloadAnalysis"
        >
          <RefreshCw />
        </button>
        <button v-if="ws.can('bi:query:export')" :disabled="locked || !report" @click="download">
          <Download />
          {{ ui('导出分析') }}
        </button>
        <button
          v-if="ws.can('bi:ask:execute')"
          class="primary"
          :disabled="locked || !report?.reviewKey"
          :aria-expanded="explain"
          @click="setExplain(!explain)"
        >
          <Sparkles />
          {{ ui('模型解读') }}
        </button>
      </div>
    </div>
    <section v-if="explain" class="panel pad stack">
      <div class="spread wrap">
        <h2>{{ ui('生成经营简报') }}</h2>
        <small>{{ ui('仅发送当前指标的汇总证据和分组名称。请确认这些信息适合发送给所选模型。') }}</small>
      </div>
      <div class="spread wrap pick">
        <BIModelPicker v-model="model" :disabled="locked" />
        <button class="primary" :disabled="locked || !model" @click="calculate(true)">
          <Sparkles />
          {{ ui('生成简报') }}
        </button>
      </div>
      <details>
        <summary>{{ ui('查看将发送的证据') }}</summary>
        <p v-for="fact in report?.insight.evidence" :key="fact.id" class="break">{{ fact.text }}</p>
        <p v-for="note in report?.insight.notes" :key="note">{{ note }}</p>
      </details>
    </section>
    <div v-if="ruleError" class="alert bad" role="alert">
      {{ ruleError }}
      <button @click="refresh">{{ ui('重试') }}</button>
    </div>
    <div v-if="issue" class="alert bad" role="alert">{{ issue }}</div>
    <div v-if="progress" class="alert" role="status">{{ progress }}</div>
    <section v-if="invalid.length" class="panel pad stack">
      <MonitorRule v-for="m in invalid" :key="m.id" :rule="m" @changed="refresh" />
    </section>
    <InsightReport v-if="report" :report="report" :entry="entry">
      <div v-if="rule" class="panel pad stack tight">
        <small v-if="!samePolicy(policy, rule.policy)" class="alert">
          {{ ui('本次试算未改变已保存的规则。以下为原规则的检查记录。') }}
        </small>
        <MonitorRule :rule="rule" in-dashboard @changed="refresh" />
      </div>
    </InsightReport>
    <MonitorEditor
      v-if="editing && main"
      :entry="entry"
      :sources="sources"
      :policy="policy"
      :metric="main"
      :rule="rule"
      :report="report"
      :allow-save="canSave"
      @close="editing = false"
      @apply="apply"
    />
  </div>
</template>
<style scoped>
.tools {
  min-width: 0;
  max-width: 100%;
}
.tools select {
  width: auto;
  min-width: 160px;
  max-width: 100%;
  font-weight: 600;
}
.pick {
  align-items: flex-end;
}
.pick > div {
  min-width: 0;
  max-width: 100%;
}
details {
  font-size: 13px;
  color: var(--muted);
}
summary {
  width: fit-content;
  cursor: pointer;
}
details p {
  margin-top: 5px;
}
</style>
