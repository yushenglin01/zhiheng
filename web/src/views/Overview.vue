<script setup lang="ts">
import { ui } from '../i18n'

import { ref, computed, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  Sparkles,
  ArrowUpRight,
  RefreshCw,
  ArrowRight,
  CalendarDays,
  ChevronDown,
  ShieldCheck,
} from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
import OperationsExport from './ai/OperationsExport.vue'
import { api, message } from '../api'
import { period, dayISO, offset, blankPlan, dateTime, questionPeriod } from '../utils'
import type { Result } from '../types'
import Modal from '../components/Modal.vue'
import { distribution } from '../distribution'
import ShareRing from '../components/ShareRing.vue'
import { palette } from '../chart'
import SourceSelect from '../components/SourceSelect.vue'
import KpiCards from '../components/KpiCards.vue'
import TrendChart from '../components/TrendChart.vue'
import Ranking from '../components/Ranking.vue'
import ResultTable from '../components/ResultTable.vue'
import Empty from '../components/Empty.vue'

const ws = useWorkspace(),
  router = useRouter()
const days = ref(14),
  busy = ref(false),
  error = ref(''),
  query = ref(''),
  choice = ref(0),
  rankKey = ref(''),
  group = ref(''),
  askOpen = ref(false)
const trend = ref<Result>(),
  previous = ref<Result>(),
  grouped = ref<Result>()
