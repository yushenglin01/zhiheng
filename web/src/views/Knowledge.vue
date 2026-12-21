<script setup lang="ts">
import { ui } from '../i18n'

import { ref, watch, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Plus, Search, FileText, PenLine, Trash2, X } from '@lucide/vue'
import { api, message, success, notifyError, confirmAction } from '../api'
import { dateTime, readFile, scopes } from '../utils'
import type { Doc, Hit } from '../types'
import { useWorkspace } from '../stores/workspace'
import KnowledgeWiki from './ai/KnowledgeWiki.vue'
import Briefs from './ai/Briefs.vue'
import Modal from '../components/Modal.vue'
import Empty from '../components/Empty.vue'
import SearchResults from '../components/SearchResults.vue'
import { defineAsyncComponent } from 'vue'
import SourcePage from '../components/SourcePage.vue'
const KnowledgeImport = defineAsyncComponent(() => import('./ai/KnowledgeImport.vue'))
const LibrarySettings = defineAsyncComponent(() => import('./ai/LibrarySettings.vue'))
const importing = ref(false),
  settings = ref(false),
  pages = ref<Doc>()
const ws = useWorkspace()
const route = useRoute(),
  router = useRouter()
const wiki = computed(() => ws.can('ai:library:curate') && route.query.tab === 'wiki')
const topics = computed(() => ws.can('ai:library:curate') && route.query.tab === 'briefs'),
  reading = ref(false)
const docs = ref<Doc[]>([]),
  hits = ref<{ items: Hit[]; warning: string }>(),
  query = ref(''),
  busy = ref(false),
  problem = ref(''),
  saving = ref(false),
  error = ref('')
const form = ref<Doc>(),
  preview = ref<Doc>(),
  departments = computed(() => [...new Set(ws.members.map((u) => u.department))])
const canEdit = (d: Doc) =>
  !d.managed &&
  (ws.admin ||
    (ws.can('knowledge:document:update', 'knowledge:document:delete') && ws.user?.id === d.ownerId))
