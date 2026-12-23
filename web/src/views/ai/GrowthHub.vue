<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { RefreshCw, Trash2, PencilLine, NotebookPen, Sparkles, Settings2 } from '@lucide/vue'
import { ui, uiLabels } from '../../i18n'
import { message, confirmAction } from '../../api'
import { dateTime } from '../../utils'
import { growth, type Growth, type Learned, type LongNote, type NoteScope } from '../../growth'
import Modal from '../../components/Modal.vue'
const emit = defineEmits<{ close: [] }>()
const hub = ref<Growth>()
const issue = ref(''),
  info = ref(''),
  busy = ref(false)
const tab = ref<'settings' | 'notes' | 'skills'>('settings')
const scope = uiLabels({ personal: '本人跨员工', team: '团队共享', global: '工作空间全局' })
const states = uiLabels({ generating: '正在提炼', active: '已绑定', disabled: '已停用', failed: '生成失败' })
const writable = computed(() => hub.value?.teams.filter((t) => t.write) ?? [])
const filter = ref<'all' | NoteScope>('all')
const notes = computed(
  () => hub.value?.notes.filter((n) => filter.value === 'all' || filter.value === n.scope) ?? [],
)
const empty = (): LongNote => ({
  id: 0,
  revision: 0,
  scope: 'personal',
  keyword: '',
  body: '',
  editable: true,
  recalls: 0,
})
const entry = ref(empty()),
  days = ref(30)
