<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { computed, onMounted, ref } from 'vue'
import { api, confirmAction, message, success } from '../../api'
import { dateTime } from '../../utils'
import { useWorkspace } from '../../stores/workspace'
import Modal from '../../components/Modal.vue'

defineEmits<{ close: [] }>()
const labels = {
  chatCreation: ['对话创作', '在对话中指定内网图片、视频或配音等工具。单独的创作工作台使用原有授权。'],
  designAssistant: ['模板对话改版', '用对话员工修改文章模板。手工编辑和以前保存的模板继续可用。'],
  wikiJobs: [
    '知识加工',
    '控制研究、重建缓存、概览和流水线任务，包含接口、定时及入库触发。重新开放后计划可继续执行。',
  ],
} as const
const modes = uiLabels({ all: '全部开放', selected: '指定范围', off: '暂停使用' })
type Code = keyof typeof labels
type Mode = keyof typeof modes
type Flag = {
  code: Code
  mode: Mode
  userIds: number[]
  bookIds: number[]
  revision: number
  updatedAt: string
}
const ws = useWorkspace(),
  root = '/ai/rollouts'
const flags = ref<Flag[]>([]),
  current = ref<Flag>(),
  mode = ref<Mode>('all')
const users = ref(''),
  books = ref(''),
  busy = ref(false),
  issue = ref('')
function parse(text: string) {
  if (!text.trim()) return []
  const parts = text.trim().split(/[,，\s]+/)
  const ids = parts.map(Number)
  if (
    parts.length > 200 ||
    parts.some((x, i) => !/^[1-9]\d*$/.test(x) || !Number.isSafeInteger(ids[i])) ||
    new Set(ids).size !== ids.length
  )
    return
  return ids.sort((a, b) => a - b)
}
const userIds = computed(() => (mode.value === 'selected' ? parse(users.value) : []))
const bookIds = computed(() =>
  mode.value === 'selected' && current.value?.code === 'wikiJobs' ? parse(books.value) : [],
)
const selected = computed(() => ws.members.filter((u) => u.active && userIds.value?.includes(u.id)))
const valid = computed(
  () =>
    userIds.value &&
    bookIds.value &&
    (mode.value !== 'selected' || userIds.value.length + bookIds.value.length > 0),
)
const changed = computed(
  () =>
    current.value &&
    (mode.value !== current.value.mode ||
      userIds.value?.join() !== current.value.userIds.join() ||
      bookIds.value?.join() !== current.value.bookIds.join()),
)
function pick(f: Flag) {
  current.value = f
  mode.value = f.mode
  users.value = f.userIds.join(', ')
  books.value = f.bookIds.join(', ')
  issue.value = ''
}
function addUser(e: Event) {
  const el = e.target as HTMLSelectElement
  if (el.value && userIds.value && !userIds.value.includes(+el.value))
    users.value = [...userIds.value, +el.value].join(', ')
  el.value = ''
}
async function load() {
  busy.value = true
  try {
    flags.value = await api<Flag[]>(root)
    pick(flags.value.find((f) => f.code === current.value?.code) ?? flags.value[0])
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function save() {
  const v = current.value
  if (!v || !valid.value || !changed.value || busy.value) return
  const changes = { revision: v.revision, mode: mode.value, userIds: userIds.value, bookIds: bookIds.value }
  if (
    !(await confirmAction(
      ui(labels[v.code][0]) +
        ui('将切换为“') +
        modes[mode.value] +
        ui('”。当前空间立即生效，已发送的请求可能继续处理。'),
      ui('确认调整'),
    ))
  )
    return
  busy.value = true
  issue.value = ''
  try {
    const next = await api<Flag>(root + '/' + v.code, changes, 'PUT')
    flags.value = flags.value.map((f) => (f.code === v.code ? next : f))
    pick(next)
    success(ui('开放范围已更新'))
    await ws.loadAccess()
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(load)
</script>
<template>
  <Modal :title="ui('功能灰度')" wide @close="$emit('close')">
    <div class="stack">
      <div v-if="issue" class="alert bad" role="alert">{{ issue }}</div>
      <p>{{ ui('仅限当前工作空间。命中开放范围后仍需通过角色和资源授权，已有内容保留原访问权限。') }}</p>
      <div class="catalog" v-if="current">
        <button
          v-for="f in flags"
          :key="f.code"
          :aria-pressed="f.code === current.code"
          :disabled="busy"
          @click="pick(f)"
        >
          <b>{{ ui(labels[f.code][0]) }}</b>
          <small>{{ modes[f.mode] }}</small>
        </button>
      </div>
      <template v-if="current">
        <div class="spread">
          <b>{{ ui(labels[current.code][0]) }}</b>
          <small>v{{ current.revision }} · {{ dateTime(current.updatedAt) }}</small>
        </div>
        <p>{{ ui(labels[current.code][1]) }}</p>
        <label>
          {{ ui('开放方式') }}
          <select v-model="mode" :disabled="busy">
            <option v-for="(label, k) in modes" :key="k" :value="k">{{ label }}</option>
          </select>
        </label>
        <template v-if="mode === 'selected'">
          <label v-if="ws.members.some((x) => x.active)">
            {{ ui('从可见成员中添加') }}
            <select :disabled="busy || !userIds" @change="addUser">
              <option value="">{{ ui('选择成员') }}</option>
              <option
                v-for="m in ws.members.filter((x) => x.active)"
                :key="m.id"
                :value="m.id"
                :disabled="userIds?.includes(m.id)"
              >
                {{ m.name }} · {{ m.department }} #{{ m.id }}
              </option>
            </select>
          </label>
          <label>
            {{ ui('用户编号') }}
            <input v-model="users" :disabled="busy" :placeholder="ui('多个编号用逗号分隔')" />
          </label>
          <small v-if="selected.length">{{ selected.map((u) => u.name + ' #' + u.id).join('、') }}</small>
          <template v-if="current.code === 'wikiJobs'">
            <label>
              {{ ui('知识库编号') }}
              <input v-model="books" :disabled="busy" :placeholder="ui('编号位于知识加工窗口顶部')" />
            </label>
            <small>{{ ui('用户或知识库任一命中即开放。请勿填写资料编号。') }}</small>
          </template>
          <small v-if="!valid" role="alert">{{ ui('请填写有效编号，每类最多 200 个，不可重复。') }}</small>
        </template>
        <small v-else-if="current.mode === 'selected'">{{ ui('保存后会清空原先的指定范围。') }}</small>
      </template>
    </div>
    <template #footer>
      <button @click="load" :disabled="busy">{{ ui('重新读取') }}</button>
      <button class="primary" @click="save" :disabled="busy || !valid || !changed">
        {{ ui('保存范围') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.catalog {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}
.catalog button {
  display: grid;
  gap: 5px;
  text-align: left;
  justify-content: start;
  padding: 13px;
  height: auto;
  white-space: normal;
}
.catalog button[aria-pressed='true'] {
  border-color: var(--brand);
  background: var(--faint);
  color: var(--brand);
}
@media (max-width: 640px) {
  .catalog {
    grid-template-columns: 1fr;
  }
  .catalog button {
    display: flex;
    justify-content: space-between;
    padding: 9px;
  }
}
</style>
