<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, watch } from 'vue'
import type { Page, Edge } from '../../wiki'
const props = defineProps<{ current: Page; edges: Edge[]; pages: Page[] }>()
const emit = defineEmits<{ select: [key: string]; source: [id: number] }>()
const offset = ref(0)
watch(
  () => props.current.key,
  () => (offset.value = 0),
)
const links = computed(() =>
  props.edges.filter((e) => e.from === props.current.key || e.to === props.current.key),
)
const label = (k: string) => props.pages.find((v) => v.key === k)?.title || k
const nodes = computed(() =>
  links.value.slice(offset.value, offset.value + 8).map((e, i, a) => {
    const key = e.from === props.current.key ? e.to : e.from
    const theta = (i * 2 * Math.PI) / a.length - Math.PI / 2
    return { key, edge: e, title: label(key), x: 300 + 206 * Math.cos(theta), y: 178 + 139 * Math.sin(theta) }
  }),
)
</script>
<template>
  <div class="stack tight">
    <div class="row wrap">
      <small class="grow">{{ ui('围绕「{0}」的关系 · {1} 条', current.title, links.length) }}</small>
      <button
        v-if="links.length > 8"
        class="flat"
        @click="offset = offset + 8 >= links.length ? 0 : offset + 8"
      >
        {{ ui('下一组') }}
      </button>
    </div>
    <svg class="graph" viewBox="0 0 600 356" v-if="nodes.length" :aria-label="ui('知识关系图')">
      <defs>
        <pattern id="wikidots" width="15" height="15" patternUnits="userSpaceOnUse">
          <circle cx="1" cy="1" r=".9" fill="var(--stroke, #dfe1ee)" />
        </pattern>
      </defs>
      <rect width="600" height="356" fill="url(#wikidots)" />
      <g v-for="(n, i) in nodes" :key="i">
        <line
          x1="300"
          y1="178"
          :x2="n.x"
          :y2="n.y"
          stroke="var(--focus, #b7bdec)"
          stroke-width="1.5"
          :stroke-dasharray="n.edge.citation ? '' : '4 3'"
        />
        <text
          :x="(n.x + 300) / 2"
          :y="(n.y + 178) / 2 - 5"
          text-anchor="middle"
          fill="var(--quiet-ink, #6c7491)"
        >
          {{ n.edge.label }}
        </text>
      </g>
      <g transform="translate(300,178)">
        <rect x="-62" y="-20" rx="12" width="124" height="40" fill="#5154da" />
        <text text-anchor="middle" fill="white" y="5">{{ current.title.slice(0, 8) }}</text>
      </g>
      <g
        v-for="(n, i) in nodes"
        :key="i"
        class="vertex"
        :transform="'translate(' + n.x + ',' + n.y + ')'"
        tabindex="0"
        role="button"
        :aria-label="ui('打开条目 ') + n.title"
        @click="emit('select', n.key)"
        @keydown.enter="emit('select', n.key)"
      >
        <title>{{ n.title }}</title>
        <rect
          x="-60"
          y="-18"
          width="120"
          height="36"
          rx="10"
          fill="var(--white)"
          stroke="var(--stroke, #d7ddf6)"
        />
        <text text-anchor="middle" y="5" fill="var(--body-ink, #454c72)">
          {{ n.title.length > 8 ? n.title.slice(0, 7) + '…' : n.title }}
        </text>
      </g>
    </svg>
    <small v-else>{{ ui('当前页面还没有可核对的关系。') }}</small>
    <div v-for="(n, i) in nodes" :key="i" class="row wrap relation">
      <button class="flat break" @click="emit('select', n.edge.from)">{{ label(n.edge.from) }}</button>
      <small>{{ n.edge.label }} →</small>
      <button class="flat break" @click="emit('select', n.edge.to)">{{ label(n.edge.to) }}</button>
      <button v-if="n.edge.citation" class="flat" @click="emit('source', n.edge.citation)">
        [{{ n.edge.citation }}]
      </button>
    </div>
  </div>
</template>
<style scoped>
.graph {
  display: block;
  width: 100%;
  height: auto;
  background: var(--wash, #f8f9fd);
  border-radius: 14px;
  border: 1px solid var(--line);
  font-size: 13px;
}
.vertex {
  cursor: pointer;
}
.vertex:hover rect,
.vertex:focus rect {
  stroke: var(--focus, #5154da);
}
.relation {
  gap: 5px;
  border-top: 1px solid var(--line);
  padding-top: 4px;
}
.relation button {
  max-width: 100%;
  white-space: normal;
  text-align: left;
}
</style>
