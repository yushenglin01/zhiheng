<script setup lang="ts">
import { ui } from '../i18n'

import { ref, computed, watch } from 'vue'
import type { Plan, Report, ReportLayout } from '../types'
import { api, message, success } from '../api'
import { blankPlan, roles, period } from '../utils'
import { useWorkspace } from '../stores/workspace'
import Modal from './Modal.vue'
import PlanFields from './PlanFields.vue'
const ws = useWorkspace()
const p = defineProps<{
  item?: Report
  initialPlan?: Plan
  initialLayout?: ReportLayout
  initialName?: string
  version?: number
}>()
const emit = defineEmits<{ close: []; saved: [] }>()
const base = p.initialPlan || p.item?.query
const plan = ref<Plan>(base ? { ...base, metrics: [...base.metrics] } : blankPlan())
const layout = p.initialLayout || p.item?.layout
const more = ref([...(layout?.more || [])])
const compare = ref(!!layout?.compare)
watch(
  () => plan.value.group,
  (k) => {
    more.value = more.value.filter((v) => v !== k)
  },
)
const name = ref(p.item?.name || p.initialName || ''),
  schedule = ref<Report['frequency'] | 'manual'>(
    (p.item && !p.item.scheduled) || p.initialLayout ? 'manual' : p.item?.frequency || 'daily',
  ),
  windowMode = ref<Report['windowMode']>(p.item?.windowMode || 'rolling'),
  weekDay = ref(p.item?.frequency === 'weekly' ? p.item.runDay : 1),
  monthDay = ref(p.item?.frequency === 'monthly' ? p.item.runDay : 1),
  runTime = ref(p.item?.runTime || '09:00')
const days = ref(
  p.item?.days ||
    (p.initialPlan
      ? 1 + Math.round((Date.parse(p.initialPlan.to) - Date.parse(p.initialPlan.from)) / 86400000)
      : 7),
)
const targets = ref(p.item ? [...p.item.targets] : [ws.user!.id])
const source = computed(() => ws.live.find((s) => s.id === plan.value.sourceId))
const groups = computed(() =>
  [{ key: 'day', name: ui('每日趋势') }, ...(source.value?.spec.dimensions || [])].filter(
    (g) => g.key !== plan.value.group,
  ),
)
const eligible = computed(() =>
  ws.members.filter(
    (u) =>
      u.active &&
      !u.mustChange &&
      (u.id === ws.user?.id ||
        ws.admin ||
        (ws.can('bi:report:send') && u.role !== 'admin' && u.department === ws.user?.department)),
  ),
)
const error = ref(''),
  busy = ref(false)