const range = computed(() => period(days.value, ws.source?.to || dayISO(-1)))
const dimension = computed(
  () => ws.source?.spec.dimensions.find((d) => d.key === group.value) || ws.source?.spec.dimensions[0],
)
const groups = computed(() => {
  const metrics = trend.value?.metrics || []
  const pairs = metrics.filter((m) => m.unit === metrics[0]?.unit && m.unit).slice(0, 2)
  return [...(pairs.length > 1 ? [pairs] : []), ...metrics.map((m) => [m])]
})
const series = computed(() => groups.value[choice.value] || groups.value[0] || [])
const metric = computed(
  () => grouped.value?.metrics.find((m) => m.key === rankKey.value) || grouped.value?.metrics[0],
)
const share = computed(() => grouped.value && metric.value && distribution(grouped.value, metric.value))
const example = computed(() =>
  ws.source
    ? questionPeriod(7, ws.source.to) +
      (dimension.value ? '各' + dimension.value.name : '') +
      '的' +
      ws.source.spec.metrics[0].name +
      '是多少？'
    : '',
)
let token = 0
async function run(force = false) {
  const id = ++token
  busy.value = true
  error.value = ''
  try {
    if (force) await ws.loadSources()
    const s = ws.source
    if (id !== token || !s) return
    const p = {
      ...blankPlan(),
      ...range.value,
      sourceId: s.id,
      metrics: s.spec.metrics.slice(0, 4).map((m) => m.key),
      version: s.currentId,
    }
    const dim = dimension.value
    const prev = period(days.value, offset(p.from, -1))
    const result = await Promise.all([
      api<Result>('/query', { ...p, group: 'day' }),
      prev.from >= s.from ? api<Result>('/query', { ...p, ...prev }) : undefined,
      dim ? api<Result>('/query', { ...p, group: dim.key }) : undefined,
    ])
    if (id !== token) return
    ;[trend.value, previous.value, grouped.value] = result
  } catch (e) {
    if (id === token) error.value = message(e)
  } finally {
    if (id === token) busy.value = false
  }
}
watch(
  [() => ws.source?.currentId, days, group],
  ([s], [prior]) => {
    if (s !== prior) {
      rankKey.value = ''
      group.value = ''
      askOpen.value = false
      query.value = ''
      choice.value = 0
      trend.value = undefined
      grouped.value = undefined
      previous.value = undefined
    }
    void run()
  },
  { immediate: true },
)
function ask(suggestion?: string) {
  ws.question = suggestion || query.value.trim() || example.value
  askOpen.value = false
  router.push('/ask')
}
</script>
<template>
  <div class="page overview">
    <div class="title-row">
      <div class="intro">
        <h1>{{ ui('经营概览') }}</h1>
        <p v-if="ws.source" class="row tight wrap scope">
          <ShieldCheck />
          {{ ws.scopeLabel }}
          <span></span>
          {{ ui('数据截至 {0}', range.to) }}
        </p>
      </div>
      <div v-if="ws.source" class="actions">
        <SourceSelect />
        <label class="compact-select time">
          <CalendarDays />
          <select v-model.number="days" :aria-label="ui('统计周期')">
            <option v-for="n in [7, 14, 30, 60, 90]" :key="n" :value="n">{{ ui('近 {0} 天', n) }}</option>
          </select>
          <ChevronDown />
        </label>
        <button
          class="icon refresh"
          :title="ui('重新查询')"
          :aria-label="ui('重新查询')"
          :disabled="busy"
          @click="run(true)"
        >
          <RefreshCw :class="{ spin: busy }" />
        </button>
        <OperationsExport compact />
        <button v-if="ws.can('bi:ask:execute')" class="primary start-ask" @click="askOpen = true">
          <Sparkles />
          {{ ui('智能问数') }}
        </button>
      </div>
    </div>
    <div v-if="!ws.source || error || !trend" class="panel">
      <Empty :error="error" :busy="busy">
        <button v-if="error" @click="run(true)">{{ ui('刷新并重试') }}</button>
        <RouterLink
          v-else-if="ws.can('data:source:view') && !ws.publishing && !busy"
          to="/sources"
          class="btn primary"
        >
          {{ ui('管理数据源') }}
        </RouterLink>
      </Empty>
    </div>
    <div v-else class="stack deck" :aria-busy="busy">
      <KpiCards :result="trend" :previous="previous" />
      <div :class="['board', { single: !dimension }]">
        <section class="panel trend">
          <div class="panel-head">
            <h2>{{ ui('指标趋势') }}</h2>
            <label class="select-chart">
              <select v-model.number="choice" :aria-label="ui('趋势指标')">
                <option v-for="(ms, i) in groups" :key="i" :value="i">
                  {{ ms.map((m) => m.name).join(' / ') }}
                </option>
              </select>
              <ChevronDown />
            </label>
          </div>
          <div class="legend row wrap">
            <span v-for="(m, i) in series" :key="m.key">
              <i :style="{ background: palette[i] }" />
              {{ m.name }}{{ m.unit ? '（' + m.unit + '）' : '' }}
            </span>
          </div>
          <TrendChart v-if="trend.rows.length" :rows="trend.rows" :metrics="series" :height="226" />
          <Empty v-else :text="ui('该时段没有可见的数据')" />
        </section>
        <section v-if="grouped && dimension && metric" class="panel ranks">
          <div class="panel-head">
            <h2>{{ dimension.name }}{{ share ? ui('占比') : ui('排行') }}</h2>
            <label class="select-chart">
              <select v-model="rankKey" :aria-label="ui('排名指标')">
                <option v-for="(m, i) in grouped.metrics" :key="m.key" :value="i ? m.key : ''">
                  {{ m.name }}
                </option>
              </select>
              <ChevronDown />
            </label>
          </div>
          <ShareRing v-if="share" :data="grouped" :metric="metric" />
          <Ranking v-else :data="grouped" :metric="metric" />
        </section>
      </div>
      <section class="panel detail">
        <div class="panel-head">
          <div class="row wrap">
            <h2>{{ ui('数据明细') }}</h2>
            <div
              v-if="ws.source.spec.dimensions.length > 1 && ws.source.spec.dimensions.length <= 4"
              class="by"
            >
              <button
                v-for="d in ws.source.spec.dimensions"
                :key="d.key"
                :aria-pressed="d.key === dimension?.key"
                :disabled="busy"
                @click="group = d.key"
              >
                {{ ui('按{0}', d.name) }}
              </button>
            </div>
            <select
              v-else-if="ws.source.spec.dimensions.length > 4"
              v-model="group"
              :aria-label="ui('明细维度')"
              :disabled="busy"
            >
              <option v-for="(d, i) in ws.source.spec.dimensions" :key="d.key" :value="i ? d.key : ''">
                {{ ui('按{0}', d.name) }}
              </option>
            </select>
          </div>
          <RouterLink to="/explore" class="row go">
            {{ ui('数据探索') }}
            <ArrowRight />
          </RouterLink>
        </div>
        <ResultTable :data="grouped || trend" :group-name="dimension?.name" :page-size="10" :colors="share" />
      </section>
      <small class="footnote">
        {{
          ui(
            '{0} 至 {1} · 快照采集于 {2}（北京时间） · v{3}',
            trend.plan.from,
            trend.plan.to,
            dateTime(trend.asOf),
            trend.version,
          )
        }}
      </small>
    </div>
    <Modal v-if="askOpen && ws.source" :title="ui('智能问数')" @close="askOpen = false">
      <form class="stack" @submit.prevent="ask()">
        <label for="ask-box">
          {{ ws.source.name }} · {{ ws.scopeLabel }}
          <input
            id="ask-box"
            v-model="query"
            maxlength="500"
            autocomplete="off"
            :placeholder="example"
            autofocus
          />
        </label>
        <div class="ask-example">
          <small>{{ ui('可以这样问') }}</small>
          <button type="button" class="flat" @click="ask(example)">
            <Sparkles />
            {{ example }}
          </button>
        </div>
        <button class="primary" :aria-label="ui('发送问题')">
          {{ ui('发送问题') }}
          <ArrowUpRight />
        </button>
      </form>
    </Modal>
  </div>
