<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { computed, onMounted, ref, watch } from 'vue'
import {
  Plus,
  RefreshCw,
  FilePenLine,
  CalendarClock,
  ChevronRight,
  ShieldCheck,
  Settings2,
  Lightbulb,
  Image,
  BookOpen,
  Search,
  Layers,
  GalleryVerticalEnd,
  Newspaper,
} from '@lucide/vue'
import { useWorkspace } from '../../stores/workspace'
import { message } from '../../api'
import { dayISO, dateTime } from '../../utils'
import {
  views,
  themes,
  layouts,
  states,
  articles,
  at,
  type Tab,
  type Summary,
  type Idea,
  type Detail,
} from '../../content'
import Editor from './Editor.vue'
import Reader from './Reader.vue'
import Calendar from './Calendar.vue'
import Preferences from './Preferences.vue'
const ws = useWorkspace()
const canEdit = computed(() => ws.can('ai:content:edit')),
  canReview = computed(() => ws.can('ai:content:review'))
const tab = ref<Tab>(canEdit.value ? 'mine' : canReview.value ? 'review' : 'published'),
  mode = ref<'list' | 'editor' | 'reader'>('list')
const selected = ref<Detail>(),
  seed = ref<Idea>(),
  month = ref(dayISO().slice(0, 7)),
  query = ref(''),
  items = ref<Summary[]>([]),
  ideas = ref<Idea[]>([]),
  before = ref(0),
  busy = ref(false),
  issue = ref(''),
  prefs = ref<'policy' | 'personal'>()
