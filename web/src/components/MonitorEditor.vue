<script setup lang="ts">
import { computed, ref, watch, onMounted } from 'vue'
import { BellRing } from '@lucide/vue'
import { ui } from '../i18n'
import { message } from '../api'
import { useWorkspace } from '../stores/workspace'
import type { Entry, SourceRef } from '../dashboards'
import type { Metric } from '../types'
import {
  amount,
  changeUnit,
  insights,
  states,
  statusClass,
  samePolicy,
  validPolicy,
  type Policy,
  type Monitor,
  type Analysis,
} from '../insights'
import Modal from './Modal.vue'
const props = defineProps<{
  entry: Entry
  sources: SourceRef[]
  policy: Policy
  metric: Metric
  rule?: Monitor
  report?: Analysis
  allowSave: boolean
}>()
const emit = defineEmits<{ close: []; apply: [report: Analysis, saved: boolean] }>()
const ws = useWorkspace()
const draft = ref({ ...props.policy })
const mode = ref(props.rule?.schedule ? 'daily' : 'change')
const schedule = ref(props.rule?.schedule || '09:00')
const assignee = ref(props.rule?.assigneeId || 0)
const target = ref<number | ''>(props.policy.target ?? '')
const consent = ref(false)
const loading = ref(false)
const issue = ref('')
const demo = ref(props.report)
const preview = computed(() => (samePolicy(demo.value?.insight.policy, draft.value) ? demo.value : undefined))
const valid = computed(() => validPolicy(draft.value))
const canAssign = computed(
  () => ws.can('task:task:create') && ws.can('task:task:view') && ws.can('task:task:review'),
)
const people = computed(() =>
  ws.members.filter(
    (u) =>
      u.active &&
      !u.mustChange &&
      u.id !== ws.user?.id &&
      (ws.admin || (u.role !== 'admin' && u.department === ws.user?.department)),
  ),
)
const canSave = computed(
  () =>
    valid.value &&
    !!preview.value &&
    props.allowSave &&
    !loading.value &&
    (mode.value !== 'daily' || !!schedule.value) &&
    (!assignee.value ||
      (canAssign.value && consent.value && people.value.some((v) => v.id === assignee.value))),
)
watch(target, (t) => {
  if (t === '') delete draft.value.target
  else draft.value.target = t
})
watch(
  [draft, assignee, mode, schedule],
  () => {
    consent.value = false
    issue.value = ''
  },
  { deep: true },
)
onMounted(() => {
  if (canAssign.value)
    ws.loadPeople().catch((e) => {
      issue.value = message(e)
    })
})
async function calculate() {
  if (!valid.value || loading.value) return
  loading.value = true
  issue.value = ''
  try {
    demo.value = await insights.analyze(props.entry, props.sources, draft.value)
  } catch (e) {
    issue.value = message(e)
  } finally {
    loading.value = false
  }
}
async function save() {
  if (!canSave.value || !preview.value) return
  loading.value = true
  issue.value = ''
  try {
    await insights.save(
      props.entry,
      props.sources,
      draft.value,
      props.rule?.version || 0,
      mode.value === 'change' ? '' : schedule.value,
      assignee.value,
    )
    emit('apply', preview.value, true)
  } catch (e) {
    issue.value = message(e)
  } finally {
    loading.value = false
  }
}
</script>
<template>
  <Modal :title="ui('预警设置') + ' · ' + metric.name" @close="!loading && emit('close')">
    <form class="stack" @submit.prevent="calculate">
      <div class="pair">
        <label>
          {{ ui('预警方向') }}
          <select v-model="draft.direction" :disabled="loading">
            <option value="down">{{ ui('下降') }}</option>
            <option value="up">{{ ui('上升') }}</option>
          </select>
        </label>
        <label>
          {{ ui('最小变化幅度') }} ({{ changeUnit(metric).trim() }})
          <input
            v-model.number="draft.limit"
            type="number"
            required
            min="0.01"
            max="1000000"
            step="any"
            :disabled="loading"
          />
        </label>
        <label>
          {{ ui('日目标') }} {{ metric.unit }}
          <input
            v-model.number="target"
            type="number"
            step="any"
            :disabled="loading"
            :placeholder="ui('选填，启用预测预警')"
          />
        </label>
        <label>
          {{ ui('预测天数') }}
          <select v-model.number="draft.horizon" :disabled="loading">
            <option v-for="v in 7" :key="v" :value="v">{{ v }}</option>
          </select>
        </label>
      </div>
      <small>
        {{ ui('周期变化与紧邻的等长前期比较。设置日目标后，按同一方向检查末日实际值和未来误差带。') }}
      </small>
      <label class="check">
        <input type="checkbox" v-model="draft.outlier" :disabled="loading" />
        {{ ui('检测末日相对此前 7 天中位数的异常波动') }}
      </label>
      <div class="alert spread wrap">
        <div v-if="preview" class="stack tight">
          <div class="row wrap">
            <span :class="['tag', statusClass(preview.insight.status)]">
              {{ states[preview.insight.status] }}
            </span>
            <b>{{ ui('本期') }} {{ amount(preview.insight.main.current, metric.unit) }}</b>
          </div>
          <span v-for="s in preview.insight.signals" :key="s.id">{{ s.text }}</span>
          <small v-if="preview.insight.outlook.reason">{{ ui(preview.insight.outlook.reason) }}</small>
        </div>
        <span v-else>{{ valid ? ui('先试算，确认会触发哪些预警。') : ui('请检查变化幅度和日目标。') }}</span>
        <button type="submit" :disabled="loading || !valid">{{ ui('试算') }}</button>
      </div>
      <template v-if="allowSave">
        <h3 class="row">
          <BellRing />
          {{ ui('自动巡检') }}
        </h3>
        <div class="pair">
          <label>
            {{ ui('检查时机') }}
            <select v-model="mode" :disabled="loading">
              <option value="change">{{ ui('来源更新后') }}</option>
              <option value="daily">{{ ui('每天定时') }}</option>
            </select>
          </label>
          <label v-if="mode === 'daily'">
            {{ ui('北京时间') }}
            <input v-model="schedule" type="time" required :disabled="loading" />
          </label>
          <label v-if="canAssign">
            {{ ui('跟进负责人') }}
            <select v-model.number="assignee" :disabled="loading">
              <option :value="0">{{ ui('仅提醒我') }}</option>
              <option v-for="p in people" :value="p.id" :key="p.id">{{ p.name }} · {{ p.department }}</option>
            </select>
          </label>
        </div>
        <small>
          {{ entry.rolling ? ui('跟随最新共同日期滚动。') : ui('只检查已保存的固定日期。')
          }}{{ ui('启用时立即检查一次。后台不调用模型，不重复派发同一预警。') }}
        </small>
        <label v-if="assignee" class="check">
          <input v-model="consent" type="checkbox" :disabled="loading" />
          {{ ui('同意向该负责人共享指标和阈值。双方可见范围均触发时，自动派发站内任务。') }}
        </label>
      </template>
    </form>
    <template #footer>
      <div v-if="issue" class="alert bad" role="alert">{{ issue }}</div>
      <button :disabled="loading" @click="emit('close')">{{ ui('取消') }}</button>
      <button :disabled="loading || !preview" @click="preview && emit('apply', preview, false)">
        {{ ui('仅本次使用') }}
      </button>
      <button v-if="allowSave" class="primary" :disabled="!canSave" @click="save">
        {{
          loading ? ui('处理中…') : assignee ? ui('启用巡检与派单') : rule ? ui('更新并启用') : ui('启用巡检')
        }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.pair {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 13px;
}
.pair label,
.alert > div {
  min-width: 0;
}
.check {
  align-items: flex-start;
  line-height: 1.65;
  white-space: normal;
}
.check input {
  margin-top: 4px;
}
@media (max-width: 450px) {
  .pair {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
