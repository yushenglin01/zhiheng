<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  ArrowLeft,
  Waypoints,
  RefreshCw,
  Check,
  ShieldCheck,
  CircleStop,
  FileText,
  Sheet,
  Presentation,
  FileCheck,
  Clock3,
} from '@lucide/vue'
import { useWorkspace } from '../../stores/workspace'
import { message, confirmAction, success, saveDownload } from '../../api'
import { dateTime } from '../../utils'
import { flows, type Execution, type Detail, tag, phases, triggers, active, nodeTypes } from '../../workflow'
import Empty from '../../components/Empty.vue'
import FlowReport from './FlowReport.vue'
import FlowMap from './FlowMap.vue'
import RunResult from './RunResult.vue'
const expanded = ref(false)
const evidence = ref<HTMLElement>()
function selectHit(k: string) {
  focus.value = k
  evidence.value?.scrollIntoView({ block: 'start' })
}
const props = defineProps<{ item: Execution; review: boolean }>()
const emit = defineEmits<{ close: [] }>()
const ws = useWorkspace()
const data = ref<Detail>(),
  busy = ref(false),
  saving = ref(false),
  error = ref(''),
  issue = ref(''),
  reason = ref(''),
  focus = ref('')
const available = computed(() => data.value?.spec.nodes.filter((n) => data.value?.results?.[n.key]) ?? [])
const chosen = computed(() => data.value?.results?.[focus.value || available.value[0]?.key || ''])
const row = computed(() => data.value?.run ?? props.item)
let timer = 0,
  gen = 0