const icons = { article: BookOpen, bulletin: Newspaper, cards: GalleryVerticalEnd }
const empty = uiLabels({
  mine: '从第一份草稿开始',
  published: '暂时没有可阅读的文章',
  archive: '没有归档的稿件',
  review: '当前没有待复核或已排期的稿件',
  calendar: '',
})
const showIdeas = computed(() => canEdit.value && tab.value === 'mine')
const tabs = computed(
  () =>
    Object.entries(views).filter(([k]) =>
      k === 'review' ? canReview.value : ['mine', 'archive'].includes(k) ? canEdit.value : true,
    ) as [Tab, string][],
)
let stamp = 0
async function load(more = false) {
  const task = ++stamp
  issue.value = ''
  busy.value = true
  try {
    let next = more ? before.value : 0
    const rows = more ? [...items.value] : []
    do {
      const v = await articles.list(tab.value, month.value, query.value, next)
      if (task !== stamp) return
      rows.push(...v.items)
      next = v.before
    } while (next && (tab.value === 'calendar' || rows.length === 0))
    before.value = next
    items.value = rows
    if (showIdeas.value) {
      const choices = await articles.ideas()
      if (task === stamp) ideas.value = choices
    }
  } catch (e) {
    if (task === stamp) {
      issue.value = message(e)
      items.value = []
      ideas.value = []
    }
  } finally {
    if (task === stamp) busy.value = false
  }
}
function change(v: Tab) {
  if (tab.value === v) return
  tab.value = v
  items.value = []
  query.value = ''
  before.value = 0
  load()
}
function changeMonth(v: string) {
  month.value = v
  items.value = []
  load()
}
function create(idea?: Idea) {
  stamp++
  busy.value = false
  issue.value = ''
  selected.value = undefined
  seed.value = idea
  mode.value = 'editor'
}
function back() {
  mode.value = 'list'
  selected.value = undefined
  seed.value = undefined
  load()
}
async function read(id: number) {
  const task = ++stamp
  busy.value = true
  issue.value = ''
  try {
    const d = await articles.read(id)
    if (task !== stamp) return
    selected.value = d
    seed.value = undefined
    mode.value = 'reader'
  } catch (e) {
    if (task === stamp) {
      issue.value = message(e)
      selected.value = undefined
      mode.value = 'list'
    }
  } finally {
    if (task === stamp) busy.value = false
  }
}
function preferences(changed?: boolean) {
  prefs.value = undefined
  if (changed) load()
}
watch(mode, () => window.scrollTo({ top: 0 }))
onMounted(() => load())
</script>
<template>
  <Editor
    v-if="mode === 'editor'"
    :detail="selected"
    :inert="busy"
    :idea="seed"
    @saved="read"
    @back="selected ? (mode = 'reader') : back()"
  />
  <Reader
    v-else-if="mode === 'reader' && selected"
    :key="selected.post.id + '-' + selected.post.revision"
    :detail="selected"
    :inert="busy"
    @back="back"
    @edit="mode = 'editor'"
    @reload="read"
  />
  <div v-else class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('内容工作室') }}</h1>
        <p>{{ ui('整理内部资料，编辑图文与卡片，由另一位同事复核后发布。') }}</p>
      </div>
      <div class="actions">
        <button v-if="ws.can('ai:content:policy')" @click="prefs = 'policy'">
          <ShieldCheck />
          {{ ui('用词规则') }}
        </button>
        <button v-if="canEdit" @click="prefs = 'personal'">
          <Settings2 />
          {{ ui('写作偏好') }}
        </button>
        <button v-if="canEdit" class="primary" @click="create()">
          <Plus />
          {{ ui('新建稿件') }}
        </button>
      </div>
    </div>
    <p v-if="issue" class="alert bad" role="alert">{{ issue }}</p>
    <div :class="{ studio: showIdeas }">
      <section class="panel list" :aria-busy="busy">
        <nav class="sys-tabs" :aria-label="ui('稿件分类')">
          <button v-for="[k, v] in tabs" :key="k" :aria-pressed="tab === k" @click="change(k)">
            {{ v }}
          </button>
        </nav>
        <div class="pad" v-if="tab === 'calendar'">
          <Calendar :month="month" :items="items" @read="read" @change="changeMonth" />
        </div>
        <template v-else>
          <div class="toolbar spread wrap">
            <form class="actions" @submit.prevent="load()">
              <input
                :aria-label="ui('搜索标题')"
                v-model.trim="query"
                :placeholder="ui('搜索稿件标题')"
                maxlength="80"
                type="search"
                @search="load()"
              />
              <button :aria-label="ui('搜索稿件')">
                <Search />
                {{ ui('搜索') }}
              </button>
            </form>
            <button :aria-label="ui('刷新稿件')" class="icon" :disabled="busy" @click="load()">
              <RefreshCw />
            </button>
          </div>
          <div v-if="!items.length" class="welcome">
            <div class="sheet"><FilePenLine /></div>
            <h2>{{ busy ? ui('正在读取稿件…') : query ? ui('没有匹配的标题') : empty[tab] }}</h2>
            <p v-if="!busy && showIdeas && !query">{{ ui('可以直接新建，或从选题建议中挑一个方向。') }}</p>
            <button v-if="!busy && showIdeas && !query" @click="create()">
              <Plus />
              {{ ui('开始写作') }}
            </button>
          </div>
          <div v-else class="rows">
            <button
              v-for="v in items"
              :key="v.post.id"
              class="entry"
              @click="read(v.post.id)"
              :disabled="busy"
            >
              <span class="doc" :style="{ background: themes[v.theme].tint, color: themes[v.theme].ink }">
                <component :is="icons[v.layout]" />
              </span>
              <span class="grow stack tight">
                <b>{{ v.post.title }}</b>
                <small class="row wrap">
                  {{ layouts[v.layout] }} ·
                  {{ v.post.audience === 'workspace' ? ui('全工作空间') : v.post.department }} · v{{
                    v.post.revision
                  }}
                  <Image v-if="v.illustrated" />
                  <strong v-if="v.stale">{{ ui('资料已更新') }}</strong>
                </small>
              </span>
              <span class="tag" :class="v.post.state">{{ states[v.post.state] }}</span>
              <span class="timing">
                <CalendarClock v-if="v.post.scheduledAt" />
                {{ dateTime(at(v.post)) }}
              </span>
              <ChevronRight />
            </button>
          </div>
          <div class="more" v-if="before">
            <button @click="load(true)" :disabled="busy">{{ ui('加载更多') }}</button>
          </div>
        </template>
      </section>
      <aside v-if="showIdeas" class="panel pad stack">
        <div class="spread">
          <h2 class="row">
            <Lightbulb />
            {{ ui('选题建议') }}
          </h2>
          <span class="tag">
            <Layers />
            {{ ideas.length }}
          </span>
        </div>
        <small>{{ ui('从可见资料与个人方向中推荐，略过本人近 30 天用过的标题。') }}</small>
        <div class="ideas">
          <button v-for="i in ideas" :key="i.title" :disabled="busy" @click="create(i)">
            <span class="grow stack tight">
              <small>{{ i.origin }}</small>
              <b>{{ i.title }}</b>
            </span>
            <Plus />
          </button>
          <small v-if="!ideas.length && !busy">
            {{ ui('已使用所有建议。可在写作偏好中添加新的选题方向。') }}
          </small>
        </div>
      </aside>
    </div>
    <Preferences v-if="prefs" :policy="prefs === 'policy'" @close="preferences" />
  </div>
