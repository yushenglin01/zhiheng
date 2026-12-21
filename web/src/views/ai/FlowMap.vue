<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onMounted, onBeforeUnmount, ref, useId } from 'vue'
import {
  Bot,
  Clock,
  BookMarked,
  Braces,
  BookOpen,
  ChartNoAxesCombined,
  GitBranch,
  FileChartColumn,
  Send,
  UserRoundCheck,
  CheckCircle2,
  OctagonAlert,
  LoaderCircle,
} from '@lucide/vue'
import { levels, nodeTypes, phases, type Step, type Progress } from '../../workflow'
import type { EmployeeView } from '../../ai'

const props = defineProps<{
  nodes: Step[]
  focus?: string
  progress?: Progress
  staff?: EmployeeView[]
  editable?: boolean
}>()
defineEmits<{ select: [node: Step] }>()
const id = 'arrows-' + useId().replaceAll(':', '')
const layout = computed(() => levels(props.nodes))
const container = ref<HTMLElement>()
const width = ref(1024)
let observer: ResizeObserver | undefined
onMounted(() => {
  if (!container.value) return
  observer = new ResizeObserver(([entry]) => {
    if (entry) width.value = entry.contentRect.width
  })
  observer.observe(container.value)
})
onBeforeUnmount(() => observer?.disconnect())
function employee(s: Step) {
  return props.staff?.find((a) => a.id === s.agentId)
}
function symbol(n: Step) {
  if (n.kind === 'agent') {
    const type = employee(n)?.skills.find((s) => s.skillId === n.skillId)?.kind
    return type === 'knowledge' || n.key === 'docs'
      ? BookOpen
      : type === 'data' || n.sourceId || n.key === 'data'
        ? ChartNoAxesCombined
        : Bot
  }
  return {
    delay: Clock,
    compose: Braces,
    condition: GitBranch,
    write_memory: BookMarked,
    merge: FileChartColumn,
    gate: GitBranch,
    approval: UserRoundCheck,
    delivery: Send,
  }[n.kind]
}
function label(s: Step) {
  const state = props.progress?.[s.key]
  if (state) return state.branch ? (state.branch === 'yes' ? '条件满足' : '条件未满足') : phases[state.state]
  return (
    (s.branch ? (s.branch === 'yes' ? '满足 · ' : '不满足 · ') : '') +
    (employee(s)?.name ?? nodeTypes[s.kind])
  )
}
const map = computed(() => {
  const rows = layout.value.rows
  const lanes = Math.max(1, ...rows.map((v) => v.length))
  const vertical = width.value < 660
  const gap = vertical ? 12 : 18
  const space = vertical
    ? 34
    : Math.max(45, Math.min(102, (width.value - 68 - rows.length * 188) / Math.max(rows.length - 1, 1)))
  const w = vertical
    ? Math.min(230, Math.max(132, (width.value - 24 - (lanes - 1) * gap) / lanes))
    : Math.min(203, Math.max(165, (width.value - 52 - (rows.length - 1) * space) / rows.length))
  const h = vertical ? 70 : 78
  const ww = vertical
    ? Math.max(width.value, lanes * (w + gap) - gap + 24)
    : Math.max(width.value, rows.length * (w + space) - space + 52)
  const hh = vertical ? rows.length * (h + space) - space + 46 : Math.max(182, lanes * (h + gap) - gap + 70)
  const points = rows.flatMap((row, i) =>
    row.map((node, j) => {
      const lane = j - (row.length - 1) / 2
      const col = i - (rows.length - 1) / 2
      return {
        node,
        x: Math.round(ww / 2 - w / 2 + (vertical ? lane * (w + gap) : col * (w + space))),
        y: Math.round(hh / 2 - h / 2 + (vertical ? col * (h + space) : lane * (h + gap))),
      }
    }),
  )
  const paths = points.flatMap((p) =>
    (p.node.needs ?? []).flatMap((k) => {
      const parent = points.find((q) => q.node.key === k)
      if (!parent) return []
      const from = parent
      const x1 = from.x + (vertical ? w / 2 : w),
        y1 = from.y + (vertical ? h : h / 2)
      const x2 = p.x + (vertical ? w / 2 : -5),
        y2 = p.y + (vertical ? -5 : h / 2)
      const mx = (x1 + x2) / 2,
        my = (y1 + y2) / 2
      const d = ['M', x1, y1, 'C', ...(vertical ? [x1, my, x2, my] : [mx, y1, mx, y2]), x2, y2].join(' ')
      return [
        {
          d,
          key: k + '-' + p.node.key,
          active: props.focus === p.node.key || props.focus === k,
          done: props.progress?.[k]?.state === 'succeeded',
        },
      ]
    }),
  )
  return { w, h, points, paths, ww, hh }
})
</script>
<template>
  <div
    ref="container"
    class="flow-scroll"
    :class="{ compact: width < 660 }"
    :aria-label="ui('工作流节点图')"
    tabindex="0"
  >
    <div class="plane" :style="{ width: map.ww + 'px', height: map.hh + 'px' }">
      <svg class="edges" :width="map.ww" :height="map.hh" aria-hidden="true">
        <defs>
          <marker
            v-for="(color, i) in ['#acb5d0', '#7976ed', '#3aba9a']"
            :key="i"
            :id="id + i"
            markerWidth="5"
            markerHeight="6"
            refX="4"
            refY="3"
            orient="auto"
          >
            <path d="M0 0L5 3L0 6Z" :fill="color" />
          </marker>
        </defs>
        <path
          v-for="edge in map.paths"
          :key="edge.key"
          :d="edge.d"
          :stroke="edge.done ? '#3aba9a' : edge.active ? '#7976ed' : '#acb5d0'"
          :marker-end="'url(#' + id + (edge.done ? 2 : edge.active ? 1 : 0) + ')'"
          stroke-width="1.75"
          fill="none"
        />
      </svg>
      <component
        v-for="{ node, x, y } in map.points"
        :key="node.key"
        :is="editable ? 'button' : 'div'"
        type="button"
        :class="[
          'flow-node',
          node.kind,
          { selected: node.key === focus, book: symbol(node) === BookOpen },
          progress?.[node.key]?.state,
        ]"
        :style="{ left: x + 'px', top: y + 'px', width: map.w + 'px', height: map.h + 'px' }"
        :title="node.name + ' · ' + label(node)"
        @click="editable && $emit('select', node)"
        :aria-pressed="editable ? node.key === focus : undefined"
      >
        <span class="glyph"><component :is="symbol(node)" /></span>
        <span class="caption">
          <b>{{ node.name || nodeTypes[node.kind] }}</b>
          <small>{{ label(node) }}</small>
        </span>
        <CheckCircle2 v-if="progress?.[node.key]?.state === 'succeeded'" class="status" />
        <LoaderCircle v-if="progress?.[node.key]?.state === 'running'" class="status spin" />
        <OctagonAlert v-if="progress?.[node.key]?.state === 'failed'" class="status" />
      </component>
    </div>
  </div>
  <div class="alert bad" v-if="layout.invalid">{{ ui('请先处理缺失的依赖或循环连接。') }}</div>
