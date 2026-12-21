<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted } from 'vue'
import { api, confirmAction, message, success } from '../../api'
import Modal from '../../components/Modal.vue'
import type { Skill } from '../../ai'
const props = defineProps<{ skill: Skill }>()
const emit = defineEmits<{ saved: []; close: [] }>()
const path = '/ai/skills/' + props.skill.id + '/credential'
const row = ref<{ slot?: string; slots: string[]; service: string; remote: string; revision: number }>(),
  choice = ref(''),
  error = ref(''),
  busy = ref(false)
onMounted(async () => {
  try {
    const v = await api<NonNullable<typeof row.value>>(path)
    row.value = v
    choice.value = v.slot || ''
  } catch (e) {
    error.value = message(e)
  }
})
async function apply(remove = false) {
  if (!row.value || busy.value) return
  if (
    !(await confirmAction(
      (remove ? ui('移除后将恢复服务默认凭据。') : ui('保存后仅此技能使用所选凭据。')) +
        ui('待审批任务需重新提交。'),
      ui('确认更改凭据'),
    ))
  )
    return
  busy.value = true
  try {
    await api(
      path,
      { revision: row.value.revision, slot: remove ? '' : choice.value },
      remove ? 'DELETE' : 'PUT',
    )
    success(ui('凭据引用已更新'))
    emit('saved')
    emit('close')
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('技能凭据 · ') + skill.name" @close="emit('close')">
    <div v-if="row" class="stack">
      <b>{{ row.service }} / {{ row.remote }}</b>
      <p>{{ ui('当前使用 {0}。这里只显示内网密钥代号。', row.slot || ui('服务默认凭据')) }}</p>
      <label v-if="row.slots.length">
        {{ ui('专用凭据') }}
        <select v-model="choice">
          <option value="" disabled>{{ ui('请选择代号') }}</option>
          <option v-for="v in row.slots" :key="v">{{ v }}</option>
        </select>
      </label>
      <p class="muted" v-else>{{ ui('此工具未配置可选凭据。') }}</p>
    </div>
    <p class="alert bad" v-if="error">{{ error }}</p>
    <template #footer>
      <button v-if="row?.slot" :disabled="busy" @click="apply(true)">{{ ui('移除专用凭据') }}</button>
      <button class="primary" :disabled="busy || !choice || choice === row?.slot" @click="apply()">
        {{ ui('保存凭据引用') }}
      </button>
    </template>
  </Modal>
</template>
