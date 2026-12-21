<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, watch, onBeforeUnmount } from 'vue'
import { activities, boardLink, boardClient, finished, type Activity } from '../../cooperation'
import { labels, tone, type Detail } from '../../boards'
import { message } from '../../api'
import ToolResult from './ToolResult.vue'
import GoalCheck from './GoalCheck.vue'
import { type Check } from '../../goals'
import QueryResult from '../../components/QueryResult.vue'
import SearchResults from '../../components/SearchResults.vue'
const props = defineProps<{ item: Activity }>()
const emit = defineEmits<{ changed: [] }>()
const expanded = ref(false),
  detail = ref<Detail>(),
  issue = ref(''),
  busy = ref(false)
const revise = ref<{ step: number; check: Check; revision: number }>()
let token = 0
const b = computed(() => detail.value?.board)
async function read() {
  const id = ++token
  if (!expanded.value) {
    detail.value = undefined
    return
  }
  try {
    const data = await boardClient(props.item.kind).read(props.item.id)
    if (id === token) {
      detail.value = data
      issue.value = ''
    }
  } catch (e) {
    if (id === token) {
      detail.value = undefined
      issue.value = message(e)
    }
  }
}
watch(() => [props.item.id, props.item.revision, expanded.value], read)
onBeforeUnmount(() => {
  token++
})
async function act(action: string, step?: number) {
  if (!b.value || busy.value) return
  busy.value = true
  try {
    if (action === 'amend' && revise.value?.revision !== b.value.revision)
      throw Error(ui('进度已更新，请重新核对验收条件'))
    await boardClient(b.value.kind).act(b.value, action, {
      step,
      check: action === 'amend' ? revise.value?.check : undefined,
    })
    revise.value = undefined
    emit('changed')
    await read()
  } catch (e) {
    issue.value = message(e)
    emit('changed')
  } finally {
    busy.value = false
  }
}
function amend(index: number) {
  const board = b.value
  if (!board?.policy) return
  revise.value = { revision: board.revision, step: index + 1, check: { ...board.policy.checks[index] } }
}
</script>
<template>
  <div class="inline-board stack tight">
    <div class="spread wrap">
      <button class="flat" :aria-expanded="expanded" @click="expanded = !expanded">
        {{ expanded ? ui('收起') : ui('展开') }}{{ activities[item.kind] }} #{{ item.id }} · {{ item.done }} /
        {{ item.total }}
      </button>
      <div class="row">
        <span class="tag" :class="tone(item.state)">{{ labels[item.state] }}</span>
        <RouterLink :to="boardLink(item)">{{ ui('查看任务') }}</RouterLink>
      </div>
    </div>
    <p v-if="issue" role="alert" class="alert bad">{{ issue }}</p>
    <template v-if="expanded && b">
      <div class="spread wrap">
        <b>{{ b.title }}</b>
        <button
          v-if="!finished(b.state)"
          class="flat"
          :disabled="busy"
          @click="act(b.state === 'paused' ? 'resume' : 'pause')"
        >
          {{ b.state === 'paused' ? ui('继续派工') : ui('暂停派工') }}
        </button>
      </div>
      <p v-if="b.issue">{{ b.issue }}</p>
      <div v-for="(s, i) in b.steps" :key="i" class="node stack tight">
        <div class="spread wrap">
          <b>{{ i + 1 }} · {{ s.agent }} · {{ s.task.title }}</b>
          <small>{{ labels[s.state] }}</small>
        </div>
        <small v-if="s.task.needs?.length">{{ ui('依赖第 {0} 项', s.task.needs.join('、')) }}</small>
        <p v-if="s.issue" class="alert bad">{{ s.issue }}</p>
        <template v-if="detail?.answers?.[i + 1]">
          <p class="answer">{{ detail.answers[i + 1].text }}</p>
          <ToolResult
            v-if="detail.answers[i + 1].structured != null"
            :data="detail.answers[i + 1].structured"
          />
          <QueryResult
            v-if="detail.answers[i + 1].result"
            :data="detail.answers[i + 1].result!"
            report
            initial-chart
          />
          <SearchResults
            v-if="detail.answers[i + 1].evidence"
            :hits="detail.answers[i + 1].evidence!.items"
            :warning="detail.answers[i + 1].evidence!.warning"
          />
        </template>
        <template v-if="b.policy && !finished(b.state)">
          <button v-if="['waiting', 'blocked'].includes(s.state)" @click="amend(i)">
            {{ ui('调整验收条件') }}
          </button>
          <div class="stack tight" v-if="revise?.step === i + 1">
            <GoalCheck v-model="revise.check" />
            <div class="row">
              <button @click="revise = undefined">{{ ui('放弃') }}</button>
              <button :disabled="busy" @click="act('amend', i + 1)">{{ ui('确认修改') }}</button>
            </div>
          </div>
          <button
            v-if="s.state === 'inspect' && detail?.answers?.[i + 1] && !b.policy.checks[i].slot"
            :disabled="busy"
            @click="act(i === b.steps.length - 1 && b.state === 'inspect' ? 'finish' : 'accept', i + 1)"
          >
            {{
              i === b.steps.length - 1 && b.state === 'inspect' ? ui('验收并完成目标') : ui('通过本步验收')
            }}
          </button>
        </template>
      </div>
    </template>
  </div>
</template>
<style scoped>
.inline-board {
  margin: 0.65rem 0;
  border: 1px solid var(--line);
  border-radius: 12px;
  padding: 12px 16px;
  min-width: 0;
}
.inline-board a {
  font-size: 13px;
  color: var(--brand);
}
.node {
  padding: 10px 0 10px 16px;
  border-left: 2px solid var(--line);
  min-width: 0;
}
.node p {
  overflow-wrap: anywhere;
}
</style>
