<script setup lang="ts">
import { ui } from '../i18n'

import { onMounted, ref, onBeforeUnmount } from 'vue'
import { RefreshCw, Database, CalendarClock, Activity, ArrowRight } from '@lucide/vue'
import { api, message } from '../api'
import { dateTime } from '../utils'
import { useWorkspace } from '../stores/workspace'
import type { Audit } from '../types'
type Counts = {
  databaseBytes: number
  snapshotBytes: number
  sources: number
  published: number
  publishing: number
  pending: number
  retrying: number
  done: number
  failed: number
  refreshErrors: number
  schema: number
}
type Status = {
  version: string
  buildRevision?: string
  now: string
  engine: boolean
  worker: boolean
  ready: boolean
  lastTick: number
  inFlight: number
  slots: number
  waiting: number
  counts: Counts
  incidents: Audit[]
}
const ws = useWorkspace()
const health = ref<Status>(),
  busy = ref(false),
  error = ref('')
const size = (v: number) => (v / (1024 * 1024)).toLocaleString('zh-CN', { maximumFractionDigits: 1 }) + ' MiB'
let timer: number
async function refresh() {
  if (busy.value || document.hidden) return
  busy.value = true
  try {
    health.value = await api<Status>('/operations')
    error.value = ''
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => {
  void refresh()
  timer = window.setInterval(refresh, 30000)
})
onBeforeUnmount(() => clearInterval(timer))
</script>
<template>
  <div class="page">
    <div class="title-row">
      <div>
        <h1>{{ ui('运行状态') }}</h1>
        <p>
          {{ ui('每 30 秒更新一次') }}
          <span v-if="health">
            {{ ui('· 采集于 {0} · 平台 v{1}', dateTime(health.now), health.version) }}
            <span v-if="health.buildRevision">{{ ui('· 构建提交 {0}', health.buildRevision) }}</span>
          </span>
        </p>
      </div>
      <button :disabled="busy" @click="refresh">
        <RefreshCw :class="{ spin: busy }" />
        {{ ui('刷新状态') }}
      </button>
    </div>
    <div v-if="error" role="alert" class="alert bad">
      {{ error }}{{ health ? ui('。下方为上次采集结果。') : '' }}
    </div>
    <template v-if="health">
      <section class="panel pad spread wrap">
        <div class="row">
          <span :class="['tag', health.ready ? 'positive' : 'warn']">
            <i class="dot" />
            {{ health.ready ? ui('已就绪') : ui('等待就绪') }}
          </span>
          <b>{{ ui('核心服务') }}</b>
        </div>
        <div class="row wrap">
          <span class="tag positive">
            <i class="dot" />
            {{ ui('PostgreSQL 已连接') }}
          </span>
          <span :class="['tag', health.engine ? 'positive' : 'negative']">
            <i class="dot" />
            Rill {{ health.engine ? ui('在线') : ui('离线') }}
          </span>
          <span :class="['tag', health.worker ? 'positive' : 'warn']">
            <i class="dot" />
            {{ ui('调度器{0}', health.worker ? ui('运行中') : ui('未就绪')) }}
          </span>
        </div>
        <small>
          {{
            ui(
              '调度心跳 {0}',
              health.lastTick ? dateTime(new Date(health.lastTick * 1000).toISOString()) : ui('尚无'),
            )
          }}
        </small>
      </section>
      <div class="grid three">
        <section class="panel pad stack">
          <h3 class="row">
            <Database />
            {{ ui('数据源') }}
          </h3>
          <div class="figure">
            {{ health.counts.published }}
            <small>{{ ui('/ {0} 已发布', health.counts.sources) }}</small>
          </div>
          <div class="spread">
            <small>{{ ui('等待或正在发布') }}</small>
            <b>{{ health.counts.publishing }}</b>
          </div>
          <div class="spread">
            <small>{{ ui('24 小时内刷新或发布失败') }}</small>
            <b :class="{ warn: health.counts.refreshErrors }">{{ health.counts.refreshErrors }}</b>
          </div>
          <button class="link" @click="$router.push('/sources')">
            {{ ui('检查数据源') }}
            <ArrowRight />
          </button>
        </section>
        <section class="panel pad stack">
          <h3 class="row">
            <CalendarClock />
            {{ ui('自动报表') }}
          </h3>
          <div class="figure">
            {{ health.counts.done }}
            <small>{{ ui('份 · 24 小时内已送达') }}</small>
          </div>
          <div class="spread">
            <small>{{ ui('待处理 / 其中等待重试') }}</small>
            <b>{{ health.counts.pending }} / {{ health.counts.retrying }}</b>
          </div>
          <div class="spread">
            <small>{{ ui('24 小时内失败或授权失效') }}</small>
            <b :class="{ warn: health.counts.failed }">{{ health.counts.failed }}</b>
          </div>
          <button class="link" @click="$router.push('/reports?tab=all')">
            {{ ui('查看分发记录') }}
            <ArrowRight />
          </button>
        </section>
        <section class="panel pad stack">
          <h3 class="row">
            <Activity />
            {{ ui('查询与存储') }}
          </h3>
          <div class="figure">
            {{ health.inFlight }}
            <small>{{ ui('/ {0} 正在取数', health.slots) }}</small>
          </div>
          <div class="spread">
            <small>{{ ui('等待取数') }}</small>
            <b>{{ health.waiting }}</b>
          </div>
          <div class="spread">
            <small>{{ ui('平台数据库 / 其中快照') }}</small>
            <b>{{ size(health.counts.databaseBytes) }} / {{ size(health.counts.snapshotBytes) }}</b>
          </div>
          <small>{{ ui('已应用 {0} 个数据库迁移', health.counts.schema) }}</small>
        </section>
      </div>
      <section class="panel">
        <div class="panel-head">
          <h2>
            {{ ui('失败和拒绝记录') }}
            <small>{{ ui('近 24 小时 · 最新 10 条') }}</small>
          </h2>
          <button class="link" @click="$router.push('/audit')">
            {{ ui('打开审计日志') }}
            <ArrowRight />
          </button>
        </div>
        <div v-if="health.incidents.length" class="scroll">
          <table>
            <thead>
              <tr>
                <th>{{ ui('时间') }}</th>
                <th>{{ ui('动作') }}</th>
                <th>{{ ui('对象') }}</th>
                <th>{{ ui('结果') }}</th>
                <th>{{ ui('请求编号') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="event in health.incidents" :key="event.id">
                <td>{{ dateTime(event.createdAt) }}</td>
                <td>{{ event.action }}</td>
                <td class="wrap-cell">{{ event.target || '—' }}</td>
                <td>
                  <span class="tag warn">{{ event.outcome === 'denied' ? ui('拒绝') : ui('失败') }}</span>
                </td>
                <td>{{ event.requestId }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="empty">{{ ui('近 24 小时没有失败或拒绝记录') }}</div>
      </section>
      <div class="panel pad stack tight">
        <div class="spread wrap">
          <h3>{{ ui('可选内网服务') }}</h3>
          <div class="row wrap">
            <span
              v-for="(v, k) in { OIDC: ws.info?.oidc, WeKnora: ws.info?.weknora, 问数模型: ws.info?.model }"
              :key="k"
              class="tag"
            >
              {{ ui(k) }} · {{ v ? ui('已配置') : ui('未配置') }}
            </span>
          </div>
        </div>
        <small>{{ ui('此处只显示配置状态。服务连通性和权限请通过实际登录、知识检索和问数验证。') }}</small>
      </div>
    </template>
  </div>
</template>
<style scoped>
.figure {
  font-size: 30px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}
.figure small {
  font-weight: 400;
}
h3 svg.lucide {
  color: var(--brand);
}
.warn:not(.tag) {
  color: var(--amber-ink, #ad5d12);
}
.stack button.link {
  align-self: flex-start;
}
.spread b {
  overflow-wrap: anywhere;
}
</style>
