<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, computed, watch } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import {
  Network,
  ArrowUpRight,
  Plus,
  UsersRound,
  MessageCircleMore,
  UserRoundCog,
  Archive,
  RefreshCw,
  Sparkles,
} from '@lucide/vue'
import { ai, type EmployeeView } from '../../ai'
import { teams, boards, labels, tone, type Team, type Summary } from '../../boards'
import { useWorkspace } from '../../stores/workspace'
import { success, message, confirmAction } from '../../api'
import { dateTime } from '../../utils'
import TeamEditor from './TeamEditor.vue'
import CrewStart from './CrewStart.vue'
import TeamStart from './TeamStart.vue'
import TaskBoard from './TaskBoard.vue'
const ws = useWorkspace(),
  router = useRouter(),
  route = useRoute()
const staff = ref<EmployeeView[]>([]),
  list = ref<Team[]>([]),
  runs = ref<Summary[]>([])
const busy = ref(false),
  issue = ref(''),
  start = ref<Team>(),
  editor = ref<{ team?: Team }>()
const current = computed(() => Number(route.query.run) || 0)
const forming = ref(false)
const canForm = computed(() =>
  ['ai:team:manage', 'ai:team:run', 'ai:team:discuss', 'ai:agent:create'].every((code) => ws.can(code)),
)
const assigned = computed(() =>
  list.value
    .filter((t) => t.id !== editor.value?.team?.id)
    .flatMap((t) => t.config.members.map((m) => m.agentId)),
)
async function load() {
  busy.value = true
  issue.value = ''
  try {
    const [all, members, activity] = await Promise.all([
      teams.list(),
      ws.can('ai:agent:view') ? ai.agents() : Promise.resolve({ items: [] }),
      boards().list(),
    ])
    list.value = all
    staff.value = members.items
    runs.value = activity
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
function open(run?: number) {
  forming.value = false
  start.value = undefined
  router.push({ path: '/teams', query: run ? { run } : {} })
}
watch(current, load, { immediate: true })
function saved() {
  editor.value = undefined
  success(ui('已保存团队'))
  load()
}
async function remove(t: Team) {
  if (!(await confirmAction(ui('成员将可以加入其他团队，原有任务记录保留。'), ui('解散团队')))) return
  try {
    await teams.remove(t)
    success(ui('团队已解散'))
    await load()
  } catch (e) {
    issue.value = message(e)
  }
}
</script>
<template>
  <TaskBoard v-if="current" :id="current" :teams="list" @close="open()" />
  <TeamStart v-else-if="start" :team="start" :staff="staff" @opened="open" @close="start = undefined" />
  <div v-else class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('协作团队') }}</h1>
        <p>{{ ui('按职责拆分工作，跟进每个任务的交付和复核。') }}</p>
      </div>
      <div class="actions">
        <button @click="load" :disabled="busy">
          <RefreshCw :class="{ spin: busy }" />
          {{ ui('刷新') }}
        </button>
        <button
          :class="{ primary: !canForm }"
          v-if="ws.can('ai:team:manage')"
          :disabled="busy || !!issue"
          @click="editor = {}"
        >
          <Plus />
          {{ ui('新建团队') }}
        </button>
        <button v-if="canForm" class="primary" :disabled="busy || !!issue" @click="forming = true">
          <Sparkles />
          {{ ui('一句话组队') }}
        </button>
      </div>
    </div>
    <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
    <div class="cards" v-if="list.length">
      <section class="panel pad stack team" v-for="t in list" :key="t.id">
        <div class="spread wrap">
          <div class="row">
            <span class="symbol"><Network /></span>
            <div>
              <h2>{{ t.config.name }}</h2>
              <small>
                {{
                  ui(
                    '{0} 位员工 · {1}',
                    t.config.members.length,
                    t.config.coordinator ? ui('协调员模式') : ui('负责人可执行'),
                  )
                }}
              </small>
            </div>
          </div>
          <span class="tag" :class="{ positive: t.config.enabled }">
            {{ t.config.enabled ? ui('已启用') : ui('已暂停') }}
          </span>
        </div>
        <p v-if="t.config.note">{{ t.config.note }}</p>
        <div class="stack tight grow">
          <div v-for="m in t.config.members" :key="m.agentId" class="member">
            <div class="row wrap">
              <b>{{ m.name }}</b>
              <span v-if="m.agentId === t.config.leadId" class="tag">{{ ui('负责人') }}</span>
            </div>
            <small>{{ m.duty }}</small>
          </div>
        </div>
        <div class="actions">
          <button v-if="t.canManage" :aria-label="ui('解散团队')" @click="remove(t)"><Archive /></button>
          <button v-if="t.canManage" @click="editor = { team: t }">
            <UserRoundCog />
            {{ ui('编辑') }}
          </button>
          <button v-if="t.canRun" class="primary" @click="start = t">
            <MessageCircleMore />
            {{ ui('与团队对话') }}
          </button>
        </div>
      </section>
    </div>
    <section v-else-if="!busy && !issue" class="panel pad row wrap blank">
      <span class="symbol"><UsersRound /></span>
      <div>
        <h2>{{ ui('还没有可用的团队') }}</h2>
        <p>
          {{
            ws.can('ai:team:manage')
              ? ui('可以先让经营分析师查数据，知识助理核对口径，再由负责人汇总。')
              : ui('可用团队由管理员按员工范围分配。')
          }}
        </p>
      </div>
    </section>
    <section v-if="runs.length" class="panel">
      <div class="panel-head">
        <h2>{{ ui('我的协作记录') }}</h2>
        <small>{{ ui('{0} 次', runs.length) }}</small>
      </div>
      <button class="history" v-for="x in runs" :key="x.id" @click="open(x.id)">
        <span class="grow">
          <b>{{ x.goal }}</b>
          <small>{{ x.title }} · {{ dateTime(x.updatedAt) }}</small>
        </span>
        <span class="row">
          <small>{{ x.done }} / {{ x.total }}</small>
          <span class="tag" :class="tone(x.state)">{{ labels[x.state] }}</span>
          <ArrowUpRight />
        </span>
      </button>
    </section>
    <CrewStart v-if="forming" @close="forming = false" @opened="open" />
    <TeamEditor
      v-if="editor"
      :team="editor.team"
      :roster="staff"
      :assigned="assigned"
      @close="editor = undefined"
      @saved="saved"
    />
  </div>
</template>
<style scoped>
.cards {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(380px, 100%), 1fr));
  gap: 16px;
}
.team {
  overflow-wrap: anywhere;
}
.symbol {
  display: grid;
  place-items: center;
  background: var(--tint);
  color: var(--brand);
  height: 42px;
  width: 42px;
  border-radius: 12px;
}
.symbol svg {
  width: 22px;
  height: 22px;
}
.member {
  display: flex;
  gap: 10px 20px;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  border-bottom: 1px solid var(--line);
  padding: 8px 0 12px;
}
.team .actions {
  justify-content: flex-end;
  flex-wrap: wrap;
}
.blank {
  padding: 42px 26px;
}
.history {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  width: 100%;
  padding: 15px 22px;
  text-align: left;
  justify-content: space-between;
  border: none;
  border-top: 1px solid var(--line);
  border-radius: 0;
  white-space: normal;
}
.history b,
.history small {
  display: block;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
.history .grow {
  min-width: min(210px, 100%);
}
.history b {
  margin-bottom: 6px;
}
.team p,
.blank p {
  color: var(--muted);
  font-size: 13px;
}
</style>
