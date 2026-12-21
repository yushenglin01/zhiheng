<script setup lang="ts">
import { ui } from '../i18n'

import { computed, ref } from 'vue'
import { useWorkspace } from '../stores/workspace'
import { api, message, success } from '../api'
import type { Result } from '../types'
import Modal from './Modal.vue'
const props = defineProps<{ result: Result }>()
const emit = defineEmits<{ close: [] }>()
const ws = useWorkspace()
const people = computed(() =>
  ws.members.filter(
    (v) =>
      v.active &&
      !v.mustChange &&
      v.id !== ws.user?.id &&
      (ws.admin || (v.role !== 'admin' && v.department === ws.user?.department)) &&
      (!props.result.plan.filterBy || v.department === ws.user?.department),
  ),
)
const title = ref(('复核 · ' + props.result.sourceName).slice(0, 90))
const body = ref('请按任务中的查询条件核对本部门数据，提交核对结论和异常说明。')
const assigneeId = ref(0),
  busy = ref(false),
  error = ref('')
async function save() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await api('/tasks', {
      title: title.value,
      body: body.value,
      assigneeId: assigneeId.value,
      query: props.result.plan,
      version: props.result.version,
    })
    success(ui('复核已发起，可在协作任务中跟进'))
    emit('close')
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('发起数据复核')" @close="!busy && emit('close')">
    <form class="stack" id="review-task" @submit.prevent="save">
      <div class="stack tight">
        <b>{{ result.sourceName }} · v{{ result.version }}</b>
        <small>{{ ui('{0} 至 {1} · {2}', result.plan.from, result.plan.to, result.title) }}</small>
      </div>
      <label>
        {{ ui('复核标题') }}
        <input v-model.trim="title" maxlength="90" required />
      </label>
      <label>
        {{ ui('复核负责人') }}
        <select v-model="assigneeId" required>
          <option disabled :value="0">{{ ui('请选择成员') }}</option>
          <option v-for="u in people" :value="u.id" :key="u.id">{{ u.name }} · {{ u.department }}</option>
        </select>
      </label>
      <small v-if="!people.length">{{ ui('没有可指派的成员，请检查成员状态与部门筛选条件。') }}</small>
      <label>
        {{ ui('复核要求') }}
        <textarea rows="4" maxlength="6000" v-model.trim="body" required></textarea>
      </label>
      <div class="alert">
        {{ ui('只附查询条件和版本。负责人打开时按本人权限取数。请勿在标题和要求中填写敏感数据。') }}
      </div>
    </form>
    <template #footer>
      <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
      <button :disabled="busy" @click="emit('close')">{{ ui('取消') }}</button>
      <button form="review-task" :disabled="busy || !assigneeId" class="primary">{{ ui('确认发起') }}</button>
    </template>
  </Modal>
</template>
