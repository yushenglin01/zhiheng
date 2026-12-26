<script setup lang="ts">
import { ui } from '../i18n'

import { computed, ref, onMounted, onBeforeUnmount, useId } from 'vue'
import { axisLabel, niceScale, palette, linePath, calendarRows, dayTicks } from '../chart'
import { fmt } from '../utils'
import type { Row, Metric } from '../types'
const props = withDefaults(defineProps<{ rows: Row[]; metrics: Metric[]; height?: number }>(), {
  height: 234,
})
const uid = useId().replaceAll(':', '')
const box = ref<HTMLElement>(),
  width = ref(600),
  active = ref(-1)
const seriesRows = computed(() => calendarRows(props.rows))
const chart = computed(() => {
  const left = 50,
    right = 22,
    top = 13,
    bottom = props.height - 31
  const w = Math.max(50, width.value - right - left),
    n = seriesRows.value.length
  const scale = niceScale(
    seriesRows.value
      .flatMap((r) => props.metrics.flatMap((m) => (r[m.key] == null ? [] : [Number(r[m.key])])))
      .filter(Number.isFinite),
  )
  const x = (i: number) => (n === 1 ? left + w / 2 : left + (i * w) / Math.max(n - 1, 1))
  const y = (v: number) => top + ((scale.max - v) / (scale.max - scale.min)) * (bottom - top)
  const series = props.metrics.map((m, j) => {
    const points = seriesRows.value.map((r, i) =>
      r[m.key] == null ? null : { x: x(i), y: y(Number(r[m.key])) },
    )
    const chunks: { x: number; y: number }[][] = [[]]
    for (const p of points) {
      if (p) chunks.at(-1)?.push(p)
      else if (chunks.at(-1)?.length) chunks.push([])
    }
    const segments = chunks
      .filter((arr) => arr.length)
      .map((arr) => ({
        d: linePath(arr),
        area: linePath(arr) + ' L' + arr.at(-1)!.x + ' ' + bottom + ' L' + arr[0].x + ' ' + bottom + 'Z',
        single: arr.length === 1 ? arr[0] : undefined,
      }))
    return { m, points, segments, color: palette[j % palette.length] }
  })
  const ticks = dayTicks(n, w)
  return { bottom, left, w, x, y, series, ticks, scale }
})
function move(e: PointerEvent) {
  const pos = e.clientX - (box.value?.getBoundingClientRect().left || 0)
  active.value = Math.round(
    Math.min(1, Math.max(0, (pos - chart.value.left) / chart.value.w)) * (seriesRows.value.length - 1),
  )
}
function arrow(by: number) {
  active.value = Math.max(0, Math.min(seriesRows.value.length - 1, active.value + by))
}
let ob: ResizeObserver
onMounted(() => {
  ob = new ResizeObserver(([item]) => (width.value = item.contentRect.width))
  if (box.value) ob.observe(box.value)
})
onBeforeUnmount(() => ob?.disconnect())
</script>
<template>
  <div
    ref="box"
    class="chart"
    :style="{ height: height + 'px' }"
    @pointermove="move"
    @pointerleave="active = -1"
    @pointerdown="move"
    @blur="active = -1"
    @keydown.left.prevent="arrow(-1)"
    @keydown.right.prevent="arrow(1)"
    @keydown.esc="active = -1"
    @focus="active = seriesRows.length - 1"
    tabindex="0"
    role="group"
    :aria-label="ui('趋势图，使用左右方向键按日查看')"
  >
    <svg :width="width" :height="height" aria-hidden="true">
      <defs>
        <linearGradient
          v-for="(s, j) in chart.series"
          :id="'fill' + uid + j"
          :key="s.m.key"
          x1="0"
          x2="0"
          y1="0"
          y2="1"
        >
          <stop offset="0%" :stop-color="s.color" stop-opacity=".14" />
          <stop offset="100%" :stop-color="s.color" stop-opacity="0" />
        </linearGradient>
      </defs>
      <g v-for="tick in chart.scale.ticks" :key="tick">
        <line
          :x1="chart.left"
          :x2="width - 22"
          :y1="chart.y(tick)"
          :y2="chart.y(tick)"
          stroke="var(--stroke, #e6eaf4)"
          :stroke-dasharray="tick === 0 ? undefined : '3 4'"
        />
        <text :y="chart.y(tick) + 4" :x="chart.left - 11" text-anchor="end">{{ axisLabel(tick) }}</text>
      </g>
      <text v-for="i in chart.ticks" :key="i" :x="chart.x(i)" :y="height - 6" text-anchor="middle">
        {{ String(seriesRows[i]?.day).slice(5).replace('-', '/') }}
      </text>
      <g v-for="(s, j) in chart.series" :key="s.m.key">
        <g v-for="(seg, index) in s.segments" :key="index">
          <path :d="seg.area" :fill="'url(#fill' + uid + j + ')'" />
          <path
            :d="seg.d"
            :stroke="s.color"
            stroke-width="2.6"
            fill="none"
            stroke-linejoin="round"
            stroke-linecap="round"
          />
          <circle v-if="seg.single" :cx="seg.single.x" :cy="seg.single.y" r="3" :fill="s.color" />
        </g>
      </g>
      <g v-if="!seriesRows[active] && seriesRows.length > 1">
        <template v-for="s in chart.series" :key="s.m.key">
          <circle
            v-if="s.points.at(-1)"
            :cx="s.points.at(-1)?.x"
            :cy="s.points.at(-1)?.y"
            r="4"
            :fill="s.color"
            stroke="var(--white)"
            stroke-width="1.5"
          />
        </template>
      </g>
      <g v-if="seriesRows[active]">
        <line
          :x1="chart.x(active)"
          :x2="chart.x(active)"
          y1="10"
          :y2="chart.bottom"
          stroke="var(--focus, #a9b0cf)"
          stroke-dasharray="3 4"
        />
        <template v-for="s in chart.series" :key="s.m.key">
          <circle
            v-if="s.points[active]"
            :cx="chart.x(active)"
            :cy="s.points[active]?.y"
            r="4.5"
            :fill="s.color"
            stroke="var(--white)"
            stroke-width="2"
          />
        </template>
      </g>
    </svg>
    <div
      v-if="seriesRows[active]"
      class="tip"
      :style="{
        left:
          Math.max(0, Math.min(width - 186, chart.x(active) + (chart.x(active) > width * 0.6 ? -185 : 10))) +
          'px',
      }"
      aria-live="polite"
    >
      <b>{{ seriesRows[active].day }}</b>
      <small v-if="seriesRows[active].__day">/ {{ seriesRows[active].__day }}</small>
      <div v-for="s in chart.series" :key="s.m.key" class="spread">
        <span>
          <i class="dot" :style="{ color: s.color }" />
          {{ s.m.name }}
        </span>
        <b>{{ fmt(seriesRows[active][s.m.key], s.m) }}</b>
      </div>
    </div>
  </div>
</template>
<style scoped>
.chart {
  position: relative;
  min-width: 0;
  width: 100%;
  overflow: hidden;
  outline-offset: 4px;
  font-variant-numeric: tabular-nums;
}
.chart > svg {
  display: block;
  max-width: 100%;
  cursor: crosshair;
}
text {
  font: 11px var(--number);
  fill: var(--quiet-ink, #76829c);
}
.tip {
  position: absolute;
  top: 6px;
  pointer-events: none;
  z-index: 1;
  background: var(--surface, #fff);
  border: 1px solid var(--line);
  box-shadow: var(--popover-shadow);
  padding: 10px 12px;
  border-radius: 9px;
  font-size: 12px;
  min-width: 164px;
}
.tip > .spread {
  margin-top: 6px;
}
</style>
