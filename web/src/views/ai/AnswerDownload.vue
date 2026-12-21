<script setup lang="ts">
import { ui } from '../../i18n'

import { ref } from 'vue'
import { Download } from '@lucide/vue'
import { ai } from '../../ai'
import { saveDownload, notifyError, api, confirmAction, success } from '../../api'
import { dateTime } from '../../utils'
const props = defineProps<{ id: number; canShare?: boolean; until?: string }>()
const until = ref(props.until)
async function transcript() {
  if (busy.value) return
  const allow = !until.value || new Date(until.value).getTime() < Date.now()
  if (
    allow &&
    !(await confirmAction(
      ui(
        '24 小时内，本空间获准管理员可在运营报表中下载本条提问和回答。你可以随时撤回，已下载的文件不受影响。',
      ),
      ui('确认授权'),
    ))
  )
    return
  busy.value = true
  try {
    const result = await api<{ until?: string }>('/ai/runs/' + props.id + '/transcript', { allow }, 'PUT')
    until.value = result.until
    success(allow ? ui('本条问答已授权') : ui('授权已撤回'))
  } catch (e) {
    notifyError(e)
  } finally {
    busy.value = false
  }
}
const busy = ref(false)
async function save(format: string) {
  if (busy.value) return
  busy.value = true
  const id = props.id
  try {
    const file = await ai.exportAnswer(id, format)
    if (props.id === id) saveDownload(file, '知衡-回答-' + id + '.' + format)
  } catch (e) {
    notifyError(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <details>
    <summary>
      <Download aria-hidden="true" />
      {{ ui('导出回答') }}
    </summary>
    <div class="actions">
      <button
        class="flat"
        v-for="(label, type) in { docx: 'Word', xlsx: 'Excel', pptx: 'PowerPoint', pdf: 'PDF' }"
        :key="type"
        :disabled="busy"
        @click="save(type)"
      >
        {{ label }}
      </button>
    </div>
    <div v-if="canShare" class="row wrap">
      <button class="flat" :disabled="busy" @click="transcript">
        {{
          until && Date.parse(until) > Date.now() ? ui('撤回运营报表授权') : ui('授权本条问答用于运营报表')
        }}
      </button>
      <small v-if="until && Date.parse(until) > Date.now()">{{ ui('至 {0}', dateTime(until)) }}</small>
    </div>
  </details>
</template>
<style scoped>
summary {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--active);
  cursor: pointer;
  font-size: 13px;
}
summary svg {
  width: 15px;
  height: 15px;
}
details[open] summary {
  margin-bottom: 6px;
}
</style>
