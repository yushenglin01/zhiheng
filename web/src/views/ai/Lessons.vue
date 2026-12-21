<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { onMounted, ref } from 'vue'
import { api, message, success, confirmAction } from '../../api'
import type { Run, Skill } from '../../ai'
import Modal from '../../components/Modal.vue'
import Empty from '../../components/Empty.vue'
import { dateTime } from '../../utils'
const props = defineProps<{ skill?: Skill; run?: Run }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const names = uiLabels({ accepted: '使用中', pending: '待复核', rejected: '未通过', revoked: '已撤回' })
interface Lesson {
  id: number
  revision: number
  kind: string
  content: string
  example: string
  replacement: string
  state: keyof typeof names
  mine: boolean
  createdAt: string
  reason: string
  skillId: number
}
const rows = ref<Lesson[]>([]),
  draft = ref<Lesson>(),
  issue = ref(''),
  busy = ref(false),
  reason = ref<Record<number, string>>({})
async function load() {
  busy.value = true
  issue.value = ''
  try {
    if (props.run) draft.value = await api<Lesson>('/ai/runs/' + props.run.id + '/lesson')
    else
      rows.value = await api<Lesson[]>(
        props.skill ? '/ai/skills/' + props.skill.id + '/lessons' : '/ai/lessons',
      )
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(load)
async function propose() {
  if (!props.run || !draft.value || busy.value) return
  busy.value = true
  try {
    const { content, example, replacement } = draft.value
    await api('/ai/runs/' + props.run.id + '/lesson', { content, example, replacement })
    success(ui('已提交审核'))
    emit('close')
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function decide(v: Lesson, action: string) {
  if (busy.value) return
  if (
    action !== 'rejected' &&
    !(await confirmAction(
      ui('变更生效后，依赖这项技能的员工将使用新版本，旧运行须重新发起。'),
      ui('确认处理'),
    ))
  )
    return
  busy.value = true
  try {
    const path = '/ai/lessons/' + v.id
    if (v.mine) await api(path, { revision: v.revision }, 'DELETE')
    else await api(path + '/decision', { action, revision: v.revision, reason: reason.value[v.id] || '' })
    emit('changed')
    await load()
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal
    :title="run ? ui('提炼技能经验') : skill ? skill.name + ui(' · 经验审核') : ui('我提交的经验')"
    @close="emit('close')"
  >
    <div class="stack">
      <template v-if="run && draft">
        <div class="alert">
          {{ ui('只提交可跨部门复用的规则，勿包含姓名、凭证或业务数值。审核人只看到你在下方确认的文字。') }}
        </div>
        <label>
          {{ ui('经验说明') }}
          <textarea
            v-model.trim="draft.content"
            rows="3"
            maxlength="500"
            :placeholder="ui('例如 费用口径中不含税费')"
          />
        </label>
        <template v-if="run.kind !== 'chat'">
          <label>
            {{ ui('完整匹配的问题') }}
            <input v-model.trim="draft.example" maxlength="500" />
          </label>
          <label>
            {{ ui('改写后的问题') }}
            <input v-model.trim="draft.replacement" maxlength="500" />
          </label>
          <small>{{ ui('匹配后再应用技能模板，数据范围仍按发起人的权限计算。') }}</small>
        </template>
      </template>
      <Empty v-else-if="!rows.length && !issue" :text="ui('暂无技能经验')" :busy="busy" />
      <div v-for="v in rows" :key="v.id" class="sys-box pad stack tight">
        <div class="row wrap">
          <b class="grow">{{ ui('经验 #{0} · 技能 #{1}', v.id, v.skillId) }}</b>
          <span class="tag">{{ names[v.state] }}</span>
        </div>
        <div class="break">{{ v.content }}</div>
        <p class="break" v-if="v.example">{{ v.example }} → {{ v.replacement }}</p>
        <small>
          {{ dateTime(v.createdAt) }} · {{ v.mine ? ui('本人提交') : ui('同事提交') }} {{ v.reason }}
        </small>
        <template v-if="['accepted', 'pending'].includes(v.state)">
          <label v-if="!v.mine">
            {{ ui('处理原因') }}
            <input v-model.trim="reason[v.id]" maxlength="240" />
          </label>
          <div class="actions">
            <button
              v-if="v.mine || v.state === 'accepted'"
              :disabled="busy || (!v.mine && !reason[v.id])"
              @click="decide(v, 'revoked')"
            >
              {{ ui('撤回') }}
            </button>
            <template v-else>
              <button :disabled="busy || !reason[v.id]" @click="decide(v, 'rejected')">
                {{ ui('拒绝') }}
              </button>
              <button class="primary" :disabled="busy || !reason[v.id]" @click="decide(v, 'accepted')">
                {{ ui('批准使用') }}
              </button>
            </template>
          </div>
        </template>
      </div>
      <div class="alert bad" role="alert" v-if="issue">{{ issue }}</div>
    </div>
    <template #footer>
      <button @click="emit('close')">{{ ui('关闭') }}</button>
      <button v-if="draft" @click="propose" class="primary" :disabled="busy || !draft.content">
        {{ ui('提交审核') }}
      </button>
    </template>
  </Modal>
</template>
