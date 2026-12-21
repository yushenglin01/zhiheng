<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { ref, onMounted, computed } from 'vue'
import {
  Plus,
  BookOpen,
  RefreshCw,
  Network,
  PenLine,
  Trash2,
  History,
  LibraryBig,
  Files,
  Search,
  Send,
} from '@lucide/vue'
import { api, confirmAction, message, success } from '../../api'
import { dateTime } from '../../utils'
import { useWorkspace } from '../../stores/workspace'
import { wikiURL as root, type Book, type Material, type BookDetail } from '../../wiki'
import type { Doc } from '../../types'
import WikiGraph from './WikiGraph.vue'
import WikiReview from './WikiReview.vue'
import Modal from '../../components/Modal.vue'
import Empty from '../../components/Empty.vue'
import WikiTeam from './WikiTeam.vue'
import WikiStudio from './WikiStudio.vue'
const studio = ref(false)
function closeStudio() {
  studio.value = false
  void load(active.value?.id)
}
const shareMode = ref<number>()
const ws = useWorkspace()
const books = ref<Book[]>([]),
  active = ref<Book>(),
  data = ref<BookDetail>(),
  targets = ref<string[]>([]),
  key = ref('overview')
const query = ref(''),
  busy = ref(false),
  saving = ref(false),
  error = ref(''),
  problem = ref(''),
  review = ref(false),
  note = ref(''),
  editing = ref(false)
const source = ref<Doc>(),
  view = ref<'page' | 'graph' | 'log'>('page'),
  destination = ref(''),
  send = ref(false),
  mode = ref('draft')
const form = ref<Book>(),
  available = ref<Material[]>([]),
  lookup = ref('')
