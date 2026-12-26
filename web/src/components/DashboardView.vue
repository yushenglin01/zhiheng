<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  ArrowDownRight,
  ArrowUpRight,
  ChevronDown,
  Database,
  GitMerge,
  MoveRight,
  Plus,
  ScanLine,
  ShieldCheck,
  FilterX,
} from '@lucide/vue'
import { ui } from '../i18n'
import { databaseNames, type Metric } from '../types'
import { fmt, dateTime } from '../utils'
import { common, keyName, type Rendered, type Plot, type DashboardPlan } from '../dashboards'
import DashboardChart from './DashboardChart.vue'
import ResultTable from './ResultTable.vue'
const props = defineProps<{ data: Rendered; plan: DashboardPlan; locked: boolean }>()
const emit = defineEmits<{ filter: [group: string, value: string]; charts: [items: Plot[]] }>()
const detail = ref('day')
const before = ref(false)
const addGroup = ref('day')
const result = computed(() => props.data.result)
const current = computed(() => [result.value, ...(result.value.extra || [])])
const last = computed(() => result.value.previous?.[0])
watch(current, (views) => {
  const groups = views.map((v) => v.plan.group)
  if (!groups.includes(addGroup.value)) addGroup.value = 'day'
  if (!groups.includes(detail.value)) detail.value = 'day'
  if (!last.value) before.value = false
})
const view = computed(() => {
  const rows = (before.value && result.value.previous) || current.value
  return rows.find((v) => v.plan.group === detail.value) || rows[0]
})
const shared = computed(() =>
  props.plan.links.filter((l) => common(l, props.plan.sources)).map((l) => l.name),
)
const complete = computed(() => props.data.checks.every((c) => c.full))
const used = (g: string, skip = -1) =>
  props.plan.charts.filter((c, i) => c.group === g && i !== skip).map((c) => c.metric)
