<script setup lang="ts">
import { ui } from '../i18n'

import { computed, ref, watch } from 'vue'
import { Download, ArrowLeftRight } from '@lucide/vue'
import type { Result, Row } from '../types'
import { fmt } from '../utils'
import { useWorkspace } from '../stores/workspace'
import { api, downloadCSV, message, notifyError } from '../api'
import Empty from './Empty.vue'
interface Matrix {
  rows: (string | null)[]
  columns: (string | null)[]
  cells: Row[string][][]
  rowTotals: Row[string][]
  columnTotals: Row[string][]
  total: Row[string]
  version: number
}
const p = defineProps<{ data: Result }>(),
  ws = useWorkspace()
const dims = computed(() => [
  ...(ws.live.find((v) => v.id === p.data.plan.sourceId)?.spec.dimensions || []),
  { name: '日期', key: 'day' },
])
const row = ref(p.data.plan.group),
  column = ref(dims.value.find((d) => d.key !== row.value)?.key || ''),
  key = ref(p.data.metrics[0].key)
const matrix = ref<Matrix>(),
  busy = ref(false),
  error = ref(''),
  download = ref(false)
const metric = computed(() => p.data.metrics.find((m) => m.key === key.value))
const request = computed(() => ({
  ...p.data.plan,
  metrics: [key.value],
  group: row.value,
  across: column.value,
  version: p.data.version,
}))
const maximum = computed(
  () =>
    Math.max(0, ...(matrix.value?.cells.flatMap((values) => values.map((v) => Math.abs(Number(v)))) || [])) ||
    1,
)
let epoch = 0
async function run() {
  const id = ++epoch
  busy.value = true
  error.value = ''
  matrix.value = undefined
  try {
    const v = await api<Matrix>('/pivot', request.value)
    if (id === epoch) matrix.value = v
  } catch (e) {
    if (id === epoch) error.value = message(e)
  } finally {
    if (id === epoch) busy.value = false
  }
}
watch(request, run, { immediate: true })
async function exportTable() {
  download.value = true
  try {
    await downloadCSV({ ...request.value, export: true }, true)
  } catch (e) {
    notifyError(e)
  } finally {
    download.value = false
  }
}
function heat(v: Row[string]) {
  if (v == null) return 'transparent'
  const c = Number(v) < 0 ? '232,112,67' : '85,88,230'
  return 'rgba(' + c + ',' + (0.035 + (0.21 * Math.abs(Number(v))) / maximum.value) + ')'
}
function swap() {
  const r = row.value
  row.value = column.value
  column.value = r
}
</script>
<template>
  <div class="stack">
    <div class="filters config">
      <label>
        {{ ui('行维度') }}
        <select v-model="row">
          <option v-for="d in dims" :key="d.key" :value="d.key" :disabled="d.key === column">
            {{ d.name }}
          </option>
        </select>
      </label>
      <button class="icon" :aria-label="ui('交换行列')" @click="swap"><ArrowLeftRight /></button>
      <label>
        {{ ui('列维度') }}
        <select v-model="column">
          <option v-for="d in dims" :key="d.key" :value="d.key" :disabled="d.key === row">
            {{ d.name }}
          </option>
        </select>
      </label>
      <label>
        {{ ui('透视指标') }}
        <select v-model="key">
          <option v-for="m in data.metrics" :key="m.key" :value="m.key">
            {{ m.name }}{{ m.unit ? '（' + m.unit + '）' : '' }}
          </option>
        </select>
      </label>
      <button
        v-if="ws.can('bi:query:export')"
        :disabled="!matrix?.rows.length || download"
        @click="exportTable"
      >
        <Download />
        {{ ui('导出透视表') }}
      </button>
    </div>
    <Empty
      v-if="busy || error || !matrix?.rows.length"
      :text="ui('当前范围没有可透视的数据')"
      :busy="busy"
      :error="error"
    />
    <template v-else>
      <div class="scroll matrix">
        <table>
          <thead>
            <tr>
              <th>
                {{ dims.find((d) => d.key === row)?.name }} / {{ dims.find((d) => d.key === column)?.name }}
              </th>
              <th v-for="(c, i) in matrix.columns" :key="i" class="right">{{ c ?? ui('未填写') }}</th>
              <th class="right">{{ ui('整体') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(r, i) in matrix.rows" :key="i">
              <td>
                <b>{{ r ?? ui('未填写') }}</b>
              </td>
              <td v-for="(v, j) in matrix.cells[i]" :key="j" class="right" :style="{ background: heat(v) }">
                {{ fmt(v, metric) }}
              </td>
              <td class="right">
                <b>{{ fmt(matrix.rowTotals[i], metric) }}</b>
              </td>
            </tr>
          </tbody>
          <tfoot>
            <tr>
              <td>{{ ui('整体') }}</td>
              <td v-for="(v, i) in matrix.columnTotals" :key="i" class="right">{{ fmt(v, metric) }}</td>
              <td class="right">{{ fmt(matrix.total, metric) }}</td>
            </tr>
          </tfoot>
        </table>
      </div>
      <small>{{ ui('各项整体值均按原始记录独立计算。色块越深，指标绝对值越大。空值以横线表示。') }}</small>
    </template>
  </div>
</template>
<style scoped>
.config {
  padding: 0 21px;
  align-items: flex-end;
}
.config label {
  min-width: 114px;
  max-width: 215px;
}
.config button:not(.icon) {
  margin-left: auto;
}
.matrix {
  max-height: 500px;
}
.matrix thead {
  position: sticky;
  top: 0;
  z-index: 2;
}
.matrix tfoot {
  position: sticky;
  bottom: 0;
}
.matrix tr > *:first-child {
  position: sticky;
  left: 0;
  background: var(--wash, #f8f9fc);
  z-index: 1;
}
.matrix tbody td {
  border-color: var(--stroke, #ffffff);
}
small {
  padding: 0 22px 18px;
}
@media (max-width: 680px) {
  .config label {
    flex: 1;
    min-width: 85px;
  }
  .filters .icon {
    flex: 0 0 25px;
  }
}
</style>
