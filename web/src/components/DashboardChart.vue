<script setup lang="ts">
import { computed, ref } from 'vue'
import { ChartColumn, ChartLine, ChartPie, Table2, Maximize2, X } from '@lucide/vue'
import { ui, uiLabels } from '../i18n'
import { fmt } from '../utils'
import { palette } from '../chart'
import {
  bars,
  compareRows,
  chartOptions,
  keyName,
  common,
  type Plot,
  type Rendered,
  type Kind,
} from '../dashboards'
import TrendChart from './TrendChart.vue'
import ResultTable from './ResultTable.vue'
import Modal from './Modal.vue'
const props = defineProps<{
  data: Rendered
  plot: Plot
  used: string[]
  removable: boolean
  locked: boolean
}>()
const emit = defineEmits<{ change: [v: Plot]; filter: [group: string, value: string]; remove: [] }>()
const expanded = ref(false)
const opts = computed(() => chartOptions(props.data, props.plot))
const explanation = computed(() => {
  if (props.plot.kind === 'auto' || props.plot.kind === opts.value.rec.kind) return ui(opts.value.rec.reason)
  return props.plot.kind === opts.value.kind
    ? ui('已按看板设置展示')
    : ui('原图形不适用于当前数据，已自动调整')
})
const current = computed(() => opts.value.view)
const prior = computed(() => opts.value.previous)
const metric = computed(() => current.value.metrics.find((m) => m.key === props.plot.metric)!)
const heading = computed(() => keyName(props.data.plan, props.plot.group))
const points = computed(() => compareRows(current.value, metric.value, prior.value))
const band = computed(() => bars(current.value, metric.value.key, prior.value))
const isDay = computed(() => props.plot.group === 'day')
const canFilter = computed(
  () =>
    !isDay.value &&
    !props.locked &&
    common(props.data.plan.links[Number(props.plot.group.slice(1)) - 1], props.data.plan.sources),
)
const labels = uiLabels({ line: '折线图', bar: '条形图', donut: '环形图', table: '明细表', auto: '智能选择' })
const glyph = { line: ChartLine, bar: ChartColumn, donut: ChartPie, table: Table2 }
const slices = computed(() => {
  const total = Number(current.value.total[props.plot.metric])
  let start = 0
  return band.value.rows.map((v, i) => {
    const pct = total && v.value != null ? (v.value / total) * 100 : 0
    const seg = { ...v, pct, offset: start, color: palette[i % palette.length] }
    start += pct
    return seg
  })
})
function useKind(kind: Kind) {
  emit('change', { ...props.plot, kind })
}
function change(value: string) {
  emit('change', { group: props.plot.group, metric: value, kind: 'auto' })
}
function filter(label: string) {
  if (canFilter.value) emit('filter', props.plot.group, label)
}
</script>
<template>
  <article
    class="panel tile"
    :data-group="plot.group"
    :data-series="plot.metric"
    :aria-label="heading + ' · ' + metric.name"
  >
    <div class="spread controls wrap">
      <h3>{{ heading }}</h3>
      <div class="actions tight">
        <select
          :value="plot.metric"
          :disabled="locked"
          :aria-label="ui('{0}的图表指标', heading)"
          @change="change(($event.target as HTMLSelectElement).value)"
        >
          <option v-for="m in current.metrics" :key="m.key" :value="m.key" :disabled="used.includes(m.key)">
            {{ m.name }}
          </option>
        </select>
        <button class="icon" :title="ui('展开明细')" :aria-label="ui('展开明细')" @click="expanded = true">
          <Maximize2 />
        </button>
        <button
          v-if="removable"
          class="icon"
          :disabled="locked"
          :title="ui('移除这张图')"
          :aria-label="ui('移除这张图')"
          @click="emit('remove')"
        >
          <X />
        </button>
      </div>
    </div>
    <div class="spread wrap meta">
      <small>
        {{ metric.name }} {{ metric.unit && metric.unit !== '%' ? '（' + metric.unit + '）' : '' }}
      </small>
      <div class="row legend" v-if="(opts.kind === 'line' || opts.kind === 'bar') && prior">
        <small>
          <i />
          {{ ui('本期') }}
        </small>
        <small>
          <i class="prior" />
          {{ ui('前期') }}
        </small>
      </div>
    </div>
    <div class="stage">
      <div v-if="opts.kind === 'line'" class="line-view">
        <TrendChart :rows="points.values" :metrics="points.metrics" :height="210" />
      </div>
      <div v-else-if="opts.kind === 'donut'" class="share-view">
        <div class="ring">
          <svg viewBox="0 0 120 120" aria-hidden="true">
            <circle
              v-for="s in slices"
              :key="s.label"
              cx="60"
              cy="60"
              r="49"
              pathLength="100"
              fill="none"
              :stroke="s.color"
              stroke-width="15"
              :stroke-dasharray="s.pct + ' ' + (100 - s.pct)"
              :stroke-dashoffset="-s.offset"
              transform="rotate(-90 60 60)"
            />
          </svg>
          <div>
            <small>{{ ui('合计') }}</small>
            <strong>{{ fmt(current.total[plot.metric], metric, true) }}</strong>
          </div>
        </div>
        <div class="stack tight">
          <button
            v-for="s in slices"
            :key="s.label"
            class="slice"
            :disabled="!canFilter"
            :title="canFilter ? ui('仅查看 {0}', s.label) : s.label"
            @click="filter(s.label)"
          >
            <span class="ellipsis">
              <i :style="{ background: s.color }" />
              {{ s.label }}
            </span>
            <b>{{ s.pct.toFixed(1) }}%</b>
            <small>{{ fmt(s.value, metric) }}</small>
          </button>
        </div>
      </div>
      <div v-else-if="opts.kind === 'bar'" class="bar-view">
        <button
          v-for="r in band.rows"
          :key="r.label"
          class="band"
          :disabled="!canFilter"
          :title="canFilter ? ui('仅查看 {0}', r.label) : r.label"
          @click="filter(r.label)"
        >
          <span class="ellipsis">{{ isDay ? r.label.slice(5) : r.label }}</span>
          <span class="tracks">
            <span class="zero" :style="{ left: band.zero + '%' }"></span>
            <span class="track"><i v-if="r.value !== null" :style="band.pos(r.value)" /></span>
            <span v-if="prior" class="track">
              <i v-if="r.old !== null" class="prior" :style="band.pos(r.old)" />
            </span>
          </span>
          <span class="values">
            <b>{{ fmt(r.value, metric) }}</b>
            <small v-if="prior">{{ fmt(r.old, metric) }}</small>
          </span>
        </button>
      </div>
      <div v-else class="table-view">
        <ResultTable :data="{ ...current, metrics: [metric] }" :group-name="heading" :page-size="5" />
      </div>
    </div>
    <div class="spread tools wrap">
      <small v-if="plot.kind !== 'auto' && plot.kind !== opts.kind">{{ explanation }}</small>
      <small v-else-if="canFilter && opts.kind !== 'table'">{{ ui('点击分组联动筛选') }}</small>
      <small v-else>{{ explanation }}</small>
      <div class="row type-list" :aria-label="ui('切换图表')" role="group">
        <button
          v-for="k in ['line', 'bar', 'donut', 'table'] as const"
          :key="k"
          class="icon"
          :class="{ on: opts.kind === k }"
          :disabled="locked || !opts.allowed.includes(k)"
          :aria-label="labels[k]"
          :aria-pressed="opts.kind === k"
          :title="labels[k]"
          @click="useKind(k)"
        >
          <component :is="glyph[k]" />
        </button>
      </div>
    </div>
    <Modal v-if="expanded" wide :title="heading + ' · ' + metric.name" @close="expanded = false">
      <div class="stack">
        <p v-if="metric.note" class="break">{{ metric.note }}</p>
        <small>{{ explanation }}</small>
        <template v-for="v in prior ? [current, prior] : [current]" :key="v.plan.from">
          <h3>{{ v.plan.from }} — {{ v.plan.to }}</h3>
          <ResultTable :data="v" :group-name="heading" />
        </template>
      </div>
    </Modal>
  </article>
