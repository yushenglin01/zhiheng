<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref } from 'vue'
import { FolderLock, FilePlus2, Trash2, FileUp } from '@lucide/vue'
import Modal from '../../components/Modal.vue'
import type { Sandbox, ExtensionInfo } from '../../ai'
import { message } from '../../api'
defineProps<{ extension: ExtensionInfo; disabled: boolean }>()
const value = defineModel<Sandbox>({ required: true })
const editor = ref<Sandbox>(),
  upload = ref<HTMLInputElement>(),
  selected = ref(0),
  pending = ref(false),
  error = ref('')
const focus = computed(() => editor.value?.files[selected.value])
const count = (v: string) => new TextEncoder().encode(v).byteLength
const size = computed(() => editor.value?.files.reduce((n, f) => n + count(f.content), 0) ?? 0)
function open() {
  editor.value = structuredClone({
    writable: value.value.writable,
    files: value.value.files.map((f) => ({ ...f })),
  })
  selected.value = 0
  error.value = ''
}
function add() {
  if (!editor.value || editor.value.files.length >= 6) return
  selected.value = editor.value.files.push({ path: '', content: '' }) - 1
}
function remove() {
  editor.value?.files.splice(selected.value, 1)
  selected.value = Math.max(0, selected.value - 1)
}
async function read(event: Event) {
  const target = event.currentTarget as HTMLInputElement,
    files = Array.from(target.files || [])
  target.value = ''
  const form = editor.value
  if (!form || !files.length) return
  error.value = ''
  if (files.length + form.files.length > 6 || files.reduce((n, f) => n + f.size, size.value) > 12288) {
    error.value = ui('请选择合计不超过 12 KiB 的 6 份以内的文本文件')
    return
  }
  pending.value = true
  try {
    const inputs = await Promise.all(
      files.map(async (f) => ({
        path: f.name,
        content: new TextDecoder('utf-8', { fatal: true }).decode(await f.arrayBuffer()),
      })),
    )
    if (form === editor.value) selected.value = form.files.push(...inputs) - 1
  } catch (e) {
    error.value = ui('请选择 UTF-8 文本文件。') + message(e)
  } finally {
    pending.value = false
  }
}
function save() {
  const v = editor.value
  if (!v || pending.value) return
  if (
    v.files.some(
      (f) =>
        !f.path ||
        f.path
          .split('/')
          .some((part) => !/^[\p{L}\p{N}_-][\p{L}\p{N}_. -]{0,79}$/u.test(part) || /[ .]$/.test(part)) ||
        f.content.includes('\0'),
    ) ||
    new Set(v.files.map((f) => f.path)).size !== v.files.length
  ) {
    error.value = ui('请使用不重复的相对路径和有效文本，不支持隐藏文件或上级目录。')
    return
  }
  if (size.value > 12288 || count(JSON.stringify(v).replace(/[<>&]/g, '000000')) > 16384) {
    error.value = ui('文件正文或编码大小超限，请缩短内容')
    return
  }
  value.value = v
  editor.value = undefined
}
</script>
<template>
  <div class="row wrap sandbox-bar">
    <button :disabled="disabled" @click="open">
      <FolderLock />
      {{ ui('文件沙箱{0}', value.files.length ? ' · ' + value.files.length : '') }}
    </button>
    <small>
      {{ extension.protocol === 'acp' ? 'ACP' : ui('插件') }} · {{ extension.runtime }} ·
      {{ value.writable ? ui('允许生成副本') : ui('只读') }}
    </small>
    <small v-if="value.files.length">{{ ui('本次文件将交给审批人和获准的扩展处理') }}</small>
  </div>
  <Modal v-if="editor" :title="ui('文件沙箱')" @close="editor = undefined">
    <div class="stack">
      <p>
        {{
          ui('本次输入只交给 {0} 和获授权的审批人。文件保存在运行记录中，原件不会被覆盖。', extension.name)
        }}
      </p>
      <template v-if="extension.readFiles">
        <div class="row wrap">
          <button @click="add" :disabled="pending || editor.files.length >= 6">
            <FilePlus2 />
            {{ ui('新建文本') }}
          </button>
          <input type="file" ref="upload" hidden multiple @change="read" />
          <button @click="upload?.click()" :disabled="pending || editor.files.length >= 6">
            <FileUp />
            {{ ui('导入文本') }}
          </button>
          <small>{{ ui('{0} / 6 份 · {1} / 12 KiB', editor.files.length, (size / 1024).toFixed(1)) }}</small>
        </div>
        <div v-if="editor.files.length" class="tabs">
          <button
            v-for="(_, i) in editor.files"
            :key="i"
            :class="{ selected: selected === i }"
            @click="selected = i"
          >
            {{ ui('文件 {0}', i + 1) }}
          </button>
        </div>
        <template v-if="focus">
          <div class="row">
            <label class="grow">
              {{ ui('相对路径') }}
              <input v-model.trim="focus.path" maxlength="200" placeholder="demo/file.go" />
            </label>
            <button class="icon" :aria-label="ui('移除当前文件')" @click="remove"><Trash2 /></button>
          </div>
          <label>
            {{ ui('文件正文') }}
            <textarea rows="7" maxlength="12288" spellcheck="false" v-model="focus.content" />
          </label>
        </template>
      </template>
      <label v-if="extension.writeFiles" class="check">
        <input type="checkbox" v-model="editor.writable" />
        {{ ui('允许生成文件副本，供我预览和下载') }}
      </label>
      <div v-if="error" role="alert" class="alert bad">{{ error }}</div>
    </div>
    <template #footer>
      <button @click="editor = undefined">{{ ui('取消') }}</button>
      <button class="primary" @click="save" :disabled="pending || disabled">{{ ui('应用到本次') }}</button>
    </template>
  </Modal>
</template>
<style scoped>
textarea {
  font:
    13px/1.6 ui-monospace,
    monospace;
  resize: vertical;
}
.tabs {
  flex-wrap: wrap;
}
.sandbox-bar {
  margin-bottom: 8px;
}
</style>
