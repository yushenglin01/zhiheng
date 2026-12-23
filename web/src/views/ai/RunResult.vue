<script setup lang="ts">
import { ui } from '../../i18n'

import { LoaderCircle, ShieldCheck, Bot } from '@lucide/vue'
import ToolResult from './ToolResult.vue'
import MessageFiles from './MessageFiles.vue'
import RunTrace from './RunTrace.vue'
import { ref } from 'vue'
import type { RunDetail } from '../../ai'
import { states, tone, waiting } from '../../ai'
import { dateTime } from '../../utils'
import QueryResult from '../../components/QueryResult.vue'
import SearchResults from '../../components/SearchResults.vue'
function downloadText(path: string, body: string) {
  const url = URL.createObjectURL(new Blob([body], { type: 'text/plain;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  const name = path.split('/').pop() || 'output'
  a.download = name.toLowerCase().endsWith('.txt') ? name : name + '.txt'
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
const replay = ref(false),
  files = ref(false)
defineProps<{ data: RunDetail; flow?: boolean; selectable?: boolean }>()
const emit = defineEmits<{ fragment: [text: string] }>()
const selection = ref('')
function select(e: Event) {
  const p = e.currentTarget as HTMLElement,
    s = window.getSelection()
  selection.value =
    s?.anchorNode && s.focusNode && p.contains(s.anchorNode) && p.contains(s.focusNode)
      ? s.toString().trim()
      : ''
}
</script>
<template>
  <article class="stack turn">
    <div class="question">{{ data.question }}</div>
    <div class="row wrap">
      <span class="sys-symbol"><Bot /></span>
      <b>{{ data.run.agentName }}</b>
      <span :class="['tag', tone(data.run)]">{{ states[data.run.state] }}</span>
      <span v-if="data.run.effort" class="tag">{{ ui('推理强度 · {0}', data.run.effort) }}</span>
      <span v-if="data.run.quoteId" class="tag">{{ ui('引用 #{0}', data.run.quoteId) }}</span>
      <button v-if="data.run.fileCount" class="flat" @click="files = true">
        {{ ui('附件 · {0}', data.run.fileCount) }}
      </button>
      <MessageFiles v-if="files" :id="data.run.id" @close="files = false" />
      <span
        class="tag"
        v-if="data.answer?.context"
        :title="ui('保留最近 ') + data.answer.context.recent + ui(' 轮原文，更早内容采用本地摘录')"
      >
        {{
          ui(
            '{0} {1} 轮',
            data.answer.context.reused ? ui('复用并更新') : ui('已压缩'),
            data.answer.context.summarized,
          )
        }}
      </span>
      <span
        class="tag"
        v-if="data.answer?.route"
        :title="
          ui('专用服务 ') +
          data.answer.route.service +
          ui(' · 主模型 ') +
          data.run.modelName +
          ' / ' +
          data.run.serviceAlias
        "
      >
        {{ ui('{0} 已识别 {1} 份附件', data.answer.route.model, data.answer.route.count) }}
      </span>
      <span v-if="data.run.switched" class="tag warn">{{ ui('已切换备用模型') }}</span>
      <span v-if="data.run.sharedCount" class="tag">{{ ui('长期记忆 {0} 条', data.run.sharedCount) }}</span>
      <span v-if="data.run.personalSkillId" class="tag">
        {{ ui('应用个人技能 #{0}', data.run.personalSkillId) }}
      </span>
      <span v-if="data.run.studyId" class="tag">{{ ui('技能提炼') }} #{{ data.run.studyId }}</span>
      <span v-if="data.run.factCount" class="tag">{{ ui('召回 {0} 条记忆', data.run.factCount) }}</span>
      <span v-if="data.run.memoryCount" class="tag">{{ ui('使用 {0} 条偏好', data.run.memoryCount) }}</span>
      <small>{{ dateTime(data.run.createdAt) }} · #{{ data.run.id }}</small>
      <button v-if="!flow && !waiting(data.run)" class="flat" @click="replay = true">
        {{ ui('运行回放') }}
      </button>
      <RunTrace v-if="replay" :id="data.run.id" @close="replay = false" />
    </div>
    <div v-if="waiting(data.run)" class="row wrap muted" role="status">
      <ShieldCheck v-if="data.run.state === 'pending'" />
      <LoaderCircle v-else class="spin" />
      {{
        data.run.state === 'pending'
          ? ui('等待另一名审批人确认，可离开页面，审批有效期 24 小时。')
          : data.run.phase || ui('正在处理，可稍后从运行记录查看进度。')
      }}
    </div>
    <p v-if="data.draft && waiting(data.run)" class="answer partial">{{ data.draft }}</p>
    <template v-if="data.answer && !waiting(data.run)">
      <p class="answer" @mouseup="select" @keyup="select" @touchend="select">{{ data.answer.text }}</p>
      <button
        v-if="selectable && selection"
        class="flat"
        :disabled="Array.from(selection).length > 2000"
        @click="emit('fragment', selection)"
      >
        {{ ui('引用选中片段 · {0} / 2000', Array.from(selection).length) }}
      </button>
      <details class="sandbox-output" v-for="file in data.answer.files" :key="file.path">
        <summary>{{ ui('文件副本 · {0}', file.path) }}</summary>
        <pre class="answer">{{ file.content }}</pre>
        <button @click="downloadText(file.path, file.content)">{{ ui('下载文本') }}</button>
      </details>
      <ToolResult v-if="data.answer.structured != null" :data="data.answer.structured" />
      <QueryResult v-if="data.answer.result" :data="data.answer.result" report initial-chart />
      <template v-if="data.answer.evidence">
        <blockquote v-for="q in data.answer.evidence.quotes" :key="q.citation + q.text">
          {{ q.text }} [{{ q.citation }}]
        </blockquote>
        <SearchResults
          v-if="data.answer.evidence.items.length || data.answer.evidence.warning"
          :hits="data.answer.evidence.items"
          :warning="data.answer.evidence.warning"
        />
      </template>
    </template>
    <div v-else-if="!waiting(data.run)" class="alert" role="status">
      {{ data.run.detail || data.run.reason || states[data.run.state] }}
    </div>
  </article>
</template>
<style scoped>
.sandbox-output {
  min-width: 0;
  border: 1px solid var(--line);
  padding: 12px;
  border-radius: 9px;
  overflow-wrap: anywhere;
}
.sandbox-output summary {
  cursor: pointer;
  color: var(--brand);
}
.sandbox-output pre {
  font-size: 12px;
  max-height: 300px;
  overflow: auto;
}
.partial:after {
  content: '';
  display: inline-block;
  width: 3px;
  border-radius: 2px;
  height: 1em;
  margin-left: 4px;
  vertical-align: middle;
  background: var(--accent-solid, var(--brand));
}

.turn {
  gap: 12px;
  min-width: 0;
}
.question {
  justify-self: end;
  align-self: flex-end;
  max-width: 90%;
  padding: 11px 16px;
  border-radius: 15px 15px 3px 15px;
  background: var(--lavender, #ebedff);
  color: var(--violet-ink, #373a94);
  font-weight: 500;
}
.question,
.answer,
blockquote {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  line-height: 1.8;
}
blockquote {
  border-left: 3px solid var(--brand);
  background: var(--lavender, #f7f8fe);
  padding: 10px 14px;
  margin: 0;
}
</style>
