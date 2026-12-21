<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted, defineAsyncComponent } from 'vue'
import { api, message, saveDownload } from '../../api'
import type { FileItem } from '../../ai'
import Modal from '../../components/Modal.vue'
import Empty from '../../components/Empty.vue'
const PdfPreview = defineAsyncComponent(() => import('./PdfPreview.vue'))
const props = defineProps<{ id?: number; review?: boolean; item?: FileItem }>()
const emit = defineEmits<{ close: [] }>()
const issue = ref(''),
  busy = ref(false),
  files = ref<FileItem[]>([])
onMounted(async () => {
  if (props.item) {
    files.value = [props.item]
    return
  }
  try {
    busy.value = true
    files.value = await api<FileItem[]>(
      '/ai/' + (props.review ? 'reviews' : 'runs') + '/' + props.id + '/files',
    )
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
})
function download(file: FileItem) {
  const data = Uint8Array.from(atob(file.data), (c) => c.charCodeAt(0))
  saveDownload(new Blob([data], { type: 'application/octet-stream' }), file.name)
}
</script>
<template>
  <Modal :title="ui('附件预览')" wide @close="emit('close')">
    <Empty v-if="!files.length" :busy="busy" :error="issue" />
    <div class="stack" v-else>
      <div v-for="v in files" :key="v.digest + v.name" class="stack tight sys-box pad">
        <div class="row wrap">
          <b class="grow break">{{ v.name }}</b>
          <small>{{ Math.ceil(v.size / 1024) }} KiB</small>
          <button v-if="!item && !review" @click="download(v)">{{ ui('下载原件') }}</button>
        </div>
        <pre v-if="v.text">{{ v.text }}</pre>
        <img
          v-else-if="v.mime.startsWith('image/')"
          :src="'data:' + v.mime + ';base64,' + v.data"
          :alt="v.name"
        />
        <audio
          v-else-if="v.mime.startsWith('audio/')"
          :src="'data:' + v.mime + ';base64,' + v.data"
          controls
          preload="metadata"
        />
        <video
          v-else-if="v.mime.startsWith('video/')"
          :src="'data:' + v.mime + ';base64,' + v.data"
          controls
          preload="metadata"
        />
        <PdfPreview v-else :data="v.data" />
        <small class="break">SHA-256 · {{ v.digest }}</small>
      </div>
    </div>
    <template #footer>
      <button @click="emit('close')">{{ ui('关闭') }}</button>
    </template>
  </Modal>
</template>
<style scoped>
img,
video,
audio {
  max-width: 100%;
  max-height: 460px;
  object-fit: contain;
}
pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 45vh;
  overflow: auto;
  font-family: inherit;
}
</style>
