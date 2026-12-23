<script setup lang="ts">
import { ui } from '../../i18n'

import { ref } from 'vue'
import { FolderUp, Upload, Download, Trash2 } from '@lucide/vue'
import { api, message, saveDownload } from '../../api'
import { readFile } from '../../utils'
import type { SkillAsset, SkillBundle } from '../../ai'
const props = defineProps<{ bundle?: SkillBundle }>()
const emit = defineEmits<{ change: [SkillBundle]; busy: [boolean] }>()
const prefix = ref('references'),
  error = ref(''),
  loading = ref(false),
  folder = ref<HTMLInputElement>(),
  files = ref<HTMLInputElement>()
function bytes(body: Uint8Array) {
  let text = ''
  for (let i = 0; i < body.length; i += 8192) text += String.fromCharCode(...body.subarray(i, i + 8192))
  return btoa(text)
}
async function upload(ev: Event) {
  const input = ev.target as HTMLInputElement
  const now = Array.from(input.files ?? [])
  input.value = ''
  if (!now.length || loading.value) return
  loading.value = true
  emit('busy', true)
  error.value = ''
  const texts = { ...props.bundle?.files },
    assets = { ...props.bundle?.assets }
  const used = new Set([...Object.keys(texts), ...Object.keys(assets)].map((s) => s.toLowerCase()))
  let total = Object.values(assets).reduce((a, f) => a + (f.size || 0), 0)
  try {
    if (used.size + now.length > 48) throw new Error(ui('技能最多保留 48 个文件。'))
    for (const f of now) {
      const path = prefix.value + '/' + (f.webkitRelativePath || f.name)
      const key = path.toLowerCase()
      if (used.has(key)) throw Error(ui('文件已存在，未覆盖 ') + path)
      if (
        path.length > 180 ||
        path.split('/').length > 9 ||
        path.includes('..') ||
        path.split('/').some((x) => x.startsWith('.') || !x || x !== x.trim())
      )
        throw new Error(ui('请检查文件路径 ') + path)
      used.add(key)
      if (prefix.value === 'scripts' ? /\.(py|sh)$/.test(path) : /\.(md|txt|json)$/i.test(path)) {
        texts[path] = await readFile(f, 16384)
        continue
      }
      if (prefix.value !== 'references' || !/\.(pdf|docx|pptx|xlsx|jpg|jpeg|png)$/i.test(path))
        throw Error(ui('不支持该类型或目录 ') + path)
      total += f.size
      if (f.size > 3145728 || total > 6291456) throw Error(ui('二进制资料单件上限 3 MiB，总量 6 MiB。'))
      assets[path] = { size: f.size, data: bytes(new Uint8Array(await f.arrayBuffer())) }
    }
    if (Object.values(texts).reduce((sum, s) => sum + new TextEncoder().encode(s).length, 0) > 196608)
      throw Error(ui('文本资料总量上限 192 KiB。'))
    emit('change', { ...props.bundle, files: texts, assets })
  } catch (e) {
    error.value = message(e)
  } finally {
    loading.value = false
    emit('busy', false)
  }
}
async function download(name: string, v: SkillAsset) {
  error.value = ''
  try {
    const raw =
      v.data ||
      (await api<{ data: string }>('/ai/skill-assets/' + v.ref + '?path=' + encodeURIComponent(name))).data
    saveDownload(
      new Blob([Uint8Array.from(atob(raw), (x) => x.charCodeAt(0))], { type: 'application/octet-stream' }),
      name.split('/').at(-1) || '参考资料',
    )
  } catch (e) {
    error.value = message(e)
  }
}
function remove(k: string) {
  const assets = { ...props.bundle?.assets }
  delete assets[k]
  emit('change', { ...props.bundle, assets })
}
</script>
<template>
  <div class="stack">
    <div class="row wrap">
      <select v-model="prefix" :disabled="loading" :aria-label="ui('上传目录')">
        <option value="references">{{ ui('参考资料') }}</option>
        <option value="templates">{{ ui('模板') }}</option>
        <option value="scripts">{{ ui('技能包脚本') }}</option>
      </select>
      <input
        type="file"
        ref="folder"
        hidden
        multiple
        webkitdirectory
        :aria-label="ui('选择技能文件夹')"
        @change="upload"
      />
      <input type="file" ref="files" hidden multiple :aria-label="ui('选择技能资料')" @change="upload" />
      <button type="button" :disabled="loading" @click="folder?.click()">
        <FolderUp />
        {{ ui('上传文件夹') }}
      </button>
      <button type="button" :disabled="loading" @click="files?.click()">
        <Upload />
        {{ ui('选择文件') }}
      </button>
    </div>
    <small>
      {{
        ui(
          '支持模板、参考资料及 scripts 下的 Python 和 Shell 脚本。脚本单件 16 KiB，需通过隔离沙箱逐次审批运行。',
        )
      }}
    </small>
    <div v-if="error" role="alert" class="alert bad">{{ error }}</div>
    <div v-for="(v, k) in bundle?.assets" :key="k" class="row wrap">
      <span class="grow break">{{ k }}</span>
      <small>{{ Math.ceil(v.size / 1024) }} KiB</small>
      <button class="icon" type="button" :aria-label="ui('下载 ') + k" @click="download(k, v)">
        <Download />
      </button>
      <button class="icon" type="button" :aria-label="ui('移除 ') + k" @click="remove(k)"><Trash2 /></button>
    </div>
  </div>
</template>
