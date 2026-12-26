<script setup lang="ts">
import { ui } from '../i18n'

import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Sparkles } from '@lucide/vue'
import SmartDashboards from '../components/SmartDashboards.vue'
import MonitorCenter from '../components/MonitorCenter.vue'
import { ArrowUpToLine, Expand, Plus, RefreshCw, Trash2, PanelsTopLeft } from '@lucide/vue'
import type { Card, Result } from '../types'
import { api, message, notifyError, confirmAction, success } from '../api'
import { useWorkspace } from '../stores/workspace'
import { fmt } from '../utils'
import ResultTable from '../components/ResultTable.vue'
import TrendChart from '../components/TrendChart.vue'
import Ranking from '../components/Ranking.vue'
import QueryResult from '../components/QueryResult.vue'
import Modal from '../components/Modal.vue'
import ReportEditor from '../components/ReportEditor.vue'
const ws = useWorkspace()
const route = useRoute()
const smart = computed(() => route.query.tab === 'smart' && ws.can('bi:query:execute'))
interface Tile extends Card {
  result?: Result
  issue?: string
  active: number
}
const items = ref<Tile[]>([]),
  detail = ref<Tile>(),
  editor = ref(false)
const busy = ref(false),
  error = ref(''),
  changing = ref(false)
const catalog = computed(() => ws.live.map((s) => s.id + '-' + s.currentId).join())
let generation = 0
function dim(c: Card) {
  return ws.live
    .find((v) => v.id === c.query?.sourceId)
    ?.spec.dimensions.find((d) => d.key === c.query?.group)?.name
}
async function load() {
  const id = ++generation
  busy.value = true
  editor.value = false
  detail.value = undefined
  items.value = []
  error.value = ''
  try {
    const list = await api<Card[]>('/cards')
    if (id !== generation) return
    items.value = list.map((card) => ({ ...card, active: 0 }))
    const queue = [...items.value]
    async function next() {
      while (queue.length && id === generation) {
        const card = queue.shift()
        if (!card?.query) continue
        try {
          const r = await api<Result>('/query', { ...card.query, version: card.version })
          if (id === generation) card.result = r
        } catch (e) {
          if (id === generation) card.issue = message(e)
        }
      }
    }
    await Promise.all([next(), next(), next()])
  } catch (e) {
    if (id === generation) error.value = message(e)
  } finally {
    if (id === generation) busy.value = false
  }
}
async function change(c: Tile, remove = false) {
  if (changing.value) return
  changing.value = true
  try {
    if (remove && !(await confirmAction(ui('仅从个人看板移除此卡片，不影响数据源和报表。'), ui('移除卡片'))))
      return
    await api('/cards/' + c.id + (remove ? '' : '/top'), {}, remove ? 'DELETE' : 'POST')
    const others = items.value.filter((v) => v.id !== c.id)
    items.value = remove ? others : [c, ...others]
    if (remove) success(ui('卡片已移除'))
  } catch (e) {
    notifyError(e)
  } finally {
    changing.value = false
  }
}
watch(
  [catalog, smart],
  () => {
    if (!smart.value) void load()
    else generation++
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  generation++
})
</script>
<template>
  <SmartDashboards v-if="smart" />
  <div v-else class="page">
    <div class="title-row">
      <div>
        <h1>{{ ui('我的看板') }}</h1>
        <p>{{ ui('按当前权限查询最新已发布的快照 · 已添加 {0} / 12 张卡片', items.length) }}</p>
      </div>
      <div class="actions">
        <button :disabled="busy" @click="load">
          <RefreshCw :class="{ spin: busy }" />
          {{ ui('刷新') }}
        </button>
        <button v-if="ws.can('bi:query:execute')" class="primary" @click="$router.push('/cards?tab=smart')">
          <Sparkles />
          {{ ui('智能看板') }}
        </button>
        <button @click="$router.push('/explore')">
          <Plus />
          {{ ui('从探索添加') }}
        </button>
      </div>
    </div>
    <MonitorCenter v-if="ws.can('bi:report:view') && ws.can('bi:query:execute')" />
    <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
    <div v-else-if="!items.length" class="panel start stack">
      <PanelsTopLeft />
      <h2>{{ busy ? ui('正在加载看板…') : ui('把常用分析放在一起') }}</h2>
      <p v-if="!busy" class="text-muted">{{ ui('在智能问数或数据探索中，点击结果上的「加入看板」。') }}</p>
      <button v-if="!busy && ws.can('bi:ask:execute')" class="secondary" @click="$router.push('/ask')">
        {{ ui('前往智能问数') }}
      </button>
    </div>
    <div v-else class="grid board">
      <article v-for="(c, index) in items" :key="c.id" class="panel">
        <div class="panel-head">
          <div class="stack tight grow">
            <h2 class="ellipsis" :title="c.title">{{ c.title }}</h2>
            <small v-if="c.result">{{ c.result.sourceName }} · {{ c.result.scope }} · v{{ c.version }}</small>
          </div>
          <div class="actions tight">
            <button
              v-if="index && ws.can('bi:card:update')"
              class="icon"
              :disabled="changing"
              :aria-label="ui('置顶')"
              :title="ui('置顶')"
              @click="change(c)"
            >
              <ArrowUpToLine />
            </button>
            <button
              v-if="c.result"
              class="icon"
              :aria-label="ui('查看详情')"
              :title="ui('查看详情')"
              @click="detail = c"
            >
              <Expand />
            </button>
            <button
              class="icon"
              v-if="ws.can('bi:card:delete')"
              :aria-label="ui('移除卡片')"
              :title="ui('移除卡片')"
              :disabled="changing"
              @click="change(c, true)"
            >
              <Trash2 />
            </button>
          </div>
        </div>
        <div v-if="!c.query" class="empty">{{ ui('当前卡片已失效，请重新查询后添加。') }}</div>
        <div v-else-if="c.issue" class="alert bad">{{ c.issue }}</div>
        <div v-else-if="!c.result" class="empty">{{ ui('正在查询…') }}</div>
        <template v-else>
          <div class="meta row wrap">
            <span class="tag">{{ c.days ? ui('滚动 ') + c.days + ui(' 天') : ui('固定区间') }}</span>
            <small>
              {{ ui('{0} 至 {1}', c.query.from, c.query.to) }}
              <template v-if="c.query.filterBy">· {{ c.query.filterValue }}</template>
            </small>
          </div>
          <template v-if="c.layout === 'chart'">
            <div class="row wrap switch">
              <select v-model="c.active" :aria-label="ui('显示指标')">
                <option v-for="(m, i) in c.result.metrics" :key="m.key" :value="i">
                  {{ m.name }}{{ m.unit ? '（' + m.unit + '）' : '' }}
                </option>
              </select>
              <b>{{ fmt(c.result.total[c.result.metrics[c.active].key], c.result.metrics[c.active]) }}</b>
              <small>
                {{ c.query.group === 'day' ? ui('区间整体') : (dim(c) || ui('分组')) + ui('排行 · 前 5') }}
              </small>
            </div>
            <div class="trend" v-if="c.query.group === 'day'">
              <TrendChart :rows="c.result.rows" :metrics="[c.result.metrics[c.active]]" :height="234" />
            </div>
            <Ranking v-else :data="c.result" :metric="c.result.metrics[c.active]" />
          </template>
          <ResultTable
            v-else-if="c.layout === 'table'"
            :data="c.result"
            :group-name="dim(c)"
            :page-size="5"
          />
          <div v-else class="totals">
            <div v-for="m in c.result.metrics" :key="m.key" class="stack tight">
              <small>{{ m.name }}{{ m.unit ? '（' + m.unit + '）' : '' }}</small>
              <b>{{ fmt(c.result.total[m.key], m) }}</b>
            </div>
          </div>
        </template>
      </article>
    </div>
    <Modal v-if="detail?.result && !editor" wide :title="detail.title" @close="detail = undefined">
      <QueryResult :data="detail.result" @save="editor = true" />
    </Modal>
    <ReportEditor
      v-if="detail?.result && editor"
      :initial-plan="detail.result.plan"
      @close="editor = false"
      @saved="
        () => {
          editor = false
          detail = undefined
        }
      "
    />
  </div>
</template>
<style scoped>
.board {
  gap: 18px;
  align-items: start;
}
.panel-head .grow {
  min-width: 80px;
  flex: 1;
}
.start {
  text-align: center;
  align-items: center;
  padding: 72px 24px;
}
.start svg.lucide {
  width: 44px;
  height: 44px;
  color: var(--brand);
}
.meta,
.switch {
  padding: 0 22px 17px;
}
.switch select {
  width: auto;
  max-width: 100%;
  height: 33px;
}
.switch b {
  font-size: 21px;
  font-variant-numeric: tabular-nums;
}
.trend {
  padding: 0 16px 18px;
}
.totals {
  padding: 7px 22px 25px;
  display: grid;
  gap: 18px;
  grid-template-columns: repeat(auto-fit, minmax(min(180px, 100%), 1fr));
}
.totals b {
  font-size: 25px;
  overflow-wrap: anywhere;
}
article {
  min-width: 0;
  overflow: hidden;
}
article > .alert {
  margin: 0 20px 24px;
}
</style>