const page = computed(() => data.value?.index.pages.find((v) => v.key === key.value))
const currentName = (k: string) => data.value?.index.pages.find((v) => v.key === k)?.title || k
const pages = computed(
  () =>
    data.value?.index.pages.filter((v) =>
      (v.title + ' ' + (v.note || '') + ' ' + v.evidence.map((x) => x.quote).join(' '))
        .toLowerCase()
        .includes(query.value.trim().toLowerCase()),
    ) || [],
)
const groups = [
  { key: 'template', title: '自动整理' },
  { key: 'source', title: '来源文档' },
  { key: 'entity', title: '实体与术语' },
]
const actions: Record<string, string> = uiLabels({
  recipe: '配置加工',
  generated: '更新知识页',
  article: '共建页面',
  'remove-article': '删除共建页面',
  'page-rename': '改名与修链',
  'page-edit': '修改正文',
  'page-repair': '修复链接',
  'page-merge': '合并同名页',
  'page-archive': '归档',
  'page-restore': '恢复',
  'page-review': '复核',
  'page-dismiss': '归档失效页',
  catalog: '整理材料',
  note: '更新私人批注',
  refresh: '手动更新来源',
  automatic: '自动更新来源',
})
const label = (id: number) => available.value.find((v) => v.id === id)?.title || '来源 #' + id
let epoch = 0
function openPage(id: string) {
  editing.value = false
  key.value = id
  if (view.value === 'log') view.value = 'page'
}
function inspect(n: number) {
  source.value = data.value?.documents[n - 1]
}
async function select(b: Book, selected = 'overview') {
  const t = ++epoch
  active.value = b
  busy.value = true
  data.value = undefined
  error.value = ''
  source.value = undefined
  query.value = ''
  try {
    const v = await api<BookDetail>(root + '/' + b.id)
    if (t !== epoch) return
    data.value = v
    active.value = v.book
    openPage(v.index.pages.some((x) => x.key === selected) ? selected : 'overview')
  } catch (e) {
    if (t === epoch) error.value = message(e)
  } finally {
    if (t === epoch) busy.value = false
  }
}
async function load(id = 0, k = 'overview') {
  const t = ++epoch
  busy.value = true
  data.value = undefined
  active.value = undefined
  error.value = ''
  try {
    const result = await api<{ items: Book[]; targets: string[] }>(root)
    if (t !== epoch) return
    books.value = result.items
    targets.value = result.targets
    if (books.value.length) await select(books.value.find((v) => v.id === id) ?? books.value[0], k)
  } catch (e) {
    if (t === epoch) error.value = message(e)
  } finally {
    if (t === epoch) busy.value = false
  }
}
onMounted(() => load())
async function materials() {
  try {
    available.value = await api<Material[]>(
      '/knowledge/briefs/materials?q=' + encodeURIComponent(lookup.value),
    )
  } catch (e) {
    problem.value = message(e)
  }
}
function edit(v?: Book) {
  problem.value = ''
  lookup.value = ''
  form.value = v
    ? { ...v, materials: v.materials.slice() }
    : { id: 0, revision: 0, title: '', focus: '', materials: [], autoRefresh: false, indexedAt: '' }
  void materials()
}
function toggle(m: Material) {
  const b = form.value
  if (!b) return
  const i = b.materials.findIndex((v) => v.id === m.id)
  if (i < 0 && b.materials.length < 12) b.materials.push({ id: m.id, revision: m.revision })
  else if (i >= 0) b.materials.splice(i, 1)
}
async function change(fn: () => Promise<Book>, messageText: string) {
  if (saving.value) return
  saving.value = true
  problem.value = ''
  error.value = ''
  try {
    const b = await fn()
    form.value = undefined
    editing.value = false
    await load(b.id, b.id === active.value?.id ? key.value : 'overview')
    success(messageText)
  } catch (e) {
    if (form.value) problem.value = message(e)
    else error.value = message(e)
  } finally {
    saving.value = false
  }
}
function save() {
  if (!form.value) return
  const { id, title, focus, revision, materials, autoRefresh } = form.value
  void change(
    () =>
      api(
        root + (id ? '/' + id : ''),
        { title, focus, revision, materials, autoRefresh },
        id ? 'PUT' : 'POST',
      ),
    '已整理知识页面',
  )
}
function annotate() {
  editing.value = true
  note.value = page.value?.note || ''
}
function saveNote() {
  const b = active.value
  if (b)
    void change(
      () => api(root + '/' + b.id + '/note', { revision: b.revision, key: key.value, note: note.value }),
      '已保存私人批注',
    )
}
async function refresh(b: Book) {
  if (
    await confirmAction(
      ui('按当前权限检查全部来源。来源版本发生变化时，旧批注将留在原版本下。'),
      ui('更新来源'),
    )
  )
    await change(() => api(root + '/' + b.id + '/refresh', { revision: b.revision }), '已检查来源')
}
async function remove(b: Book) {
  if (await confirmAction(ui('删除个人 Wiki 和批注。来源文档及已写回的知识不受影响。'), ui('删除 Wiki')))
    await change(async () => {
      await api(root + '/' + b.id, { revision: b.revision }, 'DELETE')
      return { ...b, id: 0 }
    }, '已删除')
}
function dispatch() {
  send.value = true
  problem.value = ''
  destination.value = targets.value[0]
  mode.value = 'draft'
}
async function propose() {
  if (!active.value || saving.value) return
  saving.value = true
  try {
    await api(root + '/' + active.value.id + '/dispatch', {
      revision: active.value.revision,
      key: key.value,
      base: destination.value,
      mode: mode.value,
    })
    send.value = false
    success(ui('已提交，等待其他复核人核对'))
  } catch (e) {
    problem.value = message(e)
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <section class="stack">
    <WikiStudio v-if="active && studio" :book-id="active.id" @close="closeStudio" />
    <WikiTeam
      v-if="shareMode !== undefined"
      :manage="shareMode"
      @close="shareMode = undefined"
      @changed="load(active?.id)"
    />
    <div class="row wrap">
      <div class="grow row">
        <LibraryBig />
        <select
          class="book"
          v-if="books.length"
          :aria-label="ui('当前 Wiki')"
          :value="active?.id"
          @change="select(books.find((v) => v.id === Number(($event.target as HTMLSelectElement).value))!)"
        >
          <option v-for="v in books" :key="v.id" :value="v.id">{{ v.title }}</option>
        </select>
        <b v-else>{{ ui('个人 Wiki') }}</b>
      </div>
      <button v-if="active && ws.can('ai:library:process')" @click="studio = true">
        {{ ui('知识加工') }}
      </button>
      <button v-if="ws.can('ai:library:collaborate')" @click="shareMode = 0">{{ ui('共建知识库') }}</button>
      <button v-if="active && ws.can('ai:library:share')" @click="shareMode = active.id">
        {{ ui('知识库授权') }}
      </button>
      <button v-if="ws.can('ai:library:push', 'ai:library:approve')" @click="review = true">
        <History />
        {{ ui('写回记录') }}
      </button>
      <button class="primary" @click="edit()">
        <Plus />
        {{ ui('新建 Wiki') }}
      </button>
    </div>
    <div class="alert bad" role="alert" v-if="error">{{ error }}</div>
    <div class="row wrap" v-if="active">
      <small class="grow">
        {{
          ui(
            '主题 · {0} / {1} 篇文档 · v{2} · {3}',
            active.focus,
            active.materials.length,
            active.revision,
            active.autoRefresh ? ui('自动更新') : ui('手动更新'),
          )
        }}
      </small>
      <button class="flat" @click="refresh(active)" :disabled="busy || saving">
        <RefreshCw />
        {{ ui('更新来源') }}
      </button>
      <button class="flat" @click="edit(active)">
        <Files />
        {{ ui('调整材料') }}
      </button>
      <button class="icon" @click="remove(active)" :aria-label="ui('删除 Wiki')"><Trash2 /></button>
    </div>
    <Empty
      v-if="(!active && !error) || busy"
      :busy="busy"
      :text="ui('选择已有文档，自动生成口径、流程和关系图。')"
    />
    <div v-if="data && page" class="wiki-grid">
      <aside class="panel">
        <label class="input-icon">
          <Search />
          <input
            type="search"
            v-model="query"
            :placeholder="ui('检索条目和原文')"
            :aria-label="ui('检索 Wiki')"
          />
        </label>
        <small v-if="!pages.length">{{ ui('没有匹配条目') }}</small>
        <div class="category" v-for="group in groups" :key="group.key">
          <small v-if="pages.some((v) => v.kind === group.key)">{{ ui(group.title) }}</small>
          <button
            v-for="p in pages.filter((v) => v.kind === group.key)"
            :key="p.key"
            :aria-current="p.key === page.key ? 'page' : undefined"
            @click="openPage(p.key)"
          >
            <span class="grow">{{ p.title }}</span>
            <small>{{ p.evidence.length }}</small>
          </button>
        </div>
      </aside>
      <article class="panel pad stack">
        <div class="row wrap">
          <div class="tabs">
            <button :class="{ selected: view === 'page' }" @click="view = 'page'">
              <BookOpen />
              {{ ui('页面') }}
            </button>
            <button :class="{ selected: view === 'graph' }" @click="view = 'graph'">
              <Network />
              {{ ui('关系图') }}
            </button>
            <button :class="{ selected: view === 'log' }" @click="view = 'log'">
              <History />
              {{ ui('变更') }}
            </button>
          </div>
          <button
            class="flat"
            v-if="targets.length && page.evidence.length && view === 'page'"
            @click="dispatch"
          >
            <Send />
            {{ ui('申请写回') }}
          </button>
        </div>
        <template v-if="view === 'log'">
          <div v-for="v in data.history" :key="v.revision" class="row wrap">
            <span class="tag">v{{ v.revision }}</span>
            <span class="grow">{{ actions[v.action] || ui('变更专题') }}</span>
            <small>{{ dateTime(v.createdAt) }}</small>
          </div>
        </template>
        <template v-else>
          <div>
            <h2 class="break">{{ page.title }}</h2>
            <small>{{ ui('{0} 条摘录 · {1} 个反向链接', page.evidence.length, page.incoming.length) }}</small>
          </div>
          <div v-if="data.index.clipped" class="alert">
            {{ ui('已达本次索引上限，可拆分材料查看其他词条。') }}
          </div>
          <WikiGraph
            v-if="view === 'graph'"
            :edges="data.index.edges"
            :pages="data.index.pages"
            :current="page"
            @select="openPage"
            @source="inspect"
          />
          <template v-else>
            <small v-if="!page.evidence.length">{{ ui('未从当前材料找到适用原文。') }}</small>
            <div v-for="(q, i) in page.evidence" class="excerpt" :key="i">
              <p>{{ q.quote }}</p>
              <button class="flat" @click="inspect(q.citation)">
                {{ ui('[{0}] {1} · 查看原文', q.citation, data.documents[q.citation - 1]?.title) }}
              </button>
            </div>
            <section class="sys-box pad stack tight">
              <div class="row">
                <b class="grow">{{ ui('私人批注') }}</b>
                <button class="flat" v-if="!editing" @click="annotate">
                  <PenLine />
                  {{ ui('编辑批注') }}
                </button>
              </div>
              <template v-if="editing">
                <textarea
                  v-model.trim="note"
                  rows="4"
                  maxlength="6000"
                  :placeholder="ui('用 [[词条名]] 关联页面，用 [1] 标注来源')"
                  :aria-label="ui('批注内容')"
                />
                <div class="row">
                  <button @click="editing = false">{{ ui('取消') }}</button>
                  <button class="primary" :disabled="saving" @click="saveNote">{{ ui('保存批注') }}</button>
                </div>
              </template>
              <p class="break" v-else-if="page.note">{{ page.note }}</p>
              <small v-else>{{ ui('可使用 [[词条名]] 关联页面，或用 [1] 标注来源。') }}</small>
              <small v-if="page.broken.length" class="broken">
                {{ ui('待修复链接 · {0}', page.broken.join('、')) }}
              </small>
            </section>
            <div class="row wrap" v-if="page.links.length">
              <small>{{ ui('相关页面') }}</small>
              <button class="flat" v-for="link in page.links" :key="link" @click="openPage(link)">
                {{ currentName(link) }}
              </button>
            </div>
            <div class="row wrap" v-if="page.incoming.length">
              <small>{{ ui('反向链接') }}</small>
              <button class="flat" v-for="link in page.incoming" :key="link" @click="openPage(link)">
                {{ currentName(link) }}
              </button>
            </div>
          </template>
        </template>
      </article>
    </div>
  </section>
  <Modal
    v-if="form"
    wide
    :title="form.id ? ui('调整 Wiki 材料') : ui('新建 Wiki')"
    @close="!saving && (form = undefined)"
  >
    <form class="stack" id="wiki-form" @submit.prevent="save">
      <div class="alert bad" v-if="problem">{{ problem }}</div>
      <label>
        {{ ui('知识集合名称') }}
        <input maxlength="80" required v-model.trim="form.title" :placeholder="ui('例如 财务核对手册')" />
      </label>
      <label>
        {{ ui('整理主题') }}
        <input maxlength="80" v-model.trim="form.focus" required :placeholder="ui('例如 回款口径')" />
      </label>
      <label class="check">
        <input type="checkbox" v-model="form.autoRefresh" />
        {{ ui('自动检查新版本，更新后旧批注保留在原版本') }}
      </label>
      <div class="row wrap">
        <b class="grow">{{ ui('已选择 {0} / 12', form.materials.length) }}</b>
        <small>{{ ui('只读取本人可见的本地资料') }}</small>
      </div>
      <div class="row wrap" v-if="form.materials.length">
        <button
          type="button"
          v-for="(v, i) in form.materials"
          :key="v.id"
          @click="form.materials.splice(i, 1)"
        >
          {{ label(v.id) }} ×
        </button>
      </div>
      <div class="row">
        <input
          class="grow"
          v-model.trim="lookup"
          @keydown.enter.prevent="materials"
          :placeholder="ui('按标题查找文档')"
        />
        <button type="button" @click="materials">{{ ui('查找') }}</button>
      </div>
      <div class="choices">
        <label class="check" v-for="m in available" :key="m.id">
          <input type="checkbox" :checked="form.materials.some((v) => v.id === m.id)" @change="toggle(m)" />
          <span class="grow break">{{ m.title }}</span>
          <small>{{ m.department }} · v{{ m.revision }}</small>
        </label>
      </div>
    </form>
    <template #footer>
      <button form="wiki-form" class="primary" :disabled="saving || !form.materials.length">
        {{ ui('生成页面') }}
      </button>
    </template>
  </Modal>
  <Modal v-if="source" :title="source.title" wide @close="source = undefined">
    <small>{{ source.department }} · v{{ source.revision }}</small>
    <p class="break">{{ source.body }}</p>
  </Modal>
  <Modal v-if="send && page" :title="ui('申请写回内网 WeKnora')" @close="!saving && (send = false)">
    <div class="stack">
      <div v-if="problem" class="alert bad">{{ problem }}</div>
      <b>{{ ui('{0} · {1} 条引文', page.title, page.evidence.length) }}</b>
      <small>{{ ui('写回本页摘录和来源标题，不含私人批注。获授权的其他复核人批准后方可送出。') }}</small>
      <label>
        {{ ui('内网库') }}
        <select v-model="destination">
          <option v-for="v in targets" :key="v">{{ v }}</option>
        </select>
      </label>
      <label>
        {{ ui('目标状态') }}
        <select v-model="mode">
          <option value="draft">{{ ui('保存为草稿') }}</option>
          <option value="publish">{{ ui('发布') }}</option>
        </select>
      </label>
    </div>
    <template #footer>
      <button class="primary" @click="propose" :disabled="saving">{{ ui('提交复核') }}</button>
    </template>
  </Modal>
  <WikiReview v-if="review" @close="review = false" />
</template>
<style scoped>
.wiki-grid {
  display: grid;
  grid-template-columns: minmax(190px, 245px) minmax(0, 1fr);
  gap: 18px;
  align-items: start;
}
.wiki-grid aside {
  max-height: 72vh;
  overflow: auto;
  padding: 14px;
}
.book {
  width: auto;
  max-width: min(340px, 60vw);
  font-weight: 600;
}
.category small {
  display: block;
  margin: 15px 8px 7px;
  font-size: 12px;
}
.category button {
  display: flex;
  border: 0;
  box-shadow: none;
  justify-content: flex-start;
  gap: 10px;
  width: 100%;
  background: transparent;
  text-align: left;
  min-height: 38px;
  color: var(--body-ink, #404961);
  font-weight: 500;
}
.category button[aria-current],
.category button:hover {
  background: var(--lavender, #eff0ff);
  color: var(--brand);
}
.category button small {
  margin: 0;
}
.category button span {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
.excerpt {
  border-left: 3px solid var(--stroke, #d7dbfe);
  padding: 2px 0 2px 15px;
}
p {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  line-height: 1.85;
}
.excerpt p {
  font-size: 14px;
  color: var(--body-ink, #273550);
}
.broken {
  color: var(--amber-ink, #a15b18);
}
.choices {
  max-height: 230px;
  overflow: auto;
}
.choices label {
  padding: 9px;
  border-bottom: 1px solid var(--line);
}
.grow {
  min-width: 0;
}
button.flat {
  overflow-wrap: anywhere;
  white-space: normal;
  height: auto;
  text-align: left;
  max-width: 100%;
}
@media (max-width: 850px) {
  .wiki-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .wiki-grid aside {
    max-height: 205px;
  }
  .tabs {
    flex-wrap: wrap;
  }
}
</style>
