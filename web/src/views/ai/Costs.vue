<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, onMounted } from 'vue'
import { Download } from '@lucide/vue'
import Modal from '../../components/Modal.vue'
import Empty from '../../components/Empty.vue'
import { api, message, saveDownload } from '../../api'
import { dayISO } from '../../utils'
type Cost = {
  service: string
  day: string
  model: string
  protocol: string
  calls: number
  input: number
  output: number
  amount: string
  billed: number
  failed: number
}
const emit = defineEmits<{ close: [] }>()
const from = ref(dayISO(-29)),
  to = ref(dayISO()),
  service = ref(''),
  error = ref(''),
  busy = ref(false),
  data = ref<{ from: string; to: string; items: Cost[] }>()
const rows = computed(
  () => data.value?.items.filter((r) => !service.value || service.value === r.service) || [],
)
const options = computed(() => Array.from(new Set(data.value?.items.map((r) => r.service))).sort())
const totals = computed(() =>
  rows.value.reduce(
    (a, v) => ({
      amount: a.amount + BigInt(v.amount.replace('.', '')),
      calls: a.calls + v.calls,
      billed: a.billed + v.billed,
      failed: a.failed + v.failed,
    }),
    { amount: 0n, calls: 0, billed: 0, failed: 0 },
  ),
)
const total = computed(() => {
  const s = totals.value.amount.toString().padStart(9, '0')
  return s.slice(0, -8) + '.' + s.slice(-8)
})
async function load() {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try {
    data.value = await api('/ai/costs?from=' + from.value + '&to=' + to.value)
    service.value = ''
  } catch (e) {
    error.value = message(e)
    data.value = undefined
  } finally {
    busy.value = false
  }
}
function download() {
  if (!data.value) return
  const field = (v: unknown) => {
    let s = String(v)
    if (/^[\s=+@-]/.test(s)) s = "'" + s
    return '"' + s.replaceAll('"', '""') + '"'
  }
  const text = [
    ['日期', '服务', '模型', '协议', '请求', '失败', '输入', '输出', '已核算', '无法核算', '金额（元）'],
    ...rows.value.map((v) => [
      v.day,
      v.service,
      v.model,
      v.protocol,
      v.calls,
      v.failed,
      v.input,
      v.output,
      v.billed,
      v.calls - v.billed,
      v.billed ? v.amount : '',
    ]),
  ]
    .map((row) => row.map(field).join(','))
    .join('\r\n')
  saveDownload(
    new Blob(['\uFEFF' + text], { type: 'text/csv;charset=utf-8' }),
    '模型成本-' + data.value.from + '-' + data.value.to + '.csv',
  )
}
onMounted(load)
</script>
<template>
  <Modal wide :title="ui('模型成本报表')" @close="emit('close')">
    <div class="stack">
      <form class="row wrap filters" @submit.prevent="load">
        <label>
          {{ ui('起始日期') }}
          <input type="date" v-model="from" required :max="to" />
        </label>
        <label>
          {{ ui('结束日期') }}
          <input type="date" v-model="to" required :min="from" :max="dayISO()" />
        </label>
        <label>
          {{ ui('内网服务') }}
          <select v-model="service">
            <option value="">{{ ui('所有可见服务') }}</option>
            <option v-for="s in options" :key="s">{{ s }}</option>
          </select>
        </label>
        <button class="primary" :disabled="busy">{{ ui('查询') }}</button>
      </form>
      <Empty v-if="busy || error || !data" :busy="busy" :error="error" />
      <template v-else>
        <div class="sys-box pad row wrap">
          <div class="stack tight grow">
            <small>{{ ui('已核算人民币 · {0} 至 {1}', data.from, data.to) }}</small>
            <b class="amount">{{ totals.billed ? '¥' + total : '—' }}</b>
          </div>
          <span>{{ ui('{0} 次调用', totals.calls) }}</span>
          <span>{{ ui('{0} 次异常', totals.failed) }}</span>
          <span class="tag" :class="{ warn: totals.billed !== totals.calls }">
            {{ ui('{0} 次无法核算', totals.calls - totals.billed) }}
          </span>
        </div>
        <div class="scroll" v-if="rows.length">
          <table>
            <thead>
              <tr>
                <th>{{ ui('日期') }}</th>
                <th>{{ ui('服务 / 模型') }}</th>
                <th>{{ ui('请求 / 异常') }}</th>
                <th>{{ ui('输入 / 输出') }}</th>
                <th>{{ ui('已核算') }}</th>
                <th>{{ ui('金额（元）') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(v, i) in rows" :key="i">
                <td>{{ v.day }}</td>
                <td>
                  {{ v.service }}
                  <small class="sys-code">{{ v.model || ui('历史记录') }}</small>
                </td>
                <td>{{ v.calls }} / {{ v.failed }}</td>
                <td>{{ v.input }} / {{ v.output }}</td>
                <td>{{ v.billed }} / {{ v.calls }}</td>
                <td>{{ v.billed ? v.amount : '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <Empty v-else :text="ui('这段时间没有可见的模型调用')" />
        <small>
          {{
            ui(
              '按北京时间和调用时的内部单价估算。输入、输出用量或单价缺失时，整次请求不计入金额。输入和输出列只统计已返回的 Token 数。',
            )
          }}
        </small>
      </template>
    </div>
    <template #footer>
      <button @click="emit('close')">{{ ui('关闭') }}</button>
      <button class="primary" :disabled="!rows.length || busy" @click="download">
        <Download />
        {{ ui('导出成本明细') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.filters {
  align-items: end;
}
.filters label {
  flex: 1;
  min-width: 140px;
}
.amount {
  font-size: 23px;
  color: var(--brand);
  font-variant-numeric: tabular-nums;
}
</style>
