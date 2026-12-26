<script setup lang="ts">
import { ui, uiLabels } from '../i18n'

import { ref, onBeforeUnmount, watch, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Plus,
  RefreshCw,
  Play,
  Inbox,
  CalendarClock,
  Activity,
  PenLine,
  Workflow,
  Sparkles,
} from '@lucide/vue'
import { api, message, notifyError, success } from '../api'
import { useWorkspace } from '../stores/workspace'
import { dateTime } from '../utils'
import type { Report, Delivery, ReportResult } from '../types'
import ComposeReport from '../components/ComposeReport.vue'
import MonitorCenter from '../components/MonitorCenter.vue'
import ReportPreview from '../components/ReportPreview.vue'
import Empty from '../components/Empty.vue'
import ReportEditor from '../components/ReportEditor.vue'
import QueryResult from '../components/QueryResult.vue'
import Modal from '../components/Modal.vue'
const route = useRoute(),
  router = useRouter(),
  ws = useWorkspace()
const canCompose = computed(() =>
  ['bi:ask:execute', 'bi:report:create', 'bi:query:execute'].every((code) => ws.can(code)),
)
const tab = computed(() => {
  if (route.query.tab === 'compose' && canCompose.value) return 'compose'
  return route.query.tab === 'inbox' ? 'inbox' : route.query.tab === 'all' && ws.admin ? 'all' : 'list'
})
watch(
  () => route.query.source,
  (source) => {
    if (tab.value === 'compose' && ws.live.some((s) => s.id === Number(source))) ws.selected = Number(source)
  },
  { immediate: true },
)
const reports = ref<Report[]>([]),
  deliveries = ref<Delivery[]>([]),
  active = ref<Report>(),
  show = ref(false)
const result = ref<ReportResult>(),
  selected = ref<Delivery>(),
  running = ref(0),
  busy = ref(false),
  error = ref('')
function when(r: Report) {
  if (!r.scheduled) return ui('手动')
  const rule =
    r.frequency === 'weekly'
      ? ui('每周{0}', ui('一二三四五六日'[r.runDay - 1]))
      : r.frequency === 'monthly'
        ? ui('每月 {0} 日', r.runDay)
        : ui('每日')
  return rule + ' ' + r.runTime
}
const status = uiLabels({
  queued: '排队中',
  running: '计算中',
  done: '已送达',
  failed: '失败',
  denied: '授权失效',
})
let timer: number,
  token = 0
