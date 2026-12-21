<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, computed, onMounted } from 'vue'
import { Folder, FileText, Plus, Trash2 } from '@lucide/vue'
import Modal from '../../components/Modal.vue'
import { api, confirmAction, message } from '../../api'
interface Entry {
  id: number
  path: string
  revision: number
  body?: string
}
const props = defineProps<{ agentId: number; seed?: string; attach: boolean }>()
const emit = defineEmits<{ close: []; pick: [file: File] }>()
const root = '/ai/agents/' + props.agentId + '/workspace'
const entries = ref<Entry[]>([]),
  folder = ref(''),
  current = ref<Entry>(),
  error = ref(''),
  busy = ref(false),
  before = ref('')
const nodes = computed(() => {
  const files: Entry[] = [],
    dirs = new Set<string>()
  for (const f of entries.value) {
    if (!f.path.startsWith(folder.value)) continue
    const rest = f.path.slice(folder.value.length)
    if (rest.includes('/')) dirs.add(rest.split('/')[0])
    else files.push(f)
  }
  return { files, dirs: Array.from(dirs) }
})
function set(v?: Entry) {
  current.value = v
  before.value = JSON.stringify(v || null)
  if (v?.id) folder.value = v.path.slice(0, v.path.lastIndexOf('/') + 1)
  error.value = ''
}
const dirty = computed(() => !!current.value && before.value !== JSON.stringify(current.value))
const discard = () => !dirty.value || confirmAction(ui('当前文件有未保存的更改。'), ui('放弃更改'))
async function close() {
  if (await discard()) emit('close')
}
async function create(seed = '') {
  if (await discard())
    set({ id: 0, path: folder.value + (seed ? '回答摘录.md' : ''), body: seed, revision: 0 })
}
async function refresh() {
  entries.value = await api<Entry[]>(root)
}
async function run(f: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await f()
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function choose(v: Entry) {
  if (!(await discard())) return
  await run(async () => {
    set(await api<Entry>('/ai/employee-files/' + v.id))
  })
}
async function save(remove = false) {
  const v = current.value
  if (!v || (remove && !(await confirmAction(ui('删除工作区文件「') + v.path + '」？', ui('删除文件')))))
    return
  await run(async () => {
    const saved = await api<Entry>(
      v.id ? '/ai/employee-files/' + v.id : root,
      remove ? { revision: v.revision } : { revision: v.revision, path: v.path, body: v.body || '' },
      remove ? 'DELETE' : v.id ? 'PUT' : 'POST',
    )
    set(remove ? undefined : saved)
    await refresh()
    if (!entries.value.some((x) => x.path.startsWith(folder.value))) folder.value = ''
  })
}
function pick() {
  const v = current.value
  if (!v?.body || dirty.value) return
  emit('pick', new File([v.body], v.path.split('/').pop()!, { type: 'text/plain' }))
}
onMounted(() =>
  run(async () => {
    await refresh()
    if (props.seed) await create(props.seed)
  }),
)
</script>
<template>
  <Modal wide :title="ui('个人工作区')" @close="close">
    <div class="stack">
      <small>
        {{
          ui(
            '文件仅本人可见，按员工独立保存。不会作为提示词自动发送。选择「添加到对话」并确认发送后才会交给模型。',
          )
        }}
      </small>
      <div class="desk">
        <div class="stack tight">
          <div class="row wrap">
            <button class="flat" @click="folder = ''">{{ ui('全部文件') }}</button>
            <button class="flat" :disabled="busy" @click="create()">
              <Plus />
              {{ ui('新建文件') }}
            </button>
          </div>
          <button
            v-if="folder"
            @click="
              folder = folder.split('/').slice(0, -2).join('/') + (folder.split('/').length > 2 ? '/' : '')
            "
          >
            {{ ui('上一级 · {0}', folder) }}
          </button>
          <button class="flat" v-for="d in nodes.dirs" :key="d" @click="folder += d + '/'">
            <Folder />
            {{ d }}
          </button>
          <button
            class="flat"
            :class="{ selected: v.id === current?.id }"
            v-for="v in nodes.files"
            :key="v.id"
            :disabled="busy"
            @click="choose(v)"
          >
            <FileText />
            {{ v.path.slice(folder.length) }}
          </button>
          <small v-if="!entries.length && !busy">{{ ui('尚无文件') }}</small>
        </div>
        <div v-if="current" class="stack">
          <label>
            {{ ui('文件路径') }}
            <input maxlength="240" v-model.trim="current.path" :placeholder="ui('周报/渠道说明.md')" />
          </label>
          <label>
            {{ ui('正文') }}
            <textarea rows="12" v-model="current.body"></textarea>
          </label>
          <small>
            {{
              ui(
                'TXT、MD、JSON 或 CSV · 每份最多 256 KiB · {0}{1}',
                current.id ? ui('版本 ') + current.revision : ui('新文件'),
                dirty ? ui(' · 尚未保存') : '',
              )
            }}
          </small>
          <div class="row wrap">
            <button class="primary" :disabled="busy || !current.path" @click="save()">
              {{ ui('保存文件') }}
            </button>
            <button v-if="attach && current.id" :disabled="busy || dirty || !current.body" @click="pick">
              {{ ui('添加到对话') }}
            </button>
            <button v-if="current.id" :disabled="busy" @click="save(true)">
              <Trash2 />
              {{ ui('删除文件') }}
            </button>
          </div>
        </div>
        <p v-else>{{ ui('从左侧选择文件，或新建文件。路径中的斜杠可创建多级目录。') }}</p>
      </div>
      <p v-if="error" role="alert" class="alert bad">{{ error }}</p>
    </div>
  </Modal>
</template>
<style scoped>
.desk {
  display: grid;
  grid-template-columns: minmax(150px, 30%) minmax(0, 1fr);
  gap: 18px;
  align-items: start;
}
.desk > div:first-child {
  max-height: 55vh;
  overflow: auto;
  border-right: 1px solid var(--line);
  padding-right: 10px;
}
.desk button {
  height: auto;
  min-height: 32px;
  white-space: normal;
  overflow-wrap: anywhere;
  text-align: left;
  justify-content: flex-start;
}
.desk .selected {
  background: var(--lavender, #eef1ff);
  color: var(--brand);
}
@media (max-width: 660px) {
  .desk {
    grid-template-columns: minmax(0, 1fr);
  }
  .desk > div:first-child {
    max-height: 160px;
    border: none;
  }
}
</style>
