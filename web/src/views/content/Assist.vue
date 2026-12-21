<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { ref, onMounted, onBeforeUnmount, computed, watch } from 'vue'
import { Sparkles } from '@lucide/vue'
import { api, message } from '../../api'
import { articles, desk, type Story } from '../../content'
import { changed, bestDraft, type Attempt } from '../../prose'
import { key } from '../../ai'
import Modal from '../../components/Modal.vue'
import { useWorkspace } from '../../stores/workspace'
const props = defineProps<{ spec: Story }>()
const emit = defineEmits<{ close: []; pick: [text: string] }>()
const methods = uiLabels({ outline: '拟提纲', compose: '写初稿', polish: '精简正文' })
const op = ref<keyof typeof methods>(props.spec.body ? 'polish' : 'compose')
const ws = useWorkspace(),
  options = ref<{ agentId: number; skillId: number; label: string }[]>([])
const notes = ref(''),
  choice = ref(-1),
  suggestion = ref(''),
  issue = ref(''),
  busy = ref(false),
  phase = ref(''),
  consent = ref(false)
const attempts = ref<Attempt[]>([])
const rounds = ref(1)
const best = computed(() => (attempts.value.length ? bestDraft(attempts.value) : undefined))
const scored = computed(() => attempts.value.find((v) => v.body === suggestion.value))
const worker = computed(() => options.value[choice.value])
let timer = 0,
  closed = false,
  nonce = key()
