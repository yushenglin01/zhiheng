<script setup lang="ts">
import { ui } from '../../i18n'

import { ref } from 'vue'
import { FileSpreadsheet } from '@lucide/vue'
defineProps<{ compact?: boolean }>()
import Modal from '../../components/Modal.vue'
import { api, message, saveDownload } from '../../api'
import { dayISO } from '../../utils'
import { useWorkspace } from '../../stores/workspace'
const ws = useWorkspace()
const open = ref(false),
  busy = ref(false),
  issue = ref(''),
  from = ref(dayISO(-6)),
  to = ref(dayISO()),
  transcript = ref(false)
function select(n: number) {
  from.value = dayISO(1 - n)
  to.value = dayISO()
}
function close() {
  open.value = false
  transcript.value = false
  issue.value = ''
}
async function download() {
  if (busy.value) return
  busy.value = true
  issue.value = ''
  const params = { from: from.value, to: to.value, transcript: transcript.value }
  try {
    const file = await api<Blob>('/ai/runtime/operations', params, 'POST', true)
    if (open.value) {
      saveDownload(file, '知衡-运营数据-' + params.from + '-' + params.to + '.xlsx')
      close()
    }
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <template v-if="ws.admin && ws.can('ai:runtime:operations')">
    <button
      @click="open = true"
      :disabled="busy"
      :class="{ icon: compact }"
      :aria-label="ui('导出运营数据')"
      :title="ui('导出运营数据')"
    >
      <FileSpreadsheet v-if="compact" />
      <template v-else>{{ ui('导出运营数据') }}</template>
    </button>
    <Modal :title="ui('导出运营数据')" v-if="open" @close="close">
      <div class="stack">
        <p>{{ ui('当前空间 · 北京时间 · 最多 90 天') }}</p>
        <div class="actions">
          <button v-for="n in [7, 30, 90]" :key="n" @click="select(n)">{{ ui('近 {0} 天', n) }}</button>
        </div>
        <div class="grid">
          <label>
            {{ ui('起始日期') }}
            <input type="date" v-model="from" :max="to" />
          </label>
          <label>
            {{ ui('结束日期') }}
            <input type="date" v-model="to" :min="from" :max="dayISO()" />
          </label>
        </div>
        <small>
          {{
            ui(
              'Excel 包含概览、Token 用量、技能、用户、对话、安全审计、渠道、模型和定时任务 9 张表。未上报的用量留空。',
            )
          }}
        </small>
        <label class="check" v-if="ws.can('ai:runtime:transcript')">
          <input type="checkbox" v-model="transcript" />
          {{ ui('附带本人逐条授权且尚未过期的纯文本问答') }}
        </label>
        <p v-if="issue" class="alert bad" role="alert">{{ issue }}</p>
      </div>
      <template #footer>
        <button class="primary" :disabled="busy || !from || !to || from > to" @click="download">
          {{ busy ? ui('生成中…') : ui('生成并下载工作簿') }}
        </button>
      </template>
    </Modal>
  </template>
</template>