let epoch = 0
async function load() {
  const t = ++epoch
  busy.value = true
  error.value = ''
  hits.value = undefined
  try {
    if (query.value) {
      const out = await api<{ items: Hit[]; warning: string }>('/search', { query: query.value })
      if (epoch === t) hits.value = out
    } else {
      const out = await api<Doc[]>('/documents')
      if (epoch === t) docs.value = out
    }
  } catch (e) {
    if (epoch === t) error.value = message(e)
  } finally {
    if (epoch === t) busy.value = false
  }
}
watch(
  topics,
  (open) => {
    epoch++
    if (!open) void load()
  },
  { immediate: true },
)
function edit(d?: Doc) {
  problem.value = ''
  form.value = d
    ? { ...d }
    : {
        id: 0,
        title: '',
        body: '',
        level: ws.admin ? 'admin' : ws.manager ? 'manager' : 'member',
        department: ws.user!.department,
        ownerId: ws.user!.id,
        revision: 0,
        updatedAt: '',
      }
}
async function pick(e: Event) {
  const f = (e.target as HTMLInputElement).files?.[0]
  if (!f || !form.value) return
  try {
    const doc = form.value
    reading.value = true
    if (/\.docx$/i.test(f.name)) {
      if (!ws.can('ai:library:import')) throw new Error(ui('无 Word 文档导入权限'))
      if (f.size > 3 * 1024 * 1024) throw new Error(ui('Word 文件大小不能超过 3 MiB'))
      const content = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(String(reader.result).split(',')[1] ?? '')
        reader.onerror = () => reject(new Error(ui('读取文档失败')))
        reader.readAsDataURL(f)
      })
      doc.body = (await api<{ body: string }>('/documents/import-preview', { content })).body
    } else doc.body = await readFile(f, 200000)
    if (!doc.title) doc.title = f.name.replace(/\.(md|txt|docx)$/i, '').slice(0, 100)
    problem.value = ''
  } catch (e) {
    problem.value = message(e)
  } finally {
    reading.value = false
  }
}
async function save() {
  const d = form.value
  if (!d || reading.value || saving.value) return
  saving.value = true
  problem.value = ''
  try {
    const { title, body, level, department, revision } = d
    await api(
      '/documents' + (d.id ? '/' + d.id : ''),
      { title, body, level, department, revision },
      d.id ? 'PUT' : 'POST',
    )
    form.value = undefined
    query.value = ''
    success(ui('文档已保存'))
    await load()
  } catch (e) {
    problem.value = message(e)
  } finally {
    saving.value = false
  }
}
async function remove(d: Doc) {
  if (!(await confirmAction(ui('删除「') + d.title + ui('」后将不能再检索该文档。'), ui('确认删除')))) return
  try {
    await api('/documents/' + d.id, { revision: d.revision }, 'DELETE')
    success(ui('文档已删除'))
    await load()
  } catch (e) {
    notifyError(e)
  }
}
</script>
<template>
  <div class="page">
    <div class="title-row">
      <div>
        <h1>{{ ui('知识库') }}</h1>
        <p>{{ ui('维护业务口径与操作指南，按部门和角色控制阅读权限。') }}</p>
      </div>
      <div class="actions" v-if="!topics && !wiki">
        <button v-if="ws.can('ai:library:sync', 'ai:library:index')" @click="settings = true">
          {{ ui('入库设置') }}
        </button>
        <button v-if="ws.can('ai:library:import')" @click="importing = true">{{ ui('批量导入') }}</button>
        <button
          v-if="!topics && !wiki && ws.can('knowledge:document:create')"
          class="primary"
          @click="edit()"
        >
          <Plus />
          {{ ui('新建文档') }}
        </button>
      </div>
    </div>
    <LibrarySettings v-if="settings" @close="settings = false" @saved="load" />
    <KnowledgeImport v-if="importing" :departments="departments" @close="importing = false" @saved="load" />
    <SourcePage
      v-if="pages"
      :id="pages.id"
      :title="pages.title"
      :page="1"
      :max="pages.pageCount"
      :revision="pages.revision"
      @close="pages = undefined"
    />
    <div v-if="ws.can('ai:library:curate')" class="tabs">
      <button :class="{ selected: !topics && !wiki }" @click="router.replace('/knowledge')">
        {{ ui('知识检索') }}
      </button>
      <button :class="{ selected: topics }" @click="router.replace('/knowledge?tab=briefs')">
        {{ ui('个人专题') }}
      </button>
      <button :class="{ selected: wiki }" @click="router.replace('/knowledge?tab=wiki')">
        {{ ui('知识 Wiki') }}
      </button>
    </div>
    <KnowledgeWiki v-if="wiki" />
    <Briefs v-else-if="topics" />
    <template v-else>
      <form v-if="ws.can('knowledge:document:search')" class="panel pad stack" @submit.prevent="load">
        <div class="row">
          <label class="input-icon grow">
            <Search />
            <input
              v-model.trim="query"
              maxlength="500"
              :placeholder="ui('输入业务关键词，如 ROI')"
              :aria-label="ui('检索知识')"
            />
            <button
              v-if="hits || query"
              type="button"
              :aria-label="ui('清空检索')"
              class="icon"
              @click="
                () => {
                  query = ''
                  load()
                }
              "
            >
              <X />
            </button>
          </label>
          <button class="primary" :disabled="busy">{{ ui('检索') }}</button>
        </div>
        <small>
          {{ ui('检索范围 · 平台知识库{0}', ws.info?.weknora ? ui(' 和内网 WeKnora 授权知识库') : '') }}
        </small>
      </form>
      <Empty v-if="error || busy" class="panel" :busy="busy" :error="error" />
      <template v-else-if="hits">
        <div class="spread">
          <h2>{{ ui('相关片段 · {0}', hits.items.length) }}</h2>
          <button
            class="link"
            @click="
              () => {
                query = ''
                load()
              }
            "
          >
            {{ ui('返回文档列表') }}
          </button>
        </div>
        <SearchResults :hits="hits.items" :warning="hits.warning" />
      </template>
      <template v-else>
        <div class="spread">
          <h2>{{ ui('平台文档') }}</h2>
          <small>{{ ui('最近更新的 {0} 篇', docs.length) }}</small>
        </div>
        <Empty v-if="!docs.length" class="panel" :text="ui('暂无可见文档')" />
        <div class="documents">
          <article v-for="d in docs" :key="d.id" class="panel pad stack">
            <div class="spread">
              <div class="doc-icon"><FileText /></div>
              <div v-if="canEdit(d)" class="row tight">
                <button
                  class="icon"
                  v-if="ws.can('knowledge:document:update')"
                  :aria-label="ui('编辑文档')"
                  @click="edit(d)"
                >
                  <PenLine />
                </button>
                <button
                  class="icon"
                  v-if="ws.can('knowledge:document:delete')"
                  :aria-label="ui('删除文档')"
                  @click="remove(d)"
                >
                  <Trash2 />
                </button>
              </div>
            </div>
            <div class="stack tight grow">
              <button class="link heading" @click="preview = d">{{ d.title }}</button>
              <p class="text-muted break">{{ d.body.slice(0, 180) }}</p>
            </div>
            <div class="row wrap tight">
              <span class="tag">{{ d.department === '*' ? ui('全公司') : d.department }}</span>
              <span class="tag positive">{{ scopes[d.level] }}</span>
              <span class="tag" v-if="d.managed">{{ ui('目录同步') }}</span>
              <button
                v-if="d.pageCount && ws.can('knowledge:document:search')"
                class="link"
                @click="pages = d"
              >
                {{ ui('查看原文 · {0} 页', d.pageCount) }}
              </button>
            </div>
            <small>{{ ui('{0} 更新 · v{1}', dateTime(d.updatedAt), d.revision) }}</small>
          </article>
        </div>
      </template>
    </template>
    <Modal v-if="preview" :title="ui('阅读文档')" wide @close="preview = undefined">
      <div class="stack">
        <h2 class="break">{{ preview.title }}</h2>
        <small>{{ dateTime(preview.updatedAt) }} · v{{ preview.revision }}</small>
        <hr />
        <p class="break content">{{ preview.body }}</p>
      </div>
    </Modal>
    <Modal
      v-if="form"
      :title="form.id ? ui('编辑文档') : ui('新建文档')"
      wide
      @close="!saving && (form = undefined)"
    >
      <form id="doc" class="stack" @submit.prevent="save">
        <label>
          {{ ui('标题') }}
          <input v-model.trim="form.title" required maxlength="100" />
        </label>
        <div class="grid">
          <label>
            {{ ui('可见部门') }}
            <select v-model="form.department" :disabled="!ws.admin">
              <option v-if="ws.admin" value="*">{{ ui('全部部门') }}</option>
              <option v-for="d in departments" :key="d" :value="d">{{ d }}</option>
            </select>
          </label>
          <label>
            {{ ui('可见范围') }}
            <select v-model="form.level">
              <option v-for="(s, k) in scopes" :key="k" :disabled="k === 'admin' && !ws.admin" :value="k">
                {{ s }}
              </option>
            </select>
          </label>
        </div>
        <label v-if="!form.pageCount">
          {{
            ui(
              '{0}（将替换下方内容）',
              ws.can('ai:library:import')
                ? ui('从 Word、Markdown 或 TXT 文件读取正文')
                : ui('从 UTF-8 文本文件读取正文'),
            )
          }}
          <input
            type="file"
            :disabled="reading"
            :accept="ws.can('ai:library:import') ? '.txt,.md,.docx' : '.txt,.md'"
            @change="pick"
          />
          <small v-if="ws.can('ai:library:import')">
            {{ ui('Word 仅支持 .docx 正文，最多 3 MiB。图片、嵌入对象和排版不导入。') }}
          </small>
        </label>
        <label>
          {{ ui('正文') }}
          <textarea
            v-model="form.body"
            :readonly="!!form.pageCount"
            required
            rows="10"
            maxlength="50000"
            :placeholder="ui('输入或粘贴纯文本，最多 5 万字')"
          ></textarea>
        </label>
        <small>{{ ui('保存到平台知识库，仅在平台内检索。文档不自动上传到 WeKnora。') }}</small>
      </form>
      <template #footer>
        <div v-if="problem" class="alert bad" role="alert">{{ problem }}</div>
        <button :disabled="saving" @click="form = undefined">{{ ui('取消') }}</button>
        <button form="doc" class="primary" :disabled="saving || reading">{{ ui('保存文档') }}</button>
      </template>
    </Modal>
  </div>
</template>
<style scoped>
.documents {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(310px, 100%), 1fr));
  gap: 16px;
}
.doc-icon {
  display: grid;
  place-items: center;
  color: var(--brand);
  background: var(--tint);
  border-radius: 10px;
  width: 38px;
  height: 38px;
}
.heading {
  align-self: flex-start;
  min-width: 0;
  max-width: 100%;
  padding: 0;
  white-space: normal;
  text-align: left;
  color: var(--ink);
  font-size: 16px;
  font-weight: 610;
  overflow-wrap: anywhere;
}
article p {
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
  line-height: 1.8;
  font-size: 13px;
}
.content {
  line-height: 1.95;
}
</style>
