<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, watch } from 'vue'
import { useWorkspace } from '../../stores/workspace'
import type { EmployeeView, EmployeeSkill } from '../../ai'

const props = defineProps<{ employees: EmployeeView[]; tools?: boolean }>()
const target = defineModel<{ agentId: number; skillId: number; sourceId?: number }>({ required: true })
const ws = useWorkspace()
const allowed = (s: EmployeeSkill) => s.run && (s.kind !== 'tool' || (props.tools && !s.extension))
const agents = computed(() => props.employees.filter((a) => a.skills.some(allowed)))
const skills = computed(
  () => agents.value.find((x) => x.id === target.value.agentId)?.skills.filter(allowed) || [],
)
const current = computed(() => skills.value.find((s) => s.skillId === target.value.skillId))
const sources = computed(() => ws.live.filter((s) => current.value?.sources.includes(s.id)))
function chooseSkill() {
  target.value.sourceId = current.value?.kind === 'data' ? sources.value[0]?.id : undefined
}
function chooseAgent() {
  target.value.skillId = skills.value[0]?.skillId || 0
  chooseSkill()
}
watch(
  agents,
  () => {
    target.value.agentId = agents.value[0]?.id || 0
    chooseAgent()
  },
  { immediate: true },
)
</script>
<template>
  <div v-if="!agents.length" class="alert">{{ ui('当前授权中没有可用的问数、知识或对话技能。') }}</div>
  <template v-else>
    <label>
      {{ ui('数字员工') }}
      <select v-model="target.agentId" @change="chooseAgent">
        <option v-for="a in agents" :key="a.id" :value="a.id">{{ a.name }}</option>
      </select>
    </label>
    <label>
      {{ ui('使用技能') }}
      <select v-model="target.skillId" @change="chooseSkill">
        <option v-for="s in skills" :key="s.skillId" :value="s.skillId">{{ s.skill }}</option>
      </select>
    </label>
    <label v-if="current?.kind === 'data'">
      {{ ui('查询数据源') }}
      <select v-model="target.sourceId" required>
        <option v-for="s in sources" :key="s.id" :value="s.id">{{ s.name }}</option>
      </select>
    </label>
    <small v-if="agents.find((a) => a.id === target.agentId)?.requiresReview">
      {{ ui('该员工需要审批，任务通过后才会运行。') }}
    </small>
  </template>
</template>
