<script setup lang="ts">
import { ui } from '../../i18n'

import { computed } from 'vue'
import { parseToolResult } from '../../toolResults'
const props = defineProps<{ data: unknown }>()
const card = computed(() => parseToolResult(props.data))
const numbers = new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 6 })
</script>
<template>
  <section class="tool-result stack tight">
    <template v-if="card">
      <h3>{{ card.title }}</h3>
      <div v-if="card.type === 'table'" class="scroll">
        <table>
          <thead>
            <tr>
              <th v-for="(h, i) in card.columns" :key="i">{{ h }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(cells, i) in card.rows" :key="i">
              <td v-for="(v, j) in cells" :key="j">{{ v ?? '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else-if="card.type === 'chart'" class="scroll">
        <div v-for="(bar, i) in card.bars" :key="i" class="bar">
          <span>{{ bar.name }}</span>
          <div class="rail">
            <i
              :class="{ negative: bar.value < 0 }"
              :style="{
                left: 100 * ((Math.min(0, bar.value) - card.min) / (card.max - card.min)) + '%',
                width: 100 * (Math.abs(bar.value) / (card.max - card.min)) + '%',
              }"
            />
          </div>
          <b>{{ numbers.format(bar.value) }}</b>
        </div>
      </div>
      <div v-else class="products scroll">
        <article v-for="(x, i) in card.items" :key="i" class="panel pad stack tight">
          <small v-if="x.sku">{{ x.sku }}</small>
          <b>{{ x.name }}</b>
          <p v-if="x.description">{{ x.description }}</p>
          <strong v-if="x.price !== undefined">{{ numbers.format(x.price) }} {{ x.unit }}</strong>
        </article>
      </div>
    </template>
    <details :open="!card">
      <summary>{{ card ? ui('查看原始 JSON') : ui('结构化结果') }}</summary>
      <pre class="answer">{{ JSON.stringify(data, null, 2) }}</pre>
    </details>
  </section>
</template>
<style scoped>
.tool-result {
  min-width: 0;
  max-width: 100%;
  overflow-wrap: anywhere;
}
.scroll,
pre {
  max-width: 100%;
  overflow: auto;
  max-height: 380px;
}
.scroll table {
  min-width: 100%;
}
.scroll td {
  max-width: 360px;
  white-space: normal;
  vertical-align: top;
}
.bar {
  display: grid;
  grid-template-columns: 25% minmax(40px, 1fr) auto;
  align-items: center;
  gap: 12px;
  margin: 12px 0;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}
.rail {
  height: 10px;
  background: var(--line);
  position: relative;
  border-radius: 3px;
}
.rail i {
  position: absolute;
  background: var(--accent-solid, var(--brand));
  height: 100%;
  border-radius: 3px;
}
.rail i.negative {
  background: #ce6243;
}
.products {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 185px), 1fr));
  gap: 10px;
}
.products strong {
  color: var(--brand);
}
summary {
  font-size: 13px;
  color: var(--muted);
}
</style>
