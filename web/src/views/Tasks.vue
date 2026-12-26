<script setup lang="ts">
import { ui, uiLabels } from '../i18n'

import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Plus, RefreshCw, ChevronRight, Clock3 } from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
import { api, ApiError, message, notifyError, success } from '../api'
import { dateTime } from '../utils'
import QueryResult from '../components/QueryResult.vue'
import InsightReport from '../components/InsightReport.vue'
import { insights, type Analysis } from '../insights'
import type { Result, Task, TaskEvent } from '../types'
import Modal from '../components/Modal.vue'
import Empty from '../components/Empty.vue'
const ws = useWorkspace()
const route = useRoute(),
  router = useRouter()
const followup = ref(false),
  stale = ref(false),
  analysis = ref<Analysis>()
let sequence = 0
const list = ref<Task[]>([]),
  selected = ref<Task>(),
  history = ref<TaskEvent[]>([]),
  filter = ref('all')
const editing = ref(false),
  busy = ref(false),
  saving = ref(false),
  error = ref(''),
  problem = ref(''),
  cancel = ref(false),
  body = ref('')
const linked = ref<Result>(),
  fetching = ref(false),
  publish = ref(false)
watch(
  () => ws.live.map((v) => v.id + '-' + v.currentId).join(','),
  () => {
    if (
      analysis.value?.sources.some((s) => !ws.live.some((v) => v.id === s.id && v.currentId === s.version))
    ) {
      analysis.value = undefined
      stale.value = true
    }
  },
)
async function checkLink(latest = false) {
  const item = selected.value
  if (!item || fetching.value) return
  problem.value = ''
  fetching.value = true
  const current = sequence
  try {
    if (followup.value) {
      const value = await insights.review(item.id, latest)
      if (current === sequence && item.id === selected.value?.id) {
        analysis.value = value
        stale.value = false
      }
      return
    }
    const value = await api<Result>('/tasks/' + item.id + '/query', {})
    if (item.id === selected.value?.id) linked.value = value
  } catch (e) {
    if (current === sequence && item.id === selected.value?.id) {
      stale.value = followup.value && !latest && e instanceof ApiError && e.status === 409
      problem.value = stale.value ? '' : message(e)
      analysis.value = undefined
    }
  } finally {
    if (current === sequence) fetching.value = false
  }
}
const form = ref({ title: '', assigneeId: 0, body: '' })
const stages = uiLabels({
  open: '待处理',
  review: '待验收',
  returned: '已退回',
  approved: '已通过',
  canceled: '已取消',
})
const labels: Record<string, string> = uiLabels({
  create: '创建任务',
  submit: '提交成果',
  approve: '验收通过',
  return: '退回修改',
  cancel: '取消任务',
})
const people = computed(() =>
  ws.members.filter(
    (v) =>
      v.id !== ws.user?.id &&
      v.active &&
      !v.mustChange &&
      (ws.admin || (v.role !== 'admin' && v.department === ws.user?.department)),
  ),
)
const visible = computed(() =>
  list.value.filter(
    (t) =>
      filter.value === 'all' ||
      (filter.value === 'me' && t.assigneeId === ws.user?.id) ||
      (filter.value === 'sent' && t.ownerId === ws.user?.id) ||
      (filter.value === 'review' && t.stage === 'review' && t.ownerId === ws.user?.id),
  ),
)
const owner = computed(
  () =>
    selected.value &&
    selected.value.ownerId === ws.user?.id &&
    !['canceled', 'approved'].includes(selected.value.stage),
)
const assignee = computed(
  () =>
    selected.value &&
    selected.value.assigneeId === ws.user?.id &&
    ['open', 'returned'].includes(selected.value.stage),
)
async function load() {
  busy.value = true
  error.value = ''
  try {
    list.value = await api<Task[]>('/tasks')
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(load)
watch(
  () => route.query.id,
  (v) => {
    if (route.path !== '/tasks') return
    const id = Number(v)
    if (Number.isSafeInteger(id) && id > 0) void open(id)
    else if (v == null) {
      sequence++
      selected.value = undefined
    }
  },
  { immediate: true },
)
function close() {
  sequence++
  selected.value = undefined
  analysis.value = undefined
  if (route.query.id) void router.replace('/tasks')
}
function create() {
  form.value = { title: '', assigneeId: 0, body: '' }
  editing.value = true
  problem.value = ''
  ws.loadPeople().catch(notifyError)
}
async function open(id: number) {
  const current = ++sequence
  try {
    const out = await api<{ task: Task; events: TaskEvent[]; followup?: boolean }>('/tasks/' + id)
    if (current !== sequence) return
    followup.value = !!out.followup
    stale.value = false
    analysis.value = undefined
    fetching.value = false
    selected.value = out.task
    linked.value = undefined
    publish.value = false
    history.value = out.events
    problem.value = ''
    cancel.value = false
    body.value = ''
  } catch (e) {
    notifyError(e)
  }
}
async function change(action: string) {
  if (saving.value) return
  if (['submit', 'return'].includes(action) && !body.value.trim()) {
    problem.value = '请填写交付内容或退回理由'
    return
  }
  saving.value = true
  problem.value = ''
  try {
    if (action === 'create') await api('/tasks', form.value)
    else if (selected.value)
      await api('/tasks/' + selected.value.id + '/transition', {
        revision: selected.value.revision,
        action,
        body: body.value.trim(),
        publish: action === 'approve' && publish.value,
      })
    close()
    editing.value = false
    success(action === 'approve' && publish.value ? ui('验收通过，已写入部门知识库') : ui('任务已更新'))
    await load()
  } catch (e) {
    problem.value = message(e)
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <div class="page">
    <div class="title-row">
      <div>
        <h1>{{ ui('协作任务') }}</h1>
        <p>{{ ui('指派工作、提交成果，由发起人复核验收。') }}</p>
      </div>
      <div class="actions">
        <button :aria-label="ui('重新加载')" @click="load"><RefreshCw :class="{ spin: busy }" /></button>
        <button class="primary" v-if="ws.can('task:task:create')" @click="create">
          <Plus />
          {{ ui('新建任务') }}
        </button>
      </div>
    </div>
    <div class="tabs">
      <button
        v-for="(v, k) in { all: '全部任务', me: '我负责的', sent: '我发起的', review: '待我验收' }"
        :key="k"
        :class="{ selected: filter === k }"
        @click="filter = k"
      >
        {{ ui(v) }}
      </button>
    </div>
    <div class="panel">
      <Empty
        v-if="busy || error || !visible.length"
        :busy="busy"
        :error="error"
        :text="ui('此列表暂无任务')"
      />
      <div v-else class="scroll">
        <table>
          <thead>
            <tr>
              <th>{{ ui('任务') }}</th>
              <th>{{ ui('状态') }}</th>
              <th>{{ ui('发起人') }}</th>
              <th>{{ ui('负责人') }}</th>
              <th>{{ ui('更新时间') }}</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="t in visible" :key="t.id">
              <td class="wrap-cell">
                <button class="link task" @click="open(t.id)">{{ t.title }}</button>
                <br />
                <small>#{{ t.id }} · {{ t.department }}</small>
              </td>
              <td>
                <span
                  :class="[
                    'tag',
                    {
                      positive: t.stage === 'approved',
                      blue: t.stage === 'review',
                      warn: ['open', 'returned'].includes(t.stage),
                    },
                  ]"
                >
                  {{ stages[t.stage] }}
                </span>
              </td>
              <td>{{ ws.person(t.ownerId) }}</td>
              <td>{{ ws.person(t.assigneeId) }}</td>
              <td>{{ dateTime(t.updatedAt) }}</td>
              <td>
                <button class="link" @click="open(t.id)">
                  {{ ui('查看') }}
                  <ChevronRight />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
    <small>{{ ui('展示最近 150 个可见任务。') }}</small>
    <Modal v-if="editing" :title="ui('新建任务')" @close="!saving && (editing = false)">
      <form id="new-task" class="stack" @submit.prevent="change('create')">
        <label>
          {{ ui('任务标题') }}
          <input
            v-model.trim="form.title"
            maxlength="90"
            required
            :placeholder="ui('例如，复核昨日投放消耗')"
          />
        </label>
        <label>
          {{ ui('负责人') }}
          <select v-model="form.assigneeId" required>
            <option disabled :value="0">{{ ui('选择成员') }}</option>
            <option v-for="u in people" :key="u.id" :value="u.id">{{ u.name }} · {{ u.department }}</option>
          </select>
        </label>
        <small v-if="!people.length" class="alert">
          {{ ui('暂无可指派成员。请先添加成员并完成首次登录。') }}
        </small>
        <label>
          {{ ui('任务要求') }}
          <textarea
            v-model.trim="form.body"
            rows="5"
            required
            maxlength="6000"
            :placeholder="ui('写明范围、交付内容和验收条件')"
          ></textarea>
        </label>
        <small>{{ ui('请勿粘贴超出接收人权限的数据。任务文字仅限相关人员和管理员查看。') }}</small>
      </form>
      <template #footer>
        <div v-if="problem" role="alert" class="alert bad">{{ problem }}</div>
        <button :disabled="saving" @click="editing = false">{{ ui('取消') }}</button>
        <button class="primary" form="new-task" :disabled="saving || !form.assigneeId">
          {{ ui('创建任务') }}
        </button>
      </template>
    </Modal>
    <Modal
      v-if="selected"
      :wide="!!selected.releaseId || followup"
      :title="ui('任务 #') + selected.id"
      @close="!saving && close()"
    >
      <div class="stack">
        <div class="spread">
          <h2 class="break">{{ selected.title }}</h2>
          <span class="tag positive">{{ stages[selected.stage] }}</span>
        </div>
        <small>
          {{ ui('{0} 发起 · {1} 负责', ws.person(selected.ownerId), ws.person(selected.assigneeId)) }}
        </small>
        <div v-if="selected.documentId" class="alert">
          {{ ui('已归档到部门知识库 · 文档 #{0}', selected.documentId) }}
        </div>
        <template v-if="followup">
          <div class="spread wrap">
            <div class="stack tight">
              <b>{{ ui('经营分析') }}</b>
              <small>{{ ui('按你的当前权限复算，数据版本变化后不再显示旧结果。') }}</small>
            </div>
            <button :disabled="fetching" @click="checkLink()">
              {{ fetching ? ui('正在取数…') : ui('按我的权限复核') }}
            </button>
          </div>
          <div v-if="stale" class="alert spread wrap">
            {{ ui('任务引用的版本已变化。若指标和权限定义相同，可按原日期重新计算。') }}
            <button :disabled="fetching" @click="checkLink(true)">{{ ui('用最新版复核原日期') }}</button>
          </div>
          <div v-if="analysis?.rebased" class="alert">
            {{ ui('以下为新版本对原日期的复算，数值可能与派单时不同。') }}
          </div>
          <InsightReport v-if="analysis" :report="analysis" />
        </template>
        <template v-if="selected.releaseId && selected.stage !== 'canceled'">
          <div class="spread wrap">
            <b>{{ ui('复核数据 · v{0}', selected.releaseId) }}</b>
            <button :disabled="fetching" @click="checkLink()">
              {{ fetching ? ui('正在取数…') : ui('按我的权限取数') }}
            </button>
          </div>
          <QueryResult v-if="linked" :data="linked" report />
        </template>
        <h3 class="row">
          <Clock3 />
          {{ ui('流转记录') }}
        </h3>
        <div class="timeline">
          <div v-for="v in history" :key="v.id" class="event stack tight">
            <div class="spread wrap">
              <b>{{ ws.person(v.actorId) }} · {{ labels[v.action] }}</b>
              <small>{{ dateTime(v.createdAt) }}</small>
            </div>
            <p v-if="v.body" class="break">{{ v.body }}</p>
          </div>
        </div>
        <label v-if="assignee || (owner && (selected.stage === 'review' || cancel))">
          {{ assignee ? ui('交付内容') : cancel ? ui('取消说明（可选）') : ui('验收意见') }}
          <textarea v-model="body" maxlength="6000" rows="4"></textarea>
        </label>
        <label
          v-if="ws.can('task:task:archive') && owner && selected.stage === 'review' && !cancel"
          class="check"
        >
          <input type="checkbox" v-model="publish" />
          {{ ui('验收通过时将本次交付文字存入「{0}」知识库，仅主管及管理员可见', selected.department) }}
        </label>
        <div v-if="cancel" class="alert bad">{{ ui('取消后该任务将无法继续提交。') }}</div>
      </div>
      <template #footer>
        <div v-if="problem" class="alert bad" role="alert">{{ problem }}</div>
        <template v-if="cancel">
          <button @click="cancel = false">{{ ui('返回') }}</button>
          <button class="danger-text" :disabled="saving" @click="change('cancel')">
            {{ ui('确认取消任务') }}
          </button>
        </template>
        <template v-else>
          <button v-if="owner && ws.can('task:task:cancel')" class="link danger-text" @click="cancel = true">
            {{ ui('取消任务') }}
          </button>
          <button
            v-if="owner && ws.can('task:task:review') && selected.stage === 'review'"
            :disabled="saving"
            @click="change('return')"
          >
            {{ ui('退回修改') }}
          </button>
          <button
            v-if="owner && ws.can('task:task:review') && selected.stage === 'review'"
            class="primary"
            :disabled="saving"
            @click="change('approve')"
          >
            {{ ui('验收通过') }}
          </button>
          <button
            v-else-if="assignee && ws.can('task:task:submit')"
            class="primary"
            :disabled="saving"
            @click="change('submit')"
          >
            {{ ui('提交成果') }}
          </button>
          <button v-else @click="close">{{ ui('关闭') }}</button>
        </template>
      </template>
    </Modal>
  </div>
</template>
<style scoped>
.timeline {
  border-left: 2px solid var(--stroke, #e0e2fb);
  margin-left: 6px;
  padding-left: 18px;
}
.event {
  position: relative;
  padding-bottom: 15px;
}
.event:before {
  content: '';
  position: absolute;
  top: 6px;
  left: -24px;
  width: 10px;
  height: 10px;
  background: var(--accent-solid, var(--brand));
  border-radius: 50%;
}
.task {
  white-space: normal;
  text-align: left;
  font-size: 14px;
  padding-left: 0;
}
.event p {
  line-height: 1.8;
  color: var(--body-ink, #4a5470);
}
</style>
