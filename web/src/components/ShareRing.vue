<script setup lang="ts">
import { ui } from '../i18n'

import { ref, computed, watch } from 'vue'
import { distribution } from '../distribution'
import { fmt } from '../utils'
import type { Metric, Result } from '../types'
const props = defineProps<{ data: Result; metric: Metric }>()
const parts = computed(() => distribution(props.data, props.metric))
const focus = ref(-1)
const current = computed(() => parts.value?.[focus.value])
watch(parts, () => (focus.value = -1))
const summary = computed(() => current.value || parts.value?.[0])
const rate = (n: number) => (n > 0 && n < 0.05 ? '<0.1%' : n.toFixed(1) + '%')
</script>
<template>
  <div v-if="parts && summary" class="share">
    <div class="distribution">
      <div class="ring" @pointerleave="focus = -1">
        <svg viewBox="0 0 200 200" role="img" :aria-label="metric.name + ui('占比')">
          <g transform="rotate(-90 100 100)">
            <circle
              v-for="(p, i) in parts"
              :key="i"
              pathLength="100"
              cx="100"
              cy="100"
              r="80"
              fill="none"
              :stroke="p.color"
              :stroke-width="i === focus ? 25 : 21"
              :opacity="focus < 0 || i === focus ? 1 : 0.4"
              :stroke-dasharray="p.length + ' ' + (100 - p.length)"
              :stroke-dashoffset="-p.offset"
              @pointerenter="focus = i"
            />
          </g>
        </svg>
        <div class="center">
          <span class="ellipsis">{{ current?.label || metric.name }}</span>
          <strong>{{ current ? rate(current.percent) : fmt(data.total[metric.key], metric, true) }}</strong>
        </div>
      </div>
      <div class="labels" @pointerleave="focus = -1" @focusout="focus = -1">
        <button
          v-for="(p, i) in parts"
          :key="i"
          class="rank-row"
          type="button"
          :title="p.label + ' · ' + fmt(p.value, metric)"
          :class="{ highlight: i === focus }"
          @focus="focus = i"
          @pointerenter="focus = i"
          @click="focus = i"
          @keydown.esc="focus = -1"
        >
          <i :style="{ background: p.color }"></i>
          <span class="ellipsis">{{ p.label }}</span>
          <b>{{ rate(p.percent) }}</b>
        </button>
      </div>
    </div>
    <div class="stat">
      <span>{{ current ? ui('当前选择') : ui('占比最高') }}</span>
      <b class="ellipsis" :title="summary.label">{{ summary.label }}</b>
      <strong>
        {{ fmt(summary.value, metric) }}
        <small v-if="metric.unit && metric.unit !== '%'">{{ metric.unit }}</small>
      </strong>
    </div>
  </div>
</template>
<style scoped>
.share {
  display: flex;
  flex-direction: column;
  flex: 1;
  padding: 0 22px 20px;
  gap: 10px;
  container-type: inline-size;
}
.distribution {
  display: flex;
  align-items: center;
  gap: 5%;
  flex: 1;
  min-height: 180px;
}
.ring {
  position: relative;
  width: 49%;
  max-width: 228px;
  flex: none;
  aspect-ratio: 1;
  margin-left: -2%;
}
.ring svg {
  display: block;
  width: 100%;
  height: 100%;
}
.ring circle {
  transition:
    opacity 0.18s,
    stroke-width 0.15s;
}
.center {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  pointer-events: none;
}
.center span {
  color: var(--muted);
  font-size: 12px;
  max-width: 62%;
}
.center strong {
  font: 650 clamp(14px, 5.2cqi, 22px) var(--number);
  letter-spacing: -0.04em;
  max-width: 63%;
  overflow-wrap: anywhere;
  text-align: center;
}
.labels {
  min-width: 0;
  flex: 1;
  display: grid;
  gap: 4px;
}
.labels button.rank-row {
  justify-content: start;
  min-height: 32px;
  gap: 9px;
  padding: 4px;
  font-size: 13px;
  color: var(--body-ink, #47516b);
  border: 0;
  min-width: 0;
  font-weight: 450;
  font-variant-numeric: tabular-nums;
  border-radius: 6px;
}
.rank-row.highlight,
.labels .rank-row:hover:not(:disabled) {
  background: var(--lavender, #f3f5fc);
}
.rank-row i {
  height: 9px;
  width: 9px;
  border-radius: 3px;
  flex: none;
}
.rank-row b {
  margin-left: auto;
  font: 580 13px var(--number);
  color: var(--ink);
}
.stat {
  display: flex;
  align-items: center;
  gap: 10px;
  color: var(--muted);
  padding: 12px 14px;
  background: var(--faint);
  border-radius: 9px;
  font-size: 12px;
}
.stat span,
.stat strong {
  flex: none;
}
.stat b {
  color: var(--body-ink, #4a5268);
  font-size: 13px;
  font-weight: 530;
}
.stat strong {
  margin-left: auto;
  color: var(--ink);
  font: 600 14px var(--number);
}
@container (max-width:330px) {
  .distribution {
    gap: 2%;
  }
  .labels button.rank-row {
    font-size: 12px;
    gap: 6px;
  }
  .rank-row b {
    font-size: 12px;
  }
  .ring {
    width: 48%;
  }
  .stat {
    padding: 10px;
  }
  .stat strong {
    font-size: 13px;
  }
  .center span {
    font-size: 11px;
  }
}
@container (max-width:265px) {
  .distribution {
    flex-direction: column;
    gap: 5px;
  }
  .labels {
    width: 100%;
  }
  .ring {
    width: 150px;
  }
  .center strong {
    font-size: 15px;
  }
  .stat span {
    display: none;
  }
}
@media (max-width: 680px) {
  .share {
    padding: 0 16px 14px;
  }
}
</style>
