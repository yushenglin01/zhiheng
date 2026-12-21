<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import {
  Plus,
  LibraryBig,
  BookOpenText,
  FileStack,
  Link2,
  PenLine,
  Trash2,
  Search,
  RefreshCw,
  ChevronRight,
} from '@lucide/vue'
import { api, confirmAction, message, notifyError, success } from '../../api'
import { useWorkspace } from '../../stores/workspace'
import { dateTime } from '../../utils'
import type { Hit } from '../../types'
import Modal from '../../components/Modal.vue'
import Empty from '../../components/Empty.vue'
interface SourceRef {
  id: number
  revision: number
}
interface Brief {
  id: number
  title: string
  focus: string
  remote: boolean
  materials: SourceRef[]
  revision: number
  updatedAt: string
}
interface Material extends SourceRef {
  title: string
  department: string
}
interface Detail {
  brief: Brief
  items: Hit[]
  readings: { citation: number; quote: string; matched: boolean }[]
  topics: { name: string; references: number[] }[]
  warning: string
}
const ws = useWorkspace()
const root = '/knowledge/briefs'
const entries = ref<Brief[]>([]),
  selected = ref<Brief>(),
  data = ref<Detail>(),
  active = ref(0)
const filter = ref(''),
  available = ref<Material[]>([]),
  edit = ref<Brief>()
const issue = ref(''),
  error = ref(''),
  busy = ref(false),
  saving = ref(false),
  loading = ref(false),
  topic = ref('')
let sequence = 0,
  request = 0
