<script setup lang="ts">
import { ui } from '../i18n'

import { ref, watch, computed, nextTick } from 'vue'
import {
  Sparkles,
  ArrowUpRight,
  ListFilter,
  CalendarDays,
  ArrowUp,
  Plus,
  Trash2,
  History,
  MessagesSquare,
  ChartSpline,
  BookOpen,
  ShieldCheck,
  LoaderCircle,
  Database,
} from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
import { api, confirmAction, message, notifyError } from '../api'
import { dateTime, questionPeriod, fmt } from '../utils'
import type { Chat, Plan, ResponseItem, Result, Evidence } from '../types'
import Modal from '../components/Modal.vue'
import SourceSelect from '../components/SourceSelect.vue'
import Empty from '../components/Empty.vue'
import QueryResult from '../components/QueryResult.vue'
import ReportEditor from '../components/ReportEditor.vue'
import SearchResults from '../components/SearchResults.vue'
import MetricChoice from '../components/MetricChoice.vue'
import type { Answers, Clarification } from '../bi'
const ws = useWorkspace()
const clarification = ref<{ prompt: Clarification; question: string; answers: Answers }>()
const chats = ref<Chat[]>([]),
  items = ref<ResponseItem[]>([]),
  thread = ref(0),
  draft = ref(''),
  pending = ref(''),
  busy = ref(false),
  error = ref(''),
  history = ref(false)
const report = ref<Plan>(),
  mode = ref<'data' | 'knowledge'>('data'),
  hits = ref<Evidence>(),
  lastQuery = ref('')
const timeline = ref<HTMLElement>(),
  tokensOpen = ref(false),
  field = ref<HTMLInputElement>()
