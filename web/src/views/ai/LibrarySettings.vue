<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { onMounted, ref } from 'vue'
import { api, confirmAction, message, success } from '../../api'
import Modal from '../../components/Modal.vue'
import { dateTime, scopes } from '../../utils'
import { useWorkspace } from '../../stores/workspace'
import type { Role } from '../../types'
const emit = defineEmits<{ close: []; saved: [] }>()
interface Folder {
  alias: string
  name: string
  enabled: boolean
  revision: number
  minutes: number
  department: string
  level: Role
  issue: string
  checkedAt?: string
  nextAt: string
  files: { id: number; path: string; state: string; attempts: number; issue: string }[]
}
interface Glossary {
  id: number
  groups: string[][]
}
const ws = useWorkspace(),
  error = ref(''),
  busy = ref(true),
  folders = ref<Folder[]>([]),
  vocab = ref(''),
  version = ref(0)
const labels: Record<string, string> = uiLabels({ synced: '已入库', failed: '失败', withdrawn: '已撤回' })
const canSync = ws.can('ai:library:sync'),
  canEdit = ws.can('ai:library:index')
const tab = ref(canSync ? 'directories' : 'glossary')
async function update(f: Folder, action: string) {
  if (busy.value) return
  if (
    action === 'pause' &&
    !(await confirmAction(ui('暂停后，该目录的资料将从检索中撤回。源文件保留。'), ui('暂停目录')))
  )
    return
  busy.value = true
  error.value = ''
  try {
    await api('/knowledge/folders/' + f.alias, { revision: f.revision, action, minutes: f.minutes })
    folders.value = await api('/knowledge/folders')
    emit('saved')
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
function set(v: Glossary) {
  version.value = v.id
  vocab.value = v.groups.map((g) => g.join('，')).join('\n')
}
async function save() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const groups = vocab.value
      .split(/\n/)
      .map((s) => s.trim())
      .filter(Boolean)
      .map((line) => line.split(/[,，]/).map((t) => t.trim()))
    if (
      groups.length > 200 ||
      groups.some((g) => g.length < 2 || g.length > 8 || g.some((t) => !t || [...t].length > 40))
    )
      throw Error(ui('最多 200 组，每组 2 至 8 个词，每个词最多 40 个字。'))
    const terms = groups.flat().map((v) => v.toLowerCase())
    if (new Set(terms).size !== terms.length) throw Error(ui('同一个词条不能重复出现，请检查各组内容。'))
    set(await api<Glossary>('/knowledge/glossary', { id: version.value, groups }, 'PUT'))
    success(ui('企业词表已更新'))
    emit('saved')
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(async () => {
  try {
    if (canSync) folders.value = await api('/knowledge/folders')
    if (canEdit) set(await api('/knowledge/glossary'))
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
})
</script>
<template>
  <Modal wide :title="ui('入库与检索设置')" @close="!busy && emit('close')">
    <div class="stack">
      <div v-if="canSync && canEdit" class="tabs">
        <button :class="{ selected: tab === 'directories' }" @click="tab = 'directories'">
          {{ ui('目录同步') }}
        </button>
        <button :class="{ selected: tab === 'glossary' }" @click="tab = 'glossary'">
          {{ ui('企业同义词') }}
        </button>
      </div>
      <p v-if="error" role="alert" class="alert">{{ error }}</p>
      <template v-if="tab === 'directories'">
        <p>
          {{
            ui(
              '仅扫描运维授权的只读目录。删除来源、权限失效或暂停同步时，相关资料会撤回。支持 TXT、Markdown、CSV 和 DOCX 正文。',
            )
          }}
        </p>
        <p v-if="!busy && !folders.length">
          {{ ui('当前空间没有获准的同步目录。请由运维挂载只读目录并登记来源。') }}
        </p>
        <section class="sys-box pad stack" v-for="f in folders" :key="f.alias">
          <div class="spread wrap">
            <b>{{ f.name }} · {{ f.department }} / {{ scopes[f.level] }}</b>
            <span class="tag">{{ f.enabled ? ui('同步中') : ui('未启用') }}</span>
          </div>
          <small v-if="f.checkedAt">
            {{
              ui(
                '上次检查 {0}{1}',
                dateTime(f.checkedAt),
                f.enabled ? ui(' · 下次 ') + dateTime(f.nextAt) : '',
              )
            }}
          </small>
          <div class="row wrap">
            <label>
              {{ ui('间隔（分钟）') }}
              <input type="number" min="5" max="1440" v-model.number="f.minutes" :disabled="busy" />
            </label>
            <button :disabled="busy" class="primary" @click="update(f, 'enable')">
              {{ f.enabled ? ui('更新间隔') : ui('启用并扫描') }}
            </button>
            <template v-if="f.enabled">
              <button :disabled="busy" @click="update(f, 'scan')">{{ ui('立即扫描') }}</button>
              <button :disabled="busy" @click="update(f, 'retry')">{{ ui('重试失败文件') }}</button>
              <button :disabled="busy" @click="update(f, 'rebuild')">{{ ui('重建索引') }}</button>
              <button class="danger" :disabled="busy" @click="update(f, 'pause')">
                {{ ui('暂停目录') }}
              </button>
            </template>
          </div>
          <p v-if="f.issue" class="alert">{{ f.issue }}</p>
          <details v-if="f.files.length">
            <summary>
              {{
                ui(
                  '最近 {0} 项记录 · {1} 项失败',
                  f.files.length,
                  f.files.filter((x) => x.state === 'failed').length,
                )
              }}
            </summary>
            <div class="spread wrap file" v-for="x in f.files" :key="x.id">
              <span class="break">{{ x.path }}</span>
              <small>
                {{ labels[x.state] }} {{ x.attempts ? ' · ' + x.attempts + ui(' 次') : '' }} {{ x.issue }}
              </small>
            </div>
          </details>
        </section>
      </template>
      <template v-else>
        <p>
          {{
            ui(
              '每行一组，各词用逗号分隔。检索同时匹配原词和同义词，优先保留精确编号。更新后立即生效，适用于本工作空间。',
            )
          }}
        </p>
        <label>
          {{ ui('企业同义词 · {0}', version ? 'v' + version : ui('内置')) }}
          <textarea
            rows="9"
            v-model="vocab"
            :disabled="busy"
            :placeholder="ui('差旅报销，出差报账')"
          ></textarea>
        </label>
      </template>
    </div>
    <template #footer>
      <button :disabled="busy" @click="emit('close')">{{ ui('关闭') }}</button>
      <button v-if="tab === 'glossary'" :disabled="busy" class="primary" @click="save">
        {{ ui('保存词表') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.file {
  border-bottom: 1px solid var(--line);
  padding: 10px 0;
}
input[type='number'] {
  width: 112px;
}
</style>
