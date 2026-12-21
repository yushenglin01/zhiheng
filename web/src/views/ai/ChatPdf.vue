<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, computed } from 'vue'
import { api, message } from '../../api'
import type { InputPage } from '../../libraryPages'
import type { EmployeeView } from '../../ai'
import Modal from '../../components/Modal.vue'
const props = defineProps<{
  file: File
  pages: InputPage[]
  direct: boolean
  employee: EmployeeView
  vision?: { id: number; name: string }
}>()
const emit = defineEmits<{ finish: [f?: File] }>()
const pages = ref(props.pages.map((v) => ({ ...v })))
const index = ref(
    Math.max(
      0,
      pages.value.findIndex((x) => !x.body.trim()),
    ),
  ),
  consent = ref(false),
  error = ref(''),
  busy = ref(false)
const current = computed(() => pages.value[index.value])
const missing = computed(() => pages.value.filter((p) => !p.body.trim()))
const body = computed(() =>
  pages.value
    .map(
      (p, i) => '第 ' + (i + 1) + ' 页' + (p.model ? ' · ' + p.model + ' 识别' : '') + '\n' + p.body.trim(),
    )
    .join('\n\n'),
)
const count = computed(() => Array.from(body.value).length)
let closed = false
function finish(f?: File) {
  closed = true
  emit('finish', f)
}
async function read() {
  const v = props.vision
  if (busy.value || !v || !consent.value) return
  busy.value = true
  error.value = ''
  try {
    for (const page of missing.value) {
      if (closed) return
      const result = await api<{ body: string; model: string }>('/ai/files/page', {
        agentId: props.employee.id,
        skillId: props.employee.skillId,
        overrideId: v.id === props.employee.modelId ? undefined : v.id,
        image: page.image,
        consent: true,
      })
      page.body = result.body
      page.model = result.model
    }
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
function attach() {
  finish(
    new File(
      [body.value],
      Array.from(props.file.name.replace(/\.pdf$/i, ''))
        .slice(0, 55)
        .join('') + '.txt',
      { type: 'text/plain' },
    ),
  )
}
</script>
<template>
  <Modal :title="ui('核对 PDF 对话附件')" wide @close="finish()">
    <div class="stack">
      <small>
        {{
          ui(
            '本机已解析 {0} 页，{1} 页需要补录。仅将你核对后的文字作为本轮附件，不会入库。',
            pages.length,
            missing.length,
          )
        }}
      </small>
      <div class="split">
        <img
          v-if="current.image"
          :src="'data:image/jpeg;base64,' + current.image.data"
          :alt="ui('原页预览')"
        />
        <label>
          {{ ui('第 {0} 页正文', index + 1) }}
          <textarea
            v-model="current.body"
            :disabled="busy"
            rows="10"
            :placeholder="ui('可手动补录或修正识别结果')"
          ></textarea>
        </label>
      </div>
      <div class="row wrap">
        <button :disabled="index === 0" @click="index--">{{ ui('上一页') }}</button>
        <span>{{ index + 1 }} / {{ pages.length }}</span>
        <button :disabled="index === pages.length - 1" @click="index++">{{ ui('下一页') }}</button>
        <small>{{ ui('{0} / 16000 字 · 含页码', count) }}</small>
      </div>
      <div class="row wrap" v-if="missing.length && vision">
        <label class="check">
          <input type="checkbox" v-model="consent" :disabled="busy" />
          {{ ui('同意将缺少文字的 {0} 页发给内网模型「{1}」转录并计量', missing.length, vision.name) }}
        </label>
        <button :disabled="busy || !consent" @click="read">
          {{ busy ? ui('正在识别') : ui('识别扫描页') }}
        </button>
      </div>
      <p v-if="error" class="alert bad">{{ error }}</p>
    </div>
    <template #footer>
      <button v-if="direct && file.size <= 3145728" @click="finish(file)" :disabled="busy">
        {{ ui('直接附加原件') }}
      </button>
      <button class="primary" @click="attach" :disabled="busy || !!missing.length || count > 16000">
        {{ ui('使用核对后的文字') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.split {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 16px;
}
.split img {
  width: 100%;
  max-height: 320px;
  object-fit: contain;
  border: 1px solid var(--line);
}
@media (max-width: 620px) {
  .split {
    grid-template-columns: 1fr;
  }
  .split img {
    max-height: 180px;
  }
}
</style>
