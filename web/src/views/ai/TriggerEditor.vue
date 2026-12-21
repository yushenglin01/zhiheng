<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onMounted, ref, watch } from 'vue'
import { CalendarClock } from '@lucide/vue'
import Modal from '../../components/Modal.vue'
import { api, message } from '../../api'
import { ai, type EmployeeView } from '../../ai'
import { flows, type Flow, type Parameter } from '../../workflow'
import { freshFilter, patterns, targets, rules, type RuleDraft, type Rule } from '../../events'
import { type Book, wikiURL } from '../../wiki'
import { useWorkspace } from '../../stores/workspace'
const props = defineProps<{ item?: Rule }>(),
  emit = defineEmits<{ close: []; saved: [] }>()
const ws = useWorkspace(),
  staff = ref<EmployeeView[]>([]),
  library = ref<Flow[]>([]),
  books = ref<Book[]>([]),
  inputs = ref<Parameter[]>([])
const busy = ref(false),
  issue = ref(''),
  times = ref<string[]>([]),
  task = props.item
const p = ref<RuleDraft>(
  task
    ? {
        name: task.name,
        enabled: task.enabled,
        revision: task.revision,
        pattern: task.pattern,
        spec: JSON.parse(JSON.stringify(task.spec)),
      }
    : {
        name: '',
        revision: 0,
        enabled: true,
        pattern: 'cron',
        spec: { target: 'agent', targetId: 0, filter: freshFilter('cron') },
      },
)
const s = computed(() => p.value.spec),
  f = computed(() => s.value.filter)
