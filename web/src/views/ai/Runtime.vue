<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  Activity,
  RefreshCw,
  ShieldCheck,
  ArrowRightLeft,
  OctagonPause,
  CheckCheck,
  Cpu,
  CircleAlert,
} from '@lucide/vue'
import { ai, states, type RuntimeStats } from '../../ai'
import { dateTime } from '../../utils'
import { message, success } from '../../api'
import { useWorkspace } from '../../stores/workspace'
import RunTrace from './RunTrace.vue'
import Costs from './Costs.vue'
import Rollouts from './Rollouts.vue'
import Tracing from './Tracing.vue'
import Diagnostics from './Diagnostics.vue'
import DecisionConsole from './DecisionConsole.vue'
import RecoverRuns from './RecoverRuns.vue'
import OperationsExport from './OperationsExport.vue'
const decisions = ref(false),
  recovery = ref(false)
const rollouts = ref(false)
const tracing = ref(false)
const checks = ref(false)
import Empty from '../../components/Empty.vue'
import Modal from '../../components/Modal.vue'

const ws = useWorkspace(),
  costs = ref(false),
  trace = ref(0)
const data = ref<RuntimeStats>(),
  busy = ref(false),
  error = ref('')
const job = ref<RuntimeStats['active'][number]>(),
  reason = ref(''),
  issue = ref(''),
  saving = ref(false)