function change(i: number, v?: Plot) {
  const charts = props.plan.charts.slice()
  if (v) charts[i] = v
  else charts.splice(i, 1)
  emit('charts', charts)
}
const next = computed(() => result.value.metrics.find((m) => !used(addGroup.value).includes(m.key)))
function add() {
  if (next.value)
    emit('charts', [...props.plan.charts, { group: addGroup.value, metric: next.value.key, kind: 'auto' }])
}
function delta(m: Metric) {
  const v = result.value.changes?.[m.key]
  if (v == null) return ui('不可比')
  if (!Number(v)) return ui('持平')
  return (
    (Number(v) > 0 ? '+' : '−') +
    Math.abs(Number(v)).toLocaleString(undefined, { maximumFractionDigits: 6 }) +
    (m.unit === '%' ? ui(' 个百分点') : '')
  )
}
const direction = (m: Metric) => Math.sign(Number(result.value.changes?.[m.key] || 0))
const engine = (kind: Rendered['sources'][number]['kind']) => (kind === 'csv' ? 'CSV' : databaseNames[kind])
</script>
<template>
  <section class="stack board" :aria-label="plan.title">
    <details class="panel trace">
      <summary class="spread wrap">
        <span class="row wrap sources">
          <template v-for="(src, i) in data.sources" :key="src.id">
            <GitMerge v-if="i" class="join" />
            <span class="row tight source" :title="src.name">
              <Database />
              {{ engine(src.kind) }}
              <small v-if="src.lookup">{{ ui('维表') }}</small>
              <small>v{{ src.version }}</small>
            </span>
          </template>
          <template v-if="data.sources.length > 1">
            <MoveRight class="join" />
            <span class="break">{{ [ui('日期'), ui('部门'), ...shared].join(' · ') }}</span>
          </template>
        </span>
        <span class="row tight inspect" :class="{ partial: !complete }">
          <ShieldCheck />
          <template v-if="data.checks.length">
            {{ complete ? ui('关联已核对') : ui('存在未匹配项') }}
            <template v-if="!data.checks[0].hidden">
              {{ data.checks[0].matched }} / {{ data.checks[0].keys }}
            </template>
            ·
          </template>
          {{ ui('来源与口径') }}
          <ChevronDown />
        </span>
      </summary>
      <div class="stack proof">
        <div v-for="(s, i) in data.sources" :key="s.id" class="spread wrap">
          <span class="break">
            <b>{{ i + 1 }} · {{ s.name }}</b>
            · v{{ s.version }}
          </span>
          <small>{{ s.from }} — {{ s.to }} · {{ ui('快照') }} {{ dateTime(s.asOf) }}</small>
        </div>
        <div v-if="data.sources.length > 1" class="stack tight">
          <h3>{{ ui('关联字段') }}</h3>
          <small>{{ ui('业务表独立汇总后，按业务日期、授权部门和公共字段匹配。') }}</small>
          <small v-if="data.sources.some((s) => s.lookup)">
            {{ ui('快照维表只提供属性，按授权部门和业务键匹配。两期共用当前快照，不按维表日期筛选。') }}
          </small>
          <div v-for="field in plan.links" :key="field.name" class="mapping">
            <b>{{ field.name }}</b>
            <span v-for="(k, i) in field.fields" :key="i">
              {{ i + 1 }} · {{ k ? data.sources[i].fields?.[k] || k : '—' }}
            </span>
            <small v-for="(m, j) in field.labels" :key="'m' + j">
              {{ m.source }} · {{ m.from }} → {{ m.to }}
            </small>
          </div>
          <div v-for="proof in data.checks" :key="proof.from" class="proof-row">
            <b>{{ proof.from }} — {{ proof.to }}</b>
            <span v-if="proof.hidden">{{ proof.full ? ui('关联已核对') : ui('存在未匹配项') }}</span>
            <template v-else>
              <span>{{ ui('来源行数') }} {{ proof.rawRows?.join(' / ') }}</span>
              <span>{{ ui('匹配 {0} / {1} 组', proof.matched, proof.keys) }}</span>
              <span>
                {{ ui('直接关联预计 {0} 行，多对多 {1} 组', proof.direct.toLocaleString(), proof.multi) }}
              </span>
            </template>
          </div>
        </div>
        <div class="stack tight">
          <h3>{{ ui('指标口径') }}</h3>
          <div v-for="m in result.metrics" :key="m.key" class="break">
            <b>{{ m.name }}</b>
            · {{ m.note }}
          </div>
        </div>
      </div>
    </details>
    <div v-if="!complete" class="alert bad" role="status">
      {{ ui('已保留所有分组。部分键只在一侧出现，缺少的值和受影响的跨源计算已留空。') }}
    </div>
    <div class="spread wrap period">
      <div class="row wrap">
        <b>{{ ui('本期') }} {{ plan.from }} — {{ plan.to }}</b>
        <small v-if="last">{{ ui('前期') }} {{ last.plan.from }} — {{ last.plan.to }}</small>
        <button
          v-if="plan.filterBy"
          class="btn-sm secondary"
          :disabled="locked"
          @click="emit('filter', '', '')"
        >
          <FilterX />
          {{ keyName(plan, plan.filterBy) }} = {{ plan.filterValue }} · {{ ui('清除筛选') }}
        </button>
      </div>
      <small>{{ ui('可见范围') }} · {{ result.scope }}</small>
    </div>
    <div class="measures">
      <div v-for="m in result.metrics" :key="m.key" class="panel stat" :data-metric="m.key" :title="m.note">
        <div class="metric-name">
          {{ m.name }}
          <small v-if="m.unit && m.unit !== '%'">{{ m.unit }}</small>
        </div>
        <strong>{{ fmt(result.total[m.key], m) }}</strong>
        <template v-if="last">
          <span class="delta row tight" :class="direction(m) > 0 ? 'up' : direction(m) < 0 ? 'down' : ''">
            <ArrowDownRight v-if="direction(m) < 0" />
            <ArrowUpRight v-else-if="direction(m) > 0" />
            {{ delta(m) }}
          </span>
          <small>{{ ui('前期') }} {{ fmt(last.total[m.key], m) }}</small>
        </template>
      </div>
    </div>
    <div v-if="result.insights?.slice(result.metrics.length).length" class="finding row">
      <ScanLine />
      <div>
        <p v-for="s in result.insights.slice(result.metrics.length)" :key="s">{{ s }}</p>
      </div>
    </div>
    <div class="panels">
      <DashboardChart
        v-for="(chart, i) in plan.charts"
        :key="chart.group + chart.metric"
        :data="data"
        :plot="chart"
        :removable="!!used(chart.group, i).length"
        :used="used(chart.group, i)"
        :locked="locked"
        @remove="change(i)"
        @change="change(i, $event)"
        @filter="(k, v) => emit('filter', k, v)"
      />
    </div>
    <div class="spread wrap extra">
      <small>{{ ui('各图可独立切换指标与图形。保存看板后保留当前设置。') }}</small>
      <div v-if="plan.charts.length < 8" class="row">
        <select v-model="addGroup" :disabled="locked" :aria-label="ui('新增图表分组')">
          <option v-for="v in current" :key="v.plan.group" :value="v.plan.group">
            {{ keyName(plan, v.plan.group) }}
          </option>
        </select>
        <button class="btn-sm" :disabled="!next || locked" @click="add">
          <Plus />
          {{ ui('添加图表') }}
        </button>
      </div>
    </div>
    <div class="panel stack table-block">
      <div class="spread wrap">
        <h3>{{ ui('核对明细') }}</h3>
        <div class="actions tight">
          <button
            v-for="v in current"
            :key="v.plan.group"
            :class="['btn-sm', detail === v.plan.group ? 'secondary' : 'flat']"
            :aria-pressed="detail === v.plan.group"
            @click="detail = v.plan.group"
          >
            {{ keyName(plan, v.plan.group) }}
          </button>
          <select v-if="last" v-model="before" :aria-label="ui('明细期间')">
            <option :value="false">{{ ui('本期') }}</option>
            <option :value="true">{{ ui('前期') }}</option>
          </select>
        </div>
      </div>
      <ResultTable :data="view" :group-name="keyName(plan, view.plan.group)" />
    </div>
  </section>
