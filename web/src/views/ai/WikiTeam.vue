<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { computed, onMounted, ref } from 'vue'
import { api, confirmAction, message, success } from '../../api'
import { ai, type EmployeeView } from '../../ai'
import { wikiURL as root, type Page } from '../../wiki'
import { dateTime } from '../../utils'
import { useWorkspace } from '../../stores/workspace'
import Modal from '../../components/Modal.vue'
const props = defineProps<{ manage?: number }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const labels: Record<string, string> = uiLabels({
  overview: '概览',
  glossary: '术语口径',
  procedure: '操作流程',
  risk: '风险与例外',
  figures: '关键数据',
  decisions: '决策纪要',
  faq: '常见问题',
  source: '来源页',
  entity: '实体页',
})
const actions = uiLabels({ read: '阅读', write: '新增与修改', delete: '删除' })
type Rights = Record<keyof typeof actions, string[]>
interface Member {
  department?: string
  subjectId?: number
  agentId?: number
  rights: Rights
}
interface Grant {
  members: Member[]
  revision: number
  stale: boolean
}
interface Item {
  id: number
  title: string
  revision: number
  rights: Rights
}
interface Article {
  id: number
  title: string
  category: string
  body: string
  revision: number
  authorName?: string
  updatedAt?: string
}
interface Shared {
  book: Item
  articles: Article[]
  pages: Page[]
}
const ws = useWorkspace(),
  grant = ref<Grant>(),
  choices = ref<EmployeeView[]>([]),
  busy = ref(true),
  error = ref('')
const books = ref<Item[]>([]),
  agentId = ref(0),
  bookId = ref(0),
  data = ref<Shared>(),
  draft = ref<Article>(),
  type = ref('')