interface Result {
  id: number
  state: string
  body?: string
}
onMounted(async () => {
  if (!ws.can('ai:content:write')) return
  try {
    const v = await articles.writers()
    options.value = v.items.flatMap((a) =>
      a.skills
        .filter((x) => x.run && x.kind === 'chat')
        .map((s) => ({ agentId: a.id, skillId: s.skillId, label: a.name + ' · ' + s.skill })),
    )
  } catch (e) {
    issue.value = message(e)
  }
})
onBeforeUnmount(() => {
  closed = true
  window.clearTimeout(timer)
})
watch([op, choice, notes, rounds], () => {
  issue.value = ''
  suggestion.value = ''
  attempts.value = []
  consent.value = false
  nonce = key()
})
async function poll(id: number): Promise<string> {
  while (!closed) {
    const r = await api<Result>(desk + '/write/' + id)
    if (closed) break
    if (['running', 'queued', 'pending'].includes(r.state)) {
      phase.value = r.state === 'pending' ? '等待平台审批 · 任务 #' + id : '内网员工正在撰写 · 任务 #' + id
      await new Promise<void>((resolve) => {
        timer = window.setTimeout(resolve, 1300)
      })
      continue
    }
    if (!r.body || r.state !== 'succeeded') throw new Error(ui('未生成可用正文，请检查运行记录。'))
    return r.body
  }
  return ''
}
async function assess(body: string) {
  if (!body.trim() || closed || attempts.value.some((v) => v.body === body)) return
  const report = await articles.check({ ...props.spec, body })
  if (!closed)
    attempts.value.push({
      body,
      report,
      warning: op.value === 'polish' ? changed(props.spec.body, body) : '',
    })
}
async function recheck() {
  issue.value = ''
  busy.value = true
  try {
    await assess(suggestion.value)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function run() {
  if (busy.value) return
  busy.value = true
  issue.value = ''
  phase.value = ''
  const polishing = op.value === 'polish'
  const limit = worker.value && polishing ? rounds.value : 1
  try {
    if (polishing) await assess(props.spec.body)
    if (suggestion.value) await assess(suggestion.value)
    for (let i = 0; i < limit && !closed; i++) {
      const last = polishing ? best.value : undefined
      const advice = last?.report.signals.map((s) => s.advice).join('。')
      const data = {
        operation: op.value,
        spec: last ? { ...props.spec, body: last.body } : props.spec,
        notes: [notes.value, advice].filter(Boolean).join('\n'),
      }
      phase.value = '第 ' + (i + 1) + ' 轮 · 生成与复评'
      let body = ''
      if (worker.value) {
        const { id } = await api<Result>(desk + '/write', {
          ...data,
          agentId: worker.value.agentId,
          skillId: worker.value.skillId,
          consent: consent.value,
          key: nonce,
        })
        nonce = key()
        body = await poll(id)
      } else body = (await api<{ body: string }>(desk + '/suggest', data)).body
      if (closed) return
      const repeated = attempts.value.some((v) => v.body === body)
      suggestion.value = body
      await assess(body)
      if (!polishing) break
      const top = best.value
      if (!top) break
      suggestion.value = top.body
      if (repeated || top.report.score >= 95 || top.body !== body || top.warning || top.report.blocks.length)
        break
    }
  } catch (e) {
    issue.value = message(e)
  } finally {
    phase.value = ''
    busy.value = false
    consent.value = false
  }
}
</script>
<template>
  <Modal :title="ui('写作助手')" @close="emit('close')">
    <div class="stack">
      <div class="sys-tabs">
        <button v-for="(v, k) in methods" :key="k" :disabled="busy" :aria-pressed="op === k" @click="op = k">
          {{ v }}
        </button>
      </div>
      <label>
        {{ ui('处理方式') }}
        <select v-model="choice" :disabled="busy">
          <option :value="-1">{{ ui('本地整理 · 无需模型') }}</option>
          <option v-for="(v, i) in options" :key="i" :value="i">{{ v.label }}</option>
        </select>
      </label>
      <label v-if="op === 'polish' && worker">
        {{ ui('复评轮数上限') }}
        <select v-model="rounds" :disabled="busy">
          <option v-for="n in 3" :value="n" :key="n">{{ ui('{0} 轮', n) }}</option>
        </select>
        <small>{{ ui('每轮调用一次员工。达到 95 分、未改善、数字变化或稿件被拦截时提前停止。') }}</small>
      </label>
      <label v-if="op !== 'polish' || worker">
        {{ ui('补充材料') }}
        <textarea
          v-model="notes"
          rows="4"
          :disabled="busy"
          maxlength="1500"
          :placeholder="ui('写下核实过的事实、行动安排或具体写作要求')"
        ></textarea>
      </label>
      <small v-if="!worker">
        {{
          op === 'polish'
            ? ui('本地精简只移除段首套话和完全重复段落，请逐段核对。')
            : op === 'outline'
              ? ui('按当前标题、选题和参考资料生成结构提纲。')
              : ui('本地整理会使用提供的材料和参考资料首段生成初稿。')
        }}
      </small>
      <label class="row" v-else>
        <input v-model="consent" type="checkbox" :disabled="busy" />
        {{ ui('允许选定员工使用本稿、补充材料、写作偏好与所选资料摘录') }}
      </label>
      <div class="alert bad" v-if="issue" role="alert">{{ issue }}</div>
      <small v-if="phase" role="status">{{ ui('{0}，关闭窗口不会取消任务。', phase) }}</small>
      <div v-if="attempts.length" class="stack tight">
        <div class="row wrap">
          <button
            v-for="(v, i) in attempts"
            :key="i"
            :disabled="busy"
            :aria-pressed="suggestion === v.body"
            @click="suggestion = v.body"
          >
            {{
              ui(
                '{0} · {1} 分 {2}',
                i === 0 && op === 'polish' ? ui('原稿') : ui('版本 ') + (i + (op === 'polish' ? 0 : 1)),
                v.report.score,
                best === v ? ui('· 推荐') : '',
              )
            }}
          </button>
        </div>
        <small>{{ ui('扣分反映文风特征，不能证明事实准确。关闭后只保留你采纳并保存的稿件。') }}</small>
        <template v-if="scored">
          <strong>{{ ui('文风 {0} / 100', scored.report.score) }}</strong>
          <small v-for="s in scored.report.signals" :key="s.code">
            {{ ui('{0} · {1} 处，扣 {2} 分', s.advice, s.count, s.penalty) }}
          </small>
          <small v-for="b in scored.report.blocks" :key="b" class="alert bad">{{ b }}</small>
          <small v-if="scored.warning" class="alert">{{ scored.warning }}</small>
        </template>
      </div>
      <label v-if="suggestion">
        {{ ui('建议正文') }}
        <textarea :disabled="busy" v-model="suggestion" maxlength="12000" rows="9"></textarea>
      </label>
    </div>
    <template #footer>
      <button :disabled="busy || (!!worker && !consent)" @click="run" :class="{ primary: !suggestion }">
        <Sparkles />
        {{ busy ? ui('正在生成…') : suggestion ? ui('重新生成') : ui('生成建议') }}
      </button>
      <button v-if="suggestion && !scored" :disabled="busy" @click="recheck">{{ ui('复评修改') }}</button>
      <button v-if="suggestion" :disabled="busy" class="primary" @click="emit('pick', suggestion)">
        {{ ui('采纳并替换正文') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.row {
  display: flex;
  align-items: center;
  flex-direction: row;
  gap: 9px;
  line-height: 1.6;
}
.row input {
  flex: none;
}
</style>
