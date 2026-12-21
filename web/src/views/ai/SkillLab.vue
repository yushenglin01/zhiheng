<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { ref, onMounted, computed } from 'vue'
import { LockKeyhole, Unlock, Layers, RefreshCw } from '@lucide/vue'
import { api, message, confirmAction, success } from '../../api'
import { ai, type Skill } from '../../ai'
import { useWorkspace } from '../../stores/workspace'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
const emit = defineEmits<{ close: []; changed: [] }>()
type Usage = {
  id: number
  name: string
  kind: string
  active: boolean
  archived: boolean
  mergedInto?: number
  revision: number
  calls: number
  recent: number
  last?: string
  bindings: number
}
type Lock = { skillId: number; ownerId: number; reason: string; createdAt: string }
type Batch = { id: number; action: 'merge' | 'archive' | 'restore'; selection: Selection; createdAt: string }
type Suggest = {
  id: number
  skillId: number
  subject: string
  body: string
  authorId: number
  state: 'pending' | 'accepted' | 'rejected'
  base: number
  response: string
  createdAt: string
}
type View = { me: number; usage: Usage[]; locks: Lock[]; batches: Batch[]; suggestions: Suggest[] }
type Selection = { ids?: number[]; target?: number; restore?: number }
type Impact = {
  action: Batch['action']
  token: string
  blockers: string[]
  effects: string[]
  usage: Usage[]
}
type Source = { source: string; name: string; count: number; days: number; fingerprint: string }
const actions = uiLabels({ merge: '合并', archive: '归档', restore: '整批恢复' }),
  states = uiLabels({ pending: '待审核', accepted: '已采纳', rejected: '已驳回' })
const root = '/ai/skill-lab'
const ws = useWorkspace(),
  govern = ws.can('ai:skill:govern'),
  suggest = ws.can('ai:skill:suggest'),
  derive = ws.can('ai:skill:derive')
const tabs = [
  ...(govern ? ['使用与锁定', '批量治理', '恢复快照'] : []),
  ...(suggest ? ['创作与建议'] : []),
  ...(suggest || ws.can('ai:skill:review') ? ['审核记录'] : []),
]
const tab = ref(tabs[0]),
  data = ref<View>(),
  err = ref(''),
  busy = ref(false),
  skills = ref<Skill[]>([]),
  reason = ref(''),
  search = ref(''),
  showArchived = ref(false),
  ids = ref<number[]>([]),
  target = ref(0),
  selection = ref<Selection>(),
  impact = ref<Impact>(),
  sources = ref<Source[]>([]),
  source = ref(''),
  model = ref(false),
  consent = ref(false),
  confirmed = ref(false),
  skillId = ref(0),
  subject = ref(''),
  body = ref(''),
  reasonFor = ref(''),
  code = ref(''),
  focus = ref<Suggest>()
