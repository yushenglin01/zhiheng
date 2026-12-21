<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, computed } from 'vue'
import { Plus, Trash2 } from '@lucide/vue'
import { type Team, type TeamConfig, type Member, teams } from '../../boards'
import { type EmployeeView } from '../../ai'
import Modal from '../../components/Modal.vue'
import { message } from '../../api'
import StaffBrief from './StaffBrief.vue'
import { draftTeam } from '../../staffing'
const info = ref('')
function suggest(text: string) {
  try {
    const v = draftTeam(text, props.roster, props.assigned)
    form.value = v.draft
    info.value = v.info
    issue.value = ''
  } catch (e) {
    info.value = message(e)
  }
}
const props = defineProps<{ roster: EmployeeView[]; team?: Team; assigned: number[] }>()
const emit = defineEmits<{ close: []; saved: [number] }>()
const form = ref<TeamConfig>(
  props.team
    ? JSON.parse(JSON.stringify(props.team.config))
    : { name: '', note: '', enabled: true, leadId: 0, coordinator: false, members: [] },
)
const busy = ref(false),
  issue = ref('')
function options(self?: Member) {
  return props.roster.filter(
    (e) =>
      e.active &&
      e.skills.length > 0 &&
      !props.assigned.includes(e.id) &&
      !form.value.members.some((m) => m !== self && m.agentId === e.id),
  )
}
const left = computed(() => options())
function add() {
  const e = left.value[0]
  if (!e) return
  const skill = e.skills[0]
  if (!form.value.leadId) form.value.leadId = e.id
  form.value.members.push({
    agentId: e.id,
    name: e.name,
    skillId: skill.skillId,
    kind: skill.kind,
    duty: e.persona || skill.skill,
  })
}
function remove(i: number) {
  const m = form.value.members.splice(i, 1)[0]
  if (form.value.leadId === m.agentId) form.value.leadId = form.value.members[0]?.agentId ?? 0
}
const employee = (id: number) => props.roster.find((m) => m.id === id)
function choose(m: Member, ev: Event) {
  const e = employee(Number((ev.target as HTMLSelectElement).value))
  if (!e) return
  if (form.value.leadId === m.agentId) form.value.leadId = e.id
  Object.assign(m, {
    agentId: e.id,
    name: e.name,
    skillId: e.skills[0].skillId,
    duty: e.persona || e.skills[0].skill,
  })
}
if (!props.team) {
  add()
  add()
}
async function save() {
  busy.value = true
  issue.value = ''
  try {
    const t = await teams.save(form.value, props.team)
    emit('saved', t.id)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal wide :title="team ? ui('编辑团队') : ui('新建团队')" @close="emit('close')">
    <div class="stack">
      <StaffBrief v-if="!team" team :info="info" @draft="suggest" />
      <div class="grid">
        <label>
          {{ ui('团队名称') }}
          <input v-model.trim="form.name" maxlength="48" :placeholder="ui('例如 经营分析组')" />
        </label>
        <label>
          {{ ui('负责人') }}
          <select v-model.number="form.leadId">
            <option v-for="m in form.members" :key="m.agentId" :value="m.agentId">{{ m.name }}</option>
          </select>
        </label>
      </div>
      <label>
        {{ ui('团队说明') }}
        <input v-model.trim="form.note" maxlength="240" :placeholder="ui('适合哪些工作，产出什么结果')" />
      </label>
      <div class="spread wrap">
        <h3>{{ ui('成员分工 · {0} / 12', form.members.length) }}</h3>
        <button :disabled="!left.length || form.members.length >= 12" @click="add">
          <Plus />
          {{ ui('添加成员') }}
        </button>
      </div>
      <div class="row wrap seat" v-for="(m, i) in form.members" :key="m.agentId">
        <label>
          {{ ui('员工') }}
          <select :value="m.agentId" @change="choose(m, $event)">
            <option v-for="e in options(m)" :value="e.id" :key="e.id">{{ e.name }}</option>
          </select>
        </label>
        <label>
          {{ ui('执行技能') }}
          <select v-model.number="m.skillId">
            <option v-for="s in employee(m.agentId)?.skills" :key="s.skillId" :value="s.skillId">
              {{ s.skill }}
            </option>
          </select>
        </label>
        <label class="duty">
          {{ ui('岗位职责') }}
          <input v-model.trim="m.duty" maxlength="120" />
        </label>
        <button class="icon" :aria-label="ui('移除') + m.name" @click="remove(i)"><Trash2 /></button>
      </div>
      <p v-if="form.members.length < 2" class="alert">
        {{ ui('至少需要两名未编入其他团队的员工。可先在数字员工页新增。') }}
      </p>
      <div class="row wrap">
        <label class="check">
          <input type="checkbox" v-model="form.enabled" />
          {{ ui('启用团队') }}
        </label>
        <label class="check">
          <input type="checkbox" v-model="form.coordinator" />
          {{ ui('负责人仅负责协调与文本总结') }}
        </label>
      </div>
      <small>{{ ui('一名员工同时只加入一个团队。暂停保留成员，未完成的任务会阻止调整编制。') }}</small>
      <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
    </div>
    <template #footer>
      <button @click="emit('close')">{{ ui('取消') }}</button>
      <button class="primary" :disabled="busy || form.members.length < 2 || !form.name" @click="save">
        {{ ui('保存团队') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.seat {
  padding: 14px;
  background: var(--faint);
  border-radius: 10px;
  align-items: end;
}
.seat label {
  flex: 1 1 145px;
  min-width: 0;
}
.seat .duty {
  flex: 2 1 200px;
}
</style>
