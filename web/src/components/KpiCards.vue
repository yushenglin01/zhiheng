<script setup lang="ts">
import { ui } from '../i18n'

import { computed, useId } from 'vue'
import { ArrowDownRight, ArrowUpRight } from '@lucide/vue'
import type { Result } from '../types'
import { fmt, delta } from '../utils'
import { calendarRows, linePath, palette } from '../chart'
const p = defineProps<{ result: Result; previous?: Result }>()
const uid = useId().replaceAll(':', '')
const seriesRows = computed(() => calendarRows(p.result.rows))
const cards = computed(() =>
  p.result.metrics.map((m, i) => {
    const seq = seriesRows.value.map((r) => r[m.key])
    const values = seq.map(Number)
    const min = Math.min(...values),
      max = Math.max(...values)
    const d =
      seq.length < 2 || seq.some((v) => v == null)
        ? ''
        : linePath(
            values.map((value, i) => ({
              x: (i * 108) / (seq.length - 1),
              y: 34 - (29 * (value - min)) / (max - min || 1),
            })),
          )
    const v = p.result.total[m.key]
    return {
      m,
      value: fmt(v, m),
      delta: delta(v, p.previous?.total[m.key]),
      color: palette[i % palette.length],
      d,
    }
  }),
)
</script>
<template>
  <div class="panel kpis">
    <div v-for="(item, i) in cards" :key="item.m.key" class="kpi">
      <div class="kpi-name">
        {{ item.m.name }}
        <small v-if="item.m.unit && item.m.unit !== '%'">{{ item.m.unit }}</small>
      </div>
      <div :class="['kpi-value', { long: item.value.length > 12 }]">{{ item.value }}</div>
      <div class="spread">
        <div v-if="item.delta != null" class="kpi-delta">
          <span :class="item.delta < 0 ? 'down' : 'up'">
            <component :is="item.delta < 0 ? ArrowDownRight : ArrowUpRight" />
            {{ Math.abs(item.delta).toFixed(1) }}%
          </span>
          <small>{{ ui('较上期') }}</small>
        </div>
        <small v-else>{{ ui('暂无上期数据') }}</small>
        <svg v-if="item.d" class="spark" aria-hidden="true" viewBox="0 0 110 43" preserveAspectRatio="none">
          <defs>
            <linearGradient :id="uid + 's' + i" x1="0" x2="0" y1="0" y2="1">
              <stop :stop-color="item.color" stop-opacity=".18" />
              <stop offset="100%" :stop-color="item.color" stop-opacity="0" />
            </linearGradient>
          </defs>
          <path :d="item.d + ' L108 43 L0 43 Z'" :fill="'url(#' + uid + 's' + i + ')'" />
          <path
            :d="item.d"
            :stroke="item.color"
            fill="none"
            stroke-width="1.9"
            vector-effect="non-scaling-stroke"
            stroke-linecap="round"
          />
        </svg>
      </div>
    </div>
  </div>
</template>
<style scoped>
.kpis {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(188px, 100%), 1fr));
  overflow: hidden;
  padding: 22px 0;
}
.kpi {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
  padding: 0 clamp(16px, 1.85vw, 34px);
  position: relative;
  font-variant-numeric: tabular-nums;
}
.kpi + .kpi {
  border-left: 1px solid var(--line);
}
.kpi-name {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 6px;
  color: var(--body-ink, #555f78);
  font-size: 14px;
  font-weight: 510;
  overflow-wrap: anywhere;
}
.kpi-name small {
  font-weight: 400;
  color: var(--quiet-ink, #7c849a);
}
.kpi-value {
  font-family: var(--number);
  font-size: clamp(25px, 2vw, 32px);
  font-weight: 640;
  line-height: 1.33;
  letter-spacing: -0.03em;
  overflow-wrap: anywhere;
}
.kpi-value.long {
  font-size: 21px;
}
.kpi-delta,
.kpi-delta span {
  display: flex;
  align-items: center;
  gap: 7px;
  white-space: nowrap;
}
.kpi-delta span {
  font: 580 12px var(--number);
  padding: 4px 6px;
  border-radius: 5px;
  gap: 1px;
}
.kpi-delta svg {
  width: 14px;
  height: 14px;
  stroke-width: 2.2;
}
.up {
  color: var(--green-ink, #00875e);
  background: var(--green-wash, #e9f9f2);
}
.down {
  color: var(--red-ink, #c54155);
  background: var(--red-wash, #fff0f2);
}
.kpi .spread {
  min-height: 26px;
  align-items: center;
  gap: 8px;
}
.spark {
  width: 39%;
  max-width: 126px;
  min-width: 0;
  height: 34px;
  margin: -5px 0 -2px;
}
@media (max-width: 1170px) {
  .kpi {
    padding-inline: 17px;
  }
  .kpi-delta {
    gap: 4px;
  }
  .spark {
    width: 32%;
  }
  .kpi-value {
    font-size: 24px;
  }
}
@media (max-width: 1000px) {
  .kpis {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    row-gap: 26px;
  }
  .kpi:nth-child(odd) {
    border-left: none;
  }
  .kpi:only-child {
    grid-column: 1/-1;
  }
  .spark {
    width: 38%;
  }
}
@media (max-width: 650px) {
  .kpis {
    padding: 16px 0;
    row-gap: 24px;
  }
  .kpi {
    gap: 5px;
    padding: 0 14px;
  }
  .kpi-name {
    font-size: 12px;
  }
  .kpi-name small {
    font-size: 11px;
  }
  .kpi-value {
    font-size: clamp(18px, 5.05vw, 23px);
  }
  .kpi-value.long {
    font-size: 15px;
  }
  .spark {
    height: 22px;
    width: 42%;
    max-width: 80px;
  }
  .kpi .spread {
    min-height: 21px;
  }
  .kpi-delta small {
    display: none;
  }
  .kpi-delta span {
    font-size: 11px;
    padding: 3px 5px;
  }
  .kpi-delta svg {
    height: 13px;
    width: 13px;
  }
}
</style>