</template>
<style scoped>
.scope svg {
  width: 14px;
  height: 14px;
}
.scope span {
  height: 3px;
  width: 3px;
  background: #a2abc1;
  border-radius: 50%;
  margin: 0 4px;
}
.refresh {
  border: 1px solid var(--stroke, #dfe3ed);
  background: var(--surface, #fff);
  width: 36px;
  height: 36px;
  color: var(--body-ink, #5c6580);
}
.refresh svg.lucide {
  width: 16px;
}
.start-ask {
  margin-left: 4px;
}
.start-ask svg {
  width: 16px;
}
.ask-example button {
  margin-top: 5px;
  width: 100%;
  color: var(--brand);
  white-space: normal;
  text-align: left;
  background: var(--faint);
}
.deck {
  gap: 19px;
  transition: opacity 0.2s;
}
.deck[aria-busy='true'] {
  opacity: 0.68;
}
.board {
  display: grid;
  gap: 19px;
  grid-template-columns: minmax(0, 1.66fr) minmax(360px, 1fr);
}
.board.single {
  grid-template-columns: minmax(0, 1fr);
}
.trend {
  padding: 0 17px 18px;
}
.trend .panel-head {
  padding: 19px 6px 11px;
}
.legend {
  padding: 0 7px 11px;
  color: var(--body-ink, #59647d);
  gap: 20px;
  font-size: 12px;
}
.legend span {
  display: flex;
  align-items: center;
  gap: 7px;
}
.legend i {
  width: 14px;
  height: 3px;
  border-radius: 6px;
}
.select-chart {
  position: relative;
  display: flex;
  max-width: 65%;
}
.select-chart select {
  border: 1px solid var(--line);
  appearance: none;
  border-radius: 7px;
  padding: 5px 28px 5px 11px;
  font-size: 12px;
  min-height: 31px;
  color: var(--body-ink, #4d5670);
  font-weight: 480;
}
.select-chart svg {
  position: absolute;
  right: 8px;
  top: calc(50% - 7px);
  height: 14px;
  width: 14px;
  color: var(--muted);
  pointer-events: none;
}
.ranks {
  display: flex;
  flex-direction: column;
}
.ranks .panel-head {
  padding-bottom: 10px;
}
.ranks :deep(.rank) {
  padding-top: 12px;
}
.detail .panel-head {
  gap: 12px;
  padding-block: 17px;
}
.detail .panel-head > .row:first-child {
  gap: 20px;
  flex: 1;
}
.by {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
}
.by button {
  min-height: 28px;
  padding: 5px 10px;
  font-size: 13px;
  color: var(--muted);
  border: 0;
  background: transparent;
  border-radius: 6px;
  white-space: normal;
  overflow-wrap: anywhere;
}
.by button[aria-pressed='true'] {
  background: var(--tint);
  color: var(--brand);
  font-weight: 600;
}
.by button:hover {
  color: var(--brand);
}
.by button:disabled {
  opacity: 1;
}
.detail select {
  max-width: 155px;
}
.go {
  color: var(--brand);
  gap: 6px;
  font-size: 13px;
  font-weight: 510;
}
.go svg {
  width: 14px;
}
.footnote {
  font-variant-numeric: tabular-nums;
}
@media (max-width: 1180px) {
  .board,
  .deck {
    gap: 15px;
  }
  .board {
    grid-template-columns: minmax(0, 1.46fr) minmax(315px, 1fr);
  }
  .trend {
    padding-inline: 12px;
  }
}
@media (max-width: 820px) {
  .board {
    grid-template-columns: minmax(0, 1fr);
  }
}
@media (max-width: 680px) {
  .title-row {
    position: relative;
  }
  .actions {
    gap: 7px;
  }
  .start-ask {
    position: absolute;
    right: 0;
    top: 3px;
    min-height: 34px;
    font-size: 13px;
    padding: 6px 10px;
  }
  .title-row .compact-select:first-child {
    flex: 1.5;
  }
  .title-row .compact-select select {
    padding: 6px 24px 6px 29px;
  }
  .compact-select > svg {
    left: 8px;
  }
  .compact-select > svg:last-child {
    left: auto;
    right: 6px;
  }
  .trend {
    padding: 0 11px 13px;
  }
  .trend .panel-head {
    padding: 14px 4px 10px;
  }
  .legend {
    gap: 10px;
    padding-inline: 4px;
  }
  .detail .panel-head > .row:first-child {
    gap: 9px;
    display: contents;
  }
  .detail .panel-head {
    gap: 8px;
    padding: 15px;
  }
  .by {
    order: 3;
    width: 100%;
  }
  .scope {
    font-size: 12px;
  }
}
@media (max-width: 370px) {
  .title-row .start-ask {
    font-size: 12px;
  }
  .time {
    flex: 1.2;
  }
  .title-row .time select {
    padding-left: 9px;
  }
  .time > svg:first-child {
    display: none;
  }
}
</style>
