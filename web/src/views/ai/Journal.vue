<script setup lang="ts">
import { ui } from '../../i18n'

import { ref } from 'vue'
import { api, message, confirmAction } from '../../api'
import type { Detail } from '../../workflow'
import { dateTime } from '../../utils'
const props = defineProps<{ agentId: number }>()
type Entry = {
  id: number
  flowId: number
  runId: number
  step: string
  section: string
  label: string
  createdAt: string
}
const rows = ref<Entry[]>(),
  error = ref(''),
  detail = ref<{ id: number; body: string }>(),
  busy = ref(false)
async function load() {
  if (rows.value) {
    rows.value = undefined
    detail.value = undefined
    return
  }
  busy.value = true
  error.value = ''
  try {
    rows.value = await api<Entry[]>('/ai/agents/' + props.agentId + '/journal')
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function inspect(v: Entry) {
  busy.value = true
  error.value = ''
  detail.value = undefined
  try {
    const data = await api<Detail>('/ai/flow-runs/' + v.runId)
    detail.value = { id: v.id, body: data.generated?.[v.step] || '该节点没有可展示的文本' }
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function remove(v: Entry) {
  if (!(await confirmAction(ui('从个人工作记录中移除本项，原流程结果保留。'), ui('移除记录')))) return
  try {
    await api('/ai/journal/' + v.id, {}, 'DELETE')
    rows.value = rows.value?.filter((x) => x.id !== v.id)
    detail.value = undefined
  } catch (e) {
    error.value = message(e)
  }
}
</script>
<template>
  <div class="stack tight">
    <button class="flat" @click="load" :disabled="busy">
      {{ rows ? ui('收起工作记录') : ui('查看工作记录') }}
    </button>
    <div v-if="error" class="alert bad">{{ error }}</div>
    <small v-if="rows && !rows.length">{{ ui('当前没有工作流写入的记录。') }}</small>
    <div class="sys-box pad stack tight" v-for="v in rows" :key="v.id">
      <b>{{ v.section }} · {{ v.label }}</b>
      <small>{{ ui('{0} · 运行 #{1}', dateTime(v.createdAt), v.runId) }}</small>
      <div class="row wrap">
        <button class="flat" @click="inspect(v)" :disabled="busy">{{ ui('查看内容') }}</button>
        <button class="flat" @click="remove(v)" :disabled="busy">{{ ui('移除记录') }}</button>
      </div>
      <pre v-if="detail?.id === v.id">{{ detail.body }}</pre>
    </div>
  </div>
</template>
<style scoped>
pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  font: inherit;
}
</style>
