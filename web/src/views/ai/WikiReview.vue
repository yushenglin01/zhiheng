<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { ref, onMounted } from 'vue'
import { api, confirmAction, success, message } from '../../api'
import { useWorkspace } from '../../stores/workspace'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
import Empty from '../../components/Empty.vue'
import { wikiURL } from '../../wiki'
const statuses = uiLabels({
  pending: '待审批',
  rejected: '已驳回',
  sent: '已送达',
  sending: '传送中',
  uncertain: '结果待核对',
  expired: '已失效',
  cancelled: '已撤回',
})
interface Item {
  id: number
  ownerId: number
  bookId: number
  revision: number
  status: keyof typeof statuses
  mode: string
  createdAt: string
  digest: string
  remoteId?: string
  base: string
}
const ws = useWorkspace()
const emit = defineEmits<{ close: [] }>()
const review = ref(ws.can('ai:library:approve')),
  error = ref(''),
  busy = ref(false),
  entries = ref<Item[]>([]),
  active = ref<{ request: Item; payload: { title: string; content: string } }>()
const path = wikiURL + '/outbox'
async function load(approval: boolean) {
  review.value = approval
  busy.value = true
  error.value = ''
  active.value = undefined
  entries.value = []
  try {
    entries.value = await api<Item[]>(path + (approval ? '?review=1' : ''))
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => load(review.value))
async function inspect(v: Item) {
  busy.value = true
  error.value = ''
  try {
    active.value = await api(path + '/' + v.id)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function decide(decision: 'approve' | 'reject' | 'cancel') {
  const v = active.value?.request
  if (!v || busy.value) return
  if (
    decision === 'approve' &&
    !(await confirmAction(
      ui('将以上内容发送至已批准的内网知识库 ') +
        v.base +
        ui('，目标状态为') +
        (v.mode === 'publish' ? ui('发布') : ui('草稿')) +
        ui('。送出后不能在平台撤回。'),
      ui('批准并发送'),
    ))
  )
    return
  busy.value = true
  try {
    const result = await api<Item>(path + '/' + v.id, { decision, digest: v.digest })
    await load(review.value)
    if (result.status === 'uncertain')
      error.value = ui('内网知识库未确认是否写入，请联系管理员核对，平台不会自动重试。')
    else success(statuses[result.status])
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('知识写回记录')" wide @close="!busy && emit('close')">
    <div class="stack">
      <div class="tabs">
        <button
          v-if="ws.can('ai:library:approve')"
          :disabled="busy"
          :class="{ selected: review }"
          @click="load(true)"
        >
          {{ ui('待我复核') }}
        </button>
        <button
          v-if="ws.can('ai:library:push')"
          :disabled="busy"
          :class="{ selected: !review }"
          @click="load(false)"
        >
          {{ ui('我的申请') }}
        </button>
      </div>
      <div class="alert bad" v-if="error">{{ error }}</div>
      <template v-if="active">
        <h3 class="break">{{ active.payload.title }}</h3>
        <small>
          {{
            ui(
              '用户 #{0} · 内网库 {1} · {2} · {3}',
              active.request.ownerId,
              active.request.base,
              active.request.mode === 'publish' ? ui('直接发布') : ui('新建草稿'),
              statuses[active.request.status],
            )
          }}
        </small>
        <pre>{{ active.payload.content }}</pre>
        <div class="row wrap">
          <button @click="active = undefined">{{ ui('返回记录') }}</button>
          <template v-if="active.request.status === 'pending'">
            <template v-if="review">
              <button :disabled="busy" @click="decide('reject')">{{ ui('驳回') }}</button>
              <button :disabled="busy" class="primary" @click="decide('approve')">
                {{ ui('批准并发送') }}
              </button>
            </template>
            <button v-else :disabled="busy" @click="decide('cancel')">{{ ui('撤回申请') }}</button>
          </template>
        </div>
      </template>
      <Empty v-else-if="busy || !entries.length" :busy="busy" :text="ui('暂无写回记录')" />
      <div v-else v-for="e in entries" :key="e.id" class="row wrap sys-box pad">
        <div class="grow">
          <b>#{{ e.id }} · Wiki #{{ e.bookId }} v{{ e.revision }} → {{ e.base }}</b>
          <small>
            {{ dateTime(e.createdAt) }} · {{ e.mode === 'draft' ? ui('草稿') : ui('发布') }} {{ e.remoteId }}
          </small>
        </div>
        <span class="tag">{{ statuses[e.status] }}</span>
        <button v-if="e.status === 'pending'" @click="inspect(e)">{{ ui('核对原文') }}</button>
      </div>
    </div>
  </Modal>
</template>
<style scoped>
pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  padding: 16px;
  background: var(--faint);
  border-radius: 12px;
  font: inherit;
}
small {
  display: block;
  margin-top: 4px;
}
</style>
