<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref } from 'vue'
import { Sparkles, Play, Plus, Minus, ShieldCheck } from '@lucide/vue'
import { useWorkspace } from '../../stores/workspace'
import { key, kinds, type EmployeeView } from '../../ai'
import { type Team, type TeamRequest, type WorkOrder, teams } from '../../boards'
import { message } from '../../api'
import { toolArguments } from '../../toolFields'
import ToolFields from './ToolFields.vue'
const props = defineProps<{ team: Team; staff: EmployeeView[]; parentRunId?: number; initialGoal?: string }>()
const emit = defineEmits<{ opened: [number]; close: [] }>()
const ws = useWorkspace(),
  c = computed(() => props.team.config)
const form = ref<TeamRequest>({
  revision: props.team.revision,
  key: key(),
  parentRunId: props.parentRunId,
  goal: props.initialGoal || '',
  criteria: '',
  limits: '',
  rounds: 0,
  inspect: false,
  share: false,
  sourceId: ws.source?.id,
})
const plan = ref<WorkOrder[]>([]),
  fields = ref<Record<number, Record<string, string>>>({}),
  issue = ref(''),
  busy = ref(false)
const available = computed(() =>
  c.value.members.filter((x) => !c.value.coordinator || x.agentId !== c.value.leadId || x.kind === 'chat'),
)
const hasWriters = computed(() => available.value.some((x) => x.kind === 'chat') && ws.can('ai:team:discuss'))
function choose(v: WorkOrder, i: number) {
  const m = available.value.find((x) => x.agentId === v.agentId)
  if (!m) return
  v.skillId = m.skillId
  v.sourceId = m.kind === 'data' ? form.value.sourceId : undefined
  v.consult = false
  fields.value[i] = {}
}
function choice(v: WorkOrder) {
  return props.staff.find((x) => x.id === v.agentId)?.skills.find((x) => x.skillId === v.skillId)
}
function params(v: WorkOrder) {
  return choice(v)?.params
}
function add() {
  const m = available.value[0]
  if (!m) return
  const item = { title: '', question: form.value.goal, agentId: m.agentId, skillId: m.skillId, needs: [] }
  choose(item, plan.value.length)
  plan.value.push(item)
}
function mention(name: string) {
  form.value.goal += (form.value.goal ? '；' : '') + '@' + name + ' '
  plan.value = []
}
async function submit(start: boolean) {
  busy.value = true
  issue.value = ''
  try {
    const spec = {
      ...form.value,
      goal: form.value.goal.trim(),
      rounds: form.value.share ? form.value.rounds : 0,
    }
    if (!start) {
      plan.value = await teams.plan(props.team, spec)
      fields.value = Object.fromEntries(plan.value.map((_, i) => [i, {}]))
    } else {
      spec.tasks = plan.value.map((s, i) => ({
        ...s,
        consult: s.consult && form.value.share && s.needs.length > 0,
        arguments: params(s) ? toolArguments(params(s), fields.value[i], choice(s)?.extension) : undefined,
      }))
      const b = await teams.start(props.team, spec)
      emit('opened', b.id)
    }
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="page">
    <div class="title-row">
      <div>
        <h1>{{ c.name }}</h1>
        <p>{{ ui('先按成员职责、关键词和点名在本地拆分，确认分工后再派发。') }}</p>
      </div>
      <button @click="emit('close')">{{ parentRunId ? ui('返回会话') : ui('返回团队') }}</button>
    </div>
    <div class="team-brief">
      <section class="panel pad stack">
        <label>
          {{ ui('协作目标') }}
          <textarea
            v-model="form.goal"
            rows="3"
            maxlength="1000"
            @input="plan = []"
            :placeholder="ui('昨天投放消耗；核对 ROI 口径')"
          />
        </label>
        <div class="row wrap">
          <button v-for="m in available" :key="m.agentId" class="mention" @click="mention(m.name)">
            @{{ m.name }}
          </button>
          <small>{{ ui('用分号分开多项工作') }}</small>
        </div>
        <div class="grid">
          <label>
            {{ ui('验收标准') }}
            <input
              maxlength="500"
              v-model.trim="form.criteria"
              :placeholder="ui('例如 标明引用与时间范围')"
            />
          </label>
          <label>
            {{ ui('执行限制') }}
            <input maxlength="500" v-model.trim="form.limits" :placeholder="ui('补充业务说明')" />
          </label>
        </div>
        <label v-if="available.some((m) => m.kind === 'data')">
          {{ ui('默认数据源') }}
          <select v-model="form.sourceId" @change="plan = []">
            <option v-for="x in ws.live" :key="x.id" :value="x.id">{{ x.name }}</option>
          </select>
        </label>
        <div class="row wrap">
          <label class="check">
            <input type="checkbox" v-model="form.inspect" />
            {{ ui('逐项验收后再派发下游') }}
          </label>
          <label v-if="hasWriters" class="check">
            <input type="checkbox" v-model="form.share" @change="plan = []" />
            {{ ui('允许成员模型阅读前置摘要') }}
          </label>
          <label v-if="form.share">
            {{ ui('讨论轮次') }}
            <select v-model.number="form.rounds" @change="plan = []">
              <option :value="0">{{ ui('手动设置') }}</option>
              <option v-for="i in 3" :value="i" :key="i">{{ ui('{0} 轮', i) }}</option>
            </select>
          </label>
        </div>
        <div class="actions">
          <button @click="add" :disabled="plan.length >= 16">
            <Plus />
            {{ ui('手动加任务') }}
          </button>
          <button
            :class="{ primary: !plan.length }"
            :disabled="busy || !form.goal.trim()"
            @click="submit(false)"
          >
            <Sparkles />
            {{ plan.length ? ui('重新拆解') : ui('生成分工草案') }}
          </button>
        </div>
      </section>
      <aside class="panel pad stack">
        <h2>{{ ui('成员职责') }}</h2>
        <div class="stack tight" v-for="m in c.members" :key="m.agentId">
          <div class="row wrap">
            <b>{{ m.name }}</b>
            <span class="tag" v-if="m.agentId === c.leadId">{{ ui('负责人') }}</span>
          </div>
          <small>{{ kinds[m.kind] === m.duty ? m.duty : kinds[m.kind] + ' · ' + m.duty }}</small>
        </div>
        <div class="alert">
          <ShieldCheck />
          {{ ui('业务限制由已授权的角色和数据范围执行。工具仍须另一人逐次审批。') }}
        </div>
      </aside>
    </div>
    <section class="stack" v-if="plan.length">
      <h2>{{ ui('确认分工 · {0} 项', plan.length) }}</h2>
      <div v-for="(s, i) in plan" class="panel pad stack" :key="i">
        <div class="row wrap">
          <span class="tag">{{ ui('任务 {0}', i + 1) }}</span>
          <label class="grow">
            {{ ui('任务名称') }}
            <input v-model.trim="s.title" maxlength="64" />
          </label>
          <label>
            {{ ui('分配成员') }}
            <select v-model.number="s.agentId" @change="choose(s, i)">
              <option v-for="m in available" :key="m.agentId" :value="m.agentId">{{ m.name }}</option>
            </select>
          </label>
          <label v-if="available.find((x) => x.agentId === s.agentId)?.kind === 'data'">
            {{ ui('执行数据源') }}
            <select v-model.number="s.sourceId">
              <option v-for="x in ws.live" :value="x.id" :key="x.id">{{ x.name }}</option>
            </select>
          </label>
        </div>
        <label>
          {{ ui('任务说明') }}
          <input v-model.trim="s.question" maxlength="1600" />
        </label>
        <ToolFields
          v-if="params(s)"
          :params="params(s)!"
          :extension="choice(s)?.extension"
          v-model="fields[i]"
        />
        <div v-if="i" class="row wrap">
          <small>{{ ui('等待前置任务') }}</small>
          <label v-for="j in i" :key="j" class="check">
            <input v-model="s.needs" type="checkbox" :value="j" />
            {{ j }}
          </label>
          <label
            v-if="
              form.share && s.needs.length && available.find((x) => x.agentId === s.agentId)?.kind === 'chat'
            "
            class="check"
          >
            <input v-model="s.consult" type="checkbox" />
            {{ ui('阅读前置摘要') }}
          </label>
        </div>
      </div>
      <div class="actions">
        <button @click="plan.pop()">
          <Minus />
          {{ ui('移除最后一项') }}
        </button>
        <button class="primary" :disabled="busy || !form.goal" @click="submit(true)">
          <Play />
          {{ ui('确认并派发') }}
        </button>
      </div>
    </section>
    <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
  </div>
</template>
<style scoped>
.team-brief {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(230px, 28%);
  gap: 16px;
  align-items: start;
}
.mention {
  background: var(--tint);
  color: var(--active);
  font-size: 12px;
  border: none;
  min-height: 28px;
}
.actions {
  flex-wrap: wrap;
}
.row > label:not(.check) {
  min-width: min(210px, 100%);
}
.alert {
  font-size: 13px;
}
aside b {
  overflow-wrap: anywhere;
}
@media (max-width: 900px) {
  .team-brief {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
