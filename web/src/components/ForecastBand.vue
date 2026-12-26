<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ui } from '../i18n'
import { amount, deltaUnit, type Outlook } from '../insights'
import { axisLabel, dayTicks } from '../chart'

const props = defineProps<{ outlook: Outlook; unit: string; target?: number }>()
const box = ref<HTMLElement>()
const width = ref(480)
const cursor = ref<number>()
const actual = computed(() => props.outlook.history)
const future = computed(() => props.outlook.future)
const rows = computed(() => [...actual.value, ...future.value])
const focus = computed(() => rows.value[cursor.value ?? actual.value.length] || rows.value.at(-1))
const detail = computed(() => future.value.find((v) => v.day === focus.value?.day))
const chart = computed(() => {
  const w = Math.max(220, width.value)
  const values = actual.value.map((r) => r.value).concat(future.value.flatMap((r) => [r.low, r.high]))
  if (props.target != null) values.push(props.target)
  const high = Math.max(...values),
    low = Math.min(...values)
  const pad = high === low ? Math.max(1, Math.abs(high) * 0.06) : (high - low) * 0.12
  const ceil = high + pad,
    floor = low - pad
  const ticks = [ceil, (ceil + floor) / 2, floor]
  const left = Math.max(42, ...ticks.map((v) => String(axisLabel(v)).length * 7 + 12))
  const end = w - 19,
    plot = end - left
  const x = (i: number) => left + (plot * i) / Math.max(1, rows.value.length - 1)
  const y = (v: number) => 12 + (110 * (ceil - v)) / (ceil - floor)
  const edge = actual.value.length - 1
  const point = (v: number, i: number) => x(i) + ',' + y(v)
  const anchor = point(actual.value[edge].value, edge)
  const outline = (key: 'value' | 'high' | 'low') => future.value.map((r, i) => point(r[key], i + edge + 1))
  return {
    w,
    x,
    y,
    ticks,
    left,
    end,
    plot,
    edge,
    dates: dayTicks(rows.value.length, plot),
    observed: actual.value.map((r, i) => point(r.value, i)).join(' '),
    projected: [anchor, ...outline('value')].join(' '),
    band: [anchor, ...outline('high'), ...outline('low').reverse()].join(' '),
  }
})
function move(e: PointerEvent) {
  const c = chart.value
  const n = (e.clientX - (box.value?.getBoundingClientRect().left || 0) - c.left) / c.plot
  cursor.value = Math.round(Math.min(1, Math.max(n, 0)) * (rows.value.length - 1))
}
function step(by: number) {
  cursor.value = Math.min(rows.value.length - 1, Math.max(0, (cursor.value ?? actual.value.length) + by))
}
let observer: ResizeObserver
onMounted(() => {
  observer = new ResizeObserver(([entry]) => {
    width.value = entry.contentRect.width
  })
  if (box.value) observer.observe(box.value)
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<template>
  <figure class="stack tight projection">
    <div class="spread wrap">
      <h3>{{ ui('每日走势与预测') }}</h3>
      <div class="row wrap legends">
        <small>
          <i class="solid"></i>
          {{ ui('实际') }}
        </small>
        <small v-if="future.length">
          <i class="dashed"></i>
          {{ ui('预测') }}
        </small>
        <small v-if="future.length">
          <i class="band"></i>
          {{ ui('历史误差带') }}
        </small>
        <small v-if="target != null">
          <i class="line"></i>
          {{ ui('日目标') }} {{ amount(target, unit) }}
        </small>
      </div>
    </div>
    <div ref="box" class="plot">
      <svg
        v-if="actual.length"
        :viewBox="'0 0 ' + chart.w + ' 151'"
        width="100%"
        height="151"
        tabindex="0"
        role="img"
        :aria-label="ui('使用左右方向键逐日查看')"
        @pointermove="move"
        @pointerdown="move"
        @pointerleave="cursor = undefined"
        @blur="cursor = undefined"
        @focus="cursor = chart.edge"
        @keydown.left.prevent="step(-1)"
        @keydown.right.prevent="step(1)"
        @keydown.esc="cursor = undefined"
      >
        <g v-for="v in chart.ticks" :key="v">
          <line
            :x1="chart.left"
            :x2="chart.end"
            :y1="chart.y(v)"
            :y2="chart.y(v)"
            stroke="var(--line)"
            stroke-dasharray="3 3"
          />
          <text :x="chart.left - 8" :y="chart.y(v) + 4" text-anchor="end">{{ axisLabel(v) }}</text>
        </g>
        <text v-for="j in chart.dates" :key="j" :x="chart.x(j)" y="144" text-anchor="middle">
          {{ rows[j].day.slice(5) }}
        </text>
        <polygon v-if="future.length" :points="chart.band" fill="var(--mint)" fill-opacity=".18" />
        <line
          v-if="target != null"
          :x1="chart.left"
          :x2="chart.end"
          :y1="chart.y(target)"
          :y2="chart.y(target)"
          stroke="var(--red)"
          stroke-width="1.5"
          stroke-dasharray="5 4"
        />
        <polyline
          :points="chart.observed"
          fill="none"
          stroke="var(--brand)"
          stroke-width="2.5"
          stroke-linejoin="round"
        />
        <polyline
          :points="chart.projected"
          fill="none"
          stroke="var(--mint)"
          stroke-width="2.5"
          stroke-dasharray="5 3"
        />
        <circle
          v-for="(p, j) in future"
          :key="p.day"
          :cx="chart.x(chart.edge + j + 1)"
          :cy="chart.y(p.value)"
          r="3"
          :fill="p.risk ? 'var(--red)' : 'var(--mint)'"
        />
        <circle :cx="chart.x(chart.edge)" :cy="chart.y(actual[chart.edge].value)" r="4" fill="var(--brand)" />
        <g v-if="cursor != null && rows[cursor]">
          <line
            :x1="chart.x(cursor)"
            :x2="chart.x(cursor)"
            y1="5"
            y2="126"
            stroke="var(--muted)"
            stroke-dasharray="3 3"
          />
          <circle
            :cx="chart.x(cursor)"
            :cy="chart.y(rows[cursor].value)"
            r="5"
            fill="var(--ink)"
            stroke="var(--surface,#fff)"
            stroke-width="2"
          />
        </g>
      </svg>
    </div>
    <figcaption v-if="focus" class="row wrap num" aria-live="polite">
      <small>{{ focus.day }}</small>
      <b>{{ detail ? ui('预测') : ui('实际') }} {{ amount(focus.value, unit) }}</b>
      <template v-if="detail">
        <small>
          {{ ui('{0} 次回测', detail.tests) }} · {{ ui('平均绝对误差') }}
          {{ amount(detail.mae, deltaUnit({ unit })) }}
        </small>
      </template>
    </figcaption>
    <small v-if="outlook.reason">{{ ui(outlook.reason) }}</small>
  </figure>
</template>

<style scoped>
.projection,
.plot {
  min-width: 0;
}
.legends {
  gap: 12px;
}
.legends small {
  display: flex;
  align-items: center;
  gap: 5px;
}
.legends i {
  width: 14px;
  display: inline-block;
}
.solid {
  border-top: 2px solid var(--brand);
}
.dashed {
  border-top: 2px dashed var(--mint);
}
.line {
  border-top: 2px dashed var(--red);
}
.band {
  height: 8px;
  background: var(--mint);
  opacity: 0.27;
}
svg {
  display: block;
  touch-action: pan-y;
}
svg text {
  font-size: 11px;
  fill: var(--muted);
  font-variant-numeric: tabular-nums;
}
figcaption {
  font-size: 13px;
  min-height: 22px;
}
</style>
