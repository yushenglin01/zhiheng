<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import Modal from '../../components/Modal.vue'
import { api, confirmAction, message, success } from '../../api'
import { key } from '../../ai'
import { useWorkspace } from '../../stores/workspace'
import { articles, desk, layouts, themes, type Graphic, type Material, type Story } from '../../content'
import { applyDesign, type Design, type SavedDesign } from '../../prose'
import StoryPreview from './StoryPreview.vue'
const props = defineProps<{ spec: Story; images: Graphic[]; sources: Material[] }>()
const emit = defineEmits<{ close: []; pick: [Story] }>()
const path = desk + '/templates',
  ws = useWorkspace()
const saved = ref<SavedDesign[]>([]),
  current = ref<SavedDesign>(),
  busy = ref(false),
  issue = ref(''),
  status = ref('')
const name = ref('每周回顾'),
  theme = ref(props.spec.theme),
  layout = ref(props.spec.layout),
  headings = ref('本周进展\n问题与原因\n下周安排')
const instruction = ref(''),
  insert = ref(!props.spec.body.trim()),
  worker = ref(0),
  consent = ref(false)
const writers = ref<{ label: string; agentId: number; skillId: number }[]>([])
const design = computed<Design>(() => ({
  name: name.value.trim(),
  layout: layout.value,
  theme: theme.value,
  sections: headings.value
    .split('\n')
    .map((v) => v.trim())
    .filter(Boolean),
}))
const example = computed(() => applyDesign(props.spec, design.value, insert.value))
const history = ref<{ note: string; design: Design }[]>([])
let timer = 0,
  closed = false,
  nonce = key()
