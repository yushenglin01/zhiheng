<script setup lang="ts">
import { ui } from '../../i18n'

import { computed } from 'vue'
import { FileChartColumn, BookOpen, ListChecks, LayoutGrid } from '@lucide/vue'
import type { Detail } from '../../workflow'
import { fmt } from '../../utils'
import type { Result } from '../../types'
import type { Answer } from '../../ai'
defineEmits<{ select: [string] }>()
const props = defineProps<{ data: Detail }>()
const parts = computed(() =>
  props.data.spec.nodes.flatMap((n) => {
    const reply = props.data.results?.[n.key]?.answer
    return reply
      ? [
          {
            n,
            reply,
            hit: reply.evidence?.items[0],
            values: reply.result,
            top: reply.result ? leader(reply.result) : undefined,
          },
        ]
      : []
  }),
)
function leader(r: Result) {
  const group = r.plan.group
  if (!group || group === 'day' || r.limited) return
  const m = r.metrics[0]
  if (!m) return
  const first = r.rows
    .filter((row) => row[m.key] != null)
    .sort((a, b) => Number(b[m.key]) - Number(a[m.key]))[0]
  if (!first) return
  return {
    name: first[group] ?? '未填写',
    value: fmt(first[m.key], m),
    unit: m.unit === '%' ? '' : m.unit,
    label: m.name,
  }
}
function clip(answer: Answer) {
  const text = answer.evidence?.items[0]?.content || answer.text
  return Array.from(text).length > 175 ? Array.from(text).slice(0, 175).join('') + '…' : text
}
</script>
<template>
  <section class="panel report">
    <div class="panel-head">
      <h2 class="row">
        <FileChartColumn />
        {{ ui('报告摘要') }}
      </h2>
      <small>{{ ui('{0} 个任务结果 · 数据按本人权限获取', parts.length) }}</small>
    </div>
    <div class="cards">
      <article class="block" :class="{ evidence: !part.values }" v-for="part in parts" :key="part.n.key">
        <template v-if="part.values">
          <div class="row wrap">
            <small>{{ ui('{0} 至 {1}', part.values.plan.from, part.values.plan.to) }}</small>
            <span class="tag positive">{{ part.values.scope }}</span>
          </div>
          <div class="values">
            <div class="val" v-for="m in part.values.metrics" :key="m.key">
              <small>{{ m.name }}</small>
              <div>
                <strong>{{ fmt(part.values.total[m.key], m) }}</strong>
                <span v-if="m.unit !== '%'">{{ m.unit }}</span>
              </div>
            </div>
          </div>
          <div class="leader row wrap" v-if="part.top">
            <LayoutGrid />
            {{ ui('{0}最高的分组', part.top.label) }}
            <b>{{ part.top.name }}</b>
            <span>{{ part.top.value }}{{ part.top.unit }}</span>
          </div>
          <small v-if="part.values.plan.filterBy">{{ ui('已筛选 {0}', part.values.plan.filterValue) }}</small>
        </template>
        <template v-else>
          <div class="row wrap">
            <BookOpen v-if="part.hit" />
            <ListChecks v-else />
            <h3>{{ part.hit?.title || part.n.name }}</h3>
          </div>
          <p>{{ clip(part.reply) }}</p>
          <button v-if="part.hit" class="link" @click="$emit('select', part.n.key)">
            {{ ui('查看 {0} 条引用 →', part.reply.evidence?.items.length) }}
          </button>
        </template>
      </article>
    </div>
  </section>
</template>
<style scoped>
.report {
  overflow: hidden;
}
.panel-head {
  padding-bottom: 15px;
}
.panel-head svg {
  color: var(--brand);
}
.cards {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 395px), 1fr));
  padding: 0 22px 22px;
  gap: 16px;
}
.block {
  background: linear-gradient(134deg, var(--lavender, #f3f5ff), var(--lavender, #f9faff));
  border: 1px solid var(--stroke, #e5e8fc);
  border-radius: 11px;
  padding: 17px 19px;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
  overflow-wrap: anywhere;
}
.evidence {
  background: var(--wash, #f4fbfa);
  border-color: var(--stroke, #e0f1ef);
  align-items: flex-start;
}
.evidence svg,
.evidence .link {
  color: var(--green-ink, #168677);
}
.evidence p {
  line-height: 1.84;
  color: var(--body-ink, #3a4a59);
  font-size: 13px;
}
.evidence .link {
  margin-top: auto;
  padding: 0;
  min-height: 20px;
}
.values {
  display: flex;
  gap: 14px 32px;
  flex-wrap: wrap;
  align-items: flex-start;
}
.val strong {
  font: 625 28px/1.25 var(--number);
  font-variant-numeric: tabular-nums;
  letter-spacing: -0.6px;
}
.val span {
  font-size: 12px;
  margin-left: 6px;
  color: var(--body-ink, #5d6681);
}
.leader {
  font-size: 12px;
  color: var(--body-ink, #525b7c);
  margin-top: auto;
}
.leader b {
  color: var(--violet-ink, #303674);
}
.leader svg {
  width: 14px;
  color: var(--brand);
}
@media (max-width: 620px) {
  .cards {
    padding: 0 13px 14px;
  }
  .block {
    padding: 14px;
  }
  .values strong {
    font-size: 24px;
  }
}
</style>