</template>
<style scoped>
.tile {
  display: flex;
  flex-direction: column;
  padding: 18px 20px 12px;
  min-width: 0;
  gap: 11px;
}
h3 {
  word-break: break-word;
}
.controls .actions {
  flex-wrap: nowrap;
}
.controls select {
  min-width: 0;
  max-width: 184px;
  font-size: 13px;
  min-height: 31px;
  padding: 4px 25px 4px 9px;
}
.controls button,
.type-list button {
  height: 29px;
  width: 29px;
}
.meta {
  gap: 4px;
  min-height: 20px;
}
.meta small {
  overflow-wrap: anywhere;
}
.legend i,
.slice i {
  display: inline-block;
  width: 9px;
  height: 9px;
  background: #5558e6;
  border-radius: 50%;
  margin-right: 6px;
}
.legend .prior,
.track .prior {
  background: #15b5ab;
}
.stage {
  flex: 1;
  min-height: 212px;
  min-width: 0;
  display: flex;
  align-items: center;
}
.line-view,
.bar-view,
.table-view {
  min-width: 0;
  width: 100%;
}
.bar-view {
  display: grid;
  gap: 9px;
  max-height: 236px;
  overflow: auto;
}
.slice,
.band {
  display: grid;
  text-align: left;
  background: transparent;
  box-shadow: none;
  border: 0;
  font-weight: 500;
  gap: 10px;
  padding: 6px 2px;
  font-size: 13px;
  border-radius: 6px;
  min-width: 0;
  width: 100%;
}
.band {
  grid-template-columns: minmax(50px, 23%) minmax(32px, 1fr) minmax(65px, max-content);
}
.slice:disabled,
.band:disabled {
  opacity: 1;
  cursor: default;
  color: var(--ink);
}
.slice:not(:disabled):hover,
.band:not(:disabled):hover {
  background: var(--faint);
}
.band .tracks {
  display: grid;
  gap: 4px;
  position: relative;
}
.track {
  height: 10px;
  display: block;
  position: relative;
  border-radius: 3px;
}
.track i {
  display: block;
  position: absolute;
  top: 0;
  height: 100%;
  border-radius: 3px;
  background: #5558e6;
}
.zero {
  position: absolute;
  top: -4px;
  bottom: -4px;
  width: 1px;
  background: var(--line);
}
.values {
  display: grid;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.share-view {
  width: 100%;
  display: grid;
  grid-template-columns: minmax(110px, 40%) minmax(0, 1fr);
  align-items: center;
  gap: 14px;
}
.ring {
  position: relative;
  margin: auto;
  width: 100%;
  max-width: 183px;
}
.ring > svg {
  width: 100%;
  height: auto;
  display: block;
}
.ring > div {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-direction: column;
  font-variant-numeric: tabular-nums;
}
.slice {
  grid-template-columns: minmax(0, 1fr) auto;
  row-gap: 0;
}
.slice small {
  grid-column: 1/-1;
  font-variant-numeric: tabular-nums;
  padding-left: 15px;
}
.tools {
  border-top: 1px solid var(--line);
  padding-top: 10px;
}
.tools small {
  flex: 1 1 150px;
}
.type-list {
  gap: 2px;
}
.type-list .on {
  background: var(--tint);
  color: var(--brand);
}
@media (max-width: 540px) {
  .tile {
    padding: 13px;
    gap: 8px;
  }
  .controls select {
    max-width: 143px;
  }
  .share-view {
    grid-template-columns: minmax(88px, 38%) minmax(0, 1fr);
    gap: 9px;
  }
  .ring strong {
    font-size: 12px;
  }
  .band {
    font-size: 12px;
    gap: 6px;
  }
  .controls .actions {
    max-width: 100%;
  }
}
</style>