const users = computed(() =>
  ws.members.filter(
    (v) => v.active && v.id !== ws.user?.id && (ws.admin || v.department === ws.user?.department),
  ),
)
const depts = computed(() => [...new Set([ws.user!.department, ...users.value.map((v) => v.department)])])
const route = computed(() => root + '/' + bookId.value + '/team?agentId=' + agentId.value)
const label = (p: Page) => (p.kind === 'template' ? p.key : p.kind)
const filtered = computed(() => data.value?.articles.filter((a) => !type.value || type.value === a.category))
const pages = computed(() =>
  data.value?.pages.filter((p) => (!type.value || type.value === label(p)) && p.evidence.length),
)
const subject = ref('')
function add() {
  if (!subject.value || !grant.value) return
  const s = subject.value
  grant.value.members.push({
    ...(s.startsWith('u:') ? { subjectId: Number(s.slice(2)) } : { department: s.slice(2) }),
    agentId: 0,
    rights: { read: [], write: [], delete: [] },
  })
  subject.value = ''
}
function check(m: Member, key: keyof Rights, category: string, e: Event) {
  const add = (e.target as HTMLInputElement).checked
  if (add) {
    m.rights[key].push(category)
    return
  }
  m.rights[key] = m.rights[key].filter((t) => t !== category)
  if (key === 'read') {
    m.rights.write = m.rights.write.filter((t) => t !== category)
    m.rights.delete = m.rights.delete.filter((t) => t !== category)
  }
}
async function saveRights() {
  if (!grant.value || busy.value) return
  if (grant.value.members.some((m) => !m.rights.read.length)) {
    error.value = ui('请为每个对象选择可读类型，或移除该授权。')
    return
  }
  if (!(await confirmAction(ui('新权限将立即生效，未处理的写回请求将失效。'), ui('保存授权')))) return
  busy.value = true
  error.value = ''
  try {
    await api(
      root + '/' + props.manage + '/sharing',
      { members: grant.value.members, revision: grant.value.revision },
      'PUT',
    )
    success(ui('已更新知识库授权'))
    emit('changed')
    emit('close')
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function read(list = false) {
  busy.value = true
  data.value = undefined
  draft.value = undefined
  type.value = ''
  error.value = ''
  try {
    if (list) {
      books.value = await api(root + '/team?agentId=' + agentId.value)
      bookId.value = books.value.find((v) => v.id === bookId.value)?.id ?? books.value[0]?.id ?? 0
    }
    if (bookId.value) data.value = await api(route.value)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
function create() {
  const allowed = data.value?.book.rights.write ?? []
  if (!allowed.length) return
  draft.value = {
    id: 0,
    title: '',
    body: '',
    category: allowed.includes(type.value) ? type.value : allowed[0],
    revision: 0,
  }
}
async function saveArticle(item: Article, remove = false) {
  if (!data.value || busy.value) return
  if (remove && !(await confirmAction(ui('删除只影响本页共建内容，原始资料继续保留。'), ui('删除共建页'))))
    return
  busy.value = true
  error.value = ''
  try {
    const req = {
      revision: data.value.book.revision,
      articleId: item.id,
      version: item.revision,
      category: item.category,
      title: item.title.trim(),
      body: item.body.trim(),
    }
    await api(route.value, req, remove ? 'DELETE' : 'POST')
    success(remove ? ui('已删除共建页') : ui('已保存共建页'))
    emit('changed')
    await read()
  } catch (e) {
    error.value = message(e)
    data.value = undefined
    draft.value = undefined
  } finally {
    busy.value = false
  }
}
onMounted(async () => {
  try {
    if (ws.can('ai:agent:view', 'ai:agent:run'))
      choices.value = (await ai.agents()).items.filter((v) =>
        v.skills.some((s) => s.run && s.kind === 'knowledge'),
      )
    if (props.manage) {
      const p = await api<Grant>(root + '/' + props.manage + '/sharing')
      for (const m of p.members) {
        m.agentId ??= 0
        m.rights.write ??= []
        m.rights.delete ??= []
      }
      grant.value = p
    } else await read(true)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
})
</script>
<template>
  <Modal wide :title="manage ? ui('知识库授权') : ui('共建知识库')" @close="!busy && emit('close')">
    <div class="stack">
      <p class="alert" v-if="error" role="alert">{{ error }}</p>
      <template v-if="grant">
        <p>
          {{
            ui(
              '共建成员仍须有来源资料的阅读权限。可分别允许直接协作或限定数字员工。个人批注不会共享，来源更新后需复核授权。',
            )
          }}
        </p>
        <p role="alert" class="alert" v-if="grant.stale">
          {{ ui('原授权已过期，请核对来源和成员后重新保存。') }}
        </p>
        <div class="row wrap">
          <label class="grow">
            {{ ui('授权对象') }}
            <select v-model="subject">
              <option value="">{{ ui('选择部门或账号') }}</option>
              <optgroup :label="ui('部门')">
                <option v-for="d in depts" :key="d" :value="'d:' + d">{{ d }}</option>
              </optgroup>
              <optgroup :label="ui('账号')">
                <option v-for="u in users" :key="u.id" :value="'u:' + u.id">
                  {{ u.name }} · {{ u.department }}
                </option>
              </optgroup>
            </select>
          </label>
          <button :disabled="!subject || busy" @click="add">{{ ui('添加对象') }}</button>
        </div>
        <section v-for="(m, i) in grant.members" :key="i" class="sys-box pad stack">
          <div class="spread wrap">
            <b>
              {{
                m.department ||
                ws.members.find((v) => v.id === m.subjectId)?.name ||
                ui('账号 #') + m.subjectId
              }}
            </b>
            <label>
              {{ ui('使用方式') }}
              <select v-model.number="m.agentId">
                <option :value="0">{{ ui('账号直接协作') }}</option>
                <option v-for="a in choices" :key="a.id" :value="a.id">
                  {{ ui('限定员工 · {0}', a.name) }}
                </option>
              </select>
            </label>
            <button class="danger" :disabled="busy" @click="grant.members.splice(i, 1)">
              {{ ui('移除授权') }}
            </button>
          </div>
          <div class="scroll">
            <table>
              <thead>
                <tr>
                  <th>{{ ui('页面类型') }}</th>
                  <th v-for="action in actions" :key="action">{{ action }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(name, k) in labels" :key="k">
                  <td>{{ name }}</td>
                  <td v-for="(action, act) in actions" :key="act">
                    <input
                      type="checkbox"
                      :aria-label="name + ' · ' + action"
                      :checked="m.rights[act].includes(k)"
                      :disabled="busy || (act !== 'read' && !m.rights.read.includes(k))"
                      @change="check(m, act, k, $event)"
                    />
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
        <small v-if="!grant.members.length">{{ ui('尚未共享。移除全部对象并保存可关闭共享。') }}</small>
      </template>
      <template v-else-if="!manage">
        <div class="row wrap">
          <label>
            {{ ui('协作身份') }}
            <select :disabled="busy || !!draft" v-model.number="agentId" @change="read(true)">
              <option :value="0">{{ ui('当前账号') }}</option>
              <option v-for="a in choices" :value="a.id" :key="a.id">{{ a.name }}</option>
            </select>
          </label>
          <label v-if="books.length" class="grow">
            {{ ui('知识库') }}
            <select :disabled="busy || !!draft" v-model.number="bookId" @change="read()">
              <option v-for="b in books" :key="b.id" :value="b.id">{{ b.title }}</option>
            </select>
          </label>
          <button :disabled="busy || !!draft" @click="read(true)">{{ ui('重新载入') }}</button>
        </div>
        <small v-if="!books.length && !busy">{{ ui('当前身份暂无可访问的共建知识库。') }}</small>
        <template v-if="data">
          <div v-if="draft" class="stack">
            <label>
              {{ ui('页面类型') }}
              <select v-model="draft.category" :disabled="!!draft.id">
                <option v-for="k in data.book.rights.write" :key="k" :value="k">{{ labels[k] }}</option>
              </select>
            </label>
            <label>
              {{ ui('共建标题') }}
              <input v-model.trim="draft.title" maxlength="90" />
            </label>
            <label>
              {{ ui('页面正文') }}
              <textarea v-model="draft.body" rows="8" maxlength="8000" />
            </label>
            <div class="actions">
              <button :disabled="busy" @click="draft = undefined">{{ ui('取消编辑') }}</button>
              <button
                class="primary"
                :disabled="busy || !draft.title || !draft.body.trim()"
                @click="saveArticle(draft)"
              >
                {{ ui('保存共建页') }}
              </button>
            </div>
          </div>
          <template v-else>
            <div class="spread wrap">
              <label>
                {{ ui('按类型筛选') }}
                <select v-model="type">
                  <option value="">{{ ui('全部可见页面') }}</option>
                  <option v-for="k in data.book.rights.read" :key="k" :value="k">{{ labels[k] }}</option>
                </select>
              </label>
              <button v-if="data.book.rights.write?.length" class="primary" @click="create">
                {{ ui('新增共建页') }}
              </button>
            </div>
            <article class="sys-box pad stack tight" v-for="x in filtered" :key="x.id">
              <div class="spread wrap">
                <strong class="break">{{ x.title }}</strong>
                <span class="tag">{{ labels[x.category] }}</span>
              </div>
              <p class="break prose">{{ x.body }}</p>
              <div class="spread wrap">
                <small>
                  v{{ x.revision }} · {{ x.authorName }} · {{ x.updatedAt && dateTime(x.updatedAt) }}
                </small>
                <div class="actions">
                  <button v-if="data.book.rights.write?.includes(x.category)" @click="draft = { ...x }">
                    {{ ui('修改') }}
                  </button>
                  <button
                    v-if="data.book.rights.delete?.includes(x.category)"
                    class="danger"
                    @click="saveArticle(x, true)"
                  >
                    {{ ui('删除') }}
                  </button>
                </div>
              </div>
            </article>
            <p v-if="!filtered?.length">{{ ui('暂无此类型的共建页。') }}</p>
            <details v-for="p in pages" class="sys-box pad" :key="p.key">
              <summary>{{ ui('{0} · {1} 条摘录', p.title, p.evidence.length) }}</summary>
              <p class="break" v-for="(quote, i) in p.evidence" :key="i">
                [{{ quote.citation }}] {{ quote.quote }}
              </p>
            </details>
          </template>
        </template>
      </template>
    </div>
    <template #footer>
      <button :disabled="busy" @click="emit('close')">{{ ui('关闭') }}</button>
      <button v-if="manage" class="primary" :disabled="busy || !grant" @click="saveRights">
        {{ ui('保存授权') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.grow {
  min-width: 140px;
  flex: 1;
}
.grow select {
  max-width: 100%;
}
table {
  width: 100%;
  min-width: 440px;
}
th,
td {
  text-align: left;
  padding: 9px;
}
.prose {
  white-space: pre-wrap;
  line-height: 1.8;
}
</style>
