<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted, onBeforeUnmount } from 'vue'
import { getDocument, GlobalWorkerOptions, type PDFDocumentProxy, type RenderTask } from 'pdfjs-dist'
import worker from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
GlobalWorkerOptions.workerSrc = worker
const props = defineProps<{ data: string }>()
const canvas = ref<HTMLCanvasElement>(),
  number = ref(1),
  count = ref(0),
  issue = ref(''),
  busy = ref(false)
let doc: PDFDocumentProxy | undefined, task: RenderTask | undefined
const loading = getDocument({
  data: Uint8Array.from(atob(props.data), (c) => c.charCodeAt(0)),
  useWorkerFetch: false,
  useWasm: false,
  disableAutoFetch: true,
  disableStream: true,
  disableRange: true,
  enableXfa: false,
  maxImageSize: 12000000,
  stopAtErrors: true,
})
async function draw(n: number) {
  if (!doc || !canvas.value || busy.value || n < 1 || n > count.value) return
  busy.value = true
  try {
    const page = await doc.getPage(n)
    const area = page.getViewport({ scale: 1 })
    const viewport = page.getViewport({ scale: Math.min(2, 1250 / area.width, 1800 / area.height) })
    canvas.value.width = viewport.width
    canvas.value.height = viewport.height
    task = page.render({ canvas: canvas.value, viewport })
    await task.promise
    number.value = n
  } catch {
    issue.value = ui('该页无法在本地预览')
  } finally {
    busy.value = false
  }
}
onMounted(async () => {
  try {
    doc = await loading.promise
    count.value = doc.numPages
    await draw(1)
  } catch {
    issue.value = ui('无法预览该 PDF，请核对文件是否加密或损坏')
  }
})
onBeforeUnmount(() => {
  task?.cancel()
  void loading.destroy()
})
</script>
<template>
  <div class="stack tight">
    <div v-if="issue" class="alert bad">{{ issue }}</div>
    <div v-if="count" class="row">
      <button :disabled="busy || number <= 1" @click="draw(number - 1)">{{ ui('上一页') }}</button>
      <small>{{ number }} / {{ count }}</small>
      <button :disabled="busy || number >= count" @click="draw(number + 1)">{{ ui('下一页') }}</button>
    </div>
    <canvas ref="canvas" :aria-label="ui('PDF 内容预览')" />
  </div>
</template>
<style scoped>
canvas {
  display: block;
  max-width: 100%;
  height: auto;
  margin: auto;
  border: 1px solid var(--line);
}
</style>