let token = 0
const prompts = computed(() => {
  if (mode.value === 'knowledge') return ['指标口径', '复核', '新增用户']
  const s = ws.source
  if (!s) return []
  const m = s.spec.metrics,
    d = s.spec.dimensions[0]
  const time = (n: number) => questionPeriod(n, s.to)
  return [
    time(7) + (d ? '按' + d.name + '查看' : '的') + m[0].name,
    time(14) + (m[1] || m[0]).name + '趋势',
    s.to + ' 的' + (m[2] || m[0]).name + '是多少？',
  ]
})
async function scroll() {
  await nextTick()
  if (!timeline.value) return
  const node = timeline.value
  const target = node.lastElementChild
  if (!target) return
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  const y = node.scrollTop + target.getBoundingClientRect().top - node.getBoundingClientRect().top - 8
  node.scrollTo({ top: Math.max(0, y), behavior: reduced ? 'instant' : 'smooth' })
}
async function list() {
  const source = ws.source
  if (!source) return
  try {
    const rows = await api<Chat[]>('/chats?sourceId=' + source.id)
    if (ws.source?.id === source.id) chats.value = rows
  } catch (e) {
    notifyError(e)
  }
}
function fresh() {
  tokensOpen.value = false
  clarification.value = undefined
  token++
  busy.value = false
  thread.value = 0
  items.value = []
  error.value = ''
  draft.value = ''
  pending.value = ''
  hits.value = undefined
  history.value = false
  lastQuery.value = ''
}
function switchTo(v: 'data' | 'knowledge') {
  if (mode.value !== v) {
    mode.value = v
    fresh()
  }
}
async function choose(id: number) {
  fresh()
  thread.value = id
  const t = token
  busy.value = true
  try {
    const rows = await api<ResponseItem[]>('/chats/' + id)
    if (t === token) {
      items.value = rows
      void scroll()
    }
  } catch (e) {
    if (t === token) error.value = message(e)
  } finally {
    if (t === token) busy.value = false
  }
}
async function remove(id: number) {
  if (!(await confirmAction(ui('删除会话及其全部问答记录？'), ui('删除会话')))) return
  try {
    await api('/chats/' + id, {}, 'DELETE')
    if (thread.value === id) fresh()
    await list()
  } catch (e) {
    notifyError(e)
  }
}
function answerChoice(key: string) {
  const next = clarification.value
  if (next) void send(next.question, { ...next.answers, [next.prompt.term]: key })
}
async function send(text = draft.value, answers: Answers = {}) {
  const question = text.trim()
  if (!question || busy.value) return
  const t = ++token
  clarification.value = undefined
  tokensOpen.value = false
  pending.value = question
  error.value = ''
  draft.value = ''
  busy.value = true
  history.value = false
  void scroll()
  try {
    if (mode.value === 'knowledge') {
      const data = await api<Evidence>('/search', { query: question, answer: true })
      if (t === token) {
        hits.value = data
        lastQuery.value = question
      }
    } else if (ws.source) {
      const data = await api<ResponseItem | { clarification: Clarification }>('/ask', {
        sourceId: ws.source.id,
        question,
        answers,
        version: ws.source.currentId,
        interactive: true,
        conversationId: thread.value,
      })
      if (t !== token) return
      if ('clarification' in data) {
        clarification.value = { prompt: data.clarification, question, answers }
        return
      }
      thread.value = data.conversation!.id
      items.value.push(data)
      void list()
    }
  } catch (e) {
    if (t === token) {
      error.value = message(e)
      draft.value = question
    }
  } finally {
    if (t === token) {
      busy.value = false
      pending.value = ''
      void scroll()
      field.value?.focus({ preventScroll: true })
    }
  }
}
async function retrieve(item: ResponseItem) {
  try {
    item.result = await api<Result>('/query', { ...item.plan, version: item.message.version })
  } catch (e) {
    notifyError(e)
  }
}
watch(
  [() => ws.source?.id, () => ws.source?.currentId],
  () => {
    chats.value = []
    fresh()
    void list()
  },
  { immediate: true },
)
watch(
  () => ws.question,
  (q) => {
    if (q && ws.source) {
      mode.value = 'data'
      fresh()
      ws.question = ''
      void send(q)
    }
  },
  { immediate: true },
)
</script>
<template>
  <div class="page assistant">
    <div class="title-row">
      <div class="row heading">
        <h1>{{ ui('智能问数') }}</h1>
        <span class="scope">
          <ShieldCheck />
          {{ ws.scopeLabel }}
        </span>
      </div>
      <div class="actions">
        <SourceSelect v-if="mode === 'data'" />
        <button
          v-if="
            mode === 'data' &&
            ws.source &&
            ws.can('bi:report:view') &&
            ws.can('bi:report:create') &&
            ws.can('bi:query:execute')
          "
          class="btn-sm"
          @click="$router.push({ path: '/reports', query: { tab: 'compose', source: ws.source.id } })"
        >
          {{ ui('一句话生成报表') }}
        </button>
        <button v-if="mode === 'data'" :aria-label="ui('历史会话')" @click="history = !history">
          <History />
          {{ ui('历史') }}
        </button>
        <button class="primary" @click="fresh">
          <Plus />
          {{ ui('新会话') }}
        </button>
      </div>
    </div>
    <Modal v-if="mode === 'data' && history" :title="ui('历史会话')" @close="history = false">
      <section class="stack tight recent">
        <p v-if="!chats.length" class="text-muted">{{ ui('还没有问数记录。发送一个问题试试。') }}</p>
        <div v-for="c in chats" :key="c.id" class="spread">
          <button :class="['flat', 'grow', { secondary: thread === c.id }]" @click="choose(c.id)">
            <MessagesSquare />
            <span class="ellipsis">{{ c.title }}</span>
          </button>
          <small>{{ dateTime(c.updatedAt) }}</small>
          <button
            class="icon danger-text"
            v-if="ws.can('bi:chat:delete')"
            :aria-label="ui('删除会话')"
            @click="remove(c.id)"
          >
            <Trash2 />
          </button>
        </div>
      </section>
    </Modal>
    <div class="chat">
      <div ref="timeline" class="timeline" :aria-label="ui('对话内容')" tabindex="0">
        <Empty v-if="!ws.source && mode === 'data'" class="panel" />
        <div v-else-if="!items.length && !busy && !hits && !error && !clarification" class="welcome">
          <img src="/mark.svg" :alt="ui('知衡')" width="48" height="48" />
          <h2>{{ mode === 'data' ? ui('今天想分析什么？') : ui('想查找哪些知识？') }}</h2>
          <p>
            {{
              mode === 'data'
                ? ui('从一个业务问题开始，你可以继续按日期和维度追问。')
                : ws.info?.weknora
                  ? ui('搜索平台文档和已授权的 WeKnora 知识库。')
                  : ui('从你有权阅读的平台文档中检索原文。')
            }}
          </p>
          <div class="prompts">
            <button v-for="(q, i) in prompts" :key="q" @click="send(q)">
              <span class="row">
                <component
                  :is="mode === 'knowledge' ? BookOpen : [ListFilter, ChartSpline, CalendarDays][i]"
                />
                {{
                  mode === 'knowledge' ? ui('查知识') : [ui('分组对比'), ui('趋势分析'), ui('单日查询')][i]
                }}
                <ArrowUpRight />
              </span>
              {{ q }}
            </button>
          </div>
        </div>
        <div v-for="it in items" :key="it.message.id" class="stack turn">
          <div class="q">{{ it.message.question }}</div>
          <div class="response">
            <img width="23" height="23" src="/mark.svg" :alt="ui('知衡')" />
            <div class="grow">
              <p v-if="it.result" class="break summary">
                <span v-if="it.result.plan.filterBy">
                  {{ ui('筛选「{0}」后，', it.result.plan.filterValue) }}
                </span>
                <span>
                  {{ it.result.plan.from
                  }}{{ it.result.plan.from !== it.result.plan.to ? ui(' 至 ') + it.result.plan.to : '' }}，
                </span>
                <template v-for="(m, i) in it.result.metrics" :key="m.key">
                  {{ i ? '，' : '' }}{{ m.name }}
                  <strong>{{ fmt(it.result.total[m.key], m) }}</strong>
                  {{ m.unit && m.unit !== '%' && it.result.total[m.key] != null ? ' ' + m.unit : '' }}
                </template>
                。
              </p>
              <p v-else class="break">{{ it.message.answer }}</p>
            </div>
            <small v-if="!it.result">{{ dateTime(it.message.createdAt) }}</small>
          </div>
          <QueryResult
            v-if="it.result"
            :data="it.result"
            :initial-chart="it.result.plan.group === 'day'"
            @save="report = it.result?.plan"
          />
          <div v-else-if="it.plan" class="row">
            <button class="btn-sm" @click="retrieve(it)">
              <Database />
              {{ ui('查看数据') }}
            </button>
          </div>
        </div>
        <div v-if="hits" class="stack turn">
          <div class="q">{{ lastQuery }}</div>
          <section v-if="hits.quotes?.length" class="panel stack pad">
            <h3 class="row">
              <BookOpen />
              {{ ui('知识库原文摘录') }}
            </h3>
            <div v-for="(quote, i) in hits.quotes" :key="i" class="row">
              <span class="tag blue">[{{ quote.citation }}]</span>
              <p class="break">{{ quote.text }}</p>
            </div>
          </section>
          <SearchResults :hits="hits.items" :warning="hits.warning" />
        </div>
        <div v-if="clarification" class="stack turn">
          <div class="q">{{ clarification.question }}</div>
          <MetricChoice :question="clarification.prompt" @choose="answerChoice" />
        </div>
        <div v-if="pending" class="q">{{ pending }}</div>
        <div v-if="busy" class="row text-muted" role="status">
          <LoaderCircle class="spin" />
          {{ ui('正在{0}…', mode === 'data' ? ui('获取数据') : ui('检索知识')) }}
        </div>
        <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
      </div>
      <div class="dock">
        <div v-if="tokensOpen && mode === 'data' && ws.source" class="tokens">
          <button
            v-for="m in ws.source.spec.metrics"
            :key="m.key"
            class="btn-sm"
            :title="m.note"
            @click="
              () => {
                draft += m.name
                field?.focus()
              }
            "
          >
            {{ m.name }}
          </button>
        </div>
        <form class="composer" @submit.prevent="send()">
          <input
            ref="field"
            v-model="draft"
            :aria-label="ui('输入问题')"
            :placeholder="
              mode === 'data'
                ? ws.source
                  ? ui('输入问题，例如「') + prompts[0] + '」'
                  : ui('暂无可用数据源，可切换到查知识')
                : ui('输入检索关键词')
            "
            :maxlength="mode === 'data' ? 700 : 500"
            :disabled="busy || (mode === 'data' && !ws.source)"
          />
          <div class="row toolbar">
            <div class="pillset">
              <button type="button" :class="{ selected: mode === 'data' }" @click="switchTo('data')">
                <ChartSpline />
                {{ ui('问数据') }}
              </button>
              <button
                type="button"
                :class="{ selected: mode === 'knowledge' }"
                v-if="ws.can('knowledge:document:search')"
                @click="switchTo('knowledge')"
              >
                <BookOpen />
                {{ ui('查知识') }}
              </button>
            </div>
            <button
              v-if="mode === 'data' && ws.source"
              type="button"
              class="flat show-metrics"
              :aria-expanded="tokensOpen"
              @click="tokensOpen = !tokensOpen"
            >
              <ListFilter />
              {{ ui('指标') }}
            </button>
            <button :aria-label="ui('发送')" class="primary send" :disabled="busy || !draft.trim()">
              <ArrowUp />
            </button>
          </div>
        </form>
        <small v-if="mode === 'data' && ws.source">
          <Sparkles />
          {{
            ui(
              '{0} · {1} 至 {2}',
              ws.info?.model ? ui('模型解析') : ui('本地规则解析'),
              ws.source.from,
              ws.source.to,
            )
          }}
        </small>
        <small v-else-if="mode === 'knowledge'">
          <ShieldCheck />
          {{ ui('仅检索当前部门和角色可见的内容') }}
        </small>
      </div>
    </div>
    <ReportEditor
      v-if="report"
      :initial-plan="report"
      @saved="report = undefined"
      @close="report = undefined"
    />
  </div>