onBeforeUnmount(() => {
  sequence++
  request++
})
const current = computed(() => data.value?.items[active.value])
const references = computed(() => data.value?.topics.find((t) => t.name === topic.value)?.references)
const cards = computed(
  () => data.value?.readings.filter((r) => !references.value || references.value.includes(r.citation)) ?? [],
)
const ordered = computed(
  () =>
    edit.value?.materials.map(
      (v) =>
        available.value.find((x) => x.id === v.id) ?? { ...v, title: '来源 #' + v.id, department: '待核对' },
    ) ?? [],
)
async function load(id = 0) {
  const n = ++sequence
  busy.value = true
  error.value = ''
  try {
    const list = await api<Brief[]>(root)
    if (n !== sequence) return
    entries.value = list
    const row = list.find((v) => v.id === id) ?? list[0]
    if (!row) {
      selected.value = undefined
      data.value = undefined
    } else await read(row)
  } catch (e) {
    if (n === sequence) error.value = message(e)
  } finally {
    if (n === sequence) busy.value = false
  }
}
onMounted(() => load())
async function read(v: Brief) {
  const n = ++request
  selected.value = v
  data.value = undefined
  active.value = 0
  topic.value = ''
  busy.value = true
  error.value = ''
  try {
    const d = await api<Detail>(root + '/' + v.id)
    if (n === request) data.value = d
  } catch (e) {
    if (n === request) error.value = message(e)
  } finally {
    if (n === request) busy.value = false
  }
}
async function choices() {
  loading.value = true
  try {
    const values = await api<Material[]>(root + '/materials?q=' + encodeURIComponent(filter.value))
    available.value = [
      ...available.value.filter(
        (v) => edit.value?.materials.some((x) => x.id === v.id) && !values.some((y) => y.id === v.id),
      ),
      ...values,
    ]
  } catch (e) {
    issue.value = message(e)
  } finally {
    loading.value = false
  }
}
async function start(v?: Brief) {
  filter.value = ''
  issue.value = ''
  available.value = []
  edit.value = v
    ? { ...v, materials: v.materials.map((x) => ({ ...x })) }
    : { id: 0, title: '', focus: '', remote: false, materials: [], revision: 0, updatedAt: '' }
  await choices()
}
function toggle(v: SourceRef) {
  if (!edit.value) return
  const list = edit.value.materials
  const i = list.findIndex((x) => x.id === v.id)
  if (i !== -1) list.splice(i, 1)
  else if (list.length < 12) list.push({ id: v.id, revision: v.revision })
}
async function save() {
  const p = edit.value
  if (!p || saving.value) return
  saving.value = true
  try {
    const { title, focus, remote, materials, revision } = p
    const v = await api<Brief>(
      root + (p.id ? '/' + p.id : ''),
      { title, focus, remote, materials, revision },
      p.id ? 'PUT' : 'POST',
    )
    edit.value = undefined
    success(ui('已保存个人专题'))
    await load(v.id)
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
async function change(v: Brief, remove = false) {
  if (
    !(await confirmAction(
      remove ? ui('仅删除个人专题，保留来源文档。') : ui('按当前阅读权限更新本专题的全部来源引用。'),
      remove ? ui('删除专题') : ui('更新引用'),
    ))
  )
    return
  saving.value = true
  try {
    await api(
      root + '/' + v.id + (remove ? '' : '/refresh'),
      { revision: v.revision },
      remove ? 'DELETE' : 'POST',
    )
    await load(remove ? 0 : v.id)
  } catch (e) {
    notifyError(e)
  } finally {
    saving.value = false
  }
}
function selectTopic(name: string) {
  topic.value = topic.value === name ? '' : name
  active.value = (references.value?.[0] ?? 1) - 1
}
</script>
<template>
  <div class="brief-grid">
    <aside class="panel directory">
      <div class="panel-head">
        <h2>{{ ui('我的专题') }}</h2>
        <button class="icon" @click="start()" :aria-label="ui('新建专题')" :title="ui('新建专题')">
          <Plus />
        </button>
      </div>
      <div class="list">
        <button
          v-for="v in entries"
          :key="v.id"
          class="entry"
          :class="{ chosen: v.id === selected?.id }"
          @click="read(v)"
        >
          <LibraryBig />
          <span class="grow">
            <b>{{ v.title }}</b>
            <small>{{ ui('{0} 篇 · {1}', v.materials.length, dateTime(v.updatedAt).split(' ')[0]) }}</small>
          </span>
          <ChevronRight />
        </button>
        <small class="hint" v-if="!entries.length">
          {{ ui('可以从多篇文档中摘录原文，关联共同术语。') }}
        </small>
      </div>
    </aside>
    <div class="stack">
      <section v-if="!selected && !busy && !error" class="panel intro stack">
        <span class="intro-icon"><FileStack /></span>
        <div class="stack tight">
          <h2>{{ ui('把同一主题的资料放在一起') }}</h2>
          <p>{{ ui('最多选择 12 篇授权文档，按主题摘录原文。归纳共同术语后，可以逐条核对出处。') }}</p>
        </div>
        <button @click="start()" class="primary">
          <Plus />
          {{ ui('创建第一个专题') }}
        </button>
      </section>
      <section v-if="selected" class="panel">
        <div class="panel-head">
          <div class="stack tight">
            <h2 class="break">{{ selected.title }}</h2>
            <small>
              {{ ui('仅本人可见 · v{0} · 更新于 {1}', selected.revision, dateTime(selected.updatedAt)) }}
            </small>
          </div>
          <div class="actions">
            <button @click="change(selected)" :disabled="saving || busy">
              <RefreshCw />
              {{ ui('更新引用') }}
            </button>
            <button class="flat" @click="start(selected)">
              <PenLine />
              {{ ui('编辑') }}
            </button>
            <button
              class="icon"
              :disabled="saving || busy"
              @click="change(selected, true)"
              :aria-label="ui('删除专题')"
            >
              <Trash2 />
            </button>
          </div>
        </div>
        <div class="meta row wrap">
          <span class="tag" v-if="selected.focus">{{ selected.focus }}</span>
          <span>{{ ui('{0} 篇本地文档', selected.materials.length) }}</span>
          <span v-if="selected.remote">{{ ui('含 WeKnora 实时检索') }}</span>
          <small>{{ ui('重新打开时按当前权限核对来源版本。') }}</small>
        </div>
      </section>
      <Empty v-if="busy || error" :busy="busy" :error="error" class="panel" :text="ui('正在核对文档')" />
      <template v-if="data">
        <div class="alert" v-if="data.warning">{{ data.warning }}</div>
        <section class="panel pad stack">
          <div class="row wrap">
            <Link2 class="accent" />
            <h3>{{ ui('共同术语') }}</h3>
            <button
              v-for="v in data.topics"
              :key="v.name"
              :class="{ picked: topic === v.name }"
              class="topic btn-sm"
              @click="selectTopic(v.name)"
            >
              {{ v.name }} · {{ v.references.length }}
            </button>
            <small v-if="!data.topics.length">
              {{ ui('支持缩写、#标签、【术语】和双括号标记，至少两篇出现才会关联。') }}
            </small>
          </div>
          <hr />
          <div class="spread wrap">
            <h2>{{ ui('原文摘录') }}</h2>
            <small>{{ ui('点击摘录核对来源片段') }}</small>
          </div>
          <button
            v-for="q in cards"
            :key="q.citation"
            class="quote"
            :class="{ chosen: q.citation === active + 1 }"
            @click="active = q.citation - 1"
          >
            <div class="row wrap">
              <span class="idx">{{ q.citation }}</span>
              <b>{{ data.items[q.citation - 1].title }}</b>
              <span class="tag" v-if="data.items[q.citation - 1].source === 'WeKnora'">WeKnora</span>
              <small>{{ q.matched ? ui('命中主题') : ui('首句预览') }}</small>
            </div>
            <p>{{ q.quote || ui('无可用正文') }}</p>
          </button>
        </section>
        <article v-if="current" class="panel pad stack source">
          <div class="row wrap">
            <BookOpenText class="accent" />
            <h2>{{ ui('来源 [{0}] {1}', active + 1, current.title) }}</h2>
            <span class="tag">
              {{ current.source }}{{ current.revision ? ' · v' + current.revision : '' }}
            </span>
          </div>
          <p>{{ current.content }}</p>
          <small>{{ ui('摘录仅来自当前可读资料。专题保存引用，未复制原文。') }}</small>
        </article>
      </template>
    </div>
  </div>
  <Modal
    v-if="edit"
    wide
    :title="edit.id ? ui('编辑专题') : ui('新建专题')"
    @close="!saving && (edit = undefined)"
  >
    <div class="stack">
      <form id="brief" class="grid" @submit.prevent="save">
        <label>
          {{ ui('专题标题') }}
          <input v-model.trim="edit.title" required maxlength="80" :placeholder="ui('例如 渠道投放复核')" />
        </label>
        <label>
          {{ ui('主题词') }}
          <input
            v-model.trim="edit.focus"
            :required="edit.remote"
            maxlength="100"
            :placeholder="ui('例如 ROI，可留空预览首句')"
          />
        </label>
        <label class="full check" v-if="ws.info?.weknora || edit.remote">
          <input v-model="edit.remote" type="checkbox" />
          {{ ui('打开时也用主题词查询已授权的内网 WeKnora 知识库') }}
        </label>
      </form>
      <div class="spread wrap">
        <h3>{{ ui('选择资料 · {0} / 12', edit.materials.length) }}</h3>
        <form class="row search" @submit.prevent="choices">
          <input
            v-model.trim="filter"
            :aria-label="ui('搜索资料')"
            maxlength="100"
            :placeholder="ui('按标题搜索')"
          />
          <button :disabled="loading">
            <Search />
            {{ ui('查找') }}
          </button>
        </form>
      </div>
      <div class="row wrap" v-if="ordered.length">
        <button
          class="topic picked btn-sm"
          v-for="v in ordered"
          :key="v.id"
          @click="toggle(v)"
          :title="ui('移除 ') + v.title"
        >
          {{ v.title }} ×
        </button>
      </div>
      <div class="picker">
        <label class="check" v-for="d in available" :key="d.id">
          <input
            type="checkbox"
            :checked="edit.materials.some((x) => x.id === d.id)"
            :disabled="edit.materials.length >= 12 && !edit.materials.some((x) => x.id === d.id)"
            @change="toggle(d)"
          />
          <span class="break grow">{{ d.title }}</span>
          <small>{{ d.department === '*' ? ui('全公司') : d.department }} · v{{ d.revision }}</small>
        </label>
        <small v-if="!available.length">
          {{ loading ? ui('正在检索…') : ui('暂无符合条件的可见资料。') }}
        </small>
      </div>
      <small>{{ ui('仅保存来源及版本，资料撤回或权限变更后无法继续阅读。可以重新选择可用资料。') }}</small>
      <div class="alert bad" v-if="issue">{{ issue }}</div>
    </div>
    <template #footer>
      <button :disabled="saving" @click="edit = undefined">{{ ui('取消') }}</button>
      <button class="primary" form="brief" :disabled="saving || !edit.materials.length">
        {{ ui('保存专题') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.brief-grid {
  display: grid;
  grid-template-columns: 258px minmax(0, 1fr);
  gap: 18px;
  align-items: start;
}
.directory .panel-head {
  padding: 14px 16px;
}
.list {
  padding: 0 10px 12px;
  max-height: 65vh;
  overflow: auto;
}
.entry {
  justify-content: flex-start;
  text-align: left;
  width: 100%;
  border: none;
  color: var(--body-ink, #434d65);
  border-radius: 10px;
  padding: 13px;
  white-space: normal;
}
.entry span {
  display: grid;
  gap: 5px;
}
.entry b,
.quote b,
.quote p,
.source h2,
.source p {
  overflow-wrap: anywhere;
}
.entry svg:last-child {
  width: 14px;
}
.entry.chosen {
  background: var(--tint);
  color: var(--brand);
}
.hint {
  display: block;
  padding: 8px 9px 14px;
}
.intro {
  text-align: center;
  padding: 65px 28px;
  align-items: center;
  gap: 22px;
}
.intro-icon {
  width: 54px;
  height: 54px;
  display: grid;
  place-items: center;
  border-radius: 16px;
  background: var(--tint);
  color: var(--brand);
}
.intro-icon svg {
  width: 27px;
  height: 27px;
}
.intro p {
  max-width: 380px;
  color: var(--muted);
  line-height: 1.9;
}
.meta {
  font-size: 13px;
  padding: 0 22px 19px;
  color: var(--muted);
}
.accent {
  color: var(--brand);
}
.topic {
  border-radius: 7px;
  max-width: 100%;
  overflow-wrap: anywhere;
  white-space: normal;
}
.picked,
.picked:hover:not(:disabled) {
  background: var(--tint);
  color: var(--brand);
  border-color: var(--stroke, #c5ccf7);
}
.quote {
  display: grid;
  justify-content: stretch;
  white-space: normal;
  text-align: left;
  padding: 14px 17px;
  font-weight: 400;
  gap: 10px;
}
.quote.chosen {
  border-color: var(--stroke, #b0b9fa);
  background: var(--lavender, #f7f8ff);
}
.quote p,
.source p {
  line-height: 1.8;
  color: var(--body-ink, #414d68);
  font-size: 14px;
  white-space: pre-wrap;
}
.idx {
  display: grid;
  place-items: center;
  min-width: 23px;
  height: 23px;
  background: var(--tint);
  color: var(--active);
  border-radius: 6px;
  font-size: 12px;
}
.picker {
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 7px 12px;
  max-height: 300px;
  overflow: auto;
}
.picker label {
  padding: 12px 5px;
}
.picker label + label {
  border-top: 1px solid var(--line);
}
.search {
  max-width: 100%;
}
@media (max-width: 860px) {
  .brief-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .list {
    max-height: 220px;
  }
  .pad {
    padding: 16px;
  }
}
</style>