const today = computed(() => data.value?.days.at(-1))
const peak = computed(() => Math.max(1, ...(data.value?.days.map((d) => d.total) ?? [])))
const cards = computed(() => [
  { icon: Activity, label: ui('今日运行'), value: today.value?.total ?? 0, kind: 'brand' },
  { icon: CheckCheck, label: ui('执行成功'), value: today.value?.completed ?? 0, kind: 'ok' },
  { icon: CircleAlert, label: ui('失败或失效'), value: today.value?.failed ?? 0, kind: 'bad' },
  { icon: ArrowRightLeft, label: ui('切换备用模型'), value: today.value?.switched ?? 0, kind: 'orange' },
])
const count = (n: number) => n.toLocaleString('zh-CN')
let timer = 0
async function load() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    data.value = await ai.runtime()
  } catch (e) {
    error.value = message(e)
    data.value = undefined
  } finally {
    busy.value = false
  }
}
onMounted(() => {
  void load()
  timer = window.setInterval(() => {
    if (!document.hidden) void load()
  }, 8000)
})
onBeforeUnmount(() => clearInterval(timer))
async function stop() {
  if (!job.value || !reason.value || saving.value) return
  saving.value = true
  try {
    await ai.stop(job.value.id, reason.value)
    success(job.value.state === 'running' ? ui('已请求停止，等待执行器确认') : ui('运行已终止'))
    job.value = undefined
    await load()
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
function openStop(v: RuntimeStats['active'][number]) {
  job.value = v
  reason.value = ''
  issue.value = ''
}
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('运行监控') }}</h1>
        <p>{{ ui('按授权范围统计数字员工的运行情况，不展示提问与回答。') }}</p>
      </div>
      <div class="actions">
        <DecisionConsole v-if="decisions" @close="decisions = false" />
        <RecoverRuns v-if="recovery" @close="recovery = false" @changed="load" />
        <button v-if="ws.can('ai:runtime:decisions')" @click="decisions = true">{{ ui('决策策略') }}</button>
        <button v-if="ws.can('ai:runtime:recover')" @click="recovery = true">{{ ui('异常回收') }}</button>
        <OperationsExport />
        <Rollouts v-if="rollouts" @close="rollouts = false" />
        <button v-if="ws.can('ai:runtime:rollout')" @click="rollouts = true">{{ ui('功能灰度') }}</button>
        <Tracing v-if="tracing" @close="tracing = false" />
        <button v-if="ws.can('ai:runtime:observe')" @click="tracing = true">{{ ui('内网追踪') }}</button>
        <Diagnostics v-if="checks" @close="checks = false" />
        <button v-if="ws.can('ai:runtime:diagnose')" @click="checks = true">{{ ui('服务诊断') }}</button>
        <button v-if="ws.can('ai:runtime:cost')" @click="costs = true">{{ ui('成本报表') }}</button>
        <small v-if="data">{{ ui('更新于 {0}', dateTime(data.checkedAt)) }}</small>
        <button @click="load" :disabled="busy">
          <RefreshCw :class="{ spin: busy }" />
          {{ ui('刷新') }}
        </button>
      </div>
    </div>
    <Empty v-if="!data" :error="error" :busy="busy" :text="ui('暂时无法读取运行数据')" />
    <template v-else>
      <div class="stats">
        <section class="panel metric" v-for="m in cards" :key="m.label">
          <div>
            <small>{{ m.label }}</small>
            <strong>{{ count(m.value) }}</strong>
          </div>
          <span :class="m.kind"><component :is="m.icon" /></span>
        </section>
      </div>
      <div class="two">
        <section class="panel">
          <div class="panel-head">
            <h2>{{ ui('近七天运行') }}</h2>
            <small>{{ ui('北京时间 · 次') }}</small>
          </div>
          <div
            class="bars"
            role="img"
            :aria-label="data.days.map((d) => d.day + ' ' + ui('{0}次', d.total)).join(', ')"
          >
            <div
              v-for="d in data.days"
              class="col"
              :key="d.day"
              :title="d.day + ui(' · 成功 ') + d.completed + ui(' 次 · 失败或失效 ') + d.failed + ui(' 次')"
            >
              <b>{{ d.total }}</b>
              <i :style="{ height: Math.round((d.total * 118) / peak) + 'px' }">
                <em :style="{ height: (d.total ? (d.completed / d.total) * 100 : 0) + '%' }"></em>
              </i>
              <small>{{ d.day.slice(5).replace('-', '/') }}</small>
            </div>
          </div>
          <div class="legend">
            <span>
              <i></i>
              {{ ui('成功') }}
            </span>
            <span>
              <i></i>
              {{ ui('其他运行') }}
            </span>
          </div>
        </section>
        <section class="panel">
          <div class="panel-head">
            <h2>
              {{ ui('模型用量') }}
              <small>{{ ui('今日 · 统计可见员工，限额按服务共享') }}</small>
            </h2>
            <Cpu class="muted" />
          </div>
          <div v-if="!data.services.length" class="blank">
            <Cpu />
            <b>{{ ui('今天还没有模型调用') }}</b>
            <small>{{ ui('本地规则问数与独立工具不消耗模型 Token。') }}</small>
          </div>
          <div v-else class="scroll">
            <table>
              <thead>
                <tr>
                  <th>{{ ui('服务 / 请求') }}</th>
                  <th>{{ ui('输入 / 输出 Token') }}</th>
                  <th>{{ ui('平均耗时') }}</th>
                  <th>{{ ui('异常') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="s in data.services" :key="s.service">
                  <td>
                    <b>{{ s.service }}</b>
                    <small class="sys-code">
                      {{ ui('{0} {1} 次', s.calls, s.quota ? '/ ' + s.quota : '') }}
                    </small>
                  </td>
                  <td>
                    {{ s.inputCount ? count(s.input) : ui('未知') }} /
                    {{ s.outputCount ? count(s.output) : ui('未知') }}
                    <small v-if="s.outputQuota" class="sys-code">
                      {{ ui('输出限额 {0}', count(s.outputQuota)) }}
                      <template v-if="s.held">{{ ui('· 预留 {0}', count(s.held)) }}</template>
                    </small>
                    <small v-if="s.incomplete" class="sys-code">
                      {{ ui('有 {0} 次用量未完整返回', s.incomplete) }}
                    </small>
                  </td>
                  <td>{{ count(s.latency) }} ms</td>
                  <td>
                    <span :class="{ negative: s.errors }">{{ ui('{0} 次', s.errors) }}</span>
                    <small v-if="s.cooldown" class="sys-code">{{ ui('冷却 {0} 秒', s.cooldown) }}</small>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </div>
      <section class="panel">
        <div class="panel-head">
          <h2>
            {{ ui('待处理与执行中') }}
            <small>{{ ui('{0} 条', data.active.length === 100 ? ui('前 100') : data.active.length) }}</small>
          </h2>
          <span class="tag">
            <ShieldCheck />
            {{ ui('每 8 秒更新') }}
          </span>
        </div>
        <div class="blank quiet" v-if="!data.active.length">
          <CheckCheck />
          {{ ui('目前没有等待中的请求') }}
        </div>
        <div v-else class="scroll">
          <table>
            <thead>
              <tr>
                <th>{{ ui('编号') }}</th>
                <th>{{ ui('数字员工') }}</th>
                <th>{{ ui('技能') }}</th>
                <th>{{ ui('当前进度') }}</th>
                <th>{{ ui('提交时间') }}</th>
                <th>{{ ui('操作') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="v in data.active" :key="v.id">
                <td>#{{ v.id }}</td>
                <td>
                  <b>{{ v.agentName }}</b>
                  <small class="sys-code">{{ v.modelName }}</small>
                </td>
                <td>{{ v.skillName }}</td>
                <td>
                  <span class="tag" :class="{ warn: v.state === 'pending' }">{{ states[v.state] }}</span>
                  {{ v.phase }}
                </td>
                <td>{{ dateTime(v.createdAt) }}</td>
                <td>
                  <button class="flat" v-if="v.canTrace" @click="trace = v.id">{{ ui('回放') }}</button>
                  <button class="flat" v-if="v.canStop" @click="openStop(v)">
                    <OctagonPause />
                    {{ ui('终止') }}
                  </button>
                  <small v-else>{{ ui('只读') }}</small>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
      <section v-if="data.recent.length" class="panel">
        <div class="panel-head">
          <h2>
            {{ ui('最近结束') }}
            <small>{{ ui('最多 40 条') }}</small>
          </h2>
        </div>
        <div class="scroll recent">
          <table>
            <thead>
              <tr>
                <th>{{ ui('编号') }}</th>
                <th>{{ ui('数字员工') }}</th>
                <th>{{ ui('执行技能') }}</th>
                <th>{{ ui('状态') }}</th>
                <th>{{ ui('提交时间') }}</th>
                <th>{{ ui('操作') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="v in data.recent" :key="v.id">
                <td>#{{ v.id }}</td>
                <td>{{ v.agentName }}</td>
                <td>{{ v.skillName }}</td>
                <td>{{ states[v.state] }}</td>
                <td>{{ dateTime(v.createdAt) }}</td>
                <td>
                  <button class="flat" @click="trace = v.id">{{ ui('回放') }}</button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
    <Costs v-if="costs" @close="costs = false" />
    <RunTrace v-if="trace" :id="trace" monitor @close="trace = 0" />
    <Modal v-if="job" :title="ui('终止运行 #') + job.id" @close="job = undefined">
      <div class="stack">
        <b>{{ job.agentName }} · {{ job.skillName }}</b>
        <p>
          {{
            ui(
              '运行中的任务将收到停止请求。已发送的内容无法撤回。超过等待期仍未响应的任务可在异常回收中处理。',
            )
          }}
        </p>
        <label>
          {{ ui('终止原因') }}
          <textarea
            v-model.trim="reason"
            :placeholder="ui('说明原因，发起人可见')"
            maxlength="160"
            rows="3"
          />
        </label>
        <div v-if="issue" class="alert bad">{{ issue }}</div>
      </div>
      <template #footer>
        <button @click="job = undefined">{{ ui('返回') }}</button>
        <button :disabled="saving || !reason" @click="stop" class="danger">{{ ui('确认终止') }}</button>
      </template>
    </Modal>
  </div>
</template>
<style scoped>
.recent {
  max-height: 360px;
}
.stats,
.two {
  display: grid;
  gap: 18px;
  grid-template-columns: repeat(4, minmax(0, 1fr));
}
.two {
  grid-template-columns: minmax(0, 0.9fr) minmax(0, 1.1fr);
}
.metric {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 22px;
  gap: 8px;
}
.metric strong {
  display: block;
  margin-top: 8px;
  font-size: 29px;
  line-height: 1.1;
  font-variant-numeric: tabular-nums;
}
.metric span {
  border-radius: 13px;
  width: 42px;
  height: 42px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
}
.metric span svg,
.blank svg {
  width: 22px;
  height: 22px;
}
.metric .brand {
  color: var(--violet-ink, #514ae6);
  background: var(--lavender, #eeefff);
}
.metric .ok {
  color: var(--green-ink, #078876);
  background: var(--green-wash, #e2f8f2);
}
.metric .bad {
  color: var(--red-ink, #c34559);
  background: var(--red-wash, #fff0f1);
}
.metric .orange {
  color: var(--amber-ink, #b06517);
  background: var(--amber-wash, #fff4df);
}
.bars {
  display: flex;
  align-items: end;
  height: 188px;
  padding: 12px 20px;
  gap: 4px;
  font-size: 12px;
  background: repeating-linear-gradient(to top, transparent 0px, transparent 39px, var(--wash, #f1f4fb) 40px);
  background-position: 0 -37px;
}
.col {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: column;
  gap: 8px;
  align-items: center;
}
.col i {
  width: min(60%, 32px);
  min-height: 2px;
  display: flex;
  align-items: end;
  border-radius: 5px 5px 0 0;
  background: var(--lavender, #e0e3fd);
  overflow: hidden;
}
.col em {
  width: 100%;
  background: linear-gradient(#7670ef, #514ae6);
}
.legend,
.blank {
  display: flex;
  justify-content: center;
  align-items: center;
  gap: 18px;
  color: var(--muted);
  font-size: 13px;
}
.legend {
  padding: 10px 12px 20px;
}
.legend i {
  display: inline-block;
  width: 9px;
  height: 9px;
  background: #514ae6;
  border-radius: 3px;
  margin-right: 4px;
}
.legend span + span i {
  background: var(--lavender, #e0e3fd);
}
.blank {
  flex-direction: column;
  min-height: 210px;
  padding: 24px;
  gap: 10px;
  text-align: center;
}
.blank svg {
  color: var(--brand);
}
.blank.quiet {
  min-height: 120px;
}
@media (max-width: 1160px) {
  .two {
    grid-template-columns: 100%;
  }
  .stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 640px) {
  .metric {
    padding: 15px;
  }
  .stats,
  .two {
    gap: 10px;
  }
  .metric span {
    width: 28px;
    height: 28px;
    border-radius: 9px;
  }
  .metric span svg {
    width: 16px;
    height: 16px;
  }
  .metric strong {
    font-size: 22px;
  }
  .col small {
    font-size: 10px;
  }
  .bars {
    padding-inline: 8px;
  }
}
@media (max-width: 410px) {
  .metric span {
    display: none;
  }
}
</style>
