<script setup lang="ts">
import { ui } from '../i18n'

import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { Plug, Database, FileSpreadsheet, RefreshCw, Plus, Layers3 } from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
import { api, success, message, notifyError } from '../api'
import { isBusy, phases, dateTime, readFile } from '../utils'
import { databaseNames, type Source } from '../types'
import Connections from '../components/Connections.vue'
import SourceEditor from '../components/SourceEditor.vue'
import Empty from '../components/Empty.vue'
import Modal from '../components/Modal.vue'
const ws = useWorkspace(),
  router = useRouter()
const connections = ref(false),
  show = ref(false),
  busy = ref(false),
  error = ref(''),
  selected = ref<Source>(),
  action = ref<'refresh' | 'schedule' | 'freshness'>('refresh'),
  csv = ref(''),
  minutes = ref(0),
  warnHours = ref(0),
  stopHours = ref(0)
function configure(id: number) {
  void router.push({ path: '/metrics', query: { id } })
}
async function created(id: number) {
  show.value = false
  try {
    await ws.loadSources()
    success(ui('数据源已接入'))
    if (ws.can('data:metric:view')) configure(id)
  } catch (e) {
    notifyError(e)
  }
}
function edit(s: Source, next: 'refresh' | 'schedule' | 'freshness') {
  selected.value = s
  action.value = next
  error.value = ''
  csv.value = ''
  minutes.value = s.refreshMinutes
  warnHours.value = s.warnHours ?? 0
  stopHours.value = s.stopHours ?? 0
}
async function pick(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  csv.value = ''
  error.value = ''
  if (!file) return
  busy.value = true
  try {
    csv.value = await readFile(file)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function update() {
  const s = selected.value
  if (!s || busy.value) return
  busy.value = true
  error.value = ''
  try {
    const sched = action.value === 'schedule'
    const timing = action.value === 'freshness'
    await api(
      '/sources/' + s.id + '/' + action.value,
      {
        revision: s.revision,
        ...(sched
          ? { minutes: minutes.value }
          : timing
            ? { freshness: { warnHours: warnHours.value, stopHours: stopHours.value } }
            : { csv: csv.value }),
      },
      sched || timing ? 'PUT' : 'POST',
    )
    selected.value = undefined
    csv.value = ''
    success(
      timing
        ? ui('已保存时效设置')
        : sched
          ? ui('已更新周期')
          : s.currentId
            ? ui('刷新已提交，发布成功后切换数据')
            : ui('已更新未发布的快照'),
    )
    await ws.loadSources()
  } catch (e) {
    error.value = message(e)
    if (!selected.value) notifyError(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="page">
    <div class="title-row">
      <div>
        <h1>{{ ui('数据源') }}</h1>
        <p>{{ ui('接入只读视图或文件，管理快照刷新与发布状态。') }}</p>
      </div>
      <div class="actions">
        <button :aria-label="ui('刷新列表')" @click="ws.loadSources().catch(notifyError)">
          <RefreshCw />
        </button>
        <button v-if="ws.can('data:connection:view')" @click="connections = true">
          <Plug />
          {{ ui('连接管理') }}
        </button>
        <button v-if="ws.can('data:source:create')" class="primary" @click="show = true">
          <Plus />
          {{ ui('接入数据源') }}
        </button>
      </div>
    </div>
    <Connections v-if="connections" @close="connections = false" />
    <div class="panel">
      <Empty v-if="!ws.sources.length" :text="ui('还没有数据源，请先接入业务数据库或 CSV。')" />
      <div v-else class="scroll">
        <table>
          <thead>
            <tr>
              <th>{{ ui('数据源') }}</th>
              <th>{{ ui('最新进度') }}</th>
              <th>{{ ui('生效版本') }}</th>
              <th>{{ ui('数据区间') }}</th>
              <th>{{ ui('刷新方式') }}</th>
              <th>{{ ui('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="s in ws.sources.filter((v) => v.permissions?.includes('data:source:view') ?? v.editable)"
              :key="s.id"
            >
              <td class="wrap-cell">
                <div class="row">
                  <div class="source-icon">
                    <component :is="s.kind === 'csv' ? FileSpreadsheet : Database" />
                  </div>
                  <div>
                    <b>{{ s.name }}</b>
                    <br />
                    <small>{{ s.kind === 'csv' ? 'CSV' : databaseNames[s.kind] }} · #{{ s.id }}</small>
                  </div>
                </div>
              </td>
              <td class="wrap-cell">
                <span
                  :class="[
                    'tag',
                    s.latest?.phase === 'ready'
                      ? 'positive'
                      : s.latest?.phase === 'failed'
                        ? 'negative'
                        : s.latest
                          ? 'warn'
                          : '',
                  ]"
                >
                  <i class="dot" />
                  {{ s.latest ? phases[s.latest.phase] : ui('待配置') }}
                </span>
                <template v-if="s.latest?.detail">
                  <br />
                  <small>{{ s.latest.detail }}</small>
                </template>
              </td>
              <td>
                <template v-if="s.currentId">
                  <b>v{{ s.currentId }}</b>
                  {{ ui('· {0} 个指标', s.spec.metrics.length) }}
                  <br />
                  <small>{{ ui('{0} 行', s.rowCount?.toLocaleString()) }}</small>
                </template>
                <small v-else>{{ ui('尚未生效') }}</small>
              </td>
              <td>
                <template v-if="s.currentId">
                  {{ ui('{0} 至 {1}', s.from, s.to) }}
                  <br />
                  <small>{{ ui('采集于 {0}', dateTime(s.asOf)) }}</small>
                  <template v-if="s.lastReadAt">
                    <br />
                    <small>{{ ui('最近读取成功 {0}', dateTime(s.lastReadAt)) }}</small>
                  </template>
                </template>
                <span v-else>—</span>
              </td>
              <td>
                {{ s.refreshMinutes ? ui('每 ') + s.refreshMinutes + ui(' 分钟') : ui('手动') }}
                <br />
                <button
                  v-if="
                    s.kind !== 'csv' &&
                    s.currentId &&
                    (s.permissions?.includes('data:source:schedule') ?? ws.can('data:source:schedule'))
                  "
                  class="link"
                  :disabled="isBusy(s.latest?.phase)"
                  @click="edit(s, 'schedule')"
                >
                  {{ ui('设置周期') }}
                </button>
                <button
                  v-if="
                    s.currentId &&
                    (s.permissions?.includes('data:source:schedule') ?? ws.can('data:source:schedule'))
                  "
                  class="link"
                  :disabled="isBusy(s.latest?.phase)"
                  @click="edit(s, 'freshness')"
                >
                  {{ ui('数据时效') }}
                </button>
              </td>
              <td>
                <div class="row">
                  <button
                    v-if="s.permissions?.includes('data:metric:view') ?? ws.can('data:metric:view')"
                    class="link"
                    @click="configure(s.id)"
                  >
                    <Layers3 />
                    {{ ui('指标配置') }}
                  </button>
                  <button
                    class="link"
                    :disabled="isBusy(s.latest?.phase)"
                    v-if="s.permissions?.includes('data:source:refresh') ?? ws.can('data:source:refresh')"
                    @click="edit(s, 'refresh')"
                  >
                    {{ s.kind === 'csv' ? ui('更新文件') : ui('立即刷新') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
    <div class="grid">
      <div class="stack tight panel pad">
        <h3 class="row">
          <Database />
          {{ ui('业务数据库') }}
        </h3>
        <p class="text-muted">
          {{
            ui(
              '支持 PostgreSQL、MySQL、MariaDB 和 ClickHouse。按表或视图拉取只读快照。已登记 {0} 个连接。',
              ws.aliases.length,
            )
          }}
        </p>
      </div>
      <div class="stack tight panel pad">
        <h3 class="row">
          <FileSpreadsheet />
          {{ ui('CSV 文件') }}
        </h3>
        <p class="text-muted">
          {{ ui('上传 UTF-8 文件。更新时需保持字段名称、顺序和类型一致，校验通过后整批替换。') }}
        </p>
      </div>
    </div>
    <SourceEditor v-if="show" @close="show = false" @created="created" />
    <Modal
      v-if="selected"
      :title="
        action === 'freshness' ? ui('数据时效') : action === 'schedule' ? ui('设置刷新周期') : ui('刷新数据')
      "
      @close="!busy && (selected = undefined)"
    >
      <form id="source-update" class="stack" @submit.prevent="update">
        <h3 class="break">{{ selected.name }}</h3>
        <template v-if="action === 'freshness'">
          <p class="text-muted">
            {{
              ui(
                '从最新业务日结束时（北京时间次日零点）开始计时。仅用于滚动看板的业务表，不影响固定区间和已有任务。',
              )
            }}
          </p>
          <label>
            {{ ui('延迟提醒（小时）') }}
            <input v-model.number="warnHours" type="number" min="0" max="8760" required />
          </label>
          <label>
            {{ ui('暂停新派单（小时）') }}
            <input v-model.number="stopHours" type="number" min="0" max="8760" required />
          </label>
          <small>{{ ui('填 0 关闭相应功能。开启暂停派单时，须先设置提醒，暂停时间不能早于提醒。') }}</small>
        </template>
        <template v-else-if="action === 'schedule'">
          <label>
            {{ ui('间隔分钟数') }}
            <input v-model.number="minutes" type="number" min="0" max="10080" required />
          </label>
          <small>{{ ui('支持 15 至 10080 分钟，设为 0 停用。') }}</small>
        </template>
        <template v-else>
          <label v-if="selected.kind === 'csv'">
            {{ ui('选择完整的新文件') }}
            <input type="file" accept=".csv,text/csv" required @change="pick" />
          </label>
          <p class="alert">
            {{ ui('用新快照替换现有数据。已发布的指标保持当前口径，失败时原版本仍可用。') }}
          </p>
        </template>
      </form>
      <template #footer>
        <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
        <button :disabled="busy" @click="selected = undefined">{{ ui('取消') }}</button>
        <button
          class="primary"
          form="source-update"
          :disabled="busy || (action === 'refresh' && selected.kind === 'csv' && !csv)"
        >
          {{
            action === 'freshness'
              ? ui('保存时效设置')
              : action === 'schedule'
                ? ui('保存周期')
                : ui('确认刷新')
          }}
        </button>
      </template>
    </Modal>
  </div>
</template>
<style scoped>
.source-icon {
  background: var(--tint);
  color: var(--brand);
  display: grid;
  place-items: center;
  flex: none;
  border-radius: 10px;
  width: 36px;
  height: 36px;
}
.stack.tight p {
  font-size: 13px;
  line-height: 1.85;
}
.stack.tight svg {
  color: var(--brand);
}
</style>
