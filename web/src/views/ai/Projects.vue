<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Download, Plus, Trash2, Upload, File, FolderOpen } from '@lucide/vue'
import { ui } from '../../i18n'
import { message, confirmAction, saveDownload } from '../../api'
import { lab, binaryString, fromBase64, type Lab, type Project } from '../../lab'
import Modal from '../../components/Modal.vue'

const emit = defineEmits<{ close: []; saved: [key: string] }>()
const summary = ref<Lab>()
const selected = ref<Project>()
const issue = ref(''),
  info = ref(''),
  busy = ref(false),
  dirty = ref(false),
  reset = ref(false),
  current = ref('')
const files = computed(() => Object.keys(selected.value?.files || {}).sort())
const total = computed(() =>
  Object.values(selected.value?.files || {}).reduce((sum, d) => sum + atob(d).length, 0),
)
const preview = computed(() => {
  const data = selected.value?.files[current.value]
  if (data === undefined) return undefined
  try {
    const v = new TextDecoder('utf-8', { fatal: true }).decode(fromBase64(data))
    return v.includes('\0') ? undefined : v
  } catch {
    return undefined
  }
})
async function guard() {
  return !dirty.value || (await confirmAction(ui('放弃未保存的项目更改？'), ui('放弃更改')))
}
async function view(id = 0) {
  if (busy.value || !(await guard())) return
  busy.value = true
  issue.value = ''
  info.value = ''
  try {
    selected.value = id
      ? await lab.project(id)
      : { id: 0, code: '', name: '', revision: 0, files: {}, packages: {}, lastRun: 0 }
    current.value = files.value[0] || ''
    dirty.value = false
    reset.value = false
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function refresh() {
  try {
    summary.value = await lab.list()
  } catch (e) {
    issue.value = message(e)
  }
}
onMounted(async () => {
  await refresh()
  if (summary.value) await view(summary.value.projects[0]?.id)
})
async function close() {
  if (!busy.value && (await guard())) emit('close')
}
async function save(remove = false) {
  if (
    !selected.value ||
    busy.value ||
    (remove &&
      !(await confirmAction(
        ui('删除项目和所有文件后，旧版本审批会失效，编码不能再次使用。'),
        ui('删除项目'),
      )))
  )
    return
  busy.value = true
  issue.value = ''
  info.value = ''
  try {
    const p = await lab.save(selected.value, reset.value, remove)
    dirty.value = false
    reset.value = false
    if (remove) selected.value = undefined
    else selected.value = p
    info.value = remove ? ui('项目已删除') : ui('已保存第 {0} 版', p.revision)
    await refresh()
    emit('saved', remove ? '' : p.code + '@' + p.revision)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function upload(e: Event) {
  const input = e.target as HTMLInputElement
  const incoming = Array.from(input.files ?? [])
  input.value = ''
  const p = selected.value
  if (!p || !incoming.length) return
  busy.value = true
  issue.value = ''
  info.value = ''
  try {
    const next = { ...p.files }
    for (const f of incoming) {
      const name = f.webkitRelativePath || f.name
      if (!name || ['__proto__', 'prototype', 'constructor'].includes(name) || f.size > 192 * 1024)
        throw Error(ui('请检查文件名与大小'))
      if (Object.hasOwn(next, name) && !(await confirmAction(ui('替换项目中的 {0}？', name), ui('替换'))))
        continue
      next[name] = binaryString(new Uint8Array(await f.arrayBuffer()))
    }
    if (Object.keys(next).length > 32 || Object.values(next).reduce((n, v) => n + atob(v).length, 0) > 262144)
      throw Error(ui('文件数或总大小超过上限'))
    p.files = next
    dirty.value = true
    current.value = files.value[0] || ''
  } catch (err) {
    issue.value = message(err)
  } finally {
    busy.value = false
  }
}
function removeFile(name: string) {
  if (!selected.value) return
  delete selected.value.files[name]
  current.value = files.value[0] || ''
  info.value = ''
  dirty.value = true
}
function download(name: string) {
  if (!selected.value) return
  saveDownload(new Blob([fromBase64(selected.value.files[name])]), name.split('/').at(-1)!)
}
const picker = ref<HTMLInputElement>(),
  folder = ref<HTMLInputElement>()
</script>
<template>
  <Modal :title="ui('我的项目')" wide @close="close">
    <div class="project-layout">
      <nav class="stack tight">
        <button type="button" :disabled="busy" @click="view()">
          <Plus />
          {{ ui('新建项目') }}
        </button>
        <button
          v-for="p in summary?.projects"
          :key="p.id"
          :disabled="busy"
          class="item"
          :aria-pressed="selected?.id === p.id"
          @click="view(p.id)"
        >
          <b>{{ p.name }}</b>
          <small>{{ p.key }} · {{ ui('{0} 个文件', p.files.length) }}</small>
        </button>
      </nav>
      <section class="stack">
        <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
        <div v-if="info && !dirty" role="status" class="alert">{{ info }}</div>
        <form v-if="selected" id="save-project" class="stack" @submit.prevent="save()">
          <div class="grid">
            <label>
              {{ ui('项目名称') }}
              <input
                required
                v-model.trim="selected.name"
                :disabled="busy"
                maxlength="48"
                @input="dirty = true"
              />
            </label>
            <label>
              {{ ui('项目编码') }}
              <input
                required
                v-model.trim="selected.code"
                :disabled="busy || !!selected.id"
                maxlength="32"
                pattern="[a-z][a-z0-9_\-]{1,31}"
                placeholder="sample_project"
                @input="dirty = true"
              />
            </label>
          </div>
          <small>
            {{ ui('项目仅本人可用。最多 32 个文件，单件 192 KiB，合计 256 KiB。请勿保存密钥。') }}
          </small>
          <div class="row wrap">
            <input
              ref="picker"
              type="file"
              :aria-label="ui('导入项目文件')"
              multiple
              hidden
              @change="upload"
            />
            <input
              ref="folder"
              type="file"
              :aria-label="ui('导入项目文件夹')"
              webkitdirectory
              multiple
              hidden
              @change="upload"
            />
            <button type="button" :disabled="busy" @click="picker?.click()">
              <Upload />
              {{ ui('添加文件') }}
            </button>
            <button type="button" :disabled="busy" @click="folder?.click()">
              <FolderOpen />
              {{ ui('添加文件夹') }}
            </button>
            <small>{{ files.length }} / 32 · {{ total.toLocaleString() }} B</small>
          </div>
          <div v-if="files.length" class="list">
            <div v-for="name in files" :key="name" class="row tight">
              <button
                type="button"
                class="grow flat filename"
                :aria-pressed="current === name"
                @click="current = name"
              >
                <File />
                {{ name }}
              </button>
              <button
                type="button"
                class="icon flat"
                :aria-label="ui('下载 {0}', name)"
                @click="download(name)"
              >
                <Download />
              </button>
              <button
                type="button"
                class="icon flat"
                :disabled="busy"
                :aria-label="ui('移除 {0}', name)"
                @click="removeFile(name)"
              >
                <Trash2 />
              </button>
            </div>
          </div>
          <div v-if="current" class="stack tight">
            <b>{{ current }}</b>
            <pre v-if="preview !== undefined"
              >{{ preview.slice(0, 6000) }}{{ preview.length > 6000 ? '…' : '' }}</pre>
            <small v-else>{{ ui('二进制文件，请下载后查看。') }}</small>
          </div>
          <small v-if="selected.lastRun">{{ ui('上次写入来自运行 #{0}', selected.lastRun) }}</small>
          <div v-if="Object.keys(selected.packages).length" class="stack tight">
            <b>{{ ui('已固定的依赖') }}</b>
            <code v-for="(digest, name) in selected.packages" :key="name">{{ name }} · {{ digest }}</code>
            <label class="row">
              <input type="checkbox" v-model="reset" @change="dirty = true" />
              {{ ui('保存时清除依赖') }}
            </label>
          </div>
        </form>
      </section>
    </div>
    <template #footer>
      <button type="button" v-if="selected?.id" :disabled="busy" @click="save(true)">
        {{ ui('删除项目') }}
      </button>
      <button type="button" @click="close">{{ ui('关闭') }}</button>
      <button v-if="selected" type="submit" form="save-project" class="primary" :disabled="busy || !dirty">
        {{ ui('保存项目') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.project-layout {
  display: grid;
  grid-template-columns: minmax(165px, 28%) minmax(0, 1fr);
  gap: 22px;
  align-items: start;
  overflow-wrap: anywhere;
}
.item {
  height: auto;
  align-items: flex-start;
  flex-direction: column;
}
.item[aria-pressed='true'],
.filename[aria-pressed='true'] {
  color: var(--active);
  background: var(--tint);
}
.filename {
  justify-content: flex-start;
  white-space: normal;
  overflow-wrap: anywhere;
  height: auto;
  text-align: left;
}
nav,
.list,
pre {
  max-height: 32vh;
  overflow: auto;
}
.list,
pre {
  border: 1px solid var(--line);
  padding: 8px;
  border-radius: 10px;
}
pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
form,
section,
nav,
.filename {
  min-width: 0;
}
@media (max-width: 700px) {
  .project-layout {
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
  }
  nav {
    max-height: 22vh;
  }
}
</style>