const lock = (id: number) => data.value?.locks.find((l) => l.skillId === id)
const rows = computed(() =>
  (data.value?.usage || [])
    .filter(
      (v) => v.archived === showArchived.value && v.name.toLowerCase().includes(search.value.toLowerCase()),
    )
    .sort((a, b) => a.recent - b.recent || a.calls - b.calls),
)
const active = computed(() => skills.value.find((s) => s.id === skillId.value))
const named = (id: number) => skills.value.find((x) => x.id === id)?.name || '#' + id
function pick(k: string) {
  tab.value = k
  impact.value = undefined
  focus.value = undefined
  err.value = ''
  showArchived.value = false
  search.value = ''
}
function reset() {
  skillId.value = 0
  subject.value = ''
  body.value = ''
  consent.value = false
  confirmed.value = false
  source.value = ''
}
async function load() {
  const [v, s] = await Promise.all([api<View>(root), ai.skills()])
  data.value = v
  skills.value = s.filter((x) => !x.builtin)
}
async function request(work: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  err.value = ''
  try {
    await work()
  } catch (e) {
    err.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => request(load))
function toggle(v: Usage) {
  const current = lock(v.id)
  if (!reason.value) {
    err.value = ui('请先填写锁定或解锁原因。')
    return
  }
  void request(async () => {
    if (
      !(await confirmAction(
        (current ? ui('解除锁定后，可再次编辑') : ui('锁定后拒绝修改、发布与删除')) + '「' + v.name + '」。',
        current ? ui('解除锁定') : ui('锁定技能'),
      ))
    )
      return
    await api(
      root + '/' + v.id + '/lock',
      { revision: v.revision, lock: !current, reason: reason.value, since: current?.createdAt },
      'PUT',
    )
    reason.value = ''
    await load()
  })
}
function preview(p: Selection) {
  void request(async () => {
    impact.value = undefined
    const value = await api<Impact>(root + '/preview', { selection: p })
    selection.value = structuredClone(p)
    impact.value = value
  })
}
function apply() {
  const v = impact.value
  if (!v || v.blockers.length) return
  void request(async () => {
    if (
      !(await confirmAction(
        ui('将按预览提交 ') + v.usage.length + ui(' 项变更。当前版本将保存在新快照中。'),
        ui('执行') + actions[v.action],
      ))
    )
      return
    const b = await api<Batch>(root + '/apply', { selection: selection.value, token: v.token })
    impact.value = undefined
    ids.value = []
    target.value = 0
    await load()
    emit('changed')
    success(ui('变更完成，已创建快照 #') + b.id)
  })
}
function listSources() {
  void request(async () => {
    sources.value = await api(root + '/sources')
    source.value = sources.value[0]?.fingerprint || ''
    if (!sources.value.length) err.value = ui('暂无满足授权和隐私条件的普通对话。')
  })
}
function draft() {
  void request(async () => {
    const v = await api<{ name: string; prompt: string }>(root + '/draft', {
      fingerprint: source.value,
      consent: consent.value,
      model: model.value,
    })
    subject.value = v.name
    body.value = v.prompt
    skillId.value = 0
    confirmed.value = false
    consent.value = false
  })
}
function prepare() {
  subject.value = active.value ? '调整 ' + active.value.name : ''
  body.value = active.value
    ? (active.value.kind === 'chat' ? active.value.prompt : active.value.note) || ''
    : ''
  confirmed.value = false
}
function submit() {
  void request(async () => {
    await api(root + '/suggestions', {
      skillId: skillId.value,
      base: active.value?.revision || 0,
      name: subject.value,
      body: body.value,
      consent: confirmed.value,
    })
    reset()
    await load()
    pick('审核记录')
    success(ui('已送交其他审核人'))
  })
}
function selectReview(s: Suggest) {
  focus.value = s
  reasonFor.value = ''
  code.value = ''
}
function decide(accept: boolean) {
  const s = focus.value
  if (!s) return
  void request(async () => {
    if (
      accept &&
      !(await confirmAction(
        s.skillId ? ui('采纳将更新原技能，引用它的员工将使用新版本。') : ui('将创建停用状态的新技能。'),
        ui('确认采纳'),
      ))
    )
      return
    await api(root + '/suggestions/' + s.id, { accept, reason: reasonFor.value, code: code.value })
    focus.value = undefined
    await load()
    emit('changed')
  })
}
</script>
<template>
  <Modal :title="ui('技能治理')" wide @close="emit('close')">
    <div class="stack lab">
      <div class="row wrap">
        <button v-for="k in tabs" :key="k" class="flat" :class="{ selected: tab === k }" @click="pick(k)">
          {{ ui(k) }}
        </button>
        <button class="icon" :aria-label="ui('刷新治理记录')" :disabled="busy" @click="request(load)">
          <RefreshCw />
        </button>
      </div>
      <div v-if="err" role="alert" class="alert bad">{{ err }}</div>
      <template v-if="data">
        <div v-if="impact" class="stack item summary">
          <b>{{ ui('{0}影响预览 · {1} 项', actions[impact.action], impact.usage.length) }}</b>
          <span v-for="line in impact.effects" :key="line">{{ line }}</span>
          <div v-for="(line, i) in impact.blockers" :key="i" class="alert bad">{{ line }}</div>
          <small>
            {{ ui('按当前状态核验，执行前再次检查。已绑定、已发布或正在执行的技能须先解除引用。') }}
          </small>
          <div class="row wrap">
            <button @click="impact = undefined">{{ ui('返回调整') }}</button>
            <button class="primary" :disabled="busy || !!impact.blockers.length" @click="apply">
              {{ ui('执行{0}', actions[impact.action]) }}
            </button>
          </div>
        </div>
        <template v-else-if="tab === '使用与锁定' || tab === '批量治理'">
          <div class="row wrap">
            <input
              class="grow"
              v-model.trim="search"
              :placeholder="ui('搜索自建技能')"
              :aria-label="ui('搜索自建技能')"
            />
            <template v-if="tab === '使用与锁定'">
              <label class="row">
                <input type="checkbox" v-model="showArchived" />
                {{ ui('已归档') }}
              </label>
              <input
                v-if="!showArchived"
                class="grow"
                v-model.trim="reason"
                maxlength="160"
                :aria-label="ui('锁定或解锁原因')"
                :placeholder="ui('锁定或解锁原因')"
              />
            </template>
            <template v-else>
              <select v-model="target" :aria-label="ui('合并目标')">
                <option :value="0">{{ ui('仅归档') }}</option>
                <option v-for="s in skills" :key="s.id" :value="s.id" :disabled="ids.includes(s.id)">
                  {{ ui('合并至 {0}', s.name) }}
                </option>
              </select>
              <button
                :disabled="busy || !ids.length || ids.includes(target)"
                class="primary"
                @click="preview({ ids: [...ids], target })"
              >
                <Layers />
                {{ ui('预览影响（{0}）', ids.length) }}
              </button>
            </template>
          </div>
          <small>
            {{
              ui(
                '按近 30 天使用次数从少到多排列。合并保留目标的名称和模板，合并指令与附件后停用，原技能归档。',
              )
            }}
          </small>
          <div class="row wrap item" v-for="s in rows" :key="s.id">
            <input
              v-if="tab === '批量治理'"
              type="checkbox"
              v-model="ids"
              :value="s.id"
              :disabled="s.id === target"
              :aria-label="ui('选择 ') + s.name"
            />
            <div class="grow stack">
              <b>{{ s.name }} · v{{ s.revision }}</b>
              <small>
                {{
                  ui(
                    '{0} · {1} 处引用 · {2}',
                    s.archived
                      ? s.mergedInto
                        ? ui('合并至 ') + named(s.mergedInto)
                        : ui('已归档')
                      : s.active
                        ? ui('启用中')
                        : ui('已停用'),
                    s.bindings,
                    s.last ? ui('上次 ') + dateTime(s.last) : ui('暂无调用'),
                  )
                }}
              </small>
              <small v-if="lock(s.id)">{{ ui('锁定原因 · {0}', lock(s.id)?.reason) }}</small>
            </div>
            <span>{{ ui('{0} 次 / 30 天 · 累计 {1}', s.recent, s.calls) }}</span>
            <button v-if="tab === '使用与锁定' && !s.archived" :disabled="busy" @click="toggle(s)">
              <Unlock v-if="lock(s.id)" />
              <LockKeyhole v-else />
              {{ lock(s.id) ? ui('解锁') : ui('锁定') }}
            </button>
          </div>
          <small v-if="!rows.length">{{ ui('没有符合条件的自建技能。') }}</small>
        </template>
        <template v-else-if="tab === '恢复快照'">
          <p v-if="!data.batches.length">{{ ui('批量变更前会自动创建快照。') }}</p>
          <div class="row wrap item" v-for="b in data.batches" :key="b.id">
            <b class="grow">{{ ui('#{0} · {1}前', b.id, actions[b.action]) }}</b>
            <small>{{ dateTime(b.createdAt) }}</small>
            <button :disabled="busy" @click="preview({ restore: b.id })">{{ ui('预览恢复') }}</button>
          </div>
        </template>
        <template v-else-if="tab === '创作与建议'">
          <div v-if="derive" class="item stack summary">
            <div class="row wrap">
              <strong class="grow">{{ ui('从成功对话提炼') }}</strong>
              <button :disabled="busy" @click="listSources">{{ ui('选择本人对话') }}</button>
            </div>
            <small>
              {{
                ui(
                  '最近 90 天内最多 480 条记录。仅列出 30 轮以内的普通成功会话或同一员工与技能下跨天重复的需求。',
                )
              }}
            </small>
            <template v-if="sources.length">
              <select v-model="source" :aria-label="ui('提炼来源')">
                <option v-for="x in sources" :key="x.fingerprint" :value="x.fingerprint">
                  {{
                    ui(
                      '{0} · {1} · {2} 轮',
                      x.source === 'thread' ? ui('完整会话') : x.days + ui(' 天重复'),
                      x.name,
                      x.count,
                    )
                  }}
                </option>
              </select>
              <label class="row">
                <input type="checkbox" v-model="model" @change="consent = false" />
                {{ ui('交给原会话的内网模型提炼') }}
              </label>
              <label class="row">
                <input type="checkbox" v-model="consent" />
                {{
                  ui(
                    '允许读取所选问答{0}，生成可修改草稿',
                    model ? ui('并提交给原内网模型') : ui('进行本地整理'),
                  )
                }}
              </label>
              <button :disabled="busy || !consent || !source" @click="draft">{{ ui('提炼候选') }}</button>
            </template>
          </div>
          <label>
            {{ ui('建议对象') }}
            <select v-model="skillId" @change="prepare">
              <option :value="0">{{ ui('新建文本技能') }}</option>
              <option v-for="v in skills" :key="v.id" :value="v.id">{{ v.name }} · v{{ v.revision }}</option>
            </select>
          </label>
          <label>
            {{ ui('建议标题或新技能名称') }}
            <input v-model.trim="subject" maxlength="48" />
          </label>
          <label>
            {{ active && active.kind !== 'chat' ? ui('替换说明') : ui('建议的完整指令') }}
            <textarea
              v-model.trim="body"
              rows="6"
              :maxlength="active && active.kind !== 'chat' ? 240 : 3000"
            />
          </label>
          <label class="row">
            <input type="checkbox" v-model="confirmed" />
            {{ ui('已删除个人与敏感信息，允许其他审核人查看此建议') }}
          </label>
          <button class="primary" :disabled="busy || !confirmed || !subject || !body" @click="submit">
            {{ ui('提交审核') }}
          </button>
        </template>
        <template v-else>
          <small v-if="!data.suggestions.length">{{ ui('没有需要处理的建议。') }}</small>
          <div class="item stack" v-for="s in data.suggestions" :key="s.id">
            <div class="row wrap">
              <b class="grow">{{ s.subject }}</b>
              <small>
                {{ s.skillId ? named(s.skillId) + ' · v' + s.base : ui('新增技能') }} · {{ states[s.state] }}
              </small>
            </div>
            <div class="content">{{ s.body }}</div>
            <small v-if="s.response">{{ s.response }}</small>
            <template v-if="focus?.id === s.id">
              <label v-if="!s.skillId">
                {{ ui('新技能编码') }}
                <input v-model.trim="code" maxlength="48" />
              </label>
              <label>
                {{ ui('审核意见') }}
                <input v-model.trim="reasonFor" maxlength="180" />
              </label>
              <div class="row wrap">
                <button :disabled="busy || !reasonFor" @click="decide(false)">{{ ui('驳回') }}</button>
                <button
                  class="primary"
                  :disabled="busy || !reasonFor || (!s.skillId && !code)"
                  @click="decide(true)"
                >
                  {{ ui('采纳') }}
                </button>
              </div>
            </template>
            <button
              v-else-if="s.state === 'pending' && s.authorId !== data.me && ws.can('ai:skill:review')"
              @click="selectReview(s)"
            >
              {{ ui('审核建议') }}
            </button>
          </div>
        </template>
      </template>
    </div>
  </Modal>
</template>
<style scoped>
.lab {
  min-height: min(52vh, 420px);
  align-content: start;
  overflow-wrap: anywhere;
}
.selected,
.summary {
  background: var(--lavender, #f3f5ff);
  color: var(--violet-ink, #4338ca);
}
.item {
  padding: 14px;
  border: 1px solid var(--line);
  border-radius: 12px;
}
.item .stack {
  gap: 3px;
}
.item .grow {
  flex-basis: 200px;
  min-width: 0;
}
.content {
  white-space: pre-wrap;
  line-height: 1.7;
}
.row > select,
.row > input:not([type='checkbox']) {
  width: auto;
  max-width: 100%;
}
</style>
