<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useWorkspace } from '../stores/workspace'
import { fmt } from '../utils'
import { ui } from '../i18n'
import type { Metric, ReportResult } from '../types'
import QueryResult from './QueryResult.vue'
const p = defineProps<{ data: ReportResult }>()
const ws = useWorkspace()
const group = ref(0)
const prior = ref(false)
watch(
  () => p.data,
  () => {
    group.value = 0
    prior.value = false
  },
)
const current = computed(() => [p.data, ...(p.data.extra || [])])
const view = computed(() => (prior.value && p.data.previous?.[group.value]) || current.value[group.value])
const last = computed(() => p.data.previous?.[0])
function comparison(m: Metric) {
  const old = last.value?.total[m.key],
    now = p.data.total[m.key]
  if (old == null || now == null) return ui('暂无可比值')
  const value = Number(p.data.changes?.[m.key] ?? (Number(now) - Number(old)).toFixed(8))
  if (!value) return ui('与前期持平')
  const unit = m.unit === '%' ? ui('个百分点') : m.unit
  const amount = Math.abs(value).toLocaleString(undefined, { maximumFractionDigits: 8 })
  return value > 0 ? ui('较前期增加 {0} {1}', amount, unit) : ui('较前期减少 {0} {1}', amount, unit)
}
const dimension = (key: string) =>
  key === 'day'
    ? ui('每日趋势')
    : !key
      ? ui('合计')
      : ws.live.find((s) => s.id === p.data.plan.sourceId)?.spec.dimensions?.find((d) => d.key === key)
          ?.name || key
const highlights = computed(() => p.data.insights?.slice(p.data.metrics.length))
</script>
<template>
  <div class="stack">
    <div class="periods row wrap">
      <b>{{ ui('本期') }} {{ data.plan.from }} – {{ data.plan.to }}</b>
      <small v-if="last">{{ ui('前期') }} {{ last.plan.from }} – {{ last.plan.to }}</small>
      <span v-if="data.plan.filterBy" class="tag">
        {{ dimension(data.plan.filterBy) }} = {{ data.plan.filterValue }}
      </span>
    </div>
    <div class="totals">
      <article class="panel" v-for="m in data.metrics" :key="m.key">
        <span>{{ m.name }} {{ m.unit && m.unit !== '%' ? '（' + m.unit + '）' : '' }}</span>
        <strong>{{ fmt(data.total[m.key], m) }}</strong>
        <div v-if="last" class="stack tight">
          <small>{{ ui('前期') }} {{ fmt(last.total[m.key], m) }}</small>
          <span class="delta">{{ comparison(m) }}</span>
        </div>
      </article>
    </div>
    <div v-if="highlights?.length" class="summary stack tight">
      <b>{{ ui('主要变化') }}</b>
      <div v-for="v in highlights" :key="v">{{ v }}</div>
    </div>
    <details v-if="data.metrics.some((m) => m.note)">
      <summary>{{ ui('查看统计口径') }}</summary>
      <div v-for="m in data.metrics" :key="m.key" class="description">
        <b>{{ m.name }}</b>
        · {{ m.note || '—' }}
      </div>
    </details>
    <div class="spread wrap">
      <div class="actions">
        <button
          v-for="(item, i) in current"
          :key="i"
          :aria-pressed="group === i"
          class="btn-sm"
          :class="{ secondary: group === i }"
          @click="group = i"
        >
          {{ dimension(item.plan.group) }}
        </button>
      </div>
      <div v-if="last" class="pillset">
        <button :class="{ selected: !prior }" @click="prior = false">{{ ui('本期') }}</button>
        <button :class="{ selected: prior }" @click="prior = true">{{ ui('前期') }}</button>
      </div>
    </div>
    <QueryResult
      v-if="view"
      :key="group + '-' + prior"
      report
      :data="view"
      :initial-chart="view.plan.group === 'day'"
    />
  </div>
</template>
<style scoped>
.periods {
  font-size: 14px;
}
.totals {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(205px, 100%), 1fr));
  gap: 12px;
}
.totals article {
  padding: 16px 20px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
  overflow-wrap: anywhere;
  font-size: 14px;
}
.totals strong {
  font-size: clamp(22px, 2.2vw, 30px);
  font-variant-numeric: tabular-nums;
  letter-spacing: -0.02em;
}
.delta {
  font-size: 13px;
}
.summary {
  padding: 14px 18px;
  background: var(--tint);
  border-radius: 10px;
  line-height: 1.7;
  font-size: 14px;
  overflow-wrap: anywhere;
}
.summary b,
summary {
  color: var(--brand);
}
summary {
  cursor: pointer;
  font-size: 14px;
}
.description {
  padding-top: 8px;
  font-size: 14px;
}
</style>