async function load() {
  const n = ++gen
  busy.value = true
  clearTimeout(timer)
  try {
    const current = await flows.detail(props.item, props.review)
    if (n !== gen) return
    data.value = current
    error.value = ''
    if (!props.review && active(current.run))
      timer = window.setTimeout(() => load(), current.run.state === 'review' ? 10000 : 1700)
  } catch (e) {
    if (n === gen) {
      error.value = message(e)
      data.value = undefined
    }
  } finally {
    if (n === gen) busy.value = false
  }
}
onMounted(load)
onBeforeUnmount(() => {
  gen++
  clearTimeout(timer)
})
const exporting = ref('')
const downloadable = computed(
  () =>
    !props.review &&
    row.value.state === 'succeeded' &&
    ws.can('ai:flow:export') &&
    available.value.length > 0 &&
    (ws.can('bi:query:export') || !available.value.some((n) => data.value?.results?.[n.key]?.answer?.result)),
)
async function download(format: 'docx' | 'xlsx' | 'pptx' | 'pdf') {
  if (exporting.value || !downloadable.value) return
  exporting.value = format
  issue.value = ''
  try {
    const item = row.value
    const blob = await flows.file(item, format)
    saveDownload(blob, '知衡-工作流报告-' + item.id + '.' + format)
  } catch (e) {
    issue.value = message(e)
  } finally {
    exporting.value = ''
  }
}
async function act(v: 'approve' | 'reject' | 'cancel') {
  if (saving.value) return
  if (v === 'cancel' && !(await confirmAction(ui('当前流程和未完成的投递都会停止。'), ui('取消运行')))) return
  saving.value = true
  issue.value = ''
  try {
    if (v === 'cancel') await flows.cancel(row.value)
    else await flows.review(row.value, v, reason.value)
    success(v === 'approve' ? ui('已批准') : v === 'cancel' ? ui('已取消') : ui('已驳回'))
    emit('close')
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div class="row">
        <button class="icon" :aria-label="ui('返回工作流')" @click="emit('close')"><ArrowLeft /></button>
        <div>
          <h1>{{ row.title }}</h1>
          <p>
            #{{ row.id }} · v{{ row.version }} · {{ triggers[row.trigger] }} · {{ dateTime(row.createdAt) }}
          </p>
        </div>
      </div>
      <div class="actions">
        <template v-if="downloadable">
          <button class="flat" :disabled="busy || !!exporting" @click="download('docx')">
            <FileText />
            {{ exporting === 'docx' ? ui('生成中…') : ui('导出 Word') }}
          </button>
          <button class="flat" :disabled="busy || !!exporting" @click="download('xlsx')">
            <Sheet />
            {{ exporting === 'xlsx' ? ui('生成中…') : ui('导出 Excel') }}
          </button>
          <button class="flat" :disabled="busy || !!exporting" @click="download('pdf')">
            {{ exporting === 'pdf' ? ui('生成中…') : ui('导出 PDF') }}
          </button>
          <button class="flat" :disabled="busy || !!exporting" @click="download('pptx')">
            <Presentation />
            {{ exporting === 'pptx' ? ui('生成中…') : ui('导出 PPT') }}
          </button>
        </template>
        <button @click="load" :disabled="busy || !!exporting">
          <RefreshCw :class="{ spin: busy }" />
          {{ ui('刷新') }}
        </button>
        <button
          v-if="!review && ws.can('ai:flow:run') && active(row)"
          :disabled="saving"
          @click="act('cancel')"
        >
          <CircleStop />
          {{ ui('取消运行') }}
        </button>
      </div>
    </div>
    <div class="alert bad" v-if="issue">{{ issue }}</div>
    <Empty v-if="!data" :error="error" :busy="busy" :text="ui('无法读取此流程')" />
    <template v-else>
      <FlowReport v-if="data.summary?.length" :data="data" @select="selectHit" />
      <section class="panel detail" :class="{ finished: row.state === 'succeeded' }">
        <div class="panel-head">
          <div class="row wrap">
            <h2>{{ review ? ui('核对执行内容') : ui('执行进度') }}</h2>
            <span class="tag" :class="tag(row)">{{ phases[row.state] }}</span>
          </div>
          <div class="actions">
            <small>{{ ui('发起人 {0} · {1}', data.applicant, data.department) }}</small>
            <button
              v-if="row.state === 'succeeded'"
              class="flat"
              :aria-expanded="expanded"
              @click="expanded = !expanded"
            >
              <Waypoints />
              {{ expanded ? ui('收起流程图') : ui('查看执行轨迹') }}
            </button>
          </div>
        </div>
        <FlowMap
          v-if="expanded || row.state !== 'succeeded'"
          :nodes="data.spec.nodes"
          :progress="data.run.progress"
        />
        <div
          v-if="
            expanded ||
            row.state !== 'succeeded' ||
            row.reason ||
            row.trigger === 'inbox' ||
            data.recipients?.length
          "
          class="foot"
        >
          <p v-if="data.recipients?.length">
            {{
              ui('收件人 · {0}', data.recipients.map((v) => v.name + '（' + v.department + '）').join('、'))
            }}
          </p>
          <p v-if="row.trigger === 'inbox'" class="row">
            <ShieldCheck />
            {{ ui('仅显示在你当前权限下重新计算的结果。') }}
          </p>
          <p v-if="row.detail">{{ row.detail }}</p>
          <p v-if="row.reason">{{ ui('审批意见 · {0} · {1}', row.reason, dateTime(row.reviewedAt)) }}</p>
          <p v-if="row.state === 'review' && !review" class="row">
            <Clock3 />
            {{ ui('等待另一人审批，运行满 24 小时后自动失效。') }}
          </p>
          <small>{{ ui('请求编号 {0}', row.requestId) }}</small>
        </div>
      </section>
      <section v-if="data.spec.inputs?.length" class="panel pad stack tight">
        <b>{{ ui('本次输入') }}</b>
        <div class="row wrap">
          <span class="tag break" v-for="p in data.spec.inputs" :key="p.key">
            {{ p.name }} · {{ data.inputs?.[p.key] }}
          </span>
        </div>
      </section>
      <section v-if="review && data.canReview" class="panel pad stack">
        <h2 class="row">
          <FileCheck />
          {{ ui('审批工作流') }}
        </h2>
        <small>
          {{
            ui('请核对员工实际收到的输入。审批页面不会展示发起人的数据。批准后按每位收件人的权限重新执行。')
          }}
        </small>
        <article class="intent" v-for="n in data.spec.nodes.filter((n) => n.kind === 'agent')" :key="n.key">
          <b>{{ data.intent?.[n.key]?.employee || nodeTypes[n.kind] }} · {{ data.intent?.[n.key]?.skill }}</b>
          <small v-if="n.sourceId">
            {{ ui('数据源 #{0} · 版本 {1}', n.sourceId, data.intent?.[n.key]?.version) }}
          </small>
          <p>{{ data.intent?.[n.key]?.input }}</p>
        </article>
        <label>
          {{ ui('审批意见') }}
          <textarea v-model.trim="reason" maxlength="240" :placeholder="ui('请填写批准或驳回理由')" />
        </label>
        <div class="actions">
          <button class="primary" :disabled="saving || !reason" @click="act('approve')">
            <Check />
            {{ ui('批准流程') }}
          </button>
          <button :disabled="saving || !reason" @click="act('reject')">{{ ui('驳回流程') }}</button>
        </div>
      </section>
      <template v-else-if="data.summary?.length">
        <section
          class="panel stack pad"
          v-for="n in data.spec.nodes.filter((n) => n.kind === 'compose' && data?.generated?.[n.key])"
          :key="n.key"
        >
          <h2>{{ n.name }}</h2>
          <pre style="white-space: pre-wrap; overflow-wrap: anywhere; font: inherit">{{
            data.generated?.[n.key]
          }}</pre>
        </section>
        <section class="panel stack pad" ref="evidence">
          <div class="tabs">
            <button
              v-for="n in available"
              :key="n.key"
              :class="{ selected: (focus || available[0]?.key) === n.key }"
              @click="focus = n.key"
            >
              {{ n.name }}
            </button>
          </div>
          <RunResult flow v-if="chosen" :key="chosen.run.id" :data="chosen" />
        </section>
      </template>
    </template>
  </div>
</template>
<style scoped>
.detail.finished .panel-head {
  padding-block: 11px;
}
.detail.finished .foot {
  padding-top: 2px;
}
.detail {
  overflow: hidden;
}
.foot {
  padding: 16px 22px;
  display: flex;
  flex-wrap: wrap;
  gap: 10px 20px;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
}
.foot p,
.intent,
p,
h1 {
  overflow-wrap: anywhere;
}
.foot p svg,
.report svg {
  color: var(--brand);
}
.report p,
.intent p {
  line-height: 1.85;
  color: var(--body-ink, #414a68);
}
.intent {
  border-radius: 10px;
  padding: 13px 17px;
  background: var(--faint);
}
.intent p {
  margin-top: 5px;
}
@media (max-width: 620px) {
  .pad {
    padding: 16px;
  }
  .title-row > .row > div {
    min-width: 0;
  }
}
</style>
