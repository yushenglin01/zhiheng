<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted, onBeforeUnmount } from 'vue'
import Modal from '../../components/Modal.vue'
import MediaMesh from './MediaMesh.vue'
import { getAsset, kinds, type Asset } from '../../media'
import { message, saveDownload } from '../../api'
const props = defineProps<{ item: Asset }>()
defineEmits<{ close: [] }>()
const url = ref(''),
  error = ref(''),
  text = ref(''),
  file = ref<Blob>()
let disposed = false
onMounted(async () => {
  try {
    const data = await getAsset(props.item)
    if (disposed) return
    file.value = data
    if (props.item.kind === 'stt') text.value = await data.text()
    else if (props.item.kind !== 'model3d') url.value = URL.createObjectURL(data)
  } catch (e) {
    error.value = message(e)
  }
})
onBeforeUnmount(() => {
  disposed = true
  if (url.value) URL.revokeObjectURL(url.value)
})
</script>
<template>
  <Modal :title="kinds[item.kind] + ' · #' + item.id" wide @close="$emit('close')">
    <div class="alert" v-if="error">{{ error }}</div>
    <div class="muted" v-else-if="!file">{{ ui('正在读取作品…') }}</div>
    <MediaMesh v-else-if="item.kind === 'model3d'" :file="file" />
    <pre v-else-if="item.kind === 'stt'">{{ text }}</pre>
    <img v-else-if="item.mime?.startsWith('image/')" :src="url" :alt="item.prompt" />
    <video v-else-if="item.kind === 'video'" :src="url" controls playsinline></video>
    <audio v-else :src="url" controls></audio>
    <template #footer>
      <button class="primary" v-if="file && item.filename" @click="saveDownload(file, item.filename)">
        {{ ui('下载原文件') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
img,
video,
audio {
  display: block;
  object-fit: contain;
  margin: auto;
  max-height: 55vh;
  max-width: 100%;
}
pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
