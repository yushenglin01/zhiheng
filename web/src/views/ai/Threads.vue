<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { ref, onMounted, watch, computed } from 'vue'
import { Pin, PencilLine, Archive, Trash2, RotateCcw, Search } from '@lucide/vue'
import type { Thread, ThreadPage, EmployeeView } from '../../ai'
import { api, message, confirmAction } from '../../api'
import { dateTime } from '../../utils'
import Empty from '../../components/Empty.vue'
import Modal from '../../components/Modal.vue'
const props = defineProps<{ employee: EmployeeView; active?: number }>()
const emit = defineEmits<{ close: []; resume: [ThreadPage]; reset: [] }>()
const tab = ref<Thread['state']>('open'),
  query = ref(''),
  page = ref(1),
  more = ref(false),
  items = ref<Thread[]>([]),
  selection = ref<number[]>([])
const editing = ref<Thread>(),
  busy = ref(false),
  issue = ref('')
const modes = uiLabels({ open: '会话', archive: '已归档', trash: '回收站' })
const checks = computed(() => items.value.filter((x) => selection.value.includes(x.id)))
let sequence = 0
async function load(n = 1) {
  const token = ++sequence
  busy.value = true
  issue.value = ''
  editing.value = undefined
  selection.value = []
  try {
    const q = new URLSearchParams({ state: tab.value, q: query.value, page: String(n) })
    const data = await api<{ items: Thread[]; more: boolean }>(
      '/ai/agents/' + props.employee.id + '/threads?' + q,
    )
    if (token !== sequence) return
    items.value = data.items
    page.value = n
    more.value = data.more
  } catch (e) {
    if (token === sequence) issue.value = message(e)
  } finally {
    if (token === sequence) busy.value = false
  }
}
onMounted(() => load())
watch(tab, () => load())
async function batch(rows: Thread[], state: Thread['state']) {
  if (!rows.length || busy.value) return
  if (
    state === 'trash' &&
    !(await confirmAction(
      ui('把所选 ') + rows.length + ui(' 个会话移到回收站？会话可恢复，运行与审批记录继续保留。'),
      ui('移到回收站'),
    ))
  )
    return
  try {
    busy.value = true
    await api('/ai/threads/batch', { state, items: rows.map(({ id, revision }) => ({ id, revision })) })
    if (rows.some((x) => x.id === props.active)) emit('reset')
    await load()
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function update(v: Thread) {
  if (busy.value) return
  try {
    busy.value = true
    await api(
      '/ai/threads/' + v.id,
      { title: v.title, revision: v.revision, state: v.state, pinned: v.pinned },
      'PUT',
    )
    await load(page.value)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function resume(v: Thread) {
  if (v.state !== 'open' || busy.value) return
  try {
    busy.value = true
    const detail = await api<ThreadPage>('/ai/threads/' + v.id)
    emit('resume', detail)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="employee.name + ui(' · 历史会话')" wide @close="emit('close')">
    <div class="stack">
      <div class="row wrap">
        <button v-for="(name, k) in modes" :key="k" :class="{ primary: tab === k }" @click="tab = k">
          {{ name }}
        </button>
        <span class="grow" />
        <form class="row" @submit.prevent="load()">
          <label class="input-icon">
            <Search />
            <input
              v-model.trim="query"
              maxlength="80"
              :aria-label="ui('搜索历史会话')"
              :placeholder="ui('输入标题或原问题')"
            />
          </label>
          <button :disabled="busy">{{ ui('搜索') }}</button>
        </form>
      </div>
      <div class="row wrap" v-if="checks.length">
        <small class="grow">{{ ui('选中 {0} 个', checks.length) }}</small>
        <button v-if="tab !== 'open'" @click="batch(checks, 'open')">{{ ui('批量恢复') }}</button>
        <button v-if="tab === 'open'" @click="batch(checks, 'archive')">{{ ui('批量归档') }}</button>
        <button v-if="tab !== 'trash'" @click="batch(checks, 'trash')">{{ ui('批量移至回收站') }}</button>
      </div>
      <div role="alert" class="alert bad" v-if="issue">{{ issue }}</div>
      <Empty v-if="busy || !items.length" :busy="busy" :text="ui('没有匹配的历史会话')" />
      <div v-else class="stack tight">
        <div v-for="v in items" :key="v.id" class="thread row wrap" :data-thread="v.id">
          <input type="checkbox" v-model="selection" :value="v.id" :aria-label="ui('选择会话 ') + v.title" />
          <form v-if="editing?.id === v.id" class="row grow" @submit.prevent="update(editing)">
            <input
              autofocus
              :aria-label="ui('新会话标题')"
              v-model.trim="editing.title"
              maxlength="80"
              required
            />
            <button>{{ ui('保存标题') }}</button>
            <button type="button" @click="editing = undefined">{{ ui('取消') }}</button>
          </form>
          <template v-else>
            <div class="stack tight grow thread-name">
              <button v-if="tab === 'open'" class="flat" @click="resume(v)">
                <Pin v-if="v.pinned" />
                {{ v.title }}
              </button>
              <b v-else>{{ v.title }}</b>
              <small>
                {{ employee.skills.find((s) => s.skillId === v.skillId)?.skill || ui('原技能') }} ·
                {{ dateTime(v.updatedAt) }} · #{{ v.id }}
              </small>
            </div>
            <div class="actions">
              <template v-if="tab === 'open'">
                <button
                  class="icon"
                  :title="v.pinned ? ui('取消置顶') : ui('置顶')"
                  :aria-label="v.pinned ? ui('取消置顶') : ui('置顶')"
                  @click="update({ ...v, pinned: !v.pinned })"
                >
                  <Pin />
                </button>
                <button class="icon" :title="ui('改名')" :aria-label="ui('改名')" @click="editing = { ...v }">
                  <PencilLine />
                </button>
                <button
                  class="icon"
                  :title="ui('归档')"
                  :aria-label="ui('归档')"
                  @click="batch([v], 'archive')"
                >
                  <Archive />
                </button>
              </template>
              <button v-else class="flat" @click="batch([v], 'open')">
                <RotateCcw />
                {{ ui('恢复') }}
              </button>
              <button
                class="icon"
                v-if="tab !== 'trash'"
                :title="ui('移至回收站')"
                :aria-label="ui('移至回收站')"
                @click="batch([v], 'trash')"
              >
                <Trash2 />
              </button>
            </div>
          </template>
        </div>
      </div>
    </div>
    <template #footer>
      <button :disabled="page <= 1 || busy" @click="load(page - 1)">{{ ui('上一页') }}</button>
      <small>{{ ui('第 {0} 页', page) }}</small>
      <button :disabled="!more || busy" @click="load(page + 1)">{{ ui('下一页') }}</button>
      <button @click="emit('close')">{{ ui('关闭') }}</button>
    </template>
  </Modal>
</template>
<style scoped>
.thread {
  border-bottom: 1px solid var(--line);
  padding: 12px 0;
  gap: 12px;
}
.thread-name {
  min-width: 130px;
  flex-basis: 170px;
  overflow-wrap: anywhere;
}
.thread-name button {
  white-space: normal;
  text-align: left;
  justify-content: flex-start;
  padding: 0;
  height: auto;
}
form {
  min-width: 0;
}
form label {
  min-width: 0;
}
input {
  min-width: 0;
}
</style>