function select(v: Design) {
  name.value = v.name
  theme.value = v.theme
  layout.value = v.layout
  headings.value = v.sections.join('\n')
}
function open(item: SavedDesign) {
  current.value = item
  select(item.design)
  history.value = []
  issue.value = ''
}
watch([design, instruction, worker], () => {
  consent.value = false
  nonce = key()
})
onMounted(async () => {
  try {
    saved.value = await api<SavedDesign[]>(path)
    if (ws.can('ai:content:write') && ws.access?.features?.designAssistant) {
      const { items } = await articles.writers()
      writers.value = items.flatMap((a) =>
        a.skills
          .filter((s) => s.run && s.kind === 'chat')
          .map((s) => ({ agentId: a.id, skillId: s.skillId, label: a.name + ' · ' + s.skill })),
      )
    }
  } catch (e) {
    issue.value = message(e)
  }
})
onBeforeUnmount(() => {
  closed = true
  clearTimeout(timer)
})
async function save(copy: boolean) {
  const item = copy ? undefined : current.value
  busy.value = true
  issue.value = ''
  try {
    const v = await api<SavedDesign>(
      path + (item ? '/' + item.id : ''),
      { design: design.value, revision: item?.revision || 0 },
      item ? 'PUT' : 'POST',
    )
    current.value = v
    saved.value = [v, ...saved.value.filter((t) => t.id !== v.id)]
    success(ui('已保存到我的模板'))
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function remove() {
  const t = current.value
  if (
    !t ||
    !(await confirmAction(
      ui('仅删除个人模板「') + t.design.name + ui('」，已排版的稿件不受影响。'),
      ui('删除模板'),
    ))
  )
    return
  busy.value = true
  try {
    await api(path + '/' + t.id, { revision: t.revision }, 'DELETE')
    saved.value = saved.value.filter((v) => v.id !== t.id)
    current.value = undefined
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function poll(id: number) {
  if (closed) return
  try {
    const v = await api<{ state: string; design?: Design }>(desk + '/write/' + id)
    if (closed) return
    if (['queued', 'running', 'pending'].includes(v.state)) {
      status.value = v.state === 'pending' ? '等待审批' : '正在设计'
      timer = window.setTimeout(() => poll(id), 1300)
      return
    }
    nonce = key()
    if (!v.design || v.state !== 'succeeded') throw Error(ui('未取得可用模板，请检查员工运行记录。'))
    if (!history.value.length) history.value.push({ note: '初始样式', design: design.value })
    history.value.push({ note: instruction.value, design: v.design })
    if (history.value.length > 10) history.value.shift()
    select(v.design)
    instruction.value = ''
  } catch (e) {
    issue.value = message(e)
    nonce = key()
  }
  busy.value = false
  status.value = ''
}
async function refine() {
  const w = writers.value[worker.value]
  if (!w || !instruction.value.trim() || !consent.value) return
  busy.value = true
  issue.value = ''
  status.value = '正在提交'
  try {
    const v = await api<{ id: number }>(desk + '/write', {
      operation: 'template',
      agentId: w.agentId,
      skillId: w.skillId,
      key: nonce,
      notes: instruction.value,
      design: design.value,
      consent: true,
    })
    if (!closed) await poll(v.id)
  } catch (e) {
    issue.value = message(e)
    busy.value = false
    status.value = ''
  }
}
</script>
<template>
  <Modal :title="ui('排版模板')" @close="emit('close')">
    <div class="stack">
      <div class="row wrap" v-if="saved.length">
        <strong>{{ ui('我的模板') }}</strong>
        <button
          v-for="t in saved"
          :key="t.id"
          :aria-pressed="t.id === current?.id"
          :disabled="busy"
          @click="open(t)"
        >
          {{ t.design.name }}
        </button>
      </div>
      <fieldset :disabled="busy" class="stack tight">
        <label>
          {{ ui('模板名称') }}
          <input maxlength="36" v-model="name" />
        </label>
        <div class="row wrap">
          <label>
            {{ ui('模板版式') }}
            <select v-model="layout">
              <option v-for="(v, k) in layouts" :key="k" :value="k">{{ v }}</option>
            </select>
          </label>
          <label>
            {{ ui('模板色彩') }}
            <select v-model="theme">
              <option v-for="(v, k) in themes" :key="k" :value="k">{{ v.name }}</option>
            </select>
          </label>
        </div>
        <label>
          {{ ui('章节标题') }}
          <textarea rows="3" maxlength="280" :placeholder="ui('每行一个，最多 8 个')" v-model="headings" />
        </label>
        <label class="tick">
          <input type="checkbox" v-model="insert" />
          {{ ui('按原顺序分配正文并插入章节标题') }}
        </label>
        <div v-if="writers.length && ws.access?.features?.designAssistant" class="stack tight">
          <label>
            {{ ui('设计员工') }}
            <select v-model="worker">
              <option v-for="(w, i) in writers" :value="i" :key="i">{{ w.label }}</option>
            </select>
          </label>
          <label>
            {{ ui('修改要求') }}
            <textarea
              rows="2"
              maxlength="800"
              v-model="instruction"
              :placeholder="ui('改成松绿的三节周报，加上风险与跟进')"
            />
          </label>
          <label class="tick">
            <input type="checkbox" v-model="consent" />
            {{ ui('只把当前模板和修改要求交给选定员工') }}
          </label>
          <div class="row wrap">
            <button :disabled="!consent || !instruction.trim()" @click="refine">{{ ui('对话改版') }}</button>
            <button v-for="(v, i) in history" :key="i" :title="v.note" @click="select(v.design)">
              {{ i ? ui('第 ') + i + ui(' 轮') : ui('原样式') }}
            </button>
          </div>
        </div>
        <div class="row wrap">
          <button @click="save(true)">{{ current ? ui('另存模板') : ui('保存模板') }}</button>
          <template v-if="current">
            <button @click="save(false)">{{ ui('更新模板') }}</button>
            <button @click="remove">{{ ui('删除模板') }}</button>
          </template>
        </div>
      </fieldset>
      <div v-if="status" role="status">{{ ui('{0}，关闭窗口不会取消任务。', status) }}</div>
      <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
      <strong>{{ ui('预览') }}</strong>
      <StoryPreview :spec="example" :images="images" :sources="sources" />
    </div>
    <template #footer>
      <button
        class="primary"
        :disabled="
          busy ||
          !design.sections.length ||
          design.sections.length > 8 ||
          Array.from(example.body).length > 12000
        "
        @click="emit('pick', example)"
      >
        {{ ui('应用到稿件') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
fieldset {
  border: none;
  min-width: 0;
  margin: 0;
  padding: 0;
}
.row label {
  flex: 1;
  min-width: 150px;
}
[aria-pressed='true'] {
  background: var(--tint);
  color: var(--brand);
}
</style>