</template>
<style scoped>
.assistant {
  height: calc(100dvh - 108px);
  min-height: 475px;
  gap: 17px;
}
:global(main:has(.assistant)) {
  padding-bottom: 0;
}
.scope {
  display: flex;
  align-items: center;
  gap: 5px;
  margin-left: 6px;
  font-size: 13px;
  color: var(--muted);
  overflow-wrap: anywhere;
}
.scope svg {
  width: 15px;
}
.chat {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-height: 0;
  flex: 1;
}
.timeline {
  display: flex;
  flex-direction: column;
  gap: 24px;
  overflow: auto;
  overscroll-behavior: contain;
  min-height: 0;
  flex: 1;
  padding: 5px 4px 10px;
  scrollbar-width: thin;
  align-items: center;
}
.timeline:focus-visible {
  outline: 2px solid #c8cdfc;
  border-radius: 8px;
}
.timeline > * {
  width: min(100%, 930px);
  flex: none;
}
.welcome {
  margin: auto;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding-block: 12px 26px;
}
.welcome h2 {
  font-size: 26px;
  letter-spacing: -0.6px;
}
.welcome p {
  color: var(--muted);
  line-height: 1.7;
}
.prompts {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
  margin-top: 18px;
  width: min(100%, 826px);
}
.prompts button {
  white-space: normal;
  overflow-wrap: anywhere;
  display: flex;
  flex-direction: column;
  align-items: stretch;
  justify-content: flex-start;
  padding: 17px 18px;
  gap: 11px;
  border-color: var(--line);
  box-shadow: var(--shadow);
  border-radius: 13px;
  font-size: 14px;
  line-height: 1.55;
  text-align: left;
}
.prompts .row {
  color: var(--brand);
  gap: 6px;
  font-size: 12px;
}
.prompts .row svg:last-child {
  margin-left: auto;
  color: var(--quiet-ink, #8c93aa);
  width: 15px;
}
.prompts button:hover {
  background: var(--surface, #fff);
  border-color: var(--stroke, #aaaef3);
  box-shadow: 0 5px 15px #4c50db0a;
}
.recent .flat {
  overflow: hidden;
}
.turn {
  gap: 17px;
}
.q {
  width: fit-content;
  max-width: 90%;
  align-self: flex-end;
  padding: 11px 17px;
  line-height: 1.7;
  border-radius: 16px 16px 3px 16px;
  background: var(--lavender, #e6e9ff);
  color: var(--violet-ink, #2f3478);
  word-break: break-word;
}
.timeline > .q {
  align-self: center;
}
.response {
  display: flex;
  gap: 11px;
  line-height: 1.85;
  align-items: flex-start;
}
.response img {
  flex: none;
  margin-top: 2px;
}
.summary {
  font-size: 15px;
  font-variant-numeric: tabular-nums;
  white-space: normal;
}
.summary strong {
  font-family: var(--number);
  font-weight: 650;
}
.dock {
  width: min(100% - 8px, 930px);
  margin: 0 auto;
  flex: none;
}
.dock > small {
  margin-top: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  font-size: 11px;
}
.dock > small svg {
  width: 13px;
  height: 13px;
}
.composer {
  border: 1px solid var(--stroke, #d9dded);
  box-shadow:
    0 4px 18px #25297308,
    0 1px 3px #25295708;
  background: var(--surface, #fff);
  padding: 13px 14px 12px;
  border-radius: 18px;
  transition:
    box-shadow 0.15s,
    border-color 0.15s;
}
.composer:focus-within {
  border-color: var(--focus, #979cef);
  box-shadow:
    0 0 0 3px #4c50db0c,
    0 4px 18px #18207409;
}
.composer input:not([type='checkbox']) {
  border: 0;
  outline: none;
  padding: 4px 6px 11px;
  font-size: 15px;
  background: transparent;
}
.toolbar {
  margin-top: 6px;
}
.toolbar svg {
  width: 15px;
}
.show-metrics {
  color: var(--muted);
  font-size: 13px;
  padding: 5px 8px;
}
.show-metrics[aria-expanded='true'] {
  background: var(--tint);
  color: var(--brand);
}
.send {
  border-radius: 11px;
  margin-left: auto;
  padding: 0;
  width: 36px;
}
.send svg {
  width: 19px;
  height: 19px;
  stroke-width: 2.2;
}
.tokens {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  overflow: auto;
  max-height: 106px;
  margin-bottom: 10px;
}
.tokens button {
  font-weight: 460;
  color: var(--body-ink, #49506c);
}
@media (max-width: 940px) {
  .assistant {
    height: calc(100dvh - 89px);
  }
}
@media (max-width: 680px) {
  .assistant {
    gap: 12px;
  }
  .welcome {
    padding-block: 12px;
    gap: 8px;
  }
  .welcome img {
    height: 37px;
    width: 37px;
  }
  .welcome h2 {
    font-size: 21px;
  }
  .welcome p {
    font-size: 13px;
  }
  .prompts {
    grid-template-columns: 1fr;
    gap: 8px;
    margin-top: 6px;
  }
  .prompts button {
    padding: 11px 12px;
    gap: 6px;
    font-size: 13px;
  }
  .prompts .row {
    font-size: 11px;
  }
  .actions button {
    padding-inline: 10px;
  }
  .recent small {
    display: none;
  }
  .timeline {
    padding: 4px 1px 10px;
  }
  .dock {
    width: 100%;
  }
  .composer {
    padding: 10px;
  }
  .composer input:not([type='checkbox']) {
    font-size: 14px;
  }
  .toolbar {
    gap: 4px;
  }
  .pillset button {
    padding: 4px 8px;
  }
  .show-metrics {
    font-size: 12px;
  }
  .show-metrics svg {
    display: none;
  }
  .summary {
    font-size: 14px;
  }
  .turn {
    gap: 12px;
  }
  .dock > small {
    font-size: 10px;
  }
  .response {
    gap: 7px;
  }
  .title-row .actions {
    gap: 6px;
  }
  .actions .compact-select {
    min-width: 70px;
  }
}
@media (max-width: 370px) {
  .actions button {
    padding-inline: 7px;
    font-size: 12px;
  }
  .actions button svg {
    display: none;
  }
  .toolbar .pillset button svg {
    display: none;
  }
  .toolbar .pillset button {
    padding-inline: 10px;
  }
}
</style>