function choose(id: number) {
  more.value = []
  compare.value = false
  const s = ws.live.find((s) => s.id === id)
  if (s)
    plan.value = {
      ...blankPlan(),
      sourceId: id,
      metrics: s.spec.metrics.slice(0, 2).map((m) => m.key),
      group: 'day',
    }
}
if (!base && ws.source) choose(ws.source.id)
async function save() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const payload = {
      name: name.value,
      layout: layout ? { more: more.value, compare: compare.value } : undefined,
      version: plan.value.sourceId === p.initialPlan?.sourceId ? p.version : source.value?.currentId,
      query: { ...plan.value, ...period(days.value) },
      targets: targets.value,
      days: days.value,
      runTime: runTime.value,
      scheduled: schedule.value !== 'manual',
      frequency: schedule.value === 'manual' ? 'daily' : schedule.value,
      runDay: schedule.value === 'weekly' ? weekDay.value : schedule.value === 'monthly' ? monthDay.value : 0,
      windowMode: windowMode.value,
      revision: p.item?.revision || 0,
    }
    await api('/reports' + (p.item ? '/' + p.item.id : ''), payload, p.item ? 'PUT' : 'POST')
    success(ui('已保存到自动报表'))
    emit('saved')
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="item ? ui('编辑报表') : ui('新建报表')" wide @close="!busy && emit('close')">
    <form id="report-editor" class="stack" @submit.prevent="save">
      <div v-if="item && item.ownerId !== ws.user?.id" class="alert">
        {{ ui('保存后，你将成为此报表的负责人。') }}
      </div>
      <div class="grid">
        <label>
          {{ ui('报表名称') }}
          <input v-model.trim="name" required maxlength="60" :placeholder="ui('例如，渠道投放日报')" />
        </label>
        <label>
          {{ ui('数据源') }}
          <select
            :value="plan.sourceId"
            required
            @change="choose(Number(($event.target as HTMLSelectElement).value))"
          >
            <option v-for="s in ws.live" :key="s.id" :value="s.id">{{ s.name }}</option>
          </select>
        </label>
      </div>
      <PlanFields v-if="source" v-model="plan" :source="source" />
      <div v-if="layout && source" class="stack tight">
        <h3>{{ ui('其他分组视图') }}</h3>
        <div class="choices">
          <label class="check" v-for="g in groups" :key="g.key">
            <input
              type="checkbox"
              :value="g.key"
              v-model="more"
              :disabled="more.length >= 3 && !more.includes(g.key)"
            />
            {{ g.name }}
          </label>
        </div>
        <label class="check">
          <input v-model="compare" type="checkbox" />
          {{ ui('对比前一个等长区间') }}
        </label>
        <small>{{ ui('保存后每次运行都按下方周期重新取数，不固定预览日期。各期每天均需有记录。') }}</small>
      </div>
      <div class="grid">
        <label>
          {{ ui('统计范围') }}
          <select v-model="windowMode">
            <option value="rolling">{{ ui('过去若干天（截至昨日）') }}</option>
            <option value="previous_week">{{ ui('上个自然周（周一至周日）') }}</option>
            <option value="previous_month">{{ ui('上个自然月') }}</option>
          </select>
        </label>
        <label v-if="windowMode === 'rolling'">
          {{ ui('统计天数（截至昨日）') }}
          <input v-model.number="days" required type="number" min="1" max="366" />
        </label>
      </div>
      <div class="grid three">
        <label>
          {{ ui('生成方式') }}
          <select v-model="schedule">
            <option value="daily">{{ ui('每日定时') }}</option>
            <option value="weekly">{{ ui('每周定时') }}</option>
            <option value="monthly">{{ ui('每月定时') }}</option>
            <option value="manual">{{ ui('手动运行') }}</option>
          </select>
        </label>
        <label v-if="schedule === 'weekly'">
          {{ ui('执行日') }}
          <select v-model="weekDay">
            <option v-for="(day, i) in '一二三四五六日'" :key="day" :value="i + 1">
              {{ ui('周{0}', ui(day)) }}
            </option>
          </select>
        </label>
        <label v-if="schedule === 'monthly'">
          {{ ui('每月几日') }}
          <input type="number" required min="1" max="31" v-model.number="monthDay" />
          <small>{{ ui('当月没有该日时，改为月末执行。') }}</small>
        </label>
        <label v-if="schedule !== 'manual'">
          {{ ui('北京时间') }}
          <input v-model="runTime" type="time" required />
        </label>
      </div>
      <div class="stack tight">
        <div class="spread">
          <h3>{{ ui('平台收件人') }}</h3>
          <small>{{ ui('已选 {0} 人', targets.length) }}</small>
        </div>
        <div class="recipients">
          <label v-for="u in eligible" :key="u.id" class="check">
            <input v-model="targets" type="checkbox" :value="u.id" />
            {{ u.name }} {{ u.id === ws.user?.id ? ui('（我）') : '' }}
            <small>{{ u.department }} · {{ roles[u.role] }}</small>
          </label>
        </div>
        <button
          v-if="targets.some((id) => !eligible.some((u) => u.id === id))"
          type="button"
          class="link"
          @click="targets = targets.filter((id) => eligible.some((u) => u.id === id))"
        >
          {{ ui('移除已失效的收件人') }}
        </button>
      </div>
      <div class="alert">
        {{
          ui(
            '系统按收件人的当前权限分别计算，保存在各自的报表收件箱。统计区间随运行日期滚动。截止日数据尚未到齐时将延迟重试。',
          )
        }}
      </div>
    </form>
    <template #footer>
      <div v-if="error" role="alert" class="alert bad">{{ error }}</div>
      <button :disabled="busy" @click="emit('close')">{{ ui('取消') }}</button>
      <button
        class="primary"
        form="report-editor"
        :disabled="busy || !plan.metrics.length || !targets.length || !source"
      >
        {{ busy ? ui('保存中…') : ui('保存报表') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.recipients {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 250px), 1fr));
  gap: 14px;
  padding: 13px;
  background: var(--faint);
  border-radius: 10px;
  max-height: 160px;
  overflow: auto;
}
.recipients label {
  flex-wrap: wrap;
}
</style>