const owners = computed(() => staff.value.filter((v) => v.skills.some((sk) => sk.run && sk.kind !== 'tool')))
const skills = computed(
  () =>
    owners.value.find((x) => x.id === s.value.targetId)?.skills.filter((x) => x.run && x.kind !== 'tool') ??
    [],
)
const current = computed(() => skills.value.find((x) => x.skillId === s.value.skillId))
const sched = computed(() => p.value.pattern === 'cron')
const plans = computed(() => library.value.filter((v) => v.enabled))
const phases = computed(() =>
  p.value.pattern === 'agent_lifecycle'
    ? { spawned: '已新建', enabled: '已启用', disabled: '已停用', terminated: '已删除' }
    : { succeeded: '成功', failed: '未成功' },
)
function changePattern() {
  s.value.filter = freshFilter(p.value.pattern)
}
function chooseSkill() {
  s.value.sourceId = current.value?.kind === 'data' ? current.value.sources[0] : undefined
}
function chooseAgent() {
  s.value.skillId = skills.value[0]?.skillId
  chooseSkill()
}
async function chooseFlow(fresh = true) {
  const id = s.value.targetId
  if (fresh) {
    s.value.version = plans.value.find((x) => x.id === id)?.version
    s.value.inputs = {}
  }
  inputs.value = []
  if (!id || !ws.can('ai:flow:run')) return
  try {
    const target = plans.value.find((x) => x.id === id)
    if (!target) return
    if (target.version !== s.value.version) {
      issue.value = ui('发布版本已变化，请重新选择工作流')
      return
    }
    const x = await flows.parameters(target)
    if (s.value.targetId === id) {
      inputs.value = x
      s.value.inputs ??= {}
    }
  } catch (e) {
    issue.value = message(e)
  }
}
function changeTarget() {
  const target = s.value.target
  p.value.spec = { target, filter: f.value, targetId: 0 }
  if (target === 'agent') {
    s.value.targetId = owners.value[0]?.id || 0
    s.value.question = ''
    chooseAgent()
  }
  if (target === 'flow') {
    s.value.targetId = plans.value[0]?.id || 0
    chooseFlow()
  }
  if (target === 'wiki' || target === 'pipeline') s.value.targetId = books.value[0]?.id || 0
}
async function preview() {
  issue.value = ''
  times.value = []
  try {
    const timesUTC = (await rules.preview(p.value)).times
    const fmt = new Intl.DateTimeFormat('zh-CN', {
      timeZone: f.value.zone,
      dateStyle: 'short',
      timeStyle: 'medium',
      hour12: false,
    })
    times.value = timesUTC.map((x) => fmt.format(new Date(x)))
  } catch (e) {
    issue.value = message(e)
  }
}
watch(
  () => [f.value.expression, f.value.zone],
  () => {
    times.value = []
  },
)
async function submit() {
  issue.value = ''
  busy.value = true
  try {
    if (s.value.inputs) for (const k in s.value.inputs) if (!s.value.inputs[k]) delete s.value.inputs[k]
    await rules.save(p.value, props.item)
    emit('saved')
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(async () => {
  busy.value = true
  try {
    const [a, b, c] = await Promise.all([
      ws.can('ai:agent:view') ? ai.agents() : Promise.resolve({ items: [] }),
      ws.can('ai:flow:view') ? flows.list() : Promise.resolve([]),
      ws.can('ai:library:curate') ? api<{ items: Book[] }>(wikiURL) : Promise.resolve({ items: [] }),
    ])
    staff.value = a.items
    library.value = b
    books.value = c.items
    if (!task) {
      if (!owners.value.length) s.value.target = plans.value.length ? 'flow' : 'wiki'
      changeTarget()
    } else if (s.value.target === 'flow') await chooseFlow(false)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
})
</script>
<template>
  <Modal :title="item ? ui('编辑触发器') : ui('新建触发器')" wide @close="emit('close')">
    <div class="stack">
      <div class="grid">
        <label>
          {{ ui('规则名称') }}
          <input v-model.trim="p.name" maxlength="48" :placeholder="ui('例如 工作日晨报')" />
        </label>
        <label>
          {{ ui('触发方式') }}
          <select v-model="p.pattern" @change="changePattern">
            <option v-for="(label, k) in patterns" :key="k" :value="k">{{ label }}</option>
          </select>
        </label>
      </div>
      <div v-if="sched" class="stack tight cadence">
        <div class="row wrap">
          <button @click="f.expression = '0 9 * * 1-5'">{{ ui('工作日 09:00') }}</button>
          <button @click="f.expression = '0 * * * *'">{{ ui('每小时') }}</button>
          <button @click="f.expression = '30 8 1 * *'">{{ ui('每月 1 日') }}</button>
        </div>
        <div class="grid">
          <label>
            {{ ui('Cron 表达式') }}
            <input v-model.trim="f.expression" maxlength="96" />
          </label>
          <label>
            {{ ui('时区') }}
            <input v-model.trim="f.zone" placeholder="Asia/Shanghai" maxlength="64" />
          </label>
        </div>
        <div class="spread wrap">
          <small>{{ ui('分、时、日、月、星期，最前可加秒') }}</small>
          <button @click="preview">
            <CalendarClock />
            {{ ui('预览下五次') }}
          </button>
        </div>
        <div class="row wrap">
          <span class="tag" v-for="x in times" :key="x">{{ x }}</span>
        </div>
      </div>
      <div v-if="p.pattern === 'channel_message'" class="grid">
        <label>
          {{ ui('渠道标识') }}
          <input v-model.trim="f.channel" :placeholder="ui('留空匹配所有渠道')" />
        </label>
        <label>
          {{ ui('发送者标识') }}
          <input v-model.trim="f.sender" :placeholder="ui('留空匹配所有发送者')" />
        </label>
      </div>
      <label v-if="p.pattern === 'content_match'">
        {{ ui('包含文字') }}
        <input v-model.trim="f.contains" :placeholder="ui('忽略大小写')" />
      </label>
      <div class="grid" v-if="['agent_lifecycle', 'workflow_completion'].includes(p.pattern)">
        <label>
          {{ ui('事件来源') }}
          <select v-model.number="f.refId">
            <option :value="0">{{ ui('所有有权查看的来源') }}</option>
            <template v-if="p.pattern === 'agent_lifecycle'">
              <option v-for="a in staff" :key="a.id" :value="a.id">{{ a.name }}</option>
            </template>
            <template v-else>
              <option v-for="x in library" :key="x.id" :value="x.id">{{ x.draft.name }}</option>
            </template>
          </select>
        </label>
        <label>
          {{ ui('状态') }}
          <select v-model="f.phase">
            <option value="">{{ ui('任意状态') }}</option>
            <option v-for="(v, k) in phases" :key="k" :value="k">{{ v }}</option>
          </select>
        </label>
      </div>
      <div class="grid">
        <label>
          {{ ui('每分钟最多触发') }}
          <input type="number" min="1" max="60" v-model.number="f.rate" />
        </label>
        <label>
          {{ ui('冷却时间（秒）') }}
          <input type="number" min="0" max="86400" v-model.number="f.cooldown" />
        </label>
      </div>
      <h3>{{ ui('命中后执行') }}</h3>
      <div class="grid">
        <label>
          {{ ui('目标类型') }}
          <select v-model="s.target" @change="changeTarget">
            <option
              v-for="(v, k) in targets"
              :key="k"
              :value="k"
              :disabled="k === 'pipeline' && (!sched || !ws.can('ai:library:process'))"
            >
              {{ v }}
            </option>
          </select>
        </label>
        <template v-if="s.target === 'agent'">
          <label>
            {{ ui('执行员工') }}
            <select v-model="s.targetId" @change="chooseAgent">
              <option v-for="a in owners" :value="a.id" :key="a.id">{{ a.name }}</option>
            </select>
          </label>
          <label>
            {{ ui('使用技能') }}
            <select v-model="s.skillId" @change="chooseSkill">
              <option v-for="x in skills" :key="x.skillId" :value="x.skillId">{{ x.skill }}</option>
            </select>
          </label>
          <label v-if="current?.kind === 'data'">
            {{ ui('查询数据源') }}
            <select v-model="s.sourceId">
              <option
                v-for="v in ws.live.filter((x) => current?.sources.includes(x.id))"
                :key="v.id"
                :value="v.id"
              >
                {{ v.name }}
              </option>
            </select>
          </label>
          <label class="full">
            {{ ui('任务模板') }}
            <input v-model.trim="s.question" :placeholder="ui('昨天投放消耗')" maxlength="480" />
          </label>
        </template>
        <template v-if="s.target === 'flow'">
          <label>
            {{ ui('已发布的工作流') }}
            <select v-model="s.targetId" @change="chooseFlow()">
              <option v-for="x in plans" :key="x.id" :value="x.id">
                {{ x.draft.name }} · v{{ x.version }}
              </option>
            </select>
          </label>
          <template v-if="s.inputs">
            <label v-for="arg in inputs" :key="arg.key">
              {{ arg.name }}
              <input v-model="s.inputs[arg.key]" :placeholder="ui('默认 ') + arg.default" />
            </label>
          </template>
          <small class="full">
            {{
              ui(
                '需要该工作流的{0}授权。重新发布后请重新选定版本。',
                sched ? ui('定时执行') : ui('管理触发令牌'),
              )
            }}
          </small>
        </template>
        <small v-if="s.target === 'pipeline'">
          {{ ui('按已保存的配置更新来源并处理整个专题，使用内网模型时计入额度。') }}
        </small>
        <label v-if="s.target === 'wiki' || s.target === 'pipeline'">
          {{ ui('知识专题') }}
          <select v-model="s.targetId">
            <option v-for="x in books" :key="x.id" :value="x.id">{{ x.title }}</option>
          </select>
        </label>
      </div>
      <small v-if="!sched" v-pre>
        模板可读取 {{ content }}、{{ topic }}、{{ sender }}、{{ channel }}、{{ phase }}、{{ refId }} 和
        {{ eventId }}。只使用事件中实际存在的字段。
      </small>
      <label class="check">
        <input type="checkbox" v-model="p.enabled" />
        {{ ui('保存后启用') }}
      </label>
      <p v-if="task?.hasToken" class="alert">{{ ui('编辑后原令牌会失效，需重新签发。') }}</p>
      <p class="alert bad" v-if="issue" role="alert">{{ issue }}</p>
    </div>
    <template #footer>
      <button @click="emit('close')">{{ ui('取消') }}</button>
      <button class="primary" :disabled="busy || !s.targetId || !p.name" @click="submit">
        {{ ui('保存规则') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.cadence {
  background: var(--faint);
  border-radius: 10px;
  padding: 14px;
}
.tag {
  font-variant-numeric: tabular-nums;
}
</style>
