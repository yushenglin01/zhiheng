<script setup lang="ts">
import { computed, ref, watch, nextTick } from 'vue'
import { CalendarPlus, Download, Sparkles, ArrowUpRight, PenLine } from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
import { ui } from '../i18n'
import { bi, type Composition, type Selection, type Answers, type Clarification } from '../bi'
import { message, notifyError } from '../api'
import { period } from '../utils'
import BIModelPicker from './BIModelPicker.vue'
import MetricChoice from './MetricChoice.vue'
import SourceSelect from './SourceSelect.vue'
import ReportPreview from './ReportPreview.vue'
import ReportEditor from './ReportEditor.vue'
import Empty from './Empty.vue'
const ws = useWorkspace()
defineEmits<{ saved: [] }>()
const model = ref<Selection>(),
  question = ref('')
const report = ref<Composition>(),
  choice = ref<Clarification>()
const editing = ref(true)
const field = ref<HTMLTextAreaElement>()
const confirmed = computed(() =>
  Object.entries(answers.value).map(([term, key]) => {
    const s = source.value?.spec
    const item = s?.metrics.find((m) => m.key === key) || s?.dimensions?.find((d) => d.key === key)
    return term + ' = ' + (item?.name || key)
  }),
)
async function adjust() {
  editing.value = true
  answers.value = {}
  await nextTick()
  field.value?.focus()
}
const answers = ref<Answers>({}),
  busy = ref(false),
  exporting = ref(false),
  save = ref(false),
  error = ref('')