function showTab(v: string) {
  router.replace({ path: '/reports', query: v === 'list' ? {} : { tab: v } })
}
async function load(silent = false) {
  const id = ++token
  clearTimeout(timer)
  error.value = ''
  if (!silent) busy.value = true
  try {
    if (tab.value === 'compose') return
    if (tab.value === 'list') {
      const rows = await api<Report[]>('/reports')
      if (id === token) reports.value = rows
    } else {
      const rows = await api<Delivery[]>('/deliveries' + (tab.value === 'all' ? '?all=1' : ''))
      if (id !== token) return
      deliveries.value = rows
      const pending = rows.some((d) => d.status === 'queued' || d.status === 'running')
      timer = window.setTimeout(() => load(true), pending ? 3500 : 30000)
    }
  } catch (e) {
    if (id === token) error.value = message(e)
  } finally {
    if (id === token) busy.value = false
  }
}
watch(
  tab,
  () => {
    deliveries.value = []
    void load()
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  token++
  clearTimeout(timer)
})
function edit(r?: Report) {
  active.value = r
  show.value = true
  ws.loadPeople().catch(notifyError)
}
async function run(r: Report) {
  running.value = r.id
  try {
    const { added } = await api<{ added: number }>('/reports/' + r.id + '/run', {})
    success(added ? ui('已提交 ') + added + ui(' 份报表') : ui('今天已提交过此版本，无需重复运行'))
    if (r.targets.includes(ws.user!.id)) showTab('inbox')
    else if (ws.admin) showTab('all')
    else await load()
  } catch (e) {
    notifyError(e)
  } finally {
    running.value = 0
  }
}
async function retry(item: Delivery) {
  running.value = item.id
  try {
    await api('/deliveries/' + item.id + '/retry', {})
    await load()
  } catch (e) {
    notifyError(e)
  } finally {
    running.value = 0
  }
}
async function open(d: Delivery) {
  running.value = d.id
  try {
    result.value = await api<ReportResult>('/deliveries/' + d.id)
    selected.value = d
  } catch (e) {
    notifyError(e)
  } finally {
    running.value = 0
  }
}
</script>
<template>
  <div class="page">
    <div class="title-row">
      <div>
        <h1>{{ ui('自动报表') }}</h1>
        <p>
          {{
            tab === 'compose'
              ? ui('描述要看的业务指标、统计期间和分析维度。')
              : ui('按北京时间生成，送达每位收件人的平台收件箱。')
          }}
        </p>
      </div>
      <div class="actions">
        <button v-if="ws.can('ai:flow:receive')" class="flat" @click="router.push('/workflows?tab=inbox')">
          <Workflow />
          {{ ui('工作流收件箱') }}
        </button>
        <button v-if="tab !== 'compose'" :aria-label="ui('刷新列表')" :disabled="busy" @click="load()">
          <RefreshCw :class="{ spin: busy }" />
        </button>
        <button class="primary" :disabled="!ws.live.length" v-if="ws.can('bi:report:create')" @click="edit()">
          <Plus />
          {{ ui('新建报表') }}
        </button>
      </div>
    </div>
    <div class="tabs">
      <button v-if="canCompose" :class="{ selected: tab === 'compose' }" @click="showTab('compose')">
        <Sparkles />
        {{ ui('一句话生成报表') }}
      </button>
      <button
        v-if="ws.can('bi:card:view') && ws.can('bi:query:execute')"
        @click="
          $router.push({ path: '/cards', query: { tab: 'smart', sources: String(ws.source?.id || '') } })
        "
      >
        <Sparkles />
        {{ ui('跨库看板') }}
      </button>
      <button :class="{ selected: tab === 'list' }" @click="showTab('list')">
        <CalendarClock />
        {{ ws.admin ? ui('全部报表') : ui('我的报表') }}
      </button>
      <button :class="{ selected: tab === 'inbox' }" @click="showTab('inbox')">
        <Inbox />
        {{ ui('收件箱') }}
      </button>
      <button v-if="ws.admin" :class="{ selected: tab === 'all' }" @click="showTab('all')">
        <Activity />
        {{ ui('分发记录') }}
      </button>
    </div>
    <MonitorCenter v-if="tab === 'inbox' && ws.can('bi:card:view') && ws.can('bi:query:execute')" />
    <ComposeReport v-if="tab === 'compose'" @saved="showTab('list')" />
    <div class="panel" v-else>
      <Empty v-if="error || busy" :error="error" :busy="busy" />
      <template v-else-if="tab === 'list'">
        <Empty v-if="!ws.live.length" />
        <Empty v-else-if="!reports.length" :text="ui('还没有报表。可在这里新建，或从数据探索保存查询。')" />
        <div v-else class="scroll">
          <table>
            <thead>
              <tr>
                <th>{{ ui('报表名称') }}</th>
                <th>{{ ui('负责人') }}</th>
                <th>{{ ui('统计范围') }}</th>
                <th>{{ ui('生成方式') }}</th>
                <th>{{ ui('收件人') }}</th>
                <th>{{ ui('上次运行') }}</th>
                <th>{{ ui('操作') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in reports" :key="r.id">
                <td class="wrap-cell">
                  <b>{{ r.name }}</b>
                  <br />
                  <small>
                    {{ ws.live.find((s) => s.id === r.sourceId)?.name || ui('数据源不可用') }} · v{{
                      r.revision
                    }}
                  </small>
                </td>
                <td>{{ ws.person(r.ownerId) }}</td>
                <td>
                  {{
                    r.windowMode === 'previous_week'
                      ? ui('上个自然周')
                      : r.windowMode === 'previous_month'
                        ? ui('上个自然月')
                        : r.days === 1
                          ? ui('昨日')
                          : ui('过去 ') + r.days + ui(' 天')
                  }}
                </td>
                <td>
                  <span :class="['tag', { positive: r.scheduled }]">
                    {{ when(r) }}
                  </span>
                </td>
                <td :title="r.targets.map(ws.person).join('、')">{{ ui('{0} 人', r.targets.length) }}</td>
                <td>{{ r.lastDate || '—' }}</td>
                <td>
                  <div class="row">
                    <button class="link" v-if="ws.can('bi:report:update')" @click="edit(r)">
                      <PenLine />
                      {{ ui('编辑') }}
                    </button>
                    <button class="link" :disabled="!!running" v-if="ws.can('bi:report:run')" @click="run(r)">
                      <Play />
                      {{ running === r.id ? ui('提交中') : ui('立即运行') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
      <template v-else>
        <Empty
          v-if="!deliveries.length"
          :text="tab === 'inbox' ? ui('尚未收到报表，请检查是否在收件人列表中。') : ui('暂无分发记录')"
        />
        <div v-else class="scroll">
          <table>
            <thead>
              <tr>
                <th>{{ ui('报表名称') }}</th>
                <th>{{ ui('运行日') }}</th>
                <th v-if="tab === 'all'">{{ ui('收件人') }}</th>
                <th>{{ ui('状态') }}</th>
                <th>{{ ui('尝试次数') }}</th>
                <th>{{ ui('更新时间') }}</th>
                <th>{{ ui('操作') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="d in deliveries" :key="d.id">
                <td class="wrap-cell">
                  <b>{{ d.name }}</b>
                </td>
                <td>{{ d.day }}</td>
                <td v-if="tab === 'all'">{{ d.recipient }}</td>
                <td class="wrap-cell">
                  <span
                    :class="[
                      'tag',
                      d.status === 'done'
                        ? 'positive'
                        : ['failed', 'denied'].includes(d.status)
                          ? 'negative'
                          : 'warn',
                    ]"
                  >
                    <i class="dot" />
                    {{ status[d.status] }}
                  </span>
                  <template v-if="d.detail">
                    <br />
                    <small>{{ d.detail }}</small>
                  </template>
                </td>
                <td>{{ d.attempts }}</td>
                <td>{{ dateTime(d.updatedAt) }}</td>
                <td>
                  <button
                    v-if="d.status === 'done' && d.userId === ws.user?.id"
                    class="link"
                    :disabled="!!running"
                    @click="open(d)"
                  >
                    {{ ui('查看报表') }}
                  </button>
                  <button
                    v-else-if="d.status === 'failed' && ws.can('bi:report:retry')"
                    class="link"
                    :disabled="!!running"
                    @click="retry(d)"
                  >
                    {{ ui('重新生成') }}
                  </button>
                  <small v-else>—</small>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </div>
    <small v-if="tab === 'list'">
      {{ ui('同一版本每天只为每位收件人生成一份。将生成方式改为手动即可暂停定时分发。') }}
    </small>
    <small v-else-if="tab !== 'compose'">{{ ui('仅显示最近 100 条记录。只有本人能打开自己的报表。') }}</small>
    <ReportEditor
      v-if="show"
      :item="active"
      @close="show = false"
      @saved="
        () => {
          show = false
          showTab('list')
          load()
        }
      "
    />
    <Modal
      v-if="selected && result"
      :title="selected.name + ' · ' + selected.day"
      wide
      @close="selected = undefined"
    >
      <ReportPreview v-if="result.layout" :data="result" />
      <QueryResult v-else :data="result" report />
    </Modal>
  </div>
</template>