</template>
<style scoped>
.studio {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 310px;
  align-items: start;
  gap: 20px;
}
.list {
  overflow: hidden;
}
.toolbar {
  padding: 18px 22px;
}
.toolbar input {
  width: min(235px, 45vw);
}
.welcome {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 14px;
  text-align: center;
  min-height: 354px;
  padding: 30px;
}
.sheet {
  width: 66px;
  height: 66px;
  display: grid;
  place-items: center;
  color: var(--brand);
  border-radius: 20px;
  background: var(--lavender, #eeefff);
  margin-bottom: 6px;
}
.sheet svg {
  width: 29px;
  height: 29px;
}
.welcome p,
aside > small {
  font-size: 13px;
  line-height: 1.75;
  color: var(--muted);
}
.entry,
.ideas button {
  width: 100%;
  border: 0;
  border-top: 1px solid var(--line);
  box-shadow: none;
  border-radius: 0;
  white-space: normal;
  padding: 20px 22px;
  display: flex;
  align-items: center;
  justify-content: start;
  gap: 14px;
  text-align: left;
  overflow-wrap: anywhere;
  line-height: 1.5;
}
.entry b {
  font-size: 15px;
  font-weight: 600;
}
.entry .doc {
  display: grid;
  place-items: center;
  width: 43px;
  height: 43px;
  flex: none;
  border-radius: 12px;
}
.doc svg {
  width: 20px;
  height: 20px;
}
.timing {
  display: flex;
  align-items: center;
  gap: 5px;
  color: var(--muted);
  font-size: 12px;
  font-weight: 400;
}
.entry > svg {
  color: var(--quiet-ink, #98a2ba);
}
.entry .tag {
  white-space: nowrap;
}
.entry small {
  font-size: 12px;
  font-weight: 420;
}
.entry .published {
  background: var(--soft, #e5f6ed);
  color: var(--green-ink, #167155);
}
.entry .pending {
  background: var(--amber-wash, #fff4dc);
  color: var(--amber-ink, #945518);
}
.entry .scheduled {
  background: var(--lavender, #eeefff);
  color: var(--brand);
}
.entry .rejected,
.entry .blocked,
.entry strong {
  color: var(--red-ink, #b34046);
}
.more {
  padding: 14px;
  text-align: center;
}
.ideas button {
  padding: 14px 3px;
}
.ideas b {
  font-size: 14px;
  font-weight: 560;
}
.ideas {
  max-height: 520px;
  overflow-y: auto;
}
.ideas svg,
aside h2 svg {
  color: var(--brand);
}
.ideas svg {
  flex: none;
}
.ideas small {
  font-size: 12px;
}
@media (max-width: 1170px) {
  .studio {
    grid-template-columns: minmax(0, 1fr);
  }
  .ideas {
    display: grid;
    gap: 12px;
    grid-template-columns: repeat(auto-fit, minmax(min(230px, 100%), 1fr));
  }
}
@media (max-width: 780px) {
  .entry {
    flex-wrap: wrap;
    padding: 16px;
    gap: 10px;
  }
  .entry .timing {
    width: 100%;
    margin-left: 54px;
  }
  .entry > svg {
    display: none;
  }
  .toolbar {
    padding: 14px;
  }
  .toolbar form {
    flex: 1;
  }
  .toolbar button {
    padding: 8px;
  }
  .entry .doc {
    width: 38px;
    height: 38px;
  }
}
</style>
