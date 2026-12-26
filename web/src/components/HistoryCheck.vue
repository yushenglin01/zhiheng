<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  bi,
  historyGroup,
  termMatches,
  type HistoricalCheck,
  type HistoryFile,
  type SheetPreview,
} from '../bi'
import { message } from '../api'
import { period } from '../utils'
import type { Source } from '../types'
import { ui, uiLabels } from '../i18n'
import Modal from './Modal.vue'
const p = defineProps<{ source: Source; editable: boolean }>()
const emit = defineEmits<{ close: []; alias: [key: string, label: string] }>()
const input = ref<HistoryFile>({ file: '', filename: '', sheet: 0, headerRow: 1 })
const preview = ref<SheetPreview>(),
  result = ref<HistoricalCheck>()
const error = ref(''),
  busy = ref(false)
const range = ref(period(7, p.source.to))
if (range.value.from < p.source.from) range.value.from = p.source.from
const group = ref(''),
  groupColumn = ref(0)
const mapping = ref<string[]>([])
const metrics = p.source.spec.metrics
const byKey = (key: string) => metrics.find((m) => m.key === key)
const label = (key: string) => byKey(key)?.name || key
const available = computed(() =>
  mapping.value
    .map((metric, index) => ({ metric, index }))
    .filter((c) => c.metric !== '-' && (!group.value || c.index !== groupColumn.value)),
)
const status = uiLabels({ match: '一致', difference: '有差异', ambiguous: '多个口径一致', review: '需复核' })
watch(
  [range, group, groupColumn, mapping],
  () => {
    result.value = undefined
    error.value = ''
  },
  { deep: true },
)
function canAdd(key: string, name: string) {
  const m = byKey(key)
  return (
    m &&
    p.editable &&
    name.length <= 40 &&
    !termMatches(m, name) &&
    !/[,，、;；＝=<>]/.test(name) &&
    !name.endsWith('）') &&
    !name.endsWith(')')
  )
}
async function pick(e: Event) {
  const el = e.target as HTMLInputElement
  const f = el.files?.[0]
  if (!f) return
  preview.value = undefined
  result.value = undefined
  input.value = { file: '', filename: f.name, sheet: 0, headerRow: 1 }
  error.value = ''
  if (f.size > 4 * 1024 * 1024 || !f.size || !/\.(csv|xlsx)$/i.test(f.name)) {
    error.value = ui('请上传 4 MiB 以内的 CSV 或 XLSX。')
    return
  }
  busy.value = true
  try {
    const data = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result).split(',')[1])
      reader.onerror = () => reject(new Error(ui('文件读取失败')))
      reader.readAsDataURL(f)
    })
    input.value.file = data
    await read(true)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function read(detect = false) {
  if (!Number.isInteger(input.value.headerRow) || input.value.headerRow < 1 || input.value.headerRow > 20)
    return
  busy.value = true
  error.value = ''
  result.value = undefined
  preview.value = undefined
  try {
    const data = await bi.preview(p.source, input.value, detect)
    input.value.sheet = data.sheet
    preview.value = data
    if (!data.header) return
    const cols = data.header
    const dims = p.source.spec.dimensions || []
    const lookup = (v: string) => historyGroup(dims, v)
    const idx = cols.findIndex((c) => lookup(c))
    groupColumn.value = Math.max(0, idx)
    group.value = idx >= 0 ? lookup(cols[idx]) || '' : data.count === 1 ? '' : dims[0]?.key || 'day'
    mapping.value = cols.map((_, i) => (data.sample?.some((row) => /^[¥￥+\-\d]/.test(row[i])) ? '' : '-'))
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function run() {
  if (!preview.value?.header || busy.value) return
  error.value = ''
  busy.value = true
  result.value = undefined
  try {
    result.value = await bi.reconcile(
      p.source,
      input.value,
      range.value.from,
      range.value.to,
      group.value,
      groupColumn.value,
      available.value,
    )
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('历史报表对账')" wide @close="!busy && emit('close')">
    <form id="check-history" class="stack" @submit.prevent="run">
      <div class="spread wrap">
        <h3>{{ source.name }} · v{{ source.currentId }}</h3>
        <small>{{ ui('使用已发布口径与当前可见范围') }}</small>
      </div>
      <label>
        {{ ui('历史报表文件') }}
        <input type="file" accept=".csv,.xlsx" :disabled="busy" @change="pick" />
      </label>
      <small>
        {{
          ui(
            '仅在本地读取报表并用 Rill 复算，不上传给模型。支持 UTF-8 CSV 或 XLSX，最多 4 MiB、500 组和一行合计。',
          )
        }}
      </small>
      <div class="grid" v-if="input.file">
        <label v-if="preview && preview.sheets.length > 1">
          {{ ui('工作表') }}
          <select v-model="input.sheet" :disabled="busy" @change="read()">
            <option v-for="(name, i) in preview.sheets" :key="i" :value="i">{{ name }}</option>
          </select>
        </label>
        <label>
          {{ ui('表头行号') }}
          <input
            v-model.number="input.headerRow"
            type="number"
            min="1"
            max="20"
            required
            :disabled="busy"
            @input="
              () => {
                result = undefined
                if (preview) preview.header = undefined
              }
            "
            @change="read()"
          />
        </label>
      </div>
      <div class="alert" role="alert" v-if="preview?.error">{{ preview.error }}</div>
      <template v-if="preview?.header">
        <div v-if="preview.cached" class="alert">
          {{ ui('含公式的单元格使用上次保存的计算结果，请确认文件已重新计算。') }}
        </div>
        <div class="grid">
          <label>
            {{ ui('开始日期') }}
            <input
              type="date"
              v-model="range.from"
              :min="source.from"
              :max="range.to"
              :disabled="busy"
              required
            />
          </label>
          <label>
            {{ ui('结束日期') }}
            <input
              type="date"
              v-model="range.to"
              :min="range.from"
              :max="source.to"
              :disabled="busy"
              required
            />
          </label>
          <label>
            {{ ui('Rill 分组') }}
            <select v-model="group" :disabled="busy">
              <option value="" :disabled="preview.count !== 1">{{ ui('仅合计') }}</option>
              <option value="day">{{ ui('按日') }}</option>
              <option v-for="d in source.spec.dimensions" :key="d.key" :value="d.key">{{ d.name }}</option>
            </select>
          </label>
          <label v-if="group">
            {{ ui('历史分组列') }}
            <select v-model="groupColumn" :disabled="busy">
              <option v-for="(h, i) in preview.header" :key="i" :value="i">{{ h }}</option>
            </select>
          </label>
        </div>
        <small>
          {{ ui('共 {0} 行。请核对分组和期间，自动匹配会逐行比较当前可见指标。', preview.count) }}
        </small>
        <div class="scroll">
          <table>
            <thead>
              <tr>
                <th>{{ ui('历史列') }}</th>
                <th>{{ ui('样例值') }}</th>
                <th>{{ ui('对账指标') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(h, i) in preview.header" :key="i">
                <td>{{ h }}</td>
                <td class="wrap-cell">{{ preview.sample?.[0]?.[i] || '—' }}</td>
                <td>
                  <span class="tag" v-if="group && i === groupColumn">{{ ui('分组列') }}</span>
                  <select v-else :aria-label="h + ui('对账指标')" v-model="mapping[i]" :disabled="busy">
                    <option value="-">{{ ui('忽略') }}</option>
                    <option value="">{{ ui('自动匹配') }}</option>
                    <option v-for="m in metrics" :key="m.key" :value="m.key">
                      {{ m.name }} {{ m.unit }}
                    </option>
                  </select>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
      <div v-if="result" class="stack tight" aria-live="polite">
        <h3>{{ ui('核对结果') }} · {{ ui('{0} 行', result.rows) }}</h3>
        <div v-for="(f, i) in result.findings" :key="i" class="finding">
          <div class="row wrap">
            <b>
              {{ f.header }} →
              {{ f.status === 'ambiguous' ? f.candidates.map(label).join(' / ') : label(f.best.metric) }}
            </b>
            <span class="tag" :class="{ positive: f.status === 'match' }">{{ status[f.status] }}</span>
            <span v-if="f.best.differences">{{ ui('{0} 处差异', f.best.differences) }}</span>
            <button
              v-if="f.status === 'match' && canAdd(f.best.metric, f.header)"
              class="link"
              type="button"
              @click="emit('alias', f.best.metric, f.header)"
            >
              {{ ui('作为别名加入草稿') }}
            </button>
          </div>
          <div v-for="diff in f.best.examples" :key="diff.group" class="break">
            {{ ui('{0} · 历史值 {1} · Rill {2}', diff.group, diff.expected, diff.actual) }}
          </div>
        </div>
        <small>{{ ui('数值一致仅证明本期吻合。建议再用另一期核实，尤其是多个口径相同时。') }}</small>
      </div>
    </form>
    <template #footer>
      <div v-if="error" class="alert bad" role="alert">
        {{ error }}
        <button v-if="input.file && !preview" :disabled="busy" type="button" @click="read(true)">
          {{ ui('重新读取文件') }}
        </button>
      </div>
      <button :disabled="busy" @click="emit('close')">{{ ui('关闭') }}</button>
      <button
        form="check-history"
        class="primary"
        :disabled="busy || !preview?.header || !available.length || available.length > 12"
      >
        {{ busy ? ui('读取中…') : ui('开始对账') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.finding {
  border-left: 3px solid var(--brand);
  padding: 7px 12px;
  background: var(--faint);
  font-size: 14px;
  line-height: 1.8;
}
td select {
  min-width: 145px;
}
</style>