function reset() {
  entry.value = empty()
  days.value = 30
}
function edit(n: LongNote) {
  entry.value = { ...n }
  days.value = n.expiresAt ? Math.max(1, Math.ceil((Date.parse(n.expiresAt) - Date.now()) / 86400000)) : 0
  document.getElementById('memory-entry')?.focus()
}
function setScope() {
  const first = entry.value.scope === 'team' ? writable.value[0] : undefined
  entry.value.teamId = first?.id
  entry.value.teamRevision = first?.revision
}
async function perform(work?: () => Promise<unknown>, note = '') {
  if (busy.value) return
  busy.value = true
  issue.value = ''
  info.value = ''
  try {
    if (work) await work()
    hub.value = await growth.hub()
    info.value = note
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => perform())
function changeTab(v: typeof tab.value) {
  tab.value = v
  info.value = ''
  issue.value = ''
}
async function saveOptions() {
  const o = hub.value?.options
  if (!o) return
  await perform(() => growth.options(o), ui('已保存自动调用设置。'))
}
async function saveNote() {
  const v = entry.value
  if (v.scope === 'team') v.teamRevision = writable.value.find((t) => t.id === v.teamId)?.revision
  if (
    v.scope !== 'personal' &&
    !(await confirmAction(
      ui('此内容将对所选范围内的授权成员可见，并可发送给他们使用的模型。'),
      ui('确认共享'),
    ))
  )
    return
  await perform(() => growth.note(v, days.value), ui('记忆已保存。'))
  if (!issue.value) {
    filter.value = 'all'
    reset()
  }
}
async function revoke(v: LongNote) {
  if (
    !(await confirmAction(ui('撤回后将停止召回，引用这个版本的历史回答也可能无法再打开。'), ui('撤回记忆')))
  )
    return
  await perform(() => growth.note(v, 0, true), ui('记忆已撤回。'))
  if (entry.value.id === v.id) reset()
}
async function skillAction(s: Learned, action: 'active' | 'disabled' | 'removed') {
  if (action === 'removed' && !(await confirmAction(ui('移除这个技能及其个人绑定？'), ui('移除技能')))) return
  await perform(() => growth.action(s, action), ui('个人技能已更新。'))
}
</script>
<template>
  <Modal :title="ui('记忆与技能')" wide @close="!busy && emit('close')">
    <div class="growth stack" :aria-busy="busy">
      <div class="row wrap">
        <button :aria-pressed="tab === 'settings'" @click="changeTab('settings')">
          <Settings2 />
          {{ ui('自动调用') }}
        </button>
        <button v-if="hub?.memory" :aria-pressed="tab === 'notes'" @click="changeTab('notes')">
          <NotebookPen />
          {{ ui('长期记忆') }} · {{ hub.notes.length }}
        </button>
        <button v-if="hub?.evolve" :aria-pressed="tab === 'skills'" @click="changeTab('skills')">
          <Sparkles />
          {{ ui('自动技能') }} · {{ hub.skills.length }}
        </button>
        <button
          class="icon flat refresh"
          :disabled="busy"
          :aria-label="ui('刷新记忆与技能')"
          @click="perform()"
        >
          <RefreshCw />
        </button>
      </div>
      <div v-if="issue" class="alert bad" role="alert">{{ issue }}</div>
      <small v-if="info" role="status">{{ info }}</small>
      <template v-if="hub">
        <form class="stack" v-if="tab === 'settings'" @submit.prevent="saveOptions">
          <label class="option" v-if="hub.memory">
            <input type="checkbox" v-model="hub.options.recall" />
            <span>
              <b>{{ ui('自动调用本人和全局记忆') }}</b>
              <small>{{ ui('适用于本人使用的文本员工。关键词命中优先，每次最多使用 4 条长期记忆。') }}</small>
            </span>
          </label>
          <label class="option" v-if="hub.memory && hub.teams.length">
            <input type="checkbox" v-model="hub.options.teamRecall" />
            <span>
              <b>{{ ui('自动调用团队记忆') }}</b>
              <small>{{ ui('员工仅能带入所属团队的记忆。团队成员或权限变更后重新核对。') }}</small>
            </span>
          </label>
          <label class="option" v-if="hub.evolve">
            <input type="checkbox" v-model="hub.options.learn" />
            <span>
              <b>{{ ui('跨会话提炼并绑定个人技能') }}</b>
              <small>
                {{
                  ui(
                    '开启后，同一员工在两个独立会话完成相似文本任务时，自动将提问摘要交给原模型提炼。每天最多 6 次额外调用。仅限本人，后续匹配时自动应用。',
                  )
                }}
              </small>
            </span>
          </label>
          <small>
            {{
              ui(
                '开启的资料会随提问发给所选模型。仅限已获授权的信息，请勿保存敏感数据。关闭后不再自动调用，相关历史回答可能无法查看。',
              )
            }}
          </small>
          <div>
            <button class="primary" :disabled="busy">{{ ui('保存设置') }}</button>
          </div>
        </form>
        <template v-else-if="tab === 'notes'">
          <form class="stack tight sys-box pad" @submit.prevent="saveNote">
            <div class="grid">
              <label>
                {{ ui('记忆范围') }}
                <select v-model="entry.scope" :disabled="busy || !!entry.id" @change="setScope">
                  <option value="personal">{{ scope.personal }}</option>
                  <option v-if="writable.length" value="team">{{ scope.team }}</option>
                  <option v-if="hub.publish" value="global">{{ scope.global }}</option>
                </select>
              </label>
              <label v-if="entry.scope === 'team'">
                {{ ui('所属团队') }}
                <select v-model="entry.teamId" :disabled="busy || !!entry.id" required>
                  <option v-for="t in writable" :key="t.id" :value="t.id">{{ t.name }}</option>
                </select>
              </label>
              <label>
                {{ ui('有效天数（0 为长期）') }}
                <input type="number" v-model.number="days" min="0" max="365" required />
              </label>
            </div>
            <label>
              {{ ui('匹配关键词（留空时默认使用）') }}
              <input v-model.trim="entry.keyword" maxlength="40" :placeholder="ui('例如，交接清单')" />
            </label>
            <label>
              {{ ui('记忆内容') }}
              <input
                id="memory-entry"
                required
                v-model.trim="entry.body"
                maxlength="220"
                :placeholder="ui('用一句话记录规则、偏好或事实')"
              />
            </label>
            <div class="row wrap">
              <button class="primary" :disabled="busy">
                {{ entry.id ? ui('保存更改') : ui('添加记忆') }}
              </button>
              <button v-if="entry.id" type="button" @click="reset">{{ ui('取消') }}</button>
              <small>{{ ui('更新或撤回会使旧版引用失效。') }}</small>
            </div>
          </form>
          <div class="row">
            <select v-model="filter" :aria-label="ui('筛选记忆')">
              <option value="all">{{ ui('全部范围') }}</option>
              <option v-for="(title, k) in scope" :key="k" :value="k">{{ title }}</option>
            </select>
          </div>
          <small v-if="!notes.length">{{ ui('当前范围还没有长期记忆。') }}</small>
          <article class="entry stack tight" v-for="n in notes" :key="n.id">
            <div class="row wrap">
              <span class="tag">{{ scope[n.scope] }}</span>
              <b>{{ hub.teams.find((t) => t.id === n.teamId)?.name }}</b>
              <small>{{ n.keyword || ui('默认使用') }} · {{ ui('已调用 {0} 次', n.recalls) }}</small>
              <small v-if="n.expiresAt">{{ ui('到期') }} {{ dateTime(n.expiresAt) }}</small>
              <span class="grow" />
              <button
                class="flat icon"
                v-if="n.editable"
                :disabled="busy"
                :aria-label="ui('编辑记忆 #{0}', n.id)"
                @click="edit(n)"
              >
                <PencilLine />
              </button>
              <button
                class="flat icon"
                v-if="n.editable"
                :disabled="busy"
                :aria-label="ui('撤回记忆 #{0}', n.id)"
                @click="revoke(n)"
              >
                <Trash2 />
              </button>
            </div>
            <div>{{ n.body }}</div>
          </article>
        </template>
        <template v-else>
          <div v-if="!hub.options.learn" class="alert">{{ ui('自动提炼与应用已关闭。') }}</div>
          <small v-if="!hub.skills.length">
            {{ ui('两次独立会话完成相似任务后，这里会显示提炼进度和技能绑定。') }}
          </small>
          <article v-for="s in hub.skills" :key="s.id" class="entry stack">
            <div class="row wrap">
              <span class="tag" :class="{ warn: s.state !== 'active' }">{{ states[s.state] }}</span>
              <b>{{ s.name || ui('技能提炼') }} · #{{ s.id }}</b>
              <small>{{ ui('已调用 {0} 次', s.uses) }}</small>
            </div>
            <div>
              {{ s.agentName }} · {{ ui('来源运行') }} #{{ s.firstRun }}、#{{ s.secondRun }} ·
              {{ ui('提炼运行') }} #{{ s.studyRun }}
            </div>
            <small>{{ ui('任务特征') }} · {{ s.pattern }}</small>
            <p v-if="s.prompt">{{ s.prompt }}</p>
            <div class="row wrap">
              <button
                v-if="s.state === 'active' || s.state === 'disabled'"
                :disabled="busy"
                @click="skillAction(s, s.state === 'active' ? 'disabled' : 'active')"
              >
                {{ s.state === 'active' ? ui('停用技能') : ui('恢复绑定') }}
              </button>
              <button class="flat" :disabled="busy" @click="skillAction(s, 'removed')">
                {{ ui('移除技能') }}
              </button>
            </div>
          </article>
        </template>
      </template>
    </div>
  </Modal>
</template>
<style scoped>
.growth {
  overflow-wrap: anywhere;
}
.growth button[aria-pressed='true'] {
  border-color: currentColor;
  color: var(--active);
  background: var(--tint);
  font-weight: 600;
}
.refresh {
  margin-left: auto;
}
.entry,
.option {
  border-radius: 12px;
  border: 1px solid var(--line);
  padding: 14px;
}
.option {
  display: flex;
  flex-direction: row;
  align-items: start;
  gap: 12px;
  cursor: pointer;
}
.option span {
  display: grid;
  gap: 6px;
}
.option input {
  flex: none;
  margin-top: 2px;
}
.growth select,
.growth input,
.growth label {
  min-width: 0;
  max-width: 100%;
}
</style>
