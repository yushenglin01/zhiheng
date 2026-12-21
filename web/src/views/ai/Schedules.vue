<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { ref, onMounted, onBeforeUnmount } from 'vue'
import { RefreshCw, Play, Clock3 } from '@lucide/vue'
import { api, confirmAction, message } from '../../api'
import { key } from '../../ai'
import Modal from '../../components/Modal.vue'
import { dateTime } from '../../utils'
type Plan = {
  id: number
  kind: 'cron' | 'flow' | 'report' | 'wiki'
  name: string
  details: string
  revision: number
  nextAt?: string
  canRun: boolean
}
type Live = {
  id: number
  kind: Plan['kind'] | 'agent' | 'trigger'
  name: string
  state: string
  createdAt: string
}
const labels = uiLabels({
  cron: '触发规则',
  flow: '工作流',
  report: '自动报表',
  wiki: '知识加工',
  agent: '数字员工',
  trigger: '触发队列',
})
const stages: Record<string, string> = uiLabels({
  queued: '排队中',
  running: '执行中',
  pending: '等待审批',
  review: '等待审批',
  waiting: '等待依赖',
})
defineEmits<{ close: [] }>()
const plans = ref<Plan[]>([]),
  active = ref<Live[]>([]),
  issue = ref(''),
  info = ref(''),
  busy = ref(false),
  tab = ref('plans')
let timer: number,
  seq = 0
const requestKeys = new Map<string, string>()
async function refresh() {
  const n = ++seq
  try {
    const r = await api<{ plans: Plan[]; active: Live[] }>('/ai/schedules')
    if (n !== seq) return
    plans.value = r.plans
    active.value = r.active
  } catch (e) {
    if (n === seq) {
      issue.value = message(e)
      plans.value = []
      active.value = []
    }
  }
}
async function start(p: Plan) {
  if (busy.value || !p.canRun) return
  const text = {
    cron: '按原规则派发，仍受冷却和限速限制。',
    report: '按原收件范围执行报表投递。',
    flow: '按已发布版本及默认参数执行。',
    wiki: '按当前专题配置加工，使用内网模型时计入额度。',
  }[p.kind]
  if (
    !(await confirmAction(
      ui('立即运行「') + p.name + '」？' + ui(text) + ui(' 后续计划时间保持不变。'),
      ui('确认运行'),
    ))
  )
    return
  busy.value = true
  issue.value = ''
  info.value = ''
  const k = [p.kind, p.id, p.revision].join('/')
  const id = requestKeys.get(k) || key()
  requestKeys.set(k, id)
  try {
    const routes = {
      cron: ['/ai/triggers/' + p.id + '/run', { revision: p.revision, key: id }],
      flow: ['/ai/flows/' + p.id + '/run', { version: p.revision, key: id }],
      report: ['/reports/' + p.id + '/run', {}],
      wiki: ['/knowledge/wiki/' + p.id + '/studio/jobs', { revision: p.revision, kind: 'process' }],
    } as const
    const [path, payload] = routes[p.kind]
    const out = await api<{ id?: number; added?: number }>(path, payload)
    requestKeys.delete(k)
    info.value = out.id
      ? '已提交 #' + out.id + '，可在运行记录中查看最终状态。'
      : '已新增 ' + (out.added || 0) + ' 条报表投递。'
    await refresh()
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => {
  void refresh()
  timer = window.setInterval(() => {
    if (!busy.value && !document.hidden) void refresh()
  }, 7000)
})
onBeforeUnmount(() => {
  seq++
  window.clearInterval(timer)
})
</script>
<template>
  <Modal :title="ui('计划任务')" wide @close="$emit('close')">
    <div class="stack">
      <div class="row wrap">
        <button :class="{ primary: tab === 'plans' }" @click="tab = 'plans'">
          {{ ui('我的计划 {0}', plans.length) }}
        </button>
        <button :class="{ primary: tab === 'active' }" @click="tab = 'active'">
          {{ ui('在途任务 {0}', active.length) }}
        </button>
        <small class="grow">{{ ui('每 7 秒刷新') }}</small>
        <button class="flat" @click="refresh">
          <RefreshCw />
          {{ ui('刷新列表') }}
        </button>
      </div>
      <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
      <div v-if="info" class="alert" role="status">{{ info }}</div>
      <template v-if="tab === 'plans'">
        <p v-if="!plans.length">
          {{ ui('可以新建定时触发规则，或在工作流、自动报表和知识加工中设置计划。') }}
        </p>
        <section class="schedule row wrap" v-for="p in plans" :key="p.kind + p.id">
          <span class="badge"><Clock3 /></span>
          <div class="grow stack">
            <b>{{ p.name }}</b>
            <small>{{ labels[p.kind] }} · {{ p.details }}</small>
          </div>
          <small v-if="p.nextAt">{{ ui('下次 {0}', dateTime(p.nextAt)) }}</small>
          <button :disabled="busy || !p.canRun" @click="start(p)">
            <Play />
            {{ ui('立即运行') }}
          </button>
        </section>
      </template>
      <template v-else>
        <p v-if="!active.length">{{ ui('当前没有在途任务。') }}</p>
        <section class="schedule row wrap" v-for="v in active" :key="v.kind + v.id">
          <b class="grow">{{ v.name }}</b>
          <small>{{ labels[v.kind] }} #{{ v.id }} · {{ dateTime(v.createdAt) }}</small>
          <span class="tag">{{ stages[v.state] || v.state }}</span>
          <router-link
            v-if="v.kind === 'flow' || v.kind === 'agent'"
            :to="v.kind === 'flow' ? '/workflows?tab=mine&run=' + v.id : '/runs?run=' + v.id"
          >
            {{ ui('查看详情') }}
          </router-link>
        </section>
      </template>
    </div>
  </Modal>
</template>
<style scoped>
.schedule {
  border-bottom: 1px solid var(--line);
  padding: 12px 0;
  overflow-wrap: anywhere;
}
.schedule .stack {
  gap: 4px;
}
.schedule .grow {
  flex-basis: 200px;
}
</style>
