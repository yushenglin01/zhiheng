<script setup lang="ts">
import { ui } from '../i18n'

import { ref, computed, watch } from 'vue'
import { Play, RotateCcw, BookOpenText } from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
import { api, message } from '../api'
import { blankPlan, period, aggs } from '../utils'
import type { Result, Plan } from '../types'
import SourceSelect from '../components/SourceSelect.vue'
import PlanFields from '../components/PlanFields.vue'
import QueryResult from '../components/QueryResult.vue'
import ReportEditor from '../components/ReportEditor.vue'
import Empty from '../components/Empty.vue'
import Modal from '../components/Modal.vue'
const ws = useWorkspace(),
  result = ref<Result>(),
  plan = ref<Plan>(blankPlan())
const busy = ref(false),
  error = ref(''),
  modal = ref('')
const pending = computed(
  () =>
    result.value &&
    Object.keys(plan.value).some(
      (k) => String(result.value?.plan[k as keyof Plan]) !== String(plan.value[k as keyof Plan]),
    ),
)
let token = 0
function reset() {
  token++
  result.value = undefined
  error.value = ''
  busy.value = false
  const s = ws.source
  if (!s) return
  plan.value = {
    ...blankPlan(),
    ...period(14, s.to),
    sourceId: s.id,
    group: s.spec.dimensions[0]?.key || 'day',
    metrics: s.spec.metrics.slice(0, 4).map((m) => m.key),
  }
}
function change(n: number) {
  if (ws.source) Object.assign(plan.value, period(n, ws.source.to))
}
async function run() {
  if (!ws.source || busy.value) return
  const id = ++token
  busy.value = true
  error.value = ''
  try {
    const v = await api<Result>('/query', { ...plan.value, version: ws.source.currentId })
    if (token === id) result.value = v
  } catch (e) {
    if (token === id) {
      error.value = message(e)
      result.value = undefined
    }
  } finally {
    if (token === id) busy.value = false
  }
}
watch(
  () => ws.source?.currentId,
  () => {
    reset()
    void run()
  },
  { immediate: true },
)
</script>
<template>
  <div class="page">
    <div class="title-row">
      <div>
        <h1>{{ ui('数据探索') }}</h1>
        <p>{{ ui('选择指标与时间，按授权维度查看明细。') }}</p>
      </div>
      <div class="actions">
        <SourceSelect />
        <button v-if="ws.source" @click="modal = 'dictionary'">
          <BookOpenText />
          {{ ui('指标字典') }}
        </button>
      </div>
    </div>
    <Empty v-if="!ws.source" class="panel" />
    <template v-else>
      <form class="panel pad stack" @submit.prevent="run">
        <div class="filters dates">
          <label>
            {{ ui('开始日期') }}
            <input v-model="plan.from" type="date" required />
          </label>
          <label>
            {{ ui('结束日期') }}
            <input v-model="plan.to" type="date" :min="plan.from" required />
          </label>
          <div class="actions">
            <button
              v-for="n in [7, 14, 30, 90]"
              :key="n"
              :class="[
                'btn-sm',
                { secondary: plan.to === ws.source.to && period(n, ws.source.to).from === plan.from },
              ]"
              type="button"
              @click="change(n)"
            >
              {{ ui('近 {0} 天', n) }}
            </button>
          </div>
          <small>{{ ui('数据覆盖 {0} 至 {1}', ws.source.from, ws.source.to) }}</small>
        </div>
        <PlanFields v-model="plan" :source="ws.source" />
        <div class="spread wrap">
          <small>{{ ui('仅可见{0}的已授权指标 · 最多 500 组', ws.scopeLabel) }}</small>
          <div class="actions">
            <button type="button" @click="reset">
              <RotateCcw />
              {{ ui('重置') }}
            </button>
            <button class="primary" :disabled="busy || !plan.metrics.length">
              <Play />
              {{ busy ? ui('查询中…') : ui('运行查询') }}
            </button>
          </div>
        </div>
      </form>
      <div v-if="pending" class="alert">
        {{ ui('查询条件有变，下方仍是上次结果。请运行查询后再导出或创建报表。') }}
      </div>
      <QueryResult v-if="result && !error" :data="result" @save="modal = 'report'" />
      <Empty v-else class="panel" :text="ui('设置条件后运行查询')" :busy="busy" :error="error">
        <button v-if="error" @click="ws.loadSources().then(() => run())">{{ ui('刷新并重试') }}</button>
      </Empty>
      <ReportEditor
        v-if="modal === 'report' && result"
        :initial-plan="result.plan"
        @saved="modal = ''"
        @close="modal = ''"
      />
      <Modal v-if="modal === 'dictionary'" wide :title="ui('指标字典')" @close="modal = ''">
        <div class="stack">
          <div class="row">
            <h3>{{ ws.source.name }}</h3>
            <span class="tag positive">v{{ ws.source.currentId }}</span>
          </div>
          <div class="scroll">
            <table>
              <thead>
                <tr>
                  <th>{{ ui('指标') }}</th>
                  <th>{{ ui('编码') }}</th>
                  <th>{{ ui('聚合') }}</th>
                  <th>{{ ui('单位') }}</th>
                  <th>{{ ui('业务说明') }}</th>
                  <th>{{ ui('别名') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="m in ws.source.spec.metrics" :key="m.key">
                  <td>{{ m.name }}</td>
                  <td>{{ m.key }}</td>
                  <td>{{ aggs[m.agg] }}</td>
                  <td>{{ m.unit || '—' }}</td>
                  <td class="wrap-cell">{{ m.note || '—' }}</td>
                  <td class="wrap-cell">{{ m.aliases || '—' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="row wrap" v-if="ws.source.spec.dimensions?.length">
            <b>{{ ui('分组与筛选维度') }}</b>
            <span class="tag" v-for="d in ws.source.spec.dimensions" :key="d.key">
              {{ d.name }} {{ d.aliases }}
            </span>
          </div>
        </div>
      </Modal>
    </template>
  </div>
</template>
<style scoped>
.dates {
  gap: 14px;
  align-items: flex-end;
}
.dates > .actions {
  padding-block: 4px;
}
.dates > small {
  padding-bottom: 9px;
}
@media (max-width: 680px) {
  .dates > .actions {
    flex-basis: 100%;
  }
  .dates > small {
    padding: 0;
  }
}
</style>