const source = computed(() => ws.source)
const example = computed(() => {
  const s = source.value
  if (!s) return ''
  const dim = s.spec.dimensions?.[0]
  const metrics = s.spec.metrics
    .slice(0, 3)
    .map((m) => m.name)
    .join('、')
  const from = period(7, s.to).from
  const compare = period(14, s.to).from >= s.from
  return ui(
    '生成 {0} 至 {1} 的{2}报表，{3}附每日趋势{4}。',
    from < s.from ? s.from : from,
    s.to,
    metrics,
    dim ? ui('按{0}拆分，', dim.name) : '',
    compare ? ui('，和前七天环比') : '',
  )
})
let epoch = 0
function clear() {
  ++epoch
  editing.value = true
  busy.value = false
  error.value = ''
  report.value = undefined
  choice.value = undefined
  answers.value = {}
  save.value = false
}
watch([() => source.value?.id, () => source.value?.currentId], () => {
  clear()
  question.value = ''
  model.value = undefined
})
watch(question, clear)
watch(model, () => {
  choice.value = undefined
  answers.value = {}
})
async function compose() {
  if (!source.value || !model.value || busy.value || !question.value.trim()) return
  const t = ++epoch
  busy.value = true
  error.value = ''
  choice.value = undefined
  report.value = undefined
  try {
    const res = await bi.compose(
      source.value,
      model.value,
      question.value.trim().replace(/[\r\n]+/g, ' '),
      answers.value,
    )
    if (t !== epoch) return
    if ('clarification' in res) choice.value = res.clarification
    else {
      report.value = res
      editing.value = false
    }
  } catch (e) {
    if (t === epoch) error.value = message(e)
  } finally {
    if (t === epoch) busy.value = false
  }
}
function choose(key: string) {
  if (!choice.value) return
  answers.value = { ...answers.value, [choice.value.term]: key }
  void compose()
}
async function download() {
  if (!report.value || exporting.value) return
  exporting.value = true
  try {
    await bi.export(report.value.title, report.value.result)
  } catch (e) {
    notifyError(e)
  } finally {
    exporting.value = false
  }
}
</script>
<template>
  <Empty v-if="!source" class="panel" :text="ui('请先发布一份数据源，再生成报表。')" />
  <div v-else class="stack">
    <form v-show="editing" class="panel pad stack compose" @submit.prevent="compose">
      <div class="spread wrap">
        <SourceSelect />
        <small>{{ ui('可用数据') }} {{ source.from }} – {{ source.to }} · v{{ source.currentId }}</small>
      </div>
      <div class="stack tight">
        <label class="brief">
          {{ ui('想看什么报表？') }}
          <textarea
            ref="field"
            v-model="question"
            rows="3"
            :disabled="busy"
            :placeholder="example"
            maxlength="700"
            required
            @keydown.ctrl.enter.prevent="compose"
            @keydown.meta.enter.prevent="compose"
          ></textarea>
        </label>
        <button type="button" class="link example" :disabled="busy" @click="question = example">
          <ArrowUpRight />
          {{ ui('填入示例') }} · {{ example }}
        </button>
      </div>
      <details>
        <summary>{{ ui('查看可用指标和维度') }}</summary>
        <div class="row wrap terms">
          <button
            v-for="m in source.spec.metrics"
            :key="m.key"
            :title="[m.note, m.aliases].filter(Boolean).join(' · ')"
            :disabled="busy"
            type="button"
            class="btn-sm"
            @click="question += m.name"
          >
            {{ m.name }}
          </button>
          <button
            v-for="d in source.spec.dimensions"
            :key="d.key"
            :title="d.aliases"
            :disabled="busy"
            type="button"
            class="btn-sm secondary"
            @click="question += d.name"
          >
            {{ d.name }}
          </button>
        </div>
      </details>
      <div class="spread wrap options">
        <BIModelPicker :key="source.id + '-' + source.currentId" v-model="model" :disabled="busy" />
        <button
          class="primary"
          :disabled="busy || !question.trim() || !model || !!choice || question.length > 700"
        >
          <Sparkles />
          {{ busy ? ui('正在生成…') : ui('生成报表') }}
        </button>
      </div>
      <small>
        {{ ui('模型只规划查询，知衡按当前权限从 Rill 取数。生成后可预览和导出，保存时再设置收件人。') }}
      </small>
      <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
      <div v-if="busy" class="alert" role="status">{{ ui('正在核对口径、日期覆盖和分组…') }}</div>
      <MetricChoice v-if="choice" :question="choice" @choose="choose" />
    </form>
    <div v-if="report && !editing" class="panel brief-summary spread wrap">
      <div class="stack tight intent">
        <small>{{ report.result.sourceName }}</small>
        <div class="break">{{ question }}</div>
        <div v-if="confirmed.length" class="row wrap">
          <span v-for="label in confirmed" :key="label" class="tag">{{ label }}</span>
        </div>
      </div>
      <button class="btn-sm" @click="adjust">
        <PenLine />
        {{ ui('调整需求') }}
      </button>
    </div>
    <section v-if="report" class="stack" aria-live="polite">
      <div class="spread wrap">
        <div class="stack tight">
          <h2 class="break">{{ report.title }}</h2>
          <small>{{ report.model }} · {{ ui('Rill 计算') }} · v{{ report.result.version }}</small>
        </div>
        <div class="actions">
          <button v-if="ws.can('bi:query:export')" :disabled="exporting" @click="download">
            <Download />
            {{ ui('导出 Excel') }}
          </button>
          <button @click="save = true" class="secondary">
            <CalendarPlus />
            {{ ui('保存为自动报表') }}
          </button>
        </div>
      </div>
      <ReportPreview :data="report.result" />
      <ReportEditor
        v-if="save"
        :initial-plan="report.result.plan"
        :initial-layout="report.result.layout"
        :initial-name="report.title"
        :version="report.result.version"
        @close="save = false"
        @saved="$emit('saved')"
      />
    </section>
  </div>
</template>
<style scoped>
.brief-summary {
  padding: 14px 20px;
  font-size: 14px;
  line-height: 1.6;
}
.intent {
  flex: 1 1 260px;
  min-width: 0;
}
.brief {
  font-size: 16px;
  font-weight: 600;
}
.brief textarea {
  font-weight: 400;
  font-size: 15px;
  line-height: 1.7;
  padding: 12px;
  resize: vertical;
  min-height: 88px;
}
.compose .example {
  white-space: normal;
  text-align: left;
  justify-content: start;
  padding: 0;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.example svg {
  flex-shrink: 0;
}
.terms {
  padding-top: 12px;
}
summary {
  cursor: pointer;
  font-size: 13px;
}
.options {
  padding-top: 14px;
  align-items: flex-end;
  border-top: 1px solid var(--line);
}
.options :deep(select) {
  max-width: 360px;
}
@media (max-width: 640px) {
  .options .primary {
    width: 100%;
  }
  .options {
    align-items: stretch;
  }
}
</style>
