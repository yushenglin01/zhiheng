<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import { Play, RefreshCw, Plus, ArrowRight, Search, X } from '@lucide/vue'
import { api, confirmAction, workspacePath, message, success } from '../../api'
import Modal from '../../components/Modal.vue'
import { useWorkspace } from '../../stores/workspace'
import { wikiURL } from '../../wiki'
import {
  categoryNames,
  origins,
  states,
  uses,
  kinds,
  type Studio,
  type Job,
  type Article,
  type Recipe,
  type Folder,
} from '../../wikiStudio'
import { dateTime } from '../../utils'
const props = defineProps<{ bookId: number }>()
defineEmits<{ close: [] }>()
const base = wikiURL + '/' + props.bookId + '/studio'
const ws = useWorkspace()
const busy = ref(false),
  error = ref(''),
  data = ref<Studio>(),
  recipe = ref<Recipe>(),
  consent = ref(false),
  tab = ref('任务与研究'),
  question = ref(''),
  live = ref<Job>(),
  selected = ref<Job>(),
  editing = ref<Article>(),
  repairs = ref<Record<string, string>>({}),
  folders = ref<Folder[]>([])
const name = ref(''),
  days = ref(14),
  scopes = ref(['search']),
  token = ref('')
const tabs = [
  '任务与研究',
  '加工配置',
  '页面维护',
  '实体与概览',
  '入库异常',
  ...(ws.can('ai:library:key') ? ['访问密钥'] : []),
]
const available = computed(() => data.value?.articles.filter((x) => !x.archived) || [])
const failures = computed(() =>
  folders.value.filter((x) => x.issue || x.files.some((v) => v.state === 'failed')),
)
const choice = computed({
  get: () => (recipe.value?.agentId ? recipe.value.agentId + '/' + recipe.value.skillId : ''),
  set: (v: string) => {
    if (recipe.value) {
      const [id, skill] = v.split('/')
      recipe.value.agentId = Number(id) || 0
      recipe.value.skillId = Number(skill) || 0
      consent.value = false
    }
  },
})
let stream: EventSource | undefined
let closed = false
function showJob(j: Job) {
  selected.value = j
  if (['queued', 'running'].includes(j.state)) watchJob(j)
}
function watchJob(j: Job) {
  if (closed || (stream && live.value?.id === j.id)) return
  stream?.close()
  live.value = j
  const feed = new EventSource(workspacePath() + base + '/jobs/' + j.id)
  stream = feed
  feed.onmessage = (v) => {
    const x = JSON.parse(v.data) as Job
    if (closed || feed !== stream) return
    live.value = x
    if (!['queued', 'running'].includes(x.state)) {
      feed.close()
      stream = undefined
      live.value = undefined
      selected.value = x
      void refresh()
    }
  }
  feed.onerror = () => {
    if (feed.readyState === EventSource.CLOSED) {
      feed.close()
      stream = undefined
      live.value = undefined
      error.value = ui('进度连接已关闭，请刷新核对任务与资料权限。')
    }
  }
}
onBeforeUnmount(() => {
  closed = true
  stream?.close()
  token.value = ''
})
async function load(reset = false) {
  const fresh = await api<Studio>(base)
  if (closed) return
  data.value = fresh
  if (reset || !recipe.value) {
    recipe.value = structuredClone(fresh.plan.recipe)
    consent.value = false
  }
  const current = fresh.jobs.find((j) => ['queued', 'running'].includes(j.state))
  if (current) watchJob(current)
  if (selected.value) selected.value = fresh.jobs.find((j) => j.id === selected.value?.id)
}
async function refresh() {
  try {
    error.value = ''
    await load()
    if (ws.can('ai:library:sync')) folders.value = await api('/knowledge/folders')
  } catch (e) {
    error.value = message(e)
    data.value = undefined
    selected.value = undefined
    token.value = ''
  }
}
onMounted(refresh)
async function act(fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await fn()
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
function save() {
  if (!recipe.value) return
  void act(async () => {
    await api(
      base,
      { revision: data.value?.book.revision, recipe: recipe.value, consent: consent.value },
      'PUT',
    )
    await load(true)
    success(ui('加工配置已保存'))
    tab.value = '任务与研究'
  })
}
async function start(kind: keyof typeof kinds, q = '') {
  if (!data.value?.jobsEnabled || live.value) return
  if (
    data.value.plan.recipe.agentId &&
    ['process', 'research'].includes(kind) &&
    !(await confirmAction(ui('将选取本专题材料交给已授权的内网模型，计入额度。'), ui('开始加工')))
  )
    return
  await act(async () => {
    const item = await api<Job>(base + '/jobs', { revision: data.value?.book.revision, kind, question: q })
    selected.value = undefined
    tab.value = '任务与研究'
    watchJob(item)
  })
}
function addTemplate() {
  recipe.value?.templates.push({ name: '', category: 'overview', scope: 'collection', prompt: '' })
}
function addEntity() {
  recipe.value?.entities.push({ kind: '', name: '', aliases: [] })
}
function setAliases(i: number, input: Event) {
  if (recipe.value)
    recipe.value.entities[i]!.aliases = (input.target as HTMLInputElement).value
      .split(/[,，]/)
      .map((s) => s.trim())
      .filter(Boolean)
}
function duplicate(v: Article) {
  return available.value.some(
    (x) =>
      x.id !== v.id && x.title === v.title && x.privatePage === v.privatePage && x.category === v.category,
  )
}
async function change(action: string, v?: Article) {
  if (action === 'merge' && v) {
    const affected = available.value.filter(
      (x) =>
        x.id !== v.id && x.title === v.title && x.category === v.category && x.privatePage === v.privatePage,
    )
    if (
      !(await confirmAction(
        ui('以下页面将并入当前页，原页归档可恢复。') +
          affected.map((x) => ' #' + x.id + ' · ' + x.body.slice(0, 80)).join(' / '),
        ui('合并同名页'),
      ))
    )
      return
  }
  if (
    action === 'dismiss' &&
    !(await confirmAction(ui('归档已失效的历史页。原文不会带入新版本。'), ui('归档失效页')))
  )
    return
  await act(async () => {
    const changes = Object.fromEntries(
      Object.entries(repairs.value).filter(([k, v]) => v && data.value?.broken.includes(k)),
    )
    await api(base + '/pages', {
      action,
      revision: data.value?.book.revision,
      id: v?.id,
      version: v?.revision,
      title: v?.title,
      body: v?.body,
      changes,
    })
    editing.value = undefined
    repairs.value = {}
    await load()
    success(ui('页面已更新'))
  })
}
function retry(f: Folder) {
  void act(async () => {
    await api('/knowledge/folders/' + f.alias, { action: 'retry', revision: f.revision, minutes: f.minutes })
    await refresh()
  })
}
async function issue(revoke?: number) {
  if (
    !(await confirmAction(
      revoke
        ? ui('撤销后，使用此密钥的客户端将无法继续访问。')
        : ui('密钥只能查看一次。密钥可读取授权范围内的资料，研究请求可能消耗模型额度。'),
      revoke ? ui('撤销密钥') : ui('签发密钥'),
    ))
  )
    return
  await act(async () => {
    token.value = ''
    const r = await api<{ token: string }>(base + '/keys', {
      revision: data.value?.book.revision,
      name: name.value,
      days: days.value,
      scopes: scopes.value,
      revoke,
    })
    token.value = r.token
    await load()
  })
}
function pick(label: string) {
  tab.value = label
  token.value = ''
  editing.value = undefined
}
</script>
<template>
  <Modal :title="ui('知识加工')" wide @close="$emit('close')">
    <section class="stack studio">
      <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
      <div class="row wrap">
        <strong class="grow">{{ data?.book.title }}</strong>
        <small v-if="data">
          {{
            ui(
              '知识库 #{0} · {1} 篇资料 · {2} 个分块 · 复用 {3} 块',
              data.book.id,
              data.book.materials.length,
              data.chunks,
              data.reused,
            )
          }}
        </small>
        <button class="flat" :disabled="busy" @click="refresh">
          <RefreshCw />
          {{ ui('刷新') }}
        </button>
      </div>
      <template v-if="data && recipe">
        <nav class="row wrap" :aria-label="ui('专题加工工具')">
          <button
            v-for="label in tabs"
            :key="label"
            class="flat"
            :class="{ chosen: tab === label }"
            :aria-pressed="tab === label"
            @click="pick(label)"
          >
            {{ ui(label) }}
          </button>
        </nav>
        <div class="alert" v-if="data.stale">
          {{ ui('来源发生变更，{0} 个历史页面的依据已失效。重新核对前不显示旧正文。', data.stale) }}
          <button class="flat" @click="change('dismiss')">{{ ui('归档失效页') }}</button>
        </div>
        <div class="stack" v-if="tab === '任务与研究'">
          <div class="alert" v-if="!data.jobsEnabled">
            {{ ui('此知识库暂停加工和研究。历史结果可按原权限查看，已有计划将在恢复后继续。') }}
          </div>
          <div class="study stack" v-else>
            <div class="row wrap">
              <strong class="grow">{{ ui('专题研究') }}</strong>
              <small>
                {{ data.plan.recipe.agentId ? ui('授权内网模型') : ui('本地原文摘录') }} ·
                {{ data.plan.nextAt ? ui('下次运行 ') + dateTime(data.plan.nextAt) : ui('未设每日计划') }}
              </small>
            </div>
            <div class="row wrap">
              <input
                :aria-label="ui('研究问题')"
                v-model.trim="question"
                maxlength="500"
                class="grow"
                :placeholder="ui('输入问题，交叉检索当前资料与相同实体')"
                @keyup.enter="question && start('research', question)"
              />
              <button
                class="primary"
                :disabled="busy || !!live || !question"
                @click="start('research', question)"
              >
                <Search />
                {{ ui('开始研究') }}
              </button>
            </div>
            <div class="row wrap">
              <button :disabled="busy || !!live" @click="start('process')">
                <Play />
                {{ ui('运行流水线') }}
              </button>
              <button :disabled="busy || !!live" @click="start('rebuild')">{{ ui('重建缓存') }}</button>
              <button :disabled="busy || !!live" @click="start('overview')">{{ ui('更新概览') }}</button>
            </div>
          </div>
          <div v-if="live || selected" class="block stack" aria-live="polite">
            <b>{{ (live || selected)?.question || (live || selected)?.phase }}</b>
            <progress v-if="live" :value="live.progress" max="100" />
            <small>{{ (live || selected)?.events?.join(' → ') }}</small>
            <template v-if="selected?.result && !live">
              <div class="body">{{ selected.result.body }}</div>
              <small>{{ ui('引用逐字匹配原文，结论请自行复核。') }}</small>
              <div v-for="(s, i) in selected.result.evidence" :key="i" class="evidence">
                {{ ui('分块 #{0} · {1}', s.chunk, s.quote) }}
              </div>
            </template>
          </div>
          <b>{{ ui('运行记录') }}</b>
          <small v-if="!data.jobs.length">
            {{ ui('尚无记录。默认按专题提取摘要，可在加工配置中新增模板。') }}
          </small>
          <button class="job" v-for="j in data.jobs" :key="j.id" @click="showJob(j)">
            <span>{{ kinds[j.kind] }} · {{ origins[j.origin] }}</span>
            <span class="grow">{{ j.phase }}</span>
            <small>{{ states[j.state] }} · {{ dateTime(j.createdAt) }}</small>
            <ArrowRight />
          </button>
        </div>
        <div v-if="tab === '加工配置'" class="stack">
          <div class="row wrap">
            <label class="grow">
              {{ ui('加工方式') }}
              <select v-model="choice">
                <option value="">{{ ui('本地提取原文') }}</option>
                <option
                  v-for="c in data.choices"
                  :key="c.id + '/' + c.skillId"
                  :value="c.id + '/' + c.skillId"
                >
                  {{ c.name }}
                </option>
              </select>
            </label>
            <label class="row">
              <input v-model="recipe.auto" type="checkbox" />
              {{ ui('来源更新时自动加工') }}
            </label>
            <label class="row">
              <input v-model="recipe.daily" type="checkbox" />
              {{ ui('每日定时') }}
            </label>
            <label v-if="recipe.daily">
              {{ ui('北京时间') }}
              <select v-model="recipe.hour">
                <option v-for="n in 24" :key="n" :value="n - 1">{{ ui('{0} 时', n - 1) }}</option>
              </select>
            </label>
          </div>
          <label v-if="choice" class="row">
            <input v-model="consent" type="checkbox" />
            {{ ui('同意将当前资料、研究问题及未人工修改的旧稿提交给所选内网模型，用于已配置的加工和研究') }}
          </label>
          <div class="row">
            <b class="grow">{{ ui('页面类型与提取模板') }}</b>
            <button :disabled="recipe.templates.length >= 6" @click="addTemplate">
              <Plus />
              {{ ui('新增模板') }}
            </button>
          </div>
          <div v-for="(t, i) in recipe.templates" :key="i" class="block stack">
            <div class="row wrap">
              <input
                v-model.trim="t.name"
                class="grow"
                maxlength="44"
                :aria-label="ui('页面类型')"
                :placeholder="ui('类型名称')"
              />
              <select v-model="t.category" :aria-label="ui('页面分类')">
                <option v-for="(label, k) in categoryNames" :key="k" :value="k">{{ label }}</option>
              </select>
              <select v-model="t.scope" :aria-label="ui('加工范围')">
                <option value="collection">{{ ui('跨文档聚合') }}</option>
                <option value="document">{{ ui('每篇单独提取') }}</option>
              </select>
              <button
                class="icon"
                :aria-label="ui('移除模板')"
                :disabled="recipe.templates.length === 1"
                @click="recipe.templates.splice(i, 1)"
              >
                <X />
              </button>
            </div>
            <input
              v-model.trim="t.prompt"
              maxlength="220"
              :aria-label="ui('提取要求')"
              :placeholder="ui('例如，找出付款条件与审批时限')"
            />
          </div>
          <div class="row">
            <b class="grow">{{ ui('实体词典') }}</b>
            <button :disabled="recipe.entities.length >= 100" @click="addEntity">
              <Plus />
              {{ ui('新增实体') }}
            </button>
          </div>
          <div v-for="(v, i) in recipe.entities" :key="i" class="row wrap dictionary">
            <input v-model.trim="v.kind" :aria-label="ui('实体类型')" :placeholder="ui('类型')" />
            <input v-model.trim="v.name" :aria-label="ui('标准名称')" :placeholder="ui('标准名称')" />
            <input
              :value="v.aliases?.join('，')"
              @change="setAliases(i, $event)"
              :aria-label="ui('实体别名')"
              :placeholder="ui('多个别名用逗号分开')"
            />
            <button class="icon" :aria-label="ui('移除实体')" @click="recipe.entities.splice(i, 1)">
              <X />
            </button>
          </div>
          <div class="row wrap">
            <small class="grow">{{ ui('模型只生成有原文依据的私有候选页。人工修改后自动保留。') }}</small>
            <button
              class="primary"
              :disabled="
                busy ||
                !!live ||
                (!!choice && !consent) ||
                (!data.jobsEnabled && (recipe.auto || recipe.daily))
              "
              @click="save"
            >
              {{ ui('保存加工配置') }}
            </button>
          </div>
        </div>
        <div class="stack" v-if="tab === '页面维护'">
          <div class="block stack" v-if="data.broken.length">
            <b>{{ ui('批量修复失效链接') }}</b>
            <label class="row wrap" v-for="k in data.broken" :key="k">
              {{ k }}
              <ArrowRight />
              <select v-model="repairs[k]">
                <option value="">{{ ui('暂不处理') }}</option>
                <option v-for="v in available" :key="v.id" :value="v.title">{{ v.title }}</option>
              </select>
            </label>
            <button :disabled="busy || !Object.values(repairs).some(Boolean)" @click="change('repair')">
              {{ ui('修复已选链接') }}
            </button>
          </div>
          <small v-if="!data.articles.length">{{ ui('运行流水线或新增共建页后在这里维护。') }}</small>
          <article class="block stack" v-for="v in data.articles" :key="v.id">
            <div class="row wrap">
              <b class="grow">{{ v.title }}</b>
              <small>
                {{ categoryNames[v.category] }} · {{ v.privatePage ? ui('仅自己') : ui('共建') }} ·
                {{ v.archived ? ui('已归档') : v.edited ? ui('人工维护') : ui('自动生成') }}
              </small>
              <strong v-if="v.needsReview && !v.archived">{{ ui('待复核') }}</strong>
            </div>
            <template v-if="editing?.id === v.id">
              <label>
                {{ ui('页面名称') }}
                <input v-model.trim="editing.title" maxlength="80" />
              </label>
              <label>
                {{ ui('页面正文') }}
                <textarea v-model="editing.body" rows="6" maxlength="8000" />
              </label>
              <div class="row wrap">
                <button @click="editing = undefined">{{ ui('取消修改') }}</button>
                <button
                  class="primary"
                  :disabled="busy"
                  @click="change(editing.body === v.body ? 'rename' : 'edit', editing)"
                >
                  {{ ui('保存并修链') }}
                </button>
              </div>
            </template>
            <template v-else>
              <div class="body">{{ v.body }}</div>
              <small v-for="(s, i) in v.evidence" :key="i">
                {{ ui('分块 #{0} · {1}', s.chunk, s.quote) }}
              </small>
              <div class="row wrap" v-if="!v.archived">
                <button @click="editing = { ...v }">{{ ui('编辑或改名') }}</button>
                <button v-if="v.needsReview" @click="change('review', v)">{{ ui('确认复核') }}</button>
                <button v-if="duplicate(v)" @click="change('merge', v)">{{ ui('合并同名页') }}</button>
                <button @click="change('archive', v)">{{ ui('归档页面') }}</button>
              </div>
              <button v-else @click="change('restore', v)">{{ ui('恢复页面') }}</button>
            </template>
          </article>
        </div>
        <div class="stack" v-if="tab === '实体与概览'">
          <small v-if="!data.chunks">{{ ui('当前版本尚无缓存，请到任务与研究重建。') }}</small>
          <template v-else>
            <b>{{ ui('概览 · {0}', dateTime(data.cacheAt)) }}</b>
            <div v-for="s in data.graph.pages?.[0]?.evidence" :key="s.citation" class="evidence">
              [{{ s.citation }}] {{ s.quote }}
            </div>
            <b>{{ ui('实体 {0} · 关联 {1}', data.entities.length, data.graph.edges?.length) }}</b>
            <div v-for="v in data.entities" :key="v.kind + v.name" class="row wrap">
              <strong>{{ v.name }}</strong>
              <small>{{ ui('{0} · 出现形式 {1}', v.kind, v.mentions.join('、')) }}</small>
            </div>
          </template>
        </div>
        <div v-if="tab === '入库异常'" class="stack">
          <small v-if="!ws.can('ai:library:sync')">{{ ui('需要目录同步权限。') }}</small>
          <template v-else>
            <small>{{ ui('来自你有权管理的全部入库目录。') }}</small>
            <div v-if="!failures.length">{{ ui('当前没有目录入库异常。') }}</div>
            <div class="block stack" v-for="f in failures" :key="f.alias">
              <div class="row wrap">
                <b class="grow">{{ f.name }}</b>
                <button :disabled="busy || !f.enabled" @click="retry(f)">{{ ui('重试失败文件') }}</button>
              </div>
              <small v-if="f.issue">{{ f.issue }}</small>
              <div v-for="file in f.files.filter((x) => x.state === 'failed')" :key="file.path">
                {{ ui('{0} · {1} · 已试 {2} 次', file.path, file.issue, file.attempts) }}
              </div>
            </div>
          </template>
        </div>
        <div v-if="tab === '访问密钥'" class="stack">
          <small>
            {{
              ui(
                '仅限本专题与当前文档集合。资料版本变化后需更新引用。接口前缀为 {0}/library/v1/{1}/',
                workspacePath(),
                props.bookId,
              )
            }}
          </small>
          <div class="row wrap">
            <label class="grow">
              {{ ui('用途名称') }}
              <input v-model.trim="name" maxlength="48" />
            </label>
            <label>
              {{ ui('有效天数') }}
              <input type="number" min="1" max="90" v-model.number="days" />
            </label>
          </div>
          <div class="row wrap">
            <label class="row" v-for="(s, k) in uses" :key="k">
              <input type="checkbox" v-model="scopes" :value="k" />
              {{ s }}
            </label>
            <button :disabled="busy || !name || !scopes.length" @click="issue()">{{ ui('签发密钥') }}</button>
          </div>
          <div class="alert stack" v-if="token">
            <b>{{ ui('只显示一次，请保管好密钥') }}</b>
            <input readonly :value="token" :aria-label="ui('新签发密钥')" />
            <button @click="token = ''">{{ ui('我已保存') }}</button>
          </div>
          <div class="block row wrap" v-for="k in data.keys" :key="k.id">
            <div class="grow">
              <b>{{ k.name }}</b>
              · {{ k.prefix }}…
              <br />
              <small>
                {{ ui('{0} · {1} 到期', k.scopes.map((x) => uses[x]).join('、'), dateTime(k.expiresAt)) }}
              </small>
            </div>
            <small v-if="k.revokedAt">{{ ui('已撤销') }}</small>
            <button v-else :disabled="busy" @click="issue(k.id)">{{ ui('撤销密钥') }}</button>
          </div>
        </div>
      </template>
    </section>
  </Modal>
</template>
<style scoped>
.studio {
  min-height: min(56vh, 530px);
  align-content: start;
  overflow-wrap: anywhere;
}
nav {
  border-bottom: 1px solid var(--line);
  padding-bottom: 8px;
}
.chosen {
  color: var(--violet-ink, #4338ca);
  background: var(--lavender, #eef2ff);
}
.block,
.study {
  border: 1px solid var(--line);
  padding: 16px;
  border-radius: 12px;
  min-width: 0;
}
.study {
  background: linear-gradient(115deg, var(--lavender, #f3f5ff), var(--lavender, #fafbff));
  border-color: var(--stroke, #dbe1ff);
}
.body {
  white-space: pre-wrap;
  line-height: 1.8;
  max-height: 270px;
  overflow: auto;
}
.evidence {
  border-left: 3px solid var(--stroke, #adb5f5);
  padding-left: 12px;
  line-height: 1.7;
}
progress {
  width: 100%;
  height: 7px;
  accent-color: #4f46e5;
}
.job {
  display: flex;
  flex-wrap: wrap;
  text-align: left;
  white-space: normal;
}
.job span {
  min-width: 0;
}
.studio .row input:not([type='checkbox']),
.studio select {
  width: auto;
  max-width: 100%;
}
.dictionary input {
  flex: 1 1 145px;
}
.dictionary input:nth-child(3) {
  flex-grow: 2;
}
@media (max-width: 550px) {
  .block,
  .study {
    padding: 11px;
  }
  .job small {
    width: 100%;
  }
  .studio input.grow {
    flex-basis: 100%;
  }
}
</style>
