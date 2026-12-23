<script setup lang="ts">
import { computed, ref } from 'vue'
import { CheckCheck, Download, UsersRound } from '@lucide/vue'
import { teams, type Board } from '../../boards'
import type { Answer } from '../../ai'
import { message, saveDownload } from '../../api'
import { useWorkspace } from '../../stores/workspace'
import { ui, uiLabels } from '../../i18n'
import TeamDocument from './TeamDocument.vue'

const props = defineProps<{ board: Board; answers: Record<number, Answer> }>()
const ws = useWorkspace()
const phases = uiLabels({
  staff: '正在组建团队',
  dispatch: '主管判断下一步',
  observe: '成员执行中',
  draft: '主管撰写交付稿',
  review: '独立复核中',
  finished: '交付完成',
})
const plan = computed(() => props.board.planning!)
const crew = computed(() => plan.value.crew!)
const delivery = computed(
  () => crew.value.delivery && props.board.state === 'completed' && props.answers[crew.value.delivery],
)
const pending = computed(() => props.board.steps.filter((s) => s.state === 'pending'))
const count = computed(() => props.board.steps.filter((s) => s.planRole === 'action').length)
const busy = ref('')
const issue = ref('')
async function save(format: string) {
  if (busy.value || !delivery.value) return
  busy.value = format
  issue.value = ''
  const id = props.board.id
  try {
    const blob = await teams.delivery(id, format)
    if (props.board.id === id && delivery.value) saveDownload(blob, '知衡-团队交付-' + id + '.' + format)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = ''
  }
}
</script>
<template>
  <section class="panel pad stack crew" aria-live="polite">
    <div class="spread wrap">
      <h2 class="row">
        <UsersRound />
        {{ ui('自主协作') }}
      </h2>
      <span class="tag" v-if="board.state === 'working' && plan.phase !== 'finished'">
        {{ pending.length ? ui('等待审批') : phases[plan.phase as keyof typeof phases] }}
      </span>
      <small>
        {{
          ui(
            '{0} 位成员 · {1} 轮派工 · 已用 {2}/{3} 项任务',
            crew.staff.length,
            plan.round,
            count,
            plan.maxActions,
          )
        }}
      </small>
    </div>
    <div class="row wrap">
      <span v-for="m in crew.staff" :key="m.agentId" class="person" :title="m.duty">
        {{ m.name.split(' · ')[0] }}
      </span>
    </div>
    <details>
      <summary>{{ ui('查看成员职责') }}</summary>
      <p v-for="m in crew.staff" :key="m.agentId">
        <b>{{ m.name }}</b>
        <span>{{ m.duty }}</span>
      </p>
    </details>
    <p v-if="pending.length" class="alert">
      {{
        ui(
          '请由其他审批人在审批中心核对任务 {0} 的工具参数，批准后自动继续。',
          pending.map((s) => '#' + s.jobId).join('、'),
        )
      }}
    </p>
    <div v-if="delivery" class="stack delivery">
      <div class="spread wrap">
        <h2 class="row">
          <CheckCheck />
          {{ ui('交付成果 · 第 {0} 版', crew.revisions + 1) }}
        </h2>
        <span class="tag positive">{{ ui('独立复核通过') }}</span>
      </div>
      <TeamDocument :answer="delivery" />
      <div class="row wrap" v-if="ws.can('ai:agent:export')">
        <button
          v-for="(name, format) in { docx: 'Word', pptx: 'PowerPoint', pdf: 'PDF', md: 'Markdown' }"
          :key="format"
          :disabled="!!busy"
          @click="save(format)"
        >
          <Download />
          {{ name }}
        </button>
      </div>
      <p v-if="issue" class="alert bad" role="alert">{{ issue }}</p>
    </div>
    <small v-else-if="!crew.delivery && crew.revisions">
      {{ ui('已退回 {0} 次，尚无通过复核的成品。', crew.revisions) }}
    </small>
  </section>
</template>
<style scoped>
.crew {
  overflow-wrap: anywhere;
}
.crew h2 svg {
  color: var(--brand);
}
.person {
  background: var(--tint);
  color: var(--active);
  border-radius: 20px;
  padding: 5px 11px;
  font-size: 13px;
}
summary {
  color: var(--muted);
  cursor: pointer;
  font-size: 13px;
}
details p {
  margin-top: 10px;
  font-size: 13px;
}
.delivery {
  border-top: 1px solid var(--line);
  padding-top: 20px;
}
details b {
  margin-right: 10px;
}
</style>
