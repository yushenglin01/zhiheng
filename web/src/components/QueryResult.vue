<script setup lang="ts">
import { ui } from '../i18n'

import { ref, computed, watch } from 'vue'
import ReviewTask from './ReviewTask.vue'
import PinCard from './PinCard.vue'
import {
  ClipboardCheck,
  Pin,
  Download,
  CalendarPlus,
  Table2,
  ChartSpline,
  ChartBar,
  TableProperties,
} from '@lucide/vue'
import type { Result } from '../types'
import { dateTime } from '../utils'
import { downloadCSV, notifyError } from '../api'
import { useWorkspace } from '../stores/workspace'
import TrendChart from './TrendChart.vue'
import ResultTable from './ResultTable.vue'
import PivotTable from './PivotTable.vue'
import Ranking from './Ranking.vue'
const p = defineProps<{ data: Result; report?: boolean; initialChart?: boolean }>()
const emit = defineEmits<{ save: [] }>()
const ws = useWorkspace()
const group = computed(() => p.data.plan.group)
const groupName = computed(
  () =>
    ws.live.find((s) => s.id === p.data.plan.sourceId)?.spec.dimensions.find((d) => d.key === group.value)
      ?.name,
)
const review = ref(false)
const pivot = ref(false),
  pin = ref(false)
const hasPivot = computed(() => !!ws.live.find((v) => v.id === p.data.plan.sourceId)?.spec.dimensions.length)
function choose(tab: string) {
  chart.value = tab === 'chart'
  pivot.value = tab === 'pivot'
}
const active = ref(0),
  chart = ref(!!p.initialChart && !!group.value),
  busy = ref(false)
const metric = computed(() => p.data.metrics[active.value] || p.data.metrics[0])
watch(
  () => p.data,
  () => {
    active.value = 0
    pivot.value = false
    pin.value = false
    review.value = false
    chart.value = !!p.initialChart && !!group.value
  },
)
async function download() {
  busy.value = true
  try {
    await downloadCSV({ ...p.data.plan, version: p.data.version, export: true })
  } catch (e) {
    notifyError(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <section class="panel">
    <div class="panel-head">
      <div class="stack tight grow">
        <div class="row wrap tight">
          <h2>{{ data.sourceName }}</h2>
          <span class="tag positive">{{ data.scope }}</span>
          <span class="tag">v{{ data.version }}</span>
        </div>
        <small>
          {{ ui('{0} 至 {1}', data.plan.from, data.plan.to) }}
          <span v-if="data.plan.filterBy">{{ ui('· 筛选值为 {0}', data.plan.filterValue) }}</span>
          {{ ui('· 采集于 {0}', dateTime(data.asOf)) }}
        </small>
      </div>
      <div class="actions">
        <div v-if="group && data.rows.length" class="pillset">
          <button :class="{ selected: !chart && !pivot }" @click="choose('table')">
            <Table2 />
            {{ ui('表格') }}
          </button>
          <button :class="{ selected: chart }" @click="choose('chart')">
            <component :is="group === 'day' ? ChartSpline : ChartBar" />
            {{ ui('图表') }}
          </button>
          <button
            v-if="!report && hasPivot && ws.can('bi:pivot:execute')"
            :class="{ selected: pivot }"
            @click="choose('pivot')"
          >
            <TableProperties />
            {{ ui('透视') }}
          </button>
        </div>
      </div>
    </div>
    <div v-if="data.limited" class="alert">
      {{ ui('分组超过 500 条，已截断。整体值按所有匹配数据单独计算。') }}
    </div>
    <PivotTable v-if="pivot" :data="data" />
    <div v-else-if="chart && metric && data.rows.length" class="stack">
      <div class="actions inset">
        <button
          v-for="(m, i) in data.metrics"
          :key="m.key"
          :class="['btn-sm', { secondary: active === i }]"
          @click="active = i"
        >
          {{ m.name }}{{ m.unit ? '（' + m.unit + '）' : '' }}
        </button>
        <small v-if="group !== 'day'">{{ ui('按值降序，最多显示 10 组') }}</small>
      </div>
      <div v-if="group === 'day'" class="inset bottom">
        <TrendChart :metrics="[metric]" :rows="data.rows" />
      </div>
      <Ranking v-else :data="data" :metric="metric" :limit="10" />
    </div>
    <ResultTable v-else :data="data" :group-name="groupName" />
    <footer v-if="!report && !pivot" class="result-tools">
      <button
        v-if="ws.can('bi:query:export')"
        type="button"
        class="btn-sm flat"
        :disabled="busy || data.limited"
        @click="download"
      >
        <Download />
        {{ ui('导出') }}
      </button>
      <button type="button" class="btn-sm flat" v-if="ws.can('task:task:create')" @click="review = true">
        <ClipboardCheck />
        {{ ui('发起复核') }}
      </button>
      <button type="button" class="btn-sm flat" v-if="ws.can('bi:card:create')" @click="pin = true">
        <Pin />
        {{ ui('加入看板') }}
      </button>
      <button type="button" class="btn-sm secondary" v-if="ws.can('bi:report:create')" @click="emit('save')">
        <CalendarPlus />
        {{ ui('设为报表') }}
      </button>
    </footer>
    <ReviewTask v-if="review" :result="data" @close="review = false" />
    <PinCard v-if="pin" :result="data" :active="active" @close="pin = false" />
  </section>
</template>
<style scoped>
.result-tools {
  display: flex;
  gap: 5px;
  align-items: center;
  flex-wrap: wrap;
  padding: 10px 15px;
  border-top: 1px solid var(--line);
}
.result-tools .secondary {
  margin-left: auto;
}
.result-tools .flat {
  color: var(--body-ink, #535e79);
  font-weight: 500;
}
.result-tools .flat:hover {
  color: var(--brand);
}
.result-tools button {
  gap: 6px;
  font-size: 13px;
}
.result-tools svg {
  width: 15px;
  height: 15px;
}
.panel-head {
  padding-block: 16px;
}
.panel-head .stack {
  gap: 5px;
}
.panel-head h2 {
  font-size: 15px;
}
.panel:has(.result-tools) :deep(.scroll) {
  border-radius: 0;
}
@media (max-width: 600px) {
  .result-tools {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(62px, 1fr));
    gap: 3px;
    padding: 9px 7px;
  }
  .result-tools button {
    flex-direction: column;
    font-size: 11px;
    gap: 5px;
    padding: 6px 1px;
    justify-content: center;
  }
  .result-tools .secondary {
    margin-left: 0;
  }
  .panel-head .pillset button {
    padding-inline: 9px;
  }
  .panel-head .actions {
    max-width: 100%;
  }
}
.panel-head .stack {
  flex: 1 1 280px;
  overflow-wrap: anywhere;
}
.inset {
  padding: 0 20px;
}
.inset.bottom {
  padding-bottom: 20px;
}
</style>
