<script setup lang="ts">
import SourceDelays from './SourceDelays.vue'
import { computed, ref, watch } from 'vue'
import { ArrowUpRight, CircleCheck, Clock3, Pause, Play, RefreshCw, Trash2 } from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
import { ui } from '../i18n'
import { confirmAction, message } from '../api'
import { dateTime } from '../utils'
import {
  insights,
  insightLocation,
  states,
  stages,
  statusClass,
  signals,
  type Monitor,
  type Control,
} from '../insights'
const props = defineProps<{ rule: Monitor; inDashboard?: boolean; autoBrief?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const ws = useWorkspace()
const working = ref(false)
const error = ref('')
const latest = computed(() => props.rule.lastCheck)
const editable = computed(() => ws.can('bi:report:update'))
const busy = computed(() => working.value || props.rule.running)
const summary = ref<Awaited<ReturnType<typeof insights.digest>>>()
const waiting = ref(false)
const failed = ref('')
const digestKey = computed(() =>
  !props.inDashboard &&
  props.rule.enabled &&
  !props.rule.pending &&
  !props.rule.lastError &&
  props.rule.marker &&
  props.rule.lastStatus !== 'insufficient'
    ? [props.rule.id, props.rule.version, props.rule.marker].join('-')
    : '',
)
async function readBrief() {
  const key = digestKey.value
  if (!key || waiting.value) return
  waiting.value = true
  failed.value = ''
  try {
    const data = await insights.digest(props.rule)
    if (key === digestKey.value) summary.value = data
  } catch (e) {
    if (key === digestKey.value) failed.value = message(e)
  } finally {
    if (key === digestKey.value) waiting.value = false
  }
}
watch(
  [digestKey, () => props.autoBrief],
  ([key, auto], [old]) => {
    if (key !== old) {
      summary.value = undefined
      failed.value = ''
      waiting.value = false
    }
    if (key && auto && !summary.value) void readBrief()
  },
  { immediate: true },
)
async function act(action: Control) {
  if (working.value) return
  if (
    action === 'remove' &&
    !(await confirmAction(ui('移除规则和检查记录？已派发的任务仍可在协作任务中查看。'), ui('移除规则')))
  )
    return
  if (
    action === 'resume' &&
    props.rule.assigneeId &&
    !(await confirmAction(ui('恢复后立即检查，命中规则时会向负责人派发站内任务。'), ui('恢复巡检')))
  )
    return
  working.value = true
  error.value = ''
  try {
    await insights.control(props.rule, action)
  } catch (e) {
    error.value = message(e)
  } finally {
    working.value = false
    emit('changed')
  }
}
</script>
<template>
  <article class="stack tight rule" :data-monitor="rule.id">
    <div class="spread wrap">
      <div class="row wrap">
        <span class="tag warn" v-if="rule.invalid">{{ ui('需重新确认') }}</span>
        <template v-else>
          <span v-if="rule.lastStatus" :class="['tag', statusClass(rule.lastStatus)]">
            {{ states[rule.lastStatus] }}
          </span>
          <span class="tag" v-if="!rule.enabled">{{ ui('已暂停') }}</span>
          <span v-else-if="rule.running || (rule.pending && !rule.lastError)" class="tag blue">
            {{ rule.running ? ui('检查中') : ui('待检查') }}
          </span>
          <span v-else-if="latest?.recovered" class="tag positive">{{ ui('已恢复') }}</span>
          <small v-if="rule.acknowledgedAt">{{ ui('已知悉') }}</small>
        </template>
        <b v-if="inDashboard">{{ ui('巡检规则') }} #{{ rule.id }}</b>
        <button
          v-else-if="!rule.invalid"
          class="link name"
          @click="$router.push(insightLocation(rule.dashboardId, rule.policy?.metric))"
        >
          {{ rule.title }} · {{ rule.name }}
          <ArrowUpRight />
        </button>
        <span v-else>
          {{ ui('看板 #{0} 的授权或定义已变化，请移除旧规则后重新设置。', rule.dashboardId) }}
        </span>
      </div>
      <div class="actions tight">
        <button
          v-if="rule.activeSince && !rule.acknowledgedAt && editable"
          class="btn-sm"
          :disabled="busy"
          @click="act('ack')"
        >
          <CircleCheck />
          {{ ui('标记知悉') }}
        </button>
        <button
          v-if="!rule.invalid && rule.enabled && ws.can('bi:report:run')"
          class="btn-sm"
          :disabled="busy"
          @click="act('run')"
        >
          <RefreshCw :class="{ spin: busy }" />
          {{ ui('立即检查') }}
        </button>
        <button
          v-if="editable && (rule.enabled || !rule.invalid)"
          class="btn-sm"
          :disabled="working"
          @click="act(rule.enabled ? 'pause' : 'resume')"
        >
          <Pause v-if="rule.enabled" />
          <Play v-else />
          {{ rule.enabled ? ui('暂停巡检') : ui('恢复巡检') }}
        </button>
        <button
          v-if="editable"
          class="icon btn-sm"
          :title="ui('移除规则')"
          :aria-label="ui('移除规则')"
          :disabled="working"
          @click="act('remove')"
        >
          <Trash2 />
        </button>
      </div>
    </div>
    <div v-if="!rule.invalid" class="row wrap info">
      <small class="row tight">
        <Clock3 />
        {{ rule.schedule ? ui('每日 {0} 北京时间', rule.schedule) : ui('来源更新后') }}
      </small>
      <small v-if="latest?.to || rule.dataTo">{{ ui('数据截至 {0}', latest?.to || rule.dataTo) }}</small>
      <small v-if="latest?.to && rule.dataTo && latest.to !== rule.dataTo">
        {{ ui('当前看板截至 {0}', rule.dataTo) }}
      </small>
      <small v-if="rule.lastRunAt">{{ ui('最近检查') }} {{ dateTime(rule.lastRunAt) }}</small>
      <small v-if="rule.assigneeId">{{ ui('负责人') }} · {{ ws.person(rule.assigneeId) }}</small>
      <small v-else>{{ ui('仅提醒我') }}</small>
      <small v-for="id in latest?.signals" :key="id">{{ signals[id] }}</small>
      <button
        v-if="latest?.taskId && latest.stage"
        class="link"
        @click="$router.push('/tasks?id=' + latest.taskId)"
      >
        {{ ui('任务 #{0}', latest.taskId) }} · {{ stages[latest.stage] }}
        <ArrowUpRight />
      </button>
      <small v-if="latest?.dispatch === 'outside'">{{ ui('负责人范围未触发，未派单') }}</small>
      <button v-if="digestKey && !summary" class="link" :disabled="waiting" @click="readBrief">
        {{ waiting ? ui('正在取数…') : ui('查看经营摘要') }}
      </button>
    </div>
    <SourceDelays :items="rule.delays" />
    <small v-if="latest?.dispatch === 'delayed'">{{ ui('本次因数据延迟未派单') }}</small>
    <div v-if="summary?.facts.length" class="brief stack tight">
      <b class="break">{{ summary.scope }} · {{ summary.facts[0].text }}</b>
      <p v-for="f in summary.facts.slice(1)" :key="f.id" class="break">{{ f.text }}</p>
    </div>
    <div v-if="error || rule.lastError || failed" class="alert bad" role="alert">
      {{ error || ui(rule.lastError) || failed }}
    </div>
    <details v-if="rule.history.length" class="history">
      <summary>{{ ui('检查记录') }} ({{ rule.history.length }})</summary>
      <div v-for="h in rule.history" :key="h.id" class="row wrap line">
        <small>{{ dateTime(h.createdAt) }} · {{ h.mode === 'worker' ? ui('自动') : ui('手动') }}</small>
        <span>{{ h.from }} — {{ h.to }}</span>
        <span>{{ h.recovered ? ui('已恢复') : states[h.status] }}</span>
        <span>{{ h.signals.map((k) => signals[k]).join(' · ') }}</span>
        <button v-if="h.taskId && h.stage" class="link" @click="$router.push('/tasks?id=' + h.taskId)">
          {{ h.dispatch === 'linked' ? ui('沿用任务 #{0}', h.taskId) : ui('任务 #{0}', h.taskId) }} ·
          {{ stages[h.stage] }}
        </button>
        <span v-if="h.dispatch === 'delayed'">{{ ui('本次因数据延迟未派单') }}</span>
        <span v-if="h.dispatch === 'outside'">{{ ui('负责人范围未触发，未派单') }}</span>
      </div>
    </details>
  </article>
</template>
<style scoped>
.brief {
  font-size: 13px;
  background: var(--faint);
  border-left: 3px solid var(--brand);
  padding: 12px 15px;
  border-radius: 0 8px 8px 0;
}
.rule {
  min-width: 0;
}
.rule + .rule {
  border-top: 1px solid var(--line);
  padding-top: 14px;
}
.info {
  gap: 12px;
}
.name {
  white-space: normal;
  text-align: left;
  overflow-wrap: anywhere;
}
.history {
  color: var(--muted);
  font-size: 12px;
}
.history summary {
  cursor: pointer;
  width: fit-content;
}
.line {
  padding: 8px 0;
  border-top: 1px solid var(--line);
}
.line:first-of-type {
  margin-top: 8px;
}
.info button,
.history button {
  font-size: 12px;
}
</style>