</template>
<style scoped>
.flow-scroll {
  overflow: auto;
  min-width: 0;
  max-width: 100%;
  background-color: var(--lavender, #f9faff);
  background-image: radial-gradient(var(--soft, #dfe2f3) 0.87px, transparent 1px);
  background-size: 15px 15px;
  border-block: 1px solid var(--line);
  scrollbar-width: thin;
  scrollbar-color: var(--stroke, #ced4ea) transparent;
}
.plane {
  position: relative;
  margin: auto;
}
.edges {
  position: absolute;
  inset: 0;
  pointer-events: none;
}
.flow-node {
  position: absolute;
  display: flex;
  justify-content: flex-start;
  align-items: center;
  gap: 11px;
  background: var(--surface, #fff);
  border-radius: 12px;
  border: 1px solid var(--stroke, #d9def0);
  box-shadow: 0 3px 8px #28375709;
  line-height: 1.5;
  padding: 11px 14px;
  text-align: left;
  --icon: var(--violet-ink, #4657d8);
  --tile: var(--lavender, #ebefff);
}
.flow-node.selected,
.flow-node.running,
.flow-node.review {
  border-color: var(--brand);
  box-shadow:
    0 0 0 3px #565be221,
    0 4px 12px #2837570d;
}
.flow-node.book {
  --icon: var(--green-ink, #108778);
  --tile: var(--soft, #e2f7f2);
}
.flow-node.merge {
  --icon: var(--purple-ink, #8750cc);
  --tile: var(--purple-wash, #f2eaff);
}
.flow-node.delivery {
  --icon: var(--blue-ink, #187ead);
  --tile: var(--blue-wash, #e2f4ff);
}
.flow-node.approval,
.flow-node.gate {
  --icon: var(--amber-ink, #bc6b14);
  --tile: var(--amber-wash, #fff1db);
}
.flow-node.succeeded {
  border-color: var(--focus, #95dcca);
}
.flow-node.failed {
  border-color: var(--focus, #e5818a);
}
.flow-node.skipped,
.flow-node.cancelled {
  opacity: 0.62;
}
.glyph {
  width: 35px;
  height: 35px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  background: var(--tile);
  color: var(--icon);
  flex: none;
}
.glyph svg {
  width: 19px;
  height: 19px;
}
.caption {
  display: flex;
  flex-direction: column;
  gap: 3px;
  color: var(--ink);
  min-width: 0;
}
.caption > * {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.status {
  position: absolute;
  top: -7px;
  right: -6px;
  color: var(--brand);
  border-radius: 50%;
  background: var(--surface, white);
}
.succeeded .status {
  color: var(--green-ink, #12a187);
}
.failed .status {
  color: var(--red);
}
.compact .flow-node {
  gap: 7px;
  padding: 8px;
  font-size: 13px;
}
.compact .glyph {
  width: 27px;
  height: 27px;
  border-radius: 7px;
}
.compact .glyph svg {
  width: 16px;
  height: 16px;
}
.compact small {
  font-size: 11px;
}
</style>