</template>
<style scoped>
.board {
  font-variant-numeric: tabular-nums;
}
.trace {
  padding: 12px 17px;
  font-size: 13px;
}
.trace summary {
  cursor: pointer;
}
.trace summary::-webkit-details-marker {
  display: none;
}
.source {
  font-weight: 600;
  gap: 6px;
}
.trace svg,
.finding > svg {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
  color: var(--brand);
}
.trace .join {
  color: var(--muted);
  width: 14px;
}
.inspect,
.trace .inspect svg {
  color: var(--green-ink, #08796d);
  font-weight: 600;
}
.inspect.partial,
.inspect.partial svg {
  color: var(--red);
}
.proof {
  padding: 16px 0 3px;
  margin-top: 13px;
  border-top: 1px solid var(--line);
}
.proof-row,
.mapping {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 14px;
  overflow-wrap: anywhere;
}
.proof-row {
  background: var(--faint);
  padding: 10px 12px;
  border-radius: 8px;
}
.measures {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(170px, 100%), 1fr));
  gap: 12px;
}
.stat {
  min-width: 0;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 5px;
  padding: 16px;
  overflow-wrap: anywhere;
}
.metric-name {
  color: var(--muted);
  font-weight: 500;
  font-size: 13px;
}
.stat strong {
  font: 650 clamp(20px, 1.65vw, 29px)/1.35 var(--number);
  letter-spacing: -0.4px;
  max-width: 100%;
}
.delta {
  font: 600 13px var(--number);
}
.delta svg {
  height: 15px;
  width: 15px;
}
.up {
  color: var(--green-ink, #08796d);
}
.down {
  color: var(--amber-ink, #a44b15);
}
.finding {
  font-size: 13px;
  border-left: 3px solid var(--brand);
  padding: 6px 12px;
  overflow-wrap: anywhere;
  color: var(--body-ink, var(--ink));
}
.panels {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}
.panels > :last-child:nth-child(odd) {
  grid-column: 1/-1;
}
.extra select,
.table-block select {
  width: auto;
  min-width: 0;
  max-width: 160px;
  font-size: 13px;
  min-height: 32px;
  padding: 4px 24px 4px 10px;
}
.table-block {
  padding: 18px 20px;
}
@media (max-width: 1020px) {
  .panels {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 560px) {
  .measures {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
  }
  .stat {
    padding: 12px;
  }
  .stat strong {
    font-size: 19px;
  }
  .trace,
  .table-block {
    padding: 12px;
  }
  .stat:only-child {
    grid-column: 1/-1;
  }
  .period {
    font-size: 13px;
  }
  .period > .row {
    flex-direction: column;
    align-items: flex-start;
    gap: 3px;
  }
  .sources {
    gap: 8px;
  }
}
</style>
