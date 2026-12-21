<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted } from 'vue'
import { api, message, confirmAction, success } from '../../api'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
defineEmits<{ close: [] }>()
interface Approval {
  id: number
  originalId: number
  userName: string
  agentName: string
  reviewerName: string
  toolName: string
  scope: string
  remaining: number
  expiresAt: string
  revokedAt?: string
}
const grants = ref<Approval[]>([]),
  busy = ref(false),
  error = ref('')
const path = '/ai/tool-approvals'
function inactive(v: Approval) {
  return !!v.revokedAt || v.remaining <= 0 || new Date(v.expiresAt).getTime() <= Date.now()
}
async function load(id?: number) {
  if (busy.value) return
  if (id && !(await confirmAction(ui('新请求将重新进入审批流程。'), ui('撤销授权')))) return
  busy.value = true
  error.value = ''
  try {
    if (id) {
      await api(path + '/' + id, {}, 'DELETE')
      success(ui('授权已撤销'))
    }
    grants.value = await api(path)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => void load())
</script>
<template>
  <Modal :title="ui('只读工具的复用授权')" @close="$emit('close')">
    <div class="stack">
      <p>{{ ui('展示最近 200 条可管理的授权。使用时会重新核对申请人、审批人、参数、规则和版本。') }}</p>
      <p v-if="error" class="alert" role="alert">{{ error }}</p>
      <p v-else-if="!busy && !grants.length">{{ ui('暂无复用授权。') }}</p>
      <article v-for="v in grants" :key="v.id" class="sys-box pad stack tight">
        <div class="spread wrap">
          <b>#{{ v.id }} · {{ v.userName }} / {{ v.agentName }}</b>
          <span class="tag">
            {{
              v.revokedAt ? ui('已撤销') : inactive(v) ? ui('已结束') : ui('剩余 ') + v.remaining + ui(' 次')
            }}
          </span>
        </div>
        <span>
          {{
            ui(
              '{0} · {1} · 申请 #{2}',
              v.toolName,
              v.scope === 'thread' ? ui('限定原会话') : ui('同一员工'),
              v.originalId,
            )
          }}
        </span>
        <small>{{ ui('{0} 批准 · 有效至 {1}', v.reviewerName, dateTime(v.expiresAt)) }}</small>
        <div v-if="!inactive(v)">
          <button class="danger" :disabled="busy" @click="load(v.id)">{{ ui('撤销授权') }}</button>
        </div>
      </article>
    </div>
    <template #footer>
      <button @click="$emit('close')">{{ ui('关闭') }}</button>
    </template>
  </Modal>
</template>
